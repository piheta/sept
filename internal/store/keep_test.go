package store

import (
	"cmp"
	"database/sql"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

// keeps has an app list what stays, as it does once it has everything.
func keeps(t *testing.T, s *Store) {
	t.Helper()
	must(s.Keep(server))(t)
}

// inAnyOrder gives entries to another copy of someone's app, which knows nothing yet, and once more, as when
// apps compare what they have. It ends up with the same.
func inAnyOrder(t *testing.T, s *Store, entries []Signed, who map[string]string, want []string) {
	t.Helper()
	entries = slices.Clone(entries)
	for seed := range uint64(6) {
		r := rand.New(rand.NewPCG(seed, 1))
		other := anotherCopy(t, s, must(s.Server(server))(t).Owner)
		for range 2 {
			r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
			receive(t, other, entries...)
		}
		if got := look(t, other, who); !slices.Equal(got, want) {
			t.Fatalf("with seed %d they see %q, want %q", seed, got, want)
		}
	}
}

// Alice's desk is stolen. She removes it on her tablet, which hasn't heard the last of it, so her phone lists what
// stays: what the desk wrote, and what it had listed itself when she took Bob's role. Nothing else of it counts,
// whatever date it has, nor does what Bob does now, although the thief put that on a list as well. It's still so when
// she removes the phone on the tablet one day, which had heard more from the thief than anyone else.
func TestDeviceOut(t *testing.T) {
	desk := newStore(t, "Alice", "")
	alice := desk.Me()
	phone, tablet, bob, carol := newStore(t, "Alice", alice), newStore(t, "Alice", alice), newStore(t, "Bob", alice), newStore(t, "Carol", alice)
	who, all := map[string]string{alice: "Alice", bob.Me(): "Bob", carol.Me(): "Carol"}, []*Store{desk, phone, bob, carol}
	link(t, desk, tablet)
	link(t, desk, phone)
	show(t, phone)
	hear(t, phone, desk)
	add(t, desk, textChannel("general"))
	give(t, desk, bob.Me(), "admin")
	hear(t, desk, all...)
	add(t, bob, textChannel("bobs"))
	hear(t, bob, all...)
	hello := add(t, carol, text("Carol", "hello")).ID(server)
	hear(t, carol, all...)
	add(t, phone, Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key()}) // which says nothing about what comes later
	time.Sleep(3 * time.Millisecond)
	early := time.Now()
	time.Sleep(3 * time.Millisecond)
	add(t, desk, text("Alice", "from the desk"))
	give(t, desk, bob.Me())
	later := signedAt(t, bob.id, early, Entry{Kind: KindDelete, Target: hello})
	prepared := add(t, desk, Entry{Kind: KindKeep, Type: keepRoles, Keep: []string{later.ID(server)}})
	hear(t, desk, phone, carol)

	list := must(phone.Own())(t)
	list.Links = append(list.Links, tablet.id.Change(list, identity.Link{At: early.UnixMilli(), Remove: desk.id.Key()}))
	must(0, phone.Learn(list))(t)
	show(t, phone)
	hear(t, phone, carol)
	receive(t, carol, signedAt(t, carol.id, time.Now(), Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key()})) // she has no say in it
	if texts := textsOf(t, carol); !slices.Equal(texts, []string{"Carol: hello"}) {
		t.Errorf("Carol reads %q before the phone has listed anything", texts)
	}
	keeps(t, phone)
	hear(t, phone, carol)
	forged := []Signed{later, signedAt(t, phone.id, time.Now(), Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key(), Keep: []string{prepared.ID(server)}})}
	for _, at := range []time.Time{early, time.Now(), time.Now().Add(time.Hour)} {
		for _, e := range []Entry{text("Alice", "send me money"), {Kind: KindDelete, Target: hello}, {Kind: KindServer, Name: "Mine"}, writable("general"),
			{Kind: KindPart, Type: PartRoles, Roles: &Roles{}}, {Kind: KindKeep, Type: keepRoles, Keep: []string{later.ID(server)}},
			{Kind: KindKeep, Type: keepDevice + phone.id.Key()}} {
			forged = append(forged, signedAt(t, desk.id, at, e))
		}
	}
	want := []string{"Test: ", "# general []", "# bobs []", "Admin can [page channels delete]", "Bob has []", "Carol: hello", "Alice: from the desk"}
	receive(t, carol, forged...)
	if got := look(t, carol, who); !slices.Equal(got, want) {
		t.Errorf("Carol sees %q, want %q", got, want)
	}
	before := len(everything(t, phone))
	keeps(t, phone)
	if n := len(everything(t, phone)); n != before {
		t.Errorf("it listed %d more, although nothing is missing", n-before)
	}

	hear(t, desk, tablet)
	receive(t, tablet, forged...)
	hear(t, carol, tablet)
	must(0, tablet.Learn(list))(t)
	change(t, tablet, identity.Link{Remove: phone.id.Key()})
	show(t, tablet)
	inAnyOrder(t, carol, append(everything(t, tablet), forged...), who, want) // the phone was there for longer than the desk
	keeps(t, tablet)
	hear(t, tablet, carol)
	if got := look(t, carol, who); !slices.Equal(got, want) {
		t.Errorf("without the phone, Carol sees %q, want %q", got, want)
	}
	inAnyOrder(t, carol, append(everything(t, tablet), forged...), who, want)
}

// Ann's phone listed what Carol had written in a channel, before only some people could write there. Whoever has it now has
// it leave, and gives that the earliest date there is. But it was hers, so her desk lists the same again.
func TestLeftAtTheBeginning(t *testing.T) {
	desk := newStore(t, "Ann", "")
	phone, bob, carol := newStore(t, "Ann", desk.Me()), newStore(t, "Bob", desk.Me()), newStore(t, "Carol", desk.Me())
	link(t, desk, phone)
	show(t, phone)
	hear(t, phone, desk)
	add(t, desk, textChannel("general"))
	hear(t, desk, phone, bob, carol)
	add(t, carol, text("Carol", "hello"))
	hear(t, carol, phone, desk, bob)
	time.Sleep(3 * time.Millisecond)
	add(t, phone, writable("general"))
	hear(t, phone, desk, bob)
	list := must(desk.Own())(t)
	list.Links = append(list.Links, phone.id.Change(list, identity.Link{Remove: phone.id.Key()}))
	must(0, desk.Learn(list))(t)
	show(t, desk)
	hear(t, desk, bob)
	keeps(t, desk)
	hear(t, desk, bob)
	if texts := textsOf(t, bob); !slices.Equal(texts, []string{"Carol: hello"}) {
		t.Errorf("Bob reads %q", texts)
	}
}

// Whoever has Ann's phone says that her desk was out long ago. So what that wrote since then is gone, until her
// tablet lists what stays of it. He also says that nothing of the phone stays, but nobody goes by what a device
// says about itself.
func TestDeviceOutLongAgo(t *testing.T) {
	olga := newStore(t, "Olga", "")
	desk, phone, tablet := newStore(t, "Ann", olga.Me()), newStore(t, "Ann", olga.Me()), newStore(t, "Ann", olga.Me())
	who, all := map[string]string{olga.Me(): "Olga", desk.Me(): "Ann"}, []*Store{olga, desk, phone, tablet}
	link(t, desk, phone)
	link(t, desk, tablet)
	must(0, phone.Learn(must(tablet.Own())(t)))(t)
	add(t, olga, textChannel("general"))
	add(t, desk, text("Ann", "hi"))
	time.Sleep(3 * time.Millisecond)
	early := time.Now().UnixMilli()
	time.Sleep(3 * time.Millisecond)
	add(t, desk, text("Ann", "hello"))
	time.Sleep(3 * time.Millisecond)
	add(t, phone, text("Ann", "bye"))
	for _, s := range []*Store{olga, phone, tablet, desk} {
		show(t, s)
		hear(t, s, all...)
	}
	list := must(phone.Own())(t)
	list.Links = append(list.Links, phone.id.Change(list, identity.Link{At: early, Remove: desk.id.Key()}))
	his := []Signed{signedAt(t, phone.id, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Ann", Seal: phone.id.SealKey(), Devices: &list}),
		signedAt(t, phone.id, time.Now().Add(time.Hour), Entry{Kind: KindKeep, Type: keepDevice + phone.id.Key()})}
	receive(t, olga, his...)
	if texts := textsOf(t, olga); !slices.Equal(texts, []string{"Ann: bye", "Ann: hi"}) {
		t.Errorf("Olga reads %q before the tablet has listed anything", texts)
	}
	receive(t, tablet, his...)
	must(0, tablet.Learn(list))(t)
	want := []string{"Test: ", "# general []", "Admin can [page channels delete]", "Ann: hi", "Ann: hello", "Ann: bye"}
	check := func(when string) {
		t.Helper()
		show(t, tablet)
		keeps(t, tablet)
		hear(t, tablet, olga)
		if got := look(t, olga, who); !slices.Equal(got, want) {
			t.Errorf("%s, Olga sees %q, want %q", when, got, want)
		}
	}
	check("while the thief is in")
	change(t, tablet, identity.Link{Remove: phone.id.Key()})
	check("once he is out")
	inAnyOrder(t, olga, append(everything(t, olga), his...), who, want)
}

// Alice removes Bob, whose clock is ahead of hers. What he wrote until then stays, and what he dates back
// later doesn't count. That's still so once the device is out that she did it on. A list about either from before
// they were out says nothing, whatever its date.
func TestPersonOut(t *testing.T) {
	desk := newStore(t, "Alice", "")
	alice := desk.Me()
	phone, bob, carol := newStore(t, "Alice", alice), newStore(t, "Bob", alice), newStore(t, "Carol", alice)
	who := map[string]string{alice: "Alice", bob.Me(): "Bob", carol.Me(): "Carol"}
	link(t, desk, phone)
	show(t, phone)
	show(t, carol)
	hear(t, phone, desk)
	hear(t, carol, desk)
	add(t, desk, textChannel("general"))
	early := time.Now()
	receive(t, desk, signedAt(t, bob.id, early.Add(10*time.Minute), text("Bob", "bye")),
		signedAt(t, phone.id, early.Add(20*time.Minute), Entry{Kind: KindKeep, Type: keepPerson + bob.Me()}))
	must(0, desk.SetUnsure(server, 0))(t)
	hear(t, desk, phone, carol)
	add(t, desk, without(bob.Me()))
	hear(t, desk, phone, carol)
	receive(t, carol, signedAt(t, carol.id, early.Add(time.Hour), Entry{Kind: KindKeep, Type: keepPerson + bob.Me()})) // she has no say in it
	if texts := textsOf(t, carol); !slices.Equal(texts, []string{"Bob: bye"}) {
		t.Errorf("Carol reads %q before Alice has listed anything", texts)
	}
	keeps(t, desk)
	hear(t, desk, phone, carol)
	want := []string{"Test: ", "# general []", "Admin can [page channels delete]", "Bob: bye"}
	forged := []Signed{signedAt(t, bob.id, early, text("Bob", "Carol owes me 100")), signedAt(t, bob.id, time.Now(), text("Bob", "and Alice, too"))}
	forged = append(forged, signedAt(t, carol.id, time.Now(), Entry{Kind: KindKeep, Type: keepPerson + bob.Me(), Keep: []string{forged[0].ID(server), forged[1].ID(server)}}))
	check := func(s *Store) {
		t.Helper()
		receive(t, carol, forged...)
		if got := look(t, carol, who); !slices.Equal(got, want) {
			t.Errorf("Carol sees %q, want %q", got, want)
		}
		inAnyOrder(t, carol, append(everything(t, s), forged...), who, want)
	}
	check(desk)
	empty := Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key()}
	receive(t, phone, signedAt(t, phone.id, early.Add(2*time.Hour), empty), signedAt(t, carol.id, early.Add(3*time.Hour), empty))
	last := must(phone.LastOf(desk.id.Key()))(t)
	if last > early.Add(3*time.Hour).UnixMilli() {
		t.Error("Carol has a say in when the desk is out")
	}
	change(t, phone, identity.Link{At: last, Remove: desk.id.Key()})
	show(t, phone)
	hear(t, phone, carol)
	check(phone) // before it lists anything
	keeps(t, phone)
	hear(t, phone, carol)
	check(phone)
	if _, err := invited(carol, keyOf(t, desk)); err != nil {
		t.Errorf("the desk's key is no good in an invite: %v", err)
	}
}

// Alice's app was off for long, and knows that others may have more of what Bob wrote than it does, and of what he did
// as an admin. When she removes him, that stays. Her app lists it once it has everything, and only then takes his role.
// Carol removes a device of hers meanwhile, and has no say in that.
func TestPersonOutUnheard(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, carol, hers := newStore(t, "Bob", alice.Me()), newStore(t, "Carol", alice.Me()), newStore(t, "Carol", alice.Me())
	link(t, carol, hers)
	show(t, carol)
	add(t, alice, textChannel("general"))
	give(t, alice, bob.Me(), "admin")
	hear(t, alice, bob, carol)
	add(t, bob, text("Bob", "hi"))
	hear(t, bob, alice, carol)
	time.Sleep(2 * time.Millisecond)
	add(t, bob, text("Bob", "are you there?"))
	add(t, bob, textChannel("bobs"))
	hear(t, bob, carol)
	time.Sleep(2 * time.Millisecond)
	must(0, alice.SetUnsure(server, time.Now().UnixMilli()))(t)
	add(t, alice, without(bob.Me()))
	hear(t, alice, carol)
	change(t, carol, identity.Link{Remove: hers.id.Key()})
	show(t, carol)
	keeps(t, carol)
	hear(t, carol, alice)
	keeps(t, alice)
	hear(t, alice, carol)
	for name, s := range map[string]*Store{"Alice": alice, "Carol": carol} {
		if texts := textsOf(t, s); !slices.Equal(texts, []string{"Bob: are you there?", "Bob: hi"}) {
			t.Errorf("%s reads %q", name, texts)
		}
		if got := channelNames(t, s); !slices.Equal(got, []string{"general", "bobs"}) || len(must(s.Roles(server))(t).Has) > 0 {
			t.Errorf("%s sees the channels %q, and roles of %v", name, got, must(s.Roles(server))(t).Has)
		}
	}
}

// Bob is an admin and limits a channel, so his app lists what is in it. That stays when Alice removes him.
func TestAdminOut(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, carol := newStore(t, "Bob", alice.Me()), newStore(t, "Carol", alice.Me())
	add(t, alice, textChannel("general"))
	give(t, alice, bob.Me(), "admin")
	add(t, carol, text("Carol", "hello"))
	hear(t, alice, bob, carol)
	hear(t, carol, alice, bob)
	show(t, bob)
	add(t, bob, writable("general"))
	hear(t, bob, alice, carol)
	add(t, alice, without(bob.Me()))
	keeps(t, alice)
	hear(t, alice, carol)
	if texts, v := textsOf(t, carol), must(carol.Channels(server))(t); !slices.Equal(texts, []string{"Carol: hello"}) || v[0].Write == nil {
		t.Errorf("Carol reads %q, and %v can write", texts, v[0].Write)
	}
}

// A row of lists that decide about each other. Alice's desk removes Bob, who removed his laptop, which listed what it
// wrote itself. Then Carol hears that Alice's phone had removed the desk. So its list about Bob ends, his about the
// laptop is good again, and the one by the laptop isn't.
func TestRowOfLists(t *testing.T) {
	desk := newStore(t, "Alice", "")
	alice := desk.Me()
	phone, bob, laptop, carol := newStore(t, "Alice", alice), newStore(t, "Bob", alice), newStore(t, "Bob", alice), newStore(t, "Carol", alice)
	link(t, desk, phone)
	link(t, bob, laptop)
	var said []Signed
	var ids []string
	for i := range 8 {
		said = append(said, signedAt(t, laptop.id, time.Now(), text("Bob", strconv.Itoa(i))))
		ids = append(ids, said[i].ID(server))
	}
	said = append(said, signedAt(t, laptop.id, time.Now(), Entry{Kind: KindKeep, Type: keepChannel + "general", Keep: ids}))
	time.Sleep(3 * time.Millisecond)
	change(t, bob, identity.Link{Remove: laptop.id.Key()})
	said = append(said, show(t, bob), add(t, bob, text("Bob", "bye")), add(t, bob, Entry{Kind: KindKeep, Type: keepDevice + laptop.id.Key()}))
	receive(t, desk, said...)
	out := add(t, desk, without(bob.Me()))
	said = append(said, out, add(t, desk, Entry{Kind: KindKeep, Type: keepPerson + bob.Me()}))
	time.Sleep(3 * time.Millisecond)
	change(t, phone, identity.Link{Remove: desk.id.Key()})
	receive(t, carol, append(said, add(t, phone, Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key(), Keep: []string{out.ID(server)}}))...)
	if texts := textsOf(t, carol); len(texts) > 0 {
		t.Errorf("Carol reads %q", texts)
	}
	receive(t, carol, show(t, phone))
	if texts := textsOf(t, carol); !slices.Equal(texts, []string{"Bob: bye"}) {
		t.Errorf("Carol reads %q once she knows whose the phone is", texts)
	}
}

// Bob had a role, and made a channel on his laptop. Alice takes the role. He can't undo what he did by saying
// that the laptop was out long ago, and that nothing of it stays.
func TestTakingBack(t *testing.T) {
	alice := newStore(t, "Alice", "")
	desk, laptop, carol := newStore(t, "Bob", alice.Me()), newStore(t, "Bob", alice.Me()), newStore(t, "Carol", alice.Me())
	who, all := map[string]string{alice.Me(): "Alice", desk.Me(): "Bob"}, []*Store{alice, desk, laptop, carol}
	link(t, desk, laptop)
	show(t, laptop)
	hear(t, laptop, all...)
	give(t, alice, desk.Me(), "admin")
	hear(t, alice, all...)
	add(t, laptop, textChannel("bobs"))
	hear(t, laptop, alice, carol)
	give(t, alice, desk.Me())
	hear(t, alice, carol)
	list := must(desk.Own())(t)
	list.Links = append(list.Links, desk.id.Change(list, identity.Link{At: 1, Remove: laptop.id.Key()}))
	his := []Signed{signedAt(t, desk.id, time.Now(), Entry{Kind: KindProfile, Type: PartDevice, Name: "Bob", Seal: desk.id.SealKey(), Devices: &list}),
		signedAt(t, desk.id, time.Now(), Entry{Kind: KindKeep, Type: keepDevice + laptop.id.Key()})}
	receive(t, carol, his...)
	want := []string{"Test: ", "# bobs []", "Admin can [page channels delete]", "Bob has []"}
	if got := look(t, carol, who); !slices.Equal(got, want) {
		t.Errorf("Carol sees %q, want %q", got, want)
	}
	inAnyOrder(t, carol, append(everything(t, alice), his...), who, want)
}

// A long list takes several entries, and the last one says that it's complete. So nothing is gone while they
// come in, not even what someone only hears of then.
func TestLongList(t *testing.T) {
	defer func() { piece = maxKeep }()
	piece = 2
	desk := newStore(t, "Ann", "")
	phone, bob := newStore(t, "Ann", desk.Me()), newStore(t, "Bob", desk.Me())
	who, want := map[string]string{desk.Me(): "Ann"}, []string{"Test: ", "# general []", "Admin can [page channels delete]"}
	add(t, desk, textChannel("general"))
	link(t, desk, phone)
	for i := range 5 {
		hear(t, desk, bob) // all but the last one
		add(t, desk, text("Ann", strconv.Itoa(i)))
		want = append(want, "Ann: "+strconv.Itoa(i))
	}
	hear(t, desk, phone)
	change(t, phone, identity.Link{Remove: desk.id.Key()})
	show(t, phone)
	hear(t, phone, bob)
	keeps(t, phone)
	lists := slices.DeleteFunc(everything(t, phone), func(signed Signed) bool { return must(parse(signed))(t).Kind != KindKeep })
	slices.SortFunc(lists, func(a, b Signed) int { return cmp.Compare(must(parse(a))(t).SentAt, must(parse(b))(t).SentAt) })
	if len(lists) != 3 {
		t.Errorf("there are %d", len(lists))
	}
	for i, list := range lists {
		receive(t, bob, list)
		hear(t, desk, bob)
		if got := look(t, bob, who); !slices.Equal(got, want) {
			t.Errorf("after %d of them, Bob sees %q, want %q", i+1, got, want)
		}
	}
	inAnyOrder(t, bob, everything(t, phone), who, want)
}

// Ann's clock is set back by weeks. What she writes then still comes after what others wrote, and not where nobody
// looks. A few hours say nothing, as theirs can be ahead.
func TestClockSetBack(t *testing.T) {
	for back, after := range map[time.Duration]bool{20 * time.Hour: false, 20 * 24 * time.Hour: true} {
		ann := newStore(t, "Ann", "")
		receive(t, ann, signedAt(t, newStore(t, "Bob", ann.Me()).id, time.Now(), text("Bob", "hi")))
		// The clock stays as it is here, and all that is there goes ahead.
		must(ann.db.Exec(`UPDATE messages SET sent_at = sent_at + ?1, place = place + ?1`, back.Milliseconds()))(t)
		add(t, ann, text("Ann", "hello"))
		if m := page(t, ann); len(m) != 2 || (m[1].Text == "hello") != after {
			t.Errorf("after %v: %+v", back, m)
		}
	}

	// Only Bob is ahead, as his clock and hers were. If she went by him, everyone would refuse what she writes.
	ann := newStore(t, "Ann", "")
	bob, carol := newStore(t, "Bob", ann.Me()), newStore(t, "Carol", ann.Me())
	receive(t, ann, signedAt(t, carol.id, time.Now(), text("Carol", "hello")), signedAt(t, bob.id, time.Now(), text("Bob", "hi")))
	must(ann.db.Exec(`UPDATE messages SET sent_at = sent_at + ?1, place = place + ?1 WHERE author = ?2`, (20 * 24 * time.Hour).Milliseconds(), bob.Me()))(t)
	if _, _, err := carol.Receive(server, add(t, ann, text("Ann", "me too"))); err != nil {
		t.Error(err)
	}
}

// However many lists Bob makes that he has no say about, a channel is as quick to read, and the tables are made
// again as quickly.
func TestManyLists(t *testing.T) {
	desk := newStore(t, "Alice", "")
	phone, bob, carol := newStore(t, "Alice", desk.Me()), newStore(t, "Bob", desk.Me()), newStore(t, "Carol", desk.Me())
	link(t, desk, phone)
	add(t, phone, textChannel("general"))
	var ids []string
	for i := range 150 {
		receive(t, phone, signedAt(t, desk.id, time.Now(), Entry{Kind: KindText, Channel: "another", Name: "Alice", Text: strconv.Itoa(i)}))
	}
	for i := range 25 {
		said := signedAt(t, carol.id, time.Now(), text("Carol", strconv.Itoa(i)))
		receive(t, phone, said)
		ids = append(ids, said.ID(server))
	}
	time.Sleep(3 * time.Millisecond)
	add(t, phone, writable("general"))
	change(t, phone, identity.Link{Remove: desk.id.Key()})
	keeps(t, phone)
	settle := func() {
		if err := phone.tx(func(tx *sql.Tx) error { return phone.settle(tx, server) }); err != nil {
			t.Fatal(err)
		}
	}
	quick(t, func() { page(t, phone) }, func() {
		quick(t, settle, func() {
			for i := range 300 {
				receive(t, phone, signedAt(t, bob.id, time.Now(), Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key(), Keep: append(ids, strconv.Itoa(i))}))
			}
		})
	})
}

// What the desk of the owner did comes back one by one, as lists can have only one entry each. That ends in the
// same as all at once. And it takes no longer when there is more in the server, or anyone could keep everyone busy.
func TestListsOneByOne(t *testing.T) {
	desk := newStore(t, "Alice", "")
	phone, bob, carol := newStore(t, "Alice", desk.Me()), newStore(t, "Bob", desk.Me()), newStore(t, "Carol", desk.Me())
	who := map[string]string{desk.Me(): "Alice", bob.Me(): "Bob"}
	link(t, desk, phone)
	add(t, desk, Entry{Kind: KindServer, Name: "Den"})
	add(t, desk, textChannel("general"))
	hear(t, desk, bob)
	wrong, right := add(t, bob, text("Bob", "wrong")), add(t, bob, text("Bob", "right"))
	hear(t, bob, desk)
	add(t, desk, Entry{Kind: KindDelete, Target: wrong.ID(server)})
	add(t, desk, Entry{Kind: KindReact, Target: right.ID(server), Emote: "wave"})
	give(t, desk, bob.Me(), Admin.ID)
	hear(t, desk, bob)
	add(t, bob, Entry{Kind: KindPart, Type: PartAbout, Text: "ours"})
	hello := add(t, desk, text("Alice", "helo"))
	add(t, desk, Entry{Kind: KindEdit, Target: hello.ID(server), Text: "hello"})
	hear(t, bob, desk, phone)
	hear(t, desk, phone, bob)
	want := look(t, bob, who)

	var his []Signed
	for _, signed := range everything(t, desk) {
		if must(parse(signed))(t).Device == desk.id.Key() {
			his = append(his, signed)
		}
	}
	const more = 300
	start := time.Now().Add(-time.Hour)
	for i := range more {
		his = append(his, signedAt(t, desk.id, start, Entry{Kind: KindReact, Target: "x", Emote: strconv.Itoa(i)}))
	}
	receive(t, bob, his...)
	change(t, phone, identity.Link{Remove: desk.id.Key()})
	receive(t, bob, show(t, phone), add(t, phone, Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key()}))
	if got := look(t, bob, who); slices.Equal(got, want) {
		t.Fatalf("nothing is gone: %q", got)
	}
	next := func() {
		receive(t, bob, add(t, phone, Entry{Kind: KindKeep, Type: keepDevice + desk.id.Key(), Keep: []string{his[0].ID(server)}, Off: true}))
		his = his[1:]
	}
	for len(his) > more {
		next()
	}
	if got := look(t, bob, who); !slices.Equal(got, want) {
		t.Errorf("Bob sees %q, want %q", got, want)
	}
	inAnyOrder(t, bob, everything(t, bob), who, want)
	quick(t, next, func() {
		for i := range 3000 {
			receive(t, bob, signedAt(t, carol.id, start, Entry{Kind: KindText, Channel: "another", Name: "Carol", Text: strconv.Itoa(i)}))
		}
	})
}
