package store

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/identity"
)

func textChannel(id string) Entry {
	return Entry{Kind: KindChannel, Channel: id, Name: id, Type: "text"}
}

func channelNames(t *testing.T, s *Store) (out []string) {
	t.Helper()
	channels, err := s.Channels(server)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range channels {
		out = append(out, c.Name)
	}
	return out
}

func iconOf(t *testing.T, s *Store) string {
	t.Helper()
	icons, err := s.Icons()
	if err != nil {
		t.Fatal(err)
	}
	return icons[server]
}

func TestChannelOrder(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	for _, id := range []string{"a", "b", "c"} {
		receive(t, bob, add(t, alice, textChannel(id)))
	}
	check := func(s *Store, want ...string) {
		t.Helper()
		if got := channelNames(t, s); !slices.Equal(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
	}
	check(bob, "a", "b", "c")

	// What the order leaves out comes after it, and what it doesn't know is skipped.
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"c", "gone", "a"}}))
	check(alice, "c", "a", "b")
	check(bob, "c", "a", "b")

	// Only the owner arranges channels, also on the device of whoever tries.
	receive(t, alice, add(t, bob, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"b", "a", "c"}}))
	check(alice, "c", "a", "b")
	check(bob, "c", "a", "b")

	// A channel made later comes last, and a deleted one goes.
	receive(t, bob, add(t, alice, textChannel("d")))
	gone := textChannel("a")
	gone.Off = true
	receive(t, bob, add(t, alice, gone))
	check(bob, "c", "b", "d")
}

func TestServerIcon(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	data := picture(t, 256, 256)
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartIcon, Data: data}))
	id := pictureID(data, nil)
	for _, s := range []*Store{alice, bob} {
		if got := iconOf(t, s); got != id {
			t.Errorf("icon %q, want %q", got, id)
		}
		if got, err := s.Picture(id); err != nil || !bytes.Equal(got, data) {
			t.Errorf("the picture: %d bytes, %v", len(got), err)
		}
	}

	// Others can't change it.
	receive(t, alice, add(t, bob, Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 64, 64)}))
	if got := iconOf(t, alice); got != id {
		t.Errorf("Bob changed the icon to %q", got)
	}

	// A GIF is listed with the others, as a server's.
	moving := gifFile("wave.gif", 3000)
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartIcon, Data: data, Files: []File{*moving}}))
	list, err := bob.Moving()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Icon || list[0].Server != server || list[0].ID != moving.ID() {
		t.Errorf("GIFs: %+v", list)
	}
	if got := iconOf(t, bob); got != id+"."+moving.ID() {
		t.Errorf("icon %q", got)
	}

	// Removing it leaves nothing.
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartIcon}))
	if got := iconOf(t, bob); got != "" {
		t.Errorf("still an icon: %q", got)
	}
	if got, err := bob.Picture(id); got != nil || err != nil {
		t.Errorf("the picture is still there: %d bytes, %v", len(got), err)
	}
}

// Versions before parts kept their entries without applying them. Once they
// know them, they apply what they kept.
func TestPartsKeptBefore(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: id.Key(), Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	data := picture(t, 256, 256)
	add(t, s, Entry{Kind: KindPart, Type: PartIcon, Data: data})
	if _, err := s.db.Exec(`DELETE FROM server_parts; PRAGMA user_version = 3`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := iconOf(t, s); got != pictureID(data, nil) {
		t.Errorf("icon %q after opening again", got)
	}
}

// Someone goes back to an older version, which keeps what the newer one wrote without
// applying it. Then the newer one has to do that once it is back.
func TestBackAndForth(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		s, err := Open(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	version := func(s *Store) (v int) {
		if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	s := open()
	current := version(s)
	if err := s.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: id.Key(), Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	data := picture(t, 256, 256)
	add(t, s, Entry{Kind: KindPart, Type: PartIcon, Data: data})
	// As a version from the future would leave it. We are the older one, which has to say so.
	if _, err := s.db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open()
	if got := version(s); got != current {
		t.Errorf("after going back it is still marked as %d, so the newer version won't look for what it missed", got)
	}
	// Now we are the newer one, and the older one had left the icon out.
	if _, err := s.db.Exec(`DELETE FROM server_parts; PRAGMA user_version = ` + strconv.Itoa(current-1)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for range 2 {
		s = open()
		if got := iconOf(t, s); got != pictureID(data, nil) || version(s) != current {
			t.Errorf("icon %q in version %d", got, version(s))
		}
		s.Close()
	}
}

func TestPartValidation(t *testing.T) {
	order := func(ids ...string) Entry { return Entry{Kind: KindPart, Type: PartOrder, Order: ids} }
	for name, e := range map[string]Entry{
		"blank channel": order("a", ""),
		"long channel":  order(strings.Repeat("x", 65)),
		"too many":      order(slices.Repeat([]string{"a"}, MaxChannels+1)...),
		"not a JPEG":    {Kind: KindPart, Type: PartIcon, Data: []byte("\x89PNG")},
		"GIF alone":     {Kind: KindPart, Type: PartIcon, Files: []File{*gifFile("a.gif", 10)}},
	} {
		if e.validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := (Entry{Kind: KindPart, Type: "banner", Text: "from a later version"}).validate(); err != nil {
		t.Errorf("a later part: %v", err)
	}
}
