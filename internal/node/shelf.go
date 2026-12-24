package node

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// keepFor is how long things wait for members who are offline. Older history
// still reaches them, from other members.
const keepFor = 30 * 24 * time.Hour

// shelf is a database with a table of things that wait for members who are
// offline, each with a room, data, and n and at for its age. When it is full,
// the oldest make room for new ones.
type shelf struct {
	db    *sql.DB
	table string
	// cost is about what a row takes on disk besides its data. It counts towards
	// the limits, or many tiny things could take far more space than they allow.
	cost int64
	// What one room and all of them together can hold, in bytes.
	perRoom, inAll int64
}

var errTooMuch = errors.New("the node has stored a lot for you lately, try again in a few days")

// openShelf opens a database, and counts what it holds.
func openShelf(dir, file, schema string, s shelf) (*shelf, error) {
	var err error
	if s.db, err = openDB(dir, file, schema+s.counting()); err != nil {
		return nil, err
	}
	if err := s.recount(); err != nil {
		s.db.Close()
		return nil, fmt.Errorf("prepare %s: %w", file, err)
	}
	return &s, nil
}

func openDB(dir, name, schema string) (*sql.DB, error) {
	path := (&url.URL{Scheme: "file", Opaque: url.PathEscape(filepath.ToSlash(filepath.Join(dir, name)))}).String()
	db, err := sql.Open("sqlite3", path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(wal)&_pragma=synchronous(normal)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("prepare %s: %w", name, err)
	}
	return db, nil
}

// counting is the schema that keeps count of the bytes in the table: per room,
// and in total under "".
func (s *shelf) counting() string {
	return fmt.Sprintf(`
	CREATE TABLE IF NOT EXISTS sizes (room TEXT PRIMARY KEY, bytes INTEGER NOT NULL) WITHOUT ROWID;
	CREATE TRIGGER IF NOT EXISTS %[1]s_added AFTER INSERT ON %[2]s BEGIN
		INSERT INTO sizes VALUES (new.room, length(new.data) + %[3]d), ('', length(new.data) + %[3]d)
			ON CONFLICT DO UPDATE SET bytes = bytes + excluded.bytes;
	END;
	CREATE TRIGGER IF NOT EXISTS %[1]s_removed AFTER DELETE ON %[2]s BEGIN
		UPDATE sizes SET bytes = bytes - length(old.data) - %[3]d WHERE room IN (old.room, '');
	END;`, strings.TrimSuffix(s.table, "s"), s.table, s.cost)
}

// recount counts again what the database holds, if that was counted with another
// cost. user_version holds the cost it was counted with: 0 in older databases,
// which counted only the data. What no longer fits goes now, as it can be a lot
// and later everyone would have to wait for it.
func (s *shelf) recount() error {
	var was int64
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&was); err != nil || was == s.cost {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(fmt.Sprintf(`
		DROP TRIGGER IF EXISTS %[1]s_added;
		DROP TRIGGER IF EXISTS %[1]s_removed;
		%[2]s
		DELETE FROM sizes;
		INSERT INTO sizes SELECT room, sum(length(data) + %[4]d) FROM %[3]s GROUP BY room;
		INSERT INTO sizes SELECT '', coalesce(sum(length(data) + %[4]d), 0) FROM %[3]s;
		PRAGMA user_version = %[4]d;`, strings.TrimSuffix(s.table, "s"), s.counting(), s.table, s.cost)); err != nil {
		return fmt.Errorf("count what is stored: %w", err)
	}
	if err := s.shrink(tx, "", s.inAll); err != nil {
		return err
	}
	return tx.Commit()
}

// add stores something in a room with the given statement, and returns its n.
// What the room grew by counts for whoever adds it.
func (s *shelf) add(by *allowance, room, insert string, args ...any) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	before, err := size(tx, room)
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(insert, args...)
	if err != nil {
		return 0, err
	}
	if err := s.shrink(tx, room, s.perRoom); err != nil {
		return 0, err
	}
	after, err := size(tx, room)
	if err != nil {
		return 0, err
	}
	grew, most := after-before, s.inAll/4
	if !by.take(grew, most, time.Now()) {
		return 0, errTooMuch
	}
	if err = s.shrink(tx, "", s.inAll); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		by.take(-grew, most, time.Now()) // it isn't stored after all
		return 0, err
	}
	return res.LastInsertId()
}

// size is how many bytes a room holds, or all of them if it is "".
func size(tx *sql.Tx, room string) (bytes int64, err error) {
	err = tx.QueryRow(`SELECT coalesce((SELECT bytes FROM sizes WHERE room = ?), 0)`, room).Scan(&bytes)
	return bytes, err
}

// shrink removes the oldest of a room, or of all of them if it is "", until the
// rest fits in limit.
func (s *shelf) shrink(tx *sql.Tx, room string, limit int64) error {
	where := `room = ?1`
	if room == "" {
		where = `?1 = ''`
	}
	for {
		if bytes, err := size(tx, room); err != nil || bytes <= limit {
			return err
		}
		res, err := tx.Exec(fmt.Sprintf(`DELETE FROM %[1]s WHERE n IN (SELECT n FROM %[1]s WHERE %[2]s ORDER BY n LIMIT 16)`, s.table, where), room)
		if err != nil {
			return err
		}
		if gone, err := res.RowsAffected(); err != nil || gone == 0 {
			return errors.Join(err, fmt.Errorf("room %.60q is counted as larger than what it has in %s", room, s.table))
		}
	}
}

// empty removes what a room has from before n.
func (s *shelf) empty(room string, n int64) error {
	_, err := s.db.Exec(`DELETE FROM `+s.table+` WHERE room = ? AND n < ?`, room, n)
	return err
}

// prune removes what nobody came for in time.
func (s *shelf) prune(now time.Time) error {
	if _, err := s.db.Exec(`DELETE FROM `+s.table+` WHERE at < ?`, now.Add(-keepFor).UnixMilli()); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM sizes WHERE bytes = 0 AND room <> ''`)
	return err
}
