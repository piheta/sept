// Package direct connects two people without a node in between.
//
// Everything goes over one UDP port. Two apps that know each other's addresses
// send to each other at the same time, which makes the routers on both sides let
// the other's packets in. What they find each other through doesn't matter, see
// Signal.
package direct

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

// The first byte of packets that aren't part of a connection. STUN, DTLS and RTP
// start with lower ones.
const (
	tagTunnel = 0xF0
	tagKnock  = 0xF1
)

const (
	socketBuffer = 4 << 20
	maxDatagram  = 1500
	tokenSize    = 8
)

// conn is the part of net.UDPConn we need. Tests put routers in between.
type conn interface {
	ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error)
	LocalAddr() net.Addr
	SetDeadline(time.Time) error
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
	Close() error
}

// Socket is a UDP port. It consists of one for each version of IP, as macOS
// sometimes doesn't deliver packets to a socket that is for both.
type Socket struct {
	four    conn
	six     conn // nil if there is no IPv6
	mux     mux
	api     *webrtc.API
	onKnock func(data []byte, from netip.AddrPort)

	mu      sync.Mutex
	asked   map[[stun.TransactionIDSize]byte]chan<- netip.AddrPort
	tunnels map[[tokenSize]byte]*Link
}

// Listen opens the socket, on another port than the given one if that is taken.
// onKnock gets what someone sent with Knock, from anyone in the world.
func Listen(port int, onKnock func(data []byte, from netip.AddrPort)) (*Socket, error) {
	four, err := listen("udp4", port)
	if err != nil {
		return nil, fmt.Errorf("open a port: %w", err)
	}
	six, err := listen("udp6", four.LocalAddr().(*net.UDPAddr).Port)
	if err != nil {
		slog.Info("no IPv6", "error", err)
		return open(four, nil, onKnock), nil
	}
	return open(four, six, onKnock), nil
}

func listen(kind string, port int) (*net.UDPConn, error) {
	c, err := net.ListenUDP(kind, &net.UDPAddr{Port: port})
	if err != nil {
		if c, err = net.ListenUDP(kind, nil); err != nil {
			return nil, err
		}
	}
	_ = c.SetReadBuffer(socketBuffer) // as much as the system allows
	_ = c.SetWriteBuffer(socketBuffer)
	return c, nil
}

func open(four, six conn, onKnock func([]byte, netip.AddrPort)) *Socket {
	s := &Socket{
		four: four, six: six, onKnock: onKnock,
		asked: map[[stun.TransactionIDSize]byte]chan<- netip.AddrPort{}, tunnels: map[[tokenSize]byte]*Link{},
	}
	// The library reports every packet it can't place, and on an open port there
	// are many.
	quiet := logging.NewDefaultLoggerFactory()
	quiet.DefaultLogLevel = logging.LogLevelDisabled
	s.mux.four = ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: wire{s, four}, Logger: quiet.NewLogger("ice")})
	if six != nil {
		s.mux.six = ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: wire{s, six}, Logger: quiet.NewLogger("ice")})
	}

	e := webrtc.SettingEngine{LoggerFactory: quiet}
	e.SetICEUDPMux(s.mux)
	e.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	e.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	e.SetIncludeLoopbackCandidate(true) // see mux
	e.SetICETimeouts(4*time.Second, 6*time.Second, 2*time.Second)
	// One side starts before the other, so it has to keep knocking for a while.
	e.SetICEMaxBindingRequests(50)
	e.DetachDataChannels()
	e.EnableDataChannelBlockWrite(true)
	e.SetSCTPMaxReceiveBufferSize(8 << 20)
	s.api = webrtc.NewAPI(webrtc.WithSettingEngine(e))
	return s
}

// mux has the library see the sockets as one address for each version of IP. It
// would see one for every network of this machine, and then they all read from
// the same socket and take each other's packets.
type mux struct{ four, six *ice.UDPMuxDefault }

func (m mux) of(addr net.Addr) *ice.UDPMuxDefault {
	if a, ok := addr.(*net.UDPAddr); ok && a.IP.To4() == nil && m.six != nil {
		return m.six
	}
	return m.four
}

func (m mux) GetConn(ufrag string, addr net.Addr) (net.PacketConn, error) {
	return m.of(addr).GetConn(ufrag, addr)
}

func (m mux) RemoveConnByUfrag(ufrag string) {
	m.four.RemoveConnByUfrag(ufrag)
	if m.six != nil {
		m.six.RemoveConnByUfrag(ufrag)
	}
}

func (m mux) GetListenAddresses() []net.Addr {
	port := func(m *ice.UDPMuxDefault) int { return m.LocalAddr().(*net.UDPAddr).Port }
	out := []net.Addr{&net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port(m.four)}}
	if m.six != nil {
		out = append(out, &net.UDPAddr{IP: net.IPv6loopback, Port: port(m.six)})
	}
	return out
}

func (m mux) Close() error {
	err := m.four.Close()
	if m.six != nil {
		err = errors.Join(err, m.six.Close())
	}
	return err
}

// hosts are the addresses of this machine in its own networks.
func (s *Socket) hosts() []netip.AddrPort {
	if a, ok := s.four.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsUnspecified() {
		return []netip.AddrPort{a.AddrPort()}
	}
	list, err := net.InterfaceAddrs()
	if err != nil {
		slog.Warn("read addresses", "error", err)
	}
	var out []netip.AddrPort
	for _, a := range list {
		network, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(network.IP)
		if !ok {
			continue
		}
		if ip = ip.Unmap(); ip.Is4() {
			out = append(out, netip.AddrPortFrom(ip, port(s.four)))
		} else if s.six != nil {
			out = append(out, netip.AddrPortFrom(ip, port(s.six)))
		}
	}
	return out
}

func port(c conn) uint16 {
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return uint16(a.Port)
	}
	return 0
}

// Port is the one for IPv4.
func (s *Socket) Port() int { return int(port(s.four)) }

// write sends a packet to any address.
func (s *Socket) write(b []byte, to netip.AddrPort) error {
	c := s.four
	if to.Addr().Unmap().Is6() {
		if c = s.six; c == nil {
			return errors.New("no IPv6 here")
		}
	}
	_, err := c.WriteToUDPAddrPort(b, netip.AddrPortFrom(to.Addr().Unmap(), to.Port()))
	return err
}

// Close ends all connections that use the socket.
func (s *Socket) Close() error {
	s.mu.Lock()
	links := make([]*Link, 0, len(s.tunnels))
	for _, l := range s.tunnels {
		links = append(links, l)
	}
	s.mu.Unlock()
	for _, l := range links {
		l.Close()
	}
	err := errors.Join(s.mux.Close(), ignoreClosed(s.four.Close()))
	if s.six != nil {
		err = errors.Join(err, ignoreClosed(s.six.Close()))
	}
	return err
}

func ignoreClosed(err error) error {
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Knock sends data to an address where someone may be listening.
func (s *Socket) Knock(data []byte, to netip.AddrPort) {
	if err := s.write(append([]byte{tagKnock}, data...), to); err != nil {
		slog.Debug("knock", "error", err)
	}
}

// Seen asks others, such as nodes, where our packets seem to come from, which is
// our address on the other side of a router. It returns what they answer within
// a moment.
func (s *Socket) Seen(ctx context.Context, servers []netip.AddrPort) []netip.AddrPort {
	if len(servers) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	answers := make(chan netip.AddrPort, len(servers)*4)
	requests := make([]*stun.Message, len(servers))
	for i := range servers {
		m := stun.MustBuild(stun.TransactionID, stun.BindingRequest, padding)
		requests[i] = m
		s.mu.Lock()
		s.asked[m.TransactionID] = answers
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.asked, m.TransactionID)
			s.mu.Unlock()
		}()
	}
	var out []netip.AddrPort
	again := time.NewTicker(200 * time.Millisecond)
	defer again.Stop()
	for tries := 0; ; tries++ {
		for i, m := range requests {
			if err := s.write(m.Raw, servers[i]); err != nil {
				slog.Debug("ask for our address", "error", err)
			}
		}
		for waiting := true; waiting; {
			select {
			case a := <-answers:
				if !slices.Contains(out, a) {
					out = append(out, a)
				}
			case <-again.C:
				waiting = false
			case <-ctx.Done():
				return out
			}
		}
		if len(out) > 0 {
			return out // the others had as much time as the first one
		}
	}
}

// padding makes a question at least as long as its answer. So nobody can make a
// node send someone else more than they send themselves.
var padding = stun.NewSoftware("sept: where am I, please?")

const minQuestion = 48

// Reflect returns what to reply to Seen, or nil if b isn't such a question.
func Reflect(b []byte, from netip.AddrPort) []byte {
	if len(b) < minQuestion || binary.BigEndian.Uint16(b) != stun.BindingRequest.Value() || !stun.IsMessage(b) {
		return nil
	}
	m := &stun.Message{Raw: append([]byte{}, b...)}
	if m.Decode() != nil || m.Contains(stun.AttrUsername) {
		return nil // broken, or part of a connection
	}
	out, err := stun.Build(stun.NewTransactionIDSetter(m.TransactionID), stun.BindingSuccess,
		&stun.XORMappedAddress{IP: from.Addr().Unmap().AsSlice(), Port: int(from.Port())})
	if err != nil {
		return nil
	}
	return out.Raw
}

// wire is a socket as the ICE library sees it: without the packets that are meant
// for us.
type wire struct {
	s *Socket
	c conn
}

func (w wire) ReadFromAddrPort(b []byte) (int, netip.AddrPort, error) {
	for {
		n, from, err := w.c.ReadFromUDPAddrPort(b)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) {
				return 0, from, io.EOF
			}
			// Such as a datagram that is too large, or a network that went away.
			// The library would give up on the socket.
			time.Sleep(10 * time.Millisecond)
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		if n > 0 && !w.s.ours(b[:n], from) {
			return n, from, nil
		}
	}
}

func (s *Socket) ours(b []byte, from netip.AddrPort) bool {
	switch {
	case b[0] == tagTunnel:
		if len(b) > 1+tokenSize {
			s.mu.Lock()
			l := s.tunnels[[tokenSize]byte(b[1:])]
			s.mu.Unlock()
			if l != nil {
				l.carry(b[1+tokenSize:])
			}
		}
		return true
	case b[0] == tagKnock:
		s.onKnock(append([]byte{}, b[1:]...), from)
		return true
	case len(b) >= minQuestion && binary.BigEndian.Uint16(b) == stun.BindingRequest.Value():
		answer := Reflect(b, from)
		if answer == nil {
			return false
		}
		_ = s.write(answer, from)
		return true
	case len(b) >= 20 && binary.BigEndian.Uint16(b) == stun.BindingSuccess.Value():
		s.mu.Lock()
		answers := s.asked[[stun.TransactionIDSize]byte(b[8:])]
		s.mu.Unlock()
		if answers == nil {
			return false // part of a connection
		}
		m := &stun.Message{Raw: append([]byte{}, b...)}
		var seen stun.XORMappedAddress
		if m.Decode() == nil && seen.GetFrom(m) == nil {
			if ip, ok := netip.AddrFromSlice(seen.IP); ok {
				select {
				case answers <- netip.AddrPortFrom(ip.Unmap(), uint16(seen.Port)):
				default:
				}
			}
		}
		return true
	}
	return false
}

func (w wire) WriteToAddrPort(b []byte, to netip.AddrPort) (int, error) {
	return w.c.WriteToUDPAddrPort(b, to)
}

func (w wire) ReadFrom(b []byte) (int, net.Addr, error) {
	n, from, err := w.ReadFromAddrPort(b)
	return n, net.UDPAddrFromAddrPort(from), err
}

func (w wire) WriteTo(b []byte, to net.Addr) (int, error) {
	a, ok := to.(*net.UDPAddr)
	if !ok {
		return 0, errors.New("not a UDP address")
	}
	return w.WriteToAddrPort(b, a.AddrPort())
}

func (w wire) Close() error { return ignoreClosed(w.c.Close()) }
func (w wire) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv6unspecified, Port: int(port(w.c))}
}
func (w wire) SetDeadline(t time.Time) error      { return w.c.SetDeadline(t) }
func (w wire) SetReadDeadline(t time.Time) error  { return w.c.SetReadDeadline(t) }
func (w wire) SetWriteDeadline(t time.Time) error { return w.c.SetWriteDeadline(t) }
