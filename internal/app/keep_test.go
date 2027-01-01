package app

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// forgets has a node lose what waits there, as after a month. That's all of it, or what is in one room.
func (n *testNode) forgets(room string) {
	n.t.Helper()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(n.t)
	defer db.Close()
	must(db.Exec(`DELETE FROM payloads WHERE ? IN ('', room)`, room))(n.t)
}

// lists tells whether someone's app has a list of all that stays of a device or a person.
func (a *testApp) lists(server, what string) (yes bool) {
	a.t.Helper()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(a.dir, "sept-2.db")+"?mode=ro&_pragma=busy_timeout(10000)"))(a.t)
	defer db.Close()
	must(0, db.QueryRow(`SELECT EXISTS (SELECT 1 FROM keeps WHERE server = ? AND id = ?)`, server, what).Scan(&yes))(a.t)
	return yes
}

// Alice's desk is stolen, and she removes it on her phone. Then she removes Bob. Everyone keeps what the two
// wrote. But nobody takes what they sign later with an old date, also if someone in the server passes it on.
func TestOldDates(t *testing.T) {
	quickly(t)
	for _, away := range []bool{false, true} { // whether her phone reaches the server's node when she does that
		n, home := startNode(t, ""), startNode(t, "")
		desk, phone, bob, carol, dave := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
		server, notes := den(t, n, desk, bob, carol, dave), invite.Chat(desk.store.Me(), desk.store.Me())
		must(0, desk.store.SetNodes(store.Nodes{}))(t) // so that her notes go to the other one
		desk.linksTo(phone, home)
		eventually(t, "all are there", func() bool { return same(server, desk, phone, bob, carol, dave) && phone.isOn(notes, home) })
		early := time.Now()
		desk.say(server, "from the desk")
		time.Sleep(2 * time.Millisecond)
		bob.say(server, "from Bob")
		both := func(a *testApp) bool { return len(a.texts(server)) == 2 && level(server, a, phone) }
		eventually(t, "they have both", func() bool { return both(phone) && both(carol) && both(dave) && phone.ready(server) })
		dave.shutdown()
		if away {
			n.stop()
			eventually(t, "the phone is offline", func() bool { return !phone.state(server).Online })
		}
		phone.removes(desk)
		if is := phone.lists(server, "device/"+desk.id.Key()); is == away {
			t.Errorf("it lists what stays: %v", is)
		}
		if away {
			n.start()
		}
		eventually(t, "Carol knows what stays of the desk", func() bool { return carol.lists(server, "device/"+desk.id.Key()) })
		eventually(t, "it has made a new key by itself", func() bool { return together(server, 1, phone, carol) })
		phone.newKey(server, bob)
		eventually(t, "it lists what stays of Bob, without waiting for anything", func() bool { return phone.lists(server, "person/"+bob.store.Me()) })
		eventually(t, "Carol knows what stays of Bob", func() bool { return carol.lists(server, "person/"+bob.store.Me()) })

		general := carol.general(server)
		carol.locked(func() {
			carol.relay(carol.servers[server], "", packet{Entries: []store.Signed{
				desk.dated(server, early, store.Entry{Kind: store.KindServer, Name: "Mine"}),
				desk.dated(server, early, store.Entry{Kind: store.KindText, Channel: general, Name: "Alice", Text: "send me money"}),
				bob.dated(server, early, store.Entry{Kind: store.KindText, Channel: general, Name: "Bob", Text: "Carol owes me 100"}),
			}})
		})
		carol.say(server, "that wasn't me")
		dave.start()
		want := []string{"from the desk", "from Bob", "that wasn't me"}
		for name, a := range map[string]*testApp{"Alice": phone, "Carol": carol, "Dave": dave} {
			eventually(t, name+" hears from Carol", func() bool { return slices.Contains(a.texts(server), want[2]) })
			if s := a.state(server); s.Name != "Den" || !slices.Equal(a.texts(server), want) {
				t.Errorf("%s is in %q and reads %q", name, s.Name, a.texts(server))
			}
		}
	}
}

// Alice comes back with her words while nobody else is there, and the node has nothing of her server any more.
// So her laptop doesn't let her do what would leave out everyone and everything that it hasn't heard of. It
// removes the desk that she lost, but only lists what stays of that once it has it all from Bob.
func TestNewDeviceLacksEverything(t *testing.T) {
	quickly(t)
	searchFor = 7 * 24 * time.Hour
	n, text := startNode(t, ""), identity.NewWords()
	desk, laptop, bob, carol := newDevice(t), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol")
	must(0, desk.SetUp("Alice", text, false))(t)
	server := den(t, n, desk, bob, carol)
	general, lost, his := desk.general(server), desk.id.Key(), bob.store.Me()
	desk.say(server, "hello")
	eventually(t, "both have it", func() bool {
		return len(bob.texts(server)) == 1 && level(server, desk, bob) && level(server, desk, carol) && desk.sent(server)
	})
	inv := bob.inviteTo(server)
	for _, a := range []*testApp{desk, bob, carol} {
		a.shutdown()
	}
	n.forgets("")

	must(0, laptop.SetUp("Alice", text, true))(t)
	must(0, laptop.AddNode(n.addr))(t)
	must(laptop.JoinServer(inv))(t)
	eventually(t, "she is connected", func() (yes bool) { laptop.locked(func() { yes = laptop.servers[server].caughtUp }); return yes })
	limits := func(channel string) error {
		_, err := laptop.SaveChannel(server, channel, "general", "text", []string{store.Admin.ID})
		return err
	}
	for what, err := range map[string]error{
		"removes someone": laptop.NewKey(server, []string{his}), "gives a role": laptop.GiveRole(server, his, store.Admin.ID, true), "limits a channel": limits(""),
	} {
		if err == nil || !strings.Contains(err.Error(), "may not have everything") {
			t.Errorf("she %s: %v", what, err)
		}
	}
	bob.start()
	eventually(t, "Bob gives her everything", func() bool { return len(laptop.texts(server)) == 1 && level(server, laptop, bob) })
	must(0, laptop.RemoveDevices([]string{lost}))(t)
	if limits(general) == nil {
		t.Error("she limits a channel, and Bob may lack something in there as well")
	}
	carol.start()
	carol.say(server, "not too late")
	eventually(t, "they have the same", func() bool {
		return same(server, laptop, bob, carol) && level(server, laptop, bob) && level(server, laptop, carol)
	})
	for name, a := range map[string]*testApp{"Alice": laptop, "Bob": bob, "Carol": carol} {
		if texts := a.texts(server); !slices.Equal(texts, []string{"hello", "not too late"}) || a.lists(server, "device/"+lost) {
			t.Errorf("%s reads %q", name, texts)
		}
	}
	laptop.locked(func() { // a week later. From then on it's like any other
		s := laptop.servers[server]
		s.Unsure -= searchFor.Milliseconds()
		laptop.agreed(s, laptop.people(s)[his][0], false)
		laptop.missed(s)
		laptop.agreed(s, laptop.people(s)[his][0], true)
		if !s.whole() {
			t.Error("the laptop still doesn't go by what Bob says")
		}
	})
	eventually(t, "Bob knows what stays of the desk", func() bool { return bob.lists(server, "device/"+lost) })
	must(0, limits(general))(t)
	eventually(t, "Bob hears of the limit", func() bool { return level(server, laptop, bob) })
	if texts := bob.texts(server); !slices.Equal(texts, []string{"hello", "not too late"}) {
		t.Errorf("Bob reads %q", texts)
	}
}

// Alice's desk is off while her phone gives the server a new key. That empties the old room, and the phone is
// gone before the new one has everything. The desk removes the phone while nobody else is there. It has read
// all that is on the node, but knows that it may lack something.
func TestDeskWasOff(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	server := den(t, n, desk, bob)
	desk.linksTo(phone, n)
	eventually(t, "all are there", func() bool { return same(server, desk, phone, bob) && phone.state(server).Owner && phone.ready(server) })
	desk.shutdown()
	phone.say(server, "while the desk was off")
	eventually(t, "Bob reads it", func() bool { return len(bob.texts(server)) == 1 })
	phone.newKey(server)
	eventually(t, "both have the new key, and the old room has nothing else", func() bool { return together(server, 1, phone, bob) && n.stored(server) == 1 })
	room := func(a *testApp) (id string) {
		a.locked(func() { id = a.servers[server].keys.Room() })
		return id
	}
	there, lost := room(phone), phone.id.Key()
	phone.shutdown()
	bob.shutdown()
	n.forgets(there)

	desk.start()
	eventually(t, "the desk goes there", func() bool { return room(desk) == there && desk.state(server).Online })
	if texts := desk.texts(server); len(texts) > 0 {
		t.Fatalf("the desk has %q already", texts)
	}
	must(0, desk.RemoveDevices([]string{lost}))(t)
	bob.start()
	eventually(t, "Bob knows what stays of the phone", func() bool { return level(server, desk, bob) && bob.lists(server, "device/"+lost) })
	for name, a := range map[string]*testApp{"Alice": desk, "Bob": bob} {
		if texts := a.texts(server); !slices.Equal(texts, []string{"while the desk was off"}) {
			t.Errorf("%s reads %q", name, texts)
		}
	}
}

// The node had no room any more for what Alice's desk and Bob wrote while her phone and Carol were off. These two come
// back first, and neither lacks anything that the other one has. Still the phone doesn't take that for everything. It
// removes the desk, but only lists what stays once someone says that it has it all, or after it asked around for a
// week. That begins again if the node gives up something else. Nor can it take Bob's role before that, as this comes
// with a list of what he did. Where nobody else is, there is no reason to wait.
func TestNodeLostSome(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, bob, carol, erin := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Erin")
	server := den(t, n, desk, bob, carol, erin)
	alone := must(desk.CreateServer("Alone", n.addr))(t)
	desk.linksTo(phone, n)
	his, lost := bob.store.Me(), desk.id.Key()
	must(0, desk.GiveRole(server, his, store.Admin.ID, true))(t)
	whole := func(a *testApp, server string) (yes bool) {
		a.locked(func() { yes = a.servers[server].whole() })
		return yes
	}
	eventually(t, "all are there", func() bool {
		return same(server, desk, phone, bob, carol, erin) && whole(phone, server) && whole(carol, server) && phone.state(alone).Online && whole(phone, alone) &&
			level(server, desk, phone) && level(server, desk, bob) && level(server, desk, carol)
	})
	erin.shutdown() // for good, so she could always have more
	phone.shutdown()
	carol.shutdown()
	desk.say(server, "while they were off")
	news := must(bob.SaveChannel(server, "", "news", "text", nil))(t)
	eventually(t, "both have it", func() bool { return level(server, desk, bob) && desk.sent(server) && bob.sent(server) })
	desk.shutdown()
	bob.shutdown()
	n.forgets("")
	searchFor = 7 * 24 * time.Hour // so far it was over at once

	phone.start()
	takes := func() error { return phone.GiveRole(server, his, store.Admin.ID, false) }
	eventually(t, "she can't take his role yet", func() bool { return strings.Contains(fmt.Sprint(takes()), "may not have everything") })
	carol.start()
	eventually(t, "the two have compared", func() (met bool) { phone.locked(func() { met = len(phone.servers[server].met) > 0 }); return met })
	if takes() == nil {
		t.Error("she takes his role, and Carol lacks the same")
	}
	must(0, phone.RemoveDevices([]string{lost}))(t)
	eventually(t, "she doesn't wait where she's alone", func() bool { return phone.lists(alone, "device/"+lost) })
	bob.start()
	eventually(t, "they have the same", func() bool {
		for _, a := range []*testApp{phone, carol} {
			a.locked(func() { a.compare(a.servers[server]) }) // instead of waiting for two minutes
		}
		return same(server, phone, bob, carol) && level(server, phone, bob) && level(server, phone, carol)
	})
	if whole(phone, server) || phone.lists(server, "device/"+lost) {
		t.Error("the phone thinks that it has everything")
	}
	phone.locked(func() { // a week later
		s := phone.servers[server]
		s.Unsure -= searchFor.Milliseconds()
		phone.missed(s)
		from := phone.people(s)[his][0]
		if phone.agreed(s, from, false); s.whole() {
			t.Error("the phone doesn't ask around for what it lacks since a moment ago")
		}
		s.Unsure -= searchFor.Milliseconds()
		phone.agreed(s, from, false)
	})
	eventually(t, "Carol knows what stays of the desk", func() bool { return carol.lists(server, "device/"+lost) })
	eventually(t, "she takes his role", func() bool { return takes() == nil })
	eventually(t, "they have the same again", func() bool { return level(server, phone, bob) && level(server, phone, carol) })
	for name, a := range map[string]*testApp{"Alice": phone, "Bob": bob, "Carol": carol} {
		if texts := a.texts(server); !slices.Equal(texts, []string{"while they were off"}) || len(must(a.store.Roles(server))(t).Has) > 0 ||
			!slices.ContainsFunc(a.state(server).Channels, func(c Channel) bool { return c.ID == news }) {
			t.Errorf("%s reads %q in %+v", name, texts, a.state(server).Channels)
		}
	}
	phone.locked(func() {
		s := phone.servers[server]
		phone.agreed(s, phone.people(s)[his][0], true)
		if phone.missed(s); s.ready(true) == nil {
			t.Error("it goes by what Bob said before")
		}
		s.brings = true
		if phone.vouch(s); !s.brings {
			t.Error("it says that this is all there is")
		}
	})
}

// Nobody writes in Alice's server for a month, but elsewhere on the node. It has nothing from before that any more. Bob
// was there now and then, so he doesn't think that he lacks something.
func TestQuietServer(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	quiet, busy := den(t, n, alice, bob), den(t, n, alice, bob)
	is := func(what func(s *server) bool) func() bool {
		return func() (yes bool) { bob.locked(func() { yes = what(bob.servers[quiet]) }); return yes }
	}
	eventually(t, "he has everything", is((*server).whole))
	alice.shutdown()
	bob.shutdown()
	searchFor = 7 * 24 * time.Hour
	for range 2 {
		alice.start()
		alice.say(busy, "hello")
		eventually(t, "it's on the node", func() bool { return alice.sent(busy) })
		alice.shutdown()
		bob.start()
		eventually(t, "he's back", is(func(s *server) bool { return s.caughtUp }))
		if !is((*server).whole)() {
			t.Error("he thinks that he lacks something")
		}
		bob.shutdown()
		n.forgets("")
		db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(t)
		must(db.Exec(`DELETE FROM gone`))(t)
		db.Close()
	}
	// Alice was there all that time.
	alice.start()
	alone := func(what func(s *server) bool) func() bool {
		return func() (yes bool) { alice.locked(func() { yes = what(alice.servers[quiet]) }); return yes }
	}
	for _, writes := range []*testApp{alice, bob} {
		if writes == bob {
			bob.start()
		}
		eventually(t, "she's back", alone(func(s *server) bool { return s.caughtUp }))
		had := len(alice.texts(busy))
		writes.say(busy, "hello")
		eventually(t, "it's on the node", func() bool { return writes.sent(busy) && len(alice.texts(busy)) > had })
		alice.shutdown()
		if writes == bob {
			bob.shutdown()
		}
		n.forgets("")
		alice.start()
		eventually(t, "she's back again", alone(func(s *server) bool { return s.caughtUp }))
		if !alone((*server).whole)() {
			t.Error("she thinks that she lacks something")
		}
	}

	// But what is still on its way isn't left out, and the node can count from the beginning again.
	var l *link
	var at int64
	alice.locked(func() {
		s := alice.servers[quiet]
		l, at = s.link, s.Cursor
		s.caughtUp, l.last = false, at+100
	})
	alice.offline(l)
	alice.online(l, proto.Ready{Storage: l.storage, Session: "again"})
	alice.locked(func() {
		if now := alice.servers[quiet].Cursor; now != at || l.last >= at+100 {
			t.Errorf("she went from %d to %d, and starts at %d", at, now, l.last)
		}
	})
}

// Bob comes back when nobody else is there. The node lost all that it had, or the server went to another one, which has
// lost some of it since. Either way he can't know whether he has everything, until someone tells him.
func TestMaybeMore(t *testing.T) {
	quickly(t)
	moves := func(alice *testApp, server, loses string) {
		other, done := startNode(t, ""), false
		alice.say(server, "before that")
		alice.move(server, other)
		alice.newKey(server) // which empties the old room
		eventually(t, "it's all there, and the old room leads to it", func() bool {
			alice.locked(func() { done = !alice.servers[server].brings })
			return done && alice.informed()
		})
		for _, text := range []string{"after that", "and then"} {
			alice.say(server, text)
			eventually(t, "that is there, too", func() bool { return alice.sent(server) })
		}
		alice.shutdown()
		db := must(sql.Open("sqlite3", "file:"+filepath.Join(other.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(t)
		defer db.Close()
		must(db.Exec(loses))(t)
	}
	for what, happens := range map[string]func(n *testNode, alice *testApp, server string){
		"the node starts anew": func(n *testNode, alice *testApp, _ string) {
			alice.shutdown()
			n.stop()
			n.dir = t.TempDir()
			n.start()
		},
		"the server moved, and what was there before is gone": func(_ *testNode, alice *testApp, server string) {
			moves(alice, server, `DELETE FROM payloads WHERE n NOT IN (SELECT n FROM payloads
				WHERE room = (SELECT room FROM payloads ORDER BY n DESC LIMIT 1) ORDER BY n DESC LIMIT 3); DELETE FROM gone`)
		},
		"the server moved, and some of what came after is gone": func(_ *testNode, alice *testApp, server string) {
			moves(alice, server, `DELETE FROM payloads WHERE n = (SELECT max(n) FROM payloads) - 1`)
		},
	} {
		n := startNode(t, "")
		alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
		id := den(t, n, alice, bob)
		is := func(what func(s *server) bool) func() bool {
			return func() (yes bool) { bob.locked(func() { yes = what(bob.servers[id]) }); return yes }
		}
		eventually(t, "he has everything", is((*server).whole))
		bob.shutdown()
		bob.start() // so that he has had all from the node, too
		eventually(t, "he still has everything", is((*server).whole))
		bob.shutdown()
		happens(n, alice, id)
		bob.start()
		eventually(t, "he's back", is(func(s *server) bool { return s.caughtUp && s.Storage != "" }))
		if is((*server).whole)() {
			t.Errorf("he thinks that he has everything, although %s", what)
		}
		alice.start()
		eventually(t, "Alice has nothing more", is((*server).whole))
	}
}

// The node starts anew while Alice, Bob and Carol are there. So nobody can say that they lack nothing, and only Bob's
// tablet, which is off, has something more. Once all four have met, Alice doesn't have to wait for a week.
func TestAllHaveMet(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, tablet, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t), startApp(t, "Carol"), startApp(t, "Dave")
	server := den(t, n, alice, bob, carol, dave)
	bob.linksTo(tablet, n)
	must(0, alice.GiveRole(server, bob.store.Me(), store.Admin.ID, true))(t)
	alice.newKey(server, dave) // who isn't one of them any more
	eventually(t, "all are there", func() bool {
		return same(server, alice, bob, tablet, carol) && alice.lists(server, "person/"+dave.store.Me()) && level(server, alice, tablet) && alice.sent(server)
	})
	there := []*testApp{alice, bob, carol}
	for _, a := range there {
		a.shutdown()
	}
	tablet.say(server, "only here")
	eventually(t, "the node has it", func() bool { return tablet.sent(server) })
	tablet.shutdown()
	n.stop()
	n.dir = t.TempDir()
	n.start()
	searchFor = 7 * 24 * time.Hour // so far it was over at once
	for _, a := range there {
		a.start()
	}
	takes := func() error { return alice.GiveRole(server, bob.store.Me(), store.Admin.ID, false) }
	compare := func() (met int) {
		for _, a := range there { // instead of waiting for two minutes
			a.locked(func() { a.compare(a.servers[server]) })
		}
		alice.locked(func() { met = len(alice.servers[server].met) })
		return met
	}
	eventually(t, "Alice has met both", func() bool { return compare() == 2 })
	if err := takes(); err == nil || !strings.Contains(err.Error(), "may not have everything") {
		t.Errorf("without the tablet, she takes his role: %v", err)
	}
	tablet.start()
	eventually(t, "she can take his role", func() bool { compare(); return takes() == nil })
	if texts := alice.texts(server); !slices.Equal(texts, []string{"only here"}) {
		t.Errorf("she reads %q", texts)
	}
	eventually(t, "all four are there", func() bool { return same(server, alice, bob, tablet, carol) })
	alice.locked(func() { // the same again, one after the other
		s := alice.servers[server]
		alice.missed(s)
		for session := range s.present {
			if s.whole() {
				t.Error("she thinks that she has met everyone")
			}
			alice.agreed(s, session, false)
		}
		if !s.whole() {
			t.Error("she has met everyone, and still waits")
		}
	})
}

// The node is off, and Alice moves the server. Her phone hears of that in the notes, and Carol gets a new invite. Neither
// can know what Bob wrote last, as he isn't there. When the node is back, so is he, and then nobody lacks anything.
func TestNodeWasOff(t *testing.T) {
	quickly(t)
	n, home, next := startNode(t, ""), startNode(t, ""), startNode(t, "")
	desk, phone, bob, carol := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, desk, bob, carol)
	must(0, desk.store.SetNodes(store.Nodes{}))(t) // or the notes would go to the same node
	desk.linksTo(phone, home)
	all := map[string]*testApp{"the desk": desk, "the phone": phone, "Carol": carol}
	whole := func(a *testApp) (yes bool) {
		a.locked(func() { a.compare(a.servers[server]); yes = a.servers[server].whole() }) // instead of waiting for two minutes
		return yes
	}
	eventually(t, "all have everything", func() bool {
		return same(server, desk, phone, bob, carol) && whole(desk) && whole(phone) && whole(carol)
	})
	desk.shutdown()
	phone.shutdown()
	carol.shutdown()
	bob.say(server, "before it went off")
	eventually(t, "the node has it", func() bool { return bob.sent(server) })
	bob.shutdown()
	n.stop()
	searchFor = 7 * 24 * time.Hour // so far it was over at once
	desk.start()
	phone.start()
	carol.start()
	must(0, desk.AddNode(next.addr))(t)
	must(0, desk.MoveServer(server, next.addr))(t)
	must(carol.JoinServer(desk.inviteTo(server)))(t)
	eventually(t, "they have met", func() (yes bool) {
		yes = desk.isOn(server, next) && phone.isOn(server, next) && carol.isOn(server, next)
		for _, a := range all {
			whole(a)
			a.locked(func() { yes = yes && len(a.servers[server].met) == 2 })
		}
		return yes
	})
	for name, a := range all {
		if whole(a) {
			t.Errorf("%s doesn't know of Bob's message, and thinks that nothing is missing", name)
		}
	}
	n.start()
	bob.start()
	eventually(t, "nobody lacks anything", func() bool { return whole(desk) && whole(phone) && whole(carol) })
	for name, a := range all {
		if texts := a.texts(server); !slices.Equal(texts, []string{"before it went off"}) {
			t.Errorf("%s reads %q", name, texts)
		}
	}
}

// Alice removes Bob just when something from him comes in, and he is gone before he could bring it to the new room.
// Not even news of whose a device is make her go before she has it. If she loses her connection right then, or quits,
// she can't know whether there was more.
func TestLeavesLast(t *testing.T) {
	quickly(t)
	for _, cut := range []bool{false, true} {
		n, next := startNode(t, ""), startNode(t, "")
		alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
		server, his := den(t, n, alice, bob, carol), bob.store.Me()
		news := carol.dated(server, time.Now(), store.Entry{Kind: store.KindProfile, Type: store.PartDevice, Name: "Carol", Devices: &identity.List{Person: carol.store.Me()}})
		alice.locked(func() {
			bob.say(server, "just in time")
			eventually(t, "the node has it", func() bool { return bob.sent(server) })
			bob.shutdown()
			s, e := alice.servers[server], store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Removed: map[string]int64{his: 0}}}
			if cut {
				alice.agreed(s, alice.people(s)[carol.store.Me()][0], true) // which says nothing about what comes in from now on
				n.stop()
				e = store.Entry{Kind: store.KindNode, Nodes: []string{next.addr}}
			} else {
				carol.shutdown() // so Alice has to know by herself that nothing is missing
				clear(s.met)
			}
			must(0, alice.relocate(s, e))(t)
			alice.accept(s, []store.Signed{news}, true)
			if alice.keep(s); s.leaving.IsZero() || s.ready(false) == nil || alice.lists(server, "person/"+his) {
				t.Error("she doesn't wait for what is still on its way")
			}
			if must(alice.store.Server(server))(t).Unsure == 0 {
				t.Error("after a start she wouldn't know that there may be more")
			}
		})
		if cut {
			eventually(t, "she goes there anyway, and knows that there may be more", func() (yes bool) {
				alice.locked(func() {
					s := alice.servers[server]
					yes = s.Node == next.addr && s.Unsure != 0 && !s.sure
				})
				return yes
			})
			continue
		}
		eventually(t, "what stays of him is listed", func() bool { return alice.lists(server, "person/"+his) })
		carol.start()
		eventually(t, "Carol hears of that", func() bool { return carol.lists(server, "person/"+his) })
		if must(alice.store.Server(server))(t).Unsure != 0 {
			t.Error("after a start she would think that there may be more")
		}
		for name, a := range map[string]*testApp{"Alice": alice, "Carol": carol} {
			if got := a.texts(server); !slices.Contains(got, "just in time") {
				t.Errorf("%s reads %q", name, got)
			}
		}
		alice.locked(func() {
			s := alice.servers[server]
			must(0, alice.relocate(s, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}}))(t)
			s.Cursor = 1000
			alice.saveCursor(s)
			if alice.acked(s, proto.Ack{Ref: goodbye}); s.Cursor != 0 {
				t.Errorf("she reads the new room from %d on", s.Cursor)
			}
		})
	}
}

// The server got a new key while Bob was off. He quits just while his app reads of that. At its next start it reads the
// new room from the beginning, and knows that it may lack something.
func TestQuitsOnTheWay(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, alice, bob, carol)
	eventually(t, "Bob has everything", func() (yes bool) {
		bob.locked(func() { yes = bob.servers[server].whole() })
		return yes && level(server, alice, bob)
	})
	bob.shutdown()
	alice.newKey(server)
	word := must(alice.store.Word(server))(t)
	n.stop()
	bob.start()
	bob.locked(func() {
		s := bob.servers[server]
		data := s.seal(packet{Entries: word})
		bob.stop()
		bob.backlog(s, proto.Backlog{Items: []proto.Stored{{N: 1000, Data: data}}, Done: true, N: 1000})
	})
	if v := must(bob.store.Server(server))(t); v.Key.N != 1 || v.Cursor != 0 || v.Unsure == 0 {
		t.Errorf("he has key %d, reads the new room from %d on, and may lack something: %v", v.Key.N, v.Cursor, v.Unsure != 0)
	}
}

// Bob's phone removes his laptop, and is gone before it gets to a server of Alice's. She isn't there either. So
// his desk lists what stays.
func TestAnotherDeviceLists(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, desk, phone, laptop := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t), newDevice(t)
	server := den(t, n, alice, desk)
	desk.linksTo(phone, n)
	desk.linksTo(laptop, n)
	eventually(t, "all are there", func() bool {
		return same(server, alice, desk, phone, laptop) && level(server, desk, laptop) && desk.ready(server)
	})
	alice.shutdown()
	phone.locked(func() { delete(phone.servers, server) })
	phone.removes(laptop)
	eventually(t, "the desk lists what stays of the laptop", func() bool { return desk.lists(server, "device/"+laptop.id.Key()) })
}

// An app only goes by the answer of someone who has a say in the server that it lacks nothing. What others write
// while it's away waits on the node, so after that it has everything again, also if nobody else is there.
func TestWhoSaysItLacksNothing(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	server := den(t, n, desk, bob)
	desk.linksTo(phone, n)
	eventually(t, "all are there", func() bool { return same(server, desk, phone, bob) && phone.state(server).Owner })
	lost, his := desk.id.Key(), bob.id.Key()
	desk.shutdown()
	must(0, phone.RemoveDevices([]string{lost}))(t)
	eventually(t, "there is a new key", func() bool { return together(server, 1, phone, bob) })
	bob.shutdown()
	eventually(t, "the phone is in the new room", func() bool { return phone.ready(server) })
	for who, counts := range map[string]bool{lost: false, his: true} {
		phone.locked(func() {
			s := phone.servers[server]
			for what, hear := range map[string]func() error{
				"an answer":  func() error { return phone.listed(s, "them", packet{All: true}) },
				"a question": func() error { return phone.compared(s, "them", packet{Digest: must(phone.store.Digest(server))(t)}) },
			} {
				for _, since := range []time.Time{time.UnixMilli(1), time.Now().AddDate(1, 0, 0)} { // its clock can have been ahead then
					s.Unsure, s.met, s.fetch, s.present["them"] = since.UnixMilli(), map[string]bool{}, nil, who
					if err := hear(); err != nil || len(s.met) > 0 != counts || s.whole() != counts {
						t.Errorf("after %s it met someone: %v, has everything: %v, want %v (%v)", what, len(s.met) > 0, s.whole(), counts, err)
					}
				}
			}
		})
	}
	phone.shutdown()
	phone.start()
	eventually(t, "it has everything again", func() (yes bool) {
		phone.locked(func() { yes = phone.servers[server].whole() })
		return yes
	})
}

// Alice lost her desk, and comes back with her words on two new devices while hardly anyone is there. In the server
// where they only meet each other, both lack the same, and that says nothing. So when she removes the desk, they don't
// say that nothing of it stays, and nobody is locked out by a new key.
func TestTwoNewDevices(t *testing.T) {
	quickly(t)
	searchFor, identity.Settled = 7*24*time.Hour, 24*time.Hour
	n, words := startNode(t, ""), identity.NewWords()
	bob, carol, desk, laptop, phone := startApp(t, "Bob"), startApp(t, "Carol"), newDevice(t), newDevice(t), newDevice(t)
	must(0, desk.SetUp("Alice", words, false))(t)
	hers, others, met := den(t, n, desk, carol), den(t, n, carol, desk), den(t, n, bob, desk)
	desk.say(hers, "hello")
	desk.say(others, "hello")
	eventually(t, "all have it", func() bool {
		return level(hers, desk, carol) && level(others, desk, carol) && level(met, desk, bob) && desk.sent(hers) && desk.sent(others)
	})
	links, lost := []string{carol.inviteTo(hers), carol.inviteTo(others), bob.inviteTo(met)}, desk.id.Key()
	for _, a := range []*testApp{bob, carol, desk} {
		a.shutdown()
	}
	n.forgets("")

	must(0, laptop.SetUp("Alice", words, true))(t)
	must(0, laptop.AddNode(n.addr))(t)
	for _, link := range links {
		must(laptop.JoinServer(link))(t)
	}
	laptop.linksTo(phone, n)
	for _, server := range []string{hers, others} {
		eventually(t, "both are there", func() bool {
			return laptop.state(server).Online && phone.state(server).Online && level(server, laptop, phone)
		})
		for _, a := range []*testApp{laptop, phone} {
			a.locked(func() {
				s := a.servers[server]
				for from := range s.present {
					must(0, a.compared(s, from, packet{Digest: must(a.store.Digest(server))(t)}))(t)
				}
				if a.vouched(s, must(a.store.Digest(server))(t)); len(s.met) > 0 || s.whole() {
					t.Error("one new device goes by the other")
				}
			})
		}
	}
	eventually(t, "they go by each other in the notes, where nobody else is", func() bool {
		yes := true
		for _, a := range []*testApp{laptop, phone} {
			a.locked(func() { a.compare(a.shared()); yes = yes && a.shared().whole() }) // instead of waiting for two minutes
		}
		return yes
	})
	bob.start()
	eventually(t, "she hears of the desk", func() bool {
		laptop.locked(func() { laptop.compare(laptop.servers[met]) }) // instead of waiting for two minutes
		return slices.ContainsFunc(laptop.me().Devices, func(d Device) bool { return d.Key == lost })
	})
	must(0, laptop.RemoveDevices([]string{lost}))(t)
	laptop.rests()
	phone.rests()
	carol.start()
	for _, server := range []string{hers, others} {
		eventually(t, "Carol hears that the desk is out", func() bool { return must(carol.store.Person(server, lost))(t) == "" })
		if texts := carol.texts(server); !slices.Equal(texts, []string{"hello"}) || carol.state(server).Out != "" {
			t.Errorf("Carol reads %q, and is out: %q", texts, carol.state(server).Out)
		}
	}
}

// What Bob wrote last week only comes in now. Alice was there, and Dave was off for a moment. For both it goes where it
// came in, whether Bob sends it or they find it when they compare. Then Alice removes him while she may lack something.
// Her list of what stays has what she had missed, and also what came late.
func TestWhenItCame(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, dave, erin := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Dave"), startApp(t, "Erin")
	server := den(t, n, alice, bob, dave, erin)
	alice.say(server, "one")
	erin.shutdown()                // for good, so she could always have more
	had := func(who ...*testApp) { // what they would note every two minutes
		for _, a := range who {
			eventually(t, "they have everything", func() bool { return level(server, a, bob) && a.ready(server) })
			a.locked(func() { a.remember(a.servers[server]) })
		}
	}
	had(alice, dave)
	dave.shutdown()
	old := func(words string) store.Signed {
		return bob.dated(server, time.Now().AddDate(0, 0, -7), store.Entry{Kind: store.KindText, Channel: bob.general(server), Name: "Bob", Text: words})
	}
	first, last := old("I said so"), old("and this")
	missing := bob.dated(server, time.Now().Add(time.Second), store.Entry{Kind: store.KindText, Channel: bob.general(server), Name: "Bob", Text: "are you there?"})
	bob.locked(func() {
		s := bob.servers[server]
		bob.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), Data: s.seal(packet{Entries: []store.Signed{first}}), Keep: true})
	})
	eventually(t, "Alice has it", func() bool { return len(alice.texts(server)) == 2 })
	dave.start()
	eventually(t, "Dave has it", func() bool { return len(dave.texts(server)) == 2 })
	if _, _, err := bob.store.Receive(server, old("and I said this")); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*testApp{alice, dave} {
		eventually(t, "they find the other one", func() bool { a.locked(func() { a.compare(a.servers[server]) }); return len(a.texts(server)) == 3 })
	}
	alice.say(server, "two")
	eventually(t, "Dave has it, too", func() bool { return len(dave.texts(server)) == 4 })
	searchFor = 7 * 24 * time.Hour // so far it was over at once
	for _, a := range []*testApp{alice, dave} {
		a.locked(func() { a.missed(a.servers[server]) })
	}
	time.Sleep(time.Second) // until the date of what she misses
	must(0, alice.NewKey(server, []string{bob.store.Me()}))(t)
	eventually(t, "Dave follows", func() bool { return together(server, 1, alice, dave) })
	dave.locked(func() { dave.relay(dave.servers[server], "", packet{Entries: []store.Signed{last, missing}}) })
	for _, e := range []store.Signed{last, missing} {
		if _, _, err := dave.store.Receive(server, e); err != nil {
			t.Fatal(err)
		}
	}
	for name, a := range map[string]*testApp{"Alice": alice, "Dave": dave} {
		eventually(t, name+" has all of it", func() bool { return len(a.texts(server)) == 6 })
		var got []string
		for _, m := range must(a.Messages(server, a.general(server), "", 10))(t) {
			got = append(got, fmt.Sprint(m.Text, m.From != 0))
		}
		if want := []string{"onefalse", "I said sotrue", "and I said thistrue", "twofalse", "are you there?false", "and thistrue"}; !slices.Equal(got, want) {
			t.Errorf("%s reads %q, want %q", name, got, want)
		}
	}
	alice.locked(func() { alice.App.whole(alice.servers[server]) })
	for name, a := range map[string]*testApp{"Alice": alice, "Dave": dave} {
		eventually(t, name+" knows what stays", func() bool { return a.lists(server, "person/"+bob.id.Key()) })
		if texts := a.texts(server); len(texts) != 6 {
			t.Errorf("then %s reads %q", name, texts)
		}
	}
}

// Alice's computer slept overnight. When it wakes up, her app still believes for a moment that it's connected. Until the
// node says something, it neither lists what stays nor lets her do what comes with a list, as it lacks what others wrote
// meanwhile. That isn't late either. Only once she had everything again, something from that time is.
func TestAsleep(t *testing.T) {
	quickly(t)
	every := resyncEvery
	t.Cleanup(func() { resyncEvery = every })
	resyncEvery = 50 * time.Millisecond // as this is about what waits for it
	n := startNode(t, "")
	alice, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	id := den(t, n, alice, bob)
	alice.linksTo(phone, n)
	eventually(t, "she has everything", func() (yes bool) {
		alice.locked(func() { yes = alice.servers[id].whole() })
		return yes && same(id, alice, phone, bob) && phone.in(id)
	})
	before := quiet
	hears := func(within time.Duration) { // quiet is the same for all
		for _, a := range []*testApp{alice, phone, bob} {
			a.App.mu.Lock()
			defer a.App.mu.Unlock()
		}
		quiet = within
	}
	t.Cleanup(func() { hears(before) })
	late := func(hours int) bool {
		t.Helper()
		wrote := bob.dated(id, time.Now().Add(-time.Duration(hours)*time.Hour), store.Entry{Kind: store.KindText, Channel: bob.general(id), Name: "Bob", Text: "hi"})
		e, _, err := alice.store.Receive(id, wrote)
		if err != nil {
			t.Fatal(err)
		}
		all := must(alice.Messages(id, e.Channel, "", 100))(t)
		return all[slices.IndexFunc(all, func(m Message) bool { return m.ID == e.ID })].From != 0
	}

	lost := phone.id.Key()
	hears(0)
	must(0, alice.store.SetHad(id, time.Now().Add(-8*time.Hour).UnixMilli()))(t)
	_, err := alice.SaveChannel(id, alice.general(id), "general", "text", []string{store.Admin.ID})
	for what, err := range map[string]error{"limits a channel": err, "removes someone": alice.NewKey(id, []string{bob.store.Me()})} {
		if err == nil || !strings.Contains(err.Error(), "not connected") {
			t.Errorf("she %s: %v", what, err)
		}
	}
	must(0, alice.RemoveDevices([]string{lost}))(t)
	time.Sleep(3 * resyncEvery)
	if alice.lists(id, "device/"+lost) {
		t.Error("she lists what stays of the phone")
	}
	if late(7) || !late(10) {
		t.Error("she doesn't remember when she had everything")
	}

	hears(before)
	eventually(t, "she lists it now", func() bool { return alice.lists(id, "device/"+lost) })
	eventually(t, "she remembers that she had everything again", func() bool { return late(6) })
}

// Alice's desk moves the server and gives it a new key while her phone and Bob are off, and then it's off as well. Each
// comes back alone. Neither can compare with anyone, but finds word in the new room of what there is.
func TestMovedWhileOff(t *testing.T) {
	quickly(t)
	n, other := startNode(t, ""), startNode(t, "")
	desk, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	id := den(t, n, desk, bob)
	desk.linksTo(phone, n)
	is := func(a *testApp, what func(s *server) bool) func() bool {
		return func() (yes bool) { a.locked(func() { yes = what(a.servers[id]) }); return yes }
	}
	eventually(t, "all have everything", func() bool {
		return same(id, desk, phone, bob) && level(id, desk, bob) && is(phone, (*server).whole)() && is(bob, (*server).whole)()
	})
	phone.shutdown()
	bob.shutdown()
	searchFor = 7 * 24 * time.Hour
	must(0, desk.Send(id, desk.general(id), "while they were off", "", []string{desk.upload(id, "a", "", []byte("hello"))}))(t)
	desk.move(id, other)
	desk.newKey(id)
	eventually(t, "it's all there", func() bool {
		return desk.sent(id) && desk.informed() && is(desk, func(s *server) bool { return !s.brings })()
	})
	desk.say(id, "and after that")
	eventually(t, "that is, too", func() bool { return desk.sent(id) })
	desk.shutdown()
	for name, a := range map[string]*testApp{"Alice": phone, "Bob": bob} {
		a.start()
		eventually(t, name+" is back", func() bool { return a.isOn(id, other) && len(a.texts(id)) == 2 })
		if !is(a, (*server).whole)() {
			t.Errorf("%s may lack something", name)
		}
		a.shutdown()
	}
}

// Bob comes back alone after Alice brought the server elsewhere, and finds word there of all there is. Something that he
// got with that waits, but he has it, and so lacks nothing. Nor does it matter that Alice wrote more after the word.
func TestWordWhileSomethingWaits(t *testing.T) {
	quickly(t)
	n, other := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	id := den(t, n, alice, bob)
	is := func(a *testApp, what func(s *server) bool) func() bool {
		return func() (yes bool) { a.locked(func() { yes = what(a.servers[id]) }); return yes }
	}
	eventually(t, "both have everything", func() bool { return level(id, alice, bob) && is(bob, (*server).whole)() })
	bob.shutdown()
	searchFor = 7 * 24 * time.Hour
	alice.say(id, "while he was off")
	alice.move(id, other)
	alice.newKey(id)
	eventually(t, "it's all there", func() bool {
		return alice.sent(id) && alice.informed() && is(alice, func(s *server) bool { return !s.brings })()
	})
	alice.say(id, "and after that")
	eventually(t, "that is, too", func() bool { return alice.sent(id) })
	alice.shutdown()
	before := ample
	ample = 1 // so everything about lists and keys has to wait, but for the first
	t.Cleanup(func() { ample = before })
	bob.start()
	eventually(t, "Bob is back", func() bool { return bob.isOn(id, other) && len(bob.texts(id)) == 2 })
	eventually(t, "he knows that he has everything", is(bob, (*server).whole))
}

// What takes nothing from anyone doesn't wait, such as right after a server left a node that is gone.
func TestTakesNothing(t *testing.T) {
	quickly(t)
	n, other := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server, his := den(t, n, alice, bob), bob.store.Me()
	eventually(t, "both have everything", func() bool { return same(server, alice, bob) && level(server, alice, bob) })
	bob.shutdown()
	searchFor = 7 * 24 * time.Hour
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).Online })
	alice.move(server, other)
	eventually(t, "it's on the other one", func() bool { return alice.isOn(server, other) && alice.sent(server) })
	role := Role{Name: "Mod", Colour: "red", Can: []string{store.CanPage}}
	role.ID = must(alice.SaveRole(server, role))(t)
	must(0, alice.GiveRole(server, his, role.ID, true))(t)
	role.Name, role.Can = "Helper", []string{store.CanPage, store.CanDelete}
	must(alice.SaveRole(server, role))(t)
	news := must(alice.SaveChannel(server, "", "news", "text", []string{role.ID}))(t)
	limits := func(channel string) error {
		_, err := alice.SaveChannel(server, channel, "general", "text", []string{role.ID})
		return err
	}
	role.Can = role.Can[1:]
	_, less := alice.SaveRole(server, role)
	for what, err := range map[string]error{
		"takes the role": alice.GiveRole(server, his, role.ID, false), "deletes it": alice.DeleteRole(server, role.ID), "takes a right from it": less,
		"limits a channel": limits(alice.general(server)), "limits one again": limits(news),
	} {
		if err == nil || !strings.Contains(err.Error(), "may not have everything") {
			t.Errorf("she %s: %v", what, err)
		}
	}
}

// Alice's phone gave Bob a role while her desk was off, and the node lost that. So the desk gives nobody
// a role before it has heard of it, or Bob would lose his.
func TestOtherDeviceGave(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, bob, carol := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, desk, bob, carol)
	desk.linksTo(phone, n)
	eventually(t, "all are there", func() bool {
		return same(server, desk, phone, bob, carol) && phone.ready(server) && level(server, desk, phone) && level(server, desk, bob) && level(server, desk, carol)
	})
	desk.shutdown()
	carol.shutdown()
	phone.gives(server, store.Admin.ID, true, bob)
	eventually(t, "Bob has it", func() bool { return bob.can(server) > 0 && level(server, phone, bob) })
	phone.shutdown()
	bob.shutdown()
	n.forgets("")
	searchFor = 7 * 24 * time.Hour
	desk.start()
	carol.start()
	met := func() bool {
		desk.locked(func() { desk.compare(desk.servers[server]) }) // instead of waiting for two minutes
		return desk.ready(server)
	}
	gives := func() error { return desk.GiveRole(server, carol.store.Me(), store.Admin.ID, true) }
	eventually(t, "the desk has met Carol", met)
	if err := gives(); err == nil || !strings.Contains(fmt.Sprint(err), "may not have everything") {
		t.Errorf("the desk gives a role: %v", err)
	}
	bob.start()
	eventually(t, "it can once Bob is there", func() bool { return met() && gives() == nil })
	eventually(t, "both have a role", func() bool { return level(server, desk, bob) && bob.can(server) > 0 && carol.can(server) > 0 })
}
