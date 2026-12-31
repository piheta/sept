package app

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/store"
)

// upload sends a file as the webview does, and returns its id for Send.
func (a *testApp) upload(server, name, kind string, data []byte) string {
	a.t.Helper()
	id := must(a.NewFile(server, name, kind, int64(len(data)), 640, 480))(a.t)
	for n := range store.Pieces(int64(len(data))) {
		piece := data[n*store.PieceSize : min((n+1)*store.PieceSize, len(data))]
		if err := a.AddPiece(id, n, base64.StdEncoding.EncodeToString(piece)); err != nil {
			a.t.Fatal(err)
		}
	}
	return id
}

func (a *testApp) sendFile(server string, data []byte) {
	a.t.Helper()
	id := a.upload(server, "data.bin", "application/octet-stream", data)
	if err := a.Send(server, a.general(server), "a file", "", []string{id}); err != nil {
		a.t.Fatal(err)
	}
}

// fetched returns the file in the last message that has one.
func (a *testApp) fetched(server string) []byte {
	a.t.Helper()
	messages, err := a.Messages(server, a.general(server), "", 100)
	messages = slices.DeleteFunc(messages, func(m Message) bool { return len(m.Files) == 0 })
	if err != nil || len(messages) == 0 {
		a.t.Fatal("no message with a file", err)
	}
	last := messages[len(messages)-1]
	if _, err := a.FetchFile(server, last.ID, 0, true); err != nil {
		a.t.Fatal(err)
	}
	data, err := os.ReadFile(a.files.path(server, last.Files[0].ID))
	if err != nil {
		a.t.Fatal(err)
	}
	return data
}

func (a *testApp) last(server string) Message {
	a.t.Helper()
	list := must(a.Messages(server, a.general(server), "", 1))(a.t)
	if len(list) == 0 {
		return Message{}
	}
	return list[0]
}

func (a *testApp) get(server, id, kind string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/files/"+server+"/"+id+"?type="+kind, nil))
	return w
}

func (a *testApp) kept() []string {
	list, _ := filepath.Glob(filepath.Join(a.dir, "files", "*", "*"))
	return list
}

func nodePieces(t *testing.T, n *testNode, query string, args ...any) (count int) {
	t.Helper()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "files.db")))(t)
	defer db.Close()
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func randomBytes(size int) []byte {
	out := make([]byte, size)
	rand.Read(out)
	return out
}

func TestFiles(t *testing.T) {
	n := startNode(t, "secret")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", "secret@"+n.addr))(t)
	eventually(t, "Alice is online", func() bool { return alice.state(server).Online })
	joinBy(t, alice, bob, server)
	bob.shutdown()

	// Two and a half pieces, with something to look for on the node.
	photo := append(randomBytes(5*store.PieceSize/2), []byte("plain to see")...)
	if err := alice.Send(server, alice.general(server), "", "", []string{
		alice.upload(server, "../me\u202egpj.exe", "image/png", photo), alice.upload(server, "notes.txt", "text/html", []byte("<script>")),
	}); err != nil {
		t.Fatal(err)
	}
	if got := nodePieces(t, n, `SELECT count(*) FROM pieces`); got != 4 {
		t.Errorf("the node has %d pieces, want 4", got)
	}
	if got := nodePieces(t, n, `SELECT count(*) FROM pieces WHERE instr(data, ?)`, []byte("plain to see")); got != 0 {
		t.Error("the node can read the file")
	}
	eventually(t, "the node confirms the message", func() bool { return !alice.last(server).Pending })
	alice.shutdown()

	// Alice is gone, so this has to come from the node.
	bob.start()
	eventually(t, "Bob gets the message", func() bool { return len(bob.last(server).Files) == 2 })
	m := bob.last(server)
	f := m.Files[0]
	if f.Name != ".._megpj.exe" || f.Size != int64(len(photo)) || f.Width != 640 || f.Height != 480 {
		t.Errorf("unexpected file %+v", f)
	}
	if got := bob.get(server, f.ID, f.Type).Code; got != http.StatusNotFound {
		t.Errorf("status %d before fetching", got)
	}
	for i := range m.Files {
		if pixels, err := bob.FetchFile(server, m.ID, i, true); err != nil || pixels != 0 { // neither is a picture
			t.Fatal(pixels, err)
		}
	}
	if !bob.saw(func(e any) bool { p, ok := e.(FileEvent); return ok && p.ID == f.ID && p.Done == f.Size }) {
		t.Error("no progress was reported")
	}
	w := bob.get(server, f.ID, f.Type)
	if !bytes.Equal(w.Body.Bytes(), photo) || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("got %d bytes of %s", w.Body.Len(), w.Header().Get("Content-Type"))
	}
	if got := bob.get(server, m.Files[1].ID, "text/html").Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("HTML from someone else is served as %s", got)
	}
	for _, path := range []string{"/files/" + server + "/../../sept-2.db", "/files/" + server + "/" + f.ID + "/..", "/files//" + f.ID} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.URL.Path = path
		if bob.ServeHTTP(w, r); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, w.Code)
		}
	}

	target := filepath.Join(t.TempDir(), "saved.exe") // Windows adds it otherwise
	bob.AskWhere = func(string) (string, error) { return target, nil }
	if err := bob.SaveFile(server, m.ID, 0); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(must(os.ReadFile(target))(t), photo) {
		t.Error("the saved copy differs")
	}
	bob.AskWhere = func(string) (string, error) { return "", nil }
	if err := bob.SaveFile(server, m.ID, 0); err != nil {
		t.Errorf("changing one's mind: %v", err)
	}

	// A quote of a message without text says what was in it.
	if err := bob.Send(server, bob.general(server), "nice", m.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := bob.last(server).Reply.Text; got != f.Name {
		t.Errorf("quoted as %q", got)
	}

	// Deleting the message deletes the files everywhere.
	alice.start()
	eventually(t, "Alice is online", func() bool { return alice.state(server).Online })
	if len(alice.kept()) != 2 || len(bob.kept()) != 2 {
		t.Fatalf("kept %v and %v", alice.kept(), bob.kept())
	}
	if err := alice.Remove(server, m.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the files are gone", func() bool {
		return len(alice.kept())+len(bob.kept()) == 0 && nodePieces(t, n, `SELECT count(*) FROM pieces`) == 0
	})
}

func TestUnfinishedFiles(t *testing.T) {
	n := startNode(t, "")
	alice := startApp(t, "Alice")
	server := must(alice.CreateServer("Den", n.addr))(t)
	eventually(t, "Alice is online", func() bool { return alice.state(server).Online })
	general := alice.general(server)

	for _, size := range []int64{0, -1, store.MaxFileSize + 1} {
		if _, err := alice.NewFile(server, "a", "", size, 0, 0); err == nil {
			t.Errorf("a file of %d bytes was accepted", size)
		}
	}
	id := must(alice.NewFile(server, "a", "", store.PieceSize+1, 0, 0))(t)
	if err := alice.AddPiece(id, 1, "AAAA"); err == nil {
		t.Error("a piece of the wrong size was accepted")
	}
	if err := alice.AddPiece(id, 1, "AA=="); err != nil {
		t.Error(err)
	}
	if err := alice.AddPiece(id, 1, "AQ=="); err == nil {
		t.Error("a piece was sealed twice") // with the same nonce
	}
	if err := alice.AddPiece(id, 2, "AA=="); err == nil {
		t.Error("a piece past the end was accepted")
	}
	if err := alice.Send(server, general, "", "", []string{id}); err == nil {
		t.Error("half a file was sent")
	}
	alice.DropFile(id)
	if err := alice.AddPiece(id, 0, ""); err == nil || len(alice.kept()) != 0 {
		t.Errorf("after cancelling: %v, %v", err, alice.kept())
	}

	must(alice.NewFile(server, "a", "", 5, 0, 0))(t)
	alice.shutdown()
	alice.start()
	if got := alice.kept(); len(got) != 0 {
		t.Errorf("left over after a restart: %v", got)
	}

	eventually(t, "Alice is online again", func() bool { return alice.state(server).Online })
	done := alice.upload(server, "a", "", []byte("hello"))
	if err := alice.Send(server, general, "look", "", []string{done, done}); err != nil {
		t.Error(err)
	}
	photo := alice.upload(server, "a.png", "image/png", picture(t, 30)) // which says that it's 640 x 480
	if err := alice.Send(server, general, "", "", []string{photo}); err != nil {
		t.Error(err)
	}
	if pixels, err := alice.FetchFile(server, alice.last(server).ID, 0, true); err != nil || pixels != 30*180 {
		t.Errorf("the picture has %d pixels: %v", pixels, err)
	}
	n.stop()
	eventually(t, "Alice is offline", func() bool { return !alice.state(server).Online })
	if _, err := alice.NewFile(server, "a", "", 5, 0, 0); err == nil || !strings.Contains(err.Error(), "connected") {
		t.Errorf("sending while offline: %v", err)
	}
	if _, err := alice.FetchFile(server, alice.last(server).ID, 0, true); err != nil {
		t.Errorf("our own file needs the node: %v", err)
	}
	if err := alice.LeaveServer(server); err != nil || len(alice.kept()) != 0 {
		t.Errorf("after leaving: %v, %v", err, alice.kept())
	}
}

// A node can lose files or tamper with them, but not pass off others.
func TestFilesFromBadNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	eventually(t, "Alice is online", func() bool { return alice.state(server).Online })
	joinBy(t, alice, bob, server)
	if err := alice.Send(server, alice.general(server), "", "", []string{alice.upload(server, "a", "", []byte("hello"))}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob gets the message", func() bool { return len(bob.last(server).Files) == 1 && alice.sent(server) })
	alice.shutdown() // or she would give it again
	eventually(t, "Bob is alone", func() (ok bool) {
		bob.locked(func() { ok = len(bob.people(bob.servers[server])) == 0 })
		return ok
	})

	for _, v := range []struct{ change, want string }{
		{`UPDATE pieces SET data = zeroblob(length(data))`, "something else"},
		{`DELETE FROM pieces`, "any more"},
	} {
		db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "files.db")+"?_pragma=busy_timeout(5000)"))(t)
		if _, err := db.Exec(v.change); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if _, err := bob.FetchFile(server, bob.last(server).ID, 0, true); err == nil || !strings.Contains(err.Error(), v.want) {
			t.Errorf("after %s: %v", v.change, err)
		}
	}
	if got := bob.kept(); len(got) != 0 {
		t.Errorf("kept %v", got)
	}
}

// A file whose pieces don't add up is refused before anything relies on them,
// whatever let it through.
func TestFileWithMissingPieces(t *testing.T) {
	n := startNode(t, "")
	alice := startApp(t, "Alice")
	server := must(alice.CreateServer("Den", n.addr))(t)
	f := store.File{Name: "a.gif", Type: "image/gif", Size: 3 * store.PieceSize, Key: randomBytes(32), Hashes: randomBytes(32)}
	if err := alice.fetch(server, f, alice.files.path(moving, f.ID())); err == nil {
		t.Error("fetched a file that lacks the hashes of two pieces")
	}
}

// Anyone can put someone else's file in a message of their own. Deleting that
// message leaves the file to whoever has it from the original.
func TestDeletingACopiedFile(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, mallory, server)
	if err := alice.Send(server, alice.general(server), "holiday", "", []string{alice.upload(server, "photo.jpg", "image/jpeg", randomBytes(1000))}); err != nil {
		t.Fatal(err)
	}
	var photo Message
	eventually(t, "Bob and Mallory see the photo", func() bool {
		photo = bob.last(server)
		return len(photo.Files) == 1 && len(mallory.last(server).Files) == 1
	})
	if _, err := bob.FetchFile(server, photo.ID, 0, true); err != nil {
		t.Fatal(err)
	}

	files, _, err := mallory.store.Files(server, photo.ID)
	if err != nil {
		t.Fatal(err)
	}
	copied := files[0]
	copied.Name = "mine.jpg"
	if err := mallory.App.write(server, store.Entry{Kind: store.KindText, Channel: mallory.general(server), Name: "Mallory", Files: []store.File{copied}}, ""); err != nil {
		t.Fatal(err)
	}
	mine := mallory.last(server).ID
	eventually(t, "everyone has the copy", func() bool { return alice.last(server).ID == mine && bob.last(server).ID == mine })
	if err := mallory.Remove(server, mine); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*testApp{alice, bob} {
		eventually(t, "the copy is gone", func() bool { return a.last(server).ID == photo.ID })
		a.locked(func() {}) // until it's done with the deletion
		if len(a.kept()) != 1 {
			t.Errorf("%s lost the photo", must(a.store.Name())(t))
		}
	}

	if err := alice.Remove(server, photo.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "deleting the original still removes it", func() bool { return len(alice.kept())+len(bob.kept()) == 0 })
}

// Mallory's app makes the node drop all files of a server. Whoever has them puts them back once Carol wants
// to see them.
func TestLostFiles(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, carol, mallory)
	data := randomBytes(store.PieceSize + 10)
	alice.sendFile(server, data)
	eventually(t, "everyone hears of it", func() bool { return len(bob.texts(server)) == 1 && len(carol.texts(server)) == 1 })
	wiped := func() {
		t.Helper()
		if err := client.Leave(t.Context(), n.addr, mallory.id, server, []byte("nothing"), true); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the files are gone", func() bool { return nodePieces(t, n, `SELECT count(*) FROM pieces`) == 0 })
	}
	wiped()
	if _, err := bob.FetchFile(server, bob.last(server).ID, 0, false); !errors.Is(err, client.ErrGone) || len(bob.kept()) > 0 {
		t.Errorf("Bob didn't click on it, and got %v", err)
	}
	if got := bob.fetched(server); !bytes.Equal(got, data) { // from Alice
		t.Errorf("Bob got %d bytes", len(got))
	}
	alice.shutdown()
	wiped()
	if got := carol.fetched(server); !bytes.Equal(got, data) { // from Bob, who looked at it
		t.Errorf("Carol got %d bytes", len(got))
	}

	// They don't do it again and again.
	wiped()
	message := bob.last(server).ID
	bob.locked(func() { bob.giveAgain(bob.servers[server], message) })
	time.Sleep(6 * time.Second)
	if got := nodePieces(t, n, `SELECT count(*) FROM pieces`); got > 0 {
		t.Errorf("Bob gave %d pieces again", got)
	}
	if f := bob.files; f.mayGive("other", maxAgain-int64(len(data))+1) || !f.mayGive("other", maxAgain-int64(len(data))) {
		t.Error("Bob gives too much or too little in a day")
	}
}

func TestExtensions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "taken.zip"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ chosen, name, want string }{
		{"sept-windows", "sept-windows.zip", "sept-windows.zip"},
		{"sept-windows.zip", "sept-windows.zip", "sept-windows.zip"},
		{"SEPT.ZIP", "sept-windows.zip", "SEPT.ZIP"},
		{"renamed", "sept-windows.zip", "renamed.zip"},
		{"v1.2", "v1.2.zip", "v1.2.zip"},
		{"backup.tar", "backup.tar.gz", "backup.tar.gz"},
		{"photo.jpeg", "photo.jpg", "photo.jpeg"},
		{"taken", "taken.zip", "taken (2).zip"},
		{"LICENSE", "LICENSE", "LICENSE"},
		{".profile", ".profile", ".profile"},
	} {
		if got := withExtension(filepath.Join(dir, c.chosen), c.name); got != filepath.Join(dir, c.want) {
			t.Errorf("%s saved as %s: %s, want %s", c.name, c.chosen, filepath.Base(got), c.want)
		}
	}
}
