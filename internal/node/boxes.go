package node

import (
	"database/sql"
	"errors"
	"time"

	"github.com/piheta/sept/internal/proto"
)

const (
	keepBox  = 7 * 24 * time.Hour
	maxBoxes = 256 << 20
)

// Boxes have a database of their own, so that neither they nor messages push each other out.
const boxesSchema = `
	CREATE TABLE IF NOT EXISTS boxes (
		n     INTEGER PRIMARY KEY AUTOINCREMENT,
		room  TEXT NOT NULL UNIQUE, -- its id
		login TEXT NOT NULL,        -- the key of whoever put it there
		at    INTEGER NOT NULL,
		data  BLOB NOT NULL
	);
	CREATE INDEX IF NOT EXISTS boxes_by_login ON boxes (login);
	CREATE INDEX IF NOT EXISTS boxes_by_age ON boxes (at);`

func openBoxes(dir string) (*shelf, error) {
	return openShelf(dir, "boxes.db", boxesSchema, shelf{table: "boxes", cost: payloadCost, perRoom: maxBoxes, inAll: maxBoxes})
}

// box puts something into a new box or looks into one, see proto.Box.
func (n *Node) box(s *session, d proto.Box) (out proto.Box, err error) {
	out.ID = d.ID
	if d.ID == "" || len(d.ID) > 64 || len(d.Data) > proto.MaxPayload {
		return out, errors.New("bad box")
	}
	if len(d.Data) == 0 {
		err = n.boxes.db.QueryRow(`SELECT data FROM boxes WHERE room = ?`, d.ID).Scan(&out.Data)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return out, err
	}
	if _, err = n.boxes.add(&s.source.boxes, d.ID, `INSERT INTO boxes (room, login, at, data) VALUES (?, ?, ?, ?)`,
		d.ID, s.key, time.Now().UnixMilli(), d.Data); err != nil {
		return out, err
	}
	if d.Alone {
		_, err = n.boxes.db.Exec(`DELETE FROM boxes WHERE login = ? AND room <> ?`, s.key, d.ID)
		return out, err
	}
	err = n.boxes.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM boxes WHERE login = ? AND room <> ?)`, s.key, d.ID).Scan(&out.Others)
	return out, err
}
