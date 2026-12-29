package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// says counts how often a store still has a text. One with only a few letters could be
// in a key by chance.
func says(t *testing.T, s *Store, text string) (n int) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM entries WHERE instr(coalesce(content, body), CAST(?1 AS BLOB)))
		+ (SELECT count(*) FROM messages WHERE instr(text, ?1)) + (SELECT count(*) FROM revisions WHERE instr(text, ?1))
		+ (SELECT count(*) FROM parts WHERE instr(value, ?1))`, text).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// sweep does what an app has done by itself after some days.
func sweep(t *testing.T, s *Store, days int) {
	t.Helper()
	now := time.Now()
	for _, at := range []time.Time{now, now.AddDate(0, 0, days)} {
		if err := s.Sweep(at); err != nil {
			t.Fatal(err)
		}
	}
}

// What was deleted or replaced goes a month later. Everyone still has the same entries and sees
// the same, also someone who only gets what is left.
func TestSweep(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, carol, phone := newStore(t, "Bob", alice.id.Key()), newStore(t, "Carol", alice.id.Key()), newStore(t, "Alice", alice.id.Key())
	link(t, alice, phone)
	log := []Signed{show(t, phone)}
	receive(t, alice, log...)
	do := func(e Entry) string {
		t.Helper()
		log = append(log, add(t, alice, e))
		return log[len(log)-1].ID(server)
	}
	deleted, edited, both, hers := do(text("Alice", "secret one")), do(text("Alice", "secret two")), do(text("Alice", "secret three")), do(text("Alice", "hers"))
	with := text("Alice", "a file, first")
	with.Files = []File{*gifFile("cat.gif", 5)}
	file := do(with)
	do(Entry{Kind: KindEdit, Target: edited, Text: "secret four"})
	do(Entry{Kind: KindEdit, Target: both, Text: "secret five"})
	do(Entry{Kind: KindDelete, Target: deleted})
	do(Entry{Kind: KindDelete, Target: both})
	do(Entry{Kind: KindEdit, Target: edited, Text: "fine"})
	do(Entry{Kind: KindEdit, Target: file, Text: "a file"})
	do(Entry{Kind: KindProfile, Type: PartAbout, Name: "Alice", Text: "secret six"})
	do(Entry{Kind: KindProfile, Type: PartAbout, Name: "Alice", Text: "likes cats"})
	do(Entry{Kind: KindPart, Type: PartAbout, Text: "secret seven"})
	do(Entry{Kind: KindPart, Type: PartAbout, Text: "about cats"})
	do(Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 64, 64)})
	do(Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 65, 65)})
	do(Entry{Kind: "later", Type: "x", Text: "for later versions"})
	do(Entry{Kind: KindProfile, Type: "later", Text: "for later versions"})
	log = append(log, show(t, alice), handmade(t, alice.id, `"kind":"text","text":"from 0.8"`))
	for _, e := range []Entry{{Kind: KindDelete, Target: hers}, {Kind: KindEdit, Target: edited, Text: "not Bob's to edit"}} {
		log = append(log, signedAt(t, bob.id, time.Now().Add(time.Minute), e))
	}
	receive(t, alice, log[len(log)-3:]...)
	receive(t, bob, log...)
	icon := iconOf(t, alice)

	sweep(t, alice, 29)
	if n := says(t, alice, "secret"); n == 0 {
		t.Error("it's gone before a stolen device could be removed")
	}
	sweep(t, alice, 31)
	if n := says(t, alice, "secret"); n > 0 {
		t.Errorf("%d are left", n)
	}
	if n := says(t, alice, "for later versions"); n != 2 {
		t.Errorf("%d of 2 that later versions may need are left", n)
	}
	// Carol only has Alice to ask, long after all of it was sent. What she can't check yet comes again.
	_, rows, err := alice.Unsent(server, 100)
	if err := errors.Join(err, alice.MarkSent(rows)); err != nil {
		t.Fatal(err)
	}
	left := everything(t, alice)
	for range 10 {
		rand.Shuffle(len(left), func(i, j int) { left[i], left[j] = left[j], left[i] })
		for _, e := range left {
			_, _, _ = carol.Receive(server, e)
		}
	}
	want := []string{"Alice: a file", "Alice: fine", "Alice: from 0.8", "Alice: hers"}
	for _, s := range []*Store{alice, bob, carol} {
		if got := textsOf(t, s); !slices.Equal(got, want) || iconOf(t, s) != icon {
			t.Errorf("%q, want %q", got, want)
		}
		if about := must(s.Server(server))(t).About; about != "about cats" {
			t.Errorf("the server says %q", about)
		}
		if m, err := s.Members(server); err != nil || m[0].Profile.About != "likes cats" {
			t.Errorf("%+v (%v)", m, err)
		}
		if files, _, err := s.Files(server, file); err != nil || len(files) != 1 {
			t.Errorf("%d files (%v)", len(files), err)
		}
		if seals, err := s.Seals(Server{ID: server, Peer: alice.id.Key()}); err != nil || len(seals) != 2 { // each device says it once
			t.Errorf("%d of her devices get new keys (%v)", len(seals), err)
		}
		if got, want := must(s.Digest(server))(t), must(bob.Digest(server))(t); !slices.Equal(got, want) {
			t.Error("they don't have the same entries")
		}
	}
}

// Nobody can hide from newcomers what others say, or change it.
func TestMissingContent(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	hello := add(t, alice, text("Alice", "hello"))
	id := hello.ID(server)
	for what, e := range map[string]Entry{
		"text": text("Alice", "hi"), "edit": {Kind: KindEdit, Target: id, Text: "hi"}, "device": {Kind: KindProfile, Type: PartDevice, Name: "Alice", Seal: []byte("x")},
		"picture": {Kind: KindProfile, Type: PartPicture, Data: picture(t, 64, 64)}, "icon": {Kind: KindPart, Type: PartIcon, Data: picture(t, 64, 64)},
		"key": {Kind: KindKey, Key: &KeyChange{Key: invite.Key{N: 1, At: 1}, Copies: map[string][]byte{"x": {1}}}},
	} {
		signed := signedAt(t, alice.id, time.UnixMilli(1), e)
		signed.Content = nil
		if _, _, err := bob.Receive(server, signed); err == nil {
			t.Errorf("%s: taken without its content", what)
		}
	}
	for what, e := range map[string]Entry{"kind": {Kind: "later", Text: "x"}, "part": {Kind: KindPart, Type: "later", Text: "x"}} {
		signed := signedBy(t, alice.id, e)
		signed.Content = nil
		receive(t, bob, signed)
		if len(must(bob.Lacking(server, []string{signed.ID(server)}))(t)) > 0 {
			t.Errorf("only later versions can tell whether a %s is needed", what)
		}
	}
	other := hello
	other.Content = []byte(`{"text":"goodbye"}`)
	if _, _, err := bob.Receive(server, other); err == nil {
		t.Error("someone else can change what Alice said")
	}
	// What the entry itself says there doesn't count, or it would depend on who still has the content.
	e := must(parse(hello))(t)
	e.Text = "something else"
	body := must(json.Marshal(e))(t)
	both := Signed{Body: body, Sig: alice.id.Sign(entryContext, []byte(server), body), Content: hello.Content}
	receive(t, bob, both)
	if got := textsOf(t, bob); !slices.Equal(got, []string{"Alice: hello"}) || must(parse(Signed{Body: body}))(t).Text != "" {
		t.Errorf("%q", got)
	}
	sum := sha256.Sum256(hello.Content)
	odd := handmade(t, alice.id, fmt.Sprintf(`"kind":"edit","target":%q,"sum":%q,"deep":%s`, id, base64.StdEncoding.EncodeToString(sum[:]), deep))
	odd.Content = hello.Content
	receive(t, bob, odd)
	sweep(t, bob, 31) // one that SQLite can't read doesn't stop it
}

// Bob hears what a stolen phone of Alice's did, but only two months later that she had removed
// it before. Dave hears that in time, and drops nothing.
func TestContentComesBack(t *testing.T) {
	desk := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", desk.id.Key()), newStore(t, "Dave", desk.id.Key())
	phone := newStore(t, "Alice", desk.id.Key())
	link(t, desk, phone)
	one, two := add(t, desk, text("Alice", "the one")), add(t, desk, text("Alice", "two"))
	fixed := add(t, desk, Entry{Kind: KindEdit, Target: two.ID(server), Text: "me too"})
	log := []Signed{show(t, desk), one, two, fixed, add(t, bob, text("Bob", "three"))}
	change(t, desk, identity.Link{Remove: phone.id.Key()})
	time.Sleep(2 * time.Millisecond)
	log = append(log, add(t, phone, Entry{Kind: KindDelete, Target: one.ID(server)}), add(t, phone, Entry{Kind: KindEdit, Target: two.ID(server), Text: "nonsense"}))
	receive(t, bob, log...)
	receive(t, dave, log...)
	sweep(t, dave, 20)
	receive(t, dave, show(t, desk))
	sweep(t, dave, 40)
	if says(t, dave, "the one") == 0 || says(t, dave, "me too") == 0 {
		t.Error("Dave dropped what counts")
	}
	sweep(t, bob, 60)
	if got := textsOf(t, bob); !slices.Equal(got, []string{"Alice: nonsense", "Bob: three"}) || says(t, bob, "the one")+says(t, bob, "me too") > 0 {
		t.Errorf("Bob has %q", got)
	}
	receive(t, bob, show(t, desk))
	sweep(t, bob, 60)
	receive(t, bob, one, two, fixed) // which he asks for again
	if got := textsOf(t, bob); !slices.Equal(got, []string{"Alice: me too", "Alice: the one", "Bob: three"}) {
		t.Errorf("Bob has %q", got)
	}
}

// What Bob deleted is gone from Dave's device after a month. Then it doesn't count, as Alice took his
// role on a device that hadn't heard of that. So the message comes back from someone who has it.
func TestDeletedAndBack(t *testing.T) {
	alice := newStore(t, "Alice", "")
	laptop := newStore(t, "Alice", alice.Me())
	link(t, alice, laptop)
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	give(t, alice, bob.Me(), "admin")
	show(t, alice)
	show(t, laptop)
	his := add(t, dave, text("Dave", "hello"))
	hear(t, alice, laptop, bob, dave)
	receive(t, bob, his)
	receive(t, dave, add(t, bob, Entry{Kind: KindDelete, Target: his.ID(server)}))
	sweep(t, dave, 31)
	if n := says(t, dave, "hello"); n > 0 || len(page(t, dave)) > 0 {
		t.Errorf("%d places still say it", n)
	}
	give(t, laptop, bob.Me())
	hear(t, laptop, dave)
	sweep(t, dave, 62)
	receive(t, dave, his)
	if got := textsOf(t, dave); !slices.Equal(got, []string{"Dave: hello"}) {
		t.Errorf("Dave sees %q", got)
	}
}
