package direct

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

// internet carries packets between made-up addresses.
type internet struct {
	mu    sync.Mutex
	hosts map[netip.AddrPort]func(b []byte, from netip.AddrPort)
}

func (n *internet) send(b []byte, from, to netip.AddrPort) {
	n.mu.Lock()
	deliver := n.hosts[to]
	n.mu.Unlock()
	if deliver != nil {
		deliver(append([]byte{}, b...), from)
	}
}

func (n *internet) host(at netip.AddrPort, deliver func([]byte, netip.AddrPort)) {
	n.mu.Lock()
	n.hosts[at] = deliver
	n.mu.Unlock()
}

// newInternet has a node that tells people their address.
func newInternet() (*internet, netip.AddrPort) {
	n, node := &internet{hosts: map[netip.AddrPort]func([]byte, netip.AddrPort){}}, netip.MustParseAddrPort("203.0.113.1:7390")
	n.host(node, func(b []byte, from netip.AddrPort) {
		if a := Reflect(b, from); a != nil {
			n.send(a, node, from)
		}
	})
	return n, node
}

type datagram struct {
	data []byte
	from netip.AddrPort
}

// router is a socket in a home network. It lets packets in only from where some
// were sent to. A strict one also uses another port for everyone.
type router struct {
	net           *internet
	local, public netip.AddrPort
	strict        bool
	in            chan datagram
	closed        chan struct{}
	once          sync.Once

	mu     sync.Mutex
	opened map[netip.AddrPort]netip.AddrPort // by destination, the port outside
}

func newRouter(n *internet, local, public string, strict bool) *router {
	return &router{
		net: n, local: netip.MustParseAddrPort(local), public: netip.MustParseAddrPort(public), strict: strict,
		in: make(chan datagram, 4096), closed: make(chan struct{}), opened: map[netip.AddrPort]netip.AddrPort{},
	}
}

func (r *router) WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error) {
	r.mu.Lock()
	outside, ok := r.opened[to]
	if !ok {
		outside = r.public
		if r.strict {
			outside = netip.AddrPortFrom(r.public.Addr(), r.public.Port()+uint16(len(r.opened)))
		}
		r.opened[to] = outside
	}
	r.mu.Unlock()
	if !ok {
		r.net.host(outside, func(b []byte, from netip.AddrPort) {
			r.mu.Lock()
			expected := r.opened[from] == outside
			r.mu.Unlock()
			if expected {
				select {
				case r.in <- datagram{b, from}:
				default:
				}
			}
		})
	}
	r.net.send(b, outside, to)
	return len(b), nil
}

func (r *router) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	select {
	case d := <-r.in:
		return copy(b, d.data), d.from, nil
	case <-r.closed:
		return 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (r *router) LocalAddr() net.Addr              { return net.UDPAddrFromAddrPort(r.local) }
func (r *router) SetDeadline(time.Time) error      { return nil }
func (r *router) SetReadDeadline(time.Time) error  { return nil }
func (r *router) SetWriteDeadline(time.Time) error { return nil }
func (r *router) Close() error                     { r.once.Do(func() { close(r.closed) }); return nil }

type person struct {
	socket  *Socket
	packets chan []byte
	knocks  chan []byte
	answer  func([]byte) ([]byte, error)
}

func (p *person) handlers() Handlers {
	return Handlers{
		Packet:   func(b []byte) { p.packets <- b },
		Question: func(b []byte) ([]byte, error) { return p.answer(b) },
	}
}

func newPerson(t *testing.T, c conn) *person {
	p := &person{packets: make(chan []byte, 4096), knocks: make(chan []byte, 16)}
	p.answer = func([]byte) ([]byte, error) { return nil, errors.New("no") }
	knock := func(b []byte, _ netip.AddrPort) { p.knocks <- b }
	if c != nil {
		p.socket = open(c, nil, knock)
	} else {
		var err error
		if p.socket, err = Listen(0, knock); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = p.socket.Close() })
	return p
}

// connect has a offer and b answer, as two apps do.
func connect(t *testing.T, a, b *person, timeout time.Duration, nodes ...netip.AddrPort) (*Link, *Link, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	ours, err := a.socket.NewAttempt()
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := b.socket.NewAttempt()
	if err != nil {
		t.Fatal(err)
	}
	offer, answer := ours.Params(a.socket.Seen(ctx, nodes)), theirs.Params(b.socket.Seen(ctx, nodes))
	ours.local.Addrs, theirs.local.Addrs = offer.Addrs, answer.Addrs
	type result struct {
		link *Link
		err  error
	}
	other := make(chan result, 1)
	go func() {
		l, err := theirs.Connect(ctx, "one", false, offer, b.handlers())
		other <- result{l, err}
	}()
	la, errA := ours.Connect(ctx, "one", true, answer, a.handlers())
	r := <-other
	ours.Close() // must not touch the links
	theirs.Close()
	return la, r.link, errors.Join(errA, r.err)
}

func expect(t *testing.T, from <-chan []byte, want []byte) {
	t.Helper()
	select {
	case got := <-from:
		if !bytes.Equal(got, want) {
			t.Fatalf("got %d bytes, want %d", len(got), len(want))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing arrived")
	}
}

func TestLink(t *testing.T) {
	a, b := newPerson(t, nil), newPerson(t, nil)
	piece := make([]byte, 1<<20+40)
	_, _ = rand.Read(piece)
	b.answer = func(q []byte) ([]byte, error) {
		if string(q) == "piece" {
			return piece, nil
		}
		return nil, errors.New("no")
	}
	la, lb, err := connect(t, a, b, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("0123456789"), 30_000)
	for _, data := range [][]byte{[]byte("hello"), {}, big, []byte("bye")} {
		la.Send(data)
		expect(t, b.packets, data)
		lb.Send(data)
		expect(t, a.packets, data)
	}
	var all sync.WaitGroup
	for range 12 {
		all.Go(func() {
			if got, err := la.Ask(t.Context(), []byte("piece")); err != nil || !bytes.Equal(got, piece) {
				t.Errorf("got %d bytes and %v", len(got), err)
			}
		})
	}
	all.Wait()
	if _, err := la.Ask(t.Context(), []byte("other")); !errors.Is(err, ErrNone) {
		t.Errorf("got %v for something they don't have", err)
	}
	if !la.Remote().IsValid() || !lb.Remote().IsValid() {
		t.Error("no remote address")
	}

	lb.Close()
	select {
	case <-la.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("didn't notice that the other side left")
	}
	if _, err := la.Ask(t.Context(), []byte("piece")); !errors.Is(err, ErrClosed) {
		t.Errorf("got %v from a closed link", err)
	}
}

func TestRouters(t *testing.T) {
	for _, test := range []struct {
		name             string
		strictA, strictB bool
		works            bool
	}{
		{"usual routers", false, false, true},
		{"one strict router", true, false, false},
		{"two strict routers", true, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			n, node := newInternet()
			a := newPerson(t, newRouter(n, "192.168.1.5:5000", "198.51.100.7:41000", test.strictA))
			b := newPerson(t, newRouter(n, "192.168.1.5:5000", "198.51.100.99:52000", test.strictB))
			la, _, err := connect(t, a, b, 6*time.Second, node)
			if (err == nil) != test.works {
				t.Fatalf("connected: %v (%v)", err == nil, err)
			}
			if test.works {
				la.Send([]byte("through"))
				expect(t, b.packets, []byte("through"))
				if got := la.Remote().String(); got != "198.51.100.99:52000" {
					t.Errorf("remote is %s", got)
				}
			}
		})
	}
}

func TestSomeoneElse(t *testing.T) {
	a, b := newPerson(t, nil), newPerson(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ours, _ := a.socket.NewAttempt()
	theirs, _ := b.socket.NewAttempt()
	offer, answer := ours.Params(nil), theirs.Params(nil)
	answer.Print = bytes.Repeat([]byte{1}, 32) // the certificate that was announced is another one
	go func() { _, _ = theirs.Connect(ctx, "one", false, offer, b.handlers()) }()
	if _, err := ours.Connect(ctx, "one", true, answer, a.handlers()); err == nil {
		t.Fatal("connected to someone else")
	}
}

func TestSeen(t *testing.T) {
	n, node := newInternet()
	p := newPerson(t, newRouter(n, "192.168.1.5:5000", "198.51.100.7:41000", false))
	gone := netip.MustParseAddrPort("203.0.113.2:7390")
	if got := p.socket.Seen(t.Context(), []netip.AddrPort{gone, node}); len(got) != 1 || got[0].String() != "198.51.100.7:41000" {
		t.Errorf("seen at %v", got)
	}
	if got := p.socket.Seen(t.Context(), []netip.AddrPort{gone}); len(got) != 0 {
		t.Errorf("seen at %v by nobody", got)
	}
	other := newPerson(t, newRouter(n, "192.168.1.9:5000", "198.51.100.8:41000", false))
	other.socket.Knock([]byte("let them in"), netip.MustParseAddrPort("198.51.100.7:41000"))
	if got := p.socket.Seen(t.Context(), []netip.AddrPort{netip.MustParseAddrPort("198.51.100.8:41000")}); len(got) != 1 || got[0].String() != "198.51.100.7:41000" {
		t.Errorf("someone else saw us at %v", got)
	}
	for _, b := range [][]byte{nil, {0}, make([]byte, 20), make([]byte, 100), bytes.Repeat([]byte{0xff}, 60)} {
		if Reflect(b, node) != nil {
			t.Errorf("answered to %x", b)
		}
	}
}

func TestKnock(t *testing.T) {
	a, b := newPerson(t, nil), newPerson(t, nil)
	to := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(b.socket.Port()))
	a.socket.Knock([]byte("who is there"), to)
	expect(t, b.knocks, []byte("who is there"))
}

// A port that another program has only for IPv4 is taken too.
func TestTakenPort(t *testing.T) {
	other, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	taken := other.LocalAddr().(*net.UDPAddr).Port
	s, err := Listen(taken, func([]byte, netip.AddrPort) {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Port() == taken {
		t.Error("shares the port of another program")
	}
}

// view stands for a web view, which sends to all addresses it was given.
type view struct {
	sock *net.UDPConn
	to   []*net.UDPAddr
}

func newView(t *testing.T, l *Link) *view {
	addrs, err := l.OpenTunnel()
	if err != nil {
		t.Fatal(err)
	}
	v := &view{}
	if v.sock, err = net.ListenUDP("udp4", nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.sock.Close() })
	for _, a := range addrs {
		v.to = append(v.to, net.UDPAddrFromAddrPort(netip.MustParseAddrPort(a)))
	}
	return v
}

func TestTunnel(t *testing.T) {
	a, b := newPerson(t, nil), newPerson(t, nil)
	la, lb, err := connect(t, a, b, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second call replaces the first
		va, vb := newView(t, la), newView(t, lb)
		buf := make([]byte, 2000)
		// Neither can hear the other before it said something itself.
		ask := func(from *view, data []byte) {
			for _, to := range from.to {
				if _, err := from.sock.WriteToUDP(data, to); err != nil {
					t.Fatal(err)
				}
			}
		}
		ask(vb, []byte("early"))
		time.Sleep(50 * time.Millisecond)
		for _, size := range []int{1, 1200, 1472} {
			data := make([]byte, size)
			_, _ = rand.Read(data)
			ask(va, data)
			_ = vb.sock.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, _, err := vb.sock.ReadFromUDP(buf)
			if err != nil || !bytes.Equal(buf[:n], data) {
				t.Fatalf("got %d of %d bytes: %v", n, size, err)
			}
			// Only one of the ways there works.
			_ = vb.sock.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			if n, _, err := vb.sock.ReadFromUDP(buf); err == nil {
				t.Fatalf("%d more bytes", n)
			}
		}
	}
	la.Close()
	if _, err := la.OpenTunnel(); !errors.Is(err, ErrClosed) {
		t.Errorf("got %v", err)
	}
}

func TestSignal(t *testing.T) {
	me, other := newIdentity(t), newIdentity(t)
	s := Signal{Kind: Offer, ID: "x", To: other.Key(), At: 5, Params: Params{User: "u", Pass: "p", Print: make([]byte, 32), Addrs: []string{"1.2.3.4:5"}}}.Sign(me, "server")
	if !s.Valid("server") {
		t.Fatal("a good signal isn't valid")
	}
	if s.Valid("another") {
		t.Error("valid in another server")
	}
	for name, change := range map[string]func(*Signal){
		"kind": func(s *Signal) { s.Kind = Answer }, "id": func(s *Signal) { s.ID = "y" }, "from": func(s *Signal) { s.From = other.Key() },
		"to": func(s *Signal) { s.To = me.Key() }, "time": func(s *Signal) { s.At++ }, "user": func(s *Signal) { s.User = "v" },
		"password": func(s *Signal) { s.Pass = "q" }, "certificate": func(s *Signal) { s.Print = bytes.Repeat([]byte{1}, 32) },
		"addresses": func(s *Signal) { s.Addrs = []string{"1.2.3.4:6"} }, "no certificate": func(s *Signal) { s.Print = nil },
		"version": func(s *Signal) { s.Sig = me.Sign("sept-direct-v1", s.parts("server")...) }, // as apps up to 0.7 do
	} {
		c := s
		if change(&c); c.Valid("server") {
			t.Errorf("valid with another %s", name)
		}
	}
}

func newIdentity(t *testing.T) *identity.Identity {
	id, err := identity.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAddresses(t *testing.T) {
	parse := func(list ...string) (out []netip.AddrPort) {
		for _, a := range list {
			out = append(out, netip.MustParseAddrPort(a))
		}
		return out
	}
	hosts := parse("127.0.0.1:5", "10.0.0.2:5", "[fe80::1]:5", "[2001:db8::1]:5")
	if got := choose(hosts, parse("8.8.8.8:9", "10.0.0.2:5")); len(got) != 3 || got[0] != "8.8.8.8:9" || got[1] != "10.0.0.2:5" {
		t.Errorf("chose %v", got)
	}
	if got := choose(hosts[:1], nil); len(got) != 1 {
		t.Errorf("chose %v without a network", got)
	}
	theirs := []string{"8.8.8.8:9", "10.0.0.7:5", "nonsense", "224.0.0.1:5", "10.0.0.7:0"}
	if got := worthTrying(theirs, []string{"9.9.9.9:1"}); len(got) != 1 {
		t.Errorf("another network: %v", got)
	}
	for _, ours := range [][]string{{"8.8.8.8:1"}, {"10.0.0.2:5"}, nil} {
		if got := worthTrying(theirs, ours); len(got) != 2 {
			t.Errorf("perhaps the same network %v: %v", ours, got)
		}
	}
}
