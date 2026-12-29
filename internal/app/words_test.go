package app

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/store"
)

// Alice saved her words, and loses her devices. Bob, who has no words, throws someone out
// meanwhile. On a new computer she is the same person again, without asking anyone. With new
// invites her server is hers, their chat comes back, and she throws out what she lost. Her tablet
// was off all the time. It turns up before that, and knows the way to everything. Or after it, and
// first it's never on together with the laptop.
func TestWords(t *testing.T) {
	quickly(t)
	for when, early := range map[string]bool{"tablet early": true, "tablet late": false} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			n, text := startNode(t, ""), identity.NewWords()
			desk, phone, tablet, bob, carol := newDevice(t), newDevice(t), newDevice(t), startApp(t, "Bob"), startApp(t, "Carol")
			must(0, desk.SetUp("Alice", text, false))(t)
			her, first := desk.store.Me(), must(desk.store.Own())(t).Links[0]
			if want := must(identity.OpenWords(text))(t).Person; her != want || her == desk.id.Key() || bob.store.Me() != bob.id.Key() || first.At != 1 {
				t.Errorf("she is %s since %d, and Bob is %s", her, first.At, bob.store.Me())
			}
			server := den(t, n, desk, bob)
			his := den(t, n, bob, desk, carol)
			if link := desk.inviteTo(server); len(link) != len(linkPrefix)+26+len("@"+n.addr) {
				t.Errorf("%q is long", link)
			}
			chat, notes := must(desk.OpenChat(bob.store.Me()))(t), invite.Chat(her, her)
			desk.write(chat, "psst")
			desk.linksTo(phone, n)
			desk.linksTo(tablet, n)
			eventually(t, "Bob knows everything", func() bool {
				return len(bob.chatTexts(chat)) == 1 && bob.knowsDevice(server, phone) && bob.knowsDevice(server, tablet) && bob.knowsDevice(his, tablet)
			})
			eventually(t, "the tablet does as well", func() bool { return same(notes, desk, tablet) && len(tablet.chats()) == 2 })
			phone.locked(func() { // a thief says that it was there first
				must(phone.relist(identity.Link{Add: first.Add, Yes: first.Yes}))(t)
				phone.showProfile()
			})
			eventually(t, "the node has that", func() bool { return phone.sent(server) })
			thiefs := must(phone.store.Invite(notes))(t)
			thiefs.Peer, thiefs.Node = her, "127.0.0.1:1"
			lost := []string{desk.id.Key(), phone.id.Key()}
			for _, a := range []*testApp{tablet, phone, desk} {
				a.shutdown()
			}
			bob.newKey(his, carol)
			bob.say(his, "she's out")

			laptop := newDevice(t)
			must(0, laptop.SetUp("Alice", text, true))(t)
			if me := laptop.me(); me.Key != her || me.Name != "Alice" || me.Removed || len(me.Devices) != 1 || len(laptop.nodes().Nodes) > 0 {
				t.Errorf("she is %+v, on %q", me, laptop.nodes().Nodes)
			}
			must(laptop.JoinServer(bob.inviteTo(server)))(t)
			eventually(t, "the server is hers", func() bool { return laptop.state(server).Owner && bob.knowsDevice(server, laptop) })
			must(0, laptop.EditServer(server, "The Lair", ""))(t)
			eventually(t, "it does what she says", func() bool { return bob.state(server).Name == "The Lair" })
			bob.write(chat, "are you back?")
			eventually(t, "the chat is there again", func() bool { return laptop.isOn(chat, n) && len(laptop.chatTexts(chat)) == 2 })
			eventually(t, "she sees what she lost, and what the thief says", func() bool {
				return len(laptop.me().Devices) == 4 && len(must(laptop.store.Own())(t).Links) == 5
			})
			if devices := laptop.me().Devices; devices[0].Key != lost[0] || devices[0].By != her || devices[1].Key != lost[1] || devices[1].By != lost[0] || devices[3].Key != laptop.id.Key() {
				t.Errorf("she has %+v", devices)
			}
			if early {
				var err error
				laptop.locked(func() { err = laptop.answer(laptop.servers[server], thiefs) })
				if at := must(laptop.store.Server(notes))(t).Node; err != nil || at != "" {
					t.Errorf("a thief has her notes on %q, %v", at, err)
				}
				tablet.start()
				eventually(t, "the laptop finds the notes, and the other server", func() bool {
					return laptop.isOn(notes, n) && same(notes, laptop, tablet) && laptop.in(his) && same(his, laptop, tablet, bob)
				})
			}
			must(0, laptop.AddNode(n.addr))(t)
			must(0, laptop.RemoveDevices(lost))(t)
			if !early {
				must(laptop.JoinServer(bob.inviteTo(his)))(t)
				eventually(t, "there are new keys", func() bool {
					return laptop.keyOf(server).N > 0 && laptop.keyOf(chat).N > 1 && laptop.keyOf(notes).N > 1
				})
				laptop.shutdown()
				for _, a := range []*testApp{tablet, laptop} {
					a.start()
					eventually(t, "the way to its notes is on the node", func() bool { return must(a.store.Server(notes))(t).Knocked })
					a.shutdown()
				}
				tablet.start()
				eventually(t, "the tablet finds the notes", func() bool { return tablet.keyOf(notes).N > 1 })
				laptop.start()
			}
			eventually(t, "all go on without them", func() bool {
				return same(server, laptop, tablet, bob) && same(his, laptop, tablet, bob) && same(chat, laptop, tablet, bob) && same(notes, laptop, tablet) && laptop.isOn(notes, n) &&
					laptop.keyOf(server).N > 0 && len(laptop.me().Devices) == 2 && len(tablet.me().Devices) == 2 && slices.Equal(tablet.texts(his), []string{"she's out"})
			})
			_, said, err := laptop.store.Said()
			for what, value := range said {
				if len(value) > 2000 {
					t.Errorf("%s takes %d characters: her list is there more than once", what, len(value))
				}
			}
			if err != nil || said["server/"+server] == "" {
				t.Errorf("her devices know the way to %d places, %v", len(said), err)
			}
			eventually(t, "an old device can't remove what the words added", func() bool { // as soon as it's in the new room of the notes
				err := tablet.RemoveDevices([]string{laptop.id.Key()})
				return err != nil && strings.Contains(err.Error(), "your 12 words")
			})
			desk.start()
			eventually(t, "whoever found the desk is out", func() bool { return desk.me().Removed })
		})
	}
}

// Nora saved her words, and loses her only device. That was long after everyone joined, so the node has
// forgotten who they are. When she comes back, only Bob is there, who has words as well. She clicks on
// Carol, and writes to Dave, who only comes once she's gone again. Her chats are as they were, and nothing
// gets lost.
func TestChatsComeBack(t *testing.T) {
	quickly(t)
	n, text := startNode(t, ""), identity.NewWords()
	desk, laptop, bob, carol, dave := newDevice(t), newDevice(t), newDevice(t), startApp(t, "Carol"), startApp(t, "Dave")
	must(0, desk.SetUp("Nora", text, false))(t)
	must(0, desk.AddNode(startNode(t, "").addr))(t)
	must(desk.shareNotes())(t) // where the laptop won't look
	must(0, bob.SetUp("Bob", identity.NewWords(), false))(t)
	server, lost := den(t, n, bob, desk, carol, dave), desk.id.Key()
	begin := func(from, to *testApp) string {
		eventually(t, "they know each other", func() bool { return from.knowsDevice(server, to) })
		chat := must(from.OpenChat(to.store.Me()))(t)
		from.write(chat, "one")
		eventually(t, "it's there", func() bool { return len(to.chatTexts(chat)) == 1 })
		to.write(chat, "two")
		eventually(t, "the answer, too", func() bool { return len(from.chatTexts(chat)) == 2 })
		return chat
	}
	withBob, withCarol, withDave := begin(desk, bob), begin(carol, desk), begin(desk, dave)
	hers, his := carol.store.Me(), dave.store.Me()
	second := den(t, n, bob, desk)
	eventually(t, "Bob meets her in another server", func() bool { return bob.knowsDevice(second, desk) })
	if v := must(bob.store.Server(withBob))(t); v.Knock != "" {
		t.Error("Bob tells her about their chat, which she has")
	}
	for _, a := range []*testApp{desk, carol, dave} {
		a.shutdown()
	}
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(t)
	defer db.Close()
	must(db.Exec(`DELETE FROM payloads WHERE room = ?`, server))(t)

	must(0, laptop.SetUp("Nora", text, true))(t)
	must(laptop.JoinServer(bob.inviteTo(server)))(t)
	has := func(chat string, texts ...string) func() bool {
		return func() bool { return !laptop.state(chat).Request && slices.Equal(laptop.chatTexts(chat), texts) }
	}
	eventually(t, "the chat with Bob is there by itself", has(withBob, "one", "two"))
	eventually(t, "she knows the others", func() bool {
		return !slices.ContainsFunc([]string{hers, his}, func(key string) bool {
			return len(must(laptop.store.Seals(store.Server{ID: server, Peer: key}))(t)) == 0
		})
	})
	must(laptop.OpenChat(hers))(t)
	must(laptop.OpenChat(his))(t)
	laptop.write(withDave, "cake?")
	bob.shutdown()
	must(0, laptop.AddNode(n.addr))(t)
	must(0, laptop.RemoveDevices([]string{lost}))(t)
	leftWord := func(a *testApp, chat string, key int) {
		eventually(t, "the way there is on the node", func() bool {
			v := must(a.store.Server(chat))(t)
			return v.Key.N == key && v.Knocked && a.sent(chat)
		})
	}
	leftWord(laptop, withDave, 2)
	laptop.shutdown()
	dave.start()
	eventually(t, "Dave has what she wrote", func() bool { return slices.Contains(dave.chatTexts(withDave), "cake?") })
	carol.start()
	leftWord(carol, withCarol, 1)
	carol.shutdown()
	laptop.start()
	eventually(t, "she has what she and Dave wrote before", has(withDave, "one", "two", "cake?"))
	eventually(t, "the chat with Carol is there", has(withCarol, "one", "two"))
	carol.start()
	carol.write(withCarol, "three")
	eventually(t, "it goes on", has(withCarol, "one", "two", "three"))
	desk.start()
	eventually(t, "whoever found the desk is out", func() bool { return desk.me().Removed })
}

// Bob wrote to Nora, and she lost her desk before she answered. While he's away, she comes back on a laptop,
// and adds a phone and a tablet. They all find his message, although he hears in the server whose they are
// before he does in their chat, and the tablet comes last. The node loses what he writes next, but he brings
// it to all of them.
func TestRequestComesBack(t *testing.T) {
	quickly(t)
	n, text := startNode(t, ""), identity.NewWords()
	desk, laptop, phone, tablet, bob := newDevice(t), newDevice(t), newDevice(t), newDevice(t), startApp(t, "Bob")
	must(0, desk.SetUp("Nora", text, false))(t)
	server := den(t, n, bob, desk)
	chat, inv := must(bob.OpenChat(desk.store.Me()))(t), bob.inviteTo(server)
	bob.write(chat, "hi")
	hears := func(a *testApp, texts ...string) {
		t.Helper()
		eventually(t, "it's there", func() bool { return a.state(chat).Request && slices.Equal(a.chatTexts(chat), texts) })
	}
	hears(desk, "hi")
	desk.shutdown()
	bob.shutdown()

	must(0, laptop.SetUp("Nora", text, true))(t)
	must(laptop.JoinServer(inv))(t)
	for _, a := range []*testApp{phone, tablet} {
		laptop.linksTo(a, n)
		eventually(t, "it shows in the server", func() bool { return a.state(server).Online && a.sent(server) })
	}
	tablet.shutdown()
	bob.start()
	hears(laptop, "hi")
	hears(phone, "hi")
	eventually(t, "nothing is on its way", func() bool { return phone.state(chat).Online && phone.sent(chat) && same(chat, bob, laptop, phone) })
	bob.rests()
	tablet.start()
	hears(tablet, "hi")

	hers := []*testApp{laptop, phone, tablet}
	for _, a := range hers {
		a.shutdown()
	}
	bob.write(chat, "still there?")
	eventually(t, "the node has it", func() bool { return bob.sent(chat) })
	bob.shutdown()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(t)
	defer db.Close()
	must(db.Exec(`DELETE FROM payloads`))(t)
	for _, a := range hers {
		a.start()
	}
	for _, a := range hers {
		eventually(t, "it's in the chat", func() bool { return a.state(chat).Online })
	}
	bob.start()
	for _, a := range hers {
		hears(a, "hi", "still there?")
	}
}

// Alice's desk is only off. She enters her words on a laptop, as that is easier than a code. The two are
// in step once the desk is back, although their friends use another node than the one that every app
// knows, and the laptop has one of its own. That goes for a desk that words brought her back on, too.
func TestWordsInPlaceOfCode(t *testing.T) {
	quickly(t)
	official, n := startNode(t, ""), startNode(t, "")
	publicNodes = []string{official.addr}
	t.Cleanup(func() { publicNodes = nil }) // once the apps have stopped
	for _, back := range []bool{false, true} {
		text := identity.NewWords()
		desk, laptop, bob := newDevice(t), newDevice(t), startApp(t, "Bob")
		must(0, desk.SetUp("Alice", text, back))(t)
		server, other := den(t, n, bob, desk), den(t, n, bob)
		notes := must(desk.OpenChat(desk.store.Me()))(t)
		desk.write(notes, "milk")
		desk.shutdown()
		must(0, laptop.SetUp("Alice", text, true))(t)
		must(0, laptop.AddNode(n.addr))(t)
		must(laptop.JoinServer(bob.inviteTo(server)))(t)
		must(laptop.JoinServer(bob.inviteTo(other)))(t)
		eventually(t, "she knows about the desk", func() bool { return len(laptop.me().Devices) == 2 })
		laptop.rests()
		if v := must(laptop.store.Server(notes))(t); v.Node != "" {
			t.Errorf("both put their notes on a node, she did on %s", v.Node)
		}
		desk.start()
		eventually(t, "what one does, the other does", func() bool { return desk.in(other) && same(notes, desk, laptop) })
		eventually(t, "the notes are on both", func() bool { return slices.Equal(laptop.chatTexts(notes), []string{"milk"}) })
		chat := must(laptop.OpenChat(bob.store.Me()))(t)
		laptop.locked(laptop.shareNews) // there's nothing to say about it yet
		bob.shutdown()                  // or he tells the desk
		laptop.write(chat, "hi")
		eventually(t, "so is a chat", func() bool { return slices.Equal(desk.chatTexts(chat), []string{"hi"}) })
	}
}

// Whoever types something else than their words can still begin as someone new, also if something
// else went wrong. After that, words can't make them someone else.
func TestWrongWords(t *testing.T) {
	a := newDevice(t)
	if err := a.SetUp("Alice", "legal winner", true); err == nil || err.Error() != "it takes 12 words, and these are 2" {
		t.Errorf("these are too few: %v", err)
	}
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(a.dir, "sept-2.db")+"?_pragma=busy_timeout(10000)"))(t)
	defer db.Close()
	must(db.Exec(`CREATE TRIGGER x BEFORE INSERT ON profile BEGIN SELECT RAISE(ABORT, 'disk full'); END`))(t)
	if err := a.SetUp("Alice", identity.NewWords(), false); err == nil || !strings.Contains(err.Error(), "disk full") || len(must(a.store.Servers())(t)) > 0 {
		t.Errorf("something stays of it: %v", err)
	}
	must(db.Exec(`DROP TRIGGER x`))(t)
	if err := a.SetName("Alice"); err != nil || a.me().Key != a.id.Key() || a.store.Me() != a.id.Key() {
		t.Errorf("she is %+v, %v", a.me(), err)
	}
	if err := a.SetUp("Bob", identity.NewWords(), true); err == nil || !strings.Contains(err.Error(), "delete everything") {
		t.Errorf("she would lose who she is: %v", err)
	}
}
