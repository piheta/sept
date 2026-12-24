package store

import (
	"database/sql"
	"encoding/json"
	"errors"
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

// Moves tells whether an entry can put a server in another room.
func (e Entry) Moves() bool { return e.Kind == KindNode || e.Kind == KindKey }

func (s *Store) move(tx *sql.Tx, server string, e Entry) error {
	node := e.node()
	if node == "" {
		return nil
	}
	found, err := s.servers(tx, `WHERE id = ? AND owner = ? AND node_ord < ?`, server, e.Author, e.order())
	if err != nil || len(found) == 0 {
		return err
	}
	old := found[0]
	if _, err := tx.Exec(`UPDATE servers SET node = ?, node_ord = ? WHERE id = ?`, node, e.order(), server); err != nil {
		return err
	}
	// From the nodes before that, members get here directly.
	if _, err := tx.Exec(`UPDATE left_rooms SET word = ?, told = 0 WHERE server = ? AND key = ?`, e.ID, server, old.Key.Secret); err != nil {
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

// leave records that a server isn't any more where it was before e, and what is
// missing in its new place. That one starts out empty.
func (s *Store) leave(tx *sql.Tx, before Server, e Entry) error {
	if before.Owner == s.id.Key() && !before.Out() { // only the owner leaves word, and only where they were
		if _, err := tx.Exec(`INSERT INTO left_rooms (server, node, key, at, word) VALUES (?1, ?2, ?3, ?4, ?5)
			ON CONFLICT DO UPDATE SET at = ?4, word = ?5, told = 0`,
			before.ID, before.Node, before.Key.Secret, e.SentAt, e.ID); err != nil {
			return err
		}
	}
	// Of profiles only the latest parts matter. The id comes last in Entry.order.
	_, err := tx.Exec(`UPDATE entries SET unsent = CASE
			WHEN author = ?2 AND instr(body, CAST('"kind":"text"' AS BLOB)) AND instr(body, CAST('"files":' AS BLOB)) THEN ?6
			ELSE ?5 END
		WHERE server = ?1 AND (author = ?2 OR ?2 = ?3) AND unsent <> ?7 AND (at > ?4
			OR instr(body, CAST('"kind":"channel"' AS BLOB)) OR instr(body, CAST('"kind":"server"' AS BLOB))
			OR instr(body, CAST('"kind":"node"' AS BLOB)) OR instr(body, CAST('"kind":"key"' AS BLOB))
			OR instr(body, CAST('"kind":"part"' AS BLOB))
			OR id IN (SELECT substr(ord, 18) FROM profiles WHERE server = ?1))`,
		before.ID, s.id.Key(), before.Owner, time.Now().Add(-KeepFor).UnixMilli(), again, parked, waiting)
	return err
}

// Unsent returns what the node of a server lacks, our new entries first, and the
// row of each for MarkSent.
func (s *Store) Unsent(server string, limit int) ([]Signed, []int64, error) {
	rows, err := s.db.Query(`SELECT rowid, body, sig FROM entries WHERE server = ? AND unsent AND unsent < ?
		ORDER BY unsent, at LIMIT ?`, server, parked, limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Signed
	var which []int64
	for rows.Next() {
		var row int64
		var v Signed
		if err := rows.Scan(&row, &v.Body, &v.Sig); err != nil {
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
	err = s.db.QueryRow(`SELECT rowid, body FROM entries WHERE server = ? AND unsent AND unsent = ? ORDER BY at DESC LIMIT 1`,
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

// Moved returns the entry that put a server on the node where it is now, or nil if
// it's still where it was created.
func (s *Store) Moved(server string) (*Signed, error) {
	var e Signed
	err := s.db.QueryRow(`SELECT e.body, e.sig FROM servers v JOIN entries e ON e.server = v.id AND e.id = substr(v.node_ord, 18)
		WHERE v.id = ?`, server).Scan(&e.Body, &e.Sig)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &e, err
}

// Left is a room that one of our own servers moved out of.
type Left struct {
	Server, Node string
	Key          []byte // the secret that it used there
	Word         string // the id of the entry that says where it went
	// Alone means that the server has another key now. Whoever still comes with this
	// one is to find nothing else there.
	Alone bool
}

// Uninformed lists the rooms in which word of where a server of ours went has to be
// left, for the first time or again. It gives up on those that we left too long ago.
func (s *Store) Uninformed() ([]Left, error) {
	now := time.Now()
	if _, err := s.db.Exec(`DELETE FROM left_rooms WHERE at < ?`, now.Add(-lookFor).UnixMilli()); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT l.server, l.node, l.key, l.word, l.key IS NOT iif(v.key_n = 0, v.secret, v.key)
		FROM left_rooms l JOIN servers v ON v.id = l.server WHERE l.word <> '' AND l.told < ?`,
		now.Add(-tellAgain).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Left
	for rows.Next() {
		var l Left
		if err := rows.Scan(&l.Server, &l.Node, &l.Key, &l.Word, &l.Alone); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Informed records that word was left in a room.
func (s *Store) Informed(l Left) error {
	_, err := s.db.Exec(`UPDATE left_rooms SET told = ? WHERE server = ? AND node = ? AND key = ? AND word = ?`,
		time.Now().UnixMilli(), l.Server, l.Node, l.Key, l.Word)
	return err
}

// Nodes are the user's own, the one they prefer first.
type Nodes struct {
	List []string `json:"list"`
	// Only means that new servers never go anywhere else.
	Only bool `json:"only"`
}

func (s *Store) Nodes() (n Nodes, err error) {
	value, err := s.setting("nodes")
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
