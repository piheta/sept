package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// tired has an app that already spent all its time for someone in a server, "" being the owner, and rests for that long.
func (a *testApp) tired(server, who string, rest time.Duration) {
	a.locked(func() { a.servers[server].spent[who], a.rest = ample, time.Now().Add(rest) })
}

func (a *testApp) gets(server string, entries ...store.Signed) {
	a.locked(func() { a.accept(a.servers[server], entries, true) })
}

// adds is an entry in which a device adds another to the list of a person who has no words.
func (a *testApp) adds(server string, list *identity.List, b *testApp) store.Signed {
	link := a.id.Change(*list, identity.Link{At: time.Now().UnixMilli(), Add: b.id.Key(), Yes: b.id.Join(list.Person)})
	list.Links = append(list.Links, link)
	return a.shows(server, *list)
}

func (a *testApp) shows(server string, list identity.List) store.Signed {
	return a.dated(server, time.Now(), store.Entry{Kind: store.KindProfile, Type: store.PartDevice, Name: "Mallory", Devices: &list})
}

// Alice's app was busy with Mallory's devices for long. What Mallory says about them, and what she writes, has to wait
// from then on, and she gets no answers. Nobody else has to wait, and nothing is lost.
func TestWaitingForATurn(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, mallory, phone := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory"), newDevice(t)
	server := den(t, n, alice, bob, mallory)
	text := func(a *testApp, text string) store.Signed {
		return a.dated(server, time.Now(), store.Entry{Kind: store.KindText, Channel: a.general(server), Name: "Mallory", Text: text})
	}
	who := mallory.id.Key()
	person := func(device string) (person string) {
		alice.locked(func() {
			s := alice.servers[server]
			s.present["phone"] = phone.id.Key()
			for session, key := range s.present {
				if key == device {
					person = alice.person(s, session)
				}
			}
		})
		return person
	}
	general := mallory.general(server)
	hello := phone.dated(server, time.Now(), store.Entry{Kind: store.KindText, Channel: general, Name: "Mallory", Text: "from the phone"})

	alice.tired(server, who, time.Hour)
	list := identity.List{Person: who}
	news := mallory.adds(server, &list, phone)
	mine := phone.shows(server, list)
	alice.gets(server, news)
	alice.gets(server, mine, hello)
	alice.gets(server, text(mallory, "from Mallory"))
	bob.say(server, "from Bob")
	eventually(t, "Alice reads what Bob wrote", func() bool { return slices.Contains(alice.texts(server), "from Bob") })
	if got := alice.texts(server); len(got) != 1 {
		t.Errorf("before her turn, Alice reads %q", got)
	}
	if person(who) != "" || person(phone.id.Key()) != "" || person(bob.id.Key()) == "" {
		t.Errorf("Mallory's desk is %q for her, her phone %q and Bob %q", person(who), person(phone.id.Key()), person(bob.id.Key()))
	}
	alice.locked(func() {
		s := alice.servers[server]
		if s.whole() || s.ready(false) == nil {
			t.Error("she says that she has everything")
		}
		if left, err := alice.lacking(s, []string{hello.ID(server), "another"}); err != nil || len(left) != 1 {
			t.Errorf("she would ask for %q (%v)", left, err)
		}
		if at := must(alice.store.Server(server))(t).Cursor; at >= s.Cursor {
			t.Error("after a restart, she wouldn't get it again")
		}
		alice.takeTurn(s)
	})
	if got := alice.texts(server); len(got) != 3 {
		t.Errorf("after her turn, Alice reads %q", got)
	}
	if got := person(phone.id.Key()); got != who {
		t.Errorf("the phone is %q", got)
	}
	alice.locked(func() {
		if s := alice.servers[server]; !s.whole() || must(alice.store.Server(server))(t).Cursor != s.Cursor {
			t.Error("something still waits")
		}
	})
}

// Mallory removes a device and adds the next, on and on, and there is hardly any time for her. Alice ends up with the
// same as Bob, who has more.
func TestManyTurns(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	alice.tired(server, mallory.id.Key(), 0)
	general := mallory.general(server)
	list := identity.List{Person: mallory.id.Key()}
	var devices []*testApp
	for i := range 15 {
		device := newDevice(t)
		devices = append(devices, device)
		all := []store.Signed{
			device.dated(server, time.Now(), store.Entry{Kind: store.KindText, Channel: general, Name: "Mallory", Text: fmt.Sprint("before ", i)}),
			mallory.adds(server, &list, device),
		}
		if i%2 == 0 {
			list.Links = append(list.Links, mallory.id.Change(list, identity.Link{At: time.Now().UnixMilli(), Remove: device.id.Key()}))
			all = append(all, mallory.shows(server, list))
		}
		for _, e := range all {
			alice.gets(server, e)
			bob.gets(server, e)
		}
	}
	eventually(t, "nothing waits", func() (ok bool) {
		alice.locked(func() { ok = alice.next() == nil && !alice.turning })
		return ok
	})
	for i, device := range devices {
		key := device.id.Key()
		if a, b := must(alice.store.Person(server, key))(t), must(bob.store.Person(server, key))(t); a != b || (a == "") != (i%2 == 0) {
			t.Errorf("device %d is %q for Alice and %q for Bob", i, a, b)
		}
	}
	eventually(t, "they have the same", func() bool { return level(server, alice, bob) })
}

// Alice removes Carol while Bob's app has no time for that. But once he writes something, it knows, and Carol can't
// read it. In a call, it knows at once.
func TestWritingBeforeATurn(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
	server := den(t, n, alice, bob, carol, dave)
	eventually(t, "all have the same", func() bool { return level(server, alice, bob) && level(server, alice, dave) })
	her, key := carol.lurk(n, alice.inviteTo(server)), carol.id.Key()
	carol.shutdown()
	for _, a := range []*testApp{bob, dave} {
		a.tired(server, "", time.Hour)
	}
	dave.locked(func() { dave.call = server })
	eventually(t, "Alice can remove her", func() bool { return alice.ready(server) })
	must(0, alice.NewKey(server, []string{key}))(t)
	eventually(t, "Dave has the new key", func() bool { return dave.keyOf(server).N == 1 })
	waits := func() (yes bool) {
		bob.locked(func() { yes = bob.servers[server].holds() })
		return yes
	}
	eventually(t, "Bob's app waits", waits)
	if bob.keyOf(server).N != 0 {
		t.Error("it uses the new key")
	}
	bob.say(server, "without Carol")
	if waits() || bob.keyOf(server).N != 1 {
		t.Errorf("he wrote with key %d", bob.keyOf(server).N)
	}
	eventually(t, "Alice reads it", func() bool { return slices.Contains(alice.texts(server), "without Carol") })
	if got := her.texts(); len(got) > 0 {
		t.Errorf("Carol reads %q", got)
	}
}

// Bob quits while something waits, and gets it again.
func TestQuittingBeforeATurn(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := den(t, n, alice, bob)
	bob.tired(server, "", time.Hour)
	alice.newKey(server)
	alice.say(server, "hello")
	eventually(t, "Bob's app waits", func() (yes bool) {
		bob.locked(func() { yes = bob.servers[server].holds() })
		return yes
	})
	eventually(t, "Alice left word", func() bool { return alice.sent(server) && alice.informed() })
	alice.shutdown()
	bob.shutdown()
	bob.start()
	eventually(t, "Bob reads it", func() bool { return bob.keyOf(server).N == 1 && slices.Contains(bob.texts(server), "hello") })
}

// Something of Mallory's always waits. Alice still finds out that she has everything, and a device that Carol removed
// doesn't get her new key.
func TestTurnsPutNothingOff(t *testing.T) {
	quickly(t)
	renewWithin = 100 * time.Hour // as we do that here
	n := startNode(t, "")
	alice, carol, mallory := startApp(t, "Alice"), startApp(t, "Carol"), startApp(t, "Mallory")
	id := den(t, n, alice, carol, mallory)
	phone := newDevice(t)
	carol.linksTo(phone, n)
	whose := func() string { return must(alice.store.Person(id, phone.id.Key()))(t) }
	eventually(t, "Alice knows the phone", func() bool { return whose() == carol.id.Key() })
	must(0, carol.RemoveDevices([]string{phone.id.Key()}))(t)
	eventually(t, "Alice knows that it's gone", func() bool { return whose() == "" })
	list := identity.List{Person: mallory.id.Key()}
	waits := func() *server {
		alice.tired(id, list.Person, time.Hour)
		alice.gets(id, mallory.adds(id, &list, newDevice(t)))
		s := alice.servers[id]
		if len(s.turns) == 0 {
			t.Fatal("nothing waits")
		}
		return s
	}
	s := waits()
	alice.locked(func() { alice.renew() })
	if got := alice.keyOf(id).N; got != 1 {
		t.Errorf("Alice uses key %d", got)
	}
	eventually(t, "Carol has the new key", func() bool { return carol.keyOf(id).N == 1 && alice.state(id).Online })
	s = waits()
	alice.locked(func() {
		alice.missed(s)
		if alice.whole(s); !s.whole() {
			t.Error("she can't tell that she has everything")
		}
	})
}

// Something of Mallory's waits in Bob's app when Alice removes her. That is from the room that he leaves then, so he
// still lacks nothing. Otherwise anyone could put off every list of what stays, and what they sign later would count.
func TestNewKeyWhileSomethingWaits(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	id, who := den(t, n, alice, bob, mallory), mallory.id.Key()
	eventually(t, "all have the same", func() bool { return level(id, alice, bob) && level(id, alice, mallory) })
	is := func(what func(s *server) bool) (yes bool) {
		bob.locked(func() { yes = what(bob.servers[id]) })
		return yes
	}
	bob.locked(func() { bob.whole(bob.servers[id]) }) // he has been here for long
	searchFor = 7 * 24 * time.Hour
	bob.tired(id, who, time.Hour)
	list := identity.List{Person: who}
	bob.gets(id, mallory.adds(id, &list, newDevice(t)))
	if !is(func(s *server) bool { return s.holds(who) }) {
		t.Fatal("nothing waits")
	}
	eventually(t, "Alice can remove her", func() bool { return alice.ready(id) })
	must(0, alice.NewKey(id, []string{who}))(t)
	eventually(t, "Bob has the new key", func() bool { return bob.keyOf(id).N == 1 && bob.state(id).Online })
	if !is((*server).whole) {
		t.Error("he thinks that he lacks something")
	}
}

// Alice doesn't know whether she has everything. With each of Mallory's entries comes word of all there is, which
// anyone can leave. Once that has used up its time, it takes no turns. But when Alice has read everything, she goes by
// the word that is right.
func TestWordTakesNoTurns(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	id, who := den(t, n, alice, bob, mallory), mallory.id.Key()
	eventually(t, "all have the same", func() bool { return level(id, alice, bob) && level(id, alice, mallory) })
	s := alice.servers[id]
	alice.locked(func() {
		alice.whole(s) // she has been here for long
		alice.setUnsure(s, time.Now().UnixMilli())
		s.caughtUp = false // and reads what the node kept
	})
	alice.tired(id, who, time.Hour)
	alice.tired(id, aWord, time.Hour)
	word := func(digest []byte) {
		alice.locked(func() { alice.vouched(s, digest) })
	}
	list := identity.List{Person: who}
	for range 5 {
		e := mallory.adds(id, &list, newDevice(t))
		alice.gets(id, e)
		bob.gets(id, e)
		word(make([]byte, store.DigestSize))
	}
	bob.locked(func() { must(0, bob.hurry(bob.servers[id]))(t) })
	word(must(bob.store.Digest(id))(t))
	word(make([]byte, store.DigestSize))
	alice.locked(func() {
		if len(s.turns) != 1 || len(s.turns[0].came) != 5 || s.Unsure == 0 {
			t.Fatalf("%d turns wait, and she is unsure since %d", len(s.turns), s.Unsure)
		}
		if alice.backlog(s, proto.Backlog{Done: true, N: s.Cursor}); !s.whole() {
			t.Error("she can't tell that she has everything")
		}
	})
}

// Word of what there was says nothing about what the node lost after that.
func TestWordFromBefore(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	id := den(t, n, alice, bob)
	eventually(t, "both have the same", func() bool { return level(id, alice, bob) })
	alice.tired(id, aWord, time.Hour)
	alice.locked(func() {
		s := alice.servers[id]
		alice.whole(s)
		alice.setUnsure(s, time.Now().UnixMilli())
		s.caughtUp = false
		alice.vouched(s, must(alice.store.Digest(id))(t))
		alice.missed(s)
		if alice.backlog(s, proto.Backlog{Done: true, N: s.Cursor}); s.Unsure == 0 {
			t.Error("she thinks that she has everything")
		}
	})
}
