package app

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/node"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/sfu"
	"github.com/piheta/sept/internal/store"
)

// testNode is a real node on a fixed port, so it can be stopped and started.
type testNode struct {
	t     *testing.T
	addr  string
	dir   string
	token string
	media *sfu.SFU // nil if it doesn't carry calls
	stop  func()
}

func startNode(t *testing.T, token string) *testNode {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &testNode{t: t, addr: l.Addr().String(), dir: t.TempDir(), token: token}
	l.Close()
	n.start()
	t.Cleanup(func() { n.stop() })
	return n
}

func (n *testNode) start() {
	n.t.Helper()
	l, err := net.Listen("tcp", n.addr)
	if err != nil {
		n.t.Fatal(err)
	}
	h, err := node.New(node.Config{Dir: n.dir, Token: n.token, SFU: n.media})
	if err != nil {
		n.t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(l)
	n.stop = sync.OnceFunc(func() { srv.Close(); h.Close() })
}

type testApp struct {
	*App
	t   *testing.T
	dir string

	mu     sync.Mutex
	events []any
}

func startApp(t *testing.T, name string) *testApp {
	t.Helper()
	a := &testApp{t: t, dir: t.TempDir()}
	a.start()
	if err := a.SetName(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if a.App != nil {
			a.App.Close()
		}
	})
	return a
}

// CreateServer puts the server on a node of our own.
func (a *testApp) CreateServer(name, node string) (string, error) {
	if err := a.store.SetNodes(store.Nodes{}); err != nil {
		return "", err
	}
	if err := a.AddNode(node); err != nil {
		return "", err
	}
	return a.App.CreateServer(name)
}

func (a *testApp) start() {
	a.t.Helper()
	var err error
	if a.App, err = New(a.dir, func(_ string, data any) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.events = append(a.events, data)
	}); err != nil {
		a.t.Fatal(err)
	}
	if err := a.Start(); err != nil {
		a.t.Fatal(err)
	}
}

// notified tells whether there was a notification like that.
func (a *testApp) notified(like func(NotifyEvent) bool) bool {
	return a.saw(func(event any) bool {
		e, ok := event.(NotifyEvent)
		return ok && like(e)
	})
}

func (a *testApp) shutdown() {
	a.t.Helper()
	if err := a.App.Close(); err != nil {
		a.t.Fatal(err)
	}
	a.App = nil
}

// locked runs f while holding the app's own lock.
func (a *testApp) locked(f func()) {
	a.App.mu.Lock()
	defer a.App.mu.Unlock()
	f()
}

func (a *testApp) saw(match func(any) bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.ContainsFunc(a.events, match)
}

// rests waits until an app has made the keys that it has to, and told our other devices.
func (a *testApp) rests() {
	a.t.Helper()
	eventually(a.t, "nothing is left to do", func() (ok bool) {
		a.locked(func() { ok = !a.renewing })
		return ok
	})
}

func (a *testApp) state(server string) Server {
	a.t.Helper()
	state, err := a.GetState()
	if err != nil {
		a.t.Fatal(err)
	}
	for _, s := range state.Servers {
		if s.ID == server {
			return s
		}
	}
	return Server{}
}

func (a *testApp) knows(server string, b *testApp) bool {
	return slices.ContainsFunc(a.state(server).Members, func(m Member) bool { return m.Key == b.store.Me() })
}

// onDisk counts how often a text is in the files of an app.
func (a *testApp) onDisk(text string) (count int) {
	a.t.Helper()
	if err := filepath.WalkDir(a.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) == ".db-shm" { // Windows locks that one
			return err
		}
		data, err := os.ReadFile(path)
		count += bytes.Count(data, []byte(text))
		return err
	}); err != nil {
		a.t.Fatal(err)
	}
	return count
}

func (a *testApp) general(server string) string {
	for _, c := range a.state(server).Channels {
		if c.Name == "general" {
			return c.ID
		}
	}
	return ""
}

func (a *testApp) texts(server string) []string {
	a.t.Helper()
	messages, err := a.Messages(server, a.general(server), "", 1000)
	if err != nil {
		a.t.Fatal(err)
	}
	out := []string{}
	for _, m := range messages {
		out = append(out, m.Text)
	}
	return out
}

func (a *testApp) say(server, text string) {
	a.t.Helper()
	if err := a.Send(server, a.general(server), text, "", nil); err != nil {
		a.t.Fatal(err)
	}
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	within(t, 15*time.Second, what, ok)
}

func within(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

// inviteTo returns a link to a server, and pass one to an invite that someone may have changed.
func (a *testApp) inviteTo(server string) string {
	a.t.Helper()
	return must(a.Invite(server, false))(a.t).Link
}

func (a *testApp) pass(inv invite.Invite) string {
	a.t.Helper()
	return must(a.leaveInvite(inv, false))(a.t).Link
}

func joinBy(t *testing.T, host, guest *testApp, server string) {
	t.Helper()
	if id := must(guest.JoinServer(host.inviteTo(server)))(t); id != server {
		t.Fatalf("joined %s, want %s", id, server)
	}
	eventually(t, "the new member sees the channels", func() bool { return guest.general(server) != "" })
	if host.state(server).Online {
		eventually(t, "the other can write to them", func() bool { return host.reaches(server, guest) })
	}
}

// reaches tells whether a could seal something for b, whom a met in a server.
func (a *testApp) reaches(server string, b *testApp) bool {
	return len(must(a.store.Seals(store.Server{ID: server, Peer: b.store.Me()}))(a.t)) > 0
}

func TestConversation(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)

	alice.say(server, "hello")
	eventually(t, "the message arrives", func() bool { return slices.Equal(bob.texts(server), []string{"hello"}) })
	hello := must(bob.Messages(server, bob.general(server), "", 1))(t)[0]
	if hello.Name != "Alice" || hello.Pending {
		t.Errorf("unexpected message %+v", hello)
	}
	if !bob.saw(func(e any) bool { n, ok := e.(NotifyEvent); return ok && n.Text == "hello" && n.Name == "Alice" }) {
		t.Error("Bob was not notified")
	}
	if err := bob.Edit(server, hello.ID, "hijacked"); err == nil {
		t.Error("Bob could edit Alice's message")
	}

	if err := errors.Join(
		bob.Send(server, bob.general(server), "hi yourself", hello.ID, nil),
		bob.React(server, hello.ID, "KEKW", true),
		alice.Edit(server, hello.ID, "hello there"),
		bob.Typing(server, bob.general(server)),
		alice.EditServer(server, "The Lair", ""),
	); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both see the same conversation", func() bool {
		for _, a := range []*testApp{alice, bob} {
			m := must(a.Messages(server, a.general(server), "", 10))(t)
			if len(m) != 2 || m[0].Text != "hello there" || m[0].Edited == 0 || len(m[0].Reactions) != 1 ||
				m[1].Reply == nil || m[1].Reply.Text != "hello there" || a.state(server).Name != "The Lair" {
				return false
			}
		}
		return true
	})
	eventually(t, "Alice sees Bob typing", func() bool {
		return alice.saw(func(e any) bool { v, ok := e.(TypingEvent); return ok && v.Key == bob.id.Key() })
	})
	if err := bob.EditServer(server, "Bob's", ""); err == nil {
		t.Error("a member could rename the server")
	}

	online := func(a *testApp, name string) bool {
		for _, m := range a.state(server).Members {
			if m.Name == name {
				return m.Online
			}
		}
		return false
	}
	if !online(alice, "Bob") || !online(bob, "Alice") {
		t.Error("members should see each other online")
	}
	if err := bob.SetName("Robert"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a new name reaches others", func() bool { return online(alice, "Robert") })
	if err := bob.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	eventually(t, "leaving shows as offline", func() bool { return !online(alice, "Robert") })
	if len(must(bob.GetState())(t).Servers) != 0 {
		t.Error("the server is still listed after leaving")
	}
}

// The two are never online at the same time.
func TestDeliveryToOfflineMembers(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	bob.shutdown()

	for _, text := range []string{"one", "two", "three"} {
		alice.say(server, text)
	}
	eventually(t, "the node has everything", func() bool {
		m := must(alice.Messages(server, alice.general(server), "", 10))(t)
		return !slices.ContainsFunc(m, func(m Message) bool { return m.Pending })
	})
	alice.shutdown()

	bob.start()
	eventually(t, "the messages were waiting", func() bool {
		return slices.Equal(bob.texts(server), []string{"one", "two", "three"})
	})
	if unread := bob.state(server).Channels[0].Unread; unread != 3 {
		t.Errorf("unread = %d, want 3", unread)
	}
}

func TestWritingWhileDisconnected(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)

	n.stop()
	eventually(t, "Alice notices", func() bool { return !alice.state(server).Online })
	alice.say(server, "anyone there?")
	if m := must(alice.Messages(server, alice.general(server), "", 1))(t); !m[0].Pending {
		t.Error("the message should be pending")
	}

	n.start()
	eventually(t, "the message is sent after reconnecting", func() bool {
		m := must(alice.Messages(server, alice.general(server), "", 1))(t)
		return !m[0].Pending && slices.Equal(bob.texts(server), []string{"anyone there?"})
	})
}

// If a node loses its data, members restore history from each other. What was taken back more
// than a month ago isn't in there.
func TestHistoryFromOtherMembers(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	long := strings.Repeat("long message ", 500)
	var want []string
	for range 120 { // more than fits in one packet
		want = append(want, long)
		alice.say(server, long)
	}
	for i := range 40 {
		alice.say(server, "the password is 1234")
		if id := alice.last(server).ID; i%2 == 0 {
			want = append(want, "never mind")
			err := alice.Edit(server, id, "never mind")
			if err != nil {
				t.Fatal(err)
			}
		} else if err := alice.Remove(server, id); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "Bob has it all", func() bool { return slices.Equal(bob.texts(server), want) && level(server, alice, bob) })
	for _, at := range []time.Time{time.Now(), time.Now().AddDate(0, 0, 31)} {
		if err := bob.store.Sweep(at); err != nil {
			t.Fatal(err)
		}
	}
	if bob.onDisk("password") > 0 || alice.onDisk("password") == 0 {
		t.Error("it's gone at Bob's only")
	}
	inv := must(alice.openInvite(alice.inviteTo(server)))(t)

	n.stop()
	alice.shutdown()
	if err := os.RemoveAll(n.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(n.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	n.start()

	eventually(t, "Bob reconnects", func() bool { return bob.state(server).Online })
	carol := startApp(t, "Carol")
	must(carol.JoinServer(carol.pass(inv)))(t)
	eventually(t, "Carol gets Alice's history from Bob", func() bool { return slices.Equal(carol.texts(server), want) && level(server, bob, carol) })
	if carol.onDisk("password") > 0 {
		t.Error("Carol gets what was deleted before")
	}
	if name := must(carol.Messages(server, carol.general(server), "", 1))(t)[0].Name; name != "Alice" {
		t.Errorf("author shown as %q", name)
	}
	bob.say(server, "still works")
	eventually(t, "new messages flow", func() bool { return len(carol.texts(server)) == len(want)+1 })
}

func TestNodeCannotRead(t *testing.T) {
	n := startNode(t, "")
	alice := startApp(t, "Alice Liddell")
	server := must(alice.CreateServer("Wonderland", n.addr))(t)
	alice.say(server, "we're all mad here")
	eventually(t, "the node has everything", func() bool {
		m := must(alice.Messages(server, alice.general(server), "", 1))(t)
		return !m[0].Pending
	})
	secret := alice.servers[server].Secret
	n.stop()

	files := must(filepath.Glob(filepath.Join(n.dir, "*")))(t)
	var stored []byte
	for _, f := range files {
		stored = append(stored, must(os.ReadFile(f))(t)...)
	}
	if !bytes.Contains(stored, []byte(server)) {
		t.Fatal("the node stored nothing, so this test proves nothing")
	}
	for name, plain := range map[string][]byte{
		"a message": []byte("mad here"), "a name": []byte("Liddell"), "the server's name": []byte("Wonderland"),
		"a channel name": []byte("general"), "the secret": secret,
	} {
		if bytes.Contains(stored, plain) {
			t.Errorf("the node's database contains %s", name)
		}
	}
}

func TestAddresses(t *testing.T) {
	n := startNode(t, "s3cret")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	if _, err := alice.CreateServer("Den", n.addr); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("without a token: %v", err)
	}
	server := must(alice.CreateServer("Den", "s3cret@"+n.addr))(t)
	if shown := alice.state(server).Node; shown != n.addr {
		t.Errorf("node shown as %q, want it without the token", shown)
	}
	joinBy(t, alice, bob, server) // invites carry the token
	if _, err := bob.JoinServer(alice.inviteTo(server)); err == nil {
		t.Error("joined the same server twice")
	}
	for _, bad := range []string{"", "http://x", "localhost:0", "localhost:99999"} {
		if _, err := alice.CreateServer("Den", bad); err == nil {
			t.Errorf("accepted address %q", bad)
		}
	}
	web := httptest.NewServer(http.NotFoundHandler())
	defer web.Close()
	for addr, want := range map[string]string{
		"127.0.0.1:1":                          "nothing is running there",
		strings.TrimPrefix(web.URL, "http://"): "isn't a Sept node",
	} {
		if _, err := alice.CreateServer("Den", addr); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", addr, err, want)
		}
	}
	for _, bad := range []string{"", "hello", "sept://join/", "sept://join/e30"} {
		if _, err := alice.JoinServer(bad); err == nil {
			t.Errorf("accepted invite %q", bad)
		}
	}
}

// Someone who leaves loses their copy of their own log. What they write after
// coming back must not clash with what the others still have from before.
func TestLeavingAndComingBack(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	inv := must(alice.openInvite(alice.inviteTo(server)))(t)
	joinBy(t, alice, bob, server)
	bob.say(server, "before")
	eventually(t, "Alice has it", func() bool { return len(alice.texts(server)) == 1 })

	if err := bob.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	alice.shutdown()
	n.stop()
	if err := errors.Join(os.RemoveAll(n.dir), os.MkdirAll(n.dir, 0o700)); err != nil {
		t.Fatal(err)
	}
	n.start()

	must(bob.JoinServer(bob.pass(inv)))(t)
	eventually(t, "Bob is connected", func() bool { return bob.state(server).Online })
	channel := newID() // Bob knows no channels yet: nobody else is online
	if _, err := bob.store.Append(server, store.Entry{Kind: store.KindText, Channel: channel, Text: "after"}); err != nil {
		t.Fatal(err)
	}
	alice.start()
	eventually(t, "Alice gets the new message as well", func() bool {
		m := must(alice.Messages(server, channel, "", 10))(t)
		return len(m) == 1 && m[0].Text == "after"
	})
	eventually(t, "Bob gets the old one back", func() bool { return slices.Equal(bob.texts(server), []string{"before"}) })
}

// Both have a lot the other lacks, more than one comparison or one packet covers.
func TestLongHistories(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	channel := alice.general(server)
	for i, a := range []*testApp{alice, bob} {
		for range []int{3000, 1500}[i] {
			must(a.store.Append(server, store.Entry{Kind: store.KindText, Channel: channel, Text: strings.Repeat("x", 300)}))(t)
		}
		// As if the node had confirmed them and lost them afterwards.
		_, rows, err := a.store.Unsent(server, 10000)
		if err := errors.Join(err, a.store.MarkSent(rows)); err != nil {
			t.Fatal(err)
		}
	}
	bob.locked(func() { bob.compare(bob.servers[server]) })
	// Every entry is written to disk by itself, which takes long on some machines.
	within(t, time.Minute, "both have everything", func() bool {
		a, b := must(alice.store.Digest(server))(t), must(bob.store.Digest(server))(t)
		return bytes.Equal(a, b)
	})
	if got := must(bob.store.Messages(server, channel, "", 10000))(t); len(got) != 4500 {
		t.Errorf("Bob has %d messages, want 4500", len(got))
	}
}

// Ids nobody has must not keep us from getting the rest.
func TestMadeUpEntries(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	channel := alice.general(server)
	signed := must(alice.store.Append(server, store.Entry{Kind: store.KindText, Channel: channel, Text: "real"}))(t)
	ids := make([]string, 0, 2*wantAtOnce+1)
	for i := range 2 * wantAtOnce {
		ids = append(ids, fmt.Sprintf("made up %d", i))
	}
	ids = append(ids, signed.ID(server))
	bob.locked(func() {
		s := bob.servers[server]
		for session := range s.present {
			if err := bob.listed(s, session, packet{IDs: ids}); err != nil {
				t.Error(err)
			}
		}
	})
	eventually(t, "Bob gets the real one", func() bool { return slices.Equal(bob.texts(server), []string{"real"}) })
}

// A node that starts over counts from the beginning again.
func TestNodeWithNewDatabase(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	for range 10 {
		alice.say(server, "before")
	}
	eventually(t, "Bob has it", func() bool { return len(bob.texts(server)) == 10 })
	bob.shutdown()
	n.stop()
	if err := errors.Join(os.RemoveAll(n.dir), os.MkdirAll(n.dir, 0o700)); err != nil {
		t.Fatal(err)
	}
	n.start()
	eventually(t, "Alice is back", func() bool { return alice.state(server).Online })
	alice.say(server, "after")
	eventually(t, "it is on the node", func() bool {
		return !must(alice.Messages(server, alice.general(server), "", 1))(t)[0].Pending
	})
	alice.shutdown()
	bob.start()
	eventually(t, "Bob gets it from the node", func() bool { return len(bob.texts(server)) == 11 })
}

// A connection can be open before we have heard which database the node has. Asking for
// what is new since our place in another one gives us nothing, and the node only answers once.
func TestEnteringEarly(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	_, port, _ := net.SplitHostPort(n.addr)
	bob.locked(func() { // nothing that the node says arrives until the end of this
		s := bob.servers[server]
		old := s.link
		s.link = bob.linkTo("localhost:" + port)
		bob.release(old)
		s.Storage, s.Cursor = "another", 1000
		alice.say(server, "hi")
		eventually(t, "it is on the node", func() bool {
			return !must(alice.Messages(server, alice.general(server), "", 1))(t)[0].Pending
		})
		alice.shutdown() // or Bob gets it from her
		eventually(t, "the connection is open", func() bool {
			return s.link.conn.Send(proto.TLeave, proto.Leave{Room: "none"}) == nil
		})
		bob.enter(s)
	})
	eventually(t, "Bob gets it from the node", func() bool { return slices.Equal(bob.texts(server), []string{"hi"}) })
}

// Adding a server connects to its node an extra time, also under another name
// for the same node. Neither may interrupt the connection there already is.
func TestTwoServersOnOneNode(t *testing.T) {
	n := startNode(t, "")
	alice := startApp(t, "Alice")
	one := must(alice.CreateServer("One", n.addr))(t)
	eventually(t, "connected", func() bool { return alice.state(one).Online })
	alice.mu.Lock()
	alice.events = nil
	alice.mu.Unlock()

	two := must(alice.CreateServer("Two", n.addr))(t)
	_, port, _ := net.SplitHostPort(n.addr)
	three := must(alice.CreateServer("Three", "localhost:"+port))(t)
	eventually(t, "all connected", func() bool { return alice.state(two).Online && alice.state(three).Online })
	if alice.saw(func(e any) bool {
		s, ok := e.(State)
		return ok && slices.ContainsFunc(s.Servers, func(s Server) bool { return s.ID == one && !s.Online })
	}) {
		t.Error("the first server went offline in between")
	}
}

// A node that fails to store something doesn't confirm it.
func TestMissingConfirmation(t *testing.T) {
	n := startNode(t, "")
	alice := startApp(t, "Alice")
	server := must(alice.CreateServer("Den", n.addr))(t)
	pending := func() bool { return must(alice.Messages(server, alice.general(server), "", 1))(t)[0].Pending }
	alice.say(server, "one")
	eventually(t, "sent", func() bool { return !pending() })

	alice.locked(func() { alice.servers[server].sending = time.Now() })
	alice.say(server, "two")
	if !pending() {
		t.Fatal("sent before the confirmation")
	}
	alice.locked(func() { alice.servers[server].sending = time.Now().Add(-giveUp) })
	alice.say(server, "three")
	eventually(t, "both are sent after a while", func() bool { return !pending() })

	// Nothing else goes out while the server is about to go to another room.
	alice.locked(func() { alice.servers[server].leaving = time.Now() })
	alice.say(server, "four")
	alice.locked(func() {
		s := alice.servers[server]
		if !s.sending.IsZero() {
			t.Error("sent to the old room")
		}
		s.leaving = time.Now().Add(-giveUp)
	})
	alice.say(server, "five")
	eventually(t, "both are sent, as it stays here", func() bool { return !pending() })
	general := alice.general(server)
	alice.locked(func() {
		s := alice.servers[server]
		must(0, alice.relocate(s, store.Entry{Kind: store.KindNode, Nodes: []string{n.addr}}))(t)
		must(alice.store.Append(server, store.Entry{Kind: store.KindText, Channel: general, Text: "six"}))(t)
		alice.flush(s)
	})
	eventually(t, "that is sent as well", func() bool { return !pending() })
}

// A node only has a say in the servers and calls that are on it.
func TestOtherNodes(t *testing.T) {
	n, evil := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	must(alice.CreateServer("Other", evil.addr))(t)
	online := func() bool {
		return slices.ContainsFunc(alice.state(server).Members, func(m Member) bool { return m.Name == "Bob" && m.Online })
	}
	eventually(t, "Bob is online", online)

	var l *link
	alice.locked(func() { l = alice.links[evil.addr]; alice.call = server })
	for _, f := range []proto.Frame{
		{Type: proto.TMembers, Data: []byte(`{"room":"` + server + `"}`)},
		{Type: proto.TFailed, Data: []byte(`{"reason":"hung up by the wrong node"}`)},
		{Type: proto.TRTC, Data: []byte(`{"target":"sub","sdp":"x"}`)},
	} {
		alice.frame(l, f)
	}
	if !online() {
		t.Error("another node changed who is online")
	}
	if alice.saw(func(e any) bool { _, ok := e.(CallEvent); return ok }) {
		t.Error("another node interfered with the call")
	}
}

// An invite can't make someone else look like the owner.
func TestForgedInvite(t *testing.T) {
	n := startNode(t, "")
	alice, mallory, bob := startApp(t, "Alice"), startApp(t, "Mallory"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, mallory, server)
	inv := must(mallory.openInvite(mallory.inviteTo(server)))(t)
	inv.Owner = mallory.id.Key()
	if id := must(bob.JoinServer(mallory.pass(inv)))(t); id == server {
		t.Error("Bob is in Alice's server, with Mallory as its owner")
	}
	inv.Name = "\n"
	if _, err := bob.JoinServer(mallory.pass(inv)); !errors.Is(err, invite.ErrInvalid) {
		t.Errorf("a server without a name: %v", err)
	}
	inv.Name, inv.Owner = "Den", inv.Owner+"\n"
	if _, err := bob.JoinServer(mallory.pass(inv)); !errors.Is(err, invite.ErrInvalid) {
		t.Errorf("a misspelt owner: %v", err)
	}
}

// What is deleted is gone from the disk as well.
func TestLeavingKeepsNothing(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	for range 50 {
		alice.say(server, "between us")
	}
	eventually(t, "Bob has them", func() bool { return len(bob.texts(server)) == 50 })
	if bob.onDisk("between us") == 0 {
		t.Fatal("this looks in the wrong place")
	}
	if err := bob.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	if n := bob.onDisk("between us"); n > 0 {
		t.Errorf("found %d times after leaving", n)
	}
}
