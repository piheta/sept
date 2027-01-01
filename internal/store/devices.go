package store

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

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
		list.Links = identity.Stored(list.Links)
		out = append(out, list)
	}
	return out, rows.Err()
}

func listOf(db querier, server, person string) (identity.List, error) {
	lists, err := listsOf(db, `server = ? AND key = ?`, server, person)
	return append(lists, identity.List{Person: person})[0], err
}

// Arrival is an entry that came in, and is from who it says, see Open.
type Arrival struct {
	Entry
	// About is someone whose list of devices may be another one because of it, or empty.
	About string
	// Live tells whether it may be worth a notification, and is only for the app.
	Live    bool
	signed  Signed
	said    identity.List // what is true of Devices
	refused error         // see Hear
}

// Open checks an entry that came in. After that comes Hear for all that came with it, and then Add for each.
func (s *Store) Open(server string, signed Signed) (v *Arrival, err error) {
	v = &Arrival{signed: signed}
	if v.Entry, err = open(server, signed); err != nil {
		return v, err
	}
	if v.SentAt > time.Now().Add(maxAhead).UnixMilli() {
		return v, errEarly
	}
	if v.Devices == nil {
		return v, nil
	}
	var news identity.List
	if v.said, news, err = unheard(s.db, server, *v.Devices); err != nil {
		return v, err
	}
	matter, err := matters(s.db, server, news)
	if matter {
		v.About = news.Person
	}
	return v, err
}

// Size is how much there is to an entry.
func (v *Arrival) Size() int { return v.signed.Size() }

// Hear takes over what entries say about one person's devices, before they are added. It's one piece of work, however
// many there are.
func (s *Store) Hear(server string, came ...*Arrival) {
	all := identity.List{Person: came[0].Devices.Person}
	for _, v := range came {
		all.Links = append(all.Links, v.said.Links...)
	}
	var early map[string]bool
	err := s.tx(func(tx *sql.Tx) error {
		var in bool
		err := tx.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM members WHERE server = id AND key = ? AND until IS NOT NULL) FROM servers WHERE id = ?`,
			s.Me(), server).Scan(&in)
		if err != nil || !in {
			return err
		}
		early, err = s.learn(tx, server, all)
		return err
	})
	for _, v := range came {
		if v.refused = err; err == nil && slices.ContainsFunc(v.said.IDs(), func(id string) bool { return early[id] }) {
			v.refused = errEarly
		}
	}
}

// learn takes over what a list says about someone's devices in a server, and returns what is too early for that.
// It goes for no other server: whoever owns one could have his way everywhere. Only what their words say is true
// everywhere. So our chat with them hears it, which may know none of the devices they still have.
func (s *Store) learn(tx *sql.Tx, server string, heard identity.List) (early map[string]bool, err error) {
	news, early, err := takeIn(tx, server, heard)
	if err != nil || len(news.Links) == 0 {
		return early, err
	}
	matter, err := matters(tx, server, news)
	if err == nil && matter {
		err = s.settleFor(tx, server, heard.Person, false)
	}
	heard.Links = slices.DeleteFunc(slices.Clone(heard.Links), func(link identity.Link) bool { return link.Words == nil })
	if err != nil || len(heard.Links) == 0 {
		return early, err
	}
	chats, err := s.servers(tx, `WHERE peer = ? AND id <> ?`, heard.Person, server) // one at most, or none if this is it
	for _, chat := range chats {
		_, err = s.learn(tx, chat.ID, heard)
	}
	return early, err
}

// takeIn keeps what a list says that is true, and that nobody has said in a server yet. What can't count for now isn't
// kept: others have it too, and it comes again.
func takeIn(tx *sql.Tx, server string, heard identity.List) (news identity.List, early map[string]bool, err error) {
	all, news, err := unheard(tx, server, heard)
	if err != nil || len(news.Links) == 0 {
		return news, nil, err
	}
	before, err := listOf(tx, server, heard.Person)
	if err != nil {
		return news, nil, err
	}
	early = map[string]bool{}
	for _, id := range before.Early(all).IDs() {
		early[id] = true
	}
	news.Links = slices.DeleteFunc(news.Links, func(link identity.Link) bool { return early[link.ID(news.Person)] })
	return news, early, remember(tx, server, news)
}

// unheard returns what is true of a list, and what of that nobody has said in a server yet. A link is true if whoever
// it's from did sign it, so nobody can say anything in someone else's name.
func unheard(db querier, server string, heard identity.List) (all, news identity.List, err error) {
	if !identity.ValidKey(heard.Person) {
		return all, news, nil // nobody can be on that
	}
	var known []identity.Link
	err = find(db, &known, `SELECT json_group_array(json(link)) FROM links WHERE server = ? AND id IN (SELECT value FROM json_each(?))`, server, asJSON(heard.IDs()))
	all, news = heard.Valid(identity.Stored(known))
	return all, news, err
}

// remember keeps what is news.
func remember(tx *sql.Tx, server string, news identity.List) error {
	for _, link := range news.Links {
		if _, err := tx.Exec(`INSERT INTO links (server, id, person, by, adds, link) VALUES (?, ?, ?, ?, ?, ?)`,
			server, link.ID(news.Person), news.Person, link.By, link.Add, asJSON(link)); err != nil {
			return err
		}
	}
	return nil
}

// matters tells whether something new can change someone's list. Only what their devices say can, with all that these
// ever added. Others can say as much about them as they like.
func matters(db querier, server string, news identity.List) (yes bool, err error) {
	if len(news.Links) == 0 {
		return false, nil
	}
	by := []string{}
	for _, link := range news.Links {
		by = append(by, link.By)
	}
	const most = 2 * identity.MaxAdds // nobody has that many, unless they mean harm
	// Of each device this looks at no more than listFrom does. Or whoever says a lot makes it slow, and nobody counts that time.
	err = db.QueryRow(`WITH RECURSIVE theirs (key) AS (SELECT ?2 UNION SELECT key FROM devices WHERE server = ?1 AND person = ?2
			UNION SELECT value FROM theirs, json_each((SELECT json_group_array(adds) FROM (SELECT adds FROM links
				WHERE server = ?1 AND person = ?2 AND by = theirs.key AND (adds = '') = 0 ORDER BY rowid LIMIT ?5))) LIMIT ?4)
		SELECT (SELECT count(*) FROM theirs) = ?4 OR EXISTS (SELECT 1 FROM json_each(?3) WHERE value IN theirs)`,
		server, news.Person, asJSON(by), most, identity.MaxAdds).Scan(&yes)
	return yes, err
}

// note keeps what is true of a list that someone chose to trust, or that we have anyway.
func note(tx *sql.Tx, server string, list identity.List) error {
	_, news, err := unheard(tx, server, list)
	if err != nil {
		return err
	}
	return remember(tx, server, news)
}

// Learn takes over a list of our own devices, in everything we have.
func (s *Store) Learn(list identity.List) error {
	return s.tx(func(tx *sql.Tx) error {
		all, err := s.servers(tx, ``)
		for _, v := range all {
			if err == nil {
				var early map[string]bool
				if early, err = s.learn(tx, v.ID, list); len(early) > 0 {
					err = errEarly
				}
			}
		}
		return err
	})
}

// relearn does that with everything that is in a server already, for a database from before there were links.
func relearn(tx *sql.Tx, server string) error {
	lists, err := listsOf(tx, `server = ?`, server)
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
	for _, list := range lists {
		if err := note(tx, server, list); err != nil {
			return err
		}
	}
	return nil
}

// relist works out some people's lists again, from all that was ever said about them in a server. A
// link that didn't count until now can do so later, so it isn't enough to keep those that did. It returns
// those people, with any others who may have one of the same devices, and the devices that this changes.
func relist(tx *sql.Tx, server string, people ...string) (all, changed []string, err error) {
	key, err := current(tx, server)
	if err != nil {
		return nil, nil, err
	}
	var links []struct{ ID, Person, Adds string }
	if err := find(tx, &links, `SELECT json_group_array(json_object('ID', id, 'Person', person, 'Adds', adds)) FROM links
		WHERE server = ? AND id IN (SELECT value FROM json_each(?))`, server, asJSON(key.Links)); err != nil {
		return nil, nil, err
	}
	// Whoever the key names a device for can get it from someone else, and then those lose it.
	named, sure := map[string][]string{}, map[string][]string{}
	order := map[string]int{}
	for i, id := range slices.Backward(key.Links) {
		order[id] = i
	}
	slices.SortFunc(links, func(a, b struct{ ID, Person, Adds string }) int { return order[a.ID] - order[b.ID] })
	for _, link := range links {
		named[link.Person] = append(named[link.Person], link.ID)
		sure[link.Adds], sure[link.Person] = append(sure[link.Adds], link.Person), append(sure[link.Person], link.Person)
	}
	said := map[string]identity.List{}
	for i := 0; i < len(people); i++ {
		person := people[i]
		if _, twice := said[person]; twice {
			continue
		}
		if said[person], err = listFrom(tx, server, person, named[person]); err != nil {
			return nil, nil, err
		}
		had, err := devicesOf(tx, server, []string{person})
		if err != nil {
			return nil, nil, err
		}
		for _, device := range slices.AppendSeq(said[person].Makers(), maps.Keys(had)) {
			people = append(people, sure[device]...)
			if said[person].Sure(device) {
				var other string
				err := tx.QueryRow(`SELECT person FROM devices WHERE server = ? AND key = ?`, server, device).Scan(&other)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, nil, err
				} else if err == nil {
					people = append(people, other)
				}
			}
		}
	}
	all = slices.Sorted(maps.Keys(said)) // the same for everyone, as a key can name a device for two people
	before, err := devicesOf(tx, server, all)
	if err != nil {
		return nil, nil, err
	}
	for range 2 { // whose a device is can still change with the last list, and the others have to lose it
		for _, person := range all {
			if list := said[person]; len(list.Links) > 0 { // or nothing in it was true
				if err := setList(tx, server, list); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	after, err := devicesOf(tx, server, all)
	for device, is := range after {
		if before[device] != is {
			changed = append(changed, device)
		}
	}
	return all, changed, err
}

// devicesOf returns the devices that people ever had, with whose they are and until when.
func devicesOf(tx *sql.Tx, server string, people []string) (out map[string]string, err error) {
	err = find(tx, &out, `SELECT json_group_object(key, person || coalesce(until, '')) FROM devices
		WHERE server = ? AND person IN (SELECT value FROM json_each(?))`, server, asJSON(people))
	return out, err
}

// listFrom makes someone's list from what those devices said that were ever on it, and from the links that a key
// names. Anyone can say as much as they like about others, and make up more devices. So we don't look at that. Nor
// at more of one device than it can say, unless whoever removed it says that this stays: a thief may have filled that.
func listFrom(tx *sql.Tx, server, person string, named []string) (list identity.List, err error) {
	before, err := listOf(tx, server, person) // first, so that nothing changes without a reason
	if err != nil {
		return list, err
	}
	type said struct {
		N    int64
		Adds string
		Link identity.Link
	}
	var all []said
	hear := func(which string, args ...any) (more []said, err error) {
		err = find(tx, &more, `SELECT json_group_array(json_object('N', n, 'Adds', adds, 'Link', json(link))) FROM (
			SELECT rowid AS n, adds, link FROM links WHERE server = ? AND person = ? AND `+which+`)`, append([]any{server, person}, args...)...)
		all = append(all, more...)
		return more, err
	}
	if len(named) > 0 {
		if _, err := hear(`id IN (SELECT value FROM json_each(?))`, asJSON(named)); err != nil {
			return list, err
		}
	}
	const most = identity.MaxAdds + identity.MaxRemovals
	asked, kept := map[string]bool{}, map[string]bool{}
	list = before
	for {
		var next, keep []string
		for _, device := range list.Makers() {
			if !asked[device] {
				next = append(next, device)
			}
		}
		for _, id := range list.Kept() {
			if !kept[id] {
				keep, kept[id] = append(keep, id), true
			}
		}
		if len(next) == 0 && len(keep) == 0 {
			break
		}
		if len(keep) > 0 {
			if _, err := hear(`id IN (SELECT value FROM json_each(?))`, asJSON(keep)); err != nil {
				return list, err
			}
		}
		for i := 0; i < len(next); i++ {
			if asked[next[i]] {
				continue
			}
			asked[next[i]] = true
			more, err := hear(`by = ? AND (adds = '') = 0 ORDER BY rowid LIMIT ?`, next[i], identity.MaxAdds)
			if err != nil {
				return list, err
			}
			for _, one := range more {
				if len(next) < most { // it's most likely on the list, too
					next = append(next, one.Adds)
				}
			}
			if _, err := hear(`by = ? AND (adds = '') = 1 ORDER BY rowid LIMIT ?`, next[i], identity.MaxRemovals); err != nil {
				return list, err
			}
		}
		slices.SortFunc(all, func(a, b said) int { return cmp.Compare(a.N, b.N) })
		all = slices.CompactFunc(all, func(a, b said) bool { return a.N == b.N })
		links := slices.Clone(before.Links)
		for _, one := range all {
			links = append(links, one.Link)
		}
		list = identity.Settle(person, named, identity.Stored(links))
	}
	return list, nil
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
			server, device, list.Person, sql.NullInt64{Int64: max(until, 1), Valid: removed}, list.Sure(device)) // 0 is what never was theirs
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

// From returns whose a device in a server is or was.
func (s *Store) From(server, device string) (person string, err error) {
	err = s.db.QueryRow(`SELECT coalesce((SELECT person FROM devices WHERE server = ?1 AND key = ?2), ?2)`, server, device).Scan(&person)
	return person, err
}

// Someone seen in a server before we knew whose device that is was taken for one more person. But if they
// say that it's the device of two people, one of those can have others, and stays.
const noPerson = `DELETE FROM members AS m WHERE server = @server
	AND EXISTS (SELECT 1 FROM devices d WHERE d.server = m.server AND d.key = m.key AND d.person <> m.key)
	AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.server = m.server AND d.person = m.key AND d.until IS NULL)`

// settle is for after we heard something about people's devices in a server, or it got another
// key. That can change whose its entries are, and which of them count. If it does, all the
// tables that come from them are made again. Nothing is lost, as entries that don't count may
// do so again. And what anyone read stays read, as messages keep their place.
func (s *Store) settle(tx *sql.Tx, server string) error {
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
		var people []string
		if err := find(tx, &people, `SELECT json_group_array(person) FROM (SELECT person FROM links WHERE server = ?1
			UNION SELECT key FROM members WHERE server = ?1 AND links <> '')`, server); err != nil {
			return err
		}
		if _, _, err := relist(tx, server, people...); err != nil {
			return err
		}
		if _, err := tx.Exec(noPerson, args...); err != nil {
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

// settleFor is settle for when only something about one person's devices is new. Then only what they wrote can
// count or not count because of that, and nobody has to wait for everyone's history. listed tells whether they
// listed what stays of a device.
func (s *Store) settleFor(tx *sql.Tx, server, person string, listed bool) error {
	var owner string
	var chat bool
	if err := tx.QueryRow(`SELECT owner, peer <> '' FROM servers WHERE id = ?`, server).Scan(&owner, &chat); err != nil {
		return err
	}
	people, devices, err := relist(tx, server, person)
	if err != nil {
		return err
	}
	args := func(more ...any) []any {
		return append(more, sql.Named("server", server), sql.Named("me", s.Me()), sql.Named("people", asJSON(people)), sql.Named("devices", asJSON(devices)))
	}
	const theirs = `(SELECT value FROM json_each(@people))`
	if _, err := tx.Exec(noPerson+` AND key IN (SELECT value FROM json_each(@people) UNION SELECT value FROM json_each(@devices))`, args()...); err != nil || len(devices) == 0 && !listed {
		return err
	}
	// What one of their devices listed can be from any other. The plus is for SQLite, which would look at all that they wrote.
	const all = `SELECT key FROM devices WHERE server = @server AND person IN ` + theirs + ` UNION SELECT value FROM json_each(@people)`
	if err := tx.QueryRow(`SELECT @listed OR EXISTS (SELECT 1 FROM entries e WHERE server = @server AND `+isKeep+` AND +author IN (`+all+`))`,
		args(sql.Named("listed", listed))...).Scan(&listed); err != nil {
		return err
	}
	if listed {
		if err := find(tx, &devices, `SELECT json_group_array(key) FROM (`+all+`)`, args()...); err != nil {
			return err
		}
	}
	const byThem = ` FROM entries e WHERE server = @server AND author IN (SELECT value FROM json_each(@devices))`
	// What others may do goes by the owner, and what we show by us. A chat can have another key or node because of either.
	// The key may have come with an invite, so that nothing else is here of the device that made it.
	owners := chat || slices.Contains(people, owner)
	var wrote, moved bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1`+byThem+`), @owners AND (EXISTS (SELECT 1`+byThem+` AND NOT instr(body, CAST('"kind":"text"' AS BLOB)))
			OR EXISTS (SELECT 1 FROM servers WHERE id = @server AND key_n > 0 AND key_by IN (SELECT value FROM json_each(@devices))))`,
		args(sql.Named("owners", owners))...).Scan(&wrote, &moved); err != nil {
		return err
	}
	if moved || slices.Contains(devices, owner) || slices.Contains(append(people, devices...), s.Me()) {
		return s.settle(tx, server)
	} else if !wrote {
		return nil
	}
	var ids []string
	for _, which := range []string{isKeep, `TRUE`} { // in the same order as in settle
		for again := true; again; {
			var more []string
			if err := find(tx, &more, `SELECT json_group_array(id)`+byThem+` AND `+which+` AND person <> `+whose, args()...); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE entries AS e SET person = `+whose+` WHERE server = @server AND id IN (SELECT value FROM json_each(@ids))`,
				args(sql.Named("ids", asJSON(more)))...); err != nil {
				return err
			}
			ids, again = append(ids, more...), len(more) > 0 && which == isKeep
		}
	}
	if len(ids) == 0 {
		return nil
	}
	people = append(people, devices...) // until we knew whose they are, each was a person of its own
	const these = `(SELECT value FROM json_each(@ids))`
	for _, query := range []string{
		`DELETE FROM messages WHERE server = @server AND id IN (SELECT id FROM entries WHERE server = @server AND id IN ` + these + ` AND person = '')`,
		`UPDATE messages AS m SET author = e.person FROM entries e WHERE m.server = @server AND m.id IN ` + these + ` AND e.server = m.server AND e.id = m.id`,
		`DELETE FROM revisions WHERE server = @server AND author IN ` + theirs,
		`DELETE FROM reactions WHERE server = @server AND author IN ` + theirs,
		`DELETE FROM profiles WHERE server = @server AND key IN ` + theirs + ` AND (part <> '` + PartDevice + `' OR key IN (SELECT author FROM entries WHERE server = @server AND id IN ` + these + `))`,
		`DELETE FROM parts WHERE server = @server AND person IN ` + theirs,
	} {
		if _, err := tx.Exec(query, args(sql.Named("ids", asJSON(ids)))...); err != nil {
			return err
		}
	}
	if err := each(tx, server, `person IN (SELECT value FROM json_each(?2)) AND NOT `+isKey+`
		AND (NOT instr(body, CAST('"kind":"text"' AS BLOB)) OR id IN (SELECT value FROM json_each(?3)))`,
		func(e Entry) error { return s.apply(tx, server, e) }, asJSON(people), asJSON(ids)); err != nil {
		return err
	}
	return weigh(tx, server, `person IN (SELECT value FROM json_each(?3))`, asJSON(people))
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
