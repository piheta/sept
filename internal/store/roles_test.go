package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// roles has the owner of a server change its roles.
func roles(t *testing.T, s *Store, change func(*Roles)) {
	t.Helper()
	r := must(s.Roles(server))(t)
	change(&r)
	add(t, s, Entry{Kind: KindPart, Type: PartRoles, Roles: &r})
}

func give(t *testing.T, s *Store, person string, ids ...string) {
	t.Helper()
	roles(t, s, func(r *Roles) { r.Has[person] = ids })
}

// writable is a channel in which only the owner and some roles can write.
func writable(id string, by ...string) Entry {
	e := textChannel(id)
	e.Write = append([]string{}, by...)
	return e
}

// hear gives others all that someone has.
func hear(t *testing.T, from *Store, others ...*Store) {
	t.Helper()
	for _, s := range others {
		receive(t, s, everything(t, from)...)
	}
}

// look is what someone sees of a server with roles, one thing in each line.
func look(t *testing.T, s *Store, who map[string]string) (out []string) {
	t.Helper()
	v := must(s.Server(server))(t)
	out = append(out, v.Name+": "+v.About)
	for _, c := range must(s.Channels(server))(t) {
		out = append(out, fmt.Sprintf("# %s %v", c.Name, c.Write))
	}
	r := must(s.Roles(server))(t)
	for _, role := range r.List {
		out = append(out, fmt.Sprintf("%s can %v", role.Name, role.Can))
	}
	var has []string
	for person, ids := range r.Has {
		has = append(has, fmt.Sprintf("%s has %v", who[person], ids))
	}
	slices.Sort(has)
	out = append(out, has...)
	for _, m := range page(t, s) {
		line := who[m.Key] + ": " + m.Text
		if m.Reply != nil {
			line += fmt.Sprintf(" (to %s: %q)", m.Reply.Name, m.Reply.Text)
		}
		out = append(out, line)
	}
	return out
}

// same checks that all of them see that, and so does whoever gets everything in any order.
func same(t *testing.T, who map[string]string, all []*Store, want ...string) {
	t.Helper()
	for _, s := range all {
		if got := look(t, s, who); !slices.Equal(got, want) {
			t.Fatalf("%s sees\n%s\nwant\n%s", who[s.Me()], strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	entries := everything(t, all[0])
	for seed := range uint64(10) {
		r := rand.New(rand.NewPCG(seed, 1))
		r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
		erin := newStore(t, "Erin", all[0].Me())
		receive(t, erin, entries...)
		if got := look(t, erin, who); !slices.Equal(got, want) {
			t.Fatalf("with seed %d Erin sees\n%s\nwant\n%s", seed, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// What someone did with a role stays once they lose it. Nothing counts that their app writes after
// that, whatever date it has.
func TestRoleTaken(t *testing.T) {
	alice := newStore(t, "Alice", "")
	owner := alice.Me()
	bob, dave := newStore(t, "Bob", owner), newStore(t, "Dave", owner)
	b, d := bob.Me(), dave.Me()
	who, all := map[string]string{owner: "Alice", b: "Bob", d: "Dave"}, []*Store{alice, bob, dave}
	does := func(s *Store, e Entry) string {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		id := add(t, s, e).ID(server)
		hear(t, s, all...)
		return id
	}
	forges := func(s *Store, at time.Time, entries ...Entry) { // with an app that was changed
		t.Helper()
		var ids []string
		for i, e := range append(entries, Entry{Kind: KindKeep, Type: keepRoles}) {
			if e.Kind == KindKeep {
				e.Keep = ids // all of that
			}
			signed := signedAt(t, s.id, at.Add(time.Duration(i)*time.Millisecond), e)
			ids = append(ids, signed.ID(server))
			for _, s := range all {
				receive(t, s, signed)
			}
		}
	}
	does(alice, Entry{Kind: KindServer, Name: "The Lab"})
	does(alice, textChannel("general"))
	hers, his := does(alice, text("Alice", "hello")), does(dave, text("Dave", "spam"))
	reply := text("Dave", "see")
	reply.Target = his
	does(dave, reply)
	does(dave, Entry{Kind: KindDelete, Target: does(dave, text("Dave", "oops"))})
	early := time.Now()
	time.Sleep(20 * time.Millisecond)

	// Without a role nothing of it counts.
	boss := Roles{List: []Role{{ID: "admin", Name: "Boss"}}, Has: map[string][]string{b: {"admin"}}}
	forges(bob, early, Entry{Kind: KindServer, Name: "Bob's"}, Entry{Kind: KindDelete, Target: his}, textChannel("bobs"),
		Entry{Kind: KindPart, Type: PartRoles, Roles: &boss})
	const admin = "Admin can [page channels delete]"
	same(t, who, all, "The Lab: ", "# general []", admin, "Alice: hello", "Dave: spam", `Dave: see (to Dave: "spam")`)

	// With one it does, also what was there before.
	give(t, alice, b, "admin")
	hear(t, alice, all...)
	does(bob, Entry{Kind: KindPart, Type: PartAbout, Text: "fun"})
	same(t, who, all, "Bob's: fun", "# general []", "# bobs []", admin, "Bob has [admin]", "Alice: hello", `Dave: see (to Dave: "")`)

	// Once Alice takes it, that stays, and nothing is added.
	give(t, alice, b)
	hear(t, alice, all...)
	lost := []string{"Bob's: fun", "# general []", "# bobs []", admin, "Bob has []", "Alice: hello", `Dave: see (to Dave: "")`}
	same(t, who, all, lost...)
	for _, at := range []time.Time{early, time.Now(), time.Now().Add(time.Hour)} {
		forges(bob, at, Entry{Kind: KindServer, Name: "Hacked"}, Entry{Kind: KindDelete, Target: hers}, textChannel("more"), writable("general", "admin"),
			Entry{Kind: KindChannel, Channel: "general", Name: "general", Type: "text", Off: true}, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"bobs"}},
			Entry{Kind: KindPart, Type: PartRoles, Roles: &boss})
	}
	same(t, who, all, lost...)

	// Alice can change what he did.
	does(alice, Entry{Kind: KindServer, Name: "The Lab"})
	does(alice, Entry{Kind: KindChannel, Channel: "bobs", Name: "bobs", Type: "text", Off: true})

	// It's the same when a role can do less, and when it's gone.
	crew := func(can ...string) func(*Roles) {
		return func(r *Roles) { r.List = []Role{Admin, {ID: "crew", Name: "Crew", Can: can}} }
	}
	roles(t, alice, crew(CanChannels, CanPage))
	give(t, alice, d, "crew")
	hear(t, alice, all...)
	does(dave, textChannel("daves"))
	roles(t, alice, crew(CanPage))
	hear(t, alice, all...)
	nope := textChannel("nope")
	nope.Target = his // which he could delete
	forges(dave, time.Now(), nope)
	does(dave, Entry{Kind: KindPart, Type: PartAbout, Text: "Dave was here"})
	roles(t, alice, func(r *Roles) { *r = Roles{List: []Role{Admin}} })
	hear(t, alice, all...)
	forges(dave, time.Now(), Entry{Kind: KindPart, Type: PartAbout, Text: "nope"})
	same(t, who, all, "The Lab: Dave was here", "# general []", "# daves []", admin, "Alice: hello", `Dave: see (to Dave: "")`)
}

// Two devices of the owner change roles before they hear of each other. The later one counts, and what
// either of them saw of an admin stays.
func TestRolesOnTwoDevices(t *testing.T) {
	alice := newStore(t, "Alice", "")
	laptop := newStore(t, "Alice", alice.Me())
	link(t, alice, laptop)
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	who, all := map[string]string{alice.Me(): "Alice", bob.Me(): "Bob", dave.Me(): "Dave"}, []*Store{alice, laptop, bob, dave}
	r := rand.New(rand.NewPCG(5, 6))
	add(t, alice, textChannel("general"))
	give(t, alice, bob.Me(), "admin")
	show(t, alice)
	show(t, laptop)
	talk(t, r, all...)
	receive(t, alice, add(t, bob, textChannel("one"))) // and the laptop sees another one
	receive(t, laptop, add(t, bob, textChannel("two")))
	roles(t, alice, func(r *Roles) { r.Has = nil })
	time.Sleep(3 * time.Millisecond)
	roles(t, laptop, func(r *Roles) { r.Has = map[string][]string{dave.Me(): {"admin"}} })
	receive(t, dave, add(t, bob, textChannel("three"))) // which neither saw
	talk(t, r, all...)
	same(t, who, all, "Test: ", "# general []", "# one []", "# two []", "Admin can [page channels delete]", "Dave has [admin]")
}

// Who can write in a channel goes by the rights that people have now. What is there when someone
// limits that stays.
func TestWhoCanWrite(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	who, all := map[string]string{alice.Me(): "Alice", bob.Me(): "Bob", dave.Me(): "Dave"}, []*Store{alice, bob, dave}
	does := func(s *Store, e Entry) {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		add(t, s, e)
		hear(t, s, all...)
	}
	gives := func(s *Store, ids ...string) {
		t.Helper()
		give(t, alice, s.Me(), ids...)
		hear(t, alice, all...)
	}
	cant := func(s *Store) { // by itself, and with a changed app
		t.Helper()
		if _, err := s.Append(server, text(who[s.Me()], "no")); err == nil {
			t.Errorf("%s can write", who[s.Me()])
		}
		forged := must(s.Roles(server))(t)
		forged.Has[s.Me()] = []string{"admin", "crew"}
		for i, e := range []Entry{{Kind: KindPart, Type: PartRoles, Roles: &forged}, text(who[s.Me()], "no")} {
			signed := signedAt(t, s.id, time.Now().Add(time.Duration(i)*time.Millisecond), e)
			for _, s := range all {
				receive(t, s, signed)
			}
		}
	}
	texts := func(want ...string) {
		t.Helper()
		var got []string
		for _, line := range look(t, dave, who) {
			if name, text, _ := strings.Cut(line, ": "); text != "" && name != "Test" {
				got = append(got, name+" "+text)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("there is %q, want %q", got, want)
		}
		same(t, who, all, look(t, dave, who)...)
		if c := must(alice.Channels(server))(t); c[0].Unread != len(want)-1-slices.Index(want, "Alice 3") { // those after hers
			t.Errorf("%d of %q are unread", c[0].Unread, want)
		}
		if found := must(alice.Search(server, "no", 10))(t); len(found) != strings.Count(strings.Join(want, "|"), " no") {
			t.Errorf("she finds %+v", found)
		}
	}
	does(alice, textChannel("general"))
	roles(t, alice, func(r *Roles) { r.List = append(r.List, Role{ID: "crew", Name: "Crew"}) })
	hear(t, alice, all...)
	does(dave, text("Dave", "1"))
	does(alice, writable("general", "crew"))
	cant(dave)
	gives(bob, "crew")
	does(bob, text("Bob", "2"))
	does(alice, text("Alice", "3"))
	texts("Dave 1", "Bob 2", "Alice 3")

	// Bob's stay once he can't write any more, and none are added.
	gives(bob)
	cant(bob)
	texts("Dave 1", "Bob 2", "Alice 3")

	// Someone else may write. What he said before that shows up as well, as he could say it again.
	gives(dave, "admin")
	does(alice, writable("general", "crew", "admin"))
	does(dave, text("Dave", "4"))
	texts("Dave 1", "Dave no", "Bob 2", "Alice 3", "Dave 4")

	// An admin changes who can. That stays without the role, as everything else.
	does(dave, writable("general"))
	cant(dave)
	gives(dave)
	texts("Dave 1", "Dave no", "Bob 2", "Alice 3", "Dave 4")

	// Now he can't list what he writes any more, not even if his list is on one of hers.
	no := signedAt(t, dave.id, time.Now(), text("Dave", "no"))
	list := signedAt(t, dave.id, time.Now(), Entry{Kind: KindKeep, Type: keepChannel + "general", Keep: []string{no.ID(server)}})
	for _, s := range all {
		receive(t, s, no, list)
	}
	does(alice, Entry{Kind: KindKeep, Type: keepRoles, Keep: []string{list.ID(server)}})
	texts("Dave 1", "Dave no", "Bob 2", "Alice 3", "Dave 4")
	does(alice, textChannel("general"))
	does(dave, text("Dave", "5"))
	texts("Dave 1", "Dave no", "Bob 2", "Alice 3", "Bob no", "Dave 4", "Dave no", "Dave no", "Dave 5")
}

// Dave may change channels. With an old date his app says who can write in one, and doesn't list what is there.
// That hides Bob's message, and Bob can't list it himself. But it's only until someone opens the channel again.
func TestOldRule(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	who, all := map[string]string{alice.Me(): "Alice", bob.Me(): "Bob", dave.Me(): "Dave"}, []*Store{alice, bob, dave}
	add(t, alice, textChannel("general"))
	give(t, alice, dave.Me(), "admin")
	early := time.Now()
	time.Sleep(3 * time.Millisecond)
	hello := add(t, bob, text("Bob", "hello"))
	hear(t, alice, all...)
	hear(t, bob, all...)
	limits := signedAt(t, dave.id, early.Add(time.Millisecond), writable("general", "admin"))
	lists := signedAt(t, bob.id, time.Now(), Entry{Kind: KindKeep, Type: keepChannel + "general", Keep: []string{hello.ID(server)}})
	for _, s := range all {
		receive(t, s, limits, lists)
	}
	const admin, has = "Admin can [page channels delete]", "Dave has [admin]"
	same(t, who, all, "Test: ", "# general [admin]", admin, has)
	give(t, alice, dave.Me())
	add(t, alice, textChannel("general"))
	add(t, alice, writable("general"))
	hear(t, alice, all...)
	same(t, who, all, "Test: ", "# general []", admin, "Dave has []", "Bob: hello")
}

// An app doesn't write what wouldn't count, such as when someone just lost a role.
func TestRefused(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.Me())
	add(t, alice, writable("news", "admin"))
	add(t, alice, textChannel("general"))
	roles(t, alice, func(r *Roles) {
		*r = Roles{List: []Role{Admin, {ID: "odd", Name: "Odd", Can: []string{onlyOwner, "fly"}}}, Has: map[string][]string{bob.Me(): {"odd"}}}
	})
	hello := add(t, alice, text("Alice", "hello")).ID(server)
	hear(t, alice, bob)
	news := text("Bob", "hi")
	news.Channel = "news"
	before := len(everything(t, bob))
	for what, e := range map[string]Entry{
		"writes there": news, "renames it": {Kind: KindServer, Name: "Bob's"}, "adds a channel": textChannel("bobs"),
		"deletes hers": {Kind: KindDelete, Target: hello}, "describes it": {Kind: KindPart, Type: PartAbout, Text: "Bob's"},
		"gives himself a role": {Kind: KindPart, Type: PartRoles, Roles: &Roles{List: []Role{Admin}, Has: map[string][]string{bob.Me(): {"admin"}}}},
	} {
		if _, err := bob.Append(server, e); err == nil {
			t.Errorf("Bob %s", what)
		}
		if _, fresh, err := alice.Receive(server, signedAt(t, bob.id, time.Now().Add(time.Hour), e)); fresh || err != nil {
			t.Errorf("Alice hears that Bob %s: %v", what, err)
		}
	}
	give(t, alice, bob.Me(), "odd")
	if can := must(alice.Roles(server))(t).Can(bob.Me()); !slices.Equal(can, []string{onlyOwner, "fly"}) {
		t.Errorf("Bob can %q", can)
	}
	if n := len(everything(t, bob)) - before; n != 0 {
		t.Errorf("%d entries are left of that", n)
	}
	his := add(t, bob, text("Bob", "hi")).ID(server)
	for _, e := range []Entry{{Kind: KindPart, Type: PartPin + hello}, {Kind: KindReact, Target: hello, Emote: "KEKW"}, {Kind: KindDelete, Target: his}} {
		add(t, bob, e)
	}
	if m := page(t, bob); len(m) != 1 || m[0].ID != hello {
		t.Errorf("Bob sees %+v", m)
	}
}

// Clocks are never quite right. Whoever just got a role can write, also if the owner's is an hour
// ahead of theirs. And what people say to each other then stays in order.
func TestSlowClock(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	all := []*Store{alice, bob, dave}
	crew := Roles{List: []Role{{ID: "crew", Name: "Crew"}}, Has: map[string][]string{bob.Me(): {"crew"}, dave.Me(): {"crew"}}}
	for i, e := range []Entry{writable("general", "crew"), {Kind: KindPart, Type: PartRoles, Roles: &crew}} {
		signed := signedAt(t, alice.id, time.Now().Add(time.Duration(2*i-1)*time.Hour), e)
		for _, s := range all {
			receive(t, s, signed)
		}
	}
	var want []string
	for i, s := range []*Store{bob, bob, bob, dave, bob, dave, dave, bob} {
		want = append(want, fmt.Sprint(i))
		add(t, s, text("", want[i]))
		hear(t, s, all...)
	}
	for _, s := range all {
		var got []string
		for _, m := range page(t, s) {
			got = append(got, m.Text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("there is %q, want %q", got, want)
		}
	}
}

// The owner's clock is behind, or someone else's is ahead. What they wrote before they lost the
// right to stays.
func TestOwnersClockIsBehind(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	soon := time.Now().Add(10 * time.Minute)
	says := func(s *Store, after time.Duration, words string) {
		t.Helper()
		receive(t, alice, signedAt(t, s.id, soon.Add(after), text("", words)))
		time.Sleep(2 * time.Millisecond) // or her next change is of the same moment as her last one
	}
	add(t, alice, textChannel("general"))
	give(t, alice, bob.Me(), "admin")
	says(dave, 0, "before")
	add(t, alice, writable("general", "admin"))
	says(dave, time.Minute, "no")
	says(bob, time.Minute, "yes")
	give(t, alice, bob.Me())
	says(bob, 2*time.Minute, "no")
	var got []string
	for _, m := range page(t, alice) {
		got = append(got, m.Text)
	}
	if want := []string{"before", "yes"}; !slices.Equal(got, want) {
		t.Errorf("Alice sees %q, want %q", got, want)
	}
}

// Bob's message has a date from tomorrow, but doesn't stay below all others until then. Everyone else still
// writes today, whatever Alice changes.
func TestMessageFromTomorrow(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, dave := newStore(t, "Bob", alice.Me()), newStore(t, "Dave", alice.Me())
	for _, e := range []Entry{textChannel("general"), textChannel("other"), writable("news", "admin")} {
		add(t, alice, e)
	}
	his := signedAt(t, bob.id, time.Now().Add(23*time.Hour), text("Bob", "first"))
	receive(t, alice, his)
	now := func(s *Store, e Entry) bool {
		t.Helper()
		return must(parse(add(t, s, e)))(t).SentAt < time.Now().Add(time.Minute).UnixMilli()
	}
	today := func(want ...string) {
		t.Helper()
		for _, s := range []*Store{alice, dave} {
			hear(t, alice, s)
			var got []string
			for _, channel := range []string{"general", "news", "other"} {
				e := text("", "hello")
				e.Channel = channel
				if now(s, e) {
					got = append(got, channel)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("someone writes today in %q, want %q", got, want)
			}
		}
	}
	for _, e := range []Entry{{Kind: KindServer, Name: "Den"}, {Kind: KindChannel, Channel: "general", Name: "lobby", Type: "text"},
		{Kind: KindPart, Type: PartPin + his.ID(server)}, {Kind: KindPart, Type: PartOrder, Order: []string{"other"}}} {
		if !now(alice, e) {
			t.Errorf("Alice changes this tomorrow: %+v", e)
		}
	}
	give(t, alice, dave.Me(), "admin")
	today("general", "news", "other")
	add(t, alice, writable("general", "admin"))
	today("general", "news", "other")
	give(t, alice, dave.Me(), "admin", "crew")
	today("general", "news", "other")
	if m := page(t, dave); len(m) != 7 || m[6].Text == "first" {
		t.Errorf("Dave sees %+v", m)
	}
}

// Bob is an admin whose clock is ahead. What he changed can be changed back.
func TestAdminsClockIsAhead(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob, carol := newStore(t, "Bob", alice.Me()), newStore(t, "Carol", alice.Me())
	add(t, alice, textChannel("general"))
	add(t, alice, textChannel("dev"))
	give(t, alice, bob.Me(), "admin")
	give(t, alice, carol.Me(), "admin")
	soon := time.Now().Add(10 * time.Minute)
	receive(t, alice,
		signedAt(t, bob.id, soon, Entry{Kind: KindChannel, Channel: "general", Name: "bobs", Type: "text"}),
		signedAt(t, bob.id, soon, Entry{Kind: KindServer, Name: "Bob's"}),
		signedAt(t, bob.id, soon, Entry{Kind: KindPart, Type: PartAbout, Text: "about Bob"}),
		signedAt(t, bob.id, soon, Entry{Kind: KindPart, Type: PartOrder, Order: []string{"dev", "general"}}))
	hear(t, alice, carol)
	for _, s := range []*Store{alice, carol} {
		for _, e := range []Entry{{Kind: KindServer, Name: "Ours"}, {Kind: KindPart, Type: PartAbout, Text: "about us"},
			{Kind: KindPart, Type: PartOrder, Order: []string{"general", "dev"}}, textChannel("general")} {
			add(t, s, e)
		}
		if got, want := look(t, s, nil)[:3], []string{"Ours: about us", "# general []", "# dev []"}; !slices.Equal(got, want) {
			t.Errorf("there is %q, want %q", got, want)
		}
	}
}

// What someone else deleted goes like what its author deleted: at once for the page and its files,
// and a month later for good.
func TestDeletedByOthers(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.Me())
	f := *gifFile("cat.gif", 1000)
	his := signedAt(t, bob.id, time.Now(), Entry{Kind: KindText, Channel: "general", Name: "Bob", Text: "look", Files: []File{f}})
	receive(t, alice, add(t, alice, textChannel("general")), his)
	receive(t, alice, signedAt(t, bob.id, time.Now(), Entry{Kind: KindEdit, Target: his.ID(server), Text: "look at him"}))
	gone := func(s *Store) bool { // for the page as for its files
		t.Helper()
		gone, deleted := len(page(t, s)) == 0, must(s.Deleted(server))(t)
		if slices.Contains(deleted, his.ID(server)) != gone || must(s.InUse(server, f))(t) == gone {
			t.Errorf("sees %+v, but deleted are %q", page(t, s), deleted)
		}
		return gone
	}
	receive(t, alice, signedAt(t, newStore(t, "Dave", alice.Me()).id, time.Now(), Entry{Kind: KindDelete, Target: his.ID(server)}))
	if gone(alice) {
		t.Fatal("Dave needs no role for it")
	}
	add(t, alice, Entry{Kind: KindDelete, Target: his.ID(server)})
	hear(t, alice, bob)
	for _, s := range []*Store{alice, bob} {
		if !gone(s) {
			t.Error("it's still there")
		}
		if err := errors.Join(s.Sweep(time.Now()), s.Sweep(time.Now().Add(31*24*time.Hour))); err != nil {
			t.Fatal(err)
		}
		if n := says(t, s, "look"); n > 0 {
			t.Errorf("%d places still say it", n)
		}
	}
	erin := newStore(t, "Erin", alice.Me()) // who gets what is left of it before she hears that it was deleted
	entries := everything(t, bob)
	slices.SortFunc(entries, func(a, b Signed) int { return strings.Compare(string(b.Body), string(a.Body)) })
	for range 2 {
		for _, e := range entries {
			_, _, _ = erin.Receive(server, e)
		}
	}
	if got := page(t, erin); len(got) > 0 || len(everything(t, erin)) != len(entries) {
		t.Errorf("Erin sees %+v, and has %d entries of %d", got, len(everything(t, erin)), len(entries))
	}
}

// quick checks that something takes about as long after a change as before it. A computer can be busy
// with other things, so one of a few tries is enough.
func quick(t *testing.T, run, change func()) {
	t.Helper()
	took := func() time.Duration {
		start, times := time.Now(), 0
		for times == 0 || time.Since(start) < 20*time.Millisecond { // the clock of Windows is coarse
			run()
			times++
		}
		return time.Since(start) / time.Duration(times)
	}
	before := min(took(), took(), took())
	change()
	var after time.Duration
	for range 10 {
		if after = took(); after < 4*before {
			return
		}
	}
	t.Errorf("it took %v, and then %v", before, after)
}

// However much is said about a channel that doesn't count, its messages are as quick to read.
func TestManyParts(t *testing.T) {
	alice := newStore(t, "Alice", "")
	dave := newStore(t, "Dave", alice.Me())
	add(t, alice, textChannel("general"))
	between := time.Now().Add(2 * time.Millisecond)
	time.Sleep(4 * time.Millisecond)
	for range 50 {
		add(t, alice, text("Alice", "hello"))
	}
	quick(t, func() { page(t, alice) }, func() {
		for i := range 400 {
			receive(t, alice, signedAt(t, dave.id, between, Entry{Kind: KindChannel, Channel: "general", Name: strconv.Itoa(i), Type: "text"}))
		}
	})
}

// However much the owner's app named, the tables are made again as quickly.
func TestManyKept(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.Me())
	kept := Entry{Kind: KindKeep, Type: keepRoles}
	for i := range maxKeep {
		kept.Keep = append(kept.Keep, strconv.Itoa(i))
	}
	for i := range 100 {
		receive(t, alice, signedAt(t, bob.id, time.Now(), Entry{Kind: KindDelete, Target: strconv.Itoa(i)}))
	}
	quick(t, func() {
		if err := alice.tx(func(tx *sql.Tx) error { return alice.replay(tx, server, `TRUE`) }); err != nil {
			t.Fatal(err)
		}
	}, func() { add(t, alice, kept) })
}

func TestRoleValidation(t *testing.T) {
	alice := newStore(t, "Alice", "")
	long := strings.Repeat("x", 65)
	many := make([]Role, MaxRoles+1)
	for i := range many {
		many[i] = Role{ID: strconv.Itoa(i), Name: "Crew"}
	}
	for name, r := range map[string]*Roles{
		"none":             nil,
		"too many":         {List: many},
		"one twice":        {List: []Role{Admin, Admin}},
		"no id":            {List: []Role{{Name: "Crew"}}},
		"no name":          {List: []Role{{ID: "crew"}}},
		"long name":        {List: []Role{{ID: "crew", Name: strings.Repeat("x", MaxName+1)}}},
		"long colour":      {List: []Role{{ID: "crew", Name: "Crew", Colour: long}}},
		"long word":        {List: []Role{{ID: "crew", Name: "Crew", Can: []string{long}}}},
		"not a person":     {List: []Role{Admin}, Has: map[string][]string{`x"y`: {"admin"}}},
		"too many for one": {List: []Role{Admin}, Has: map[string][]string{alice.Me(): slices.Repeat([]string{"admin"}, MaxRoles+1)}},
	} {
		if _, err := alice.Append(server, Entry{Kind: KindPart, Type: PartRoles, Roles: r}); err == nil {
			t.Error("accepted: " + name)
		}
	}
	for name, e := range map[string]Entry{
		"too much to keep": {Kind: KindKeep, Type: keepRoles, Keep: slices.Repeat([]string{"x"}, maxKeep+1)},
		"too many writers": writable("general", slices.Repeat([]string{"x"}, MaxRoles+1)...),
	} {
		if _, err := alice.Append(server, e); err == nil {
			t.Error("accepted: " + name)
		}
	}
	if _, _, err := alice.Receive(server, signedAt(t, alice.id, time.Now(), Entry{Kind: KindKeep, Type: keepRoles, Text: "x"})); err == nil {
		t.Error("accepted: a list with content, which can be dropped")
	}
	// What a later version adds stays when the owner changes something else.
	mods := Role{ID: "mods", Name: "Mods", Colour: "mauve", Can: []string{"fly"}}
	roles(t, alice, func(r *Roles) { r.List = append(r.List, mods) })
	give(t, alice, alice.Me(), "mods")
	if r := must(alice.Roles(server))(t); r.List[1].Colour != "mauve" || !slices.Equal(r.Can(alice.Me()), []string{"fly"}) {
		t.Errorf("%+v", r)
	}
	roles(t, alice, func(r *Roles) { r.List = many[:MaxRoles] })
}
