package store

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// change signs a change to a person's list with one of their devices, and tells that about
// it, which then tells others with show.
func change(t *testing.T, by *Store, link identity.Link) {
	t.Helper()
	if _, err := by.AddChat(by.Me(), "", ""); err != nil && err != ErrAlreadyJoined {
		t.Fatal(err)
	}
	list, err := by.Own()
	if err != nil {
		t.Fatal(err)
	}
	link.At = max(link.At, time.Now().UnixMilli())
	list.Links = append(slices.Clone(list.Links), by.id.Change(list, link))
	if err := by.Learn(list); err != nil {
		t.Fatal(err)
	}
}

// link adds a device to someone's others.
func link(t *testing.T, by, device *Store) {
	t.Helper()
	change(t, by, identity.Link{Add: device.id.Key(), Yes: device.id.Join(by.Me())})
	list, err := by.Own()
	if err != nil {
		t.Fatal(err)
	}
	become(t, device, list)
}

// become makes a device one of someone's.
func become(t *testing.T, device *Store, list identity.List) {
	t.Helper()
	if err := device.Become(list.Person); err != nil {
		t.Fatal(err)
	}
	if _, err := device.AddChat(list.Person, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := device.Learn(list); err != nil {
		t.Fatal(err)
	}
	if _, err := device.db.Exec(`UPDATE members SET key = ? WHERE key = ?`, list.Person, device.id.Key()); err != nil { // it was there before
		t.Fatal(err)
	}
}

// show returns what a device tells others about itself.
func show(t *testing.T, s *Store) (e Signed) {
	t.Helper()
	if err := errors.Join(s.ShowDevice(server), s.ShowProfile(server)); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`SELECT body, sig, content FROM entries JOIN profiles p ON id = substr(ord, 18) WHERE p.server = ? AND p.key = ? AND part = ?`,
		server, s.id.Key(), PartDevice).Scan(&e.Body, &e.Sig, &e.Content); err != nil {
		t.Fatal(err)
	}
	return e
}

// everything returns what counts of a server's entries.
func everything(t *testing.T, s *Store) []Signed {
	t.Helper()
	var ids []string
	if err := s.ids(server, func(id string) { ids = append(ids, id) }); err != nil {
		t.Fatal(err)
	}
	out, err := s.Entries(server, ids, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// talk has all of them compare what they have, as apps do, until nobody gives them anything new.
func talk(t *testing.T, r *rand.Rand, all ...*Store) {
	t.Helper()
	for range 3 {
		for _, s := range all {
			for _, o := range all {
				entries := everything(t, o)
				entries = slices.DeleteFunc(entries, func(e Signed) bool {
					lacking, err := s.Lacking(server, []string{e.ID(server)})
					return err == nil && len(lacking) == 0
				})
				r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
				receive(t, s, entries...)
			}
		}
	}
}

// sight is what someone sees of a server.
func sight(t *testing.T, s *Store, who map[string]string) string {
	t.Helper()
	v, err := s.Server(server)
	if err != nil {
		t.Fatal(err)
	}
	members, err := s.Members(server)
	if err != nil {
		t.Fatal(err)
	}
	channels, err := s.Channels(server)
	if err != nil {
		t.Fatal(err)
	}
	out := fmt.Sprintf("%q of %s on %s\n", v.Name, who[v.Owner], v.Node)
	for _, m := range members {
		out += fmt.Sprintf("  %s: %q, about %q, removed %v\n", who[m.Key], m.Name, m.Profile.About, m.Removed)
	}
	for _, c := range channels {
		out += "  # " + c.Name + "\n"
	}
	for _, m := range page(t, s) {
		out += fmt.Sprintf("  %s: %s %v", who[m.Key], m.Text, m.Edited)
		for _, r := range m.Reactions {
			var by []string
			for _, key := range r.Keys {
				by = append(by, who[key])
			}
			slices.Sort(by)
			out += fmt.Sprintf(" %s%v", r.Emote, by)
		}
		out += "\n"
	}
	return out
}

// newcomers get the same entries in many orders, and have to see the same.
func newcomers(t *testing.T, owner string, entries []Signed, who map[string]string, want string) {
	t.Helper()
	entries = slices.Clone(entries)
	seeds := uint64(20)
	if testing.Short() {
		seeds = 5
	}
	for seed := range seeds {
		r := rand.New(rand.NewPCG(seed, 1))
		r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
		carol := newStore(t, "Carol", owner)
		receive(t, carol, entries...)
		if _, err := carol.db.Exec(`DELETE FROM members WHERE name = 'Carol'`); err != nil {
			t.Fatal(err)
		}
		if got := sight(t, carol, who); got != want {
			t.Fatalf("seed %d: Carol sees\n%swant\n%s", seed, got, want)
		}
	}
}

// What someone writes on two devices is hers, and so is the server.
func TestTwoDevices(t *testing.T) {
	desk := newStore(t, "Ann", "")
	ann := desk.id.Key()
	phone, bob := newStore(t, "Ann", ann), newStore(t, "Bob", ann)
	who := map[string]string{ann: "ann", phone.id.Key(): "PHONE", bob.id.Key(): "bob"}
	add(t, desk, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"})
	old := add(t, desk, text("Ann", "from before")).ID(server)
	link(t, desk, phone)
	both := func() { t.Helper(); talk(t, rand.New(rand.NewPCG(1, 1)), desk, phone, bob) }
	show(t, phone)
	both()
	add(t, bob, text("Bob", "from Bob"))
	both()
	hers := add(t, phone, Entry{Kind: KindText, Channel: "general", Name: "Ann", Text: "from the phone", Target: old}).ID(server)
	add(t, phone, Entry{Kind: KindEdit, Target: old, Text: "changed on the phone"})
	add(t, phone, Entry{Kind: KindReact, Target: old, Emote: "heart"})
	add(t, phone, Entry{Kind: KindChannel, Channel: "more", Name: "made on the phone", Type: "text"})
	add(t, bob, Entry{Kind: KindReact, Target: hers, Emote: "wave"})
	both()
	add(t, desk, Entry{Kind: KindReact, Target: old, Emote: "heart", Off: true})
	add(t, desk, Entry{Kind: KindReact, Target: hers, Emote: "wave"})
	add(t, desk, Entry{Kind: KindEdit, Target: hers, Text: "changed at the desk"})
	add(t, desk, Entry{Kind: KindServer, Name: "Our den"})
	if err := phone.SetAbout("on the phone"); err != nil {
		t.Fatal(err)
	}
	show(t, phone)
	both()
	want := sight(t, bob, who)
	t.Log("\n" + want)
	for _, s := range []*Store{desk, phone} {
		if got := sight(t, s, who); got != want {
			t.Errorf("Ann sees\n%s", got)
		}
	}
	newcomers(t, ann, everything(t, bob), who, want)
	if c, err := desk.Channels(server); err != nil || c[0].Unread != 0 {
		t.Errorf("she wrote after Bob on her phone, so she has read his message: %+v %v", c, err)
	}
}

// The first device is stolen, and the phone removes it. What the thief does then doesn't
// count, whatever people heard first.
func TestStolenDevice(t *testing.T) {
	desk := newStore(t, "Ann", "")
	ann := desk.id.Key()
	phone, bob := newStore(t, "Ann", ann), newStore(t, "Bob", ann)
	who := map[string]string{ann: "ann", phone.id.Key(): "PHONE", bob.id.Key(): "bob"}
	add(t, desk, Entry{Kind: KindServer, Name: "Den"})
	add(t, desk, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"})
	add(t, desk, Entry{Kind: KindPart, Type: PartIcon, Data: picture(t, 9, 9)})
	before := add(t, desk, text("Ann", "before")).ID(server)
	link(t, desk, phone)
	show(t, phone)
	receive(t, phone, everything(t, desk)...)
	receive(t, desk, everything(t, phone)...)

	time.Sleep(5 * time.Millisecond)
	change(t, phone, identity.Link{Remove: ann})
	show(t, phone)
	time.Sleep(5 * time.Millisecond)
	// The thief's app doesn't know, or pretends not to.
	add(t, desk, text("Ann", "send me money"))
	add(t, desk, Entry{Kind: KindEdit, Target: before, Text: "gone"})
	add(t, desk, Entry{Kind: KindServer, Name: "Mine now"})
	add(t, desk, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text", Off: true})
	add(t, desk, movedTo("203.0.113.7:7378"))
	add(t, desk, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"x"}})
	add(t, desk, Entry{Kind: KindProfile, Type: PartAbout, Name: "Ann", Text: "hacked"})

	add(t, bob, text("Bob", "from Bob"))
	receive(t, bob, everything(t, phone)...)
	want := sight(t, bob, who)
	t.Log("\n" + want)
	if must(bob.Server(server))(t).Icon == "" {
		t.Error("what she set at the desk before is gone")
	}
	entries := slices.Concat(everything(t, phone), everything(t, desk), everything(t, bob))
	newcomers(t, ann, entries, who, want)
	// The thief can't come back with an older date either. For who heard that first, his device
	// is gone once they hear from the phone.
	list, err := desk.Own()
	if err != nil {
		t.Fatal(err)
	}
	his, dave := newStore(t, "Ann", ann), newStore(t, "Dave", ann)
	list.Links = append(list.Links, desk.id.Change(list, identity.Link{At: 1, Add: his.id.Key(), Yes: his.id.Join(ann)}),
		desk.id.Change(list, identity.Link{At: 1, Remove: phone.id.Key()}))
	if err := errors.Join(bob.Learn(list), dave.Learn(must(desk.Own())(t)), dave.Learn(identity.List{Person: ann, Links: list.Links[:len(list.Links)-1]})); err != nil {
		t.Fatal(err)
	}
	if got := must(dave.Person(server, his.id.Key()))(t); got != ann {
		t.Fatalf("for Dave his device is %q's", got)
	}
	receive(t, dave, everything(t, phone)...)
	if got := must(dave.Person(server, his.id.Key()))(t); got != "" {
		t.Errorf("for Dave his device is still %q's", got)
	}
	hello := signedAt(t, his.id, time.Now(), text("Ann", "from him"))
	receive(t, dave, signedAt(t, his.id, time.Now(), Entry{Kind: KindKeep, Type: keepDevice + his.id.Key(), Keep: []string{hello.ID(server)}}), hello)
	if slices.ContainsFunc(page(t, dave), func(m Message) bool { return m.Text == "from him" }) {
		t.Error("for Dave it still has a say")
	}
	for device, whose := range map[*Store]string{desk: "", phone: ann, his: his.id.Key(), bob: bob.id.Key()} {
		if got, err := bob.Person(server, device.id.Key()); got != whose || err != nil {
			t.Errorf("a device is %q's, want %q (%v)", got, whose, err)
		}
	}
	if got := sight(t, bob, who); got != want {
		t.Errorf("Bob sees\n%s", got)
	}
	// Her phone doesn't take that device for one of hers that is out, or it would list what he writes there as hers.
	receive(t, phone, signedAt(t, his.id, time.Now(), text("Ann", "from him")), claim(t, his.id, ann, list.Links...))
	must(phone.Keep(server))(t)
	if slices.ContainsFunc(page(t, phone), func(m Message) bool { return m.Key == ann && m.Text == "from him" }) {
		t.Error("what he writes counts as hers")
	}
}

// Ann's phone added a tablet, and that made a channel read-only, which lists what stays there. Her desk was off, and removes the
// phone. So the tablet never was hers, and nothing of it counts, also not for Dave and her laptop, who had heard of it. The
// laptop doesn't bring back the change without the list, or Carol's message would be gone.
func TestNeverHers(t *testing.T) {
	desk := newStore(t, "Ann", "")
	ann := desk.Me()
	phone, laptop, tablet := newStore(t, "Ann", ann), newStore(t, "Ann", ann), newStore(t, "Ann", ann)
	carol, dave := newStore(t, "Carol", ann), newStore(t, "Dave", ann)
	link(t, desk, phone)
	link(t, desk, laptop)
	must(0, phone.Learn(must(laptop.Own())(t)))(t)
	add(t, desk, textChannel("general"))
	hear(t, desk, carol)
	add(t, carol, text("Carol", "hello"))
	hear(t, carol, desk, laptop, dave)
	link(t, phone, tablet)
	show(t, tablet)
	hear(t, carol, tablet)
	add(t, tablet, writable("general"))
	add(t, tablet, text("Ann", "from the tablet"))
	hear(t, tablet, laptop, dave)
	if texts := textsOf(t, dave); len(texts) != 2 {
		t.Fatalf("while it's hers, Dave reads %q", texts)
	}
	time.Sleep(3 * time.Millisecond)
	change(t, desk, identity.Link{Remove: phone.id.Key()})
	must(0, laptop.Learn(must(desk.Own())(t)))(t)
	show(t, laptop)
	keeps(t, laptop)
	hear(t, laptop, dave)
	for name, s := range map[string]*Store{"Ann": laptop, "Dave": dave} {
		if texts := textsOf(t, s); !slices.Equal(texts, []string{"Carol: hello"}) {
			t.Errorf("%s reads %q", name, texts)
		}
	}
}

// Ann's desk was stolen, and removes her phone. That hasn't heard, and removes the desk. Everyone
// hears of both in some order, also her tablet, which passes on what it believes. Once Olga's app
// has made a new key for her server, all of them see the same.
func TestDevicesRemoveEachOther(t *testing.T) {
	apart, seeds := 0, uint64(8)
	if testing.Short() {
		seeds = 3
	}
	for seed := range seeds {
		r := rand.New(rand.NewPCG(seed, 1))
		olga := newStore(t, "Olga", "")
		owner := olga.id.Key()
		desk, phone, tablet := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Ann", owner)
		bob, carol := newStore(t, "Bob", owner), newStore(t, "Carol", owner)
		who := map[string]string{owner: "olga", desk.id.Key(): "ann", bob.id.Key(): "bob", carol.id.Key(): "carol"}
		link(t, desk, phone)
		link(t, desk, tablet)
		if err := phone.Learn(must(tablet.Own())(t)); err != nil {
			t.Fatal(err)
		}
		all := []*Store{olga, desk, phone, tablet, bob, carol}
		for _, s := range all {
			show(t, s)
		}
		talk(t, r, all...)

		time.Sleep(3 * time.Millisecond)
		change(t, desk, identity.Link{Remove: phone.id.Key()})
		show(t, desk)
		time.Sleep(3 * time.Millisecond)
		change(t, phone, identity.Link{Remove: desk.id.Key()})
		show(t, phone)
		time.Sleep(3 * time.Millisecond)
		add(t, phone, text("Ann", "my desk was stolen"))
		add(t, desk, text("Ann", "send me money"))
		for _, s := range []*Store{olga, tablet, bob, carol} {
			first, second := phone, desk
			if r.IntN(2) == 0 {
				first, second = desk, phone
			}
			receive(t, s, everything(t, first)...)
			receive(t, s, everything(t, second)...)
		}
		if err := tablet.Learn(must(listOf(tablet.db, server, tablet.Me()))(t)); err != nil {
			t.Fatal(err)
		}
		show(t, tablet)
		view := func(s *Store) string {
			on, out := must(listOf(s.db, server, desk.id.Key()))(t).Devices()
			return fmt.Sprintf("%d on, phone %v, %d out\n%s", len(on), slices.Contains(on, phone.id.Key()), len(out), sight(t, s, who))
		}
		talk(t, r, olga, tablet, bob, carol)
		if view(bob) != view(olga) || view(carol) != view(olga) {
			apart++
		}

		time.Sleep(3 * time.Millisecond)
		if stale := must(olga.Stale())(t); len(stale) != 1 {
			t.Fatal("the server needs a new key")
		}
		copies := must(parse(add(t, olga, Entry{Kind: KindKey, Key: &KeyChange{}})))(t).Key.Copies
		if stale := must(olga.Stale())(t); len(stale) != 0 {
			t.Fatal("it has one now")
		}
		if (copies[desk.id.Key()] == nil) == (copies[phone.id.Key()] == nil) {
			t.Fatal("one of the two is out, and only the other gets a copy")
		}
		erin := newStore(t, "Erin", owner) // comes later, and hears the thief first
		receive(t, erin, everything(t, desk)...)
		if _, err := erin.db.Exec(`DELETE FROM members WHERE name = 'Erin'`); err != nil {
			t.Fatal(err)
		}
		talk(t, r, olga, tablet, bob, carol, erin)
		for i, s := range []*Store{tablet, bob, carol, erin} {
			if got, want := view(s), view(olga); got != want {
				t.Fatalf("seed %d: %d sees\n%s\ninstead of\n%s", seed, i, got, want)
			}
		}
	}
	if apart == 0 {
		t.Error("they all agreed without the new key, so this doesn't show what it does")
	}
}

// Mallory has Ann's first device, which Ann removed, and says that it's his. He also says that he
// removed Bob's only one. Whoever is new and hears that first still sees whose they are.
func TestOthersDevices(t *testing.T) {
	olga := newStore(t, "Olga", "")
	owner := olga.id.Key()
	desk, phone, bob := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Bob", owner)
	mallory, tablet := newStore(t, "Ann", owner), newStore(t, "Ann", owner)
	who := map[string]string{owner: "olga", desk.id.Key(): "ann", bob.id.Key(): "bob", mallory.id.Key(): "mallory"}
	add(t, olga, Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text"})
	link(t, desk, phone)
	link(t, mallory, tablet)
	all := []*Store{olga, desk, phone, bob, mallory, tablet}
	for i, s := range all {
		show(t, s)
		add(t, s, text(must(s.Name())(t), fmt.Sprint("hello ", i)))
	}
	talk(t, rand.New(rand.NewPCG(1, 1)), all...)
	want := sight(t, olga, who)
	t.Log("\n" + want)
	time.Sleep(3 * time.Millisecond)
	change(t, phone, identity.Link{Remove: desk.id.Key()})
	change(t, mallory, identity.Link{Add: desk.id.Key(), Yes: desk.id.Join(mallory.Me())})
	change(t, mallory, identity.Link{Remove: bob.id.Key()})
	change(t, mallory, identity.Link{Remove: tablet.id.Key()}) // so that the next key names his devices, too
	his := show(t, mallory)
	receive(t, olga, show(t, phone), his)
	time.Sleep(3 * time.Millisecond)
	add(t, olga, Entry{Kind: KindKey, Key: &KeyChange{}})
	if got := sight(t, olga, who); got != want {
		t.Errorf("Olga sees\n%s", got)
	}
	newcomers(t, owner, everything(t, olga), who, want)

	// Olga's next devices hear him first, and make the next keys. Those don't say that it's his.
	claims := must(mallory.Own())(t)
	i := slices.IndexFunc(claims.Links, func(l identity.Link) bool { return l.Add == desk.id.Key() })
	for range 12 {
		next := newStore(t, "Olga", owner)
		link(t, olga, next)
		receive(t, next, his)
		receive(t, next, everything(t, olga)...)
		add(t, next, Entry{Kind: KindKey, Key: &KeyChange{}})
		if slices.Contains(must(current(next.db, server))(t).Links, claims.Links[i].ID(claims.Person)) {
			t.Fatal("a key says that it's his")
		}
	}
}

// claim is an entry in which a device says something about someone's others.
func claim(t *testing.T, by *identity.Identity, person string, links ...identity.Link) Signed {
	t.Helper()
	return signedAt(t, by, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Devices: &identity.List{Person: person, Links: links}})
}

// Hearing of someone's devices takes as long in a server where much was written.
func TestListsInLongHistory(t *testing.T) {
	alice := newStore(t, "Alice", "")
	add(t, alice, textChannel("general"))
	var people []*identity.Identity
	for range 50 {
		people = append(people, must(identity.Load(t.TempDir()))(t))
	}
	n := 0
	hear := func() { // each says something new, and nothing of it matters
		ann := people[n%len(people)]
		n++
		link := ann.Change(identity.List{Person: ann.Key()}, identity.Link{At: 1, Remove: strconv.Itoa(n)})
		receive(t, alice, claim(t, ann, ann.Key(), link))
	}
	hear()
	hello := add(t, alice, text("Alice", "hello")).ID(server)
	quick(t, hear, func() { // as if she wrote that very often
		if _, err := alice.db.Exec(`WITH RECURSIVE n (n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM n WHERE n < 20000)
			INSERT INTO entries (server, id, author, person, at, body, sig) SELECT server, n, author, person, at, body, sig FROM entries, n WHERE id = ?`, hello); err != nil {
			t.Fatal(err)
		}
	})
}

// Ann's stolen phone says more than any device can, before anyone else of hers says something. Bob is new and hears that
// first. Her laptop, which the phone had added, is still hers, and the phone isn't.
func TestThiefSaysTooMuch(t *testing.T) {
	bob := newStore(t, "Bob", "")
	desk, phone, laptop := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	for _, by := range []*identity.Identity{desk, laptop} {
		s := anotherCopy(t, bob, bob.id.Key())
		ann := identity.List{Person: desk.Key()}
		say := func(by *identity.Identity, link identity.Link) {
			ann.Links = append(ann.Links, by.Change(ann, link))
		}
		say(desk, identity.Link{At: 1, Add: phone.Key(), Yes: phone.Join(ann.Person)})
		say(phone, identity.Link{At: 2, Add: laptop.Key(), Yes: laptop.Join(ann.Person)})
		var much []identity.Link
		for i := range 100 {
			much = append(much, phone.Change(ann, identity.Link{At: 3, Remove: strconv.Itoa(i)}))
		}
		say(by, identity.Link{At: 4, Remove: phone.Key()})
		receive(t, s, claim(t, phone, ann.Person, much[:50]...), claim(t, phone, ann.Person, much[50:]...), claim(t, by, ann.Person, ann.Links...))
		if got := must(s.Person(server, laptop.Key()))(t); got != ann.Person {
			t.Error("the laptop isn't hers any more")
		}
		if got := must(s.Person(server, phone.Key()))(t); got == ann.Person {
			t.Error("the phone is still hers")
		}
	}
}

// What someone says about Ann's devices who isn't one of them changes nothing. So her list isn't made again for that,
// until we hear that it is one.
func TestStrangerSaysSomething(t *testing.T) {
	alice := newStore(t, "Alice", "")
	ann, phone, tablet := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	list := identity.List{Person: ann.Key()}
	first := ann.Change(list, identity.Link{At: 1, Add: phone.Key(), Yes: phone.Join(list.Person)})
	second := phone.Change(list, identity.Link{At: 2, Add: tablet.Key(), Yes: tablet.Join(list.Person)})
	for _, v := range []struct {
		link  identity.Link
		about string
	}{{second, ""}, {first, list.Person}, {second, ""}} {
		signed := claim(t, tablet, list.Person, v.link)
		if got := must(alice.Open(server, signed))(t); got.About != v.about {
			t.Errorf("the link that adds %s changes the list of %q, and should that of %q", v.link.Add, got.About, v.about)
		}
		receive(t, alice, signed)
	}
	if got := must(alice.Person(server, tablet.Key()))(t); got != list.Person {
		t.Error("the tablet isn't Ann's")
	}
}

// All that comes in together is one piece of work, and does the same as one after the other.
func TestHearTogether(t *testing.T) {
	one, all := newStore(t, "Alice", ""), newStore(t, "Alice", "")
	ann := must(identity.Load(t.TempDir()))(t)
	list, names := identity.List{Person: ann.Key()}, map[string]string{ann.Key(): "ann"}
	var came []Signed
	for i := range 10 {
		next := must(identity.Load(t.TempDir()))(t)
		names[next.Key()] = fmt.Sprint("device ", i)
		list.Links = append(list.Links, ann.Change(list, identity.Link{At: int64(i + 1), Add: next.Key(), Yes: next.Join(list.Person)}))
		if i%3 == 2 {
			list.Links = append(list.Links, next.Change(list, identity.Link{At: int64(i + 1), Remove: list.Links[i-1].Add}))
		}
		came = append(came, signedAt(t, next, time.Now(), text("Ann", fmt.Sprint("hello ", i))), claim(t, next, list.Person, list.Links[len(list.Links)-1:]...))
	}
	tomorrow := claim(t, ann, list.Person, ann.Change(list, identity.Link{At: time.Now().Add(30 * time.Hour).UnixMilli(), Remove: ann.Key()}))
	early := must(all.Open(server, tomorrow))(t)
	arrived, lists := []*Arrival{}, []*Arrival{early}
	for _, signed := range came {
		receive(t, one, signed)
		v := must(all.Open(server, signed))(t)
		if arrived = append(arrived, v); v.Devices != nil {
			lists = append(lists, v)
		}
	}
	all.Hear(server, lists...)
	for _, v := range arrived {
		must(0, func() error { _, _, err := all.Add(server, v); return err }())(t)
	}
	if _, _, err := all.Add(server, early); !errors.Is(err, errEarly) {
		t.Errorf("what is dated ahead: %v", err)
	}
	if a, b := sight(t, one, names), sight(t, all, names); a != b {
		t.Errorf("one after the other:\n%s\ntogether:\n%s", a, b)
	}
}

// A new device of Olga's removed another, and that comes with an invite. It doesn't count yet. Once it does, we only
// have to hear of it again.
func TestEarlyInInvite(t *testing.T) {
	identity.Settled = time.Hour
	defer func() { identity.Settled = 0 }()
	olga, phone, tablet := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	list, now := identity.List{Person: olga.Key()}, time.Now()
	at := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	list.Links = append(list.Links, olga.Change(list, identity.Link{At: at(-time.Hour), Add: phone.Key(), Yes: phone.Join(list.Person)}))
	list.Links = append(list.Links, olga.Change(list, identity.Link{At: at(-time.Minute), Add: tablet.Key(), Yes: tablet.Join(list.Person)}))
	list.Links = append(list.Links, tablet.Change(list, identity.Link{At: at(30 * time.Minute), Remove: phone.Key()}))
	bob := newStore(t, "Bob", list.Person)
	if err := bob.tx(func(tx *sql.Tx) error {
		v, err := bob.servers(tx, `WHERE id = ?`, server)
		if err == nil {
			_, err = bob.take(tx, v[0], &list)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if must(bob.Person(server, phone.Key()))(t) != list.Person {
		t.Fatal("the removal counts at once")
	}
	identity.Settled = 0 // the day is over
	receive(t, bob, claim(t, tablet, list.Person, list.Links...))
	if must(bob.Person(server, phone.Key()))(t) == list.Person {
		t.Error("the phone is still hers")
	}
}

// What changes with someone's devices is the same as if everything was made again, and as in a database from before
// there was a table for what people said about them.
func TestListsAgain(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	ann, phone, tablet, bob := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Bob", owner)
	who := map[string]string{owner: "alice", ann.id.Key(): "ann", phone.id.Key(): "phone", tablet.id.Key(): "tablet", bob.id.Key(): "bob"}
	add(t, alice, textChannel("general"))
	hello := add(t, alice, text("Alice", "hello"))
	link(t, ann, phone)
	link(t, phone, tablet)
	all := []*Store{ann, phone, tablet, bob}
	said := map[*Store]string{}
	for i, s := range all {
		receive(t, s, everything(t, alice)...)
		said[s] = add(t, s, text("Ann", fmt.Sprint("hello ", i))).ID(server)
		add(t, s, Entry{Kind: KindEdit, Target: said[s], Text: fmt.Sprint("hello there ", i)})
		add(t, s, Entry{Kind: KindReact, Target: hello.ID(server), Emote: "wave"})
	}
	check := func(what string) {
		t.Helper()
		before := sight(t, alice, who)
		for _, how := range []string{`UPDATE entries SET person = 'nobody'; `, `UPDATE entries SET person = 'nobody'; DELETE FROM links; `} {
			err := alice.tx(func(tx *sql.Tx) error {
				if _, err := tx.Exec(how); err != nil {
					return err
				}
				return errors.Join(relearn(tx, server), alice.settle(tx, server))
			})
			if got := sight(t, alice, who); err != nil || got != before {
				t.Errorf("%s: Alice sees (%v)\n%s\nand from the start\n%s", what, err, before, got)
			}
		}
	}
	for _, s := range []*Store{phone, tablet, bob} { // before she knows whose they are
		receive(t, alice, slices.DeleteFunc(everything(t, s), func(e Signed) bool { return strings.Contains(string(e.Body), `"kind":"profile"`) })...)
	}
	check("strangers")
	receive(t, alice, show(t, tablet))
	check("a tablet")
	receive(t, alice, show(t, phone), show(t, bob))
	check("all")
	time.Sleep(3 * time.Millisecond)
	change(t, phone, identity.Link{Remove: tablet.id.Key()})
	time.Sleep(3 * time.Millisecond)
	for _, e := range []Entry{text("Ann", "too late"), {Kind: KindEdit, Target: said[tablet], Text: "too late"}, {Kind: KindProfile, Type: PartAbout, Name: "Ann", Text: "too late"}} {
		receive(t, alice, add(t, tablet, e)) // which count until she hears the rest
	}
	receive(t, alice, show(t, phone))
	if got := sight(t, alice, who); strings.Contains(got, "too late") {
		t.Errorf("the tablet is out, and Alice still sees\n%s", got)
	}
	check("the tablet is out")
	receive(t, alice, everything(t, ann)...)
	receive(t, alice, everything(t, phone)...)
	check("she heard the rest")
}

// Ann's first device also said that it is Bob's, and Alice heard that first. So only what Ann's phone showed says whose
// the phone is. That still holds once nobody needs those entries any more, and everything is made again.
func TestListStays(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.id.Key()
	ann, phone, bob := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Bob", owner)
	add(t, alice, textChannel("general"))
	who := map[string]string{owner: "alice", ann.id.Key(): "ann", phone.id.Key(): "phone", bob.id.Key(): "bob"}
	adds := func(by, device *Store) Signed {
		person := by.id.Key()
		return claim(t, device.id, person, by.id.Change(identity.List{Person: person}, identity.Link{At: 1, Add: device.id.Key(), Yes: device.id.Join(person)}))
	}
	receive(t, phone, everything(t, alice)...)
	receive(t, alice, adds(bob, ann), adds(ann, phone), add(t, phone, text("Ann", "from the phone")))
	time.Sleep(3 * time.Millisecond)
	receive(t, alice, claim(t, phone.id, ann.id.Key()), claim(t, ann.id, bob.id.Key()))
	before := sight(t, alice, who)
	if !strings.Contains(before, "from the phone") {
		t.Fatalf("Alice sees\n%s", before)
	}
	sweep(t, alice, 31)
	for range 2 {
		if err := alice.tx(func(tx *sql.Tx) error { return alice.settle(tx, server) }); err != nil {
			t.Fatal(err)
		}
	}
	if after := sight(t, alice, who); after != before {
		t.Errorf("Alice saw\n%s\nand after a month\n%s", before, after)
	}
}

// Ann added her phone while her clock was a year ahead. That is no reason to stop listening to her.
// Only what a device does before it has been there for a day has to wait, whatever date it gives.
func TestLinkFromTheFuture(t *testing.T) {
	olga := newStore(t, "Olga", "")
	owner := olga.id.Key()
	desk, phone, bob := newStore(t, "Ann", owner), newStore(t, "Ann", owner), newStore(t, "Bob", owner)
	far := time.Now().AddDate(1, 0, 0).UnixMilli()
	change(t, desk, identity.Link{At: far, Add: phone.id.Key(), Yes: phone.id.Join(desk.Me())})
	added := show(t, desk)
	list := must(desk.Own())(t)
	list.Links = append(list.Links, phone.id.Change(list, identity.Link{At: far + 1, Remove: desk.id.Key()}))
	early := signedAt(t, phone.id, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: phone.id.SealKey(), Devices: &list})
	receive(t, olga, added)
	if _, _, err := olga.Receive(server, early); err == nil {
		t.Error("the phone removed the desk at once")
	}
	time.Sleep(3 * time.Millisecond)
	change(t, desk, identity.Link{Remove: phone.id.Key()})
	receive(t, olga, show(t, desk))
	receive(t, bob, show(t, bob), added, add(t, olga, Entry{Kind: KindKey, Key: &KeyChange{}}), show(t, desk))
	if got := must(bob.Person(server, phone.id.Key()))(t); keyOf(t, bob).N != 1 || got != "" {
		t.Errorf("Bob has key %d, and the phone is %q's", keyOf(t, bob).N, got)
	}
}

// Ann removes her phone, whose clock was hours ahead. What she changes after that still comes last.
func TestAfterRemoval(t *testing.T) {
	desk, phone, bob := newStore(t, "Ann", ""), newStore(t, "Ann", ""), newStore(t, "Bob", "")
	link(t, desk, phone)
	before := show(t, desk)
	ahead := time.Now().Add(5 * time.Hour)
	change(t, desk, identity.Link{At: ahead.UnixMilli(), Remove: phone.id.Key()})
	receive(t, bob, show(t, desk), add(t, desk, Entry{Kind: KindProfile, Type: PartAbout, Name: "Ann", Text: "hers"}),
		signedAt(t, phone.id, ahead.Add(-time.Hour), Entry{Kind: KindProfile, Type: PartAbout, Name: "Ann", Text: "a thief's"}))
	if members := must(bob.Members(server))(t); members[0].Profile.About != "hers" {
		t.Errorf("Bob sees %+v", members[0])
	}

	// Her next device has the server's new key before it hears what that is for.
	add(t, desk, Entry{Kind: KindKey, Key: &KeyChange{}})
	tablet := newStore(t, "Ann", desk.Me())
	link(t, desk, tablet)
	receive(t, tablet, before)
	must(invited(tablet, keyOf(t, desk)))(t)
	if stale := must(tablet.Stale())(t); slices.Contains(stale, server) {
		t.Error("it makes another")
	}
}

// Ann's phone is stolen, and leaves her list by itself, as if that had been long ago. It still has
// the key of the server.
func TestDeviceLeavesQuietly(t *testing.T) {
	olga := newStore(t, "Olga", "")
	desk, phone := newStore(t, "Ann", olga.id.Key()), newStore(t, "Ann", olga.id.Key())
	link(t, desk, phone)
	receive(t, olga, show(t, desk), show(t, phone))
	list := must(phone.Own())(t)
	list.Links = append(list.Links, phone.id.Change(list, identity.Link{At: 1, Remove: phone.id.Key()}))
	receive(t, olga, signedAt(t, phone.id, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: phone.id.SealKey(), Devices: &list}))
	if stale := must(olga.Stale())(t); len(stale) != 1 {
		t.Error("nobody replaces it")
	}
}

// A server needs a new key once a device of Ann's leaves, whichever way that goes.
func TestEveryDeviceThatLeft(t *testing.T) {
	ago := func(days int) int64 { return time.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli() }
	for name, leave := range map[string]func(t *testing.T, ann, phone *Store) (steps [][]identity.Link){
		"she removes it": func(t *testing.T, ann, phone *Store) [][]identity.Link {
			list := must(ann.Own())(t)
			return [][]identity.Link{{ann.id.Change(list, identity.Link{Remove: phone.id.Key(), At: ago(0)})}}
		},
		"by itself": func(t *testing.T, ann, phone *Store) [][]identity.Link {
			list := must(ann.Own())(t)
			return [][]identity.Link{{phone.id.Change(list, identity.Link{Remove: phone.id.Key(), At: ago(7)})}}
		},
		"with another one": func(t *testing.T, ann, phone *Store) [][]identity.Link {
			other, list := newStore(t, "Ann", ""), must(ann.Own())(t)
			first := phone.id.Change(list, identity.Link{Add: other.id.Key(), Yes: other.id.Join(ann.Me()), At: ago(9)})
			list.Merge([]identity.Link{first})
			second := phone.id.Change(list, identity.Link{Remove: other.id.Key(), At: ago(8)})
			list.Links = append(slices.Clone(list.Links), second)
			third := phone.id.Change(list, identity.Link{Remove: phone.id.Key(), At: ago(7)})
			return [][]identity.Link{{first, third}, {second}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			owner := newStore(t, "Olga", "")
			ann, phone := newStore(t, "Ann", owner.id.Key()), newStore(t, "Ann", owner.id.Key())
			must(ann.AddChat(ann.Me(), "", ""))(t)
			must(0, ann.Learn(identity.List{Person: ann.Me(), Links: []identity.Link{
				ann.id.Change(identity.List{Person: ann.Me()}, identity.Link{Add: phone.id.Key(), Yes: phone.id.Join(ann.Me()), At: ago(10)})}}))(t)
			show(t, owner)
			show(t, ann)
			talk(t, rand.New(rand.NewPCG(1, 2)), owner, ann)
			if got := must(owner.Stale())(t); len(got) > 0 {
				t.Errorf("a new key for %v because she is there", got)
			}
			for i, links := range leave(t, ann, phone) {
				list := must(ann.Own())(t)
				if !list.Merge(links) {
					t.Fatal("it isn't true")
				}
				must(0, ann.Learn(list))(t)
				show(t, ann)
				talk(t, rand.New(rand.NewPCG(3, 4)), owner, ann)
				if !slices.Contains(must(owner.Stale())(t), server) {
					t.Errorf("step %d: there is no new key", i+1)
				}
				for n := 1; slices.Contains(must(owner.Stale())(t), server); n++ {
					if _, err := owner.Append(server, Entry{Kind: KindKey, Key: &KeyChange{}}); err != nil || n > 1 {
						t.Fatalf("step %d: %d new keys, %v", i+1, n, err)
					}
				}
				talk(t, rand.New(rand.NewPCG(5, 6)), owner, ann)
			}
		})
	}
}

// Ann had a phone, then another, and now a third. None of that is news for a server that she
// comes into later: a new key would only end the links that others still have.
func TestOldDevicesNeedNoKey(t *testing.T) {
	owner := newStore(t, "Olga", "")
	ann, one, two := newStore(t, "Ann", owner.id.Key()), newStore(t, "Ann", ""), newStore(t, "Ann", "")
	must(ann.AddChat(ann.Me(), "", ""))(t)
	list := identity.List{Person: ann.Me()}
	for i, c := range []struct {
		by   *Store
		link identity.Link
	}{
		{ann, identity.Link{Add: one.id.Key(), Yes: one.id.Join(ann.Me())}},
		{one, identity.Link{Add: two.id.Key(), Yes: two.id.Join(ann.Me())}},
		{two, identity.Link{Remove: one.id.Key()}},
		{ann, identity.Link{Remove: two.id.Key()}},
	} {
		c.link.At = time.Now().Add(-time.Duration(100-5*i) * 24 * time.Hour).UnixMilli()
		if !list.Merge([]identity.Link{c.by.id.Change(list, c.link)}) {
			t.Fatal("it isn't true")
		}
	}
	must(0, ann.Learn(list))(t)
	show(t, owner)
	show(t, ann)
	talk(t, rand.New(rand.NewPCG(1, 2)), owner, ann)
	if _, removed := must(ann.Own())(t).Devices(); len(removed) != 2 {
		t.Fatalf("%d are out", len(removed))
	}
	if got := must(owner.Stale())(t); len(got) > 0 {
		t.Errorf("a new key for %v", got)
	}
}

// A thief has one of Ann's devices. It adds another, and makes a key for her server that goes by
// that. Once she removes it, it goes on as if that was still to come: it makes a key that goes by the
// removal, with the highest number there can be. Or it had told her other device about one that nobody
// else knows. Both are out after the next key, and Bob, who had the first, gets that.
func TestKeysOfThief(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		desk := newStore(t, "Ann", "")
		ann := desk.id.Key()
		phone, his, bob := newStore(t, "Ann", ann), newStore(t, "Ann", ann), newStore(t, "Bob", ann)
		link(t, desk, phone)
		hers, stolen := desk, phone
		if hidden {
			hers, stolen = phone, desk
		}
		for _, s := range []*Store{hers, bob} {
			receive(t, s, show(t, desk), show(t, phone), show(t, bob))
		}
		newKey := func(n int, at time.Time, links []string) (key invite.Key, e Signed) {
			key = must(invite.NewKey(stolen.id, server, ann, n, at.UnixMilli()))(t)
			said := key
			said.Secret = nil
			return key, must(sign(stolen.id, server, Entry{Kind: KindKey, Device: stolen.id.Key(), SentAt: key.At, Key: &KeyChange{Key: said, Links: links}}))(t)
		}
		list := must(stolen.Own())(t)
		list.Links = append(list.Links, stolen.id.Change(list, identity.Link{At: time.Now().UnixMilli(), Add: his.id.Key(), Yes: his.id.Join(ann)}))
		_, first := newKey(1, time.Now(), list.IDs())
		shown := signedAt(t, his.id, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: his.id.SealKey(), Devices: &list})
		for _, s := range []*Store{hers, bob} {
			if receive(t, s, shown, first); must(s.Person(server, his.id.Key()))(t) != ann || keyOf(t, s).N != 1 {
				t.Fatal("he isn't in")
			}
		}
		time.Sleep(3 * time.Millisecond)
		before := time.Now()
		if hidden {
			before = before.Add(23 * time.Hour) // his clock may be as far ahead as that
		}
		highest := int(before.UnixMilli())
		if hidden {
			key, _ := newKey(highest, before, nil)
			must(invited(hers, key))(t)
		}
		time.Sleep(3 * time.Millisecond)
		change(t, hers, identity.Link{Remove: stolen.id.Key()})
		out := show(t, hers)
		if !hidden {
			links := must(listOf(hers.db, server, ann))(t).IDs()
			_, last := newKey(highest, before, links)
			_, more := newKey(highest+1, before, links)
			if _, _, err := hers.Receive(server, more); err == nil {
				t.Error("there is a higher one")
			}
			receive(t, hers, last)
		}
		if stale := must(hers.Stale())(t); !slices.Contains(stale, server) {
			t.Fatalf("hidden %v: only %q need new keys", hidden, stale)
		}
		time.Sleep(3 * time.Millisecond)
		next := add(t, hers, Entry{Kind: KindKey, Key: &KeyChange{}})
		receive(t, bob, next, out)
		if got, want := keyOf(t, bob), keyOf(t, hers); !reflect.DeepEqual(got, want) || got.Maker(ann) != hers.id.Key() || slices.Contains(must(hers.Stale())(t), server) {
			t.Errorf("hidden %v: Bob has %+v, and Ann %+v", hidden, got, want)
		}
		copies := must(parse(next))(t).Key.Copies
		if len(copies) != 2 || copies[hers.id.Key()] == nil || copies[bob.id.Key()] == nil {
			t.Errorf("hidden %v: there are %d copies", hidden, len(copies))
		}
		for _, s := range []*Store{hers, bob} {
			if got := must(s.Person(server, his.id.Key()))(t); got == ann {
				t.Errorf("hidden %v: his device is still hers", hidden)
			}
		}
	}
}

// A thief with Ann's phone fills her list with devices of his. She comes back with her words, and
// still gets every new key.
func TestWordsOnFullList(t *testing.T) {
	bob := newStore(t, "Bob", "")
	phone, laptop := newStore(t, "Ann", bob.Me()), newStore(t, "Ann", bob.Me())
	hers, now := must(identity.OpenWords(identity.NewWords()))(t), time.Now().UnixMilli()
	list := identity.List{Person: hers.Person, Links: []identity.Link{hers.Add(phone.id, 1)}}
	for range identity.MaxDevices {
		his := must(identity.Load(t.TempDir()))(t)
		list.Links = append(list.Links, phone.id.Change(list, identity.Link{At: now, Add: his.Key(), Yes: his.Join(hers.Person)}))
		receive(t, bob, signedAt(t, his, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: his.SealKey(), Devices: &list}))
	}
	list.Links = append(list.Links, hers.Add(laptop.id, now))
	become(t, laptop, list)
	receive(t, bob, show(t, laptop))
	copies := must(parse(add(t, bob, Entry{Kind: KindKey, Key: &KeyChange{}})))(t).Key.Copies
	if len(copies) != 1+identity.MaxDevices+1 || copies[laptop.id.Key()] == nil {
		t.Errorf("there are %d copies, and hers is %x", len(copies), copies[laptop.id.Key()])
	}
}

// What Ann's words say in a server goes for Bob's chat with her as well. What only claims to be from
// them doesn't count in either.
func TestWordsInChat(t *testing.T) {
	bob, hers := newStore(t, "Bob", "x"), must(identity.OpenWords(identity.NewWords()))(t)
	desk, laptop, mallory := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	hears := func(id *identity.Identity, link identity.Link) {
		list := identity.List{Person: hers.Person, Links: []identity.Link{link}}
		receive(t, bob, signedBy(t, id, Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: id.SealKey(), Devices: &list}))
	}
	hears(desk, hers.Add(desk, 1))
	chat := must(bob.AddChat(hers.Person, "localhost:7378", server))(t)
	hears(laptop, hers.Add(laptop, 2))
	claim := mallory.Change(identity.List{Person: hers.Person}, identity.Link{At: 3, Add: mallory.Key(), Yes: mallory.Join(hers.Person)})
	claim.Words = []byte("x")
	hears(mallory, claim)
	for _, where := range []string{server, chat} {
		for id, want := range map[*identity.Identity]bool{desk: true, laptop: true, mallory: false} {
			if person := must(bob.Person(where, id.Key()))(t); (person == hers.Person) != want {
				t.Errorf("in %s, it's %v that a device is hers", where, !want)
			}
		}
	}
}

// Bob hears from Ann's phone in their chat before he hears that it's hers.
func TestNewDeviceInChat(t *testing.T) {
	desk, phone, bob := newStore(t, "Ann", "x"), newStore(t, "Ann", "x"), newStore(t, "Bob", "x")
	receive(t, bob, show(t, desk))
	link(t, desk, phone)
	chat, list := must(bob.AddChat(desk.Me(), "localhost:7378", server))(t), must(desk.Own())(t)
	for i, e := range []Entry{
		{Kind: KindText, Channel: ChatChannel, Name: "Ann", Text: "it's me"},
		{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: phone.id.SealKey(), Devices: &list},
	} {
		e.Device, e.SentAt = phone.id.Key(), time.Now().UnixMilli()
		if _, fresh, err := bob.Receive(chat, must(sign(phone.id, chat, e))(t)); err != nil || fresh != (i > 0) {
			t.Errorf("%d: counts %v (%v)", i, fresh, err)
		}
	}
	m, channels := must(bob.Messages(chat, ChatChannel, "", 10))(t), must(bob.Channels(chat))(t)
	if len(m) != 1 || m[0].Key != desk.Me() || len(channels) != 1 {
		t.Errorf("Bob has %+v in %+v", m, channels)
	}
}

// Later versions may write things that this one doesn't know. It shows what it can, keeps
// everything as it was written, and passes that on. So nobody has to update for them.
func TestFromLaterVersions(t *testing.T) {
	alice, phone := newStore(t, "Alice", ""), newStore(t, "Phone", "").id
	owner, encode := alice.id.Key(), base64.StdEncoding.EncodeToString
	bob, carol := newStore(t, "Bob", owner), newStore(t, "Carol", owner)

	link := fmt.Appendf(nil, `{"by":%q,"at":5,"add":%q,"yes":%q,"sleeps":true}`, owner, phone.Key(), encode(phone.Join(owner)))
	list := fmt.Sprintf(`{"person":%q,"links":[{"b":%q,"s":%q,"new":1}],"new":2}`, owner,
		encode(link), encode(alice.id.Sign("sept-link-v1", []byte(owner), link)))
	var written []Signed
	for _, fields := range []string{
		`"kind":"poll","question":"Pizza?","choices":["yes","no"]`,
		`"kind":"text","name":"Alice","text":"hi","shiny":true`,
		`"kind":"channel","type":"forum","name":"Plans"`,
		`"kind":"part","type":"theme","text":"dark"`,
		`"kind":"profile","type":"mood","text":"happy"`,
		`"kind":"profile","type":"device","name":"Alice","devices":` + list,
	} {
		written = append(written, handmade(t, alice.id, fields))
	}
	receive(t, bob, written...)
	receive(t, carol, everything(t, bob)...)
	for _, s := range []*Store{bob, carol} {
		kept := everything(t, s)
		for _, e := range written {
			if !slices.ContainsFunc(kept, func(k Signed) bool { return bytes.Equal(k.Body, e.Body) }) {
				t.Errorf("didn't keep %s", e.Body)
			}
		}
		if got := page(t, s); len(got) != 1 || got[0].Text != "hi" {
			t.Errorf("shows %+v", got)
		}
		if channels, err := s.Channels(server); len(channels) != 0 || err != nil {
			t.Errorf("shows %+v (%v)", channels, err)
		}
		if person, err := s.Person(server, phone.Key()); person != owner || err != nil {
			t.Errorf("the phone is %q's (%v)", person, err)
		}
	}
}

// Mallory adds the same device thousands of times. Whether something new of hers matters is as quick to find out after
// that, as nobody counts how long that takes.
func TestThiefAddsTooMuch(t *testing.T) {
	alice := newStore(t, "Alice", "")
	mallory, phone := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	list, at := identity.List{Person: mallory.Key()}, int64(0)
	yes := phone.Join(list.Person)
	adds := func(links int) Signed {
		var more []identity.Link
		for range links {
			at++
			more = append(more, mallory.Change(list, identity.Link{At: at, Add: phone.Key(), Yes: yes}))
		}
		return claim(t, mallory, list.Person, more...)
	}
	opens := func() time.Duration { // the quickest of a few, as other tests run meanwhile
		least := time.Hour
		for range 20 {
			signed := adds(1)
			start := time.Now()
			if got := must(alice.Open(server, signed))(t); got.About != list.Person {
				t.Fatal("it doesn't matter")
			}
			least = min(least, time.Since(start))
		}
		return least
	}
	receive(t, alice, adds(1))
	before := opens()
	for range 40 {
		receive(t, alice, adds(250))
	}
	if after := opens(); after > 5*before {
		t.Errorf("it took %v, and takes %v now", before, after)
	}
}
