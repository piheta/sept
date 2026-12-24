package node

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
)

// enter connects to a node, enters a room and returns the ticket for its files.
func enter(t *testing.T, addr string, id *identity.Identity, room string) (*app, string) {
	t.Helper()
	return enterAs(t, addr, id, "", room)
}

func enterAs(t *testing.T, addr string, id *identity.Identity, instance, room string) (*app, string) {
	t.Helper()
	a, hello := dial(t, addr)
	a.send(proto.TAuth, proto.Auth{Version: proto.Version, Key: id.Key(), Host: addr, Instance: instance, Sig: id.SignRaw(proto.AuthMessage(addr, hello.Nonce))})
	ticket := next[proto.Ready](a, proto.TReady).Files
	a.catchUp(room)
	return a, ticket
}

// move moves a piece of a file and returns the answer.
func move(t *testing.T, method, url, ticket string, body []byte) (status int, got []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+ticket)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, err = io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, got
}

func TestFiles(t *testing.T) {
	_, addr := start(t, Config{Token: ""})
	alice := newIdentity(t)
	laptop, ticket := enter(t, addr, alice, "den")
	_, bob := enter(t, addr, newIdentity(t), "den")
	_, eve := enter(t, addr, newIdentity(t), "elsewhere")

	piece := []byte("sealed")
	path := "den/" + proto.PieceID(piece)
	big := make([]byte, proto.MaxPiece+1)
	for _, v := range []struct {
		what, method, path, ticket string
		body                       []byte
		status                     int
	}{
		{"no ticket", "PUT", path, "", piece, 403},
		{"another room", "PUT", path, eve, piece, 403},
		{"damaged", "PUT", path, ticket, []byte("sealex"), 400},
		{"too large", "PUT", "den/" + proto.PieceID(big), ticket, big, 400},
		{"not there yet", "GET", path, bob, nil, 404},
		{"put", "PUT", path, ticket, piece, 200},
		{"put again", "PUT", path, bob, piece, 200},
		{"get", "GET", path, bob, nil, 200},
		{"get from another room", "GET", path, eve, nil, 403},
		{"not theirs to delete", "DELETE", path, bob, nil, 200},
		{"still there", "GET", path, bob, nil, 200},
		{"delete", "DELETE", path, ticket, nil, 200},
		{"deleted", "GET", path, bob, nil, 404},
		{"unknown method", "POST", path, ticket, piece, 405},
	} {
		req, err := http.NewRequest(v.method, "http://"+addr+"/files/"+v.path, bytes.NewReader(v.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+v.ticket)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", v.what, err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != v.status || (v.method == "GET" && v.status == 200 && !bytes.Equal(body, piece)) {
			t.Errorf("%s: status %d, %q", v.what, res.StatusCode, body)
		}
	}

	laptop.ws.CloseNow()
	for status := 0; status != http.StatusForbidden; {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+addr+"/files/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+ticket)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		status = res.StatusCode
	}
}

// A server left a room, and only word of that stays there.
func TestEmptyingRoom(t *testing.T) {
	n, addr := start(t, Config{})
	piece := []byte("sealed")
	file := func(room string) string { return "http://" + addr + "/files/" + room + "/" + proto.PieceID(piece) }
	fill := func(room string) (*app, string) {
		t.Helper()
		a, ticket := enter(t, addr, newIdentity(t), room)
		for _, once := range []bool{false, true} {
			a.send(proto.TSend, proto.Send{Room: room, Data: []byte("hi"), Keep: true, Once: once})
		}
		if status, _ := move(t, "PUT", file(room), ticket, piece); status != http.StatusOK {
			t.Fatalf("status %d", status)
		}
		return a, ticket
	}
	alice, hers := fill("old")
	bob, his := fill("other")
	has := func(room string, status int, want ...string) {
		t.Helper()
		a, ticket := alice, hers
		if room == "other" {
			a, ticket = bob, his
		}
		a.send(proto.TLeave, proto.Leave{Room: room})
		var got []string
		for _, item := range a.catchUp(room) {
			got = append(got, string(item.Data))
		}
		if found, _ := move(t, "GET", file(room), ticket, nil); found != status || !slices.Equal(got, want) {
			t.Errorf("%s has %q, and its file has status %d", room, got, found)
		}
	}
	limit := func(bytes int64) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.backlog.inAll = bytes
	}
	word := proto.Send{Room: "old", Data: []byte("over there"), Keep: true, Alone: true}
	bob.send(proto.TSend, word) // who isn't in that room
	has("other", http.StatusOK, "hi", "hi")
	limit(0) // the node won't take it
	alice.send(proto.TSend, word)
	has("old", http.StatusOK, "hi", "hi")
	limit(1 << 20)
	alice.send(proto.TSend, word)
	has("old", http.StatusNotFound, "over there")
	has("other", http.StatusOK, "hi", "hi")
}

// Someone who asks for a piece many times over, on many connections, and doesn't
// read the answers can't fill up the node's memory or keep others from their files.
func TestUnreadPieces(t *testing.T) {
	_, addr := start(t, Config{})
	id := newIdentity(t)
	_, mallory := enter(t, addr, id, "den")
	tickets := []string{mallory}
	for i := range 19 {
		_, ticket := enterAs(t, addr, id, fmt.Sprint(i), "den")
		tickets = append(tickets, ticket)
	}
	_, bob := enter(t, addr, newIdentity(t), "den")
	big := make([]byte, proto.MaxPiece)
	for i := range big {
		big[i] = byte(i * 7)
	}
	url := "http://" + addr + "/files/den/" + proto.PieceID(big)
	if status, _ := move(t, "PUT", url, mallory, big); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	heap := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapInuse
	}
	before := heap()
	for i := range 400 {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.(*net.TCPConn).SetReadBuffer(1024)
		fmt.Fprintf(c, "GET /files/den/%s HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer %s\r\n\r\n", proto.PieceID(big), tickets[i%len(tickets)])
	}
	time.Sleep(time.Second)
	grew := (int64(heap()) - int64(before)) >> 20
	if grew > 3*piecesPerSource {
		t.Errorf("the node took %d MB more memory", grew)
	}
	began := time.Now()
	if status, got := move(t, "GET", url, bob, nil); status != http.StatusOK || !bytes.Equal(got, big) {
		t.Errorf("Bob got status %d and %d bytes", status, len(got))
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("Bob waited %v", took)
	}
}
