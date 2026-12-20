package app

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
	"time"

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
