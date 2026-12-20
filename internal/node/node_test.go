package node

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
)

func start(t *testing.T, cfg Config) (n *Node, addr string) {
	t.Helper()
	cfg.Dir = t.TempDir()
	n, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(n)
	t.Cleanup(func() { n.Close(); srv.Close() })
	return n, strings.TrimPrefix(srv.URL, "http://")
}

func newIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// app speaks the protocol directly, so it can also do what our client never would.
type app struct {
	t  *testing.T
	ws *websocket.Conn
}

func (a *app) send(kind string, data any) {
	a.t.Helper()
	if err := a.ws.Write(a.t.Context(), websocket.MessageText, encode(kind, data)); err != nil {
		a.t.Fatal(err)
	}
}

func (a *app) read() (proto.Frame, error) {
	ctx, cancel := context.WithTimeout(a.t.Context(), 10*time.Second)
	defer cancel()
	return read(ctx, a.ws)
}

// next returns the next frame of the given type and skips others.
func next[T any](a *app, kind string) T {
	a.t.Helper()
	for {
		f, err := a.read()
		if err != nil {
			a.t.Fatalf("waiting for %s: %v", kind, err)
		}
		if f.Type == kind {
			var v T
			if err := json.Unmarshal(f.Data, &v); err != nil {
				a.t.Fatal(err)
			}
			return v
		}
	}
}

func dial(t *testing.T, addr string) (*app, proto.Hello) {
	t.Helper()
	ws, _, err := websocket.Dial(t.Context(), "ws://"+addr+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	ws.SetReadLimit(proto.MaxFrame)
	a := &app{t, ws}
	return a, next[proto.Hello](a, proto.THello)
}

func connect(t *testing.T, addr string, id *identity.Identity, instance string) *app {
	t.Helper()
	a, hello := dial(t, addr)
	a.send(proto.TAuth, proto.Auth{Key: id.Key(), Host: addr, Instance: instance, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
	next[proto.Ready](a, proto.TReady)
	return a
}

func (a *app) join(room string) {
	a.t.Helper()
	a.send(proto.TJoin, proto.Join{Room: room, Profile: []byte("p")})
}

// catchUp joins a room and returns what was stored there.
func (a *app) catchUp(room string) (stored []proto.Stored) {
	a.t.Helper()
	a.join(room)
	for {
		b := next[proto.Backlog](a, proto.TBacklog)
		stored = append(stored, b.Items...)
		if b.Done {
			return stored
		}
	}
}

func TestLogin(t *testing.T) {
	_, addr := start(t, Config{Hosts: []string{"sept.example"}})
	_, port, _ := net.SplitHostPort(addr)
	id := newIdentity(t)
	for name, c := range map[string]struct {
		key, host, signed string
		ok                bool
	}{
		"its address":          {id.Key(), addr, addr, true},
		"localhost":            {id.Key(), "localhost:" + port, "localhost:" + port, true},
		"its name":             {id.Key(), "sept.example:443", "sept.example:443", true},
		"another node's login": {id.Key(), "evil.example:443", "evil.example:443", false},
		"a login renamed":      {id.Key(), "sept.example:443", "evil.example:443", false},
		"the key misspelt":     {id.Key()[:20] + "\n" + id.Key()[20:], addr, addr, false},
		"another key":          {newIdentity(t).Key(), addr, addr, false},
	} {
		t.Run(name, func(t *testing.T) {
			a, hello := dial(t, addr)
			a.send(proto.TAuth, proto.Auth{Key: c.key, Host: c.host, Sig: id.SignRaw(proto.AuthMessage(c.signed, hello.Nonce))})
			f, err := a.read()
			if ok := err == nil && f.Type == proto.TReady; ok != c.ok {
				t.Errorf("accepted = %v, want %v (%v)", ok, c.ok, err)
			}
		})
	}
}

func TestNameFromCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(nil)
	defer srv.Close()
	n := &Node{cfg: Config{Certificate: srv.Certificate()}} // made out to example.com
	if !n.knownAs("example.com", nil) || n.knownAs("evil.example", nil) {
		t.Error("the names in the certificate, and only those, belong to the node")
	}
}

// Calls can be quiet for a long time, as their sound and pictures don't use
// this connection.
func TestQuietConnection(t *testing.T) {
	const ping = 100 * time.Millisecond
	_, addr := start(t, Config{pingEvery: ping})
	a := connect(t, addr, newIdentity(t), "laptop")
	ctx, cancel := context.WithTimeout(t.Context(), 10*ping)
	defer cancel()
	// Reading is also what answers pings.
	if _, _, err := a.ws.Read(ctx); ctx.Err() == nil {
		t.Errorf("the node sent something or hung up: %v", err)
	}
}

// An app replaces its own earlier connection, but not that of another app or
// device with the same key.
func TestReconnecting(t *testing.T) {
	_, addr := start(t, Config{})
	id := newIdentity(t)
	first, other := connect(t, addr, id, "laptop"), connect(t, addr, id, "check")
	second := connect(t, addr, id, "laptop")
	if _, err := first.read(); err == nil {
		t.Error("the old connection should have ended")
	}
	for _, a := range []*app{other, second} {
		a.catchUp("room")
	}
}

func TestPayloadSize(t *testing.T) {
	_, addr := start(t, Config{})
	alice, bob := connect(t, addr, newIdentity(t), ""), connect(t, addr, newIdentity(t), "")
	alice.catchUp("room")
	bob.catchUp("room")

	large := bytes.Repeat([]byte{1}, proto.MaxPayload)
	alice.send(proto.TSend, proto.Send{Room: "room", Data: append(large, 1), Keep: true, Ref: 1})
	for ref := int64(2); ref < 5; ref++ {
		alice.send(proto.TSend, proto.Send{Room: "room", Data: large, Keep: true, Ref: ref})
		if ack := next[proto.Ack](alice, proto.TAck); ack.Ref != ref {
			t.Fatalf("got a confirmation for %d, want %d", ack.Ref, ref)
		}
		if m := next[proto.Message](bob, proto.TMessage); len(m.Data) != len(large) {
			t.Fatalf("Bob got %d bytes, want %d", len(m.Data), len(large))
		}
	}
	// Carol's read limit would end her connection if a frame were too large.
	if stored := connect(t, addr, newIdentity(t), "").catchUp("room"); len(stored) != 3 {
		t.Errorf("Carol got %d payloads, want 3", len(stored))
	}
}

// Someone who is slow to read a long backlog gets all of it, and nobody else
// has to wait for them.
func TestSlowReader(t *testing.T) {
	n, addr := start(t, Config{})
	const count = 100
	for range count {
		if _, err := n.backlog.add("room", make([]byte, 400<<10), ""); err != nil {
			t.Fatal(err)
		}
	}
	slow := connect(t, addr, newIdentity(t), "")
	slow.join("room")

	alice, bob := connect(t, addr, newIdentity(t), ""), connect(t, addr, newIdentity(t), "")
	alice.catchUp("other")
	bob.catchUp("other")
	for range 20 {
		alice.send(proto.TSend, proto.Send{Room: "other", Data: []byte("hi"), Keep: true})
		next[proto.Message](bob, proto.TMessage)
	}

	last, got := int64(0), 0
	for done := false; !done; {
		b := next[proto.Backlog](slow, proto.TBacklog)
		for _, item := range b.Items {
			if item.N <= last {
				t.Fatalf("payload %d came after %d", item.N, last)
			}
			last = item.N
			got++
		}
		done = b.Done
	}
	if got != count {
		t.Errorf("got %d payloads, want %d", got, count)
	}
}

func TestRoomsAreSeparate(t *testing.T) {
	_, addr := start(t, Config{})
	alice, mallory := connect(t, addr, newIdentity(t), ""), connect(t, addr, newIdentity(t), "")
	alice.catchUp("room")
	mallory.catchUp("elsewhere")
	mallory.send(proto.TSend, proto.Send{Room: "room", Data: []byte("x"), Keep: true, Ref: 1})
	mallory.send(proto.TSend, proto.Send{Room: "elsewhere", Data: []byte("y"), Keep: true, Ref: 2})
	if ack := next[proto.Ack](mallory, proto.TAck); ack.Ref != 2 {
		t.Error("stored a payload in a room the sender isn't in")
	}
}

func TestStorage(t *testing.T) {
	dir := t.TempDir()
	open := func(dir string) *backlog {
		t.Helper()
		b, err := openBacklog(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { b.db.Close() })
		return b
	}
	b := open(dir)
	if open(dir).id != b.id || open(t.TempDir()).id == b.id {
		t.Error("the id should belong to the database")
	}
	for i := range 40 {
		if _, err := b.add([]string{"a", "b"}[i%2], make([]byte, 1000), ""); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := b.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := shrink(tx, "payloads", "a", 5000, maxBytes); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	a, err := b.after("a", 0)
	if err != nil || len(a) == 0 || len(a) > 5 || a[len(a)-1].N != 39 {
		t.Errorf("room a keeps %d payloads, want the newest few (%v)", len(a), err)
	}
	if other, err := b.after("b", 0); err != nil || len(other) != 20 {
		t.Errorf("room b has %d payloads, want all 20 (%v)", len(other), err)
	}
	if err := b.prune(time.Now().Add(keepFor + time.Minute)); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := b.db.QueryRow(`SELECT sum(bytes) FROM sizes`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d bytes counted after everything expired (%v)", left, err)
	}
}

func TestOnlyOnePath(t *testing.T) {
	_, addr := start(t, Config{})
	res, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("got HTTP %d", res.StatusCode)
	}
}

// What was sent with Once goes once someone else has it, and nothing else does.
func TestForget(t *testing.T) {
	b, err := openBacklog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.db.Close()
	for _, once := range []string{"alice", "", "bob", "alice"} {
		if _, err := b.add("room", []byte(once+" says hi"), once); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.add("other", []byte("elsewhere"), "alice"); err != nil {
		t.Fatal(err)
	}
	left := func(room string) (out []string) {
		items, err := b.after(room, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			out = append(out, string(item.Data))
		}
		return out
	}
	if err := b.forget("room", 3, "bob"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(left("room"), ", "); got != " says hi, bob says hi, alice says hi" {
		t.Errorf("after Bob has the first three: %s", got)
	}
	if err := b.forget("room", 10, "alice"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(left("room"), ", "); got != " says hi, alice says hi" {
		t.Errorf("after Alice has everything: %s", got)
	}
	if len(left("other")) != 1 {
		t.Error("another room lost something")
	}
	var bytes int64
	if err := b.db.QueryRow(`SELECT bytes FROM sizes WHERE room = 'room'`).Scan(&bytes); err != nil || bytes != int64(len(" says hi")+len("alice says hi")) {
		t.Errorf("room counted as %d bytes (%v)", bytes, err)
	}
}

// Nodes from before 0.2 have no column for Once.
func TestOldBacklog(t *testing.T) {
	dir := t.TempDir()
	old, err := openDB(dir, "node.db", `CREATE TABLE payloads (n INTEGER PRIMARY KEY AUTOINCREMENT, room TEXT NOT NULL,
		at INTEGER NOT NULL, data BLOB NOT NULL); INSERT INTO payloads (room, at, data) VALUES ('room', 1, 'kept')`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	b, err := openBacklog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.db.Close()
	if _, err := b.add("room", []byte("new"), "alice"); err != nil {
		t.Fatal(err)
	}
	if items, err := b.after("room", 0); err != nil || len(items) != 2 || string(items[0].Data) != "kept" {
		t.Errorf("got %v (%v)", items, err)
	}
}
