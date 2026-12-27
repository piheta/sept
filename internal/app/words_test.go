package app

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
)

// Alice saved her words, and loses her devices. Bob, who has no words, throws someone out
// meanwhile. On a new computer she is the same person again, without asking anyone. With new
// invites her server is hers, their chat comes back, and she throws out what she lost. Her tablet
// was off all the time. It turns up before that, and knows the way to everything, or after it.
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
			must(0, laptop.RenameServer(server, "The Lair"))(t)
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
				tablet.start()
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
