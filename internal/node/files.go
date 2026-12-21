package node

import (
	"context"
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
	// Files wait like payloads do, see there.
	maxRoomFiles = 1 << 30
	maxFiles     = 8 << 30
	pieceCost    = 256
	// pieceTimeout is how long an app may take to send or fetch one piece, or
	// wait for its turn.
	pieceTimeout = 2 * time.Minute
	// Pieces on their way at the same time, for one source and for all of them.
	// Each holds up to proto.MaxPiece in memory. More wait for their turn.
	piecesPerSource = 8
	piecesAtOnce    = 128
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
type files struct {
	*shelf
	turns chan struct{} // for pieces on their way
}

func openFiles(dir string) (*files, error) {
	s, err := openShelf(dir, "files.db", filesSchema, shelf{table: "pieces", cost: pieceCost, perRoom: maxRoomFiles, inAll: maxFiles})
	if err != nil {
		return nil, err
	}
	return &files{s, make(chan struct{}, piecesAtOnce)}, nil
}

// withFiles finds out who is asking, and whether the room is any of their
// business. The ticket also stands for the node's access token, which they
// needed to get it. Then it waits for a turn, so that pieces don't fill up the
// node's memory, and gives the request a time limit.
func (n *Node) withFiles(handle func(w http.ResponseWriter, r *http.Request, room, piece string, s *session)) http.HandlerFunc {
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
		ctx, cancel := context.WithTimeout(r.Context(), pieceTimeout)
		defer cancel()
		for _, turns := range []chan struct{}{s.source.turns, n.files.turns} {
			select {
			case turns <- struct{}{}:
				defer func() { <-turns }()
			case <-ctx.Done():
				http.Error(w, "the node is busy, try again later", http.StatusServiceUnavailable)
				return
			}
		}
		if r.Context().Err() != nil {
			return // gone while waiting
		}
		// Its time starts when its turn comes.
		limit := http.NewResponseController(w)
		_ = limit.SetReadDeadline(time.Now().Add(pieceTimeout))
		_ = limit.SetWriteDeadline(time.Now().Add(pieceTimeout))
		handle(w, r, room, r.PathValue("piece"), s)
	}
}

func (n *Node) putPiece(w http.ResponseWriter, r *http.Request, room, piece string, s *session) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, proto.MaxPiece))
	if err != nil {
		http.Error(w, "piece too large or incomplete", http.StatusBadRequest)
		return
	}
	if proto.PieceID(data) != piece {
		http.Error(w, "the piece was damaged on the way", http.StatusBadRequest)
		return
	}
	_, err = n.files.add(&s.source.files, room, `INSERT OR IGNORE INTO pieces (room, id, owner, at, data) VALUES (?, ?, ?, ?, ?)`,
		room, piece, s.key, time.Now().UnixMilli(), data)
	switch {
	case errors.Is(err, errTooMuch):
		http.Error(w, err.Error(), http.StatusTooManyRequests)
	case err != nil:
		slog.Error("store piece", "error", err)
		http.Error(w, "the node could not store the piece", http.StatusInternalServerError)
	}
}

func (n *Node) getPiece(w http.ResponseWriter, r *http.Request, room, piece string, s *session) {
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

func (n *Node) deletePiece(w http.ResponseWriter, _ *http.Request, room, piece string, s *session) {
	if _, err := n.files.db.Exec(`DELETE FROM pieces WHERE room = ? AND id = ? AND owner = ?`, room, piece, s.key); err != nil {
		slog.Error("delete piece", "error", err)
		http.Error(w, "the node could not delete the piece", http.StatusInternalServerError)
	}
}
