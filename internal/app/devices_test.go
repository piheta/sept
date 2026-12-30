package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/store"
)

// quickly has apps do without waiting what would take a test too long. That isn't for resync: whatever
// only works with that takes people two minutes, and a test should notice.
func quickly(t *testing.T) {
	settled, renew, tell, week := identity.Settled, renewWithin, tellEvery, searchFor
	identity.Settled, renewWithin, tellEvery, searchFor = 0, 50*time.Millisecond, [2]time.Duration{time.Second, time.Second}, 0
	t.Cleanup(func() { identity.Settled, renewWithin, tellEvery, searchFor = settled, renew, tell, week })
}

// removes takes b off the list of a's devices. The app that b has is a thief's, and goes on as if
// nothing happened: nothing changes its own list any more.
func (a *testApp) removes(b *testApp) {
	a.t.Helper()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(b.dir, "sept-2.db")+"?_pragma=busy_timeout(10000)"))(a.t)
	defer db.Close()
	for _, column := range []string{"links ON members WHEN old.key", "until ON devices WHEN old.person"} {
		must(db.Exec(fmt.Sprintf(`CREATE TRIGGER %.5s BEFORE UPDATE OF %s = '%s' BEGIN SELECT RAISE(IGNORE); END`, column, column, b.store.Me())))(a.t)
	}
	if err := a.RemoveDevices([]string{b.id.Key()}); err != nil {
		a.t.Fatal(err)
	}
}

func same(server string, people ...*testApp) bool {
	return together(server, people[0].keyOf(server).N, people...)
}

// Alice has two devices. Either can do everything with her server. Bob was away when the second
// one came and made a new key, and still finds his way.
func TestTwoDevicesOfTheOwner(t *testing.T) {
	quickly(t)
	renewWithin = 1 // what both do at the same moment, they also tell each other at the same moment
	n := startNode(t, "")
	desk, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	server := den(t, n, desk, bob)
	desk.say(server, "from the desk")
	eventually(t, "Bob reads it", func() bool { return len(bob.texts(server)) == 1 })
	bob.shutdown()

	desk.linksTo(phone, n)
	eventually(t, "the phone has everything", func() bool { return len(phone.texts(server)) == 1 && phone.state(server).Owner })
	if err := phone.EditServer(server, "The Lair", ""); err != nil {
		t.Fatal(err)
	}
	const rounds = 5
	for i := range rounds { // both make a key, and leave for rooms of their own
		desk.locked(func() {
			phone.locked(func() {
				for _, a := range []*testApp{desk, phone} {
					if err := a.relocate(a.servers[server], store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}}); err != nil {
						t.Error(err)
					}
				}
			})
		})
		eventually(t, "they meet again", func() bool { return together(server, i+1, desk, phone) })
	}
	phone.newKey(server)
	eventually(t, "both go on", func() bool { return together(server, rounds+1, desk, phone) })
	phone.say(server, "from the phone")
	eventually(t, "word is left", func() bool { return phone.informed() && phone.sent(server) })
	me := desk.id.Key()
	desk.shutdown()
	phone.shutdown()

	bob.start()
	eventually(t, "Bob follows", func() bool {
		return bob.keyOf(server).N == rounds+1 && len(bob.texts(server)) == 2 && bob.state(server).Name == "The Lair"
	})
	if members := bob.state(server).Members; len(members) != 2 || !slices.ContainsFunc(members, func(m Member) bool { return m.Key == me && m.Owner }) {
		t.Errorf("Bob sees %+v", members)
	}

	// Someone new only has the invite.
	inv := bob.inviteTo(server)
	carol := startApp(t, "Carol")
	phone.start()
	must(carol.JoinServer(inv))(t)
	eventually(t, "Carol gets in", func() bool { return len(carol.texts(server)) == 2 && carol.state(server).Name == "The Lair" })
	untrue := must(carol.openInvite(inv))(t)
	untrue.List = nil
	if _, err := startApp(t, "Dave").JoinServer(carol.pass(untrue)); !errors.Is(err, invite.ErrInvalid) {
		t.Errorf("an invite that doesn't show whose device made the key: %v", err)
	}
}

// The phone of the owner is stolen, and does what the thief wants: it gives the server a key
// with a high number and an early date, and moves it. Alice removes the phone, and that's it.
func TestStolenPhoneOfTheOwner(t *testing.T) {
	quickly(t)
	n, evil := startNode(t, ""), startNode(t, "")
	desk, phone, bob, carol := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, desk, bob, carol)
	desk.linksTo(phone, n)
	eventually(t, "all are there", func() bool {
		return same(server, desk, phone, bob, carol) && must(bob.store.Person(server, phone.id.Key()))(t) == desk.id.Key()
	})
	carol.shutdown()

	at := time.Now().Add(-time.Hour)
	key := must(invite.NewKey(phone.id, server, desk.id.Key(), 1000, at.UnixMilli()))(t)
	copies := map[string][]byte{}
	for _, a := range []*testApp{desk, phone, bob} {
		copies[a.id.Key()] = must(identity.SealFor(a.id.SealKey(), fmt.Sprintf("sept-key-v2 %s 1000", server), key.Secret))(t)
	}
	key.Secret = nil
	theft := []store.Signed{
		phone.dated(server, at, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Key: key, Copies: copies}}),
		phone.dated(server, time.Now(), store.Entry{Kind: store.KindNode, Nodes: []string{evil.addr}}),
	}
	for _, a := range []*testApp{phone, desk, bob} {
		a.locked(func() { a.accept(a.servers[server], theft, false) })
	}
	eventually(t, "everyone follows the thief", func() bool { return same(server, phone, desk, bob) && bob.isOn(server, evil) })

	desk.removes(phone)
	eventually(t, "Alice and Bob have a key of hers", func() bool {
		return same(server, desk, bob) && !same(server, desk, phone) && bob.keyOf(server).By == ""
	})
	// What the thief did before still counts, so she moves the server back herself.
	if err := desk.MoveServer(server, n.addr); err != nil {
		t.Fatal(err)
	}
	eventually(t, "they are back", func() bool { return same(server, desk, bob) && bob.isOn(server, n) })
	desk.say(server, "without the thief")
	eventually(t, "they talk", func() bool { return slices.Contains(bob.texts(server), "without the thief") })
	carol.start()
	eventually(t, "Carol comes along", func() bool {
		return same(server, desk, bob, carol) && slices.Contains(carol.texts(server), "without the thief")
	})
	if got := phone.texts(server); slices.Contains(got, "without the thief") {
		t.Errorf("the thief reads %q", got)
	}
}

// Bob removes a device of his. Alice's server gets a new key by itself, as soon as she is there.
func TestRemovedDeviceIsLockedOut(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, tablet := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t)
	server := den(t, n, alice, bob)
	bob.linksTo(tablet, n)
	eventually(t, "Alice knows both", func() bool { return alice.knowsDevice(server, tablet) && tablet.general(server) != "" })
	before := alice.inviteTo(server)
	alice.shutdown()

	bob.removes(tablet)
	eventually(t, "the node has it", func() bool { return bob.sent(server) })
	tablet.say(server, "let me in")
	alice.start()
	eventually(t, "the tablet is out", func() bool { return together(server, 1, alice, bob) && tablet.state(server).Out == "key" })
	bob.say(server, "just us")
	eventually(t, "they talk", func() bool { return slices.Contains(alice.texts(server), "just us") })
	if got := append(alice.texts(server), bob.texts(server)...); slices.Contains(got, "let me in") {
		t.Errorf("what the tablet writes still counts: %q", got)
	}
	if got := tablet.texts(server); slices.Contains(got, "just us") {
		t.Errorf("the tablet reads %q", got)
	}
	// Someone new who removed a device long ago is no reason for another key.
	carol, old := startApp(t, "Carol"), newDevice(t)
	carol.linksTo(old, n)
	carol.removes(old)
	if _, err := carol.JoinServer(before); err != nil {
		t.Fatal(err)
	}
	eventually(t, "an old invite only says to ask for a new one", func() bool { return carol.state(server).Out == "key" })
	must(carol.JoinServer(bob.inviteTo(server)))(t)
	eventually(t, "Carol is in", func() bool { return same(server, alice, bob, carol) && alice.knows(server, carol) })
	time.Sleep(5 * renewWithin)
	if stale := must(alice.store.Stale())(t); len(stale) > 0 || alice.keyOf(server).N != 1 {
		t.Errorf("the key has number %d now", alice.keyOf(server).N)
	}
}

// The last thing that the page of a removed device hears is that it was removed, also if it still takes in
// something from before.
func TestRemovedDeviceSaysSo(t *testing.T) {
	quickly(t)
	bob, tablet := startApp(t, "Bob"), newDevice(t)
	bob.linksTo(tablet, startNode(t, ""))
	tablet.shutdown()
	busy, heard := make(chan bool, 1<<10), make(chan bool, 1<<10) // for each state whether it says so
	tablet.App = must(New(tablet.dir, func(_ string, data any) {
		if state, ok := data.(State); ok {
			busy <- state.Me.Removed
			if !state.Me.Removed {
				time.Sleep(200 * time.Millisecond)
			}
			heard <- state.Me.Removed
		}
	}))(t)
	if err := tablet.Start(); err != nil {
		t.Fatal(err)
	}
	tablet.touch()
	<-busy
	if err := bob.RemoveDevices([]string{tablet.id.Key()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the tablet is out", func() bool { return tablet.ctx.Err() != nil })
	tablet.shutdown()
	close(heard)
	last := false
	for last = range heard {
	}
	if !last {
		t.Error("the page doesn't know that it was removed")
	}
}

// Whoever has Bob's stolen desk starts a chat with Alice in his name, and says nothing there. Bob had never
// written to her. He hears of it on his phone, and once he removed the desk, it has no say there, whether that
// was after the knock or before.
func TestChatByStolenDevice(t *testing.T) {
	quickly(t)
	for _, late := range []bool{false, true} {
		n := startNode(t, "")
		carol, alice, desk, phone := startApp(t, "Carol"), startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t)
		server := den(t, n, carol, alice, desk)
		desk.linksTo(phone, n)
		eventually(t, "Alice knows both", func() bool { return alice.knowsDevice(server, desk) && alice.knowsDevice(server, phone) })
		carol.shutdown() // or the server gets a new key, too
		bob, chat := desk.id.Key(), invite.Chat(alice.id.Key(), desk.id.Key())
		key, list := must(invite.NewKey(desk.id, chat, "", 1000, time.Now().UnixMilli()))(t), must(desk.store.Own())(t)
		data := must(json.Marshal(invite.Invite{Node: n.addr, Peer: bob, Key: &key, List: &list}))(t)
		knocks := func() {
			alice.locked(func() {
				alice.knockedAt(alice.servers[server], *sealKnock(data, map[string][]byte{alice.id.Key(): alice.id.SealKey()}))
			})
		}
		if !late {
			knocks()
		}
		time.Sleep(2 * time.Millisecond)
		phone.removes(desk)
		if late {
			eventually(t, "Alice hears of that", func() bool { return must(alice.store.Person(server, bob))(t) == "" })
			knocks()
		}
		must(alice.OpenChat(bob))(t)
		alice.write(chat, "hi")
		eventually(t, "Bob and Alice go on without the desk", func() bool { return same(chat, alice, phone) && !alice.keyOf(chat).Same(key) })
	}
}

// Bob comes into Alice's server and writes to her while he has a phone, which then leaves his list by
// itself. Both the server and their chat go on without it.
func TestDeviceThatLeftByItself(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, phone := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t)
	bob.linksTo(phone, n)
	notes := bob.shared().ID
	eventually(t, "the phone has the notes", func() bool { return phone.isOn(notes, n) && level(notes, bob, phone) })
	id, dir := phone.id, phone.dir
	phone.shutdown()
	server := den(t, n, alice, bob)
	alice.say(server, "before")
	eventually(t, "Bob reads it", func() bool { return slices.Contains(bob.texts(server), "before") })
	chat := must(bob.OpenChat(alice.store.Me()))(t)
	bob.write(chat, "before")
	eventually(t, "Alice reads it", func() bool { return len(alice.chatTexts(chat)) == 1 && same(chat, bob, alice) })
	first := bob.keyOf(chat).N

	itself := must(store.Open(dir, id))(t)
	defer itself.Close()
	list := must(itself.Own())(t)
	list.Links = append(list.Links, id.Change(list, identity.Link{Remove: id.Key(), At: time.Now().Add(-time.Hour).UnixMilli()}))
	must(0, itself.Learn(list))(t)
	must(0, itself.ShowDevice(notes))(t)
	says, _, err := itself.Unsent(notes, 100)
	if must(0, err)(t); len(says) == 0 {
		t.Fatal("it says nothing")
	}
	bob.locked(func() { bob.accept(bob.servers[notes], says, true) })
	eventually(t, "Bob's phone is gone", func() bool { return len(bob.me().Devices) == 1 })
	eventually(t, "both have a new key", func() bool { return together(server, 1, alice, bob) && together(chat, first+1, alice, bob) })
	alice.say(server, "after")
	eventually(t, "they go on", func() bool { return slices.Contains(bob.texts(server), "after") })
}
