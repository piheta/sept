package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
)

// What someone does counts as long as they are in the server, the device is theirs, and they have
// the right to do it. When one of these ends, a date can't tell what they did before from what they
// sign later, as they choose it. So whoever ends it has their app list what stays, in entries of
// kind "keep". Their type says what that is:
//
//	roles         what others did with their roles, before the owner changes those
//	channel/<id>  the messages in a channel, before someone changes who can write there
//	device/<key>  what a device wrote that is out. That's up to the person whose it was
//	person/<id>   what someone wrote whom the owner removed. That's up to the owner
//
// What the owner or its author has on such a list counts, whatever its date. Once the one about a
// device or a person is complete, nothing else of theirs does. Until then the rest goes by the date.
//
// No list is ever on another one. Those that a device made go on until there is one about itself, and
// end then, or a thief could list what he or a friend sends later. So whoever makes that one first lists
// again what counts by then. That way nothing else changes when a device is out, then or one day.
const (
	keepRoles   = PartRoles
	keepChannel = partChannel
	keepDevice  = "device/"
	keepPerson  = "person/"
)

// maxKeep is how many ids fit into an entry. A longer list takes several. All of those but the last
// are Off, which says that it isn't complete yet.
const maxKeep = 4500

var piece = maxKeep // less in tests

func validKeep(e Entry) error {
	if len(e.Sum) > 0 {
		return errors.New("a list has no content") // or Sweep would drop it one day
	}
	return validIDs(e.Keep, maxKeep)
}

// isKeep tells in SQL whether the entry e is a list.
const isKeep = `instr(e.body, CAST('"kind":"keep"' AS BLOB))`

// over tells in SQL whether the entry e takes a list to count, as its device d or its person m is out. Until
// there is a complete one, that goes by the date. What has no id, such as the key in an invite, always does.
// What a device listed itself never does, or it would be gone before another one lists it again. But one that
// never was theirs (until 0, see setList) has no say in anything, and that goes for lists as well.
const over = `(d.until = 0 OR d.until < e.at AND ` + isKeep + ` IS NOT TRUE OR m.until < e.at OR e.id IS NOT NULL AND (
	d.until IS NOT NULL AND '` + keepDevice + `' || d.key IN (SELECT id FROM closed WHERE server = @server)
	OR m.until IS NOT NULL AND '` + keepPerson + `' || m.key IN (SELECT id FROM closed WHERE server = @server)))`

// stays tells in SQL whether p, a part or a message, goes on to count without the right that it took. which
// says what kind of list s has to be.
func stays(which string) string {
	return `EXISTS (SELECT 1 FROM stays s WHERE s.server = p.server AND s.id = p.id AND ` + which + `)`
}

// applyKeep takes over what is on a list, and works out again what counts, if that changes. Anyone can send
// lists by the thousand that each bring back one more entry of theirs. So only those are applied then. All
// the tables are only made again if something doesn't count any more, or if a key does.
func (s *Store) applyKeep(tx *sql.Tx, server string, e Entry) error {
	ids := e.Keep
	if !e.Off {
		ids = append(slices.Clone(ids), e.Type) // it's complete
	}
	args := []any{sql.Named("server", server), sql.Named("me", s.Me()), sql.Named("type", e.Type), sql.Named("about", path.Base(e.Type)),
		sql.Named("id", e.ID), sql.Named("ids", asJSON(ids))}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO keeps (server, id, by) SELECT @server, value, @id FROM json_each(@ids)`, args...); err != nil || e.Author == "" {
		return err
	}
	if err := s.count(tx, server, e); err != nil {
		return err
	}
	const back = ` FROM entries e WHERE server = @server AND id IN (SELECT value FROM json_each(@ids)) AND person = '' AND ` + whose + ` <> ''`
	var all bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1`+back+` AND `+isKey+` AND EXISTS (SELECT 1 FROM servers WHERE id = @server AND (peer <> '' OR owner = `+whose+`)))
		OR EXISTS (SELECT 1 FROM closed WHERE server = @server AND id = @type AND by = @id)
		AND EXISTS (SELECT 1 FROM entries e WHERE server = @server AND person IN (@about, (SELECT person FROM devices WHERE server = @server AND key = @about))
			AND person <> '' AND @about IN (person, author) AND `+whose+` = '')`, args...).Scan(&all); err != nil {
		return err
	} else if all {
		return s.settleFor(tx, server, e.Author, true)
	}
	var more []string
	if err := find(tx, &more, `SELECT json_group_array(id)`+back, args...); err != nil || len(more) == 0 {
		return err
	}
	args = append(args, sql.Named("more", asJSON(more)))
	if _, err := tx.Exec(`UPDATE entries AS e SET person = `+whose+` WHERE server = @server AND id IN (SELECT value FROM json_each(@more))`, args...); err != nil {
		return err
	}
	return each(tx, server, `id IN (SELECT value FROM json_each(?))`, func(e Entry) error { return s.count(tx, server, e) }, asJSON(more))
}

// Keep lists what stays of our devices that are out, and of the people whom we removed from a server of
// ours, unless another device of ours has done that. It takes all that others have of them, or the rest
// would be gone. What a device wrote that never was ours doesn't stay. news tells whether there was something to list.
func (s *Store) Keep(server string) (news bool, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		args := []any{sql.Named("server", server), sql.Named("me", s.Me()), sql.Named("soon", time.Now().Add(maxAhead).UnixMilli())}
		// Those come first that one of ours has listed who is out now, as that ends with the list about it.
		var out []struct{ Type, Whose, Key string }
		if err := find(tx, &out, `SELECT json_group_array(json_object('Type', type, 'Whose', whose, 'Key', key)
				ORDER BY type NOT IN (SELECT id FROM closed WHERE server = @server)) FROM (
				SELECT '`+keepPerson+`' || key AS type, 'person' AS whose, key, until FROM members WHERE server = @server AND @me = (SELECT owner FROM servers WHERE id = @server)
				UNION ALL SELECT '`+keepDevice+`' || key, 'author', key, until FROM devices WHERE server = @server AND person = @me) o
			WHERE until > 0 AND until < @soon AND NOT EXISTS (SELECT 1 FROM closed c WHERE server = @server AND id = o.type AND c.until IS NULL)`, args...); err != nil || len(out) == 0 {
			return err
		}
		news = true
		if err := s.dismiss(tx, server); err != nil {
			return err
		}
		// What our devices that are out had listed ends now, so it's listed again, as far as it's here.
		const ends = ` FROM parts l JOIN entries e USING (server, id) JOIN devices d ON d.server = l.server AND d.key = e.author
			WHERE l.server = @server AND l.counts = 1 AND l.part GLOB '` + partKeep + `*' AND d.person = @me AND d.until IS NOT NULL`
		var parts []string
		if err := find(tx, &parts, `SELECT json_group_array(DISTINCT part)`+ends, args...); err != nil {
			return err
		}
		for _, part := range parts {
			if err := s.writeKeep(tx, server, strings.TrimPrefix(part, partKeep), `SELECT DISTINCT id FROM keeps JOIN entries USING (server, id)
				WHERE server = @server AND by IN (SELECT l.id`+ends+` AND part = @part)`, sql.Named("me", s.Me()), sql.Named("part", part)); err != nil {
				return err
			}
		}
		for _, o := range out { // that is what counts now if one of ours has listed it, and otherwise all that is here
			all := `SELECT id FROM entries e WHERE server = @server AND ` + o.Whose + ` = @key AND NOT ` + isKeep + `
				AND (person <> '' OR @type NOT IN (SELECT id FROM closed WHERE server = @server))`
			if err := s.writeKeep(tx, server, o.Type, all, sql.Named("key", o.Key), sql.Named("type", o.Type)); err != nil {
				return err
			}
		}
		return nil
	})
	return news, err
}

// keepDone lists what others did with their roles until now, for when they may lose them: what they
// said about the server, and what is in the channels where not everyone can write. What one of them
// listed there isn't enough, as that ends with their role.
func (s *Store) keepDone(tx *sql.Tx, server string) error {
	return s.writeKeep(tx, server, keepRoles, `SELECT id FROM parts p WHERE server = @server AND needs <> '' AND counts = 1 AND part NOT GLOB '`+partKeep+`*'
			AND NOT `+stays(`s.part = 'keep/roles'`)+`
		UNION ALL SELECT id FROM shown p WHERE server = @server AND author <> (SELECT owner FROM servers WHERE id = @server)
			AND channel IN (SELECT id FROM listed WHERE server = @server AND value ->> 'write' IS NOT NULL)
			AND NOT `+stays(`s.part IN ('keep/roles', 'keep/channel/' || p.channel) AND s.needs = ''`))
}

// keepSaid lists the messages in a channel, for when not everyone who wrote there may go on.
func (s *Store) keepSaid(tx *sql.Tx, server, channel string) error {
	return s.writeKeep(tx, server, keepChannel+channel, `SELECT id FROM shown p WHERE server = @server AND channel = @channel
		AND author <> (SELECT owner FROM servers WHERE id = @server) AND NOT `+stays(`s.part IN ('keep/roles', 'keep/channel/' || p.channel)`), sql.Named("channel", channel))
}

// writeKeep lists what a query finds. If that is nothing, only a list about a device or a person says so.
func (s *Store) writeKeep(tx *sql.Tx, server, what, query string, args ...any) error {
	var ids []string
	err := find(tx, &ids, `SELECT json_group_array(id) FROM (`+query+`)`, append(args, sql.Named("server", server))...)
	if err != nil || len(ids) == 0 && (what == keepRoles || strings.HasPrefix(what, keepChannel)) {
		return err
	}
	for {
		e := Entry{Kind: KindKeep, Type: what, Keep: ids[:min(len(ids), piece)]}
		ids = ids[len(e.Keep):]
		e.Off = len(ids) > 0
		if _, err := s.append(tx, server, e); err != nil || !e.Off {
			return err
		}
	}
}

// find reads what a query puts into JSON.
func find(db querier, out any, query string, args ...any) error {
	var found []byte
	if err := db.QueryRow(query, args...).Scan(&found); err != nil {
		return err
	}
	return json.Unmarshal(found, out)
}
