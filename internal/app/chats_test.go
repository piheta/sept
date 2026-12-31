package app

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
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

func (a *testApp) chats() []Server {
	a.t.Helper()
	state, err := a.GetState()
	if err != nil {
		a.t.Fatal(err)
	}
	var out []Server
	for _, s := range state.Servers {
		if s.Peer != "" {
			out = append(out, s)
		}
	}
	return out
}

func (a *testApp) chatWith(b *testApp) (Server, bool) {
	for _, s := range a.chats() {
		if s.Peer == b.store.Me() {
			return s, true
		}
	}
	return Server{}, false
}

func (a *testApp) chatTexts(chat string) []string {
	a.t.Helper()
	messages, err := a.Messages(chat, store.ChatChannel, "", 1000)
	if err != nil {
		a.t.Fatal(err)
	}
	out := []string{}
	for _, m := range messages {
		out = append(out, m.Text)
	}
	return out
}

func (a *testApp) chatPending(chat string) bool {
	a.t.Helper()
	messages, err := a.Messages(chat, store.ChatChannel, "", 1)
	if err != nil || len(messages) == 0 {
		a.t.Fatal("no message", err)
	}
	return messages[0].Pending
}

func (a *testApp) write(chat, text string) {
	a.t.Helper()
	if err := a.Send(chat, store.ChatChannel, text, "", nil); err != nil {
		a.t.Fatal(err)
	}
}

// stored counts what a node keeps for a room.
func (n *testNode) stored(room string) int {
	n.t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?mode=ro")
	if err != nil {
		n.t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM payloads WHERE room = ?`, room).Scan(&count); err != nil {
		n.t.Fatal(err)
	}
	return count
}

func TestPrivateChat(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	eventually(t, "Alice sees Bob", func() bool { return alice.state(server).Members[1].Online })

	dave := must(identity.Load(t.TempDir()))(t).Key()
	if err := alice.store.SetMember(server, dave, "Dave"); err != nil { // with an app from before 0.9
		t.Fatal(err)
	}
	if _, err := alice.OpenChat(dave); err == nil || !strings.HasPrefix(err.Error(), "Dave has to open Sept once") {
		t.Errorf("a chat with someone who couldn't read it: %v", err)
	}
	chat := must(alice.OpenChat(bob.id.Key()))(t)
	if again := must(alice.OpenChat(bob.id.Key()))(t); again != chat {
		t.Error("a second chat with the same person")
	}
	if notes := must(alice.OpenChat(alice.id.Key()))(t); notes == chat {
		t.Error("our own key opens the chat with Bob, not our notes")
	}
	if _, ok := bob.chatWith(alice); ok {
		t.Error("Bob hears of the chat before anything is in it")
	}
	alice.write(chat, "psst")
	eventually(t, "Bob gets a request", func() bool {
		c, ok := bob.chatWith(alice)
		return ok && c.ID == chat && c.Request && slices.Equal(bob.chatTexts(chat), []string{"psst"})
	})
	if c, _ := bob.chatWith(alice); c.Latest == 0 || len(c.Members) != 2 || c.Name != "" || c.Owner {
		t.Errorf("unexpected chat %+v", c)
	}
	if !bob.saw(func(e any) bool { v, ok := e.(NotifyEvent); return ok && v.Chat && v.Request && v.Text == "psst" }) {
		t.Error("Bob wasn't told")
	}
	if c, _ := alice.chatWith(bob); c.Request {
		t.Error("whoever starts a chat has a request")
	}

	bob.write(chat, "what?")
	eventually(t, "Alice gets the answer", func() bool { return slices.Equal(alice.chatTexts(chat), []string{"psst", "what?"}) })
	if c, _ := bob.chatWith(alice); c.Request {
		t.Error("answering leaves the request")
	}
	if len(carol.chats()) != 0 {
		t.Error("Carol knows of the chat")
	}
}

func TestChatWithSomeoneOffline(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	key := bob.id.Key()
	must(bob.OpenChat(alice.id.Key()))(t) // he only had a look
	bob.shutdown()

	chat := must(alice.OpenChat(key))(t)
	alice.write(chat, "call me")
	eventually(t, "the node has it and the knock", func() bool {
		var knocked bool
		alice.locked(func() { knocked = alice.servers[chat].Knocked })
		return !alice.chatPending(chat) && knocked
	})
	alice.shutdown()

	bob.start()
	eventually(t, "Bob finds the request", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"call me"}) })
	bob.write(chat, "later")
	alice.start()
	eventually(t, "Alice finds the answer", func() bool { return slices.Equal(alice.chatTexts(chat), []string{"call me", "later"}) })
}

func TestDecliningChat(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)

	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "buy my stuff")
	eventually(t, "Bob gets a request", func() bool { _, ok := bob.chatWith(alice); return ok })
	if err := bob.DeclineChat(chat); err != nil {
		t.Fatal(err)
	}
	if _, ok := bob.chatWith(alice); ok {
		t.Fatal("the chat is still there")
	}
	if err := bob.DeclineChat(chat); err == nil {
		t.Error("declined twice")
	}

	// Alice tries again, as if she started over.
	alice.locked(func() { alice.servers[chat].Knock, alice.servers[chat].Knocked = server, false })
	alice.write(chat, "really cheap")
	eventually(t, "Alice's knock is on the node", func() bool {
		var knocked bool
		alice.locked(func() { knocked = alice.servers[chat].Knocked })
		return knocked
	})
	bob.shutdown()
	bob.start()
	eventually(t, "Bob is back", func() bool { return bob.state(server).Online })
	time.Sleep(time.Second)
	if _, ok := bob.chatWith(alice); ok {
		t.Error("the chat came back")
	}
}

// Alice and Bob share two servers on two nodes, and each picks another for the chat that both
// start. They end up on the same one: that of whoever wrote first, or the one whose address comes
// first if both had written before they heard of each other.
func TestBothStartingChat(t *testing.T) {
	for _, test := range []struct{ hers, apart bool }{{true, true}, {false, true}, {true, false}, {false, false}} {
		n1, n2 := startNode(t, ""), startNode(t, "")
		if (n1.addr < n2.addr) != test.hers { // Alice picks the first, see OpenChat
			n1, n2 = n2, n1
		}
		alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
		first := must(alice.CreateServer("First", n1.addr))(t)
		second := must(alice.CreateServer("Second", n2.addr))(t)
		joinBy(t, alice, bob, second)
		joinBy(t, alice, bob, first)
		eventually(t, "both see each other", func() bool {
			seen := 0
			for _, pair := range [][2]*testApp{{alice, bob}, {bob, alice}} {
				pair[0].locked(func() {
					for _, id := range []string{first, second} {
						if pair[0].onNode(pair[0].servers[id], pair[1].id.Key()) {
							seen++
						}
					}
				})
			}
			return seen == 4
		})

		ours := must(alice.OpenChat(bob.id.Key()))(t)
		theirs := must(bob.OpenChat(alice.id.Key()))(t)
		if ours != theirs {
			t.Fatal("two ids for one chat")
		}
		want := n1.addr
		if test.apart {
			want = min(n1.addr, n2.addr)
			n1.stop()
			n2.stop()
		}
		alice.write(ours, "hi Bob")
		if !test.apart {
			eventually(t, "Bob has it before he writes", func() bool { return len(bob.chatTexts(ours)) == 1 })
		}
		bob.write(theirs, "hi Alice")
		if test.apart {
			n1.start()
			n2.start()
		}
		eventually(t, "both have both messages", func() bool {
			return len(alice.chatTexts(ours)) == 2 && len(bob.chatTexts(ours)) == 2
		})
		a, _ := alice.chatWith(bob)
		b, _ := bob.chatWith(alice)
		if a.Node != want || b.Node != want {
			t.Errorf("%+v: the chat is on %s and %s, want %s", test, a.Node, b.Node, want)
		}
		if a.Request || b.Request {
			t.Error("a request after writing")
		}
	}
}

// Notes to ourselves stay on this device: nothing goes to the node or to anyone
// else, and nothing waits to be sent, files included.
func TestNotes(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)

	notes := must(alice.OpenChat(alice.id.Key()))(t)
	if again := must(alice.OpenChat(alice.id.Key()))(t); again != notes {
		t.Fatal("a second chat with ourselves")
	}
	alice.write(notes, "buy milk")
	data := randomBytes(300_000)
	file := alice.upload(notes, "list.bin", "application/octet-stream", data)
	if err := alice.Send(notes, store.ChatChannel, "", "", []string{file}); err != nil {
		t.Fatal(err)
	}
	messages := must(alice.Messages(notes, store.ChatChannel, "", 10))(t)
	if len(messages) != 2 || messages[0].Text != "buy milk" || len(messages[1].Files) != 1 {
		t.Fatalf("the notes are %+v", messages)
	}
	for _, m := range messages {
		if m.Pending {
			t.Error("a note waits to be sent")
		}
	}
	f := messages[1].Files[0]
	if _, err := alice.FetchFile(notes, messages[1].ID, 0, true); err != nil {
		t.Fatal(err)
	}
	if got := alice.get(notes, f.ID, f.Type); !bytes.Equal(got.Body.Bytes(), data) {
		t.Error("the file in the notes changed")
	}
	var chat Server
	for _, s := range alice.chats() {
		if s.ID == notes {
			chat = s
		}
	}
	if chat.Peer != alice.id.Key() || !chat.Online || len(chat.Members) != 1 {
		t.Errorf("the notes look like %+v", chat)
	}

	// Whatever went to the node before this has arrived once Bob reads it.
	alice.say(server, "after the notes")
	eventually(t, "Bob reads on", func() bool { return slices.Contains(bob.texts(server), "after the notes") })
	if got := n.stored(notes); got != 0 {
		t.Errorf("the node keeps %d of the notes", got)
	}
	if got := nodePieces(t, n, `SELECT count(*) FROM pieces`); got != 0 {
		t.Errorf("the node has %d pieces of the file", got)
	}
	if len(bob.chats()) != 0 {
		t.Error("Bob heard of the notes")
	}

	alice.shutdown()
	alice.start()
	if got := alice.chatTexts(notes); !slices.Equal(got, []string{"buy milk", ""}) {
		t.Errorf("after a restart the notes are %q", got)
	}
}

// Notes need no server and no node.
func TestNotesAlone(t *testing.T) {
	alice := startApp(t, "Alice")
	notes := must(alice.OpenChat(alice.id.Key()))(t)
	alice.write(notes, "first thought")
	if alice.chatPending(notes) {
		t.Error("a note waits for a node")
	}
	alice.shutdown()
	alice.start()
	if got := alice.chatTexts(notes); !slices.Equal(got, []string{"first thought"}) {
		t.Errorf("after a restart the notes are %q", got)
	}
}

// A chat goes on the node of a server the two share, and the other person reads
// it there before they answer.
func TestChatOnSharedNode(t *testing.T) {
	n := startNode(t, "secret")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", "secret@"+n.addr))(t)
	joinBy(t, alice, bob, server)

	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "hello")
	eventually(t, "Bob reads the request", func() bool {
		c, ok := bob.chatWith(alice)
		return ok && c.Request && c.Online && slices.Equal(bob.chatTexts(chat), []string{"hello"})
	})
	if c, _ := bob.chatWith(alice); c.Node != n.addr {
		t.Errorf("the chat is on %s, want %s", c.Node, n.addr)
	}

	// Whatever token a knock has for the node, Bob uses the one of their server.
	carol := startApp(t, "Carol")
	joinBy(t, alice, carol, server)
	eventually(t, "Carol can write to Bob", func() bool { return carol.reaches(server, bob) && carol.knows(server, bob) })
	other := must(carol.OpenChat(bob.id.Key()))(t)
	carol.locked(func() { carol.servers[other].Knock = "" }) // she knocks herself, below
	carol.write(other, "hi")
	knockAs(t, server, carol, bob, "wrong@"+n.addr)
	eventually(t, "Bob reads Carol's request", func() bool { return slices.Equal(bob.chatTexts(other), []string{"hi"}) })
}

// knockAs tells to about a chat with from on the given node, the way a changed
// app could.
func knockAs(t *testing.T, server string, from, to *testApp, node string) {
	t.Helper()
	knock := from.knock(to, node)
	from.locked(func() { from.relay(from.servers[server], "", knock) })
}

// knock is about the chat that a has with b, or about a new one.
func (a *testApp) knock(b *testApp, node string) packet {
	a.t.Helper()
	inv, err := a.store.Invite(invite.Chat(a.id.Key(), b.id.Key()))
	if err != nil {
		key := must(invite.NewKey(a.id, invite.Chat(a.id.Key(), b.id.Key()), "", 1, time.Now().UnixMilli()))(a.t)
		inv.Key = &key
	}
	inv.Node, inv.Peer, inv.Owner = node, a.id.Key(), a.id.Key()
	data, _ := json.Marshal(inv)
	return packet{Knock: sealKnock(data, map[string][]byte{b.id.Key(): b.id.SealKey()})}
}

// connectedTo tells whether an app has a connection to a node, and whether it is
// logged in there.
func (a *testApp) connectedTo(n *testNode) (linked, online bool) {
	a.locked(func() {
		if l := a.links[n.addr]; l != nil {
			linked, online = true, l.session != ""
		}
	})
	return linked, online
}

// Anyone in a server can knock, and a knock names a node. Nobody can make our app
// connect to a node it doesn't know before we accept their chat, or move a chat
// we have there.
func TestKnockNamingAnotherNode(t *testing.T) {
	n, evil, far := startNode(t, ""), startNode(t, ""), startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	_, port, _ := net.SplitHostPort(n.addr)
	shared := "localhost:" + port // after the others' 127.0.0.1, so that a knock would move a chat
	server := must(alice.CreateServer("The Den", shared))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, mallory, server)
	eventually(t, "everyone is online", func() bool {
		var ok bool
		alice.locked(func() {
			ok = alice.onNode(alice.servers[server], bob.id.Key()) && alice.onNode(alice.servers[server], mallory.id.Key())
		})
		return ok
	})

	for range 2 {
		knockAs(t, server, mallory, alice, evil.addr)
	}
	eventually(t, "Alice gets a request", func() bool { c, ok := alice.chatWith(mallory); return ok && c.Request })
	if linked, _ := alice.connectedTo(evil); linked {
		t.Fatal("Alice's app connects to the node in the knock before she accepts")
	}
	request, _ := alice.chatWith(mallory)
	if _, err := alice.NewFile(request.ID, "cat.txt", "text/plain", 3, 0, 0); request.Asks != evil.addr || err == nil || !strings.Contains(err.Error(), "accept") {
		t.Errorf("asks about %q, a file: %v", request.Asks, err)
	}
	if v := must(alice.store.Server(request.ID))(t); v.Owner != "" {
		t.Error("Mallory owns the chat")
	}
	if err := alice.AcceptChat(request.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "accepting connects", func() bool { _, online := alice.connectedTo(evil); return online })
	told := 0
	alice.notified(func(e NotifyEvent) bool {
		if e.Request && e.Name == "Mallory" {
			told++
		}
		return false
	})
	if told != 1 {
		t.Errorf("Alice was told %d times about the request", told)
	}

	// Bob and Alice have a chat on the node of their server.
	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "hi")
	eventually(t, "Bob has it", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"hi"}) })
	knockAs(t, server, bob, alice, far.addr)
	asked := func() bool {
		c, _ := alice.chatWith(bob)
		return c.Asks == far.addr && c.Node == shared && !c.Request
	}
	eventually(t, "Alice is asked about the other node", asked)
	if linked, _ := alice.connectedTo(far); linked {
		t.Error("a knock moved the chat to another node by itself")
	}
	if !alice.notified(func(e NotifyEvent) bool { return e.Name == "Bob" && strings.Contains(e.Text, "node") }) {
		t.Error("nobody told Alice about the other node")
	}
	// What the two wrote is safe, whatever she answers and whenever.
	if err := alice.DeclineChat(chat); err == nil {
		t.Error("a chat that Alice wrote in can be declined")
	}
	alice.shutdown()
	alice.start()
	if !asked() {
		t.Error("Alice isn't asked any more after a restart")
	}
	if err := alice.AcceptChat(chat); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the chat moves", func() bool {
		c, _ := alice.chatWith(bob)
		_, online := alice.connectedTo(far)
		return online && c.Asks == "" && c.Node == far.addr
	})
	if texts := alice.chatTexts(chat); !slices.Equal(texts, []string{"hi"}) {
		t.Errorf("Alice has %q", texts)
	}
}

// Alice's app closes before it noted how far it had read, so it gets its own knock from the
// node again. That isn't Bob's answer.
func TestOwnKnockAgain(t *testing.T) {
	n, far := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	_, port, _ := net.SplitHostPort(n.addr)
	server := must(alice.CreateServer("Den", "localhost:"+port))(t)
	joinBy(t, alice, bob, server)
	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "hi")
	eventually(t, "Bob has it", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"hi"}) })
	asked := func() bool { c, _ := alice.chatWith(bob); return c.Asks == far.addr }
	eventually(t, "Alice is asked about Bob's node", func() bool {
		knockAs(t, server, bob, alice, far.addr)
		return asked()
	})
	alice.locked(func() {
		alice.servers[server].Cursor = 0
		alice.saveCursor(alice.servers[server])
	})
	alice.shutdown()
	alice.start()
	eventually(t, "Alice has read everything", func() (ok bool) {
		alice.locked(func() { ok = alice.servers[server].caughtUp })
		return ok
	})
	if !asked() {
		t.Error("Alice isn't asked any more")
	}
}

// Mallory knocks as if she was Bob, with a key of hers. It doesn't help to say that it's his.
func TestKnockAsSomeoneElse(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	key := must(invite.NewKey(mallory.id, invite.Chat(alice.id.Key(), bob.id.Key()), "", 1, time.Now().UnixMilli()))(t)
	for _, by := range []*testApp{mallory, bob} {
		key.By = by.id.Key()
		data := must(json.Marshal(invite.Invite{Node: n.addr, Peer: bob.id.Key(), Key: &key}))(t)
		knock := sealKnock(data, map[string][]byte{alice.id.Key(): alice.id.SealKey()})
		alice.locked(func() { alice.knockedAt(alice.servers[server], *knock) })
		if len(alice.chats()) > 0 {
			t.Error("Alice has a chat that Bob didn't start")
		}
	}
}

// Someone who names our own node in a knock doesn't learn its token from us.
func TestKnockNamingOwnNode(t *testing.T) {
	own, n := startNode(t, "secret"), startNode(t, "")
	alice, mallory := startApp(t, "Alice"), startApp(t, "Mallory")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, mallory, server)
	if err := alice.store.SetNodes(store.Nodes{List: []string{"secret@" + own.addr}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Mallory sees Alice", func() bool {
		var ok bool
		mallory.locked(func() { ok = mallory.onNode(mallory.servers[server], alice.id.Key()) })
		return ok
	})
	knockAs(t, server, mallory, alice, "guess@"+own.addr)
	eventually(t, "Alice gets a request", func() bool { _, ok := alice.chatWith(mallory); return ok })
	request, _ := alice.chatWith(mallory)
	if request.Asks != "" {
		t.Errorf("Alice is asked about %s, her own node", request.Asks)
	}
	eventually(t, "Alice connects with her own token", func() bool {
		var online bool
		alice.locked(func() {
			l := alice.links["secret@"+own.addr]
			online = l != nil && l.session != ""
		})
		return online
	})
	alice.write(request.ID, "who is this?")

	// Alice's app answers this one with where the chat is.
	knockAs(t, server, mallory, alice, "localhost:9")
	eventually(t, "Mallory hears where the chat is", func() bool { _, ok := mallory.chatWith(alice); return ok })
	if chat, err := mallory.store.Server(request.ID); err != nil || chat.Node != "guess@"+own.addr {
		t.Errorf("Mallory was told %q, %v", chat.Node, err)
	}
}

// A message that the node couldn't store is as new as any other.
func TestMessageThatWasNotStored(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	n.stop()
	alice.say(server, "hi there")
	entries, _, err := alice.store.Unsent(server, 50)
	if err != nil || len(entries) == 0 {
		t.Fatalf("%d entries, %v", len(entries), err)
	}
	bob.locked(func() {
		s := bob.servers[server]
		bob.message(s, proto.Message{Room: server, From: "someone", Data: s.seal(packet{Entries: entries})})
	})
	if !bob.notified(func(e NotifyEvent) bool { return e.Text == "hi there" }) {
		t.Error("nobody told Bob about the message")
	}
}

// Alice starts a chat on a node that Bob has left, while he starts it on another.
// He decides whether to use it, and then both have everything.
func TestStartingChatOnLeftNode(t *testing.T) {
	left, n := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	_, port, _ := net.SplitHostPort(n.addr)
	old := must(alice.CreateServer("Old", left.addr))(t)
	den := must(alice.CreateServer("The Den", "localhost:"+port))(t) // after the other's 127.0.0.1
	joinBy(t, alice, bob, old)
	joinBy(t, alice, bob, den)
	a, b := alice.id.Key(), bob.id.Key()
	if err := bob.LeaveServer(old); err != nil {
		t.Fatal(err)
	}
	bob.shutdown()
	eventually(t, "Alice sees that Bob is gone", func() bool {
		var ok bool
		alice.locked(func() { ok = !alice.onNode(alice.servers[den], b) })
		return ok
	})
	chat := must(alice.OpenChat(b))(t)
	alice.write(chat, "hi Bob")
	alice.shutdown()

	bob.start()
	must(bob.OpenChat(a))(t)
	bob.write(chat, "hi Alice")
	alice.start()
	eventually(t, "Bob is asked about Alice's node", func() bool {
		c, _ := bob.chatWith(alice)
		return c.Asks == left.addr && !c.Request
	})
	if err := bob.AcceptChat(chat); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both have both messages", func() bool {
		return len(alice.chatTexts(chat)) == 2 && len(bob.chatTexts(chat)) == 2
	})
}

// A chat reaches its node the way a server that the two share does, whatever old
// tokens are around.
func TestChatWithOldTokens(t *testing.T) {
	n := startNode(t, "new")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", "new@"+n.addr))(t)
	joinBy(t, alice, bob, server)
	if err := bob.store.SetNodes(store.Nodes{List: []string{"old@" + n.addr}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Alice sees Bob", func() bool {
		var ok bool
		alice.locked(func() { ok = alice.onNode(alice.servers[server], bob.id.Key()) })
		return ok
	})
	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.locked(func() { alice.servers[chat].Node = "old@" + n.addr }) // what her knock says
	alice.write(chat, "hi")
	eventually(t, "Bob has it", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"hi"}) })
}

// Bob writes to Carol while she is offline. The server moves to another node, and the
// old one is gone before she is back.
func TestKnockMovesAlong(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("Den", old.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	eventually(t, "Bob can write to Carol", func() bool { return bob.reaches(server, carol) && bob.knows(server, carol) })
	key := carol.id.Key()
	carol.shutdown()
	chat := must(bob.OpenChat(key))(t)
	bob.write(chat, "for Carol")
	knocked := func() (ok bool) {
		bob.locked(func() { ok = bob.servers[chat].Knocked })
		return ok
	}
	eventually(t, "the knock is on the node", knocked)
	alice.move(server, next)
	eventually(t, "both moved", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	eventually(t, "the knock is on the new node", knocked)
	fresh := alice.inviteTo(server)
	old.stop()
	bob.shutdown()
	carol.start()
	must(carol.JoinServer(fresh))(t)
	eventually(t, "Carol hears that Bob wrote", func() bool { return len(carol.chats()) == 1 })
}

// oldChat makes one as it was up to 0.8, when its secret came from the two people's keys, and so
// did its id. With ourselves, those are our notes. An app that runs doesn't see it yet.
func (a *testApp) oldChat(peer, node string, texts ...string) string {
	a.t.Helper()
	me := a.id.Key()
	secret := sha256.Sum256([]byte(min(me, peer) + max(me, peer))) // both computed the same
	id, _, err := a.store.Take(invite.Invite{Node: node, Secret: secret[:], Peer: peer}, false)
	for _, text := range texts {
		_, err2 := a.store.Append(id, store.Entry{Kind: store.KindText, Channel: store.ChatChannel, Name: "x", Text: text})
		err = errors.Join(err, err2)
	}
	if err != nil {
		a.t.Fatal(err)
	}
	return id
}

// Alice has a chat with Bob from before. Dave said no to hers back then, and now he writes to
// her, and to Bob, who only had a look at theirs. Carol hasn't heard yet that Alice wrote to her,
// had a look as well, and is the last to get this version.
func TestChatsFromBefore(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
	server := den(t, n, alice, bob, dave)
	me := alice.id.Key()
	withBob, withCarol := alice.oldChat(bob.id.Key(), n.addr, "one", "two"), alice.oldChat(carol.id.Key(), n.addr, "are you there?")
	withDave := alice.oldChat(dave.id.Key(), n.addr, "hi Dave")
	bob.oldChat(me, n.addr, "three")
	must(0, alice.store.SetKnock(withCarol, server, false))(t)
	must(0, bob.store.SetKnock(bob.oldChat(dave.id.Key(), n.addr), server, false))(t)
	must(0, carol.store.SetKnock(carol.oldChat(me, n.addr), server, false))(t)
	alice.shutdown()
	bob.shutdown()
	eventually(t, "Dave can write to Alice", func() bool { return len(must(dave.store.Seals(store.Server{ID: server, Peer: me}))(t)) > 0 })
	soon := must(dave.OpenChat(me))(t)
	eventually(t, "Dave is in his chat", func() bool { return dave.state(soon).Online })
	picture := randomBytes(200_000)
	if err := dave.Send(soon, store.ChatChannel, "hi Alice", "", []string{dave.upload(soon, "cat.bin", "application/octet-stream", picture)}); err != nil {
		t.Fatal(err)
	}

	alice.start()
	bob.start()
	hasKey := func(chat string, other *testApp) {
		eventually(t, "the chat has a key of its own", func() bool {
			_, ok := other.chatWith(alice)
			return ok && other.state(chat).ID != "" && together(chat, 1, alice, other)
		})
	}
	hasKey(withBob, bob)
	hasKey(withDave, dave)
	eventually(t, "Bob and Alice have it all", func() bool { return len(alice.chatTexts(withBob)) == 3 && len(bob.chatTexts(withBob)) == 3 })
	alice.write(withBob, "four")
	eventually(t, "it goes on", func() bool { return slices.Contains(bob.chatTexts(withBob), "four") })
	hi := must(dave.OpenChat(bob.id.Key()))(t)
	dave.write(hi, "hi Bob")
	eventually(t, "Bob gets it", func() bool { return slices.Equal(bob.chatTexts(hi), []string{"hi Bob"}) })
	alice.rests()
	joinBy(t, alice, carol, server)
	hasKey(withCarol, carol)
	eventually(t, "Carol gets hers", func() bool { return slices.Equal(carol.chatTexts(withCarol), []string{"are you there?"}) })
	if !carol.state(withCarol).Request || dave.state(withDave).Request {
		t.Error("only Dave has written")
	}
	eventually(t, "Alice and Dave read each other", func() bool {
		return slices.Equal(alice.chatTexts(withDave), []string{"hi Dave", "hi Alice"}) && slices.Equal(dave.chatTexts(withDave), []string{"hi Dave", "hi Alice"})
	})
	message := must(alice.Messages(withDave, store.ChatChannel, "", 1))(t)[0]
	eventually(t, "Alice gets Dave's file", func() bool { _, err := alice.FetchFile(withDave, message.ID, 0, true); return err == nil })
	if got := must(os.ReadFile(alice.files.path(withDave, message.Files[0].ID)))(t); !bytes.Equal(got, picture) {
		t.Error("the file changed")
	}
}

// Bob has two devices. Either finds a chat that Alice started while both were off, on its own.
// The one that he removes doesn't get anything new.
func TestChatWithTwoDevices(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, desk, phone := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t)
	server := den(t, n, alice, desk)
	desk.linksTo(phone, n)
	eventually(t, "Alice knows both", func() bool { return alice.knowsDevice(server, desk) && alice.knowsDevice(server, phone) })
	me := desk.store.Me()
	for _, a := range []*testApp{desk, phone} {
		must(a.OpenChat(alice.id.Key()))(t) // he only had a look
	}
	desk.shutdown()
	phone.shutdown()

	chat := must(alice.OpenChat(me))(t)
	alice.write(chat, "hello")
	eventually(t, "the node has it", func() (ok bool) {
		alice.locked(func() { ok = alice.servers[chat].Knocked })
		return ok && alice.sent(chat)
	})
	alice.shutdown()
	desk.start()
	eventually(t, "the desk has it", func() bool { return slices.Equal(desk.chatTexts(chat), []string{"hello"}) })
	desk.write(chat, "from the desk")
	eventually(t, "it's sent", func() bool { return desk.sent(chat) && desk.sent(must(desk.OpenChat(me))(t)) })
	desk.shutdown()
	alice.start()
	alice.write(chat, "nice")
	eventually(t, "that is sent, too", func() bool { return alice.sent(chat) })
	alice.shutdown()
	phone.start()
	eventually(t, "the phone has it all", func() bool { return slices.Equal(phone.chatTexts(chat), []string{"hello", "from the desk", "nice"}) })
	if unread := phone.state(chat).Channels[0].Unread; unread != 1 {
		t.Errorf("%d unread, but he answered the first on his desk", unread)
	}

	alice.start()
	desk.start()
	eventually(t, "all are there", func() bool { return same(chat, alice, desk, phone) })
	was := alice.keyOf(chat).N
	desk.removes(phone)
	eventually(t, "they go on without the phone", func() bool {
		return alice.keyOf(chat).N > was && same(chat, alice, desk) && !same(chat, alice, phone)
	})
	alice.write(chat, "just us")
	eventually(t, "the desk reads on", func() bool { return slices.Contains(desk.chatTexts(chat), "just us") })
	phone.write(chat, "me again")
	late := phone.dated(chat, time.Now(), store.Entry{Kind: store.KindText, Channel: store.ChatChannel, Name: "Bob", Text: "me again"})
	if _, fresh, err := alice.store.Receive(chat, late); fresh || err != nil {
		t.Errorf("a changed app can still write: %v %v", fresh, err)
	}
	if slices.Contains(phone.chatTexts(chat), "just us") || slices.Contains(alice.chatTexts(chat), "me again") {
		t.Error("the phone is still in the chat")
	}
}

// A stolen phone of Bob's takes Alice to another room, where he isn't. She tells him the way in the server
// that they share. It takes her on to the next one, and he removes it. That ends well, too, although each
// has told the other the way before.
func TestLosingEachOther(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, desk, phone, carol := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t), startApp(t, "Carol")
	server := den(t, n, carol, alice, desk)
	desk.linksTo(phone, n)
	eventually(t, "Alice knows both", func() bool { return alice.knowsDevice(server, desk) && alice.knowsDevice(server, phone) })
	carol.shutdown() // or the server gets a new key, too
	chat := must(desk.OpenChat(alice.id.Key()))(t)
	desk.write(chat, "hello")
	eventually(t, "all have it", func() bool { return len(alice.chatTexts(chat)) == 1 && len(phone.chatTexts(chat)) == 1 })

	theft := func(n int) store.Signed {
		key := must(invite.NewKey(phone.id, chat, "", n, time.Now().Add(-time.Hour).UnixMilli()))(t)
		box := must(identity.SealFor(alice.id.SealKey(), fmt.Sprintf("sept-key-v2 %s %d", chat, n), key.Secret))(t)
		key.Secret = nil
		return phone.dated(chat, time.UnixMilli(key.At), store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Key: key, Copies: map[string][]byte{alice.id.Key(): box}}})
	}
	first, second, stolen := theft(1000), theft(2000), phone.id.Key()
	phone.shutdown()
	alice.locked(func() { alice.accept(alice.servers[chat], []store.Signed{first}, false) })
	eventually(t, "Bob comes along", func() bool { return same(chat, alice, desk) && desk.keyOf(chat).N == 1000 })
	alice.locked(func() { alice.accept(alice.servers[chat], []store.Signed{second}, false) })
	must(0, desk.RemoveDevices([]string{stolen}))(t)
	eventually(t, "they find each other", func() bool { return same(chat, alice, desk) && alice.keyOf(chat).By == desk.id.Key() })
	alice.write(chat, "there you are")
	eventually(t, "Bob reads it", func() bool { return slices.Contains(desk.chatTexts(chat), "there you are") })
}

// Mallory has the keys of a chat of two others. That doesn't make her one of them.
func TestStrangerInChat(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Bob")
	den(t, n, alice, bob, mallory)
	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "just us")
	eventually(t, "Bob has it", func() bool { return len(bob.chatTexts(chat)) == 1 && same(chat, alice, bob) })

	hers := mallory.lurkIn(n, must(alice.store.Server(chat))(t))
	hers.ask(alice.id.Key())
	hers.say(packet{Entries: []store.Signed{mallory.dated(chat, time.Now(), store.Entry{Kind: store.KindText, Channel: store.ChatChannel, Name: "Bob", Text: "it's me, Bob"})}})
	alice.write(chat, "still us")
	eventually(t, "Bob goes on", func() bool { return len(bob.chatTexts(chat)) >= 2 })
	time.Sleep(200 * time.Millisecond)
	for _, a := range []*testApp{alice, bob} {
		if got := a.chatTexts(chat); !slices.Equal(got, []string{"just us", "still us"}) {
			t.Errorf("the chat says %q", got)
		}
		if m := a.state(chat).Members; len(m) != 2 {
			t.Errorf("%d people are in it", len(m))
		}
	}
	hers.mu.Lock()
	defer hers.mu.Unlock()
	if slices.ContainsFunc(hers.packets, func(p packet) bool { return p.Answer || len(p.IDs) > 0 }) {
		t.Error("they answer her")
	}
}

// Alice and Mallory have a chat. Eve didn't answer Alice yet. Both change their app, and say that they have
// another chat with her, of the kind from before 0.9, on a node of theirs. That doesn't take the place of
// what two people wrote. And although Alice wrote to Eve first, her app doesn't go there by itself.
func TestKnockWithAnotherChat(t *testing.T) {
	quickly(t)
	n, evil := startNode(t, ""), startNode(t, "")
	alice, mallory, eve := startApp(t, "Alice"), startApp(t, "Mallory"), startApp(t, "Eve")
	server := den(t, n, alice, mallory, eve)
	eventually(t, "Alice can write to both", func() bool { return alice.knowsDevice(server, mallory) && alice.knowsDevice(server, eve) })
	chat := must(alice.OpenChat(mallory.id.Key()))(t)
	alice.write(chat, "hi")
	eventually(t, "Mallory reads it", func() bool { return len(mallory.chatTexts(chat)) == 1 })
	mallory.write(chat, "hi Alice")
	eventually(t, "Alice has the answer", func() bool { return len(alice.chatTexts(chat)) == 2 })
	knocks := func(from *identity.Identity) (id string) {
		inv := invite.Invite{Node: evil.addr, Secret: invite.NewSecret(), Peer: from.Key()}
		id = inv.Server(alice.id.Key())
		key := must(invite.NewKey(from, id, "", 1, time.Now().UnixMilli()))(t)
		inv.Key = &key
		knock := sealKnock(must(json.Marshal(inv))(t), map[string][]byte{alice.id.Key(): alice.id.SealKey()})
		alice.locked(func() { alice.knockedAt(alice.servers[server], *knock) })
		return id
	}

	alice.locked(func() { alice.setKnock(alice.servers[chat], server, false) }) // as after a knock with another key
	knocks(mallory.id)
	if got := alice.chatTexts(chat); !slices.Equal(got, []string{"hi", "hi Alice"}) {
		t.Errorf("Alice has %q left", got)
	}

	her := eve.id
	eve.shutdown()
	alice.write(must(alice.OpenChat(her.Key()))(t), "hi Eve")
	other := knocks(her)
	if s := alice.state(other); s.Asks != evil.addr || !slices.Equal(alice.chatTexts(other), []string{"hi Eve"}) {
		t.Errorf("Alice is asked about %q, and has %q", s.Asks, alice.chatTexts(other))
	}
	if linked, _ := alice.connectedTo(evil); linked {
		t.Error("Alice's app goes to a node that she doesn't use")
	}
}
