package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
		if s.Peer == b.id.Key() {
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
	eventually(t, "the node forgets what both have", func() bool { return n.stored(chat) == 0 })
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

func TestChatWithoutNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).NodeUp && !bob.state(server).NodeUp })

	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "just us")
	eventually(t, "it arrives without a node", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"just us"}) })
	eventually(t, "Alice knows it arrived", func() bool { return !alice.chatPending(chat) })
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
	eventually(t, "Bob is back", func() bool { return bob.state(server).NodeUp })
	time.Sleep(time.Second)
	if _, ok := bob.chatWith(alice); ok {
		t.Error("the chat came back")
	}
}

// Someone near hears that we declined, and stops writing to us there.
func TestDecliningChatNearby(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)

	chat := must(alice.OpenChat(bob.id.Key()))(t)
	alice.write(chat, "buy my stuff")
	eventually(t, "they are near in the chat", func() bool { return alice.isNear(chat, bob) && bob.isNear(chat, alice) })
	if err := bob.DeclineChat(chat); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Alice hears of it", func() bool { return !alice.isNear(chat, bob) })
	if !alice.isNear(server, bob) {
		t.Error("they aren't near in their server any more")
	}
}

// Alice and Bob share two servers on two nodes, and each picks another for the
// chat that both start at the same time. They end up on the same one.
func TestBothStartingChat(t *testing.T) {
	n1, n2 := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	first := must(alice.CreateServer("First", n1.addr))(t)
	second := must(alice.CreateServer("Second", n2.addr))(t)
	joinBy(t, alice, bob, second)
	joinBy(t, alice, bob, first)
	eventually(t, "both see each other", func() bool {
		var ok bool
		alice.locked(func() { ok = alice.servers[first].onNode(bob.id.Key()) && alice.servers[second].onNode(bob.id.Key()) })
		return ok
	})

	ours := must(alice.OpenChat(bob.id.Key()))(t)
	theirs := must(bob.OpenChat(alice.id.Key()))(t)
	if ours != theirs {
		t.Fatal("two ids for one chat")
	}
	alice.write(ours, "hi Bob")
	bob.write(theirs, "hi Alice")
	eventually(t, "both have both messages", func() bool {
		return len(alice.chatTexts(ours)) == 2 && len(bob.chatTexts(ours)) == 2
	})
	a, _ := alice.chatWith(bob)
	b, _ := bob.chatWith(alice)
	want := min(n1.addr, n2.addr)
	if a.Node != want || b.Node != want {
		t.Errorf("the chat is on %s and %s, want %s", a.Node, b.Node, want)
	}
	if a.Request || b.Request {
		t.Error("a request after writing")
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
	if err := alice.FetchFile(notes, messages[1].ID, 0); err != nil {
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
		return ok && c.Request && c.NodeUp && slices.Equal(bob.chatTexts(chat), []string{"hello"})
	})
	if c, _ := bob.chatWith(alice); c.Node != n.addr {
		t.Errorf("the chat is on %s, want %s", c.Node, n.addr)
	}

	// Whatever token a knock has for the node, Bob uses the one of their server.
	carol := startApp(t, "Carol")
	joinBy(t, alice, carol, server)
	eventually(t, "Carol knows Bob", func() bool { return must(carol.store.NameOf(server, bob.id.Key()))(t) != "" })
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
	from.locked(func() {
		keys, _, err := from.pair(to.id.Key())
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(knockData{Node: node})
		from.relay(from.servers[server], "", packet{Knock: &chatKnock{Tag: keys.Knock(), Data: keys.Seal(data)}})
	})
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
			ok = alice.servers[server].onNode(bob.id.Key()) && alice.servers[server].onNode(mallory.id.Key())
		})
		return ok
	})

	knockAs(t, server, mallory, alice, evil.addr)
	eventually(t, "Alice gets a request", func() bool { c, ok := alice.chatWith(mallory); return ok && c.Request })
	if linked, _ := alice.connectedTo(evil); linked {
		t.Fatal("Alice's app connects to the node in the knock before she accepts")
	}
	request, _ := alice.chatWith(mallory)
	if _, err := alice.NewFile(request.ID, "cat.txt", "text/plain", 3, 0, 0); request.Asks != evil.addr || err == nil || !strings.Contains(err.Error(), "accept") {
		t.Errorf("asks about %q, a file: %v", request.Asks, err)
	}
	if !alice.notified(func(e NotifyEvent) bool { return e.Request && e.Name == "Mallory" }) {
		t.Error("nobody told Alice about the request")
	}
	if err := alice.AcceptChat(request.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "accepting connects", func() bool { _, online := alice.connectedTo(evil); return online })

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
		mallory.locked(func() { ok = mallory.servers[server].onNode(alice.id.Key()) })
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
		alice.locked(func() { ok = !alice.servers[den].onNode(b) })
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
		alice.locked(func() { ok = alice.servers[server].onNode(bob.id.Key()) })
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
	eventually(t, "Bob knows Carol", func() bool { return bob.knows(server, carol) })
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
	fresh := must(alice.Invite(server))(t)
	old.stop()
	bob.shutdown()
	carol.start()
	must(carol.JoinServer(fresh))(t)
	eventually(t, "Carol hears that Bob wrote", func() bool { return len(carol.chats()) == 1 })
}
