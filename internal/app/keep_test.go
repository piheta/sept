package app

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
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
		if !phone.lists(server, "person/"+bob.store.Me()) {
			t.Error("until it lists what stays of Bob, someone can pass on more")
		}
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
	newFor = 7 * 24 * time.Hour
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
		if err == nil || !strings.Contains(err.Error(), "new here") {
			t.Errorf("she %s: %v", what, err)
		}
	}
	bob.start()
	eventually(t, "Bob gives her everything", func() bool { return len(laptop.texts(server)) == 1 && level(server, laptop, bob) })
	must(0, laptop.RemoveDevices([]string{lost}))(t)
	eventually(t, "she limits the channel", func() bool { return limits(general) == nil })
	carol.start()
	carol.say(server, "too late")
	eventually(t, "they have the same", func() bool {
		return same(server, laptop, bob, carol) && level(server, laptop, bob) && level(server, laptop, carol)
	})
	for name, a := range map[string]*testApp{"Alice": laptop, "Bob": bob, "Carol": carol} {
		if texts := a.texts(server); !slices.Equal(texts, []string{"hello"}) || a.lists(server, "device/"+lost) {
			t.Errorf("%s reads %q", name, texts)
		}
	}
	laptop.locked(func() { // a week later
		s := laptop.servers[server]
		s.Joined -= newFor.Milliseconds()
		laptop.agreed(s, his, false)
	})
	eventually(t, "Bob knows what stays of the desk", func() bool { return bob.lists(server, "device/"+lost) })
	if texts := bob.texts(server); !slices.Equal(texts, []string{"hello"}) {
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
	eventually(t, "both have the new key", func() bool { return together(server, 1, phone, bob) })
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

// An app only goes by the answer of someone who has a say in the server that it lacks nothing. And a clock that
// was wrong then says nothing about now. What others write while it's away waits on the node, so after that it
// has everything again, also if nobody else is there.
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
	for who, counts := range map[string]bool{lost: false, his: true} {
		phone.locked(func() {
			s := phone.servers[server]
			for what, hear := range map[string]func() error{
				"an answer":  func() error { return phone.listed(s, "them", packet{All: true}) },
				"a question": func() error { return phone.compared(s, "them", packet{Digest: must(phone.store.Digest(server))(t)}) },
			} {
				s.Whole, s.met, s.fetch, s.present["them"] = 0, false, nil, who
				if err := hear(); err != nil || s.met != counts || s.whole() != counts {
					t.Errorf("after %s it met someone: %v, has everything: %v, want %v (%v)", what, s.met, s.whole(), counts, err)
				}
			}
			for ago, want := range map[time.Duration]bool{store.KeepFor - time.Hour: true, store.KeepFor + time.Hour: false, -time.Hour: false} {
				s.Whole = time.Now().Add(-ago).UnixMilli()
				if s.whole() != want {
					t.Errorf("it had everything %v ago, and has it now: %v", ago, !want)
				}
			}
			phone.setWhole(s, time.Now().Add(-time.Hour).UnixMilli())
		})
	}
	phone.shutdown()
	phone.start()
	eventually(t, "it has everything again", func() (yes bool) {
		phone.locked(func() { yes = phone.servers[server].wasWhole(time.Minute) })
		return yes
	})
}

// Alice lost her desk, and comes back with her words on two new devices while hardly anyone is there. In the server
// where they only meet each other, both lack the same, and that says nothing. So when she removes the desk, they don't
// say that nothing of it stays, and nobody is locked out by a new key.
func TestTwoNewDevices(t *testing.T) {
	quickly(t)
	newFor, identity.Settled = 7*24*time.Hour, 24*time.Hour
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
				if s.met || s.whole() {
					t.Error("one new device goes by the other")
				}
			})
		}
	}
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
