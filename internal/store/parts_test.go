package store

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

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
	return must(s.Server(server))(t).Icon
}

func pinned(t *testing.T, s *Store) (out []string) {
	t.Helper()
	for _, m := range must(s.Pinned(server))(t) {
		out = append(out, m.Text)
	}
	return out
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

	// Others can't arrange them.
	forged := signedBy(t, bob.id, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"b", "a", "c"}})
	receive(t, alice, forged)
	receive(t, bob, forged)
	check(alice, "c", "a", "b")
	check(bob, "c", "a", "b")

	// A channel made later comes last, and a deleted one goes.
	receive(t, bob, add(t, alice, textChannel("d")))
	gone := textChannel("a")
	gone.Off = true
	receive(t, bob, add(t, alice, gone))
	check(bob, "c", "b", "d")
}

func TestServerPictures(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	for part, shown := range map[string]func(s *Store) string{
		PartIcon:       func(s *Store) string { return iconOf(t, s) },
		PartBackground: func(s *Store) string { return must(s.Server(server))(t).Background },
	} {
		data := picture(t, 256, 256)
		receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: part, Data: data}))
		id := pictureID(data, nil)
		for _, s := range []*Store{alice, bob} {
			if got := shown(s); got != id {
				t.Errorf("%s %q, want %q", part, got, id)
			}
			if got, err := s.Picture(id); err != nil || !bytes.Equal(got, data) {
				t.Errorf("the %s: %d bytes, %v", part, len(got), err)
			}
		}

		// Others can't change it.
		receive(t, alice, signedBy(t, bob.id, Entry{Kind: KindPart, Type: part, Data: picture(t, 64, 64)}))
		if got := shown(alice); got != id {
			t.Errorf("Bob changed the %s to %q", part, got)
		}

		// A GIF is listed with the others, as a server's.
		moving := gifFile("wave.gif", 3000)
		receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: part, Data: data, Files: []File{*moving}}))
		if list := must(bob.Moving())(t); len(list) != 1 || !list[0].Owned || list[0].Server != server || list[0].ID != moving.ID() {
			t.Errorf("GIFs: %+v", list)
		}
		if got := shown(bob); got != id+"."+moving.ID() {
			t.Errorf("%s %q", part, got)
		}

		// Removing it leaves nothing.
		receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: part}))
		if got := shown(bob); got != "" {
			t.Errorf("still a %s: %q", part, got)
		}
		if got, err := bob.Picture(id); got != nil || err != nil {
			t.Errorf("the %s is still there: %d bytes, %v", part, len(got), err)
		}
	}
}

func TestServerAbout(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	early := add(t, bob, text("Bob", "by a clock that is behind"))
	time.Sleep(2 * time.Millisecond)
	first := add(t, alice, textChannel("general"))
	made := must(alice.Server(server))(t).Since
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartAbout, Text: "soup on Sundays"}), first)
	receive(t, alice, early, signedBy(t, bob.id, Entry{Kind: KindPart, Type: PartAbout, Text: "Bob's"}))
	for _, s := range []*Store{alice, bob} {
		if v := must(s.Server(server))(t); v.About != "soup on Sundays" || v.Since == 0 || v.Since != made {
			t.Errorf("%q, since %d, want %d", v.About, v.Since, made)
		}
	}
	carol := newStore(t, "Carol", alice.id.Key())
	receive(t, carol, early)
	if v := must(carol.Server(server))(t); v.Since != 0 {
		t.Errorf("Carol has nothing of Alice yet, but it's from %d", v.Since)
	}
}

// Everyone can pin a message and take that back, and the last one to do either counts.
func TestPins(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	receive(t, bob, add(t, alice, textChannel("general")), add(t, alice, textChannel("dev")))
	in := func(channel, words string) Signed {
		e := text("Alice", words)
		e.Channel = channel
		return add(t, alice, e)
	}
	address, password, gone := in("general", "address"), in("dev", "password"), in("general", "gone")
	pin := func(s *Store, m Signed, on bool) Signed {
		time.Sleep(2 * time.Millisecond) // two people who pin at the same moment
		return add(t, s, Entry{Kind: KindPart, Type: PartPin + m.ID(server), Off: !on})
	}
	check := func(want ...string) {
		t.Helper()
		for _, s := range []*Store{alice, bob} {
			if got := pinned(t, s); !slices.Equal(got, want) {
				t.Errorf("%v, want %v", got, want)
			}
		}
	}
	// It can come before the message.
	receive(t, bob, pin(alice, address, true), pin(alice, gone, true))
	receive(t, bob, address, password, gone)
	receive(t, alice, pin(bob, password, true))
	check("password", "gone", "address")
	receive(t, bob, add(t, alice, Entry{Kind: KindEdit, Target: address.ID(server), Text: "left after the red barn"}),
		add(t, alice, Entry{Kind: KindDelete, Target: gone.ID(server)}))
	check("password", "left after the red barn")

	off, on := pin(bob, address, false), pin(alice, address, true)
	receive(t, alice, off)
	receive(t, bob, on)
	check("left after the red barn", "password")
	receive(t, alice, pin(bob, address, false))
	check("password")

	// Whoever takes it off can have a clock that is behind that of whoever pinned it.
	ahead := signedAt(t, alice.id, time.Now().Add(10*time.Minute), Entry{Kind: KindPart, Type: PartPin + address.ID(server)})
	receive(t, alice, ahead)
	receive(t, bob, ahead)
	check("left after the red barn", "password")
	receive(t, alice, pin(bob, address, false))
	check("password")

	closed := textChannel("dev")
	closed.Off = true
	receive(t, bob, add(t, alice, closed))
	check()
}

// Up to 0.9.0, the tables were others. The log has all that was in them. What a removed device wrote
// doesn't count, also if the updater brought 0.9.0 back for a while, which lets everything count.
func TestDatabaseBeforeRoles(t *testing.T) {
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
	notes := must(s.AddChat(s.Me(), "", ""))(t)
	data := picture(t, 256, 256)
	for _, e := range []Entry{{Kind: KindServer, Name: "The Lab"}, textChannel("general"), textChannel("dev"),
		{Kind: KindPart, Type: PartIcon, Data: data}, {Kind: KindPart, Type: PartOrder, Order: []string{"dev", "general"}}} {
		add(t, s, e)
	}
	hello, gone := add(t, s, text("Alice", "hello")).ID(server), add(t, s, text("Alice", "gone")).ID(server)
	add(t, s, Entry{Kind: KindEdit, Target: hello, Text: "hello there"})
	add(t, s, Entry{Kind: KindDelete, Target: gone})
	add(t, s, Entry{Kind: KindPart, Type: PartPin + hello})
	bob, phone := newStore(t, "Bob", id.Key()), newStore(t, "Bob", id.Key())
	link(t, bob, phone)
	receive(t, s, show(t, bob))
	change(t, bob, identity.Link{Remove: phone.id.Key()})
	time.Sleep(2 * time.Millisecond)
	receive(t, s, add(t, phone, text("Bob", "by a removed device")), show(t, bob))
	if _, err := s.db.Exec(`DROP VIEW now; DROP VIEW listed; DROP VIEW shown; DROP VIEW stays; DROP VIEW closed; DROP VIEW kept; DROP TABLE parts; DROP TABLE keeps; ALTER TABLE servers ADD name_ord TEXT NOT NULL DEFAULT '';
		ALTER TABLE servers DROP unsure; ALTER TABLE servers DROP new;
		CREATE TABLE channels (server TEXT, id TEXT); CREATE TABLE server_parts (server TEXT, part TEXT); ALTER TABLE revisions RENAME TO other;
		CREATE TABLE revisions (server TEXT, message TEXT, author TEXT, ord TEXT, text TEXT, PRIMARY KEY (server, message, author)) WITHOUT ROWID;
		INSERT INTO revisions SELECT * FROM other UNION ALL SELECT server, id, author, 'x', NULL FROM messages WHERE text = 'gone'; DROP TABLE other;
		PRAGMA user_version = 7`); err != nil {
		t.Fatal(err)
	}
	for _, back := range []string{``, `UPDATE entries SET person = author WHERE person = ''; PRAGMA user_version = 7`, ``} {
		if _, err := s.db.Exec(back); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		if v := must(s.Server(server))(t); v.Name != "The Lab" || v.Icon != pictureID(data, nil) || v.New || v.Unsure == 0 {
			t.Errorf("%q with icon %q, new here: %v, since when we may lack something: %d", v.Name, v.Icon, v.New, v.Unsure)
		}
		if got := channelNames(t, s); !slices.Equal(got, []string{"dev", "general"}) {
			t.Errorf("channels %q", got)
		}
		if got := textsOf(t, s); !slices.Equal(got, []string{"Alice: hello there"}) || !slices.Equal(pinned(t, s), []string{"hello there"}) {
			t.Errorf("messages %q, pinned %q", got, pinned(t, s))
		}
		if got := must(s.Channels(notes))(t); len(got) != 1 || got[0].ID != ChatChannel {
			t.Errorf("the notes have %+v", got)
		}
		var out, old int
		if err := s.db.QueryRow(`SELECT count(*), (SELECT count(*) FROM revisions WHERE text IS NULL) FROM entries WHERE person = ''`).
			Scan(&out, &old); err != nil || out != 1 || old != 0 {
			t.Errorf("%d entries don't count, and %d deletions are still edits (%v)", out, old, err)
		}
	}
	s.Close()
}

func TestPartValidation(t *testing.T) {
	order := func(ids ...string) Entry { return Entry{Kind: KindPart, Type: PartOrder, Order: ids} }
	for name, e := range map[string]Entry{
		"blank channel": order("a", ""),
		"long channel":  order(strings.Repeat("x", 65)),
		"too many":      order(slices.Repeat([]string{"a"}, MaxChannels+1)...),
		"not a JPEG":    {Kind: KindPart, Type: PartIcon, Data: []byte("\x89PNG")},
		"GIF alone":     {Kind: KindPart, Type: PartBackground, Files: []File{*gifFile("a.gif", 10)}},
		"long story":    {Kind: KindPart, Type: PartAbout, Text: strings.Repeat("x", MaxAbout+1)},
		"no message":    {Kind: KindPart, Type: PartPin},
		// These need an entry of another kind. As a part, nothing would check them.
		"a channel": {Kind: KindPart, Type: partChannel + "general", Text: "{"},
		"a name":    {Kind: KindPart, Type: partName, Text: "{"},
		"deleting":  {Kind: KindPart, Type: partDelete + "x"},
		"long pin":  {Kind: KindPart, Type: PartPin + strings.Repeat("x", 65)},
	} {
		if e.validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := (Entry{Kind: KindPart, Type: "banner", Text: "from a later version"}).validate(); err != nil {
		t.Errorf("a later part: %v", err)
	}
}
