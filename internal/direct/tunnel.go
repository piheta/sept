package direct

import (
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// A tunnel lets the web views of two connected people call each other as if they
// were on the same machine. Each is told to reach the other at a port of its own
// app, and the apps pass the packets on. So there is no second way through the
// routers to find, the web views don't learn any addresses, and since these are
// the original packets they still notice when the network is slow.
type tunnel struct {
	link  *Link
	socks []*net.UDPConn
	own   []netip.Addr

	mu sync.Mutex
	// A web view tries all ways to us, but the packets that come back could belong
	// to any of them. So only the first one gets to work.
	sock *net.UDPConn
	view netip.AddrPort
	last time.Time
}

// quiet is how long a web view can be silent before another way gets a chance.
const quiet = 6 * time.Second

// OpenTunnel returns the addresses our web view can reach the other one at. An
// earlier tunnel of this link closes.
func (l *Link) OpenTunnel() ([]string, error) {
	t := &tunnel{link: l, own: []netip.Addr{netip.AddrFrom4([4]byte{127, 0, 0, 1})}}
	for _, host := range l.attempt.hosts {
		if ip := host.Addr(); ip.Is4() && ip.IsGlobalUnicast() && !slices.Contains(t.own, ip) {
			t.own = append(t.own, ip)
		}
	}
	var out []string
	var failed error
	for _, ip := range t.own {
		sock, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 0)))
		if err != nil {
			failed = err // an address we had when we connected, perhaps
			continue
		}
		_ = sock.SetReadBuffer(socketBuffer)
		_ = sock.SetWriteBuffer(socketBuffer)
		t.socks = append(t.socks, sock)
		out = append(out, sock.LocalAddr().String())
	}
	if len(out) == 0 {
		return nil, failed
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.done:
		t.close()
		return nil, ErrClosed
	default:
	}
	if l.tunnel != nil {
		l.tunnel.close()
	}
	l.tunnel = t
	for _, sock := range t.socks {
		go t.read(sock)
	}
	return out, nil
}

func (t *tunnel) close() {
	for _, sock := range t.socks {
		sock.Close()
	}
}

// read passes on what our web view sends.
func (t *tunnel) read(sock *net.UDPConn) {
	const headroom = 1 + tokenSize
	buf := make([]byte, headroom+maxDatagram)
	buf[0] = tagTunnel
	copy(buf[1:], t.link.out[:])
	for {
		n, from, err := sock.ReadFromUDPAddrPort(buf[headroom:])
		if err != nil {
			return
		}
		if !slices.Contains(t.own, from.Addr().Unmap()) || !t.chosen(sock, from) {
			continue
		}
		if err := t.link.attempt.socket.write(buf[:headroom+n], t.link.Remote()); err != nil {
			slog.Debug("pass on call", "error", err)
		}
	}
}

func (t *tunnel) chosen(sock *net.UDPConn, from netip.AddrPort) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sock != sock || t.view != from {
		if t.sock != nil && time.Since(t.last) < quiet {
			return false
		}
		t.sock, t.view = sock, from
	}
	t.last = time.Now()
	return true
}

// carry gives our web view what the other one sent.
func (l *Link) carry(data []byte) {
	l.mu.Lock()
	t := l.tunnel
	l.mu.Unlock()
	if t == nil {
		return
	}
	t.mu.Lock()
	sock, view := t.sock, t.view
	t.mu.Unlock()
	if sock != nil {
		_, _ = sock.WriteToUDPAddrPort(data, view)
	}
}
