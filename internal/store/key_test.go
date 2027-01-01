package store

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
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

// invited gives an app the key of an invite.
func invited(s *Store, key invite.Key) (news bool, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		v, err := s.servers(tx, `WHERE id = ?`, server)
		if err == nil {
			v[0].Key = key
			news, err = s.take(tx, v[0], nil)
		}
		return err
	})
	return news, err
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
	receive(t, bob, show(t, mallory))
	chat, err := bob.AddChat(mallory.id.Key(), "localhost:7378", server)
	if err != nil {
		t.Fatal(err)
	}
	// change is one with a copy for Bob, that is in order otherwise.
	change := func(by *Store, id string, n int) Entry {
		t.Helper()
		owner := alice.id.Key()
		if id == chat {
			owner = ""
		}
		key, err := invite.NewKey(by.id, id, owner, n, time.Now().UnixMilli())
		box, err2 := identity.SealFor(bob.id.SealKey(), purpose(id, n), key.Secret)
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
		copies := map[string][]byte{bob.id.Key(): box}
		key.Secret = nil
		return Entry{Kind: KindKey, Device: by.id.Key(), SentAt: key.At, Key: &KeyChange{Key: key, Copies: copies}}
	}
	take := func(by *Store, id string, e Entry) Server {
		t.Helper()
		signed, err := sign(by.id, id, e)
		if err != nil {
			t.Fatal(err)
		}
		if _, fresh, err := bob.Receive(id, signed); fresh != (id == server || by == mallory) || err != nil {
			t.Errorf("%s: apps keep entries that they don't apply: %v %v", id, fresh, err)
		}
		v, err := bob.Server(id)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	receive(t, bob, add(t, alice, text("Alice", "hello")))
	before := rowsOf(t, bob, server)
	for i, removed := range []map[string]int64{nil, {alice.id.Key(): 0}, {bob.id.Key(): 0}} {
		e := change(mallory, server, i+1)
		e.Key.Removed = removed
		if v := take(mallory, server, e); v.Out() || v.Removed || v.Key.N != 0 || v.Key.Secret == nil {
			t.Errorf("the server became %+v", v)
		}
		before["entries"]++
	}
	if got := rowsOf(t, bob, server); !reflect.DeepEqual(got, before) {
		t.Errorf("Bob has %v, before %v", got, before)
	}
	if _, err := invited(bob, change(mallory, server, 1).Key.Key); !errors.Is(err, invite.ErrInvalid) {
		t.Errorf("an invite with Mallory's key: %v", err)
	}
	// Whoever has a device of the owner's can't use a key that she made with another.
	phone := newStore(t, "Alice", alice.id.Key())
	link(t, alice, phone)
	receive(t, bob, show(t, phone))
	e := change(alice, server, 1)
	e.Device, e.Key.Removed = phone.id.Key(), map[string]int64{bob.id.Key(): 0}
	if v := take(phone, server, e); v.Removed || v.Key.N != 0 {
		t.Errorf("the server became %+v", v)
	}

	// In a chat either can make one, but not shut out the other.
	e = change(mallory, chat, 2)
	e.Key.Removed = map[string]int64{bob.id.Key(): 0}
	if v := take(mallory, chat, e); v.Out() || v.Removed || v.Key.N != 2 {
		t.Errorf("the chat became %+v", v)
	}
	e = change(mallory, chat, 3)
	clear(e.Key.Copies)
	if v := take(mallory, chat, e); v.Out() || v.Key.N != 2 {
		t.Errorf("without a copy for Bob: %+v", v)
	}
	if v := take(alice, chat, change(alice, chat, 4)); v.Key.N != 2 {
		t.Errorf("someone else changed the chat: %+v", v)
	}

	// One by the owner that leads nowhere shuts people out. It deletes nothing. And one that
	// removes herself changes nothing.
	before = rowsOf(t, bob, server)
	e = change(alice, server, 2)
	e.Key.Removed = map[string]int64{alice.id.Key(): 0}
	if v := take(alice, server, e); v.Key.N != 0 {
		t.Errorf("without its owner, the server became %+v", v)
	}
	before["entries"]++
	e = change(alice, server, 1)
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
	share(show(t, bob))
	share(show(t, mallory))
	// Someone who gives no name isn't in the list that Alice sees.
	hidden, other := newStore(t, "Mallory", owner).id, newStore(t, "Mallory", owner).id
	list := identity.List{Person: hidden.Key()}
	list.Links = append(list.Links, hidden.Change(list, identity.Link{At: 1, Add: other.Key(), Yes: other.Join(hidden.Key())}))
	share(signedBy(t, hidden, Entry{Kind: KindProfile, Type: PartDevice, Seal: hidden.SealKey(), Devices: &list}))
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
	e := must(parse(change))(t)
	secret := []byte(base64.StdEncoding.EncodeToString(a.Secret))
	if len(e.Key.Copies) != 2 || bytes.Contains(change.Body, secret) || bytes.Contains(change.Content, secret) {
		t.Errorf("the change says too much: %s %s", change.Body, change.Content)
	}
	for _, box := range e.Key.Copies {
		if _, err := mallory.id.Unseal(purpose(server, 1), box); err == nil {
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

	// What Mallory writes from now on doesn't count for anyone, on whichever device, also after
	// a key that isn't about her.
	tablet := newStore(t, "Mallory", owner)
	link(t, mallory, tablet)
	share(show(t, tablet))
	share(add(t, alice, Entry{Kind: KindKey, Key: &KeyChange{}}))
	late := add(t, mallory, text("Mallory", "still here"))
	for _, e := range []Signed{late, add(t, tablet, text("Mallory", "and here"))} {
		if _, fresh, err := bob.Receive(server, e); fresh || err != nil {
			t.Errorf("taken: %v %v", fresh, err)
		}
	}
	if got := textsOf(t, bob); len(got) != 3 {
		t.Errorf("Bob sees %q", got)
	}

	// Letting them in again takes another key.
	share(add(t, alice, without()))
	if in, out := names(t, bob); len(in) != 3 || len(out) != 0 || slices.Contains(must(alice.Stale())(t), server) {
		t.Errorf("in: %q, out: %q, or out again soon", in, out)
	}
	if news, err := invited(mallory, keyOf(t, alice)); !news || err != nil {
		t.Errorf("the invite to come back: %v %v", news, err)
	}
	if a, m := keyOf(t, alice), keyOf(t, mallory); a.N != 3 || !reflect.DeepEqual(a, m) {
		t.Errorf("Alice has %+v, Mallory has %+v", a, m)
	}
	receive(t, bob, late) // someone still has it
	if got := textsOf(t, bob); len(got) != 4 {
		t.Errorf("Bob sees %q", got)
	}
}

// Mallory's clock is ahead. What the owner had when they removed them stays, and is listed once.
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
	if !must(alice.Keep(server))(t) || must(alice.Keep(server))(t) {
		t.Error("the list says nothing")
	}
}

// Whatever order entries arrive in, and however often, everyone ends up with the
// same key, members and messages. That holds even if one of the owner's devices is stolen.
func TestNewKeysInAnyOrder(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	phone := newStore(t, "Alice", owner)
	link(t, alice, phone)
	bob, mallory, carol := newStore(t, "Bob", owner), newStore(t, "Mallory", owner), newStore(t, "Carol", owner)
	var log []Signed
	share := func(signed Signed) {
		t.Helper()
		log = append(log, signed)
		for _, s := range []*Store{alice, phone, mallory, carol} {
			receive(t, s, signed)
		}
	}
	for _, s := range []*Store{alice, phone, bob, mallory, carol} {
		share(show(t, s))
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
	share(add(t, phone, without(mallory.id.Key(), carol.id.Key())))
	time.Sleep(3 * time.Millisecond)
	stolen := time.Now()
	forge := func(n int, removed string) {
		t.Helper()
		key := must(invite.NewKey(phone.id, server, owner, n, stolen.UnixMilli()))(t)
		key.Secret = nil
		share(signedAt(t, phone.id, stolen, Entry{Kind: KindKey, Key: &KeyChange{Key: key, Removed: map[string]int64{removed: 0}}}))
	}
	forge(2, owner)
	time.Sleep(3 * time.Millisecond)
	change(t, alice, identity.Link{Remove: phone.id.Key()})
	share(show(t, alice))
	share(add(t, alice, without(mallory.id.Key())))
	// Whoever has the phone goes on as if it was earlier.
	want := keyOf(t, alice)
	forge(want.N, carol.id.Key())
	forge(1000, carol.id.Key())
	if got := keyOf(t, alice); want.N != 3 || !reflect.DeepEqual(got, want) || slices.Contains(must(alice.Stale())(t), server) {
		t.Fatalf("Alice has %+v, before %+v", got, want)
	}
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
	hi := []Signed{show(t, bob), add(t, bob, text("Bob", "hi")), show(t, mallory), add(t, mallory, text("Mallory", "hi"))}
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
	receive(t, alice, show(t, mallory))
	dave := newStore(t, "Dave", owner) // joined with the old invite, which Alice doesn't know
	one := add(t, alice, without(mallory.id.Key()))
	receive(t, dave, one)
	receive(t, mallory, one)
	if got := keyOf(t, dave); got.N != 1 || got.Secret != nil {
		t.Errorf("Dave has %+v", got)
	}
	key := keyOf(t, alice)
	if news, err := invited(dave, key); !news || err != nil {
		t.Errorf("Dave's new invite: %v %v", news, err)
	}
	if got := keyOf(t, dave); !reflect.DeepEqual(got, key) {
		t.Errorf("Dave has %+v", got)
	}
	if news, err := invited(dave, key); news || err != nil {
		t.Errorf("the same again: %v %v", news, err)
	}
	if news, err := invited(mallory, key); news || !errors.Is(err, ErrRemoved) {
		t.Errorf("Mallory with an invite of someone else: %v %v", news, err)
	}

	// Alice makes another key. A friend gives it to Mallory, who isn't back in.
	two := add(t, alice, without(mallory.id.Key()))
	key = keyOf(t, alice)
	if news, err := invited(mallory, key); !news || err != nil {
		t.Errorf("an app can't know yet: %v %v", news, err)
	}
	receive(t, mallory, two)
	if got := keyOf(t, mallory); got.Secret != nil {
		t.Errorf("Mallory has %+v", got)
	}
	// Dave gets there with either of the two, and doesn't go back.
	if news, err := invited(dave, key); !news || err != nil {
		t.Errorf("Dave skips one: %v %v", news, err)
	}
	receive(t, dave, one, two)
	if got := keyOf(t, dave); got.N != 2 || got.Secret == nil {
		t.Errorf("Dave has %+v", got)
	}
}

// Olga's phone is stolen, and the thief sends Bob an invite with a key that he made. Bob has no entry of the phone, so
// only that key is from it. Once he hears that the phone was out by then, Olga's own key counts.
func TestKeyOfThiefInInvite(t *testing.T) {
	desk, phone := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	olga, at := identity.List{Person: desk.Key()}, time.Now().Add(-time.Minute).UnixMilli()
	bob := newStore(t, "Bob", olga.Person)
	olga.Links = append(olga.Links, desk.Change(olga, identity.Link{At: at, Add: phone.Key(), Yes: phone.Join(olga.Person)}))
	before := olga
	olga.Links = append(olga.Links, desk.Change(olga, identity.Link{At: at + 1, Remove: phone.Key()}))
	hers := must(invite.NewKey(desk, server, olga.Person, 1, at+2))(t)
	his := must(invite.NewKey(phone, server, olga.Person, 5, at+3))(t)
	must(invited(bob, hers))(t)
	if err := bob.tx(func(tx *sql.Tx) error {
		v, err := bob.servers(tx, `WHERE id = ?`, server)
		if err == nil {
			v[0].Key = his
			_, err = bob.take(tx, v[0], &before)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	said := hers
	said.Secret = nil
	copies := map[string][]byte{bob.id.Key(): must(identity.SealFor(bob.id.SealKey(), purpose(server, 1), hers.Secret))(t)}
	receive(t, bob, signedAt(t, desk, time.UnixMilli(at+2), Entry{Kind: KindKey, Key: &KeyChange{Key: said, Copies: copies}}),
		claim(t, desk, olga.Person, olga.Links...))
	if got := keyOf(t, bob); got.N != 1 {
		t.Errorf("he still uses key %d", got.N)
	}
}

// The owner's own app may get a key from an invite too, after going back to an old
// copy. It learns later what to tell those who still look in the old room.
func TestOwnerWithInvite(t *testing.T) {
	alice := newStore(t, "Alice", "")
	old := anotherCopy(t, alice, alice.id.Key())
	change := add(t, alice, without())
	if news, err := invited(old, keyOf(t, alice)); !news || err != nil {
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
	link(t, alice, newStore(t, "Alice", owner))
	hello := add(t, alice, text("Alice", "hello"))
	log := []Signed{
		signedAt(t, alice.id, time.Now().Add(-20*time.Hour), text("Alice", "yesterday")),
		show(t, alice),
		show(t, bob),
		hello,
		add(t, alice, Entry{Kind: KindServer, Name: "The Lab"}),
		add(t, alice, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"}),
		add(t, alice, Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 20, 20)}),
		add(t, alice, Entry{Kind: KindKeep, Type: keepRoles, Keep: []string{"x"}}),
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
	must(0, errors.Join(bob.SetUnsure(server, 0), bob.SetHad(server, time.Now().UnixMilli())))(t) // he has everything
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
	if v, err := bob.Server(server); err != nil || !v.Removed || !v.Out() || v.Name != "The Lab" || string(v.Secret) != "x" || !v.New || v.Unsure == 0 {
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
	if news, err := invited(bob, keyOf(t, alice)); !news || err != nil {
		t.Fatalf("Bob's invite: %v %v", news, err)
	}
	receive(t, bob, append(log, change, again)...)
	before["entries"] += 2
	if got := rowsOf(t, bob, server); !reflect.DeepEqual(got, before) {
		t.Errorf("Bob is back with %v, before %v", got, before)
	}
	if list, err := bob.Channels(server); err != nil || len(list) != 1 || list[0].Unread > 0 {
		t.Errorf("Bob has %+v (%v)", list, err)
	}
	if slices.ContainsFunc(page(t, bob), func(m Message) bool { return m.From != 0 }) {
		t.Errorf("Bob takes what he had before for late: %+v", page(t, bob))
	}
}

// Rooms that a server left are told where it went, again every day. Nothing else stays
// in those with another key.
func TestOldRooms(t *testing.T) {
	alice := newStore(t, "Alice", "")
	left := func() []Left {
		t.Helper()
		list, err := alice.Uninformed()
		for i, l := range list {
			err = errors.Join(err, alice.Informed(l))
			list[i].place, list[i].Owner = "", ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	word := func(want ...Signed) {
		t.Helper()
		got := must(alice.Word(server))(t)
		order := func(a, b Signed) int { return bytes.Compare(a.Body, b.Body) }
		slices.SortFunc(got, order)
		if slices.SortFunc(want, order); !reflect.DeepEqual(got, want) {
			t.Errorf("the word is %s, want %s", got, want)
		}
	}
	later := func(by time.Duration) {
		t.Helper()
		if _, err := alice.db.Exec(`UPDATE left_rooms SET at = at - ?1, told = told - ?1`, by.Milliseconds()); err != nil {
			t.Fatal(err)
		}
	}
	first, me := keyOf(t, alice).Secret, show(t, alice)
	change := add(t, alice, without())
	if got, want := left(), []Left{{Server: server, Node: "localhost:7378", Key: first, Alone: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after a new key: %+v, want %+v", got, want)
	}
	word(me, change)
	if got := left(); len(got) > 0 {
		t.Errorf("again on the same day: %+v", got)
	}

	// On another node the same key goes on, and people may still need what is there.
	second := keyOf(t, alice).Secret
	move := add(t, alice, movedTo("new.example:443"))
	if got, want := left(), []Left{{Server: server, Node: "localhost:7378", Key: first, Alone: true}, {Server: server, Node: "localhost:7378", Key: second}}; len(got) != 2 ||
		!reflect.DeepEqual(got, want) && !reflect.DeepEqual([]Left{got[1], got[0]}, want) {
		t.Errorf("after moving: %+v, want %+v", got, want)
	}
	word(me, change, move)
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

// Alice's desk moves the server while her phone gives it a new key. Whoever heard of only one of that is in a room
// that the other device never was in. Both leave word in all of them.
func TestTwoChangesAtOnce(t *testing.T) {
	desk := newStore(t, "Alice", "")
	phone := newStore(t, "Alice", desk.id.Key())
	link(t, desk, phone)
	receive(t, phone, show(t, desk))
	receive(t, desk, show(t, phone))
	rooms := func(s *Store) (out []string) {
		t.Helper()
		for _, l := range must(s.Uninformed())(t) {
			out = append(out, fmt.Sprintf("%s %x", l.Node, l.Key))
		}
		slices.Sort(out)
		return out
	}
	first := keyOf(t, desk).Secret
	moved := add(t, desk, movedTo("b.example:443"))
	renewed := add(t, phone, Entry{Kind: KindKey, Key: &KeyChange{}})
	receive(t, desk, renewed)
	receive(t, phone, moved)
	second := keyOf(t, desk).Secret
	want := []string{fmt.Sprintf("b.example:443 %x", first), fmt.Sprintf("localhost:7378 %x", first), fmt.Sprintf("localhost:7378 %x", second)}
	slices.Sort(want)
	for name, s := range map[string]*Store{"desk": desk, "phone": phone} {
		if got := rooms(s); !slices.Equal(got, want) || nodeOf(t, s) != "b.example:443" || !bytes.Equal(keyOf(t, s).Secret, second) {
			t.Errorf("the %s leaves word in %q, want %q", name, got, want)
		}
	}

	// Long after that, everyone has heard of it.
	must(desk.db.Exec(`UPDATE left_rooms SET at = at - ?`, 2*crossed.Milliseconds()))(t)
	receive(t, desk, add(t, phone, Entry{Kind: KindKey, Key: &KeyChange{}}))
	want = append(want, fmt.Sprintf("b.example:443 %x", second))
	slices.Sort(want)
	if got := rooms(desk); !slices.Equal(got, want) {
		t.Errorf("after one more key the desk leaves word in %q, want %q", got, want)
	}
}

// Alice makes a new key on her desk, and then one on her phone, before either hears of the other. The first one counts.
// If the other one removes somebody who is still in there with that, her app makes a third, and they are out.
func TestTwoKeysAtOnce(t *testing.T) {
	desk := newStore(t, "Alice", "")
	alice := desk.Me()
	phone, bob, carol, dave := newStore(t, "Alice", alice), newStore(t, "Bob", alice), newStore(t, "Carol", alice), newStore(t, "Dave", alice)
	link(t, desk, phone)
	list := must(desk.Own())(t)
	before := []Signed{show(t, desk), show(t, phone), show(t, bob), show(t, carol), show(t, dave), add(t, bob, text("Bob", "hi"))}
	another := func(s *Store, log ...Signed) *Store {
		other := anotherCopy(t, s, alice)
		if s.Me() == alice {
			become(t, other, list)
		}
		receive(t, other, append(slices.Clone(before), log...)...)
		return other
	}
	for what, c := range map[string]struct {
		first, second, out []string
		third              bool
	}{
		"in the first one":  {first: []string{bob.Me()}, out: []string{"Bob"}},
		"in the second one": {second: []string{bob.Me()}, out: []string{"Bob"}, third: true},
		"one in each":       {first: []string{carol.Me()}, second: []string{bob.Me()}, out: []string{"Bob", "Carol"}, third: true},
		"the same in both":  {first: []string{bob.Me()}, second: []string{bob.Me()}, out: []string{"Bob"}},
	} {
		desk, phone := another(desk), another(phone)
		one := add(t, desk, without(c.first...))
		time.Sleep(2 * time.Millisecond)
		two := add(t, phone, without(c.second...))
		receive(t, desk, two)
		receive(t, phone, one)
		all := []*Store{desk, phone}
		for _, s := range []*Store{bob, carol, dave} {
			all = append(all, another(s, one, two), another(s, two, one))
		}
		for name, s := range map[string]*Store{"desk": desk, "phone": phone} {
			if third := slices.Contains(must(s.Stale())(t), server); third != c.third {
				t.Errorf("removed %s: the %s makes a third key: %v", what, name, third)
			}
		}
		if c.third {
			next := add(t, phone, Entry{Kind: KindKey, Key: &KeyChange{}})
			for _, s := range all {
				receive(t, s, next)
			}
			if slices.Contains(must(desk.Stale())(t), server) {
				t.Errorf("removed %s: the desk makes one more key", what)
			}
		}
		want := keyOf(t, desk)
		for _, s := range all {
			key := keyOf(t, s)
			if name := must(s.Name())(t); slices.Contains(c.out, name) {
				if key.Secret != nil {
					t.Errorf("removed %s, %s has the key %+v", what, name, key)
				}
			} else if _, out := names(t, s); !reflect.DeepEqual(key, want) || !slices.Equal(out, c.out) {
				t.Errorf("removed %s: %s has the key %+v without %q, want %+v without %q", what, name, key, out, want, c.out)
			}
		}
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
	receive(t, alice, show(t, s))
	receive(t, s, add(t, alice, movedTo("new.example:443")))
	if _, err := s.db.Exec(`DROP TABLE left_rooms; DROP VIEW closed;
		ALTER TABLE servers DROP COLUMN key; ALTER TABLE servers DROP COLUMN key_n; ALTER TABLE servers DROP COLUMN key_at; ALTER TABLE servers DROP COLUMN key_sig;
		ALTER TABLE servers DROP COLUMN key_by; ALTER TABLE servers DROP COLUMN key_ord;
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
	}
	receive(t, s, add(t, alice, without()))
	if got, want := keyOf(t, s), keyOf(t, alice); !reflect.DeepEqual(got, want) || got.N != 1 {
		t.Errorf("after a new key, Bob has %+v, want %+v", got, want)
	}
	// As if a version that doesn't know new keys had kept that one. In 0.8, left_rooms had one
	// more column.
	if _, err := s.db.Exec(`UPDATE servers SET key = NULL, key_n = 0, key_at = 0, key_sig = NULL, key_ord = '';
		ALTER TABLE left_rooms ADD word TEXT NOT NULL DEFAULT ''; PRAGMA user_version = 6`); err != nil {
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

// A thief makes Ann's list as long as he can, and Mallory comes as many people who have lists as
// well. Alice can still remove them, and whoever was there before gets the new key.
func TestFullServer(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	desk, phone, bob, old := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Bob", owner), newStore(t, "Bob", owner)
	link(t, desk, phone)
	link(t, bob, old)
	receive(t, alice, show(t, alice), show(t, desk), show(t, phone), show(t, bob), show(t, old))
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := alice.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(key string) {
		t.Helper()
		exec(`INSERT INTO profiles (server, key, part, ord, value, data) VALUES (?, ?, 'device', '', '', ?)`, server, key, alice.id.SealKey())
	}
	list, his := must(phone.Own())(t), []*identity.Identity{}
	for range 49 {
		next, now := must(identity.Load(t.TempDir()))(t), time.Now().UnixMilli()
		list.Links = append(list.Links, phone.id.Change(list, identity.Link{At: now, Add: next.Key(), Yes: next.Join(list.Person)}))
		shows(next.Key())
		if his = append(his, next); len(his) > 1 {
			for i := range int64(20) {
				list.Links = append(list.Links, next.Change(list, identity.Link{At: now + i, Remove: his[0].Key()}))
			}
		}
	}
	if err := alice.Learn(list); err != nil {
		t.Fatal(err)
	}
	links := string(must(json.Marshal(list.Links[:50]))(t))
	var hers []string
	for i := range 200 {
		key := fmt.Sprintf("%043d", i)
		if hers = append(hers, key); i == 150 { // these fill what is left between the others
			links = string(must(json.Marshal([]identity.Link{list.Links[1], list.Links[3]}))(t))
		}
		exec(`INSERT INTO members (server, key, name, links) VALUES (?, ?, 'Mallory', ?)`, server, key, links)
		exec(`INSERT INTO entries (server, id, author, person, at, body, sig) VALUES (?1, ?2, ?2, ?2, 0, '{}', '')`, server, key)
		shows(key)
	}
	time.Sleep(3 * time.Millisecond)
	change(t, bob, identity.Link{Remove: old.id.Key()})
	receive(t, alice, show(t, bob))
	signed := add(t, alice, without(fmt.Sprintf("%043d", 0)))
	receive(t, bob, signed)
	key, anns := must(parse(signed))(t).Key, 0
	for device := range key.Copies {
		if must(alice.Person(server, device))(t) == desk.Me() {
			anns++
		}
	}
	if key.Copies[desk.id.Key()] == nil || key.Copies[phone.id.Key()] == nil || keyOf(t, bob).Secret == nil || anns != 10 {
		t.Errorf("Ann has %d copies for her devices, and Bob has %+v", anns, keyOf(t, bob))
	}
	for _, id := range append(must(bob.Own())(t).IDs(), list.IDs()...) {
		if !slices.Contains(key.Links, id) {
			t.Fatalf("it doesn't go by all of Ann's list and Bob's, only by %d links", len(key.Links))
		}
	}
	if stale := must(alice.Stale())(t); len(stale) > 0 {
		add(t, alice, Entry{Kind: KindKey, Key: &KeyChange{}}) // once he was out, there was room for one more
	}
	if stale := must(alice.Stale())(t); len(stale) > 0 {
		t.Error("every new key calls for the next")
	}
	if word := must(json.Marshal(must(alice.Word(server))(t)))(t); len(word) > proto.MaxPayload-1000 {
		t.Errorf("what goes into old rooms takes %d bytes", len(word))
	}

	// Carol came after all of Mallory's people. Once those are out, there is room for what she says.
	carol, lost := newStore(t, "Carol", owner), newStore(t, "Carol", owner)
	link(t, carol, lost)
	receive(t, alice, show(t, carol), show(t, lost))
	change(t, carol, identity.Link{Remove: lost.id.Key()})
	receive(t, alice, show(t, carol))
	add(t, alice, without(hers...))
	if stale := must(alice.Stale())(t); len(stale) == 0 {
		t.Error("nobody noticed that Carol removed a device")
	}
	add(t, alice, Entry{Kind: KindKey, Key: &KeyChange{}})
	if stale := must(alice.Stale())(t); len(stale) > 0 {
		t.Error("the new key doesn't go by what Carol says")
	}
}
