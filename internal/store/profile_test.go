package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

func picture(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func gifFile(name string, size int64) *File {
	return &File{Name: name, Type: "image/gif", Size: size, Key: make([]byte, 32), Hashes: make([]byte, 32*Pieces(size))}
}

func count(t *testing.T, s *Store) (n int) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT count(*) FROM entries`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOwnProfile(t *testing.T) {
	s := newStore(t, "Alice", "")
	show := func() {
		t.Helper()
		if err := s.ShowProfile(server); err != nil {
			t.Fatal(err)
		}
	}
	data := picture(t, 256, 256)
	show()
	if n := count(t, s); n != 0 {
		t.Fatalf("an empty profile wrote %d entries", n)
	}
	for _, err := range []error{s.SetPicture(PartPicture, Entry{Data: data}), s.SetAbout("  hello\nthere ")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	show()
	show()
	if n := count(t, s); n != 2 {
		t.Fatalf("%d entries for two changes", n)
	}
	want := Profile{Picture: pictureID(data, nil), About: "hello\nthere"}
	own, err := s.Profile()
	members, err2 := s.Members(server)
	if err != nil || err2 != nil || own != want || members[0].Profile != want {
		t.Fatalf("got %+v and %+v, want %+v (%v, %v)", own, members, want, err, err2)
	}
	if got, err := s.Picture(want.Picture); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("wrong picture: %v", err)
	}
	if got, err := s.Picture("hello\nthere"); err != nil || got != nil {
		t.Fatalf("text was served as a picture: %q %v", got, err)
	}

	if err := s.SetPicture(PartPicture, Entry{}); err != nil {
		t.Fatal(err)
	}
	show()
	if n := count(t, s); n != 3 {
		t.Fatalf("%d entries after removing the picture", n)
	}
	if members, _ := s.Members(server); members[0].Profile != (Profile{About: want.About}) {
		t.Fatalf("the picture is still there: %+v", members)
	}
	if got, _ := s.Picture(want.Picture); got != nil {
		t.Fatal("a removed picture is still served")
	}

	for name, err := range map[string]error{
		"too long":     s.SetAbout(strings.Repeat("ø", MaxAbout+1)),
		"unknown part": s.SetPicture(PartAbout, Entry{Data: data}),
		"not a JPEG":   s.SetPicture(PartPicture, Entry{Data: []byte("<svg/>")}),
		"too wide":     s.SetPicture(PartPicture, Entry{Data: picture(t, maxPictureSide+1, 1)}),
		"too heavy":    s.SetPicture(PartPicture, Entry{Data: append(bytes.Clone(data), make([]byte, MaxPicture)...)}),
		"a GIF alone":  s.SetPicture(PartPicture, Entry{Files: []File{*gifFile("a.gif", 1)}}),
		"a huge GIF":   s.SetPicture(PartPicture, Entry{Data: data, Files: []File{*gifFile("a.gif", MaxMoving+1)}}),
		"not a GIF":    s.SetPicture(PartPicture, Entry{Data: data, Files: []File{{Name: "a", Type: "image/svg+xml", Size: 1, Key: make([]byte, 32), Hashes: make([]byte, 32)}}}),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := s.SetAbout(strings.Repeat("ø", MaxAbout)); err != nil {
		t.Errorf("the longest text was refused: %v", err)
	}
}

// The largest picture has to pass versions of the app that allow less per entry.
func TestLargestPicture(t *testing.T) {
	s := newStore(t, strings.Repeat("Ø", MaxName), "")
	data := picture(t, 100, 100)
	data = append(data, bytes.Repeat([]byte{255}, MaxPicture-len(data))...)
	signed := add(t, s, Entry{Kind: KindProfile, Name: strings.Repeat("Ø", MaxName), Type: PartBackground, Data: data,
		Files: []File{*gifFile(strings.Repeat("Ø", 100), MaxMoving)}})
	if signed.Size() > 64<<10 {
		t.Fatalf("an entry of %d bytes", signed.Size())
	}
}

// Someone updates after others already had a newer version for a while.
func TestProfilesFromBeforeUpdating(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddServer(Server{ID: server, Name: "Test", Node: "localhost", Owner: id.Key(), Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	bob := newStore(t, "Bob", "")
	bad := newStore(t, "Mallory", "")
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 20000, 10))); err != nil {
		t.Fatal(err)
	}
	receive(t, s, add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartAbout, Text: "hi"}),
		add(t, bob, Entry{Kind: KindText, Channel: "general", Name: "Bob", Text: `my "profile"`}))
	// An old version keeps what it doesn't understand, without checking it.
	odd, err := sign(bad.id, server, Entry{Device: bad.id.Key(), SentAt: 1, Kind: KindProfile, Type: PartPicture, Data: huge.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Receive(server, odd); err == nil {
		t.Fatal("a PNG was accepted")
	}
	if _, err := s.db.Exec(`INSERT INTO entries (server, id, author, at, body, sig) VALUES (?, ?, ?, 1, ?, ?)`,
		server, odd.ID(server), bad.id.Key(), odd.Body, odd.Sig); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DROP TABLE profiles; DROP TABLE own_profile; PRAGMA user_version = 0`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	for range 2 { // the second time there is nothing left to do
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		members, err := s.Members(server)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, m := range members {
			found = found || m.Key == bob.id.Key() && m.Profile.About == "hi"
			if m.Key == bad.id.Key() || m.Profile.Picture != "" {
				t.Errorf("an unchecked picture is shown: %+v", m)
			}
		}
		if !found {
			t.Errorf("Bob's profile is missing: %+v", members)
		}
		s.Close()
	}
}

// A database from the version that had profiles, but no GIFs in them.
func TestGIFsFromBeforeUpdating(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(
		s.SetName("Alice"), s.SetAbout("mine"), s.SetPicture(PartPicture, Entry{Data: picture(t, 9, 9)}),
		s.AddServer(Server{ID: server, Name: "Test", Node: "localhost", Owner: id.Key(), Secret: []byte("x")}), s.ShowProfile(server),
	); err != nil {
		t.Fatal(err)
	}
	bob := newStore(t, "Bob", "")
	moving := gifFile("wave.gif", 5)
	receive(t, s, add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: picture(t, 10, 10), Files: []File{*moving}}))
	if _, err := s.db.Exec(`
		CREATE TABLE old (part TEXT PRIMARY KEY, value TEXT NOT NULL, data BLOB);
		INSERT INTO old SELECT part, value, data FROM own_profile; DROP TABLE own_profile; ALTER TABLE old RENAME TO own_profile;
		DROP TABLE profiles;
		CREATE TABLE profiles (server TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE, key TEXT NOT NULL,
			part TEXT NOT NULL, ord TEXT NOT NULL, value TEXT NOT NULL, data BLOB, PRIMARY KEY (server, key, part));
		CREATE INDEX profiles_by_person ON profiles (key, part, ord, value);
		PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for range 2 {
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		want := Profile{Picture: pictureID(picture(t, 9, 9), nil), About: "mine"}
		if own, err := s.Profile(); err != nil || own != want {
			t.Errorf("our own profile: %+v %v", own, err)
		}
		members, err := s.Members(server)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range members {
			if m.Key == bob.id.Key() {
				want = Profile{Picture: pictureID(picture(t, 10, 10), moving)}
			}
			if m.Profile != want {
				t.Errorf("%s: %+v", m.Name, m.Profile)
			}
		}
		if list, err := s.Moving(); err != nil || len(list) != 1 || list[0].ID != moving.ID() || list[0].Server != server {
			t.Errorf("GIFs: %+v %v", list, err)
		}
		before := count(t, s)
		if err := s.ShowProfile(server); err != nil || count(t, s) != before {
			t.Errorf("updating wrote the profile again: %v", err)
		}
		s.Close()
	}
}

// signedBy signs an entry as someone else, the way a changed app could, without
// checking it.
func signedBy(t *testing.T, id *identity.Identity, e Entry) Signed {
	t.Helper()
	return signedAt(t, id, time.Now(), e)
}

func signedAt(t *testing.T, id *identity.Identity, at time.Time, e Entry) Signed {
	t.Helper()
	e.Device, e.SentAt = id.Key(), at.UnixMilli()
	signed, err := sign(id, server, e)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// Only pictures carry a picture or a file. In any other part, one could stand in
// for someone else's picture, or for a GIF that nothing checked.
func TestDataOnlyInPictures(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	mallory, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	still, icon := picture(t, 64, 64), picture(t, 32, 32)
	receive(t, alice, add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: still}))
	add(t, alice, Entry{Kind: KindPart, Type: PartIcon, Data: icon})
	id, iconID := pictureID(still, nil), pictureID(icon, nil)

	short := *gifFile("a.gif", 3*PieceSize)
	short.Hashes = short.Hashes[:hashSize]
	for name, e := range map[string]Entry{
		"about with a picture":        {Type: PartAbout, Text: id, Data: picture(t, 8, 8)},
		"about with a file":           {Type: PartAbout, Files: []File{*gifFile("a.gif", 10)}},
		"a later part with a picture": {Type: "banner", Text: iconID, Data: picture(t, 8, 8)},
		"a later part with a file":    {Type: "banner", Data: still, Files: []File{short}},
	} {
		e.Kind, e.Name = KindProfile, "Mallory"
		if _, _, err := alice.Receive(server, signedBy(t, mallory, e)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	// Text is fine, also in a part that only a later version knows. That one stays
	// in the log for them.
	later := signedBy(t, mallory, Entry{Kind: KindProfile, Name: "Mallory", Type: "banner", Text: iconID})
	receive(t, alice, signedBy(t, mallory, Entry{Kind: KindProfile, Name: "Mallory", Type: PartAbout, Text: id}), later)
	if lacking, err := alice.Lacking(server, []string{later.ID(server)}); err != nil || len(lacking) != 0 {
		t.Errorf("a later part isn't kept: %v", err)
	}
	var applied int
	if err := alice.db.QueryRow(`SELECT count(*) FROM profiles WHERE part = 'banner'`).Scan(&applied); err != nil || applied != 0 {
		t.Errorf("a part we don't know was applied: %d, %v", applied, err)
	}
	if got, err := alice.Picture(id); err != nil || !bytes.Equal(got, still) {
		t.Errorf("Bob's picture is %d bytes, %v", len(got), err)
	}
	if got, err := alice.Picture(iconID); err != nil || !bytes.Equal(got, icon) {
		t.Errorf("the icon is %d bytes, %v", len(got), err)
	}
	if list, err := alice.Moving(); err != nil || len(list) != 0 {
		t.Errorf("GIFs: %+v %v", list, err)
	}
}

// Before 5, profiles kept any part and data next to the about text. Updating
// forgets those, and a picture is only ever served under its own id.
func TestProfilesCheckedAfterUpdating(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddServer(Server{ID: server, Name: "Test", Node: "localhost", Owner: id.Key(), Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	bob := newStore(t, "Bob", id.Key())
	still := picture(t, 64, 64)
	receive(t, s, add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: still}))
	shown, nobodys := pictureID(still, nil), pictureID(picture(t, 8, 8), nil)
	short := *gifFile("a.gif", 3*PieceSize)
	short.Hashes = short.Hashes[:hashSize]
	file, err := json.Marshal(short)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		part, value string
		file        []byte
	}{
		{PartAbout, shown, file},
		{"banner", shown + "." + short.ID(), file},
		{PartPicture, nobodys, nil}, // a row whose data isn't the picture it names
	} {
		if _, err := s.db.Exec(`INSERT INTO profiles (server, key, part, ord, value, data, file) VALUES (?, 'mallory', ?, '1', ?, ?, ?)`,
			server, row.part, row.value, []byte("anything at all"), row.file); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`PRAGMA user_version = 4`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	for range 2 {
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		var left int
		if err := s.db.QueryRow(`SELECT count(*) FROM profiles
			WHERE part NOT IN ('picture', 'background', 'about') OR (part = 'about' AND (data IS NOT NULL OR file IS NOT NULL))`).Scan(&left); err != nil || left != 0 {
			t.Errorf("%d rows are left, %v", left, err)
		}
		if list, err := s.Moving(); err != nil || len(list) != 0 {
			t.Errorf("GIFs: %+v %v", list, err)
		}
		if got, err := s.Picture(shown); err != nil || !bytes.Equal(got, still) {
			t.Errorf("Bob's picture is %d bytes, %v", len(got), err)
		}
		if got, err := s.Picture(nobodys); err != nil || got != nil {
			t.Errorf("served %q under the id of another picture, %v", got, err)
		}
		s.Close()
	}
}
