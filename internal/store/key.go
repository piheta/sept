package store

import (
	"bytes"
	"database/sql"
	"errors"
	"time"

	"github.com/piheta/sept/internal/invite"
)

// The owner of a server can give it a new key, to remove someone or because an
// invite leaked. Everyone else gets a copy that only they can open, and the server
// goes on in another room. Whoever has none stays behind in the old one.

// KeyChange is what an entry says about a new key.
type KeyChange struct {
	invite.Key // without the secret
	// Copies has the secret for each member, sealed for them, by their key.
	Copies map[string][]byte `json:"copies"`
	// Removed is everyone who the owner removed, now or before, and the date of the
	// newest entry of theirs that counts: the last that the owner had. The list of the
	// newest key is the one that counts.
	Removed map[string]int64 `json:"removed,omitempty"`
}

var ErrRemoved = errors.New("you were removed from this server. Ask the owner for a new invite")

// newKey makes the next key of a server of ours, for everyone in it but those in
// Removed.
func (s *Store) newKey(tx *sql.Tx, server string, e Entry) (*KeyChange, error) {
	found, err := s.servers(tx, `WHERE id = ? AND owner = ?`, server, e.Author)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errors.New("only the owner can change this server")
	}
	key, err := invite.NewKey(s.id, server, found[0].Key.N+1, e.SentAt)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT key, coalesce(until, (SELECT max(at) FROM entries WHERE server = m.server AND author = m.key), 0)
		FROM members m WHERE server = ?`, server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	change := &KeyChange{Key: key, Copies: map[string][]byte{}, Removed: map[string]int64{}}
	for rows.Next() {
		var member string
		var last int64
		if err := rows.Scan(&member, &last); err != nil {
			return nil, err
		}
		if _, out := e.Key.Removed[member]; out {
			change.Removed[member] = last
		} else if keys, err := s.handing(server, member); err == nil { // not everything that can sign can agree on a key
			change.Copies[member] = keys.Seal(key.Secret)
		}
	}
	change.Secret = nil
	return change, rows.Err()
}

// handing returns the keys that the owner of a server and a member seal its secret
// with. Both compute the same.
func (s *Store) handing(server, other string) (*invite.Keys, error) {
	agreed, err := s.id.Agree(other)
	if err != nil {
		return nil, err
	}
	keys, err := invite.Derive(invite.Pair(agreed, s.id.Key(), other), "")
	if err != nil {
		return nil, err
	}
	return keys.Handing(server)
}

// rekey applies an entry with a new key. If that removes us, it deletes what we have
// of the server.
func (s *Store) rekey(tx *sql.Tx, server string, e Entry) error {
	found, err := s.servers(tx, `WHERE id = ? AND owner = ?`, server, e.Author)
	if err != nil || len(found) == 0 {
		return err
	}
	old, key, me := found[0], found[0].Key, s.id.Key()
	if key.Replaces(e.Key.Key) {
		return nil
	}
	if e.Key.Replaces(key) {
		key = invite.Key{N: e.Key.N, At: e.Key.At, Sig: e.Key.Sig}
	}
	_, removed := e.Key.Removed[me]
	if removed {
		key.Secret = nil
	} else if len(key.Secret) == 0 { // an invite may have given it to us already
		if keys, err := s.handing(server, e.Author); err == nil {
			key.Secret, _ = keys.Open(e.Key.Copies[me])
		}
		if !key.Valid(server, e.Author) {
			key.Secret = nil
		}
	}
	// If it was an invite, this is the word that was missing. The other rooms are told
	// again, as nothing else may stay there now, see Left.Alone.
	if _, err := tx.Exec(`UPDATE left_rooms SET word = iif(word = '', ?, word), told = 0 WHERE server = ?`, e.ID, server); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE members SET until = NULL WHERE server = ?`, server); err != nil {
		return err
	}
	for member, until := range e.Key.Removed {
		if err := s.remove(tx, server, member, until); err != nil {
			return err
		}
	}
	if removed {
		if err := s.wipe(tx, server); err != nil {
			return err
		}
	}
	return s.useKey(tx, old, key, e)
}

// wipe deletes what we have of a server that we were removed from. Its name stays, to
// say so, and its first secret, for an invite back. That we got no copy of a new key is
// no reason for this: the owner may just not know us.
func (s *Store) wipe(tx *sql.Tx, server string) error {
	for _, table := range []string{"entries", "channels", "messages", "revisions", "reactions", "profiles", "server_parts", "reads", "left_nodes"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE server = ?`, server); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`DELETE FROM members WHERE server = ? AND key <> ?`, server, s.id.Key())
	return err
}

// remove takes a member out of a server, and what they wrote after until.
func (s *Store) remove(tx *sql.Tx, server, member string, until int64) error {
	if _, err := tx.Exec(`INSERT INTO members (server, key, name, until) VALUES (?1, ?2, '', ?3)
		ON CONFLICT DO UPDATE SET until = ?3`, server, member, until); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM entries WHERE server = ? AND author = ? AND at > ?`, server, member, until)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM messages WHERE server = ? AND author = ? AND sent_at > ?`, server, member, until); err != nil {
		return err
	}
	after := Entry{SentAt: until + 1}.order()
	for _, derived := range []string{"revisions WHERE author", "reactions WHERE author", "profiles WHERE key"} {
		if _, err := tx.Exec(`DELETE FROM `+derived+` = ? AND server = ? AND ord > ?`, member, server, after); err != nil {
			return err
		}
	}
	// What that had replaced counts again.
	return s.replay(tx, `SELECT server, id, body FROM entries WHERE server = ? AND author = ?`, server, member)
}

// useKey gives a server another key, and with that another room. e is the entry with
// the key, or only has its date if it came with an invite.
func (s *Store) useKey(tx *sql.Tx, old Server, key invite.Key, e Entry) error {
	if _, err := tx.Exec(`UPDATE servers SET key = ?, key_n = ?, key_at = ?, key_sig = ? WHERE id = ?`,
		key.Secret, key.N, key.At, key.Sig, old.ID); err != nil || bytes.Equal(key.Secret, old.Key.Secret) {
		return err
	}
	// How far we have read in the old room says nothing about the new one.
	if _, err := tx.Exec(`UPDATE servers SET storage = '', cursor = 0 WHERE id = ?`, old.ID); err != nil {
		return err
	}
	return s.leave(tx, old, e)
}

// Adopt takes the key that an invite has for a server we are in already, and tells
// whether that is news.
func (s *Store) Adopt(server string, key invite.Key) (news bool, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		found, err := s.servers(tx, `WHERE id = ?`, server)
		if err != nil || len(found) == 0 {
			return err
		}
		old, newer := found[0], key.Replaces(found[0].Key)
		if !newer && (old.Key.Replaces(key) || !old.Out()) {
			return nil
		}
		if old.Removed {
			if !newer {
				return ErrRemoved
			}
			// They may have let us in again. If not, the entry with this key says so. This is
			// like joining: what others wrote until now doesn't count as unread.
			if _, err := tx.Exec(`UPDATE members SET until = NULL WHERE server = ? AND key = ?`, server, s.id.Key()); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE servers SET joined_at = ? WHERE id = ?`, time.Now().UnixMilli(), server); err != nil {
				return err
			}
		}
		news = true
		return s.useKey(tx, old, key, Entry{SentAt: key.At})
	})
	return news, err
}
