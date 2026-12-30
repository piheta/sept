package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/piheta/sept/internal/invite"
)

// A server is on one node at a time. Its owner can move it to another one with an
// entry, like everything else they change. The new node starts out empty, so the
// members give it what the old one had: the owner everyone's entries, in case
// nobody else is around, and the others at least their own.

// What the node of a server still has to get, in entries.unsent.
const (
	waiting = 1 // ours and new
	again   = 2 // another node had it
	parked  = 3 // the same, but its files come first
)

const (
	maxAddress = 512
	// KeepFor is how long nodes keep things. What is older isn't moved.
	KeepFor = 30 * 24 * time.Hour
	// Members find a server in its old place for as long as lookFor. Word of where it
	// went is left there again now and then, because nodes don't keep it for as long,
	// and someone who was removed could push it out.
	lookFor   = 180 * 24 * time.Hour
	tellAgain = 24 * time.Hour
	// crossed is how far apart two changes can be that didn't know of each other.
	crossed = 24 * time.Hour
)

// Before marks a Server.Storage that is the one from before the server moved. If the
// new node turns out to have the same, it's the old one under another name, and
// lacks nothing.
const Before = "<"

// node returns the address an entry moves the server to, or "" if it has none
// that we understand.
func (e Entry) node() string {
	for _, address := range e.Nodes {
		if clean, err := invite.NormalizeNode(address); err == nil && clean == address {
			return address
		}
	}
	return ""
}

func (s *Store) move(tx *sql.Tx, server string, e Entry) error {
	node := e.node()
	if node == "" {
		return nil
	}
	found, err := s.servers(tx, `WHERE id = ? AND iif(peer = ?, peer, owner) = ? AND node_ord < ?`, server, s.Me(), e.Author, e.order())
	if err != nil || len(found) == 0 {
		return err
	}
	old := found[0]
	if _, err := tx.Exec(`UPDATE servers SET home = iif(home = '', node, home), node = ?, node_ord = ? WHERE id = ?`, node, e.order(), server); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE left_rooms SET told = 0 WHERE server = ?`, server); err != nil {
		return err
	}
	_, from := invite.SplitToken(old.Node)
	_, to := invite.SplitToken(node)
	if from == to {
		return nil // only the token changed
	}
	if _, err := tx.Exec(`UPDATE servers SET storage = CASE WHEN storage = '' OR EXISTS
		(SELECT 1 FROM entries WHERE server = ?1 AND unsent AND unsent > ?2) THEN '' ELSE ?3 || storage END WHERE id = ?1`,
		server, waiting, Before); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM left_rooms WHERE server = ? AND node = ? AND key = ?`, server, node, old.Key.Secret); err != nil {
		return err
	}
	return s.leave(tx, old, e)
}

// leave records that a server isn't any more where it was before e, and what this device
// brings to its new place.
func (s *Store) leave(tx *sql.Tx, before Server, e Entry) error {
	// The app only goes there once it has the rest from the old place. It could end before that.
	if e.Device == s.id.Key() {
		if _, err := tx.Exec(`UPDATE servers SET unsure = ? WHERE id = ?`, time.Now().UnixMilli(), before.ID); err != nil {
			return err
		}
	}
	// Only the owner leaves word, or either person of a chat, and only where they were.
	if (before.Owner == s.Me() || before.Peer != "") && before.Node != "" && len(before.Key.Secret) > 0 {
		if _, err := tx.Exec(`INSERT INTO left_rooms (server, node, key, at) VALUES (?1, ?2, ?3, ?4)
			ON CONFLICT DO UPDATE SET at = ?4, told = 0`, before.ID, before.Node, before.Key.Secret, e.SentAt); err != nil {
			return err
		}
		if e.Device != s.id.Key() {
			// They may not have heard of what we just did, such as a new key while they moved the server. Then everyone
			// who was with them is on the new node with the old key, where neither of us would leave word.
			if _, err := tx.Exec(`INSERT OR IGNORE INTO left_rooms (server, node, key, at)
				WITH v AS (SELECT id, node, iif(key_n = 0, secret, key) AS key FROM servers WHERE id = ?1),
					l AS (SELECT node, key FROM left_rooms WHERE server = ?1 AND at > ?2 - ?3)
				SELECT v.id, v.node, l.key, ?2 FROM v, l WHERE l.key <> v.key
				UNION SELECT v.id, l.node, v.key, ?2 FROM v, l WHERE l.node <> v.node`,
				before.ID, e.SentAt, crossed.Milliseconds()); err != nil {
				return err
			}
		}
	}
	return s.bring(tx, before.ID, e.Device == s.id.Key())
}

// bring marks what a new room gets from this device, as it starts out empty: what it wrote,
// or what everyone did.
func (s *Store) bring(tx *sql.Tx, server string, all bool) error {
	// Of profiles only the latest parts matter. The id comes last in Entry.order.
	_, err := tx.Exec(`UPDATE entries AS e SET unsent = CASE
			WHEN author = ?2 AND instr(body, CAST('"kind":"text"' AS BLOB)) AND instr(`+said+`, CAST('"files":' AS BLOB)) THEN ?6
			ELSE ?5 END
		WHERE server = ?1 AND (author = ?2 OR ?3) AND unsent <> ?7 AND (at > ?4
			OR instr(body, CAST('"kind":"channel"' AS BLOB)) OR instr(body, CAST('"kind":"server"' AS BLOB))
			OR instr(body, CAST('"kind":"node"' AS BLOB)) OR `+isKey+`
			OR instr(body, CAST('"kind":"part"' AS BLOB))
			OR id IN (SELECT substr(ord, 18) FROM profiles WHERE server = ?1))`,
		server, s.id.Key(), all, time.Now().Add(-KeepFor).UnixMilli(), again, parked, waiting)
	return err
}

// Unsent returns what the node of a server lacks, our new entries first, and the
// row of each for MarkSent.
func (s *Store) Unsent(server string, limit int) ([]Signed, []int64, error) {
	rows, err := s.db.Query(`SELECT rowid, body, sig, content FROM entries WHERE server = ? AND unsent AND unsent < ? AND person <> ''
		ORDER BY unsent, at LIMIT ? + 0`, server, parked, limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Signed
	var which []int64
	for rows.Next() {
		var row int64
		var v Signed
		if err := rows.Scan(&row, &v.Body, &v.Sig, &v.Content); err != nil {
			return nil, nil, err
		}
		out, which = append(out, v), append(which, row)
	}
	return out, which, rows.Err()
}

// MarkSent records that the node has stored these entries.
func (s *Store) MarkSent(rows []int64) error {
	list, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE entries SET unsent = 0 WHERE rowid IN (SELECT value FROM json_each(?))`, string(list))
	return err
}

// Parked returns the files of the newest message that waits for them to be on the
// node, and its row for Unpark, or 0 if there is none.
func (s *Store) Parked(server string) (row int64, files []File, err error) {
	var body []byte
	err = s.db.QueryRow(`SELECT rowid, `+said+` FROM entries e WHERE server = ? AND unsent AND unsent = ? AND person <> '' ORDER BY at DESC LIMIT 1`,
		server, parked).Scan(&row, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, nil
	}
	return row, filesOf(body), err
}

// Unpark lets a message follow its files.
func (s *Store) Unpark(row int64) error {
	_, err := s.db.Exec(`UPDATE entries SET unsent = ? WHERE rowid = ? AND unsent = ?`, again, row, parked)
	return err
}

// LacksNothing records that a server only got a new address, see Before.
func (s *Store) LacksNothing(server string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE servers SET storage = ltrim(storage, ?) WHERE id = ?`, Before, server); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE entries SET unsent = 0 WHERE server = ? AND unsent AND unsent > ?`, server, waiting)
		return err
	})
}

// Word returns what leads from a room that a server left to where it is now: the entries with
// its key and its node, and those that show whose the devices are which wrote them.
func (s *Store) Word(server string) ([]Signed, error) {
	return s.signed(math.MaxInt, `WITH word AS (SELECT e.id, e.author FROM servers v
			JOIN entries e ON e.server = v.id AND e.id IN (substr(v.key_ord, 18), substr(v.node_ord, 18)) WHERE v.id = ?1)
		SELECT body, sig, content FROM entries WHERE server = ?1 AND (id IN (SELECT id FROM word) OR id IN
			(SELECT substr(ord, 18) FROM profiles WHERE server = ?1 AND part = ?2 AND key IN (SELECT author FROM word)))`, server, PartDevice)
}

// Left is a room that one of our own servers or a chat moved out of.
type Left struct {
	Server, Owner, Node string
	Key                 []byte // the secret that it used there
	// Alone means that the server has another key now. Whoever still comes with this
	// one is to find nothing else there.
	Alone bool
	place string // where the server is now
}

// Uninformed lists the rooms in which word of where a server of ours went has to be
// left, for the first time or again. It gives up on those that we left too long ago.
func (s *Store) Uninformed() ([]Left, error) {
	now := time.Now()
	if _, err := s.db.Exec(`DELETE FROM left_rooms WHERE at < ?`, now.Add(-lookFor).UnixMilli()); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT l.server, v.owner, l.node, l.key, l.key IS NOT iif(v.key_n = 0, v.secret, v.key), v.key_ord || v.node_ord
		FROM left_rooms l JOIN servers v ON v.id = l.server WHERE (v.key_n = 0 OR v.key_ord <> '') AND l.told < ?`,
		now.Add(-tellAgain).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Left
	for rows.Next() {
		var l Left
		if err := rows.Scan(&l.Server, &l.Owner, &l.Node, &l.Key, &l.Alone, &l.place); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Informed records that word was left in a room, unless the server went on since.
func (s *Store) Informed(l Left) error {
	_, err := s.db.Exec(`UPDATE left_rooms SET told = ?1 WHERE server = ?2 AND node = ?3 AND key = ?4
		AND ?5 = (SELECT key_ord || node_ord FROM servers WHERE id = ?2)`, time.Now().UnixMilli(), l.Server, l.Node, l.Key, l.place)
	return err
}

// Nodes are the user's own, the one they prefer first.
type Nodes struct {
	List []string `json:"list"`
	// Only means that new servers never go anywhere else.
	Only bool `json:"only"`
}

func (s *Store) Nodes() (n Nodes, err error) {
	value, err := setting(s.db, "nodes")
	if err == nil && value != "" {
		err = json.Unmarshal([]byte(value), &n)
	}
	return n, err
}

func (s *Store) SetNodes(n Nodes) error {
	value, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return s.set("nodes", string(value))
}
