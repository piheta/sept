package store

import (
	"database/sql"
	"errors"
	"math"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// A private chat is a server of two. Nobody owns it, so it has no name and only the one
// channel that addPeer puts in, and nobody can be removed. Whoever starts it makes its first
// key, and either can make the next one. The other person learns about it from a knock in a
// server the two share.
//
// Up to 0.8, both computed its secret from the keys that they sign with. Such a chat keeps
// its id, and gets a key as soon as the other person's app can read that, see Stale.
//
// A chat with ourselves holds notes. As long as we have one device, it has no node, and what we
// write there never leaves that: append doesn't mark it as unsent. For more see own.go.

// ChatChannel is the channel of every private chat. No entry says so, and chatChannel puts it
// there in SQL.
const (
	ChatChannel = "chat"
	chatChannel = `INSERT OR IGNORE INTO parts (server, counts, part, at, id, person, needs, value)
		SELECT id, 1, '` + partChannel + ChatChannel + `', 0, '', '', '', '{"name":"","kind":"text"}' FROM servers `
)

// AddChat starts a private chat with someone on a node, and returns its id. They will hear
// of it in the server knock.
func (s *Store) AddChat(peer, node, knock string) (id string, err error) {
	id = invite.Chat(s.Me(), peer)
	return id, s.tx(func(tx *sql.Tx) error {
		if err := s.addServer(tx, Server{ID: id, Node: node, Peer: peer, Knock: knock}); err != nil {
			return err
		}
		_, err := s.append(tx, id, Entry{Kind: KindKey, Key: &KeyChange{}})
		return err
	})
}

// addPeer makes a new server the private chat with someone, and returns what others know
// about their devices.
func (s *Store) addPeer(tx *sql.Tx, v Server) ([]identity.List, error) {
	if _, err := tx.Exec(`INSERT OR IGNORE INTO members (server, key, name) VALUES (?1, ?2,
		coalesce((SELECT name FROM members WHERE key = ?2 AND name <> '' ORDER BY until IS NULL DESC LIMIT 1), ''))`, v.ID, v.Peer); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(chatChannel+`WHERE id = ?`, v.ID); err != nil {
		return nil, err
	}
	if !v.Request {
		if _, err := tx.Exec(`DELETE FROM declined WHERE key = ?`, v.Peer); err != nil {
			return nil, err
		}
	}
	return listsOf(tx, `key = ?`, v.Peer)
}

// unheard makes room for the chat that someone else has with us. If they don't know of ours yet, it
// goes if it's empty, or if theirs is still from 0.8. Then what we wrote in ours is returned. That
// can be long after 0.8: whoever declined the first message there had no chat any more, but the
// other did.
func (s *Store) unheard(tx *sql.Tx, v Server) (again []Entry, err error) {
	found, err := s.servers(tx, `WHERE peer = ? AND peer <> ?1 AND knock <> '' AND (id <> ? OR `+latest+` = 0)`, v.Peer, v.ID)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	messages, err := s.Messages(found[0].ID, ChatChannel, "", math.MaxInt)
	name, err2 := s.Name()
	if err := errors.Join(err, err2); err != nil {
		return nil, err
	}
	for _, m := range messages {
		if m.Key != s.Me() { // they do know of it, and nobody can have us say what they wrote
			return nil, invite.ErrInvalid
		}
		again = append(again, Entry{Kind: KindText, Channel: ChatChannel, Name: name, Text: m.Text, Files: m.Files})
	}
	_, err = tx.Exec(`DELETE FROM servers WHERE id = ?`, found[0].ID)
	return again, err
}

// Accept answers a request: from now on the chat is like one we started.
func (s *Store) Accept(chat string) error {
	_, err := s.db.Exec(`UPDATE servers SET request = 0 WHERE id = ? AND peer <> ''`, chat)
	return err
}

// Decline forgets a chat that someone else started, and ignores them from now on.
func (s *Store) Decline(chat string) error {
	return s.tx(func(tx *sql.Tx) error {
		var peer string
		if err := tx.QueryRow(`SELECT peer FROM servers WHERE id = ? AND peer <> ''`, chat).Scan(&peer); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO declined (key) VALUES (?)`, peer); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM servers WHERE id = ?`, chat)
		return err
	})
}

func (s *Store) Declined(key string) (bool, error) {
	var found bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM declined WHERE key = ?)`, key).Scan(&found)
	return found, err
}

// SetKnock records where the other person of a chat is told about it, or "" once
// they know. knocked says whether that server's node has the knock.
func (s *Store) SetKnock(chat, via string, knocked bool) error {
	_, err := s.db.Exec(`UPDATE servers SET knock = ?, knocked = ? WHERE id = ?`, via, knocked, chat)
	return err
}

// SetOffer records the node that the other person uses for a chat, while we haven't
// agreed to it, or "" once that is settled.
func (s *Store) SetOffer(chat, node string) error {
	_, err := s.db.Exec(`UPDATE servers SET offer = ? WHERE id = ?`, node, chat)
	return err
}

// MoveChat puts a chat on another node, which then gets our part of it. The two
// people may have started it on different nodes at the same time.
func (s *Store) MoveChat(chat, node string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE servers SET node = ?, storage = '', cursor = 0, offer = '' WHERE id = ? AND peer <> ''`,
			node, chat); err != nil {
			return err
		}
		return s.bring(tx, chat, false)
	})
}

// Shared lists the servers that we and the person with this key are in, those
// we joined first first. Private chats aren't among them.
func (s *Store) Shared(key string) ([]string, error) {
	rows, err := s.db.Query(`SELECT v.id FROM servers v JOIN members m ON m.server = v.id AND m.key = ? AND m.until IS NULL
		WHERE v.peer = '' AND (v.key_n = 0 OR v.key IS NOT NULL) ORDER BY v.joined_at, v.id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// latest is when the newest message in the chat v was sent, in SQL, or 0 if there is none.
const latest = `coalesce((SELECT m.sent_at FROM shown m WHERE m.server = v.id AND m.channel = '` + ChatChannel + `' ORDER BY m.sent_at DESC LIMIT 1), 0)`

func (s *Store) Latest(chat string) (at int64, err error) {
	err = s.db.QueryRow(`SELECT `+latest+` FROM (SELECT ? AS id) v`, chat).Scan(&at)
	return at, err
}
