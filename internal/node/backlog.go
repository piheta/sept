package node

import (
	"errors"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/piheta/sept/internal/proto"
)

const (
	// What the payloads of one server and of all of them can take, and about what
	// each takes besides its data.
	maxRoomBytes = 64 << 20
	maxBytes     = 4 << 30
	payloadCost  = 128
	// backlogBatch caps a Backlog frame as it is sent, with base64 and JSON, and
	// backlogItems the payloads in it. A single payload may be larger, up to
	// proto.MaxPayload, and still fits in proto.MaxFrame.
	backlogBatch = 256 << 10
	backlogItems = 1024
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

	-- The last payload that a room had to give up, see place.
	CREATE TABLE IF NOT EXISTS gone (room TEXT PRIMARY KEY, n INTEGER NOT NULL) WITHOUT ROWID;
	CREATE TRIGGER IF NOT EXISTS payload_gone AFTER DELETE ON payloads BEGIN
		INSERT INTO gone VALUES (old.room, old.n) ON CONFLICT DO UPDATE SET n = max(n, excluded.n);
	END;

	CREATE TABLE IF NOT EXISTS storage (id TEXT NOT NULL);
	INSERT INTO storage SELECT lower(hex(randomblob(8))) WHERE NOT EXISTS (SELECT 1 FROM storage);`

// backlog stores sealed payloads for members who are offline.
type backlog struct {
	*shelf
	id string // identifies this database
}

func openBacklog(dir string) (*backlog, error) {
	s, err := openShelf(dir, "node.db", backlogSchema, shelf{table: "payloads", cost: payloadCost, perRoom: maxRoomBytes, inAll: maxBytes})
	if err != nil {
		return nil, err
	}
	b := &backlog{shelf: s}
	if err := b.db.QueryRow(`SELECT id FROM storage`).Scan(&b.id); err != nil {
		b.db.Close()
		return nil, err
	}
	return b, nil
}

// add stores a payload.
func (b *backlog) add(room string, data []byte, by *allowance) (int64, error) {
	return b.shelf.add(by, room, `INSERT INTO payloads (room, at, data) VALUES (?, ?, ?)`, room, time.Now().UnixMilli(), data)
}

// after returns the next batch of payloads stored after n.
func (b *backlog) after(room string, n int64) ([]proto.Stored, error) {
	rows, err := b.db.Query(`SELECT n, data FROM payloads WHERE room = ? AND n > ? ORDER BY n LIMIT ?`, room, n, backlogItems)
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
		if size += sent(item.Data); size > backlogBatch && len(batch) > 0 {
			break
		}
		batch = append(batch, item)
	}
	return batch, rows.Err()
}

// place returns the position that the payloads are at by now, and whether some of a room may be gone that came
// after n: the room gave up some that are newer, or none that old are left at all. Whoever starts at 0 can't
// tell from that, as rooms are younger than the node.
func (b *backlog) place(room string, n int64) (last int64, gone bool, err error) {
	err = b.db.QueryRow(`SELECT last, ?2 > last OR ?2 < coalesce((SELECT n FROM gone WHERE room = ?1), 0)
			OR ?2 > 0 AND ?2 < coalesce((SELECT min(n) FROM payloads), last + 1) - 1
		FROM (SELECT coalesce(max(seq), 0) AS last FROM sqlite_sequence WHERE name = 'payloads')`, room, n).Scan(&last, &gone)
	return last, gone, err
}

// prune also forgets what place finds out without it.
func (b *backlog) prune(now time.Time) error {
	err := b.shelf.prune(now)
	_, err2 := b.db.Exec(`DELETE FROM gone WHERE n < (SELECT coalesce(min(n), 1 << 62) FROM payloads)`)
	return errors.Join(err, err2)
}

// sent is at most what a payload takes up in a Backlog frame: its data in
// base64, and its number and the JSON around them.
func sent(data []byte) int { return (len(data)+2)/3*4 + 40 }
