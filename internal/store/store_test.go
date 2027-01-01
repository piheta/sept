package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

const server = "room"

func TestMain(m *testing.M) {
	identity.Settled = 0 // no test can wait for a day
	os.Exit(m.Run())
}

func newStore(t *testing.T, name, owner string) *Store {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.SetName(name); err != nil {
		t.Fatal(err)
	}
	if owner == "" {
		owner = id.Key()
	}
	if err := s.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: owner, Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	return s
}

func add(t *testing.T, s *Store, e Entry) Signed {
	t.Helper()
	signed, err := s.Append(server, e)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// must is for calls that return a value too: must(f())(t).
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func receive(t *testing.T, s *Store, entries ...Signed) {
	t.Helper()
	for _, e := range entries {
		if _, _, err := s.Receive(server, e); err != nil {
			t.Fatal(err)
		}
	}
}

func page(t *testing.T, s *Store) []Message {
	t.Helper()
	m, err := s.Messages(server, "general", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Members receive the same entries in different orders, and must still end up
// looking at the same conversation.
func TestOrderDoesNotMatter(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())

	log := []Signed{
		add(t, alice, Entry{Kind: KindServer, Name: "Renamed"}),
		add(t, alice, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"}),
		add(t, alice, Entry{Kind: KindText, Channel: "general", Name: "Alice", Text: "first"}),
		add(t, alice, Entry{Kind: KindText, Channel: "general", Name: "Alice", Text: "second"}),
	}
	receive(t, bob, log...)
	time.Sleep(10 * time.Millisecond) // Alice's entries are a millisecond apart, even if written at once
	first, second := page(t, alice)[0].ID, page(t, alice)[1].ID
	log = append(log,
		add(t, bob, Entry{Kind: KindText, Channel: "general", Name: "Bob", Text: "reply", Target: first}),
		add(t, bob, Entry{Kind: KindReact, Target: first, Emote: "KEKW"}),
		add(t, bob, Entry{Kind: KindReact, Target: second, Emote: "KEKW"}),
		add(t, bob, Entry{Kind: KindReact, Target: second, Emote: "KEKW", Off: true}),
		add(t, bob, Entry{Kind: KindEdit, Target: first, Text: "not Bob's to edit"}),
		add(t, alice, Entry{Kind: KindEdit, Target: first, Text: "first, edited"}),
		add(t, alice, Entry{Kind: KindEdit, Target: first, Text: "first, edited twice"}),
		add(t, alice, Entry{Kind: KindDelete, Target: second}),
		add(t, alice, Entry{Kind: KindChannel, Channel: "later", Name: "later", Type: "voice"}),
		add(t, alice, Entry{Kind: KindChannel, Channel: "general", Name: "lobby", Type: "text"}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: picture(t, 10, 10)}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartAbout, Text: "older"}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartAbout, Text: "newer"}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: picture(t, 20, 20)}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartBackground, Data: picture(t, 30, 10)}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartBackground}),
	)

	type view struct {
		Messages []Message
		Channels []Channel
		Name     string
		Bob      Member
	}
	look := func(s *Store) view {
		v := view{Messages: page(t, s)}
		for i := range v.Messages {
			v.Messages[i].Pending = false
		}
		servers, err := s.Servers()
		if err != nil {
			t.Fatal(err)
		}
		v.Name = servers[0].Name
		if v.Channels, err = s.Channels(server); err != nil {
			t.Fatal(err)
		}
		for i := range v.Channels {
			v.Channels[i].Unread = 0
		}
		members, err := s.Members(server)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range members {
			if m.Key == bob.id.Key() {
				v.Bob = m
			}
		}
		return v
	}

	receive(t, alice, log...)
	want := look(alice)
	if len(want.Messages) != 2 || want.Messages[0].Text != "first, edited twice" || want.Messages[0].Edited == 0 {
		t.Fatalf("unexpected conversation: %+v", want.Messages)
	}
	if r := want.Messages[1].Reply; r == nil || r.Text != "first, edited twice" || r.Name != "Alice" {
		t.Fatalf("unexpected quote: %+v", r)
	}
	if want.Name != "Renamed" || want.Channels[0].Name != "lobby" {
		t.Fatalf("unexpected server: %q %+v", want.Name, want.Channels)
	}
	if want.Bob.Name != "Bob" || want.Bob.Profile != (Profile{Picture: pictureID(picture(t, 20, 20), nil), About: "newer"}) {
		t.Fatalf("unexpected profile: %+v", want.Bob)
	}

	for range 25 {
		rand.Shuffle(len(log), func(i, j int) { log[i], log[j] = log[j], log[i] })
		carol := newStore(t, "Carol", alice.id.Key())
		receive(t, carol, log...)
		receive(t, carol, log...) // duplicates are harmless
		if got := look(carol); !reflect.DeepEqual(got, want) {
			t.Fatalf("order changed the outcome\n got %+v\nwant %+v", got, want)
		}
	}
}

func TestRejectsForgeries(t *testing.T) {
	alice := newStore(t, "Alice", "")
	mallory := newStore(t, "Mallory", alice.id.Key())

	genuine := add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "hello"})
	if padded := (Entry{Device: alice.id.Key() + "\n", Kind: KindText, Channel: "general", Text: "hi"}); true {
		signed, err := sign(alice.id, server, padded)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := mallory.Receive(server, signed); err == nil {
			t.Error("accepted a second spelling of the same key")
		}
	}
	tampered := genuine
	tampered.Body = []byte(string(genuine.Body[:len(genuine.Body)-2]) + ` }`)
	if _, _, err := mallory.Receive(server, tampered); err == nil {
		t.Error("accepted a changed body")
	}
	if _, _, err := mallory.Receive("another room", genuine); err == nil {
		t.Error("accepted an entry replayed from another server")
	}

	forged, err := sign(mallory.id, server, Entry{Device: alice.id.Key(), Kind: KindText, Channel: "general", Text: "I am Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := alice.Receive(server, forged); err == nil {
		t.Error("accepted an entry signed by someone else")
	}

	// Validly signed, but only the owner may manage the server.
	receive(t, alice,
		signedBy(t, mallory.id, Entry{Kind: KindChannel, Channel: "evil", Name: "evil", Type: "text"}),
		signedBy(t, mallory.id, Entry{Kind: KindServer, Name: "Mallory's"}))
	channels, _ := alice.Channels(server)
	servers, _ := alice.Servers()
	if len(channels) != 0 || servers[0].Name != "Test" {
		t.Errorf("a member changed the server: %+v %+v", channels, servers)
	}
}

// Two members with different parts of the history both end up with all of it.
func TestComparing(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	var log []Signed
	for i := range 600 {
		e := Entry{Kind: KindText, Channel: "general", Text: fmt.Sprint(i)}
		log = append(log, add(t, alice, e))
		if i%3 == 0 {
			add(t, bob, e)
		}
	}
	receive(t, bob, log[:300]...)

	digests := func() (a, b []byte) {
		t.Helper()
		a, err := alice.Digest(server)
		if err != nil {
			t.Fatal(err)
		}
		if b, err = bob.Digest(server); err != nil {
			t.Fatal(err)
		}
		return a, b
	}
	differing := Differing(digests())
	if len(differing) < 100 {
		t.Fatalf("only %d buckets differ", len(differing))
	}
	give := func(from, to *Store) {
		t.Helper()
		lists, err := from.IDs(server, differing)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, ids := range lists {
			all = append(all, ids...)
		}
		for {
			lacking, err := to.Lacking(server, all)
			if err != nil {
				t.Fatal(err)
			}
			if len(lacking) == 0 {
				return
			}
			entries, err := from.Entries(server, lacking, 4000)
			if err != nil || len(entries) == 0 || len(entries) > 50 {
				t.Fatalf("got %d entries, %v", len(entries), err)
			}
			receive(t, to, entries...)
		}
	}
	give(alice, bob)
	give(bob, alice)
	if differing = Differing(digests()); len(differing) != 0 {
		t.Errorf("%d buckets still differ", len(differing))
	}
	a, _ := alice.Messages(server, "general", "", 1000)
	b, _ := bob.Messages(server, "general", "", 1000)
	if len(a) != 800 || len(b) != 800 {
		t.Errorf("Alice has %d messages and Bob %d, want 800", len(a), len(b))
	}
}

func TestUnreadAndUnsent(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	receive(t, bob,
		add(t, alice, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"}),
		add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "one"}),
		add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "hey @[Bob" + MentionOf(bob.id.Key())}))

	old, err := sign(alice.id, server, Entry{Device: alice.id.Key(), SentAt: time.Now().Add(-time.Hour).UnixMilli(),
		Kind: KindText, Channel: "general", Text: "before Bob joined"})
	if err != nil {
		t.Fatal(err)
	}
	receive(t, bob, old)

	check := func(unread, mentions int) {
		t.Helper()
		c, err := bob.Channels(server)
		if err != nil || len(c) != 1 || c[0].Unread != unread || c[0].Mentions != mentions {
			t.Errorf("channels = %+v, %v; want %d unread, %d mentions", c, err, unread, mentions)
		}
	}
	check(2, 1)
	if err := bob.MarkRead(server, "general"); err != nil {
		t.Fatal(err)
	}
	check(0, 0)

	add(t, bob, Entry{Kind: KindText, Channel: "general", Text: "mine"})
	check(0, 0)
	unsent, seqs, err := bob.Unsent(server, 10)
	if err != nil || len(unsent) != 1 {
		t.Fatalf("unsent = %v, %v", unsent, err)
	}
	pending := func() bool {
		return slices.ContainsFunc(page(t, bob), func(m Message) bool { return m.Text == "mine" && m.Pending })
	}
	if !pending() {
		t.Error("an unsent message should be pending")
	}
	if err := bob.MarkSent(seqs); err != nil {
		t.Fatal(err)
	}
	if pending() {
		t.Error("a sent message should not be pending")
	}
}

// Every message gets its own reactions, each emote once, with everyone who chose
// it and still does.
func TestReactions(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	var ids []string
	for _, text := range []string{"one", "two", "three"} {
		ids = append(ids, add(t, alice, Entry{Kind: KindText, Channel: "general", Text: text}).ID(server))
	}
	react := func(s *Store, message int, emote string, on bool) Signed {
		return add(t, s, Entry{Kind: KindReact, Target: ids[message], Emote: emote, Off: !on})
	}
	receive(t, alice, react(bob, 0, "👍", true), react(bob, 1, "🎉", true), react(bob, 1, "👍", true))
	react(alice, 1, "🎉", true)
	react(alice, 0, "👍", true)
	react(alice, 0, "👍", false)

	keys := func(stores ...*Store) []string {
		var out []string
		for _, s := range stores {
			out = append(out, s.id.Key())
		}
		slices.Sort(out)
		return out
	}
	want := []map[string][]string{
		{"👍": keys(bob)},
		{"🎉": keys(alice, bob), "👍": keys(bob)},
		{},
	}
	messages := page(t, alice)
	if len(messages) != len(want) {
		t.Fatalf("%d messages", len(messages))
	}
	for i, m := range messages {
		got := map[string][]string{}
		for _, r := range m.Reactions {
			if _, twice := got[r.Emote]; twice {
				t.Errorf("%s twice on %q", r.Emote, m.Text)
			}
			got[r.Emote] = slices.Sorted(slices.Values(r.Keys))
		}
		if !reflect.DeepEqual(got, want[i]) {
			t.Errorf("%q has %v, want %v", m.Text, got, want[i])
		}
	}
}

// Anyone can put someone else's file in a message of their own. The file is in
// use as long as one of those messages is there.
func TestFileInUse(t *testing.T) {
	alice := newStore(t, "Alice", "")
	mallory := newStore(t, "Mallory", alice.id.Key())
	photo := File{Name: "photo.jpg", Type: "image/jpeg", Size: 10, Key: make([]byte, 32), Hashes: bytes.Repeat([]byte{7}, 32)}
	other := photo
	other.Hashes = bytes.Repeat([]byte{8}, 32)
	original := add(t, alice, Entry{Kind: KindText, Channel: "general", Files: []File{photo}})
	copied := photo
	copied.Name = "mine.jpg"
	theirs := add(t, mallory, Entry{Kind: KindText, Channel: "elsewhere", Files: []File{other, copied}})
	receive(t, alice, theirs)

	inUse := func(f File) bool {
		t.Helper()
		used, err := alice.InUse(server, f)
		if err != nil {
			t.Fatal(err)
		}
		return used
	}
	receive(t, alice, add(t, mallory, Entry{Kind: KindDelete, Target: theirs.ID(server)}))
	if !inUse(photo) || inUse(other) {
		t.Error("after deleting the copy")
	}
	add(t, alice, Entry{Kind: KindDelete, Target: original.ID(server)})
	if inUse(photo) {
		t.Error("after deleting both")
	}
}

func TestPagingAndSearch(t *testing.T) {
	s := newStore(t, "Alice", "")
	add(t, s, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"})
	for _, text := range []string{"a 100% b", "a 100 b", "c", "d", "e"} {
		add(t, s, Entry{Kind: KindText, Channel: "general", Text: text})
	}
	var seen []string
	for before := ""; ; {
		m, err := s.Messages(server, "general", before, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(m) == 0 {
			break
		}
		for i := len(m) - 1; i >= 0; i-- {
			seen = append(seen, m[i].ID)
		}
		before = m[0].ID
	}
	if len(seen) != 5 {
		t.Errorf("paged through %d messages, want 5", len(seen))
	}
	found, err := s.Search(server, "100%", 10)
	if err != nil || len(found) != 1 || found[0].Text != "a 100% b" {
		t.Errorf("search = %+v, %v", found, err)
	}
}

func TestValidation(t *testing.T) {
	s := newStore(t, "Alice", "")
	for name, e := range map[string]Entry{
		"empty text":      {Kind: KindText, Channel: "general", Text: "  \n"},
		"no channel":      {Kind: KindText, Text: "x"},
		"too long":        {Kind: KindText, Channel: "general", Text: string(make([]rune, MaxText+1))},
		"unnamed channel": {Kind: KindChannel, Channel: "x", Type: "text"},
	} {
		if _, err := s.Append(server, e); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := open(server, Signed{Body: json.RawMessage(`{`)}); err == nil {
		t.Error("malformed entry was accepted")
	}
}

// handmade signs a body as it is, the way a changed app could.
func handmade(t *testing.T, id *identity.Identity, fields string) Signed {
	t.Helper()
	body := fmt.Appendf(nil, `{"author":%q,"at":%d,"channel":"general",%s}`, id.Key(), time.Now().UnixMilli(), fields)
	if !json.Valid(body) {
		t.Fatal("not JSON")
	}
	return Signed{Body: body, Sig: id.Sign(entryContext, []byte(server), body)}
}

// deep is JSON that not every parser reads.
var deep = strings.Repeat("[", 5000) + strings.Repeat("]", 5000)

// Nobody can make a channel unreadable with an entry that looks fine to some
// parsers and not to others.
func TestOddEntries(t *testing.T) {
	for name, fields := range map[string]string{
		"deep":      `"kind":"text","text":"hi","x":` + deep,
		"two lists": `"kind":"text","text":"hi","files":"odd","Files":[]`,
		"bad file":  `"kind":"text","text":"hi","files":[{"size":"big"}],"FILES":null`,
		"two kinds": `"kind":"text","text":"hi","x":{"kind":"key"}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newStore(t, "Alice", "")
			odd := handmade(t, s.id, fields) // from the owner, whose entries can do the most
			_, _, _ = s.Receive(server, odd) // taken or refused, both are fine
			add(t, s, Entry{Kind: KindText, Channel: "general", Text: "a reply", Target: odd.ID(server)})
			if err := s.tx(func(tx *sql.Tx) error { return s.settle(tx, server) }); err != nil {
				t.Errorf("the tables can't be made again: %v", err)
			}
			if _, err := s.Messages(server, "general", "", 100); err != nil {
				t.Errorf("the channel can't be read: %v", err)
			}
		})
	}
}

func TestFileValidation(t *testing.T) {
	s := newStore(t, "Alice", "")
	good := File{Name: "a.png", Type: "image/png", Size: PieceSize + 1, Key: make([]byte, 32), Hashes: make([]byte, 64)}
	for what, change := range map[string]func(*File){
		"":                  func(*File) {},
		"no name":           func(f *File) { f.Name = "" },
		"a path as a name":  func(f *File) { f.Name = "../a" },
		"a reversed name":   func(f *File) { f.Name = "a\u202egnp.exe" },
		"empty":             func(f *File) { f.Size, f.Hashes = 0, nil },
		"too large":         func(f *File) { f.Size, f.Hashes = MaxFileSize+1, make([]byte, 32*Pieces(MaxFileSize+1)) },
		"a missing piece":   func(f *File) { f.Hashes = f.Hashes[:32] },
		"a short key":       func(f *File) { f.Key = f.Key[:16] },
		"a negative height": func(f *File) { f.Height = -1 },
	} {
		f := good
		change(&f)
		_, err := s.Append("room", Entry{Kind: KindText, Channel: "general", Files: []File{f}})
		if (err == nil) != (what == "") {
			t.Errorf("%q: %v", what, err)
		}
	}
	if _, err := s.Append("room", Entry{Kind: KindText, Channel: "general", Files: make([]File, MaxFiles+1)}); err == nil {
		t.Error("too many files were accepted")
	}

	// The largest message there can be still has to reach the others.
	huge := good
	huge.Name, huge.Size, huge.Hashes = strings.Repeat("ø", 100), MaxFileSize, bytes.Repeat([]byte{255}, 32*Pieces(MaxFileSize))
	signed, err := s.Append("room", Entry{
		Kind: KindText, Channel: "general", Text: strings.Repeat("<", MaxText), Files: slices.Repeat([]File{huge}, MaxFiles),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open("room", signed); err != nil {
		t.Errorf("%d bytes: %v", len(signed.Body), err)
	}
}

func TestFileNames(t *testing.T) {
	long := strings.Repeat("x", 300) + ".jpeg"
	for in, want := range map[string]string{
		"photo.png": "photo.png", "": "file", "..": "file", " a. ": "a", "a/b\\c:d": "a_b_c_d", "sommerferie ☀️.jpg": "sommerferie ☀️.jpg",
		"line\nbreak": "linebreak", long: long[:80] + "…" + long[len(long)-19:],
	} {
		got := CleanFileName(in)
		if got != want || CleanFileName(got) != got {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

func TestClocks(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	at := func(ahead time.Duration) Signed {
		signed, err := sign(alice.id, server, Entry{Device: alice.id.Key(),
			SentAt: time.Now().Add(ahead).UnixMilli(), Kind: KindText, Channel: "general", Text: "hi"})
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	if _, _, err := bob.Receive(server, at(48*time.Hour)); err == nil {
		t.Error("accepted a message from the day after tomorrow")
	}
	if _, _, err := bob.Receive(server, at(math.MaxInt64)); err == nil {
		t.Error("accepted a message from the end of time")
	}

	// Alice's clock was an hour ahead. New messages still come after old ones, and so do edits.
	first := at(time.Hour)
	receive(t, alice, first, signedAt(t, alice.id, time.Now().Add(time.Hour), Entry{Kind: KindEdit, Target: first.ID(server), Text: "hello"}))
	add(t, alice, Entry{Kind: KindEdit, Target: first.ID(server), Text: "hello, hello"})
	add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "newer"})
	add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "newest"})
	if m := page(t, alice); m[0].Text != "hello, hello" || m[1].Text != "newer" || m[2].Text != "newest" || m[1].SentAt == m[2].SentAt {
		t.Errorf("got %+v", m)
	}
}

// Someone with nothing to offer sends no ids, which is no reason to fail.
func TestLackingNothing(t *testing.T) {
	s := newStore(t, "Alice", "")
	for _, ids := range [][]string{nil, {}} {
		if lacking, err := s.Lacking(server, ids); err != nil || len(lacking) != 0 {
			t.Errorf("Lacking(%v) = %v, %v", ids, lacking, err)
		}
	}
}

// Until this version has shown that it works, 0.8 can come back and has to find its own
// database as it was. What had been deleted in there doesn't come along.
func TestOldDatabase(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	old, copied := filepath.Join(dir, before), filepath.Join(dir, database)
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// run opens it, and tells what messages it has before it writes another.
	run := func(write string, end func(*Store) error, want ...string) {
		t.Helper()
		s, err := Open(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		var got []string
		for _, m := range page(t, s) {
			got = append(got, m.Text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("there is %q, want %q", got, want)
		}
		add(t, s, text("Bob", write))
		if err := end(s); err != nil {
			t.Fatal(err)
		}
	}
	fails := func(*Store) error { return nil }

	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	s.db.SetMaxOpenConns(1) // for the next line to count
	if _, err := s.db.Exec(`PRAGMA secure_delete = off`); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.SetName("Bob"), s.AddServer(Server{ID: server, Owner: id.Key(), Secret: []byte("x")}),
		s.AddServer(Server{ID: "other", Owner: id.Key(), Secret: []byte("y")})); err != nil {
		t.Fatal(err)
	}
	add(t, s, text("Bob", "one"))
	for range 50 {
		if _, err := s.Append("other", text("Bob", "between us")); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.RemoveServer("other"), s.Close(), os.Rename(copied, old)); err != nil {
		t.Fatal(err)
	}
	was := read(old)
	if !bytes.Contains(was, []byte("between us")) {
		t.Fatal("this looks in the wrong place")
	}
	long := time.Now().Add(-keepOld - time.Hour)
	age := func() {
		t.Helper()
		if err := os.Chtimes(old, long, long); err != nil {
			t.Fatal(err)
		}
	}
	age() // he hadn't used it for that long

	run("lost", fails, "one")
	if bytes.Contains(read(copied), []byte("between us")) {
		t.Error("what was deleted came along")
	}
	run("two", (*Store).Settle, "one")
	run("three", fails, "one", "two")
	if !bytes.Equal(read(old), was) { // which stays for a month from now
		t.Error("the old file changed")
	}
	age()
	run("four", fails, "one", "two", "three")
	if _, err := os.Stat(old); err == nil {
		t.Error("the old file stays for good")
	}
}

// Bob writes with a date from last week, or from tomorrow. As Ann had everything by then, she reads that where it came
// in, and sees the date that it has. For an edit, she sees when it came. This stays so when the tables are made again,
// and a page of messages ends right before such a one. What came while she was away, or lacked something, goes by its date.
func TestWhenItCame(t *testing.T) {
	ann := newStore(t, "Ann", "")
	bob := newStore(t, "Bob", ann.Me())
	add(t, ann, textChannel("general"))
	began := time.Now().Truncate(time.Millisecond)
	days := func(n int) time.Time { return began.AddDate(0, 0, n) }
	from := func(at time.Time, e Entry) string {
		signed := signedAt(t, bob.id, at, e)
		receive(t, ann, signed)
		return signed.ID(server)
	}
	first := from(days(-9), text("Bob", "first"))
	second := from(days(-3), text("Bob", "while she is new here"))
	from(days(-8), Entry{Kind: KindEdit, Target: first, Text: "first, edited"})
	must(0, ann.SetHad(server, days(-2).UnixMilli()))(t) // she is offline since
	from(days(-1), text("Bob", "while she was away"))
	from(days(-7), text("Bob", "last week"))
	must(0, ann.SetHad(server, began.UnixMilli()))(t)
	from(began.Add(-10*time.Minute), text("Bob", "his clock is behind"))
	from(days(-6), text("Bob", "last week, too"))
	from(days(-3).Add(time.Minute), Entry{Kind: KindEdit, Target: second, Text: "while she was new here"})
	from(began.Add(23*time.Hour), text("Bob", "tomorrow"))
	now := time.Time{} // whatever is from after the test began
	want := []Message{
		{Text: "first, edited", SentAt: days(-9).UnixMilli(), Edited: days(-8).UnixMilli()},
		{Text: "while she was new here", SentAt: days(-3).UnixMilli(), Edited: now.UnixMilli()},
		{Text: "while she was away", SentAt: days(-1).UnixMilli()},
		{Text: "his clock is behind", SentAt: began.Add(-10 * time.Minute).UnixMilli()},
		{Text: "last week", SentAt: now.UnixMilli(), From: days(-7).UnixMilli()},
		{Text: "last week, too", SentAt: now.UnixMilli(), From: days(-6).UnixMilli()},
		{Text: "tomorrow", SentAt: now.UnixMilli(), From: began.Add(23 * time.Hour).UnixMilli()},
	}
	for _, after := range []func() error{
		func() error { return nil },
		func() error { // a new version changed the database
			_, err := ann.db.Exec(`PRAGMA user_version = 8`)
			return errors.Join(err, ann.prepare())
		},
		func() error {
			_, err := ann.db.Exec(`DELETE FROM messages; DELETE FROM revisions`)
			return errors.Join(err, ann.tx(func(tx *sql.Tx) error { return ann.replay(tx, server, `TRUE`) }))
		},
	} {
		must(0, after())(t)
		all := page(t, ann)
		if len(all) != len(want) {
			t.Fatalf("she reads %+v", all)
		}
		for i, m := range all {
			got := Message{Text: m.Text, SentAt: m.SentAt, From: m.From, Edited: m.Edited}
			for _, at := range []*int64{&got.SentAt, &got.Edited} {
				if *at >= began.UnixMilli() && *at <= time.Now().UnixMilli() {
					*at = now.UnixMilli()
				}
			}
			if !reflect.DeepEqual(got, want[i]) {
				t.Errorf("she reads %+v, want %+v", got, want[i])
			}
			if before := must(ann.Messages(server, m.Channel, m.ID, 1))(t); i > 0 && (len(before) != 1 || before[0].ID != all[i-1].ID) {
				t.Errorf("before %q comes %+v", m.Text, before)
			}
		}
	}

	must(0, ann.SetHad(server, days(20).UnixMilli()))(t) // her clock was wrong then, so that says nothing
	from(days(-1).Add(time.Minute), text("Bob", "now it's right"))
	if m := page(t, ann); !slices.ContainsFunc(m, func(m Message) bool { return m.Text == "now it's right" && m.From == 0 }) {
		t.Errorf("she reads %+v", m)
	}
}
