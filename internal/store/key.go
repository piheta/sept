package store

import (
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// The owner of a server can give it a new key, to remove someone or because an
// invite leaked. Everyone else gets a copy that only they can open, and the server
// goes on in another room. Whoever has none stays behind in the old one. A private chat
// has no owner, so either of the two can.

// KeyChange is what an entry says about a new key.
type KeyChange struct {
	invite.Key // without the secret
	// Copies has the secret, sealed for each device of everyone who gets it, by its key.
	Copies map[string][]byte `json:"copies,omitempty"`
	// Removed is everyone who the owner removed, now or before, and until which date their
	// entries count while there is no list yet of what stays, see keep.go. The newest key counts.
	Removed map[string]int64 `json:"removed,omitempty"`
	// Links are the changes to people's devices that whoever made this goes by. So everyone
	// in the server ends up with the same devices, see identity.Settle.
	Links []string `json:"links,omitempty"`
}

// These leave room in an entry for everyone who was removed. So nobody can fill up a server until
// its key can't be replaced any more: whoever came first gets the copies. The longest list that
// someone can have takes little more than half of the links.
const (
	maxCopies = 150
	maxLinks  = 2200
)

var ErrRemoved = errors.New("the owner removed you from this server")

// purpose is what a copy is sealed for, so that nobody can pass it off as another.
func purpose(server string, n int) string { return fmt.Sprintf("sept-key-v2 %s %d", server, n) }

// rekeys finds a server if someone can give it a new key, in SQL.
const rekeys = `WHERE id = ? AND (owner = ? OR peer <> '')`

// newKey makes the next key of a server of ours, for everyone in it but those in
// Removed. If that is nil, those stay out who are out now.
func (s *Store) newKey(tx *sql.Tx, server string, e Entry) (*KeyChange, error) {
	found, err := s.servers(tx, rekeys, server, e.Author)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, errors.New("only the owner can change this server")
	}
	key, err := invite.NewKey(s.id, server, found[0].Owner, found[0].Key.N+1, e.SentAt)
	if err != nil {
		return nil, err
	}
	change := &KeyChange{Key: key, Copies: map[string][]byte{}, Removed: map[string]int64{}}
	change.Secret = nil
	in := map[string]bool{e.Author: true}
	// Something of theirs may still be on its way to us, or others have more of it. So it all counts until we list what
	// stays. Another device of ours can have done that already, which says nothing, as they weren't out yet. This has a
	// later date than all that ours wrote, see date.
	rows, err := tx.Query(`SELECT key, name <> '', until IS NOT NULL,
			coalesce(until, max(?2, coalesce((SELECT max(at) FROM entries WHERE server = m.server AND person = m.key), 0)))
		FROM members m WHERE server = ?1`, server, e.SentAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var member string
		var named, out bool
		var last int64
		if err := rows.Scan(&member, &named, &out, &last); err != nil {
			return nil, err
		}
		if e.Key.Removed != nil {
			_, out = e.Key.Removed[member]
		}
		if out && member == e.Author {
			return nil, errors.New("the owner can't be removed")
		} else if out {
			change.Removed[member] = last
		} else if named || member == found[0].Peer { // the owner doesn't see the others, so they get nothing
			in[member] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	gone, err := forgotten(tx, found[0])
	lists, err2 := disputed(tx, server)
	seals, err3 := s.seals(tx, server)
	all, err4 := listsOf(tx, `server = ?`, server)
	if err := errors.Join(err, err2, err3, err4); err != nil {
		return nil, err
	}
	for person, until := range gone {
		change.Removed[person], in[person] = until, false
	}
	for _, list := range lists {
		change.Links = append(change.Links, list.IDs()...)
	}
	byWords := map[string]bool{} // they get a copy even if a thief filled the list before
	for _, list := range all {
		for _, link := range list.Links {
			byWords[link.Add] = byWords[link.Add] || link.Words != nil
		}
	}
	copies := map[string]int{}
	for _, d := range seals {
		if !in[d.person] || copies[d.person] >= identity.MaxDevices && !byWords[d.key] || len(change.Copies) == maxCopies {
			continue
		}
		if box, err := identity.SealFor(d.seal, purpose(server, key.N), key.Secret); err == nil { // it may be of a kind that we don't know
			change.Copies[d.key] = box
			copies[d.person]++
		}
	}
	if found[0].Peer != "" && copies[found[0].Peer] == 0 {
		var name string
		err := tx.QueryRow(`SELECT name FROM members WHERE server = ? AND key = ?`, server, found[0].Peer).Scan(&name)
		return nil, cmp.Or(err, fmt.Errorf("%s has to open Sept once before you can write to them", name))
	}
	return change, nil
}

// sealed is what to seal something for a device with.
type sealed struct {
	key, person string
	seal        []byte
}

// seals returns that for this device, and for everyone in a server whose apps have shown it
// anywhere. Those of whom we heard first come first, as a date could be made up.
func (s *Store) seals(db querier, server string) ([]sealed, error) {
	out := []sealed{{s.id.Key(), s.Me(), s.id.SealKey()}}
	rows, err := db.Query(`SELECT d.key, d.person, p.data, max(p.ord) FROM (
			SELECT key, person, rowid AS n FROM devices WHERE server = ?1 AND until IS NULL
			UNION ALL SELECT key, key, 0 FROM members WHERE server = ?1 AND key NOT IN (SELECT key FROM devices WHERE server = ?1)) d
		JOIN profiles p ON p.key = d.key AND p.part = ?2 WHERE d.key <> ?3 GROUP BY d.key
		ORDER BY (SELECT min(rowid) FROM entries WHERE server = ?1 AND person = d.person) NULLS LAST, d.n`,
		server, PartDevice, s.id.Key())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d sealed
		var ord string
		if err := rows.Scan(&d.key, &d.person, &d.seal, &ord); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Seals returns what to seal something with for the other person of a chat, by the key of each
// of their devices.
func (s *Store) Seals(v Server) (map[string][]byte, error) {
	out := map[string][]byte{}
	all, err := s.seals(s.db, v.ID)
	for _, d := range all {
		if d.person == v.Peer {
			out[d.key] = d.seal
		}
	}
	return out, err
}

// rekey applies an entry with a new key, and tells whether that counts. If it removes us, it
// deletes what we have of the server. Otherwise settle has to follow.
func (s *Store) rekey(tx *sql.Tx, server string, e Entry) (counts bool, err error) {
	found, err := s.servers(tx, rekeys+` AND key_ord <> ?`, server, e.Author, e.order())
	if err != nil || len(found) == 0 || e.Key.Maker(found[0].Owner) != e.Device {
		return false, err
	}
	old, key, me := found[0], found[0].Key, s.Me()
	if old.Peer != "" {
		e.Key.Removed = nil // that's only for owners
	}
	if _, self := e.Key.Removed[e.Author]; self {
		return false, nil
	}
	if !e.Key.Same(key) { // or we have it from an invite
		if counts, err = follows(tx, old, e.Key.Key); err != nil || !counts {
			return false, err
		}
		key = e.Key.Key
	}
	_, removed := e.Key.Removed[me]
	if removed {
		key.Secret = nil
	} else if len(key.Secret) == 0 {
		key.Secret, _ = s.id.Unseal(purpose(server, key.N), e.Key.Copies[s.id.Key()])
		if !key.Valid(server, old.Owner) {
			key.Secret = nil
		}
		if len(key.Secret) == 0 && old.Peer != "" {
			return false, nil // they will knock, and we don't go anywhere until then
		}
	}
	if _, err := tx.Exec(`UPDATE members SET until = NULL WHERE server = ?`, server); err != nil {
		return false, err
	}
	for member, until := range e.Key.Removed {
		if _, err := tx.Exec(`INSERT INTO members (server, key, name, until) VALUES (?1, ?2, '', ?3)
			ON CONFLICT DO UPDATE SET until = ?3`, server, member, until); err != nil {
			return false, err
		}
	}
	if err := s.useKey(tx, old, key, e); err != nil || !removed {
		return true, err
	}
	return true, s.wipe(tx, server)
}

// after tells in SQL whether a date is after a device was removed from a server.
const after = `coalesce(? > (SELECT until FROM devices WHERE server = ? AND key = ?), FALSE)`

// follows tells whether a key counts instead of the one that a server has. Whoever has a stolen
// device can choose the number and the date of what it makes. So whatever was made after that was
// removed counts instead.
func follows(tx *sql.Tx, v Server, key invite.Key) (yes bool, err error) {
	var newer, older bool
	err = tx.QueryRow(`SELECT `+after+`, `+after, key.At, v.ID, v.Key.Maker(v.Owner), v.Key.At, v.ID, key.Maker(v.Owner)).Scan(&newer, &older)
	return newer || !older && key.Replaces(v.Key), err
}

// wipe deletes what we have of a server that we were removed from. Its name stays, to
// say so, its first secret, for an invite back, and what we are in it. That we got no copy
// of a new key is no reason for this: the owner may just not know us.
func (s *Store) wipe(tx *sql.Tx, server string) error {
	if _, err := tx.Exec(`UPDATE servers AS v SET name = p.value FROM now p WHERE v.id = ?1 AND p.server = ?1 AND p.part = 'server'`, server); err != nil {
		return err
	}
	// Should the owner let us in again, we begin anew.
	if _, err := tx.Exec(`UPDATE servers SET unsure = ?, new = 1, had = 0 WHERE id = ?`, time.Now().UnixMilli(), server); err != nil {
		return err
	}
	for _, table := range []string{"entries", "keeps", "messages", "revisions", "reactions", "profiles", "parts", "reads"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE server = ?`, server); err != nil {
			return err
		}
	}
	for _, others := range []string{"devices WHERE person", "members WHERE key", "links WHERE person"} {
		if _, err := tx.Exec(`DELETE FROM `+others+` <> ? AND server = ?`, s.Me(), server); err != nil {
			return err
		}
	}
	return nil
}

// useKey gives a server another key, and with that another room. e is the entry with
// the key, or only has its date if it came with an invite.
func (s *Store) useKey(tx *sql.Tx, old Server, key invite.Key, e Entry) error {
	if _, err := tx.Exec(`UPDATE servers SET key = ?, key_n = ?, key_at = ?, key_by = ?, key_sig = ?, key_ord = iif(? = '', '', ?) WHERE id = ?`,
		key.Secret, key.N, key.At, key.By, key.Sig, e.ID, e.order(), old.ID); err != nil {
		return err
	}
	// The other rooms are told again, as nothing else may stay there now, see Left.Alone.
	if _, err := tx.Exec(`UPDATE left_rooms SET told = 0 WHERE server = ?`, old.ID); err != nil || bytes.Equal(key.Secret, old.Key.Secret) {
		return err
	}
	// How far we have read in the old room says nothing about the new one.
	if _, err := tx.Exec(`UPDATE servers SET storage = '', cursor = 0 WHERE id = ?`, old.ID); err != nil {
		return err
	}
	return s.leave(tx, old, e)
}

// current returns the change that gave a server its key, or an empty one if that came with an invite.
func current(db querier, server string) (KeyChange, error) {
	var body []byte
	e := Entry{Key: &KeyChange{}}
	err := db.QueryRow(`SELECT body FROM servers v JOIN entries e ON e.server = v.id AND e.id = substr(v.key_ord, 18) WHERE v.id = ?`,
		server).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return *e.Key, nil
	}
	if err == nil {
		err = json.Unmarshal(body, &e)
	}
	return *e.Key, err
}

// forgotten returns whom the key of a server lets in, although another one of the same number removed them. Two of
// the owner's devices made those before either heard of the other, and removing someone is final.
func forgotten(db querier, v Server) (map[string]int64, error) {
	key, err := current(db, v.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	return out, each(db, v.ID, isKey, func(e Entry) error {
		var late bool // whether its device was out before the other one was made, see follows
		if err := db.QueryRow(`SELECT `+after, v.Key.At, v.ID, e.Device).Scan(&late); err != nil || late || e.Author != v.Owner || e.Key.N != v.Key.N {
			return err
		}
		for person, until := range e.Key.Removed {
			if _, known := key.Removed[person]; !known && person != v.Owner {
				out[person] = until
			}
		}
		return nil
	})
}

// Stale lists the servers and chats for which we have to make a new key: someone in them has
// removed a device since the last one was made, which still has that. Or we removed someone who has
// it, see forgotten. In a chat, everyone does this for devices of their own. Our notes come last: once
// our other devices read there that one was removed, they make the keys that are still missing. If a
// key came with an invite, we wait for its entry, but not if a device made it that is out: a thief
// wouldn't show that to us.
//
// A chat from 0.8 has none at first. The person whose id comes first makes it, or the one who
// started the chat, if the other doesn't know of it.
func (s *Store) Stale() (out []string, err error) {
	me := s.Me()
	ours, err := s.servers(s.db, `WHERE owner = ?1 AND key_n = 0 OR peer <> '' AND key_n = 0 AND (?1 < peer OR knock <> '')
		OR (owner = ?1 OR peer <> '') AND key_n > 0 AND (key_ord <> '' OR EXISTS (SELECT 1 FROM devices d
			WHERE d.server = v.id AND d.key = iif(key_by = '', owner, key_by) AND d.until IS NOT NULL)) ORDER BY peer = ?1`)
	if err != nil {
		return nil, err
	}
	for _, v := range ours {
		if v.Peer != "" && v.Key.N == 0 {
			if seals, err := s.Seals(v); err != nil {
				return nil, err
			} else if len(seals) > 0 {
				out = append(out, v.ID)
			}
			continue
		}
		key, err := current(s.db, v.ID)
		lists, err2 := disputed(s.db, v.ID)
		by, err3 := s.Person(v.ID, v.Key.Maker(v.Owner))
		gone, err4 := forgotten(s.db, v)
		if err := errors.Join(err, err2, err3, err4); err != nil {
			return nil, err
		}
		known := key.Links
		if by == "" {
			known = nil // it could also say that it goes by the removal
		}
		// Whoever has a stolen device can make a key without an entry, and then nothing here is from it.
		stale := by == "" && v.Key.Maker(v.Owner) != s.id.Key() || len(gone) > 0
		for _, list := range lists {
			for _, link := range list.Links {
				if stale || link.Remove == "" || v.Peer != "" && list.Person != me || slices.Contains(known, link.ID(list.Person)) {
					continue
				}
				// It counts if they were there when they removed it, or if it was.
				if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM members m JOIN entries e ON e.server = m.server
					AND e.person IN (m.key, '') AND (e.author = ?4 OR e.person = m.key AND e.at <= ?3)
					WHERE m.server = ?1 AND m.key = ?2 AND m.until IS NULL AND m.name <> '')`, v.ID, list.Person, list.KnownBy(link), link.Remove).Scan(&stale); err != nil {
					return nil, err
				}
			}
		}
		if stale {
			out = append(out, v.ID)
		}
	}
	return out, nil
}
