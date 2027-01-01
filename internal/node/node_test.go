package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/sfu"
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
	a.send(proto.TAuth, proto.Auth{Version: proto.Version, Key: id.Key(), Host: addr, Instance: instance, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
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
			a.send(proto.TAuth, proto.Auth{Version: proto.Version, Key: c.key, Host: c.host, Sig: id.SignRaw(proto.AuthMessage(c.signed, hello.Nonce))})
			f, err := a.read()
			if ok := err == nil && f.Type == proto.TReady; ok != c.ok {
				t.Errorf("accepted = %v, want %v (%v)", ok, c.ok, err)
			}
		})
	}
}

func TestOlderApp(t *testing.T) {
	_, addr := start(t, Config{})
	id := newIdentity(t)
	a, hello := dial(t, addr)
	a.send(proto.TAuth, proto.Auth{Version: proto.Oldest - 1, Key: id.Key(), Host: addr, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
	if _, err := a.read(); websocket.CloseStatus(err) != proto.TooOld || !strings.Contains(err.Error(), "too old, update it") {
		t.Errorf("an older app was told: %v", err)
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
		if _, err := n.backlog.add("room", make([]byte, 400<<10), new(allowance)); err != nil {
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
		if _, err := b.add([]string{"a", "b"}[i%2], make([]byte, 1000), new(allowance)); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := b.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.shrink(tx, "a", 5000); err != nil {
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

// Whoever hasn't had everything yet that a room gave up hears of that: because the room was too large, because all
// of it was there for a month, or because the node goes on from an older copy of its database.
func TestGone(t *testing.T) {
	n, addr := start(t, Config{})
	b := n.backlog
	b.perRoom = 20 * payloadCost
	for i := range 80 {
		room := "full"
		if i%8 == 1 {
			room = "small"
		}
		if _, err := b.add(room, []byte("x"), new(allowance)); err != nil {
			t.Fatal(err)
		}
	}
	bob := connect(t, addr, newIdentity(t), "")
	check := func(when, room string, since int64, want bool) {
		t.Helper()
		bob.send(proto.TJoin, proto.Join{Room: room, Since: since})
		var gone, done bool
		for !done {
			d := next[proto.Backlog](bob, proto.TBacklog)
			if gone, done = gone || d.Gone, d.Done; done && d.N != 80 {
				t.Errorf("%s, room %q is at %d, want 80", when, room, d.N)
			}
		}
		if gone != want {
			t.Errorf("%s, something newer than %d is gone from room %q: %v", when, since, room, gone)
		}
		bob.send(proto.TLeave, proto.Leave{Room: room})
	}
	for room, gone := range map[string]bool{"full": true, "small": false, "never used": false} {
		check("with a full room", room, 5, gone)
		check("with a full room", room, 75, false)
		check("with an older copy", room, 81, true)
	}
	if err := b.prune(time.Now().Add(keepFor + time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{"full", "small", "never used"} {
		check("after a month", room, 79, true)
		check("after a month", room, 80, false)
		check("after a month", room, 0, false) // which only says that Bob is new
	}
	var left int
	if err := b.db.QueryRow(`SELECT count(*) FROM gone`).Scan(&left); err != nil || left != 0 {
		t.Errorf("the node remembers %d rooms (%v)", left, err)
	}
}

// Whoever knows a box can look into it. Only the login that filled one can have it emptied.
func TestBoxes(t *testing.T) {
	_, addr := start(t, Config{})
	ann, bob := connect(t, addr, newIdentity(t), ""), connect(t, addr, newIdentity(t), "")
	ask := func(a *app, b proto.Box) proto.Box {
		t.Helper()
		a.send(proto.TBox, b)
		return next[proto.Box](a, proto.TBox)
	}
	expect := func(what string, inside map[string]string) {
		t.Helper()
		for id, want := range inside {
			if got := ask(bob, proto.Box{ID: id}); string(got.Data) != want || got.Error != "" {
				t.Errorf("%s: %q has %q (%s), want %q", what, id, got.Data, got.Error, want)
			}
		}
	}
	for i, id := range []string{"one", "two"} {
		if got := ask(ann, proto.Box{ID: id, Data: []byte(id)}); got.Others != (i > 0) || got.Error != "" {
			t.Errorf("hers: %+v", got)
		}
	}
	if got := ask(bob, proto.Box{ID: "his", Data: []byte("his")}); got.Others || got.Error != "" {
		t.Errorf("his: %+v", got)
	}
	for what, b := range map[string]proto.Box{"no id": {}, "a long one": {ID: strings.Repeat("x", 65)}, "too much": {ID: "big", Data: make([]byte, proto.MaxPayload+1)}} {
		if got := ask(bob, b); got.Error == "" {
			t.Errorf("it takes a box with %s", what)
		}
	}
	for _, a := range []*app{ann, bob} {
		if got := ask(a, proto.Box{ID: "one", Data: []byte("other")}); got.Error == "" {
			t.Error("something else is in the box")
		}
	}
	expect("now", map[string]string{"one": "one", "two": "two", "his": "his", "nothing": ""})
	if got := ask(ann, proto.Box{ID: "three", Data: []byte("three"), Alone: true}); got.Others || got.Error != "" {
		t.Errorf("only one was to stay: %+v", got)
	}
	expect("only the last of hers", map[string]string{"one": "", "two": "", "three": "three", "his": "his"})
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

// Older nodes counted only the data of what they store.
func TestOldSizes(t *testing.T) {
	dir := t.TempDir()
	old, err := openDB(dir, "node.db", backlogSchema+`
		CREATE TABLE sizes (room TEXT PRIMARY KEY, bytes INTEGER NOT NULL) WITHOUT ROWID;
		CREATE TRIGGER payload_added AFTER INSERT ON payloads BEGIN
			INSERT INTO sizes VALUES (new.room, length(new.data)), ('', length(new.data))
				ON CONFLICT DO UPDATE SET bytes = bytes + excluded.bytes;
		END;
		CREATE TRIGGER payload_removed AFTER DELETE ON payloads BEGIN
			UPDATE sizes SET bytes = bytes - length(old.data) WHERE room IN (old.room, '');
		END;
		INSERT INTO payloads (room, at, data) VALUES ('a', 1, 'one'), ('a', 1, 'two'), ('b', 1, 'three')`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	b, err := openBacklog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.db.Close()
	for room, want := range map[string]int{"a": 6 + 2*payloadCost, "b": 5 + payloadCost, "": 11 + 3*payloadCost} {
		var bytes int
		if err := b.db.QueryRow(`SELECT bytes FROM sizes WHERE room = ?`, room).Scan(&bytes); err != nil || bytes != want {
			t.Errorf("room %q counted as %d bytes, want %d (%v)", room, bytes, want, err)
		}
	}
	if err := b.prune(time.Now()); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := b.db.QueryRow(`SELECT sum(bytes) FROM sizes`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d bytes counted after everything expired (%v)", left, err)
	}

	// What no longer fits goes when the database is opened.
	for i := range 100 {
		if _, err := b.add("room", []byte{byte(i)}, new(allowance)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.db.Exec(`PRAGMA user_version = 0`); err != nil {
		t.Fatal(err)
	}
	b.inAll = 50 * (1 + payloadCost)
	if err := b.recount(); err != nil {
		t.Fatal(err)
	}
	if items, err := b.after("room", 0); err != nil || len(items) == 0 || len(items) > 50 || items[len(items)-1].Data[0] != 99 {
		t.Errorf("%d payloads are left, want the newest 50 or fewer (%v)", len(items), err)
	}
}

// Many tiny payloads count for what they take on disk, and still come back in
// frames that apps can read.
func TestTinyPayloads(t *testing.T) {
	n, addr := start(t, Config{})
	const count = 50_000 // more than fit in one frame
	if _, err := n.backlog.db.Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < ?)
		INSERT INTO payloads (room, at, data) SELECT 'room', ?, x'01' FROM i`, count, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	var bytes int
	if err := n.backlog.db.QueryRow(`SELECT bytes FROM sizes WHERE room = 'room'`).Scan(&bytes); err != nil || bytes != count*(1+payloadCost) {
		t.Errorf("counted as %d bytes (%v)", bytes, err)
	}
	// Bob's read limit would end his connection if a frame were too large.
	if stored := connect(t, addr, newIdentity(t), "").catchUp("room"); len(stored) != count {
		t.Errorf("Bob got %d payloads, want %d", len(stored), count)
	}
}

// Nobody can push out what others stored by filling many rooms of their own, but
// a full room that keeps going costs nothing.
func TestStoringALot(t *testing.T) {
	b, err := openBacklog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.db.Close()
	b.perRoom, b.inAll = 200<<10, 1<<20
	count := func(room string) (n int) {
		if err := b.db.QueryRow(`SELECT count(*) FROM payloads WHERE room = ?`, room).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	alice, mallory := new(allowance), new(allowance)
	for i := range 500 {
		if _, err := b.add("den", make([]byte, 1000), alice); err != nil {
			t.Fatalf("Alice's message %d: %v", i, err)
		}
	}
	before, refused := count("den"), 0
	for i := range 2000 {
		_, err := b.add(fmt.Sprint("made up ", i), make([]byte, 1000), mallory)
		if errors.Is(err, errTooMuch) {
			refused++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if left := count("den"); refused == 0 || left != before {
		t.Errorf("%d of %d messages are left, after refusing %d", left, before, refused)
	}

	// Others fill the node, and the oldest go. What was just stored stays.
	for i := range 4 {
		by := new(allowance)
		for range 200 {
			n, err := b.add(fmt.Sprint("room ", i), make([]byte, 1000), by)
			if err != nil {
				t.Fatal(err)
			}
			if items, err := b.after(fmt.Sprint("room ", i), n-1); err != nil || len(items) != 1 {
				t.Fatalf("payload %d is gone already (%v)", n, err)
			}
		}
	}

	// What couldn't be stored doesn't count for anyone.
	if _, err := b.db.Exec(`UPDATE sizes SET bytes = 1 << 40 WHERE room = ''`); err != nil {
		t.Fatal(err)
	}
	carol := new(allowance)
	if _, err := b.add("den", make([]byte, 1000), carol); err == nil || !carol.unused(time.Now()) {
		t.Errorf("storing: %v, and it counts for Carol: %v", err, !carol.unused(time.Now()))
	}
}

// What the node won't store for someone still reaches those who are online. It
// isn't confirmed, so that the app tries again.
func TestRefusedPayload(t *testing.T) {
	n, addr := start(t, Config{})
	alice, bob := connect(t, addr, newIdentity(t), ""), connect(t, addr, newIdentity(t), "")
	alice.catchUp("room")
	bob.catchUp("room")
	limit := func(bytes int64) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.backlog.inAll = bytes
	}
	limit(0)
	alice.send(proto.TSend, proto.Send{Room: "room", Data: []byte("one"), Keep: true, Ref: 1})
	if m := next[proto.Message](bob, proto.TMessage); string(m.Data) != "one" || m.N != 0 {
		t.Errorf("Bob got %q, stored as %d", m.Data, m.N)
	}
	limit(1 << 20)
	alice.send(proto.TSend, proto.Send{Room: "room", Data: []byte("two"), Keep: true, Ref: 2})
	if a := next[proto.Ack](alice, proto.TAck); a.Ref != 2 {
		t.Errorf("payload %d was confirmed", a.Ref)
	}
	if m := next[proto.Message](bob, proto.TMessage); string(m.Data) != "two" || m.N == 0 {
		t.Errorf("Bob got %q, stored as %d", m.Data, m.N)
	}
}

// Someone with many sessions can't make the node hold much more than with a few.
func TestQueuesOfOneSource(t *testing.T) {
	from, kicked, frame := &source{}, 0, make([]byte, 1<<20)
	var all []*session
	for range 100 {
		s := &session{source: from, out: make(chan []byte, maxQueuedFrames), kick: func(error) { kicked++ }}
		s.sendRaw(frame)
		all = append(all, s)
	}
	held := 0
	for _, s := range all {
		held += len(s.out) * len(frame)
	}
	if held > maxQueuedPerSource || kicked == 0 {
		t.Errorf("%d MB are waiting, and %d sessions were ended", held>>20, kicked)
	}
	for _, s := range all {
		s.end()
		s.sendRaw(frame) // too late to count
	}
	if left := from.queued.Load(); left != 0 {
		t.Errorf("%d bytes still count", left)
	}
}

func TestAllowance(t *testing.T) {
	var a allowance
	now := time.Now()
	for _, v := range []struct {
		after time.Duration
		n     int64
		ok    bool
	}{
		{0, 80, true}, {0, 21, false}, {0, 20, true}, {0, 1, false},
		{keepFor / 2, 51, false}, {0, 50, true}, // half came back
		{0, -30, true}, {0, 30, true}, {0, 1, false}, // so does what makes room
		{keepFor * 2, 101, false}, {0, 100, true},
	} {
		now = now.Add(v.after)
		if ok := a.take(v.n, 100, now); ok != v.ok {
			t.Errorf("%d after %v: %v", v.n, v.after, ok)
		}
	}
	if a.unused(now) || !a.unused(now.Add(keepFor+time.Minute)) {
		t.Error("it should be unused after a while")
	}
}

func TestSources(t *testing.T) {
	n, _ := start(t, Config{})
	n.mu.Lock()
	same := func(a, b string) bool { return n.sourceOf(a, "alice") == n.sourceOf(b, "bob") }
	for _, v := range []struct {
		a, b string
		same bool
	}{
		{"203.0.113.7:1", "203.0.113.7:2", true},
		{"203.0.113.7:1", "203.0.113.8:1", false},
		{"[2001:db8:1:2::3]:1", "[2001:db8:1:2:ffff::4]:1", true},
		{"[2001:db8:1:2::3]:1", "[2001:db8:1:3::3]:1", false},
		{"127.0.0.1:1", "127.0.0.1:1", false}, // a proxy, so their keys count
		{"192.168.1.2:1", "192.168.1.2:1", false},
	} {
		if same(v.a, v.b) != v.same {
			t.Errorf("%s and %s: same source %v", v.a, v.b, !v.same)
		}
	}
	kept := n.sourceOf("203.0.113.7:1", "")
	n.mu.Unlock()
	kept.messages.take(1<<20, maxBytes/4, time.Now())
	n.forgetSources(time.Now())
	if len(n.sources) != 1 {
		t.Errorf("%d sources are left, want the one that stored something", len(n.sources))
	}
}

// An app that is in many large servers enters all of them at once, and the node
// still answers it meanwhile.
func TestEnteringManyRooms(t *testing.T) {
	n, addr := start(t, Config{})
	const rooms = 8
	n.mu.Lock()
	for i := range rooms {
		r := &room{members: map[*session][]byte{}, calls: map[string]*call{}}
		for range maxSessionsPerRoom - 1 {
			r.members[&session{source: &source{}, out: make(chan []byte, 1), kick: func(error) {}}] = make([]byte, maxProfile)
		}
		n.rooms[fmt.Sprint("room ", i)] = r
	}
	n.mu.Unlock()
	bob := connect(t, addr, newIdentity(t), "")
	began := time.Now()
	for i := range rooms {
		bob.join(fmt.Sprint("room ", i))
	}
	bob.send(proto.TSend, proto.Send{Room: "room 0", Data: []byte("hi"), Keep: true, Ref: 1})
	next[proto.Ack](bob, proto.TAck)
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("entering %d rooms took %v", rooms, took)
	}
}

// Someone who enters a room again and again, which changes their profile,
// pays for the list of members that everyone gets each time.
func TestRejoining(t *testing.T) {
	_, addr := start(t, Config{})
	profile := make([]byte, maxProfile)
	for range 20 {
		connect(t, addr, newIdentity(t), "").send(proto.TJoin, proto.Join{Room: "room", Profile: profile})
	}
	mallory := connect(t, addr, newIdentity(t), "")
	mallory.catchUp("room")
	began := time.Now()
	const times = 16 // each sends about 30 KB to 21 members
	for range times {
		mallory.send(proto.TJoin, proto.Join{Room: "room", Profile: profile})
	}
	mallory.send(proto.TSend, proto.Send{Room: "room", Data: []byte("hi"), Keep: true, Ref: 1})
	next[proto.Ack](mallory, proto.TAck)
	if took := time.Since(began); took < time.Second {
		t.Errorf("entering %d times took %v", times, took)
	}
}

// Nobody can get others disconnected who read at a normal pace, by sending a
// lot. What isn't stored is left out for someone who falls far behind.
func TestFlood(t *testing.T) {
	_, addr := start(t, Config{})
	bob, hello := dial(t, addr)
	id := newIdentity(t)
	bob.send(proto.TAuth, proto.Auth{Version: proto.Version, Key: id.Key(), Host: addr, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
	target := next[proto.Ready](bob, proto.TReady).Session
	bob.catchUp("room")

	// Mallory connects many times, and sends Bob as much as the node lets her,
	// while Bob doesn't read.
	mallory, big := newIdentity(t), make([]byte, proto.MaxPayload)
	until := time.Now().Add(2 * time.Second)
	var flood sync.WaitGroup
	for i := range 8 {
		a := connect(t, addr, mallory, fmt.Sprint(i))
		a.catchUp("room")
		drain(a)
		frame := encode(proto.TSend, proto.Send{Room: "room", To: target, Data: big})
		flood.Go(func() {
			for time.Now().Before(until) && a.ws.Write(t.Context(), websocket.MessageText, frame) == nil {
			}
		})
	}
	flood.Wait()
	alice := connect(t, addr, newIdentity(t), "")
	alice.catchUp("room")
	alice.send(proto.TSend, proto.Send{Room: "room", Data: []byte("still there?"), Keep: true})
	got := 0
	for {
		m := next[proto.Message](bob, proto.TMessage)
		if m.N != 0 {
			break
		}
		got++
	}
	t.Logf("Bob got %d of Mallory's messages", got)
}

func startWithCalls(t *testing.T) string {
	t.Helper()
	free, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	free.Close()
	media, err := sfu.New(sfu.Config{Port: free.LocalAddr().(*net.UDPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { media.Close() })
	_, addr := start(t, Config{SFU: media})
	return addr
}

func TestOfferTooLarge(t *testing.T) {
	alice := connect(t, startWithCalls(t), newIdentity(t), "")
	alice.join("room")
	alice.send(proto.TCallJoin, proto.CallJoin{Room: "room", Call: "lounge"})
	next[proto.Calls](alice, proto.TCalls)
	alice.send(proto.TRTC, proto.RTC{Target: proto.TargetPub, SDP: "nonsense"})
	next[proto.CallFailed](alice, proto.TFailed) // which leaves her connected
	alice.send(proto.TRTC, proto.RTC{Target: proto.TargetPub, SDP: strings.Repeat("x", proto.MaxFrame/2)})
	for {
		if f, err := alice.read(); err != nil {
			break
		} else if f.Type == proto.TFailed {
			t.Fatal("the node kept someone with an offer that is too large")
		}
	}
}

// Everyone can have one camera on at a time, and send it a second time for slow lines.
func TestCamera(t *testing.T) {
	addr := startWithCalls(t)
	alice := connect(t, addr, newIdentity(t), "")
	alice.join("room")
	alice.send(proto.TCallJoin, proto.CallJoin{Room: "room", Call: "lounge"})
	alice.send(proto.TPublish, proto.Share{ID: "one", Kind: proto.KindCamera})
	alice.send(proto.TPublish, proto.Share{ID: "two", Kind: proto.KindCamera})
	alice.send(proto.TPublish, proto.Share{ID: "three", Kind: "hologram"})
	alice.send(proto.TPublish, proto.Share{ID: "screen", Kind: proto.KindScreen})
	alice.send(proto.TUnpublish, proto.Unpublish{ID: "one"})
	alice.send(proto.TPublish, proto.Share{ID: "two", Kind: proto.KindCamera})
	alice.send(proto.TPublish, proto.Share{ID: "small", Kind: proto.KindSmall})
	alice.send(proto.TPublish, proto.Share{ID: "smaller", Kind: proto.KindSmall})
	alice.send(proto.TStatus, proto.Status{View: strings.Repeat("x", maxView+1)})
	alice.send(proto.TStatus, proto.Status{Most: strings.Repeat("x", maxView+1)})
	alice.send(proto.TStatus, proto.Status{View: "all", Most: "medium"})
	// Every change is announced, and refusals change nothing.
	var got []string
	for len(got) < 7 {
		for _, c := range next[proto.Calls](alice, proto.TCalls).Calls {
			var ids []string
			for _, s := range c.Participants[0].Shares {
				ids = append(ids, s.ID)
			}
			got = append(got, strings.Join(append(ids, c.Participants[0].View, c.Participants[0].Most), " "))
		}
	}
	want := []string{" ", "one  ", "one screen  ", "screen  ", "screen two  ", "screen two small  ", "screen two small all medium"}
	if !slices.Equal(got, want) {
		t.Errorf("Alice shared %q, want %q", got, want)
	}
}

// A member who asks gets the newest picture of a screen, and nobody else hears anything of that.
func TestStills(t *testing.T) {
	addr := startWithCalls(t)
	alice := connect(t, addr, newIdentity(t), "")
	bob := connect(t, addr, newIdentity(t), "")
	eve := connect(t, addr, newIdentity(t), "")
	alice.catchUp("room")
	bob.catchUp("room")
	eve.catchUp("elsewhere")

	// got returns the pictures that have come. The node always answers what is asked last here.
	got := func(a *app) (stills []string) {
		t.Helper()
		a.send(proto.TBox, proto.Box{ID: "none"})
		for {
			f, err := a.read()
			if err != nil {
				t.Fatal(err)
			}
			switch f.Type {
			case proto.TStill:
				var d proto.Still
				if err := json.Unmarshal(f.Data, &d); err != nil || d.Room != "room" {
					t.Fatalf("got %s, %v", f.Data, err)
				}
				stills = append(stills, d.ID+" "+string(d.Data))
			case proto.TBox:
				return stills
			}
		}
	}
	show := func(id, picture string) {
		alice.send(proto.TStill, proto.Still{ID: id, Data: []byte(picture)})
	}
	expect := func(what string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}
	ask := func(a *app, ids ...string) []string {
		t.Helper()
		expect("whoever shares", got(alice)) // and then the node has what she sent
		for _, id := range ids {
			a.send(proto.TStill, proto.Still{Room: "room", ID: id})
		}
		return got(a)
	}

	show("screen", "too early")
	alice.send(proto.TCallJoin, proto.CallJoin{Room: "room", Call: "lounge"})
	alice.send(proto.TPublish, proto.Share{ID: "camera", Kind: proto.KindCamera})
	alice.send(proto.TPublish, proto.Share{ID: "screen", Kind: proto.KindScreen})
	alice.send(proto.TPublish, proto.Share{ID: "second", Kind: proto.KindScreen})
	expect("before there is one", ask(bob, "screen"))
	show("camera", "not a screen")
	show("screen", "first")
	show("screen", "newest")
	show("screen", strings.Repeat("x", proto.MaxStill+1))
	show("second", "other")
	expect("a member who doesn't ask", got(bob))
	expect("a member who asks", ask(bob, "camera", "screen", "second", "screen"), "screen newest", "second other", "screen newest")
	expect("someone who isn't in the room", ask(eve, "screen"))

	bob.send(proto.TCallJoin, proto.CallJoin{Room: "room", Call: "office"})
	bob.send(proto.TPublish, proto.Share{ID: "screen", Kind: proto.KindScreen})
	bob.send(proto.TStill, proto.Still{ID: "screen", Data: []byte("made up")})
	expect("after someone in another call took its id", ask(bob, "screen"), "screen newest")

	alice.send(proto.TUnpublish, proto.Unpublish{ID: "screen"})
	expect("after a screen ended", ask(bob, "screen", "second"), "second other")
	alice.send(proto.TCallLeave, struct{}{})
	expect("after the call", ask(bob, "second"))
}

// drain reads and forgets what an app gets.
func drain(a *app) {
	go func() {
		for {
			if _, _, err := a.ws.Read(context.Background()); err != nil {
				return
			}
		}
	}()
}
