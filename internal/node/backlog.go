package node

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/piheta/sept/internal/proto"
)

const (
	// keepFor is how long payloads wait for members who are offline. Older
	// history still reaches them, from other members.
	keepFor = 30 * 24 * time.Hour
	// maxRoomBytes caps what one server can store on the node, and maxBytes what
	// all of them can. The oldest payloads make room for new ones.
	maxRoomBytes = 64 << 20
	maxBytes     = 4 << 30
	backlogBatch = 256 << 10
)

const backlogSchema = `
	CREATE TABLE IF NOT EXISTS payloads (
		n    INTEGER PRIMARY KEY AUTOINCREMENT,
		room TEXT NOT NULL,
		at   INTEGER NOT NULL,
		data BLOB NOT NULL
	);
	CREATE INDEX IF NOT EXISTS payloads_by_room ON payloads (room, n);
	CREATE INDEX IF NOT EXISTS payloads_by_age ON payloads (at);

	CREATE TABLE IF NOT EXISTS storage (id TEXT NOT NULL);
	INSERT INTO storage SELECT lower(hex(randomblob(8))) WHERE NOT EXISTS (SELECT 1 FROM storage);`

// counted is the schema that keeps count of the bytes in a table of things with
// a room and data: per room, and in total under "".
func counted(thing string) string {
	return fmt.Sprintf(`
	CREATE TABLE IF NOT EXISTS sizes (room TEXT PRIMARY KEY, bytes INTEGER NOT NULL) WITHOUT ROWID;
	CREATE TRIGGER IF NOT EXISTS %[1]s_added AFTER INSERT ON %[1]ss BEGIN
		INSERT INTO sizes VALUES (new.room, length(new.data)), ('', length(new.data))
			ON CONFLICT DO UPDATE SET bytes = bytes + excluded.bytes;
	END;
	CREATE TRIGGER IF NOT EXISTS %[1]s_removed AFTER DELETE ON %[1]ss BEGIN
		UPDATE sizes SET bytes = bytes - length(old.data) WHERE room IN (old.room, '');
	END;`, thing)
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

// backlog stores sealed payloads for members who are offline.
type backlog struct {
	db *sql.DB
	id string // identifies this database
}

func openBacklog(dir string) (*backlog, error) {
	db, err := openDB(dir, "node.db", backlogSchema+counted("payload"))
	if err != nil {
		return nil, err
	}
	b := &backlog{db: db}
	if err := db.QueryRow(`SELECT id FROM storage`).Scan(&b.id); err != nil {
		db.Close()
		return nil, err
	}
	return b, nil
}

func (b *backlog) add(room string, data []byte) (int64, error) {
	tx, err := b.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO payloads (room, at, data) VALUES (?, ?, ?)`, room, time.Now().UnixMilli(), data)
	if err != nil {
		return 0, err
	}
	if err := shrink(tx, "payloads", room, maxRoomBytes, maxBytes); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// shrink removes the oldest rows of a counted table until what is left fits, in
// the room and in total.
func shrink(tx *sql.Tx, table, room string, roomLimit, limit int64) error {
	for _, v := range []struct {
		room, where string
		limit       int64
	}{{room, `room = ?1`, roomLimit}, {"", `?1 = ''`, limit}} {
		for {
			var bytes int64
			if err := tx.QueryRow(`SELECT bytes FROM sizes WHERE room = ?`, v.room).Scan(&bytes); err != nil {
				return err
			}
			if bytes <= v.limit {
				break
			}
			if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM %[1]s WHERE n IN (SELECT n FROM %[1]s WHERE %[2]s ORDER BY n LIMIT 16)`, table, v.where), v.room); err != nil {
				return err
			}
		}
	}
	return nil
}

// after returns the next batch of payloads stored after n.
func (b *backlog) after(room string, n int64) ([]proto.Stored, error) {
	rows, err := b.db.Query(`SELECT n, data FROM payloads WHERE room = ? AND n > ? ORDER BY n`, room, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batch []proto.Stored
	for size := 0; size < backlogBatch && rows.Next(); {
		var item proto.Stored
		if err := rows.Scan(&item.N, &item.Data); err != nil {
			return nil, err
		}
		if size += len(item.Data); size > backlogBatch && len(batch) > 0 {
			break
		}
		batch = append(batch, item)
	}
	return batch, rows.Err()
}

func (b *backlog) prune(now time.Time) error { return prune(b.db, "payloads", now) }

func prune(db *sql.DB, table string, now time.Time) error {
	if _, err := db.Exec(`DELETE FROM `+table+` WHERE at < ?`, now.Add(-keepFor).UnixMilli()); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM sizes WHERE bytes = 0 AND room <> ''`)
	return err
}
