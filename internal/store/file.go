package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	// PieceSize is how much of a file goes into each piece. Sealed, it has to fit
	// in proto.MaxPiece.
	PieceSize   = 1000 << 10
	MaxFileSize = 100 << 20
	hashSize    = sha256.Size
)

// File is what a message says about a file. The file itself travels in sealed
// pieces. Their hashes are part of the signed message, so nobody can swap them.
type File struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"` // as in HTTP, such as image/png
	Size int64  `json:"size"`
	// Width and Height are set for pictures and videos that can be shown.
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Key    []byte `json:"key"`
	Hashes []byte `json:"hashes"` // of every sealed piece, one after another
}

// ID names the file on this device.
func (f File) ID() string {
	sum := sha256.Sum256(f.Hashes)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Pieces is how many pieces a file of the given size has.
func Pieces(size int64) int { return int((size + PieceSize - 1) / PieceSize) }

// PieceID is the name of a piece on the node.
func (f File) PieceID(n int) string {
	return base64.RawURLEncoding.EncodeToString(f.Hashes[n*hashSize : (n+1)*hashSize])
}

// PieceLen is the size of a piece before sealing. All but the last are full.
func (f File) PieceLen(n int) int { return int(min(f.Size-int64(n)*PieceSize, PieceSize)) }

// CleanFileName makes a name safe to show and to save under on any system.
func CleanFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		case !unicode.IsPrint(r): // also what could make "gpj.exe" look like "exe.jpg"
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	if name = strings.TrimRight(strings.TrimSpace(name), ". "); name == "" {
		return "file"
	}
	if runes := []rune(name); len(runes) > 100 {
		// The end has the extension.
		name = string(runes[:80]) + "…" + string(runes[len(runes)-19:])
	}
	return name
}

// CheckFile tells in words what is wrong with a file someone wants to send.
func CheckFile(size int64) error {
	if size <= 0 {
		return errors.New("the file is empty")
	}
	if size > MaxFileSize {
		return fmt.Errorf("files can be at most %d MB", MaxFileSize>>20)
	}
	return nil
}

// Check tells what is wrong with a file that a message describes. Nothing about
// its pieces can be relied on before.
func (f File) Check() error {
	if err := CheckFile(f.Size); err != nil {
		return err
	}
	if f.Name != CleanFileName(f.Name) || len(f.Type) > 100 || !utf8.ValidString(f.Type) {
		return errors.New("bad file name or type")
	}
	const maxSide = 1 << 16
	if f.Width < 0 || f.Height < 0 || f.Width > maxSide || f.Height > maxSide {
		return errors.New("bad picture size")
	}
	if len(f.Key) != chacha20poly1305.KeySize || len(f.Hashes) != Pieces(f.Size)*hashSize {
		return errors.New("bad file key or pieces")
	}
	return nil
}

// Files returns the files of a message and who sent it.
func (s *Store) Files(server, message string) (files []File, author string, err error) {
	var body []byte
	if err := s.db.QueryRow(`SELECT `+said+`, m.author FROM messages m JOIN entries e ON e.server = m.server AND e.id = m.id
		WHERE m.server = ? AND m.id = ?`, server, message).Scan(&body, &author); err != nil {
		return nil, "", fmt.Errorf("find message: %w", err)
	}
	return filesOf(body), author, nil
}

// InUse tells whether a message in a server that isn't deleted has a file. Anyone
// can put someone else's file in a message of their own, and the file stays as
// long as one of them does.
func (s *Store) InUse(server string, f File) (bool, error) {
	hashes, err := json.Marshal(f.Hashes) // as entries have them, which narrows it down
	if err != nil {
		return false, err
	}
	rows, err := s.db.Query(`SELECT `+said+` FROM messages m JOIN entries e ON e.server = m.server AND e.id = m.id
		WHERE m.server = ? AND instr(`+said+`, CAST(? AS BLOB))
			AND NOT EXISTS (SELECT 1 FROM revisions x WHERE x.server = m.server AND x.message = m.id
				AND x.author = m.author AND x.text IS NULL)`, server, string(hashes))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return false, err
		}
		for _, other := range filesOf(body) {
			if other.ID() == f.ID() {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

// UnsentFiles returns the files in our messages that no node has confirmed yet.
func (s *Store) UnsentFiles(server string) ([]File, error) {
	rows, err := s.db.Query(`SELECT `+said+` FROM entries e JOIN messages m ON m.server = e.server AND m.id = e.id
		WHERE e.server = ? AND e.unsent AND e.unsent = ? ORDER BY e.at`, server, waiting)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		out = append(out, filesOf(body)...)
	}
	return out, rows.Err()
}

// filesOf reads the files from what a stored entry said. This isn't left to SQLite, since
// it understands some JSON differently than what checked the entry. Versions of
// the app that didn't know about files didn't check them at all.
func filesOf(body []byte) []File {
	var c content
	if len(body) == 0 || json.Unmarshal(body, &c) != nil || validFiles(c.Files) != nil {
		return nil
	}
	return c.Files
}
