package store

import (
	"database/sql"
	"errors"
	"time"
)

// A private chat is a server of two, whose secret both compute from their keys
// (invite.Pair). Nobody owns it, so it has no name and only the one channel that
// AddChat puts in, and it stays on the node where it started. The other person
// learns about it from a knock in a server the two share.
//
// A chat with ourselves holds notes. It has no node, and what we write there
// never leaves this device: Append doesn't mark it as unsent.

// ChatChannel is the channel of every private chat.
const ChatChannel = "chat"

// AddChat stores a private chat with v.Peer, who is called name. Peer, Node,
// Secret, Request and Knock are taken from v.
func (s *Store) AddChat(v Server, name string) error {
	me, err := s.Name()
	if err != nil {
		return err
	}
	if v.Peer == "" || v.Owner != "" {
		return errors.New("not a private chat")
	}
	return s.tx(func(tx *sql.Tx) error {
		// Everything in it counts as new, also what came before we knew about it.
		res, err := tx.Exec(`INSERT OR IGNORE INTO servers (id, name, node, owner, secret, joined_at, peer, request, knock)
			VALUES (?, '', ?, '', ?, 0, ?, ?, ?)`, v.ID, v.Node, v.Secret, v.Peer, v.Request, v.Knock)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrAlreadyJoined
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO members (server, key, name) VALUES (?1, ?2, ?3), (?1, ?4, ?5)`,
			v.ID, s.id.Key(), me, v.Peer, name); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO channels (server, id, ord, name, kind, created) VALUES (?, ?, '', '', 'text', 0)`,
			v.ID, ChatChannel); err != nil {
			return err
		}
		if !v.Request {
			_, err = tx.Exec(`DELETE FROM declined WHERE key = ?`, v.Peer)
		}
		return err
	})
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
		_, err := tx.Exec(`UPDATE entries SET unsent = CASE
				WHEN instr(body, CAST('"kind":"text"' AS BLOB)) AND instr(body, CAST('"files":' AS BLOB)) THEN ?3
				ELSE ?4 END
			WHERE server = ?1 AND author = ?2 AND unsent <> ?5 AND at > ?6`,
			chat, s.id.Key(), parked, again, waiting, time.Now().Add(-KeepFor).UnixMilli())
		return err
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

// Latest returns when the newest message in a server was sent, or 0 if there is
// none.
func (s *Store) Latest(server string) (int64, error) {
	var at int64
	err := s.db.QueryRow(`SELECT coalesce(max(m.sent_at), 0) FROM messages m WHERE m.server = ?1
		AND NOT EXISTS (SELECT 1 FROM revisions x WHERE x.server = m.server AND x.message = m.id
			AND x.author = m.author AND x.text IS NULL)`, server).Scan(&at)
	return at, err
}

// Wrote tells whether we have written any message in a server.
func (s *Store) Wrote(server string) (bool, error) {
	var found bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM messages WHERE server = ? AND author = ?)`, server, s.id.Key()).Scan(&found)
	return found, err
}
