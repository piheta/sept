package app

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/store"
)

func jpegOf(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// profileOf is how others look to this app.
func (a *testApp) profileOf(server string, other *testApp) Profile {
	a.t.Helper()
	for _, m := range a.state(server).Members {
		if m.Key == other.id.Key() {
			return m.Profile
		}
	}
	return Profile{}
}

func (a *testApp) entries(server string) int {
	a.t.Helper()
	ids, err := a.store.IDs(server, allBuckets())
	if err != nil {
		a.t.Fatal(err)
	}
	n := 0
	for _, list := range ids {
		n += len(list)
	}
	return n
}

func allBuckets() (out []byte) {
	for i := range 256 {
		out = append(out, byte(i))
	}
	return out
}

func TestProfiles(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	picture, background := jpegOf(t, 256, 256), jpegOf(t, 864, 288)

	// Before there is any server.
	if err := alice.SetAbout("I was here first"); err != nil {
		t.Fatal(err)
	}
	if err := alice.SetPicture(store.PartPicture, base64.StdEncoding.EncodeToString(picture), ""); err != nil {
		t.Fatal(err)
	}
	state := must(alice.GetState())(t)
	if state.Me.Profile.About != "I was here first" || state.Me.Profile.Picture == "" {
		t.Fatalf("own profile: %+v", state.Me)
	}
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	eventually(t, "Bob sees Alice's profile", func() bool { return bob.profileOf(server, alice) == state.Me.Profile })
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		bob.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	w := get("/pictures/" + state.Me.Profile.Picture)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), picture) || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("the picture: %d %v", w.Code, w.Header())
	}
	if w := get("/pictures/" + state.Me.Profile.Picture[:42] + "_"); w.Code != 404 || w.Header().Get("Cache-Control") != "" {
		t.Errorf("a picture nobody has: %d %v", w.Code, w.Header())
	}

	// Changes reach people who are offline, also those made while disconnected.
	bob.shutdown()
	n.stop()
	eventually(t, "Alice is offline", func() bool { return !alice.state(server).Online })
	if err := alice.SetPicture(store.PartBackground, base64.StdEncoding.EncodeToString(background), ""); err != nil {
		t.Fatal(err)
	}
	if err := alice.SetPicture(store.PartPicture, "", ""); err != nil {
		t.Fatal(err)
	}
	n.start()
	eventually(t, "Alice is back", func() bool { return alice.state(server).Online })
	bob.start()
	want := must(alice.GetState())(t).Me.Profile
	if want.Picture != "" || want.Background == "" {
		t.Fatalf("own profile: %+v", want)
	}
	eventually(t, "Bob sees the changes", func() bool { return bob.profileOf(server, alice) == want })

	// Whoever joins later sees everyone, and connecting again doesn't repeat it.
	joinBy(t, bob, carol, server)
	eventually(t, "Carol sees Alice", func() bool { return carol.profileOf(server, alice) == want })
	eventually(t, "Alice knows Carol", func() bool { return alice.entries(server) == carol.entries(server) })
	before := alice.entries(server)
	alice.shutdown()
	alice.start()
	eventually(t, "Alice is back", func() bool { return alice.state(server).Online })
	if after := alice.entries(server); after != before {
		t.Errorf("starting again wrote %d entries", after-before)
	}

	// A second server gets the profile as well, and a picture is gone with the last.
	other := must(alice.CreateServer("Other", n.addr))(t)
	eventually(t, "the other server has it too", func() bool { return alice.profileOf(other, alice) == want })
	if err := bob.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	if w := get("/pictures/" + want.Background); w.Code != 404 {
		t.Errorf("Bob still has the background after leaving: %d", w.Code)
	}
	if err := alice.SetPicture("about", "", ""); err == nil {
		t.Error("an unknown part was accepted")
	}
}

// gifOf makes a GIF of two frames. Comments make it as large as it should be.
func gifOf(t *testing.T, side, size int) []byte {
	t.Helper()
	frame := func(c byte) *image.Paletted {
		p := image.NewPaletted(image.Rect(0, 0, side, side), color.Palette{color.Black, color.White})
		for i := range p.Pix {
			p.Pix[i] = c
		}
		return p
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, &gif.GIF{Image: []*image.Paletted{frame(0), frame(1)}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	return append(out.Bytes(), randomBytes(max(0, size-out.Len()))...)
}

func (a *testApp) setGIF(part string, still, data []byte) error {
	id := a.upload("", "me.gif", "image/gif", data)
	return a.SetPicture(part, base64.StdEncoding.EncodeToString(still), id)
}

func (a *testApp) gifs() []string {
	found, _ := filepath.Glob(filepath.Join(a.dir, "files", moving, "*"))
	return found
}

func TestGIFs(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	still, wave, dance := jpegOf(t, 256, 256), gifOf(t, 200, 2_500_000), gifOf(t, 100, 0)
	if err := alice.setGIF(store.PartPicture, still, wave); err != nil { // there is no server yet
		t.Fatal(err)
	}
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	own := must(alice.GetState())(t).Me.Profile
	eventually(t, "Bob sees the picture", func() bool { return bob.profileOf(server, alice) == own })
	show := func(a *testApp, picture string) []byte {
		t.Helper()
		_, id, _ := strings.Cut(picture, ".")
		url, err := a.FetchGIF(id)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/gif" {
			t.Fatalf("%s: %d %v", url, w.Code, w.Header())
		}
		return w.Body.Bytes()
	}
	if !bytes.Equal(show(bob, own.Picture), wave) || !bytes.Equal(show(alice, own.Picture), wave) {
		t.Error("the GIF differs")
	}
	if first, _, _ := strings.Cut(own.Picture, "."); len(must(bob.store.Picture(first))(t)) != len(still) {
		t.Error("there is no still picture")
	}

	// The node drops old files. Whoever shows a GIF brings it back.
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "files.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000; DELETE FROM pieces`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	carol := startApp(t, "Carol")
	joinBy(t, alice, carol, server)
	eventually(t, "Carol sees the picture", func() bool { return carol.profileOf(server, alice) == own })
	_, id, _ := strings.Cut(own.Picture, ".")
	if _, err := carol.FetchGIF(id); err == nil {
		t.Fatal("the node still has it")
	}
	entries := alice.entries(server)
	alice.shutdown()
	alice.start()
	eventually(t, "Carol gets the GIF", func() bool { _, err := carol.FetchGIF(id); return err == nil })
	if got := alice.entries(server); got != entries {
		t.Errorf("starting again wrote %d entries", got-entries)
	}

	// Others replace it, and nothing is left behind.
	if err := alice.setGIF(store.PartPicture, still, dance); err != nil {
		t.Fatal(err)
	}
	own = must(alice.GetState())(t).Me.Profile
	eventually(t, "Bob sees the other GIF", func() bool { return bob.profileOf(server, alice) == own })
	if !bytes.Equal(show(bob, own.Picture), dance) {
		t.Error("the second GIF differs")
	}
	if len(alice.gifs()) != 1 || len(bob.gifs()) != 1 {
		t.Errorf("left behind: %v %v", alice.gifs(), bob.gifs())
	}
	if err := bob.LeaveServer(server); err != nil || len(bob.gifs()) != 0 {
		t.Errorf("still there after leaving: %v %v", bob.gifs(), err)
	}

	for name, data := range map[string][]byte{"text": []byte("not a GIF"), "too wide": gifOf(t, 2049, 0)} {
		if err := alice.setGIF(store.PartPicture, still, data); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := alice.NewFile("", "big.gif", "image/gif", store.MaxMoving+1, 0, 0); err == nil {
		t.Error("a GIF that is too large was accepted")
	}
	if got := must(alice.GetState())(t).Me.Profile; got != own || len(alice.gifs()) != 1 {
		t.Errorf("a refused GIF changed something: %+v %v", got, alice.gifs())
	}
}
