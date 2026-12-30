package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/node"
	"github.com/piheta/sept/internal/proto"
)

// startNode runs a node with a certificate that nobody vouches for.
func startNode(t *testing.T, token string) (host, pin string) {
	t.Helper()
	n, err := node.New(node.Config{Dir: t.TempDir(), Token: token})
	if err != nil {
		t.Fatal(err)
	}
	srv := serveTLS(t, n)
	t.Cleanup(func() { n.Close() })
	return srv.Listener.Addr().String(), invite.Pin(srv.Certificate())
}

func serveTLS(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func newIdentity(t *testing.T) *identity.Identity {
	t.Helper()
	id, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPin(t *testing.T) {
	host, pin := startNode(t, "s3cret")
	other := invite.Pin(&x509.Certificate{RawSubjectPublicKeyInfo: []byte("another key")})
	id := newIdentity(t)
	for _, c := range []struct{ what, address, problem string }{
		{"the right pin", "s3cret~" + pin + "@" + host, ""},
		{"the wrong token", "guess~" + pin + "@" + host, "wrong access token"},
		{"no token", "~" + pin + "@" + host, "needs an access token"},
		{"the pin of another key", "s3cret~" + other + "@" + host, errOtherKey.Error()},
		{"no pin, so no TLS either on this machine", "s3cret@" + host, "isn't a Sept node"},
	} {
		err := Check(t.Context(), c.address, id)
		if (c.problem == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%s: %v", c.what, err)
		}
	}
}

// Nothing may reach whoever has another key, least of all the access token.
func TestNothingForOtherKeys(t *testing.T) {
	var requests atomic.Int32
	srv := serveTLS(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	host := srv.Listener.Addr().String()
	other := invite.Pin(&x509.Certificate{RawSubjectPublicKeyInfo: []byte("another key")})
	address := "s3cret~" + other + "@" + host
	if err := Check(t.Context(), address, newIdentity(t)); err == nil {
		t.Error("connected to another key")
	}
	c := &Conn{Address: address, out: make(chan outgoing), ticket: "ticket"}
	if _, err := c.request(t.Context(), http.MethodPut, "room", "piece", []byte("data")); err == nil || !strings.Contains(err.Error(), errOtherKey.Error()) {
		t.Errorf("a piece of a file: %v", err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("it got %d requests", n)
	}
	// It does answer those who know its key.
	c.Address = "s3cret~" + invite.Pin(srv.Certificate()) + "@" + host
	if _, err := c.request(t.Context(), http.MethodPut, "room", "piece", []byte("data")); err != nil || requests.Load() != 1 {
		t.Errorf("with the right pin: %v", err)
	}
}

// The check has to hold for resumed sessions too, for which Go skips others.
func TestPinOnResumedSession(t *testing.T) {
	srv := serveTLS(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hi") }))
	pin := invite.Pin(srv.Certificate())
	other := invite.Pin(&x509.Certificate{RawSubjectPublicKeyInfo: []byte("another key")})
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		sessions := tls.NewLRUClientSessionCache(1)
		visit := func(pin string) (resumed bool, err error) {
			config := pinnedTLS(pin)
			config.ClientSessionCache, config.MaxVersion = sessions, version
			web := &http.Client{Transport: &http.Transport{TLSClientConfig: config, DisableKeepAlives: true}}
			res, err := web.Get(srv.URL)
			if err != nil {
				return false, err
			}
			defer res.Body.Close()
			_, err = io.ReadAll(res.Body)
			return res.TLS.DidResume, err
		}
		if resumed, err := visit(pin); err != nil || resumed {
			t.Fatalf("first visit: resumed %v, %v", resumed, err)
		}
		if resumed, err := visit(pin); err != nil || !resumed {
			t.Fatalf("second visit: resumed %v, %v", resumed, err)
		}
		if _, err := visit(other); err == nil {
			t.Errorf("TLS %x: a resumed session got around the pin", version)
		}
	}
}

// Whoever answers at an address can't send us on elsewhere, where we would
// bring the token or ticket.
func TestNoRedirects(t *testing.T) {
	var requests atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer elsewhere.Close()
	away := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer away.Close()
	address := "s3cret@" + away.Listener.Addr().String()
	if err := Check(t.Context(), address, newIdentity(t)); err == nil || !strings.Contains(err.Error(), "HTTP 307") {
		t.Errorf("connecting: %v", err)
	}
	c := &Conn{Address: address, out: make(chan outgoing), ticket: "ticket"}
	for _, method := range []string{http.MethodPut, http.MethodGet, http.MethodDelete} {
		if _, err := c.request(t.Context(), method, "room", "piece", []byte("data")); err == nil {
			t.Errorf("%s worked", method)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests went elsewhere", n)
	}
}

// A node that stores nothing more for us says so once, and not after half a minute
// of trying.
func TestRefusedPiece(t *testing.T) {
	var requests atomic.Int32
	full := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "the node has stored a lot for you lately", http.StatusTooManyRequests)
	}))
	defer full.Close()
	c := &Conn{Address: full.Listener.Addr().String(), out: make(chan outgoing), ticket: "ticket"}
	if err := c.Put(t.Context(), "room", []byte("data")); err == nil || !strings.Contains(err.Error(), "a lot for you lately") {
		t.Error(err)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// Nodes turn away apps that are too old. An app does the same with a node, which may be
// newer than itself.
func TestOlderNode(t *testing.T) {
	var version int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		_ = writeFrame(r.Context(), ws, proto.THello, proto.Hello{Nonce: make([]byte, proto.NonceSize)})
		_, _ = readFrame(r.Context(), ws)
		_ = writeFrame(r.Context(), ws, proto.TReady, proto.Ready{Version: version})
		_, _ = readFrame(r.Context(), ws)
	}))
	defer srv.Close()
	version = proto.Version + 1
	if err := Check(t.Context(), srv.Listener.Addr().String(), newIdentity(t)); err != nil {
		t.Errorf("a newer node: %v", err)
	}
	version = proto.Oldest - 1
	err := Check(t.Context(), srv.Listener.Addr().String(), newIdentity(t))
	if refused, ok := errors.AsType[*Refused](err); !ok || refused.TooOld || !strings.Contains(refused.Reason, "too old") {
		t.Errorf("an older node: %v", err)
	}
}

// We know when the node was last there. While it doesn't answer, that stays as it is.
func TestHeard(t *testing.T) {
	defer func(d time.Duration) { pingEvery = d }(pingEvery)
	pingEvery = 40 * time.Millisecond
	var asleep atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OnPingReceived: func(context.Context, []byte) bool { return !asleep.Load() }})
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		_ = writeFrame(r.Context(), ws, proto.THello, proto.Hello{Nonce: make([]byte, proto.NonceSize)})
		_, _ = readFrame(r.Context(), ws)
		_ = writeFrame(r.Context(), ws, proto.TReady, proto.Ready{Version: proto.Version})
		_, _ = readFrame(r.Context(), ws)
	}))
	defer srv.Close()
	began, offline := time.Now(), make(chan struct{}, 100)
	var online atomic.Int64 // since when, as that also counts
	c := &Conn{Address: srv.Listener.Addr().String(), ID: newIdentity(t), OnOffline: func() { offline <- struct{}{} }}
	c.OnOnline = func(proto.Ready) { online.Store(time.Now().UnixNano()) }
	ctx, cancel := context.WithCancel(t.Context())
	var running sync.WaitGroup
	running.Go(func() { c.Run(ctx) })
	defer running.Wait()
	defer cancel()
	for since := online.Load(); since == 0 || c.Heard().UnixNano() <= since; since = online.Load() {
		if time.Since(began) > 10*time.Second {
			t.Fatal("it doesn't notice that the node answers")
		}
		time.Sleep(time.Millisecond)
	}
	asleep.Store(true)
	last := time.Now()
	<-offline
	if heard := c.Heard(); heard.After(last) || heard.Before(began) {
		t.Errorf("the node was last there at %v, not at %v", last, heard)
	}
}

func TestPinnedClientsAreKept(t *testing.T) {
	a, b := invite.Pin(&x509.Certificate{}), invite.Pin(&x509.Certificate{RawSubjectPublicKeyInfo: []byte("b")})
	if pinnedTo(a) != pinnedTo(a) || pinnedTo(a) == pinnedTo(b) {
		t.Error("every pin should have one client of its own")
	}
	if token, host, base, web := route("t@203.0.113.7:7378"); token != "t" || host != "203.0.113.7:7378" || base != "https://203.0.113.7:7378" || web != plain {
		t.Errorf("without a pin: %q %q %q", token, host, base)
	}
	if _, _, base, _ := route("t@192.168.1.5:7378"); base != "http://192.168.1.5:7378" {
		t.Errorf("on the same network: %q", base)
	}
	if token, _, base, web := route("t~" + a + "@192.168.1.5:7378"); token != "t" || base != "https://192.168.1.5:7378" || web != pinnedTo(a) {
		t.Errorf("with a pin: %q %q", token, base)
	}
}
