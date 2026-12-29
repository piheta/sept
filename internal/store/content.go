package store

import (
	"cmp"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// Once an entry was deleted or replaced, nobody needs what it said. All members drop that,
// but keep the entry, so that they still have the same ones when they compare. It takes a
// month, as someone may have done that with a stolen device. What such a device did stops to
// count once it's removed.
const keepGone = 30 * 24 * time.Hour

// said is the content of the entry e, in SQL. Those from 0.8 have it in their body.
const said = `coalesce(e.content, e.body)`

// replaced tells in SQL whether something that we have counts instead of the entry e. The
// text of a message with files stays until that is deleted, since an edit doesn't have them.
// What SQLite can't read is nothing that our apps wrote.
const (
	replaced = `CASE iif(json_valid(e.body), e.body ->> 'kind', '')
		WHEN 'text' THEN ` + deleted + `e.id) OR NOT instr(coalesce(e.content, ''), CAST('"files":' AS BLOB))
			AND EXISTS (SELECT 1 FROM revisions r WHERE r.server = e.server AND r.message = e.id AND r.author = e.person)
		WHEN 'edit' THEN ` + deleted + `(e.body ->> 'target')) OR EXISTS (SELECT 1 FROM revisions r
			WHERE r.server = e.server AND r.message = e.body ->> 'target' AND r.author = e.person AND r.ord > ` + order + `)
		WHEN 'profile' THEN EXISTS (SELECT 1 FROM profiles p WHERE p.server = e.server AND p.part = e.body ->> 'type'
			AND p.key = iif(e.body ->> 'type' = '` + PartDevice + `', e.author, e.person) AND p.ord > ` + order + `)
		WHEN 'part' THEN EXISTS (SELECT 1 FROM parts p WHERE p.server = e.server AND p.part = e.body ->> 'type'
			AND p.counts = 1 AND (p.at, p.id) > (e.at, e.id))
		WHEN 'key' THEN EXISTS (SELECT 1 FROM servers v WHERE v.id = e.server AND v.key_n > e.body ->> '$.key.n')
		ELSE FALSE END`
	order   = `printf('%016x %s', e.at, e.id)`
	deleted = `EXISTS (SELECT 1 FROM parts d WHERE d.server = e.server AND d.counts = 1 AND d.part = 'delete/' || `
)

// missed is for an entry that came without its content. That's fine if we know what counts
// instead, or if only later versions can tell. Otherwise someone could hide what others say
// from those who are new.
func missed(tx *sql.Tx, server string, e Entry) error {
	var fine bool
	switch e.Kind {
	case KindProfile, KindPart:
		fine = !slices.Contains([]string{PartPicture, PartBackground, PartAbout, PartDevice, PartIcon}, e.Type)
	default:
		fine = !slices.Contains([]string{KindText, KindEdit, KindKey}, e.Kind)
	}
	if fine {
		return nil
	}
	err := tx.QueryRow(`SELECT `+replaced+` FROM entries e WHERE server = ? AND id = ?`, server, e.ID).Scan(&fine)
	if err == nil && !fine {
		err = errors.New("its content is missing")
	}
	return err
}

// Sweep drops what was deleted or replaced long enough ago. If that counts again, since someone's
// device or role is gone, it forgets the entry, so that we ask others for it who still have all of it.
func (s *Store) Sweep(now time.Time) error {
	err := s.tx(func(tx *sql.Tx) (err error) {
		for _, query := range []string{
			`UPDATE entries AS e SET gone = iif(gone, 0, @now) WHERE content IS NOT NULL AND (gone > 0) <> ` + replaced,
			`UPDATE messages SET text = '' WHERE (server, id) IN (SELECT server, id FROM entries WHERE gone AND gone < @before)`,
			`DELETE FROM revisions WHERE (server, substr(ord, 18)) IN (SELECT server, id FROM entries WHERE gone AND gone < @before)`,
			`DELETE FROM parts WHERE (server, id) IN (SELECT server, id FROM entries WHERE gone AND gone < @before)`,
			`UPDATE entries SET content = NULL, gone = 0 WHERE gone AND gone < @before`,
			`DELETE FROM entries AS e WHERE content IS NULL AND at < @before AND instr(body, CAST('"sum":' AS BLOB)) AND NOT ` + replaced,
		} {
			_, err2 := tx.Exec(query, sql.Named("now", now.UnixMilli()), sql.Named("before", now.Add(-keepGone).UnixMilli()))
			err = cmp.Or(err, err2)
		}
		return err
	})
	return errors.Join(err, s.Scrub())
}
