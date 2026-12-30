// Package client keeps an app connected to a node.
package client

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	mathrand "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
)

const (
	dialTimeout  = 10 * time.Second
	writeTimeout = 20 * time.Second
	maxBackoff   = 5 * time.Second // a call that lost its node goes on that much later

	// windowsRefused is ECONNREFUSED on Windows, where syscall has another value for it.
	windowsRefused = syscall.Errno(10061)
)

// pingEvery is how often we ask the node whether it is still there.
var pingEvery = 20 * time.Second

var ErrOffline = errors.New("not connected")

// Conn is a connection that re-establishes itself until its context ends.
type Conn struct {
	Address string // [token][~pin]@host:port, see invite.NormalizeNode
	ID      *identity.Identity
	// These are called from one goroutine, in order. OnRefused is for each time that a
	// node doesn't let us in, and not for one that can't be reached.
	OnOnline  func(proto.Ready)
	OnFrame   func(proto.Frame)
	OnOffline func()
	OnRefused func(*Refused)

	mu     sync.Mutex
	out    chan outgoing // nil while offline
	ticket string        // gives access to files while online
	heard  time.Time     // see Heard
}

type outgoing struct {
	kind string
	data any
}

// Refused is the error of a node that doesn't let us in.
type Refused struct {
	Host, Reason string // in words for people
	TooOld       bool   // this version of Sept is, for the node
}

func (r *Refused) Error() string {
	return fmt.Sprintf("the node at %s refused the connection: %s", r.Host, r.Reason)
}

// queueSize is how many frames may wait for a slow network.
const queueSize = 1024

// Check connects once, to find out whether an address leads to a usable node.
func Check(ctx context.Context, address string, id *identity.Identity) error {
	ws, _, err := dial(ctx, address, id, rand.Text())
	if err != nil {
		return err
	}
	return ws.Close(websocket.StatusNormalClosure, "")
}

// Leave stores a payload in a room on a node that we don't stay connected to, and with
// alone in the place of everything that is stored there.
func Leave(ctx context.Context, address string, id *identity.Identity, room string, data []byte, alone bool) error {
	_, err := visit(ctx, address, id, proto.TAck,
		// What is stored there already doesn't matter, and nobody has to know that we came.
		outgoing{proto.TJoin, proto.Join{Room: room, Since: math.MaxInt64}},
		outgoing{proto.TSend, proto.Send{Room: room, Data: data, Keep: true, Alone: alone}})
	return err
}

// Box puts something into a box on a node or looks into it, and returns what the node says.
func Box(ctx context.Context, address string, id *identity.Identity, b proto.Box) (answer proto.Box, err error) {
	f, err := visit(ctx, address, id, proto.TBox, outgoing{proto.TBox, b})
	if err == nil {
		err = json.Unmarshal(f.Data, &answer)
	}
	if answer.Error != "" {
		err = errors.New(answer.Error)
	}
	return answer, err
}

// visit sends frames to a node that we don't stay connected to, and waits for one of this type.
func visit(ctx context.Context, address string, id *identity.Identity, answer string, frames ...outgoing) (f proto.Frame, err error) {
	ws, _, err := dial(ctx, address, id, rand.Text())
	if err != nil {
		return f, err
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for _, v := range frames {
		if err := writeFrame(ctx, ws, v.kind, v.data); err != nil {
			return f, err
		}
	}
	for f.Type != answer {
		if f, err = readFrame(ctx, ws); err != nil {
			return f, err
		}
	}
	_ = ws.Close(websocket.StatusNormalClosure, "") // we have what we came for
	return f, nil
}

// Run blocks until ctx ends.
func (c *Conn) Run(ctx context.Context) {
	_, host := invite.SplitToken(c.Address)
	backoff, instance := time.Second, rand.Text()
	for ctx.Err() == nil {
		ws, ready, err := dial(ctx, c.Address, c.ID, instance)
		if err == nil {
			backoff = time.Second
			err = c.serve(ctx, ws, ready)
		}
		if ctx.Err() != nil {
			return
		}
		slog.Info("disconnected from node", "node", host, "error", err)
		if refused, ok := errors.AsType[*Refused](err); ok {
			c.OnRefused(refused)
		}
		select {
		case <-time.After(backoff/2 + mathrand.N(backoff)):
		case <-ctx.Done():
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// serve runs one connection until it breaks.
func (c *Conn) serve(ctx context.Context, ws *websocket.Conn, ready proto.Ready) error {
	ctx, cancel := context.WithCancel(ctx)
	out := make(chan outgoing, queueSize)
	c.mu.Lock()
	c.out, c.ticket, c.heard = out, ready.Files, time.Now().Round(0)
	c.mu.Unlock()
	var writer sync.WaitGroup
	writer.Go(func() {
		defer ws.CloseNow() // ends the read loop below
		c.write(ctx, ws, out)
	})

	c.OnOnline(ready)
	var err error
	for {
		var f proto.Frame
		if f, err = readFrame(ctx, ws); err != nil {
			break
		}
		c.OnFrame(f)
	}

	c.mu.Lock()
	c.out = nil
	c.mu.Unlock()
	cancel()
	writer.Wait()
	c.OnOffline()
	return err
}

func (c *Conn) write(ctx context.Context, ws *websocket.Conn, out <-chan outgoing) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		var err error
		select {
		case f := <-out:
			err = writeFrame(ctx, ws, f.kind, f.data)
		case <-ping.C:
			asked := time.Now().Round(0)
			pctx, done := context.WithTimeout(ctx, pingEvery/2)
			if err = ws.Ping(pctx); err == nil {
				c.mu.Lock()
				c.heard = asked
				c.mu.Unlock()
			}
			done()
		case <-ctx.Done():
			return
		}
		if err != nil {
			return
		}
	}
}

// Heard returns when we last asked the node whether it's there, and it was. By then we had all that it had sent before.
// That is by the clock on the wall, which goes on while the computer sleeps.
func (c *Conn) Heard() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.heard
}

// Send queues a frame without waiting for the network. Frames still queued when
// the connection breaks are lost; the sync protocol makes up for that.
func (c *Conn) Send(kind string, data any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.out == nil {
		return ErrOffline
	}
	select {
	case c.out <- outgoing{kind, data}:
		return nil
	default:
		return errors.New("the connection is too slow")
	}
}

func dial(ctx context.Context, address string, id *identity.Identity, instance string) (*websocket.Conn, proto.Ready, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	token, host, base, web := route(address)
	header := http.Header{}
	if token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	ws, res, err := websocket.Dial(ctx, base+"/ws", &websocket.DialOptions{HTTPHeader: header, HTTPClient: web})
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			if token != "" {
				return nil, proto.Ready{}, &Refused{Host: host, Reason: "wrong access token"}
			}
			return nil, proto.Ready{}, &Refused{Host: host, Reason: "it needs an access token, as in token@" + host}
		}
		if res != nil {
			return nil, proto.Ready{}, fmt.Errorf("something answers at %s, but it isn't a Sept node (HTTP %d)", host, res.StatusCode)
		}
		return nil, proto.Ready{}, fmt.Errorf("can't reach a node at %s: %s", host, cause(err))
	}
	ws.SetReadLimit(proto.MaxFrame)
	ready, err := login(ctx, ws, host, id, instance)
	if err != nil {
		ws.CloseNow()
		var closed websocket.CloseError
		if errors.As(err, &closed) && closed.Reason != "" {
			return nil, ready, &Refused{Host: host, Reason: closed.Reason, TooOld: closed.Code == proto.TooOld}
		}
		return nil, ready, fmt.Errorf("the node at %s refused the connection: %w", host, err)
	}
	if ready.Version < proto.Oldest {
		ws.Close(websocket.StatusNormalClosure, "")
		return nil, ready, &Refused{Host: host, Reason: "it's too old. Whoever runs it has to update it"}
	}
	return ws, ready, nil
}

// cause puts a failed connection into words for the person who typed the address.
func cause(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	switch {
	case errors.Is(err, errOtherKey):
		return errOtherKey.Error()
	case errors.As(err, &dns) && dns.IsNotFound:
		return "there is no such address"
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, windowsRefused):
		return "nothing is running there"
	case errors.Is(err, context.DeadlineExceeded):
		return "it didn't answer in time"
	case errors.As(err, &cert):
		return "its TLS certificate isn't valid: " + cert.Err.Error()
	case errors.As(err, &record):
		return "it doesn't use TLS, which is required outside your own network"
	}
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err.Error()
		}
		err = inner
	}
}

func login(ctx context.Context, ws *websocket.Conn, host string, id *identity.Identity, instance string) (ready proto.Ready, err error) {
	var hello proto.Hello
	if f, err := readFrame(ctx, ws); err != nil {
		return ready, err
	} else if f.Type != proto.THello || json.Unmarshal(f.Data, &hello) != nil || len(hello.Nonce) != proto.NonceSize {
		return ready, errors.New("it doesn't speak our protocol")
	}
	if err := writeFrame(ctx, ws, proto.TAuth, proto.Auth{
		Version: proto.Version, Key: id.Key(), Host: host, Instance: instance, Sig: id.SignRaw(proto.AuthMessage(host, hello.Nonce)),
	}); err != nil {
		return ready, err
	}
	f, err := readFrame(ctx, ws)
	if err == nil && (f.Type != proto.TReady || json.Unmarshal(f.Data, &ready) != nil) {
		err = errors.New("unexpected reply")
	}
	return ready, err
}

// route returns what it takes to get to a node: the access token, its host and
// port, the start of its URLs, and the client to use for them.
func route(address string) (token, host, base string, web *http.Client) {
	token, host = invite.SplitToken(address)
	token, pin := invite.SplitPin(token)
	if pin != "" {
		return token, host, "https://" + host, pinnedTo(pin)
	}
	return token, host, scheme(host) + "://" + host, plain
}

// scheme insists on TLS except for addresses that stay on this machine or
// network, where certificates are rarely available.
func scheme(hostport string) string {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return "https"
	}
	if host == "localhost" {
		return "http"
	}
	if ip, err := netip.ParseAddr(host); err == nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
		return "http"
	}
	return "https"
}

var (
	errOtherKey = errors.New("its key isn't the one this address was made for, so it may not be your node")
	pinned      sync.Map // the *http.Client for each pin, as it keeps connections open
	// plain is the client for addresses without a pin.
	plain = &http.Client{CheckRedirect: stay}
)

// stay keeps clients from following redirects. A node never sends us elsewhere,
// and whoever does could lead us anywhere, also into the local network, and Go
// passes the token or ticket on to the same host.
func stay(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// pinnedTo returns a client that only talks to the node with this key. The
// handshake fails for any other, so nothing is sent to it, and no token either.
func pinnedTo(pin string) *http.Client {
	if web, ok := pinned.Load(pin); ok {
		return web.(*http.Client)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = pinnedTLS(pin)
	web, _ := pinned.LoadOrStore(pin, &http.Client{Transport: transport, CheckRedirect: stay})
	return web.(*http.Client)
}

func pinnedTLS(pin string) *tls.Config {
	return &tls.Config{
		// Nobody vouches for these certificates and the names in them mean
		// nothing. The key is what counts, and the address says which one it is.
		InsecureSkipVerify: true,
		// Unlike VerifyPeerCertificate, this also runs for resumed sessions.
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 || invite.Pin(state.PeerCertificates[0]) != pin {
				return errOtherKey
			}
			return nil
		},
	}
}

func readFrame(ctx context.Context, ws *websocket.Conn) (proto.Frame, error) {
	var f proto.Frame
	_, data, err := ws.Read(ctx)
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(data, &f)
}

func writeFrame(ctx context.Context, ws *websocket.Conn, kind string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	frame, err := json.Marshal(proto.Frame{Type: kind, Data: raw})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return ws.Write(ctx, websocket.MessageText, frame)
}
