package node

import (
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

// sent is at most what a payload takes up in a Backlog frame: its data in
// base64, and its number and the JSON around them.
func sent(data []byte) int { return (len(data)+2)/3*4 + 40 }
