package store

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

func without(keys ...string) Entry {
	removed := map[string]int64{}
	for _, key := range keys {
		removed[key] = 0
	}
	return Entry{Kind: KindKey, Key: &KeyChange{Removed: removed}}
}

func text(who, text string) Entry {
	return Entry{Kind: KindText, Channel: "general", Name: who, Text: text}
}

func keyOf(t *testing.T, s *Store) invite.Key {
	t.Helper()
	v, err := s.Server(server)
	if err != nil {
		t.Fatal(err)
	}
	return v.Key
}

func names(t *testing.T, s *Store) (in, out []string) {
	t.Helper()
	list, err := s.Members(server)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.Removed {
			out = append(out, m.Name)
		} else {
			in = append(in, m.Name)
		}
	}
	return in, out
}

func textsOf(t *testing.T, s *Store) (out []string) {
	t.Helper()
	for _, m := range page(t, s) {
		out = append(out, m.Name+": "+m.Text)
	}
	slices.Sort(out) // people may write in the same millisecond
	return out
}

// anotherCopy is another copy of someone's app, which knows nothing yet.
func anotherCopy(t *testing.T, s *Store, owner string) *Store {
	t.Helper()
	other, err := Open(t.TempDir(), s.id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	name, _ := s.Name()
	if err := errors.Join(other.SetName(name),
		other.AddServer(Server{ID: server, Name: "Test", Node: "localhost:7378", Owner: owner, Secret: []byte("x")})); err != nil {
		t.Fatal(err)
	}
	return other
}

// rowsOf counts what each table has of a server, also those that are added later.
func rowsOf(t *testing.T, s *Store, server string) map[string]int {
	t.Helper()
	rows, err := s.db.Query(`SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) c ON c.name = 'server' WHERE m.type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var table string
		var n int
		if err := errors.Join(rows.Scan(&table), s.db.QueryRow(`SELECT count(*) FROM `+table+` WHERE server = ?`, server).Scan(&n)); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

// Only the owner of a server can give it a new key, and so delete what someone has.
// Members with a changed app can sign anything.
func TestForgedKey(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, mallory := newStore(t, "Bob", alice.id.Key()), newStore(t, "Mallory", alice.id.Key())
	chat := Server{ID: "chat", Node: "localhost:7378", Secret: []byte("y"), Peer: mallory.id.Key()}
	if err := bob.AddChat(chat, "Mallory"); err != nil {
		t.Fatal(err)
	}
	// change is one with a copy for Bob, that is in order otherwise.
	change := func(by *Store, id string, n int) Entry {
		t.Helper()
		key, err := invite.NewKey(by.id, id, n, time.Now().UnixMilli())
		keys, err2 := by.handing(id, bob.id.Key())
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		copies := map[string][]byte{bob.id.Key(): keys.Seal(key.Secret)}
		key.Secret = nil
		return Entry{Kind: KindKey, Author: by.id.Key(), SentAt: key.At, Key: &KeyChange{Key: key, Copies: copies}}
	}
	take := func(by *Store, id string, e Entry) Server {
		t.Helper()
		signed, err := sign(by.id, id, e)
		if err != nil {
			t.Fatal(err)
		}
		if _, fresh, err := bob.Receive(id, signed); !fresh || err != nil {
			t.Errorf("%s: apps keep entries that they don't apply: %v %v", id, fresh, err)
		}
		v, err := bob.Server(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	receive(t, bob, add(t, alice, text("Alice", "hello")))
	for _, id := range []string{server, chat.ID} {
		before := rowsOf(t, bob, id)
		for i, removed := range []map[string]int64{nil, {alice.id.Key(): 0}, {bob.id.Key(): 0}} {
			e := change(mallory, id, i+1)
			e.Key.Removed = removed
			if v := take(mallory, id, e); v.Out() || v.Removed || v.Key.N != 0 || v.Key.Secret == nil {
				t.Errorf("%s became %+v", id, v)
			}
			before["entries"]++
		}
		if got := rowsOf(t, bob, id); !reflect.DeepEqual(got, before) {
			t.Errorf("%s: Bob has %v, before %v", id, got, before)
		}
	}

	// One by the owner that leads nowhere shuts people out. It deletes nothing.
	before := rowsOf(t, bob, server)
	e := change(alice, server, 1)
	e.Key.Sig = make([]byte, len(e.Key.Sig))
	if v := take(alice, server, e); !v.Out() || v.Removed {
		t.Errorf("Bob's server is %+v", v)
	}
	before["entries"]++
	if got := rowsOf(t, bob, server); !reflect.DeepEqual(got, before) {
		t.Errorf("Bob has %v, before %v", got, before)
	}
}

func TestNewKey(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	bob, mallory := newStore(t, "Bob", owner), newStore(t, "Mallory", owner)
	carol := newStore(t, "Carol", owner) // whom Alice never heard of
	all := []*Store{alice, bob, mallory, carol}
	share := func(signed Signed) Signed {
		t.Helper()
		for _, s := range all {
			receive(t, s, signed)
		}
		return signed
	}
	share(add(t, alice, text("Alice", "hello")))
	share(add(t, bob, text("Bob", "hi")))
	share(add(t, mallory, text("Mallory", "me too")))
	first := keyOf(t, bob)

	if _, err := bob.Append(server, without()); err == nil {
		t.Error("a member could make a new key")
	}
	if _, err := alice.Append(server, without(owner)); err == nil {
		t.Error("the owner could remove herself")
	}
	if err := bob.SetCursor(server, "the node", 7); err != nil {
		t.Fatal(err)
	}
	change := share(add(t, alice, without(mallory.id.Key())))
	a, b, m := keyOf(t, alice), keyOf(t, bob), keyOf(t, mallory)
	if a.N != 1 || !reflect.DeepEqual(a, b) || !a.Valid(server, owner) || bytes.Equal(a.Secret, first.Secret) {
		t.Errorf("Alice has %+v, Bob has %+v", a, b)
	}
	if m.N != 1 || m.Secret != nil || len(page(t, mallory)) > 0 {
		t.Errorf("Mallory has %+v and %d messages", m, len(page(t, mallory)))
	}
	if v, err := bob.Server(server); err != nil || v.Storage != "" || v.Cursor != 0 {
		t.Errorf("Bob reads the new room from %d in %q (%v)", v.Cursor, v.Storage, err)
	}
	// Mallory's app may be changed, and take what it can get.
	var e Entry
	keys, err := mallory.handing(server, owner)
	if err := errors.Join(err, json.Unmarshal(change.Body, &e)); err != nil {
		t.Fatal(err)
	}
	if len(e.Key.Copies) != 2 || bytes.Contains(change.Body, []byte(base64.StdEncoding.EncodeToString(a.Secret))) {
		t.Errorf("the change says too much: %s", change.Body)
	}
	for _, box := range e.Key.Copies {
		if _, err := keys.Open(box); err == nil {
			t.Error("Mallory can open a copy")
		}
	}
	for _, s := range []*Store{alice, bob} {
		if in, out := names(t, s); !slices.Equal(in, []string{"Alice", "Bob"}) || !slices.Equal(out, []string{"Mallory"}) {
			t.Errorf("in: %q, out: %q", in, out)
		}
		if got := textsOf(t, s); !slices.Equal(got, []string{"Alice: hello", "Bob: hi", "Mallory: me too"}) {
			t.Errorf("the history became %q", got)
		}
	}
	for name, pair := range map[string][2]*Store{
		"Alice with Mallory": {alice, mallory}, "Mallory with Bob": {mallory, bob}, "Carol with Bob": {carol, bob},
	} {
		if shared, err := pair[0].Shared(pair[1].id.Key()); err != nil || len(shared) > 0 {
			t.Errorf("%s: shares %v (%v)", name, shared, err)
		}
	}
	if c, got := keyOf(t, carol), textsOf(t, carol); c.N != 1 || c.Secret != nil || len(got) != 3 {
		t.Errorf("Carol has %+v and %q", c, got)
	}

	all = all[:2] // Mallory isn't in the room any more

	// What Mallory writes from now on doesn't count for anyone.
	late := add(t, mallory, text("Mallory", "still here"))
	if _, fresh, err := bob.Receive(server, late); fresh || err != nil {
		t.Errorf("taken: %v %v", fresh, err)
	}
	if got := textsOf(t, bob); len(got) != 3 {
		t.Errorf("Bob sees %q", got)
	}

	// Letting them in again takes another key.
	share(add(t, alice, without()))
	if in, out := names(t, bob); len(in) != 3 || len(out) != 0 {
		t.Errorf("in: %q, out: %q", in, out)
	}
	if news, err := mallory.Adopt(server, keyOf(t, alice)); !news || err != nil {
		t.Errorf("the invite to come back: %v %v", news, err)
	}
	if a, m := keyOf(t, alice), keyOf(t, mallory); a.N != 2 || !reflect.DeepEqual(a, m) {
		t.Errorf("Alice has %+v, Mallory has %+v", a, m)
	}
	receive(t, bob, late) // someone still has it
	if got := textsOf(t, bob); len(got) != 4 {
		t.Errorf("Bob sees %q", got)
	}
}

// Mallory's clock is ahead. What the owner had when they removed them stays.
func TestRemovingSomeoneWithFastClock(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, mallory := newStore(t, "Bob", alice.id.Key()), newStore(t, "Mallory", alice.id.Key())
	last := signedAt(t, mallory.id, time.Now().Add(5*time.Minute), text("Mallory", "last"))
	later := signedAt(t, mallory.id, time.Now().Add(6*time.Minute), text("Mallory", "later"))
	receive(t, alice, last)
	receive(t, bob, last, add(t, alice, without(mallory.id.Key())))
	for _, s := range []*Store{alice, bob} {
		if _, fresh, err := s.Receive(server, later); fresh || err != nil {
			t.Errorf("taken: %v %v", fresh, err)
		}
		if got := textsOf(t, s); !slices.Equal(got, []string{"Mallory: last"}) {
			t.Errorf("after the removal: %q", got)
		}
	}
}

// Whatever order entries arrive in, and however often, everyone ends up with the
// same key, members and messages.
func TestNewKeysInAnyOrder(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	bob, mallory, carol := newStore(t, "Bob", owner), newStore(t, "Mallory", owner), newStore(t, "Carol", owner)
	var log []Signed
	share := func(signed Signed) {
		t.Helper()
		log = append(log, signed)
		for _, s := range []*Store{alice, mallory, carol} {
			receive(t, s, signed)
		}
	}
	share(add(t, alice, Entry{Kind: KindProfile, Name: "Alice", Type: PartAbout, Text: "owner"}))
	share(add(t, bob, text("Bob", "I'm Bob")))
	share(add(t, carol, text("Carol", "and I'm Carol")))
	original := add(t, mallory, text("Mallory", "original"))
	target := original.ID(server)
	share(original)
	share(add(t, mallory, Entry{Kind: KindReact, Target: target, Emote: "KEKW"}))
	share(add(t, mallory, Entry{Kind: KindProfile, Name: "Mallory", Type: PartAbout, Text: "nice"}))
	share(add(t, mallory, Entry{Kind: KindEdit, Target: target, Text: "edited"}))
	time.Sleep(3 * time.Millisecond)
	share(add(t, alice, without(mallory.id.Key())))
	time.Sleep(3 * time.Millisecond)
	// Mallory goes on in the old room, where someone may still take it.
	for _, e := range []Entry{
		text("Mallory", "late"), {Kind: KindEdit, Target: target, Text: "defaced"}, {Kind: KindReact, Target: target, Emote: "KEKW", Off: true},
		{Kind: KindProfile, Name: "Mallory", Type: PartAbout, Text: "rude"},
	} {
		log = append(log, add(t, mallory, e))
	}
	share(add(t, alice, without(mallory.id.Key(), carol.id.Key())))
	share(add(t, alice, without(mallory.id.Key())))

	want := keyOf(t, alice)
	for i := range 40 {
		s := anotherCopy(t, bob, owner)
		rand.Shuffle(len(log), func(i, j int) { log[i], log[j] = log[j], log[i] })
		receive(t, s, log...)
		receive(t, s, log...) // others offer what is missing when they compare
		if got := keyOf(t, s); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d: Bob has %+v, want %+v", i, got, want)
		}
		in, out := names(t, s)
		if !slices.Equal(in, []string{"Alice", "Bob", "Carol"}) || !slices.Equal(out, []string{"Mallory"}) {
			t.Fatalf("%d: in: %q, out: %q", i, in, out)
		}
		if got := textsOf(t, s); !slices.Equal(got, []string{"Bob: I'm Bob", "Carol: and I'm Carol", "Mallory: edited"}) {
			t.Fatalf("%d: Bob sees %q", i, got)
		}
		for _, m := range page(t, s) {
			if (m.ID == target) != (len(m.Reactions) == 1) {
				t.Fatalf("%d: reactions %+v", i, m.Reactions)
			}
		}
		var about string
		if err := s.db.QueryRow(`SELECT value FROM profiles WHERE key = ?`, mallory.id.Key()).Scan(&about); err != nil || about != "nice" {
			t.Fatalf("%d: about Mallory: %q %v", i, about, err)
		}
		a, _ := alice.Digest(server)
		b, _ := s.Digest(server)
		if !bytes.Equal(a, b) {
			t.Fatalf("%d: Alice and Bob keep comparing", i)
		}
	}
}

// The owner makes a new key with an old copy of their app, that doesn't know there
// has been one since.
func TestNewKeyFromOldCopy(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	copied := anotherCopy(t, alice, owner)
	bob, mallory := newStore(t, "Bob", owner), newStore(t, "Mallory", owner)
	hi := []Signed{add(t, bob, text("Bob", "hi")), add(t, mallory, text("Mallory", "hi"))}
	for _, s := range []*Store{alice, copied, bob} {
		receive(t, s, hi...)
	}
	one := add(t, alice, without(mallory.id.Key()))
	time.Sleep(3 * time.Millisecond)
	other := add(t, copied, without())
	want := keyOf(t, alice)
	receive(t, bob, one, other)
	receive(t, mallory, one, other)
	receive(t, copied, one)
	receive(t, alice, other)
	for who, s := range map[string]*Store{"Alice": alice, "her old copy": copied, "Bob": bob} {
		if got := keyOf(t, s); !reflect.DeepEqual(got, want) {
			t.Errorf("%s has %+v, want %+v", who, got, want)
		}
		if in, _ := names(t, s); slices.Contains(in, "Mallory") {
			t.Errorf("Mallory is back in for %s", who)
		}
	}
	if got := keyOf(t, mallory); got.Secret != nil {
		t.Errorf("Mallory has %+v", got)
	}
	fresh := newStore(t, "Bob again", owner)
	receive(t, fresh, other, one)
	if got := keyOf(t, fresh); got.Secret != nil || got.At != want.At {
		t.Errorf("someone without a copy has %+v", got)
	}

	// A copy that never got what Mallory wrote takes away no more of it.
	less := anotherCopy(t, alice, owner)
	receive(t, less, one)
	receive(t, bob, add(t, less, without(mallory.id.Key())))
	if got, want := textsOf(t, bob), []string{"Bob: hi", "Mallory: hi"}; !slices.Equal(got, want) || keyOf(t, bob).N != 2 {
		t.Errorf("Bob has %q, want %q", got, want)
	}
}

func TestKeyFromInvite(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	mallory := newStore(t, "Mallory", owner)
	receive(t, alice, add(t, mallory, text("Mallory", "hi")))
	dave := newStore(t, "Dave", owner) // joined with the old invite, which Alice doesn't know
	one := add(t, alice, without(mallory.id.Key()))
	receive(t, dave, one)
	receive(t, mallory, one)
	if got := keyOf(t, dave); got.N != 1 || got.Secret != nil {
		t.Errorf("Dave has %+v", got)
	}
	key := keyOf(t, alice)
	if news, err := dave.Adopt(server, key); !news || err != nil {
		t.Errorf("Dave's new invite: %v %v", news, err)
	}
	if got := keyOf(t, dave); !reflect.DeepEqual(got, key) {
		t.Errorf("Dave has %+v", got)
	}
	if news, err := dave.Adopt(server, key); news || err != nil {
		t.Errorf("the same again: %v %v", news, err)
	}
	if news, err := mallory.Adopt(server, key); news || !errors.Is(err, ErrRemoved) {
		t.Errorf("Mallory with an invite of someone else: %v %v", news, err)
	}

	// Alice makes another key. A friend gives it to Mallory, who isn't back in.
	two := add(t, alice, without(mallory.id.Key()))
	key = keyOf(t, alice)
	if news, err := mallory.Adopt(server, key); !news || err != nil {
		t.Errorf("an app can't know yet: %v %v", news, err)
	}
	receive(t, mallory, two)
	if got := keyOf(t, mallory); got.Secret != nil {
		t.Errorf("Mallory has %+v", got)
	}
	// Dave gets there with either of the two, and doesn't go back.
	if news, err := dave.Adopt(server, key); !news || err != nil {
		t.Errorf("Dave skips one: %v %v", news, err)
	}
	receive(t, dave, one, two)
	if got := keyOf(t, dave); got.N != 2 || got.Secret == nil {
		t.Errorf("Dave has %+v", got)
	}
}

// The owner's own app may get a key from an invite too, after going back to an old
// copy. It learns later what to tell those who still look in the old room.
func TestOwnerWithInvite(t *testing.T) {
	alice := newStore(t, "Alice", "")
	old := anotherCopy(t, alice, alice.id.Key())
	change := add(t, alice, without())
	if news, err := old.Adopt(server, keyOf(t, alice)); !news || err != nil {
		t.Fatalf("the invite: %v %v", news, err)
	}
	if left, err := old.Uninformed(); err != nil || len(left) > 0 {
		t.Errorf("wants to leave %v (%v)", left, err)
	}
	receive(t, old, change)
	want, err := alice.Uninformed()
	left, err2 := old.Uninformed()
	if err := errors.Join(err, err2); err != nil || len(want) != 1 || !reflect.DeepEqual(left, want) {
		t.Errorf("wants to leave %v, and the other copy %v (%v)", left, want, err)
	}
}

// Whoever is removed keeps nothing of the server, and everything else.
func TestRemovedKeepsNothing(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	bob, dave := newStore(t, "Bob", owner), newStore(t, "Dave", owner) // whom Alice never heard of
	hello := add(t, alice, text("Alice", "hello"))
	log := []Signed{
		hello,
		add(t, alice, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"}),
		add(t, alice, Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 20, 20)}),
		add(t, bob, text("Bob", "hi")),
		add(t, bob, Entry{Kind: KindEdit, Target: hello.ID(server), Text: "not Bob's to edit"}),
		add(t, bob, Entry{Kind: KindReact, Target: hello.ID(server), Emote: "KEKW"}),
		add(t, bob, Entry{Kind: KindProfile, Name: "Bob", Type: PartPicture, Data: picture(t, 10, 10)}),
	}
	for _, s := range []*Store{alice, bob, dave} {
		receive(t, s, log...)
		if err := s.MarkRead(server, "general"); err != nil {
			t.Fatal(err)
		}
	}
	if err := bob.AddServer(Server{ID: "other", Name: "Other", Node: "localhost:7378", Owner: owner, Secret: []byte("y")}); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.Append("other", text("Bob", "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if _, err := bob.db.Exec(`INSERT INTO left_nodes (server, node, at) VALUES (?, 'old.example:443', 1)`, server); err != nil {
		t.Fatal(err)
	}
	before, elsewhere, daves := rowsOf(t, bob, server), rowsOf(t, bob, "other"), rowsOf(t, dave, server)
	for table, n := range before {
		if n == 0 && table != "left_rooms" { // which only the owner has
			t.Fatalf("Bob has nothing in %s, so this doesn't show that it goes", table)
		}
	}

	change := add(t, alice, without(bob.id.Key()))
	receive(t, bob, change)
	receive(t, dave, change)
	receive(t, bob, log...) // the same packet may have more
	for table, n := range rowsOf(t, bob, server) {
		if want := map[string]int{"members": 1}[table]; n != want {
			t.Errorf("Bob has %d rows in %s, want %d", n, table, want)
		}
	}
	if got := rowsOf(t, bob, "other"); !reflect.DeepEqual(got, elsewhere) {
		t.Errorf("Bob's other server has %v, before %v", got, elsewhere)
	}
	if v, err := bob.Server(server); err != nil || !v.Removed || !v.Out() || v.Name != "Test" || string(v.Secret) != "x" {
		t.Errorf("Bob's server is %+v (%v)", v, err)
	}
	// Dave just got no copy, and loses nothing.
	daves["entries"]++
	if got := rowsOf(t, dave, server); !reflect.DeepEqual(got, daves) {
		t.Errorf("Dave has %v, before %v", got, daves)
	}
	if v, err := dave.Server(server); err != nil || v.Removed || !v.Out() {
		t.Errorf("Dave's server is %+v (%v)", v, err)
	}

	// Alice lets Bob back in, who gets everything from the others, as when joining.
	again := add(t, alice, without())
	time.Sleep(3 * time.Millisecond)
	if news, err := bob.Adopt(server, keyOf(t, alice)); !news || err != nil {
		t.Fatalf("Bob's invite: %v %v", news, err)
	}
	receive(t, bob, append(log, change, again)...)
	before["entries"] += 2
	before["reads"], before["left_nodes"] = 0, 0
	if got := rowsOf(t, bob, server); !reflect.DeepEqual(got, before) {
		t.Errorf("Bob is back with %v, before %v", got, before)
	}
	if list, err := bob.Channels(server); err != nil || len(list) != 1 || list[0].Unread > 0 {
		t.Errorf("Bob has %+v (%v)", list, err)
	}
}

// Rooms that a server left are told where it went, again every day. Nothing else stays
// in those with another key.
func TestOldRooms(t *testing.T) {
	alice := newStore(t, "Alice", "")
	left := func() []Left {
		t.Helper()
		list, err := alice.Uninformed()
		for _, l := range list {
			err = errors.Join(err, alice.Informed(l))
		}
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	later := func(by time.Duration) {
		t.Helper()
		if _, err := alice.db.Exec(`UPDATE left_rooms SET at = at - ?1, told = told - ?1`, by.Milliseconds()); err != nil {
			t.Fatal(err)
		}
	}
	first := keyOf(t, alice).Secret
	change := add(t, alice, without())
	if got, want := left(), []Left{{Server: server, Node: "localhost:7378", Key: first, Word: change.ID(server), Alone: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after a new key: %+v, want %+v", got, want)
	}
	if got := left(); len(got) > 0 {
		t.Errorf("again on the same day: %+v", got)
	}

	// On another node the same key goes on, and people may still need what is there.
	second := keyOf(t, alice).Secret
	move := add(t, alice, movedTo("new.example:443"))
	if got, want := left(), []Left{{Server: server, Node: "localhost:7378", Key: second, Word: move.ID(server)}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after moving: %+v, want %+v", got, want)
	}
	later(tellAgain + time.Minute)
	if got := left(); len(got) != 2 {
		t.Errorf("a day later: %+v", got)
	}
	// With the next key, nothing stays in any of them.
	add(t, alice, without())
	if got := left(); len(got) != 3 || slices.ContainsFunc(got, func(l Left) bool { return !l.Alone }) {
		t.Errorf("after another key: %+v", got)
	}
	later(lookFor + time.Minute)
	if got := left(); len(got) > 0 {
		t.Errorf("half a year later: %+v", got)
	}
}

// A database of 0.7 has no columns for new keys.
func TestDatabaseWithoutKeys(t *testing.T) {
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
	receive(t, alice, add(t, s, text("Bob", "hi")))
	receive(t, s, add(t, alice, movedTo("new.example:443")))
	if _, err := s.db.Exec(`DROP TABLE left_rooms;
		INSERT INTO left_nodes (server, node, at) SELECT id, 'localhost:7378', joined_at FROM servers;
		ALTER TABLE servers DROP COLUMN key; ALTER TABLE servers DROP COLUMN key_n; ALTER TABLE servers DROP COLUMN key_at; ALTER TABLE servers DROP COLUMN key_sig;
		ALTER TABLE members DROP COLUMN until; PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s.Close()
		if s, err = Open(dir, id); err != nil {
			t.Fatal(err)
		}
		if got, want := keyOf(t, s), keyOf(t, alice); !reflect.DeepEqual(got, want) || string(got.Secret) != "x" {
			t.Errorf("after updating, Bob has %+v, want %+v", got, want)
		}
		if left, err := s.Uninformed(); err != nil || len(left) > 0 {
			t.Errorf("only the owner leaves word, but Bob wants to in %+v (%v)", left, err)
		}
	}
	receive(t, s, add(t, alice, without()))
	if got, want := keyOf(t, s), keyOf(t, alice); !reflect.DeepEqual(got, want) || got.N != 1 {
		t.Errorf("after a new key, Bob has %+v, want %+v", got, want)
	}
	// As if a version that doesn't know new keys had kept that one.
	if _, err := s.db.Exec(`UPDATE servers SET key = NULL, key_n = 0, key_at = 0, key_sig = NULL; PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(dir, id); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, want := keyOf(t, s), keyOf(t, alice); !reflect.DeepEqual(got, want) {
		t.Errorf("after updating once more, Bob has %+v, want %+v", got, want)
	}
}

// A change has a limit, and one that is too large changes nothing.
func TestLargestKey(t *testing.T) {
	alice := newStore(t, "Alice", "")
	join := func(people int) {
		t.Helper()
		for range people {
			key, _, err := ed25519.GenerateKey(nil)
			if err := errors.Join(err, alice.SetMember(server, base64.RawURLEncoding.EncodeToString(key), "Someone")); err != nil {
				t.Fatal(err)
			}
		}
	}
	join(850)
	receive(t, newStore(t, "Bob", alice.id.Key()), add(t, alice, without()))
	want := keyOf(t, alice)
	join(150)
	if _, err := alice.Append(server, without()); err == nil {
		t.Error("made a change that nobody would take")
	}
	if got := keyOf(t, alice); !reflect.DeepEqual(got, want) {
		t.Errorf("Alice has %+v, want %+v", got, want)
	}
}
