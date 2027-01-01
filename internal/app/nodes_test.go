package app

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Tests stay off the real ones.
var realNodes = publicNodes

func init() { publicNodes = nil }

func TestPublicNodes(t *testing.T) {
	for _, address := range realNodes {
		token, _ := invite.SplitToken(address)
		access, pin := invite.SplitPin(token)
		if got, err := invite.NormalizeNode(address); got != address || err != nil || access != "" || pin == "" {
			t.Errorf("%s: spelled %s (%v), token %q, pin %q", address, got, err, access, pin)
		}
	}
}

func (a *testApp) nodes() State {
	a.t.Helper()
	return must(a.GetState())(a.t)
}

func (a *testApp) sent(server string) bool {
	a.t.Helper()
	unsent, _, err := a.store.Unsent(server, 1)
	row, _, err2 := a.store.Parked(server)
	if err != nil || err2 != nil {
		a.t.Fatal(err, err2)
	}
	return len(unsent) == 0 && row == 0
}

// move adds a node of our own and moves a server there.
func (a *testApp) move(server string, n *testNode) {
	a.t.Helper()
	address := n.addr
	if n.token != "" {
		address = n.token + "@" + address
	}
	if err := a.AddNode(address); err != nil {
		a.t.Fatal(err)
	}
	if err := a.MoveServer(server, n.addr); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) isOn(server string, n *testNode) bool {
	s := a.state(server)
	return s.Node == n.addr && s.Online
}

func TestChoosingNodes(t *testing.T) {
	one, two, public := startNode(t, ""), startNode(t, "s3cret"), startNode(t, "")
	t.Cleanup(func() { publicNodes = nil }) // once the app has stopped
	alice := startApp(t, "Alice")
	if s := alice.nodes(); s.Nodes == nil || len(s.Nodes) > 0 {
		t.Errorf("at first: %+v", s)
	}
	if _, err := alice.App.CreateServer("Den"); err == nil || !strings.Contains(err.Error(), "settings") {
		t.Errorf("without any node: %v", err)
	}
	alice.shutdown()
	publicNodes = []string{"127.0.0.1:1", public.addr}
	alice.start()
	on := func(want *testNode) {
		t.Helper()
		id := must(alice.App.CreateServer("Den"))(t)
		if got := alice.state(id).Node; got != want.addr {
			t.Errorf("created on %s, want %s", got, want.addr)
		}
	}
	on(public)

	if err := alice.AddNode(two.addr); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("added a node that doesn't let us in: %v", err)
	}
	for _, address := range []string{one.addr, "s3cret@" + two.addr, one.addr} {
		if err := alice.AddNode(address); err != nil {
			t.Fatal(err)
		}
	}
	if s := alice.nodes(); !slices.Equal(s.Nodes, []string{one.addr, two.addr}) {
		t.Errorf("shown without tokens and in order: %+v", s)
	}
	on(one)
	if err := alice.PreferNode(two.addr); err != nil {
		t.Fatal(err)
	}
	on(two)
	two.stop()
	on(one)
	one.stop()
	on(public)
	if err := alice.OnlyOwnNodes(true); err != nil {
		t.Fatal(err)
	}
	if _, err := alice.App.CreateServer("Den"); err == nil {
		t.Error("used someone else's node")
	}
	alice.shutdown()
	alice.start()
	if s := alice.nodes(); !s.OnlyOwn || !slices.Equal(s.Nodes, []string{two.addr, one.addr}) {
		t.Errorf("after a restart: %+v", s)
	}
	for _, host := range []string{one.addr, two.addr} {
		if err := alice.RemoveNode(host); err != nil {
			t.Fatal(err)
		}
	}
	if s := alice.nodes(); s.OnlyOwn || len(s.Nodes) > 0 {
		t.Errorf("after removing them: %+v", s)
	}
	on(public)
}

func TestMovingToPublicNode(t *testing.T) {
	own, public := startNode(t, ""), startNode(t, "")
	publicNodes = []string{public.addr}
	t.Cleanup(func() { publicNodes = nil }) // once the apps have stopped
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", own.addr))(t)
	joinBy(t, alice, bob, server)
	if s := alice.nodes(); !slices.Equal(s.Nodes, []string{own.addr}) || !slices.Equal(s.Official, []string{public.addr}) {
		t.Errorf("shown apart: %+v", s)
	}
	if err := alice.OnlyOwnNodes(true); err != nil {
		t.Fatal(err)
	}
	if err := alice.MoveServer(server, public.addr); err == nil {
		t.Error("moved to someone else's node")
	}
	if err := alice.OnlyOwnNodes(false); err != nil {
		t.Fatal(err)
	}
	for _, n := range []*testNode{public, own} { // there and back
		if err := alice.MoveServer(server, n.addr); err != nil {
			t.Fatal(err)
		}
		eventually(t, "both are on the other node", func() bool { return alice.isOn(server, n) && bob.isOn(server, n) })
	}
	if err := alice.AddNode(public.addr); err != nil {
		t.Fatal(err)
	}
	if s := alice.nodes(); len(s.Nodes) != 2 || len(s.Official) > 0 {
		t.Errorf("shown twice: %+v", s)
	}
}

// The server moves while one member is online, one is offline, and then the old
// node goes away.
func TestMovingServer(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "s3cret")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("Den", old.addr))(t)
	inv := alice.inviteTo(server)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	if err := bob.MoveServer(server, old.addr); err == nil {
		t.Error("Bob may move Alice's server")
	}
	alice.say(server, "from Alice")
	bob.say(server, "from Bob")
	picture := randomBytes(store.PieceSize + 100)
	bob.sendFile(server, picture)
	eventually(t, "everyone has everything", func() bool { return len(alice.texts(server)) == 3 && len(carol.texts(server)) == 3 })
	eventually(t, "the old node as well", func() bool { return alice.sent(server) && bob.sent(server) })
	carol.shutdown()

	alice.move(server, next)
	eventually(t, "Alice and Bob are on the new node", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	eventually(t, "nobody uses the old one", func() bool {
		gone := true
		for _, a := range []*testApp{alice, bob} {
			a.locked(func() { gone = gone && a.links[old.addr] == nil && len(a.links) == 1 })
		}
		return gone
	})
	if err := alice.MoveServer(server, next.addr); err == nil {
		t.Error("moved to where it is")
	}
	if slices.ContainsFunc(must(alice.Messages(server, alice.general(server), "", 10))(t), func(m Message) bool { return m.Pending }) {
		t.Error("old messages are shown as not sent")
	}

	carol.start()
	eventually(t, "Carol hears about it on the old node", func() bool { return carol.isOn(server, next) })
	old.stop()
	carol.say(server, "found you")
	eventually(t, "they still talk", func() bool { return len(alice.texts(server)) == 4 && len(bob.texts(server)) == 4 })
	eventually(t, "the new node has it all", func() bool { return alice.sent(server) && bob.sent(server) && carol.sent(server) })

	// Dave joins when nobody else is there, so everything has to come from the node.
	fresh := alice.inviteTo(server)
	alice.shutdown()
	bob.shutdown()
	carol.shutdown()
	dave := startApp(t, "Dave")
	if _, err := dave.JoinServer(inv); err == nil || strings.Contains(err.Error(), old.addr) {
		t.Errorf("joined with the invite from before: %v", err)
	}
	must(dave.JoinServer(fresh))(t)
	eventually(t, "Dave has the history", func() bool { return len(dave.texts(server)) == 4 })
	if dave.state(server).Name != "Den" {
		t.Errorf("Dave sees %+v", dave.state(server))
	}
	if got := dave.fetched(server); !bytes.Equal(got, picture) {
		t.Errorf("Dave got %d bytes of the file, want %d", len(got), len(picture))
	}
}

// With the old node gone, only a new invite tells where the server is.
func TestMovingFromDeadNode(t *testing.T) {
	old, next, evil := startNode(t, ""), startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", old.addr))(t)
	before := alice.inviteTo(server)
	joinBy(t, alice, bob, server)
	alice.say(server, "before")
	eventually(t, "Bob has it", func() bool { return len(bob.texts(server)) == 1 })
	old.stop()
	eventually(t, "both notice", func() bool { return !alice.state(server).Online && !bob.state(server).Online })
	bob.say(server, "while it was gone")

	alice.move(server, next)
	eventually(t, "Alice is on the new node", func() bool { return alice.isOn(server, next) })
	fresh := alice.inviteTo(server)

	// An invite names the node that Alice's entry about the move names, or it isn't valid.
	forged := must(bob.openInvite(fresh))(t)
	forged.Node = evil.addr
	another := must(json.Marshal(alice.dated(server, time.Now(), store.Entry{Kind: store.KindServer, Name: "Den"})))(t)
	for name, move := range map[string][]byte{"Alice's": forged.Move, "another": another, "nonsense": []byte(`{"b":1}`), "empty": []byte(`{}`)} {
		forged.Move = move
		link := bob.pass(forged)
		if c, err := bob.ReadInvite("", link, true); !errors.Is(err, invite.ErrInvalid) || c.Name != "" {
			t.Errorf("with %s entry, the card is %+v, %v", name, c, err)
		}
		if _, err := bob.JoinServer(link); !errors.Is(err, invite.ErrInvalid) {
			t.Errorf("with %s entry, joining says %v", name, err)
		}
	}
	if _, err := bob.JoinServer(fresh); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob goes where Alice says", func() bool { return bob.isOn(server, next) })
	eventually(t, "nothing is lost", func() bool { return len(alice.texts(server)) == 2 && len(bob.texts(server)) == 2 })

	for name, text := range map[string]string{"old": before, "same": fresh, "stripped": func() string {
		forged.Move = nil
		return bob.pass(forged)
	}()} {
		if _, err := bob.JoinServer(text); err == nil {
			t.Errorf("the %s invite did something", name)
		}
	}
	if !bob.isOn(server, next) {
		t.Error("Bob went somewhere else")
	}

	// Once the old node is back it hears where everyone went, and so do those who
	// still look there.
	old.start()
	alice.shutdown()
	alice.start()
	dave := startApp(t, "Dave")
	must(dave.JoinServer(before))(t)
	eventually(t, "Dave follows", func() bool { return dave.isOn(server, next) && len(dave.texts(server)) == 2 })
}

func TestMovingDuringCall(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice := startApp(t, "Alice")
	server, other := must(alice.CreateServer("Den", old.addr))(t), must(alice.CreateServer("Other", old.addr))(t)
	eventually(t, "connected", func() bool { return alice.isOn(server, old) && alice.isOn(other, old) })
	alice.locked(func() { alice.call = server })
	alice.move(server, next)
	eventually(t, "the call notices", func() bool {
		return alice.saw(func(e any) bool { v, ok := e.(CallEvent); return ok && v.Type == "lost" })
	})
	eventually(t, "only one of them moved", func() bool { return alice.isOn(server, next) && alice.isOn(other, old) })
	alice.locked(func() {
		if alice.call != server {
			t.Error("the part in the call is lost, so it can't go on")
		}
	})
	// The old node has no say any more.
	var l *link
	alice.locked(func() { l = alice.links[old.addr] })
	alice.frame(l, proto.Frame{Type: proto.TFailed, Data: []byte(`{"reason":"x"}`)})
	if alice.saw(func(e any) bool { v, ok := e.(CallEvent); return ok && v.Type == "failed" }) {
		t.Error("the old node interfered")
	}
}

// Files that were on their way to the old node reach the new one before the
// message does.
func TestMovingDuringUpload(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", old.addr))(t)
	joinBy(t, alice, bob, server)
	eventually(t, "connected", func() bool { return alice.isOn(server, old) })
	data := randomBytes(1000)
	id := alice.upload(server, "a.bin", "", data)
	alice.move(server, next)
	eventually(t, "both moved", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	old.stop()
	if err := alice.Send(server, alice.general(server), "", "", []string{id}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob has the message", func() bool { return len(bob.texts(server)) == 1 })
	if got := bob.fetched(server); !bytes.Equal(got, data) {
		t.Errorf("Bob got %d bytes, want %d", len(got), len(data))
	}
}

// An update doesn't restart Sept while it is busy.
func TestBusy(t *testing.T) {
	node, alice := startNode(t, ""), startApp(t, "Alice")
	server := must(alice.CreateServer("Den", node.addr))(t)
	eventually(t, "connected", func() bool { return alice.isOn(server, node) })
	is := func(want bool, when string) {
		t.Helper()
		if alice.Busy() != want {
			t.Errorf("%s: busy is %v", when, !want)
		}
	}
	is(false, "doing nothing")
	id := alice.upload(server, "a.bin", "", randomBytes(1000))
	is(true, "with a file that isn't sent yet")
	alice.DropFile(id)
	is(false, "without it")
	if _, err := alice.CallJoin(server, "x"); err != nil {
		t.Fatal(err)
	}
	is(true, "in a call")
	alice.CallLeave()
	is(false, "after the call")
}

// The rest of an upload doesn't wait for a node that the server left.
func TestUploadingWhileMoving(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", old.addr))(t)
	joinBy(t, alice, bob, server)
	eventually(t, "connected", func() bool { return alice.isOn(server, old) })
	data := randomBytes(store.PieceSize + 10)
	id := must(alice.NewFile(server, "a.bin", "", int64(len(data)), 0, 0))(t)
	add := func(n int, piece []byte) {
		t.Helper()
		if err := alice.AddPiece(id, n, base64.StdEncoding.EncodeToString(piece)); err != nil {
			t.Fatal(err)
		}
	}
	add(0, data[:store.PieceSize])
	alice.move(server, next)
	eventually(t, "both moved", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	start := time.Now()
	add(1, data[store.PieceSize:])
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the second piece took %v", took)
	}
	if err := alice.Send(server, alice.general(server), "", "", []string{id}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob has the message", func() bool { return len(bob.texts(server)) == 1 })
	if !bytes.Equal(bob.fetched(server), data) {
		t.Error("the file arrived differently")
	}
}

// Alice's file is on its way to the node when Bob compares what he has with her. He only gets the
// message with it once the node has the file.
func TestComparingWhileUploading(t *testing.T) {
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := den(t, startNode(t, ""), alice, bob)
	handing := func(on *int) {
		alice.locked(func() {
			s := alice.servers[server]
			s.handing = on
			alice.flush(s)
		})
	}
	handing(new(int))
	alice.sendFile(server, randomBytes(1000))
	alice.say(server, "hello")
	eventually(t, "Bob has what she wrote next", func() bool {
		bob.locked(func() { bob.compare(bob.servers[server]) })
		return slices.Contains(bob.texts(server), "hello")
	})
	if got := bob.texts(server); len(got) != 1 {
		t.Errorf("Bob has %q", got)
	}
	handing(nil)
	eventually(t, "Bob has both", func() bool { return len(bob.texts(server)) == 2 })
}

// A file that its author removed doesn't hold up the rest.
func TestMovingWithoutFile(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice := startApp(t, "Alice")
	server := must(alice.CreateServer("Den", old.addr))(t)
	eventually(t, "connected", func() bool { return alice.isOn(server, old) })
	alice.sendFile(server, randomBytes(1000))
	eventually(t, "sent", func() bool { return alice.sent(server) })
	for _, path := range alice.kept() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	alice.move(server, next)
	eventually(t, "moved, with everything there is", func() bool { return alice.isOn(server, next) && alice.sent(server) })
}

func TestNewToken(t *testing.T) {
	n := startNode(t, "one")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", "one@"+n.addr))(t)
	joinBy(t, alice, bob, server)
	bob.TooOld = func() { t.Error("an update doesn't help here") }
	n.stop()
	n.token = "two"
	n.start()
	eventually(t, "Bob sees why", func() bool { return strings.Contains(bob.state(server).Refused, "access token") })
	alice.move(server, n)
	eventually(t, "Alice is back", func() bool { return alice.isOn(server, n) })
	must(bob.JoinServer(alice.inviteTo(server)))(t)
	eventually(t, "Bob is back", func() bool { return bob.isOn(server, n) && bob.state(server).Refused == "" })
	if left := must(alice.store.Uninformed())(t); len(left) > 0 {
		t.Errorf("looks for members in %v", left)
	}
}

// A node that needs a newer Sept than this one tells us so.
func TestTooOldForNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	var visits, called atomic.Int32
	alice.TooOld = func() { called.Add(1) }
	server := must(alice.CreateServer("Den", n.addr))(t)
	inv := alice.inviteTo(server)
	n.stop()
	newer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ws, err := websocket.Accept(w, r, nil); err == nil {
			visits.Add(1)
			ws.Close(proto.TooOld, "this version of Sept is too old, update it")
		}
	}))
	newer.Listener.Close()
	newer.Listener = must(net.Listen("tcp", n.addr))(t)
	newer.Start()
	defer newer.Close()
	eventually(t, "Alice sees why", func() bool { return strings.Contains(alice.state(server).Refused, "too old, update it") })
	if _, err := bob.JoinServer(inv); err == nil || !strings.Contains(err.Error(), "too old, update it") {
		t.Errorf("Bob is told: %v", err)
	}
	eventually(t, "Alice tries again", func() bool { return visits.Load() > 2 })
	if n := called.Load(); n != 1 {
		t.Errorf("called for an update %d times", n)
	}
	newer.Close()
	n.start()
	eventually(t, "the older node lets her in", func() bool { return alice.isOn(server, n) && alice.state(server).Refused == "" })
}

// A node that only got a new address has everything already.
func TestNewAddress(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.say(server, "from Alice")
	bob.say(server, "from Bob")
	bob.sendFile(server, randomBytes(1000))
	eventually(t, "everyone has everything", func() bool {
		return len(alice.texts(server)) == 3 && len(bob.texts(server)) == 3 && alice.sent(server) && bob.sent(server)
	})
	payloads := func() (count int) {
		db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")))(t)
		defer db.Close()
		if err := db.QueryRow(`SELECT count(*) FROM payloads`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	before := payloads()
	_, port, _ := net.SplitHostPort(n.addr)
	other := *n
	other.addr = "localhost:" + port
	alice.move(server, &other)
	eventually(t, "both use the new address", func() bool { return alice.isOn(server, &other) && bob.isOn(server, &other) })
	alice.say(server, "still here")
	eventually(t, "they talk", func() bool { return len(bob.texts(server)) == 4 && alice.sent(server) && bob.sent(server) })
	// What is new: moving, also for those who look at the old address, word of what there is, and a message.
	eventually(t, "the old address knows", func() bool { return len(must(alice.store.Uninformed())(t)) == 0 })
	if added := payloads() - before; added > 5 {
		t.Errorf("the node got %d things again", added)
	}
}
