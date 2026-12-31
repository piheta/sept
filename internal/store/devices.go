package store

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/piheta/sept/internal/identity"
)

// A person can have several devices. Each signs with a key of its own, and that is what an
// entry has. Everything else goes by the person: what they write is theirs, whichever
// device they used, and so are their servers.
//
// So every device shows in every server what it takes to know whose it is, as a part of the
// profile. Others can hear that after what the device wrote, and it can say that some of
// that doesn't count. Then settle goes through the server again.

// PartDevice is that part of a profile. It also has what others need to seal something for
// the device.
const PartDevice = "device"

const maxSeal = 4 << 10

// Me is who we are: the person that this device belongs to.
func (s *Store) Me() string { return *s.me.Load() }

// Become makes this device one of someone's. That is only for one that has nothing yet.
func (s *Store) Become(person string) error {
	if err := s.set("person", person); err != nil {
		return err
	}
	s.me.Store(&person)
	return nil
}

// Own is the list of our own devices, which our notes have. It is empty if this is the only
// one we ever had.
func (s *Store) Own() (identity.List, error) { return s.own(s.db) }

func (s *Store) own(db querier) (identity.List, error) {
	var notes string
	err := db.QueryRow(`SELECT id FROM servers WHERE peer = ?`, s.Me()).Scan(&notes)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.List{Person: s.Me()}, nil
	} else if err != nil {
		return identity.List{}, err
	}
	return listOf(db, notes, s.Me())
}

// listsOf returns the lists of those members who have several devices.
func listsOf(db querier, which string, args ...any) (out []identity.List, err error) {
	rows, err := db.Query(`SELECT key, links FROM members WHERE links <> '' AND `+which, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var list identity.List
		var links []byte
		if err := rows.Scan(&list.Person, &links); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(links, &list.Links); err != nil {
			return nil, err
		}
		out = append(out, list)
	}
	return out, rows.Err()
}

func listOf(db querier, server, person string) (identity.List, error) {
	lists, err := listsOf(db, `server = ? AND key = ?`, server, person)
	return append(lists, identity.List{Person: person})[0], err
}

// learn takes over what a list says about someone's devices in a server. That goes for no
// other server: whoever owns one could have his way everywhere. Only what their words say is true
// everywhere. So our chat with them hears it, which may know none of the devices they still have.
func (s *Store) learn(tx *sql.Tx, server string, heard identity.List) error {
	before, err := listOf(tx, server, heard.Person)
	if err != nil {
		return err
	}
	known := before.IDs()
	if !slices.ContainsFunc(heard.IDs(), func(id string) bool { return !slices.Contains(known, id) }) {
		return nil
	}
	if before.Early(heard) {
		return errEarly // others have it too, and it comes again
	}
	err = s.settle(tx, server, heard)
	chats, err2 := s.servers(tx, `WHERE peer = ? AND id <> ?`, heard.Person, server) // one at most, or none if this is it
	heard.Links = slices.DeleteFunc(slices.Clone(heard.Links), func(link identity.Link) bool { return link.Words == nil })
	for _, chat := range chats {
		err = errors.Join(err, s.learn(tx, chat.ID, heard))
	}
	return errors.Join(err, err2)
}

// Learn takes over a list of our own devices, in everything we have.
func (s *Store) Learn(list identity.List) error {
	return s.tx(func(tx *sql.Tx) error {
		all, err := s.servers(tx, ``)
		for _, v := range all {
			if err == nil {
				err = s.learn(tx, v.ID, list)
			}
		}
		return err
	})
}

// relist works out everyone's list again, from all that a server's entries say about them. A
// link that didn't count until now can do so later, so it isn't enough to keep those that did.
func (s *Store) relist(tx *sql.Tx, server string, heard ...identity.List) error {
	lists, err := listsOf(tx, `server = ?`, server) // first, so that nothing changes without a reason
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT content FROM entries WHERE server = ? AND instr(content, CAST('"devices":' AS BLOB)) ORDER BY rowid`, server)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return err
		}
		if c := (content{}); json.Unmarshal(body, &c) == nil && c.Devices != nil {
			lists = append(lists, *c.Devices)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	links := map[string][]identity.Link{}
	for _, list := range append(lists, heard...) {
		links[list.Person] = append(links[list.Person], list.Links...)
	}
	key, err := current(tx, server)
	if err != nil {
		return err
	}
	var said []identity.List
	for _, person := range slices.Sorted(maps.Keys(links)) { // the same for everyone, as a key can name a device for two people
		if list := identity.Settle(person, key.Links, links[person]); len(list.Links) > 0 { // or nothing in it was true
			said = append(said, list)
		}
	}
	for range 2 { // whose a device is can still change with the last list, and the others have to lose it
		for _, list := range said {
			if err := setList(tx, server, list); err != nil {
				return err
			}
		}
	}
	return nil
}

func setList(tx *sql.Tx, server string, list identity.List) error {
	// What isn't on the list in any way never belonged there.
	if _, err := tx.Exec(`UPDATE devices SET until = 0 WHERE server = ? AND person = ?`, server, list.Person); err != nil {
		return err
	}
	on, out := list.Devices()
	for _, device := range slices.AppendSeq(on, maps.Keys(out)) {
		until, removed := out[device]
		// A device belongs to whoever the server's key says, or else to whoever we heard of
		// first. Otherwise a stolen one could still take what it wrote to someone else.
		res, err := tx.Exec(`INSERT INTO devices (server, key, person, until) VALUES (?1, ?2, ?3, ?4)
			ON CONFLICT DO UPDATE SET person = ?3, until = ?4 WHERE person = ?3 OR ?5`,
			server, device, list.Person, sql.NullInt64{Int64: until, Valid: removed}, list.Sure(device))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 { // so our next key doesn't say that it's theirs
			list.Links = slices.DeleteFunc(slices.Clone(list.Links), func(link identity.Link) bool { return link.Add == device })
		}
	}
	links, err := json.Marshal(list.Links)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO members (server, key, name, links) VALUES (?1, ?2, '', ?3) ON CONFLICT DO UPDATE SET links = ?3`,
		server, list.Person, string(links))
	return err
}

// disputed returns the lists that a new key has to name: those from which a device was removed, as
// friends can only disagree on them. There is room for all of them, unless someone means harm.
// Then those count of whom we heard first, and whoever was removed comes last.
func disputed(db querier, server string) (out []identity.List, err error) {
	lists, err := listsOf(db, `server = ?1
		ORDER BY until IS NOT NULL, (SELECT min(rowid) FROM entries WHERE server = ?1 AND person = members.key) NULLS LAST`, server)
	room := maxLinks
	for _, list := range lists {
		if _, removed := list.Devices(); len(removed) > 0 && len(list.Links) <= room {
			out, room = append(out, list), room-len(list.Links)
		}
	}
	return out, err
}

// whose tells in SQL whose the entry e is: the person's that the device belongs to. But it
// is nobody's, and doesn't count, if the device or the person is out, and neither they nor the owner
// have listed it, see keep.go. Nor if we are out, or if it's in a private chat of two others. What a
// removed device told our others in our notes doesn't count at all: they do what it says. @me is who
// we are.
const whose = `(SELECT iif(` + over + `
		AND NOT EXISTS (SELECT 1 FROM kept k WHERE k.server = v.id AND k.id = e.id AND k.who IN (v.owner, ` + person + `) AND NOT ` + isKeep + `)
	OR d.until IS NOT NULL AND v.peer = @me AND instr(e.body, CAST('"kind":"part"' AS BLOB))
	OR v.peer <> '' AND ` + person + ` NOT IN (v.peer, @me)
	OR EXISTS (SELECT 1 FROM members WHERE server = v.id AND key = @me AND until IS NOT NULL), '', ` + person + `)
	FROM servers v LEFT JOIN devices d ON d.server = v.id AND d.key = e.author LEFT JOIN members m ON m.server = v.id AND m.key = ` + person + `
	WHERE v.id = e.server)`

const person = `coalesce(d.person, e.author)`

// whose does that for something that isn't in the database. The last two are nil if it's no entry.
// Everything that comes in goes through this, so it's prepared once.
func (s *Store) whose(db querier, server, device string, at int64, id any, body []byte) (person string, err error) {
	stmt, err := s.db.stmt(`SELECT ` + whose + ` FROM (SELECT @server AS server, @device AS author, @at AS at, @id AS id, @body AS body) e`)
	if err != nil {
		return "", err
	}
	if tx, ok := db.(*sql.Tx); ok {
		stmt = tx.Stmt(stmt)
	}
	err = stmt.QueryRow(sql.Named("server", server), sql.Named("device", device), sql.Named("at", at), sql.Named("id", id), sql.Named("body", body),
		sql.Named("me", s.Me())).Scan(&person)
	return person, err
}

// Person returns whose a device in a server is, or "" if they removed it.
func (s *Store) Person(server, device string) (person string, err error) {
	err = s.db.QueryRow(`SELECT coalesce((SELECT iif(until IS NULL, person, '') FROM devices WHERE server = ?1 AND key = ?2), ?2)`,
		server, device).Scan(&person)
	return person, err
}

// settle is for after we heard something about people's devices in a server, or it got another
// key. That can change whose its entries are, and which of them count. If it does, all the
// tables that come from them are made again. Nothing is lost, as entries that don't count may
// do so again. And what anyone read stays read, as messages keep their place.
func (s *Store) settle(tx *sql.Tx, server string, heard ...identity.List) error {
	args := []any{sql.Named("server", server), sql.Named("me", s.Me())}
	changed := false
	again := func(which string) (news bool, err error) {
		res, err := tx.Exec(`UPDATE entries AS e SET person = `+whose+` WHERE server = @server AND `+which+` AND person <> `+whose, args...)
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		changed = changed || n > 0
		return n > 0, err
	}
	// A key names links, and those decide which key counts. Someone who means harm could have
	// that go round in circles, in a server of their own.
	for range 3 {
		if err := s.relist(tx, server, heard...); err != nil {
			return err
		}
		// Someone seen here before we knew whose device that is was taken for one more person.
		if _, err := tx.Exec(`DELETE FROM members WHERE server = @server
			AND key IN (SELECT key FROM devices WHERE server = @server AND person <> key)`, args...); err != nil {
			return err
		}
		// Lists of what stays decide about each other, and then about the rest. So they come first, until nothing
		// changes. That ends, as none can decide about one that decides about it, see the view closed.
		news, err := true, error(nil)
		for news && err == nil {
			news, err = again(isKeep)
		}
		if err == nil {
			_, err = again(`TRUE`)
		}
		if err != nil {
			return err
		}
		rekeyed := false
		if err := each(tx, server, isKey, func(e Entry) error {
			counts, err := s.rekey(tx, server, e)
			rekeyed = rekeyed || counts
			return err
		}); err != nil {
			return err
		}
		if !rekeyed {
			break
		}
	}
	if !changed {
		return nil
	}
	for _, query := range []string{
		`DELETE FROM messages WHERE server = @server AND id IN (SELECT id FROM entries WHERE server = @server AND person = '')`,
		`UPDATE messages AS m SET author = e.person FROM entries e WHERE m.server = @server AND e.server = m.server AND e.id = m.id`,
		`DELETE FROM revisions WHERE server = @server`,
		`DELETE FROM reactions WHERE server = @server`,
		`DELETE FROM profiles WHERE server = @server`,
		// The server goes back if it shouldn't have moved.
		`UPDATE servers SET node = home, node_ord = '', storage = '', cursor = 0 WHERE id = @server
			AND EXISTS (SELECT 1 FROM entries WHERE server = @server AND id = substr(node_ord, 18) AND person = '')`,
	} {
		if _, err := tx.Exec(query, args...); err != nil {
			return err
		}
	}
	return s.replay(tx, server, `TRUE`)
}

// ShowDevice writes to a server's history what others have to know about this device, unless
// that is there already.
func (s *Store) ShowDevice(server string) error {
	name, err := s.Name()
	list, err2 := s.Own()
	if err := errors.Join(err, err2); err != nil {
		return err
	}
	e := Entry{Kind: KindProfile, Type: PartDevice, Name: name, Seal: s.id.SealKey()}
	if len(list.Links) > 0 {
		e.Devices = &list
	}
	var shown bool
	if err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM profiles WHERE server = ? AND key = ? AND part = ? AND value = ?)`,
		server, s.id.Key(), PartDevice, deviceID(e)).Scan(&shown); err != nil || shown {
		return err
	}
	_, err = s.Append(server, e)
	return err
}

// deviceID stands for what an entry says about a device.
func deviceID(e Entry) string {
	list, _ := json.Marshal(e.Devices) // it was read from JSON, or will be written as such
	sum := sha256.Sum256(append(bytes.Clone(e.Seal), list...))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}
