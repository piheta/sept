package node

import (
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/piheta/sept/internal/proto"
)

const (
	// Like payloads, files wait for members who are offline, and the oldest make
	// room for new ones.
	maxRoomFiles = 1 << 30
	maxFiles     = 8 << 30
	// pieceTimeout is how long an app may take to send one piece.
	pieceTimeout = 2 * time.Minute
)

const filesSchema = `
	CREATE TABLE IF NOT EXISTS pieces (
		n     INTEGER PRIMARY KEY AUTOINCREMENT,
		room  TEXT NOT NULL,
		id    TEXT NOT NULL,
		owner TEXT NOT NULL, -- who may delete it
		at    INTEGER NOT NULL,
		data  BLOB NOT NULL,
		UNIQUE (room, id)
	);
	CREATE INDEX IF NOT EXISTS pieces_by_age ON pieces (at);`

// files stores sealed pieces of files. It has its own database, so that large
// writes don't hold up messages.
type files struct{ db *sql.DB }

func openFiles(dir string) (*files, error) {
	db, err := openDB(dir, "files.db", filesSchema+counted("piece"))
	if err != nil {
		return nil, err
	}
	return &files{db}, nil
}

func (f *files) add(room, id, owner string, data []byte) error {
	tx, err := f.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO pieces (room, id, owner, at, data) VALUES (?, ?, ?, ?, ?)`,
		room, id, owner, time.Now().UnixMilli(), data); err != nil {
		return err
	}
	if err := shrink(tx, "pieces", room, maxRoomFiles, maxFiles); err != nil {
		return err
	}
	return tx.Commit()
}

// withFiles finds out who is asking, and whether the room is any of their
// business. The ticket also stands for the node's access token, which they
// needed to get it.
func (n *Node) withFiles(handle func(w http.ResponseWriter, r *http.Request, room, piece, key string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		room := r.PathValue("room")
		n.mu.Lock()
		s := n.tickets[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		member := s != nil && s.rooms[room]
		n.mu.Unlock()
		if !member {
			http.Error(w, "not in that room", http.StatusForbidden)
			return
		}
		handle(w, r, room, r.PathValue("piece"), s.key)
	}
}

func (n *Node) putPiece(w http.ResponseWriter, r *http.Request, room, piece, key string) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(pieceTimeout))
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, proto.MaxPiece))
	if err != nil {
		http.Error(w, "piece too large or incomplete", http.StatusBadRequest)
		return
	}
	if proto.PieceID(data) != piece {
		http.Error(w, "the piece was damaged on the way", http.StatusBadRequest)
		return
	}
	if err := n.files.add(room, piece, key, data); err != nil {
		slog.Error("store piece", "error", err)
		http.Error(w, "the node could not store the piece", http.StatusInternalServerError)
	}
}

func (n *Node) getPiece(w http.ResponseWriter, _ *http.Request, room, piece, _ string) {
	var data []byte
	err := n.files.db.QueryRow(`SELECT data FROM pieces WHERE room = ? AND id = ?`, room, piece).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "no such piece", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("read piece", "error", err)
		http.Error(w, "the node could not read the piece", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (n *Node) deletePiece(w http.ResponseWriter, _ *http.Request, room, piece, key string) {
	if _, err := n.files.db.Exec(`DELETE FROM pieces WHERE room = ? AND id = ? AND owner = ?`, room, piece, key); err != nil {
		slog.Error("delete piece", "error", err)
		http.Error(w, "the node could not delete the piece", http.StatusInternalServerError)
	}
}
