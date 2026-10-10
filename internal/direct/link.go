package direct

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const (
	// chunk is how much goes into one message of the underlying channel, which
	// doesn't take larger ones everywhere.
	chunk = 32 << 10
	// maxFrame leaves room for a piece of a file.
	maxFrame = 2 << 20
	// maxQueue is how many packets may wait for a slow network.
	maxQueue = 1024
	// answersAtOnce is how many questions we work on for one person.
	answersAtOnce = 4
)

var (
	ErrClosed = errors.New("the direct connection broke")
	// ErrNone means the other side doesn't have what was asked for.
	ErrNone = errors.New("they don't have it")
)

// Attempt is our side of a connection that isn't there yet.
type Attempt struct {
	socket *Socket
	gather *webrtc.ICEGatherer
	ice    *webrtc.ICETransport
	dtls   *webrtc.DTLSTransport
	sctp   *webrtc.SCTPTransport
	local  Params
	hosts  []netip.AddrPort
	linked atomic.Bool
	close  func()
}

// NewAttempt prepares a connection.
func (s *Socket) NewAttempt() (*Attempt, error) {
	gather, err := s.api.NewICEGatherer(webrtc.ICEGatherOptions{})
	if err != nil {
		return nil, err
	}
	a := &Attempt{socket: s, gather: gather, ice: s.api.NewICETransport(gather)}
	a.close = sync.OnceFunc(func() {
		if a.sctp != nil {
			_ = a.sctp.Stop()
		}
		if a.dtls != nil {
			_ = a.dtls.Stop()
		}
		_ = a.ice.Stop()
		_ = a.gather.Close()
	})
	if err := a.prepare(); err != nil {
		a.close()
		return nil, err
	}
	return a, nil
}

func (a *Attempt) prepare() (err error) {
	if a.dtls, err = a.socket.api.NewDTLSTransport(a.ice, nil); err != nil {
		return err
	}
	a.sctp = a.socket.api.NewSCTPTransport(a.dtls)
	gathered := make(chan struct{})
	a.gather.OnLocalCandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			close(gathered)
		}
	})
	if err := a.gather.Gather(); err != nil {
		return err
	}
	select {
	case <-gathered:
	case <-time.After(5 * time.Second):
		return errors.New("timed out gathering addresses")
	}
	login, err := a.gather.GetLocalParameters()
	if err != nil {
		return err
	}
	security, err := a.dtls.GetLocalParameters()
	if err != nil {
		return err
	}
	for _, f := range security.Fingerprints {
		if f.Algorithm == "sha-256" {
			if a.local.Print, err = hex.DecodeString(strings.ReplaceAll(f.Value, ":", "")); err != nil {
				return err
			}
		}
	}
	a.local.User, a.local.Pass = login.UsernameFragment, login.Password
	a.hosts = a.socket.hosts()
	return nil
}

// Params returns what the other side needs to reach us. seen are our addresses
// outside of our own network, see Socket.Seen.
func (a *Attempt) Params(seen []netip.AddrPort) Params {
	p := a.local
	p.Addrs = choose(a.hosts, seen)
	return p
}

// Close gives up. Once there is a Link it does nothing.
func (a *Attempt) Close() {
	if !a.linked.Load() {
		a.close()
	}
}

// token marks the packets of a tunnel towards whoever has the password.
func token(id, pass string) [tokenSize]byte {
	sum := sha256.Sum256([]byte("sept tunnel " + id + " " + pass))
	return [tokenSize]byte(sum[:])
}

// Handlers get what the other side sends. They are called from a few goroutines.
type Handlers struct {
	// Packet gets everything from Send, in order.
	Packet func(data []byte)
	// Question answers Ask, or returns an error if it can't.
	Question func(data []byte) ([]byte, error)
}

// Connect finds a way to the other side, which has to do the same at about the
// same time. id is the same for both, and one of them offered.
func (a *Attempt) Connect(ctx context.Context, id string, offered bool, remote Params, h Handlers) (*Link, error) {
	l, err := a.connect(ctx, id, offered, remote, h)
	if err != nil {
		a.close()
		return nil, err
	}
	return l, nil
}

func (a *Attempt) connect(ctx context.Context, id string, offered bool, remote Params, h Handlers) (*Link, error) {
	var candidates []webrtc.ICECandidate
	for i, addr := range worthTrying(remote.Addrs, a.local.Addrs) {
		kind, priority := webrtc.ICECandidateTypeHost, uint32(2130706431)
		if Global(addr.Addr()) {
			kind, priority = webrtc.ICECandidateTypeSrflx, 1694498815
		}
		candidates = append(candidates, webrtc.ICECandidate{
			Foundation: fmt.Sprint(i + 1), Priority: priority - uint32(i)<<8, Component: 1, Typ: kind,
			Protocol: webrtc.ICEProtocolUDP, Address: addr.Addr().String(), Port: addr.Port(),
		})
	}
	if err := a.ice.SetRemoteCandidates(candidates); err != nil {
		return nil, err
	}
	role := webrtc.ICERoleControlled
	if offered {
		role = webrtc.ICERoleControlling
	}
	l := &Link{
		ID: id, attempt: a, handlers: h, done: make(chan struct{}), queue: make(chan []byte, maxQueue),
		asked: map[uint64]chan<- answer{}, working: make(chan struct{}, answersAtOnce),
		in: token(id, a.local.Pass), out: token(id, remote.Pass),
	}
	aim := func(pair *webrtc.ICECandidatePair) {
		if pair == nil || pair.Remote == nil {
			return
		}
		if ip, err := netip.ParseAddr(pair.Remote.Address); err == nil {
			l.remote.Store(netip.AddrPortFrom(ip.Unmap(), pair.Remote.Port))
		}
	}
	a.ice.OnSelectedCandidatePairChange(aim)
	a.ice.OnConnectionStateChange(func(state webrtc.ICETransportState) {
		if state == webrtc.ICETransportStateFailed || state == webrtc.ICETransportStateClosed {
			go l.Close()
		}
	})
	login := webrtc.ICEParameters{UsernameFragment: remote.User, Password: remote.Pass}
	if err := a.ice.StartContext(ctx, nil, login, &role); err != nil {
		return nil, fmt.Errorf("no way through: %w", err)
	}
	if pair, err := a.ice.GetSelectedCandidatePair(); err == nil {
		aim(pair)
	}
	// This is what makes sure that it is really them.
	if err := a.dtls.StartContext(ctx, webrtc.DTLSParameters{Fingerprints: []webrtc.DTLSFingerprint{{
		Algorithm: "sha-256", Value: printed(remote.Print),
	}}}); err != nil {
		return nil, fmt.Errorf("secure the connection: %w", err)
	}
	if err := a.sctp.StartContext(ctx, webrtc.SCTPCapabilities{MaxMessageSize: chunk * 2}); err != nil {
		return nil, err
	}
	var err error
	if l.main, err = a.channel(0, "main"); err != nil {
		return nil, err
	}
	if l.bulk, err = a.channel(1, "bulk"); err != nil {
		return nil, err
	}
	a.socket.mu.Lock()
	a.socket.tunnels[l.in] = l
	a.socket.mu.Unlock()
	a.linked.Store(true)
	go l.write()
	go l.readMain()
	go l.readBulk()
	return l, nil
}

func printed(print []byte) string {
	out := make([]string, len(print))
	for i, b := range print {
		out[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(out, ":")
}

func (a *Attempt) channel(id uint16, label string) (*stream, error) {
	c, err := a.socket.api.NewDataChannel(a.sctp, &webrtc.DataChannelParameters{ID: &id, Label: label, Ordered: true, Negotiated: true})
	if err != nil {
		return nil, err
	}
	raw, err := c.Detach()
	if err != nil {
		return nil, err
	}
	return &stream{raw: raw}, nil
}

// stream sends frames of any size, one after the other.
type stream struct {
	raw io.ReadWriteCloser
	mu  sync.Mutex
}

func (s *stream) write(head, body []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(head)), uint32(len(head)+len(body)))
	if _, err := s.raw.Write(append(first, head...)); err != nil {
		return err
	}
	for len(body) > 0 {
		n := min(len(body), chunk)
		if _, err := s.raw.Write(body[:n]); err != nil {
			return err
		}
		body = body[n:]
	}
	return nil
}

func (s *stream) read(buf []byte) ([]byte, error) {
	n, err := s.raw.Read(buf)
	if err != nil {
		return nil, err
	}
	if n < 4 {
		return nil, errors.New("bad frame")
	}
	size := int(binary.BigEndian.Uint32(buf))
	if size > maxFrame {
		return nil, errors.New("frame too large")
	}
	frame := append(make([]byte, 0, min(size, 64<<10)), buf[4:n]...)
	for len(frame) < size {
		if n, err = s.raw.Read(buf); err != nil {
			return nil, err
		}
		frame = append(frame, buf[:n]...)
	}
	if len(frame) != size {
		return nil, errors.New("bad frame")
	}
	return frame, nil
}

// Link is a direct connection to someone.
type Link struct {
	ID       string
	attempt  *Attempt
	handlers Handlers
	main     *stream // packets
	bulk     *stream // questions and answers, which can be large
	queue    chan []byte
	done     chan struct{}
	once     sync.Once
	remote   atomic.Value // netip.AddrPort
	working  chan struct{}
	in, out  [tokenSize]byte

	mu     sync.Mutex
	number uint64
	asked  map[uint64]chan<- answer
	tunnel *tunnel
}

type answer struct {
	data []byte
	err  error
}

// Done is closed once the connection is gone.
func (l *Link) Done() <-chan struct{} { return l.done }

// Remote is where the other side is.
func (l *Link) Remote() netip.AddrPort {
	a, _ := l.remote.Load().(netip.AddrPort)
	return a
}

func (l *Link) Close() {
	l.once.Do(func() {
		close(l.done)
		s := l.attempt.socket
		s.mu.Lock()
		delete(s.tunnels, l.in)
		s.mu.Unlock()
		l.mu.Lock()
		if l.tunnel != nil {
			l.tunnel.close()
		}
		l.mu.Unlock()
		l.attempt.close()
	})
}

// Send queues a packet without waiting for the network.
func (l *Link) Send(data []byte) {
	select {
	case <-l.done:
	case l.queue <- data:
	default:
		slog.Info("direct connection is too slow")
		go l.Close()
	}
}

func (l *Link) write() {
	for {
		select {
		case data := <-l.queue:
			if err := l.main.write(nil, data); err != nil {
				l.Close()
				return
			}
		case <-l.done:
			return
		}
	}
}

func (l *Link) readMain() {
	defer l.Close()
	buf := make([]byte, 2*chunk)
	for {
		frame, err := l.main.read(buf)
		if err != nil {
			return
		}
		l.handlers.Packet(frame)
	}
}

// Frames on the bulk channel start with one of these and a number.
const (
	isQuestion = 'q'
	isAnswer   = 'a'
	isNone     = 'n'
)

const bulkHead = 9

func head(kind byte, number uint64) []byte {
	return binary.BigEndian.AppendUint64([]byte{kind}, number)
}

// Ask sends a question and waits for the answer.
func (l *Link) Ask(ctx context.Context, question []byte) ([]byte, error) {
	got := make(chan answer, 1)
	l.mu.Lock()
	l.number++
	number := l.number
	l.asked[number] = got
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.asked, number)
		l.mu.Unlock()
	}()
	if err := l.bulk.write(head(isQuestion, number), question); err != nil {
		return nil, ErrClosed
	}
	select {
	case a := <-got:
		return a.data, a.err
	case <-l.done:
		return nil, ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *Link) readBulk() {
	defer l.Close()
	buf := make([]byte, 2*chunk)
	for {
		frame, err := l.bulk.read(buf)
		if err != nil || len(frame) < bulkHead {
			return
		}
		number, body := binary.BigEndian.Uint64(frame[1:]), frame[bulkHead:]
		switch frame[0] {
		case isQuestion:
			select {
			case l.working <- struct{}{}:
			case <-l.done:
				return
			}
			go func() {
				defer func() { <-l.working }()
				data, err := l.handlers.Question(body)
				kind := byte(isAnswer)
				if err != nil {
					kind, data = isNone, nil
				}
				if err := l.bulk.write(head(kind, number), data); err != nil {
					l.Close()
				}
			}()
		case isAnswer, isNone:
			a := answer{data: body}
			if frame[0] == isNone {
				a = answer{err: ErrNone}
			}
			l.mu.Lock()
			if got := l.asked[number]; got != nil {
				got <- a
				delete(l.asked, number)
			}
			l.mu.Unlock()
		}
	}
}
