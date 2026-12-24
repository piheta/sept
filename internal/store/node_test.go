package store

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

func nodeOf(t *testing.T, s *Store) string {
	t.Helper()
	v, err := s.Server(server)
	if err != nil {
		t.Fatal(err)
	}
	return v.Node
}

func movedTo(nodes ...string) Entry { return Entry{Kind: KindNode, Nodes: nodes} }

func TestMoving(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	first := add(t, alice, movedTo("one.example:443"))
	second := add(t, alice, movedTo("future+sept://x", "token@two.example:443", "three.example:443"))
	if node := nodeOf(t, alice); node != "token@two.example:443" {
		t.Errorf("Alice's server is on %q", node)
	}
	receive(t, bob, second, first) // the older one comes later
	if node := nodeOf(t, bob); node != "token@two.example:443" {
		t.Errorf("Bob looks for it on %q", node)
	}
	receive(t, alice, add(t, bob, movedTo("evil.example:443")))
	if a, b := nodeOf(t, alice), nodeOf(t, bob); strings.Contains(a+b, "evil") {
		t.Error("someone who isn't the owner moved the server")
	}
	add(t, alice, movedTo("future+sept://y"))
	if node := nodeOf(t, alice); node != "token@two.example:443" {
		t.Errorf("moved to an address we don't understand: %q", node)
	}

	entry, err := bob.Moved(server)
	if err != nil || entry == nil || entry.ID(server) != second.ID(server) {
		t.Errorf("the entry that counts: %v %v", entry, err)
	}
	if entry, err := newStore(t, "Carol", "").Moved(server); entry != nil || err != nil {
		t.Errorf("never moved, but got %v %v", entry, err)
	}

	for name, bad := range map[string]Entry{
		"no nodes": movedTo(), "too many": movedTo(make([]string, maxNodes+1)...), "a long one": movedTo(strings.Repeat("x", maxAddress+1)),
	} {
		if _, err := alice.Append(server, bad); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestOldNodes(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	left := func(s *Store) (out []string) {
		t.Helper()
		list, err := s.Uninformed()
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range list {
			out = append(out, l.Node)
		}
		return out
	}
	is := func(s *Store, want ...string) {
		t.Helper()
		if got := left(s); !slices.Equal(got, want) {
			t.Errorf("still to inform: %q, want %q", got, want)
		}
	}
	inform := func(node string) {
		t.Helper()
		list, err := alice.Uninformed()
		for _, l := range list {
			if l.Node == node {
				err = alice.Informed(l)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	is(alice)
	receive(t, bob, add(t, alice, movedTo("b.example:443")))
	is(alice, "localhost:7378")
	is(bob) // only the owner does this
	inform("localhost:7378")
	is(alice)
	add(t, alice, movedTo("c.example:443"))
	is(alice, "b.example:443", "localhost:7378") // what the first heard is out of date
	inform("b.example:443")
	inform("localhost:7378")
	add(t, alice, movedTo("token@c.example:443"))
	is(alice, "b.example:443", "localhost:7378") // the same place, but nobody gets in without the token
	add(t, alice, movedTo("b.example:443"))
	is(alice, "localhost:7378", "token@c.example:443")
	if _, err := alice.db.Exec(`UPDATE left_rooms SET at = ? WHERE node = 'localhost:7378'`, time.Now().Add(-lookFor-time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	is(alice, "token@c.example:443")
}

// A new node gets what the old one had, and nothing twice.
func TestHandingOver(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	kinds := func(s *Store) (out []string) {
		t.Helper()
		unsent, rows, err := s.Unsent(server, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range unsent {
			e, err := open(server, v)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, e.Kind+" "+e.Text+e.Name)
		}
		if err := s.MarkSent(rows); err != nil {
			t.Fatal(err)
		}
		return out
	}
	old := func(s *Store, e Entry) Signed {
		t.Helper()
		e.Author, e.SentAt = s.id.Key(), time.Now().Add(-KeepFor-time.Hour).UnixMilli()
		signed, err := sign(s.id, server, e)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	both := func(signed ...Signed) { receive(t, alice, signed...); receive(t, bob, signed...) }
	both(
		old(alice, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"}),
		old(alice, Entry{Kind: KindText, Channel: "general", Text: "old"}),
		old(bob, Entry{Kind: KindProfile, Type: PartAbout, Text: "about Bob"}),
	)
	both(add(t, alice, Entry{Kind: KindText, Channel: "general", Text: "from Alice"}))
	both(add(t, bob, Entry{Kind: KindText, Channel: "general", Text: "from Bob"}))
	withFile := Entry{Kind: KindText, Channel: "general", Text: "picture", Files: []File{{Name: "a.png", Size: 3, Key: make([]byte, 32), Hashes: make([]byte, 32)}}}
	both(add(t, bob, withFile))
	kinds(alice)
	kinds(bob)

	add(t, bob, Entry{Kind: KindText, Channel: "general", Text: "new"})
	receive(t, bob, add(t, alice, movedTo("new.example:443")))

	if got, want := kinds(alice), []string{"node ", "channel general", "profile about Bob", "text from Alice", "text from Bob", "text picture"}; !slices.Equal(got, want) {
		t.Errorf("Alice gives the new node %q, want %q", got, want)
	}
	if got, want := kinds(bob), []string{"text new", "profile about Bob", "text from Bob"}; !slices.Equal(got, want) {
		t.Errorf("Bob gives the new node %q, want %q", got, want)
	}
	for _, m := range page(t, bob) {
		if m.Pending {
			t.Errorf("%q is shown as not sent", m.Text)
		}
	}
	row, files, err := bob.Parked(server)
	if err != nil || row == 0 || len(files) != 1 || files[0].Name != "a.png" {
		t.Fatalf("waiting for its files: %d %v %v", row, files, err)
	}
	if err := bob.Unpark(row); err != nil {
		t.Fatal(err)
	}
	if got := kinds(bob); !slices.Equal(got, []string{"text picture"}) {
		t.Errorf("after its files, Bob sends %q", got)
	}
	if row, _, err := bob.Parked(server); row != 0 || err != nil {
		t.Errorf("something is left: %d %v", row, err)
	}
	receive(t, bob, add(t, alice, movedTo("token@new.example:443")))
	if got := kinds(bob); len(got) != 0 {
		t.Errorf("a new token made Bob send %q again", got)
	}
}

func TestOwnNodes(t *testing.T) {
	s := newStore(t, "Alice", "")
	if n, err := s.Nodes(); err != nil || len(n.List) > 0 || n.Only {
		t.Errorf("at first: %+v %v", n, err)
	}
	for _, want := range []Nodes{{List: []string{"a:1", "x@b:2"}, Only: true}, {List: []string{}}} {
		if err := s.SetNodes(want); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Nodes(); err != nil || !slices.Equal(got.List, want.List) || got.Only != want.Only {
			t.Errorf("got %+v (%v), want %+v", got, err, want)
		}
	}
}

// Someone whose app didn't know about moving gets there after updating.
func TestMovedBeforeUpdating(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	alice := newStore(t, "Alice", "")
	if err := errors.Join(s.SetName("Bob"),
		s.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: alice.id.Key(), Secret: []byte("x")})); err != nil {
		t.Fatal(err)
	}
	move := add(t, alice, movedTo("new.example:443"))
	if _, err := s.db.Exec(`INSERT INTO entries (server, id, author, at, body, sig) VALUES (?, ?, ?, 1, ?, ?)`,
		server, move.ID(server), alice.id.Key(), move.Body, move.Sig); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE servers DROP COLUMN node_ord; DROP TABLE left_rooms; DROP INDEX entries_waiting;
		CREATE INDEX entries_unsent ON entries (server, at) WHERE unsent; PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for range 2 {
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		if node := nodeOf(t, s); node != "new.example:443" {
			t.Errorf("after updating, the server is on %q", node)
		}
		s.Close()
	}
}

// The owner still leaves word where a server was before they updated. That also goes for
// moves in an older version that they went back to for a while.
func TestLeftBeforeUpdating(t *testing.T) {
	dir := t.TempDir()
	id, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.SetName("Alice"),
		s.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: id.Key(), Secret: []byte("x")})); err != nil {
		t.Fatal(err)
	}
	for i, node := range []string{"b.example:443", "c.example:443", "token@c.example:443", "d.example:443"} {
		if i == 3 {
			add(t, s, without()) // from here on, the others are in rooms with another key
			time.Sleep(3 * time.Millisecond)
		}
		if _, err := s.db.Exec(`CREATE TABLE before AS SELECT * FROM left_rooms`); err != nil {
			t.Fatal(err)
		}
		add(t, s, movedTo(node))
		want, err := s.Uninformed()
		if err != nil || len(want) == 0 {
			t.Fatalf("nothing to compare with: %v", err)
		}
		// An older version has them in its own table, and leaves ours as it was.
		if _, err := s.db.Exec(`REPLACE INTO left_nodes (server, node, at) SELECT server, node, max(at) FROM left_rooms GROUP BY node;
			DELETE FROM left_rooms; INSERT INTO left_rooms SELECT * FROM before; DROP TABLE before; PRAGMA user_version = 5`); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		got, err := s.Uninformed()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("after moving to %s and updating: %+v (%v), want %+v", node, got, err, want)
		}
		for _, l := range got {
			if err := s.Informed(l); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.Close()
}

// The icon and the order of the channels go along, however old they are.
func TestMovingOldParts(t *testing.T) {
	alice := newStore(t, "Alice", "")
	for _, e := range []Entry{
		{Kind: KindPart, Type: PartOrder, Order: []string{"general"}},
		{Kind: KindPart, Type: PartIcon, Data: picture(t, 10, 10)},
	} {
		receive(t, alice, signedAt(t, alice.id, time.Now().Add(-KeepFor-time.Hour), e))
	}
	add(t, alice, movedTo("new.example:443"))
	if unsent, _, err := alice.Unsent(server, 100); err != nil || len(unsent) != 3 {
		t.Errorf("the new node gets %d entries, want 3: %v", len(unsent), err)
	}
}
