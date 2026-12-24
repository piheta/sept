package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Files are sealed with a key of their own and stored on the node in pieces.
// The key and the hashes of the pieces are in the message. A file that was sent
// or looked at stays on this device, under files/{server}/{id}. People who are
// connected directly get it from there, see askNear.

const (
	// unfinished marks files that aren't complete yet.
	unfinished = ".part"
	// fetchesAtOnce is how many files are fetched at the same time, and
	// piecesAtOnce how many pieces of each.
	fetchesAtOnce = 3
	piecesAtOnce  = 3
	// moving has the GIFs of profiles in place of those of a server. No server has
	// an id this short.
	moving = "moving"
)

// files is the state of files on their way in or out.
type files struct {
	dir   string
	slots chan struct{} // limits fetches

	mu      sync.Mutex
	uploads map[string]*upload
	fetches map[string]*download // by path
}

type upload struct {
	server string
	conn   *client.Conn
	file   store.File
	out    *os.File
	path   string
	ctx    context.Context
	cancel context.CancelFunc
	taken  []atomic.Bool // pieces AddPiece had, which are sealed only once
	sent   []atomic.Bool // pieces we are done with
	missed atomic.Bool   // the node doesn't have all of them
}

type download struct {
	done chan struct{}
	err  error
}

func newFiles(dir string) (*files, error) {
	f := &files{
		dir: filepath.Join(dir, "files"), slots: make(chan struct{}, fetchesAtOnce),
		uploads: map[string]*upload{}, fetches: map[string]*download{},
	}
	// What was interrupted when the app closed starts over.
	left, err := filepath.Glob(filepath.Join(f.dir, "*", "*"+unfinished))
	for _, path := range left {
		err = errors.Join(err, os.Remove(path))
	}
	return f, err
}

// close lets go of what wasn't sent. The next start removes it, which Windows
// refuses while a file is open.
func (f *files) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.uploads {
		u.out.Close()
	}
}

func (f *files) path(server, id string) string { return filepath.Join(f.dir, server, id) }

// create makes an empty file that rename completes.
func (f *files) create(server string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Join(f.dir, server), 0o700); err != nil {
		return nil, err
	}
	return os.CreateTemp(filepath.Join(f.dir, server), "*"+unfinished)
}

// cipherOf returns what seals and opens a file, and the nonce of a piece. Every
// file has its own key, so the number of the piece is enough.
func cipherOf(key []byte, n int) (seal func(data []byte) []byte, open func(data []byte) ([]byte, error), err error) {
	aead, err := chacha20poly1305.New(key)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, chacha20poly1305.NonceSize)
	nonce[0], nonce[1] = byte(n), byte(n>>8)
	return func(data []byte) []byte { return aead.Seal(nil, nonce, data, nil) },
		func(data []byte) ([]byte, error) { return aead.Open(nil, nonce, data, nil) }, nil
}

// NewFile starts sending a file. The webview passes its contents to AddPiece,
// and the id that is returned here to Send. Width and height are 0 for anything
// that isn't a picture or video.
//
// Without a server it is a GIF for SetPicture, which stays here for now.
func (a *App) NewFile(server, name, kind string, size int64, width, height int) (string, error) {
	if err := store.CheckFile(size); err != nil {
		return "", err
	}
	if server == "" {
		if size > store.MaxMoving {
			return "", fmt.Errorf("GIFs can be at most %d MB", store.MaxMoving>>20)
		}
		return a.newUpload(moving, nil, name, kind, size, width, height)
	}
	a.mu.Lock()
	s, err := a.server(server)
	var online bool
	var conn *client.Conn // nil if the node is gone, see catchUp
	if err == nil && s.waits() {
		err = errors.New("accept the request before you send files")
	}
	if err == nil {
		online = s.reachable() || a.notes(s) // notes keep their files here
		if s.caughtUp {
			conn = s.link.conn
		}
	}
	a.mu.Unlock()
	if err != nil {
		return "", err
	}
	if !online {
		return "", errors.New("files can only be sent while you're connected")
	}
	return a.newUpload(server, conn, name, kind, size, width, height)
}

// canWait tells whether files don't have to be on the node behind conn. Either it
// is gone and there is someone near who can get them from us, or the server isn't
// on it any more.
func (a *App) canWait(server string, conn *client.Conn) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[server]
	return s != nil && (s.link.conn != conn || (!s.caughtUp && len(s.near) > 0))
}

// allOn tells whether the node behind conn has all of these uploads.
func (f *files) allOn(conn *client.Conn, ids []string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		if u := f.uploads[id]; u != nil && (u.conn != conn || u.missed.Load()) {
			return false
		}
	}
	return true
}

// newUpload keeps the file under files/{place}, and sends it if there is a
// connection to send it over.
func (a *App) newUpload(place string, conn *client.Conn, name, kind string, size int64, width, height int) (string, error) {
	key := make([]byte, chacha20poly1305.KeySize)
	rand.Read(key)
	out, err := a.files.create(place)
	if err != nil {
		return "", err
	}
	pieces := store.Pieces(size)
	u := &upload{
		server: place, conn: conn, out: out, path: out.Name(), taken: make([]atomic.Bool, pieces), sent: make([]atomic.Bool, pieces),
		file: store.File{
			Name: store.CleanFileName(name), Type: kind, Size: size, Width: width, Height: height,
			Key: key, Hashes: make([]byte, pieces*32),
		},
	}
	u.ctx, u.cancel = context.WithCancel(a.ctx)
	id := rand.Text()
	a.files.mu.Lock()
	a.files.uploads[id] = u
	a.files.mu.Unlock()
	return id, nil
}

func (f *files) upload(id string) (*upload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u := f.uploads[id]; u != nil {
		return u, nil
	}
	return nil, errors.New("sending the file was cancelled")
}

// AddPiece seals the nth piece of a file and returns once the node has it.
// Several can be on their way at once.
func (a *App) AddPiece(id string, n int, data string) error {
	u, err := a.files.upload(id)
	if err != nil {
		return err
	}
	if n < 0 || n >= len(u.sent) {
		return errors.New("no such piece")
	}
	plain, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(plain) != u.file.PieceLen(n) {
		return errors.New("the file changed while it was being sent")
	}
	// The number of a piece is its nonce, and two pieces sealed under the same
	// one give each other away.
	if !u.taken[n].CompareAndSwap(false, true) {
		return errors.New("that piece was sent already")
	}
	if _, err := u.out.WriteAt(plain, int64(n)*store.PieceSize); err != nil {
		return err
	}
	seal, _, err := cipherOf(u.file.Key, n)
	if err != nil {
		return err
	}
	sealed := seal(plain)
	if u.conn != nil {
		if a.canWait(u.server, u.conn) { // it may be gone, and we would try for a while
			u.missed.Store(true)
		} else if err := u.conn.Put(u.ctx, u.server, sealed); err != nil {
			if !a.canWait(u.server, u.conn) {
				return err
			}
			u.missed.Store(true)
		}
	}
	hash, _ := base64.RawURLEncoding.DecodeString(proto.PieceID(sealed))
	copy(u.file.Hashes[n*32:], hash)
	u.sent[n].Store(true)
	return nil
}

// DropFile stops sending a file.
func (a *App) DropFile(id string) {
	a.files.mu.Lock()
	u := a.files.uploads[id]
	delete(a.files.uploads, id)
	a.files.mu.Unlock()
	if u == nil {
		return
	}
	u.cancel()
	u.out.Close()
	if err := os.Remove(u.path); err != nil {
		slog.Warn("remove unsent file", "error", err)
	}
}

// finish turns uploads into the files of a message.
func (a *App) finish(server string, ids []string) ([]store.File, error) {
	var out []store.File
	for _, id := range ids {
		u, err := a.files.upload(id)
		if err != nil {
			return nil, err
		}
		complete := u.server == server
		for i := range u.sent {
			complete = complete && u.sent[i].Load()
		}
		if !complete {
			return nil, errors.New("the file hasn't been sent completely")
		}
		path := a.files.path(server, u.file.ID())
		if u.path != path {
			if err := errors.Join(u.out.Close(), os.Rename(u.path, path)); err != nil {
				return nil, err
			}
			u.path = path
		}
		out = append(out, u.file)
	}
	return out, nil
}

// done forgets about uploads that were used.
func (f *files) done(ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		if u := f.uploads[id]; u != nil {
			u.cancel()
			delete(f.uploads, id)
		}
	}
}

// find returns the nth file of a message and where it is or will be.
func (a *App) find(server, message string, n int) (f store.File, path string, err error) {
	list, _, err := a.store.Files(server, message)
	if err != nil {
		return f, "", err
	}
	if n < 0 || n >= len(list) {
		return f, "", errors.New("no such file")
	}
	return list[n], a.files.path(server, list[n].ID()), nil
}

// FetchFile returns once the nth file of a message is on this device, where
// ServeHTTP finds it.
func (a *App) FetchFile(server, message string, n int) error {
	f, path, err := a.find(server, message, n)
	if err != nil {
		return err
	}
	return a.fetch(server, f, path)
}

// fetch gets a file from someone in a server or its node, unless it is at path
// already.
func (a *App) fetch(server string, f store.File, path string) error {
	if err := f.Check(); err != nil {
		return err // such as fewer hashes than pieces, which nothing below expects
	}
	a.files.mu.Lock()
	d := a.files.fetches[path]
	if d != nil {
		a.files.mu.Unlock()
		<-d.done
		return d.err
	}
	if _, err := os.Stat(path); err == nil {
		a.files.mu.Unlock()
		return nil
	}
	d = &download{done: make(chan struct{})}
	a.files.fetches[path] = d
	a.files.mu.Unlock()

	d.err = a.fetchFile(server, f, path)
	a.files.mu.Lock()
	delete(a.files.fetches, path)
	a.files.mu.Unlock()
	close(d.done)
	return d.err
}

func (a *App) fetchFile(server string, f store.File, path string) (err error) {
	select {
	case a.files.slots <- struct{}{}:
		defer func() { <-a.files.slots }()
	case <-a.ctx.Done():
		return a.ctx.Err()
	}
	a.mu.Lock()
	s, err := a.server(server)
	var conn *client.Conn
	if err == nil {
		conn = s.link.conn
	}
	a.mu.Unlock()
	if err != nil {
		return err
	}
	place, sources := filepath.Base(filepath.Dir(path)), a.nearSources(s)
	out, err := a.files.create(place)
	if err != nil {
		return err
	}
	defer func() {
		out.Close()
		if err != nil {
			os.Remove(out.Name())
		}
	}()

	ctx, cancel := context.WithCancelCause(a.ctx)
	defer cancel(nil)
	var next, done atomic.Int64
	var workers sync.WaitGroup
	for range piecesAtOnce {
		workers.Go(func() {
			for ctx.Err() == nil {
				n := int(next.Add(1) - 1)
				if n >= store.Pieces(f.Size) {
					return
				}
				sealed := askNear(ctx, sources, server, place, f, n)
				if sealed == nil {
					var err error
					if sealed, err = conn.Get(ctx, server, f.PieceID(n)); err != nil {
						cancel(err)
						return
					}
				}
				if err := writePiece(sealed, f, n, out); err != nil {
					cancel(err)
					return
				}
				a.emit(EventFile, FileEvent{ID: f.ID(), Done: done.Add(int64(f.PieceLen(n)))})
			}
		})
	}
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(out.Name(), path)
}

func writePiece(sealed []byte, f store.File, n int, out *os.File) error {
	if proto.PieceID(sealed) != f.PieceID(n) {
		return errors.New("the node sent something else than this file")
	}
	_, open, err := cipherOf(f.Key, n)
	if err != nil {
		return err
	}
	plain, err := open(sealed)
	if err != nil || len(plain) != f.PieceLen(n) {
		return errors.New("the file is damaged")
	}
	_, err = out.WriteAt(plain, int64(n)*store.PieceSize)
	return err
}

// pieceOf reads and seals the nth piece of a file at path. Of f it only needs the
// size and the key.
func pieceOf(path string, f store.File, n int) ([]byte, error) {
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	plain := make([]byte, f.PieceLen(n))
	if _, err := in.ReadAt(plain, int64(n)*store.PieceSize); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	seal, _, err := cipherOf(f.Key, n)
	if err != nil {
		return nil, err
	}
	return seal(plain), nil
}

// giveFile gives a node those pieces of a file that it lacks.
func (a *App) giveFile(conn *client.Conn, server, path string, f store.File) error {
	for n := range store.Pieces(f.Size) {
		if err := conn.Has(a.ctx, server, f.PieceID(n)); err == nil {
			continue
		} else if !errors.Is(err, client.ErrGone) {
			return err
		}
		piece, err := pieceOf(path, f, n)
		if err != nil {
			return err
		}
		if err := conn.Put(a.ctx, server, piece); err != nil {
			return err
		}
	}
	return nil
}

// withExtension adds the extension of name to a path that lost it. Windows hides
// extensions by default, also in the window that asks where to save, and nothing
// opens without one.
func withExtension(path, name string) string {
	ext := filepath.Ext(name)
	if ext == "" || ext == name || strings.EqualFold(filepath.Ext(path), ext) {
		return path
	}
	if filepath.Ext(path) != "" && filepath.Base(path) != strings.TrimSuffix(name, ext) {
		return path // they chose another one
	}
	whole := path + ext
	for n := 2; ; n++ { // nobody was asked about replacing this one
		if _, err := os.Stat(whole); err != nil {
			return whole
		}
		whole = fmt.Sprintf("%s (%d)%s", path, n, ext)
	}
}

// SaveFile lets the user choose where to put a copy of a file.
func (a *App) SaveFile(server, message string, n int) error {
	f, path, err := a.find(server, message, n)
	if err != nil {
		return err
	}
	if err := a.FetchFile(server, message, n); err != nil {
		return err
	}
	target, err := a.AskWhere(f.Name)
	if err != nil || target == "" {
		return err // "" when they changed their mind
	}
	if runtime.GOOS == "windows" {
		target = withExtension(target, f.Name)
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return fmt.Errorf("save the file: %w", err)
	}
	if runtime.GOOS == "windows" {
		// Windows warns before opening programs from elsewhere, if they are marked
		// like this. On a Mac, LSFileQuarantineEnabled does the same.
		if err := os.WriteFile(target+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600); err != nil {
			slog.Warn("mark saved file", "error", err)
		}
	}
	return nil
}

// forget removes the files of a message that its author deleted, from this
// device unless another message has them too, and, if they were ours, from the
// node.
func (a *App) forget(s *server, message, author string) {
	list, sender, err := a.store.Files(s.ID, message)
	if err != nil || sender != author {
		return // a message we don't have, or that isn't theirs
	}
	conn := s.link.conn
	for _, f := range list {
		switch used, err := a.store.InUse(s.ID, f); {
		case err != nil:
			slog.Error("find file", "error", err)
		case !used:
			if err := os.Remove(a.files.path(s.ID, f.ID())); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("remove file", "error", err)
			}
		}
		if author != a.id.Key() {
			continue
		}
		a.running.Go(func() {
			for n := range store.Pieces(f.Size) {
				if err := conn.Delete(a.ctx, s.ID, f.PieceID(n)); err != nil {
					slog.Info("delete file from node", "error", err) // it expires anyway
					return
				}
			}
		})
	}
}

var (
	servable        = regexp.MustCompile(`^/files/(moving|[A-Za-z0-9_-]{16,64})/([A-Za-z0-9_-]{43})$`)
	fileID          = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	servablePicture = regexp.MustCompile(`^/pictures/([A-Za-z0-9_-]{43})$`)
)

// pictures are the types the webview may show directly. None of them can run
// anything, which SVG could.
var pictures = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif", "image/bmp"}

// ServeHTTP gives the webview the files that are on this device, and the pictures
// of profiles.
//
//wails:ignore
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if match := servablePicture.FindStringSubmatch(r.URL.Path); match != nil {
		a.servePicture(w, match[1])
		return
	}
	match := servable.FindStringSubmatch(r.URL.Path)
	if match == nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(a.files.path(match[1], match[2]))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "can't read the file", http.StatusInternalServerError)
		return
	}
	kind := strings.ToLower(r.URL.Query().Get("type"))
	if !slices.Contains(pictures, kind) {
		kind = "application/octet-stream"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

func (a *App) servePicture(w http.ResponseWriter, id string) {
	data, err := a.store.Picture(id)
	if err != nil {
		slog.Error("read picture", "error", err)
	}
	if data == nil {
		http.Error(w, "no such picture", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// The id is made from the contents, so they never change.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Write(data)
}
