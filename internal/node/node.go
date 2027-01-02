// Package node is the supernode: the meeting point for members of a server.
//
// It relays sealed messages, holds them for members who are offline, and
// forwards calls. It knows public keys, room ids and who is connected, but not
// names, server names, or anything people say or show.
package node

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/time/rate"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/sfu"
)

const (
	maxRoomsPerSession = 200
	maxPerCall         = 25
	maxView            = 64 // the id of a share
	authTimeout        = 10 * time.Second

	// Together these keep the list of a room's members within one frame.
	maxSessionsPerRoom = 200
	maxProfile         = 1 << 10

	// What may wait for an app that reads slowly. Payloads from the backlog wait
	// until the app has taken in most of the ones before. Payloads that aren't
	// stored only wait in the first half; past that the app misses them.
	maxQueuedFrames = 1024
	maxQueuedBytes  = 16 << 20
	backlogWindow   = 1 << 20
	// What can wait in all sessions of one source, as someone can open many.
	maxQueuedPerSource = 4 * maxQueuedBytes

	// What one app may send, in bytes per second and at once. Every frame counts
	// as at least minFrameCost, since small ones can cause as much work, or as
	// what the node sends to others because of it, if that is more, up to
	// sendBurst more. The burst stays well below maxQueuedBytes, so that one app
	// can't fill the queues of others who read at a normal pace.
	sendRate     = 4 << 20
	sendBurst    = 4 << 20
	minFrameCost = 16 << 10
)

type Config struct {
	// Dir holds the node's database.
	Dir string
	// Token, if set, must be presented by every app that connects.
	Token string
	// Hosts are the names and addresses people reach this node by. The names in
	// Certificate, and addresses of this machine, don't need to be listed.
	Hosts       []string
	Certificate *x509.Certificate
	SFU         *sfu.SFU

	// pingEvery is how often quiet connections are checked, and how long one may
	// take to answer. Only tests change it.
	pingEvery time.Duration
}

type Node struct {
	cfg     Config
	mux     *http.ServeMux
	backlog *backlog
	files   *files
	boxes   *shelf
	stop    context.CancelFunc
	done    chan struct{}

	mu       sync.Mutex
	rooms    map[string]*room
	sessions map[string]*session // by public key and instance
	tickets  map[string]*session // by what gives access to files
	sources  map[string]*source  // by address or key, see sourceOf
}

type room struct {
	members map[*session][]byte // sealed profiles
	calls   map[string]*call
}

type call struct {
	sfu          *sfu.Call
	participants []*session // in the order they joined
}

// session is one connected app. Its fields are guarded by Node.mu.
type session struct {
	id, key string
	source  *source
	out     chan []byte
	queued  atomic.Int64  // bytes in out. Only count changes it.
	ended   bool          // from then on nothing is counted
	mu      sync.Mutex    // for ended, and for changing queued
	drained chan struct{} // signals that queued went down
	replays chan proto.Join
	budget  *rate.Limiter
	kick    context.CancelCauseFunc
	rooms   map[string]bool
	owed    int // bytes sent to others because of the last frame

	room, call string // the call it is in, or ""
	peer       *sfu.Peer
	status     proto.Status
	shares     []proto.Share
	stills     map[string][]byte // the frame with the picture of each screen, by share
}

func New(cfg Config) (*Node, error) {
	b, err := openBacklog(cfg.Dir)
	if err != nil {
		return nil, err
	}
	if cfg.pingEvery == 0 {
		cfg.pingEvery = 20 * time.Second
	}
	f, err := openFiles(cfg.Dir)
	if err != nil {
		b.db.Close()
		return nil, err
	}
	boxes, err := openBoxes(cfg.Dir)
	if err != nil {
		return nil, errors.Join(err, b.db.Close(), f.db.Close())
	}
	ctx, stop := context.WithCancel(context.Background())
	n := &Node{
		cfg: cfg, mux: http.NewServeMux(), backlog: b, files: f, boxes: boxes, stop: stop, done: make(chan struct{}),
		rooms: map[string]*room{}, sessions: map[string]*session{}, tickets: map[string]*session{}, sources: map[string]*source{},
	}
	n.mux.HandleFunc("/ws", n.connect)
	n.mux.HandleFunc("PUT /files/{room}/{piece}", n.withFiles(n.putPiece))
	n.mux.HandleFunc("GET /files/{room}/{piece}", n.withFiles(n.getPiece))
	n.mux.HandleFunc("DELETE /files/{room}/{piece}", n.withFiles(n.deletePiece))
	go n.prune(ctx)
	return n, nil
}

// Close disconnects everyone and closes the databases.
func (n *Node) Close() error {
	n.stop()
	<-n.done
	n.mu.Lock()
	for _, s := range n.sessions {
		s.kick(errors.New("node is shutting down"))
	}
	n.mu.Unlock()
	return errors.Join(n.backlog.db.Close(), n.files.db.Close(), n.boxes.db.Close())
}

func (n *Node) prune(ctx context.Context) {
	defer close(n.done)
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := errors.Join(n.backlog.prune(time.Now()), n.files.prune(time.Now()), n.boxes.prune(time.Now().Add(keepFor-keepBox))); err != nil {
			slog.Error("remove what is old", "error", err)
		}
		n.forgetSources(time.Now())
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

func (n *Node) ServeHTTP(w http.ResponseWriter, r *http.Request) { n.mux.ServeHTTP(w, r) }

func (n *Node) connect(w http.ResponseWriter, r *http.Request) {
	if n.cfg.Token != "" {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(token), []byte(n.cfg.Token)) != 1 {
			http.Error(w, "this node needs an access token", http.StatusUnauthorized)
			return
		}
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxFrame)

	ctx, kick := context.WithCancelCause(r.Context())
	defer kick(nil)
	auth, err := n.authenticate(ctx, ws, r)
	if err != nil {
		code, reason := websocket.StatusPolicyViolation, err.Error()
		if errors.Is(err, errTooOld) {
			code = proto.TooOld
		}
		ws.Close(code, reason[:min(len(reason), 120)]) // 123 is the most a close frame holds
		return
	}

	s := &session{
		id: rand.Text(), key: auth.Key, kick: kick, rooms: map[string]bool{},
		out: make(chan []byte, maxQueuedFrames), drained: make(chan struct{}, 1),
		replays: make(chan proto.Join, maxRoomsPerSession),
		budget:  rate.NewLimiter(sendRate, sendBurst),
	}
	slot, ticket := auth.Key+" "+auth.Instance, rand.Text()
	n.mu.Lock()
	s.source = n.sourceOf(r.RemoteAddr, s.key)
	n.tickets[ticket] = s
	old := n.sessions[slot]
	n.sessions[slot] = s
	if old != nil {
		// The app reconnected before we noticed it had gone.
		n.drop(old)
		old.kick(errors.New("replaced by a newer connection"))
	}
	n.mu.Unlock()
	slog.Info("connected", "session", s.id)
	defer func() {
		s.end()
		n.mu.Lock()
		delete(n.tickets, ticket)
		n.drop(s)
		if n.sessions[slot] == s {
			delete(n.sessions, slot)
		}
		n.mu.Unlock()
		slog.Info("disconnected", "session", s.id, "reason", context.Cause(ctx))
	}()

	s.send(proto.TReady, proto.Ready{Version: proto.Version, Session: s.id, Storage: n.backlog.id, Files: ticket})
	go s.write(ctx, ws, n.cfg.pingEvery)
	go n.replay(ctx, s)
	for {
		f, err := read(ctx, ws)
		cost := max(len(f.Data), minFrameCost)
		if err == nil {
			err = s.budget.WaitN(ctx, cost)
		}
		if err != nil {
			kick(err)
			return
		}
		if err := n.handle(s, f); err != nil {
			slog.Debug("rejected frame", "type", f.Type, "error", err)
		}
		n.mu.Lock()
		more := min(max(s.owed-cost, 0), sendBurst)
		s.owed = 0
		n.mu.Unlock()
		if err := s.budget.WaitN(ctx, more); err != nil {
			kick(err)
			return
		}
	}
}

var errTooOld = errors.New("this version of Sept is too old, update it")

func (n *Node) authenticate(ctx context.Context, ws *websocket.Conn, r *http.Request) (auth proto.Auth, err error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	nonce := make([]byte, proto.NonceSize)
	rand.Read(nonce)
	if err := ws.Write(ctx, websocket.MessageText, encode(proto.THello, proto.Hello{Nonce: nonce})); err != nil {
		return auth, err
	}
	f, err := read(ctx, ws)
	if err != nil {
		return auth, err
	}
	if f.Type != proto.TAuth || json.Unmarshal(f.Data, &auth) != nil || len(auth.Instance) > 64 {
		return auth, errors.New("expected a login")
	}
	if !identity.VerifyRaw(auth.Key, proto.AuthMessage(auth.Host, nonce), auth.Sig) {
		return auth, errors.New("the login has a bad signature")
	}
	if auth.Version < proto.Oldest {
		return auth, errTooOld
	}
	host := auth.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !n.knownAs(host, local) {
		return auth, fmt.Errorf("it has to be started with -host %.60s", host)
	}
	return auth, nil
}

// knownAs tells whether host is a name of this node. If it isn't, the app meant
// to log in somewhere else, and whoever runs that place is using its login here.
func (n *Node) knownAs(host string, local net.Addr) bool {
	if slices.Contains(n.cfg.Hosts, host) || (n.cfg.Certificate != nil && n.cfg.Certificate.VerifyHostname(host) == nil) {
		return true
	}
	tcp, ok := local.(*net.TCPAddr)
	if !ok {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return (err == nil && ip.Unmap() == tcp.AddrPort().Addr().Unmap()) || (host == "localhost" && tcp.IP.IsLoopback())
}

func read(ctx context.Context, ws *websocket.Conn) (proto.Frame, error) {
	var f proto.Frame
	_, data, err := ws.Read(ctx)
	if err != nil {
		return f, err
	}
	return f, json.Unmarshal(data, &f)
}

func encode(kind string, data any) []byte {
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err) // our own frame types always marshal
	}
	out, err := json.Marshal(proto.Frame{Type: kind, Data: raw})
	if err != nil {
		panic(err)
	}
	return out
}

func (s *session) send(kind string, data any) { s.sendRaw(encode(kind, data)) }

// sendRaw never blocks. An app that cannot keep up is disconnected, and fetches
// what it missed when it returns.
func (s *session) sendRaw(frame []byte) {
	if s.count(len(frame)) {
		select {
		case s.out <- frame:
			return
		default:
		}
	}
	s.kick(errors.New("too slow"))
}

// count adds to the bytes in the queue, or takes some off, and tells whether that
// is within the limits.
func (s *session) count(bytes int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return false
	}
	n := int64(bytes)
	mine, all := s.queued.Add(n), s.source.queued.Add(n)
	return mine <= maxQueuedBytes && all <= maxQueuedPerSource
}

// end takes what is still in the queue off the source. Nobody will send it.
func (s *session) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
	s.source.queued.Add(-s.queued.Load())
}

// offer sends a frame that the app can do without, as nothing in it is stored.
// An app that is far behind misses it, rather than being disconnected. Apps
// already make up for what goes missing on the way, as on any network.
func (s *session) offer(frame []byte) {
	if s.queued.Load()+int64(len(frame)) <= maxQueuedBytes/2 && len(s.out) < maxQueuedFrames/2 &&
		s.source.queued.Load() <= maxQueuedPerSource/2 {
		s.sendRaw(frame)
	}
}

func (s *session) write(ctx context.Context, ws *websocket.Conn, pingEvery time.Duration) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		var err error
		// The time limit starts when there is something to send, not while waiting.
		limit := func(do func(ctx context.Context) error) error {
			ctx, cancel := context.WithTimeout(ctx, pingEvery)
			defer cancel()
			return do(ctx)
		}
		select {
		case frame := <-s.out:
			err = limit(func(ctx context.Context) error { return ws.Write(ctx, websocket.MessageText, frame) })
			s.count(-len(frame))
			select {
			case s.drained <- struct{}{}:
			default:
			}
		case <-ping.C:
			err = limit(ws.Ping)
		case <-ctx.Done():
			return
		}
		if err != nil {
			s.kick(err)
			return
		}
	}
}

func (n *Node) handle(s *session, f proto.Frame) error {
	switch f.Type {
	case proto.TJoin:
		return with(f, func(d proto.Join) error { return n.join(s, d) })
	case proto.TLeave:
		return with(f, func(d proto.Leave) error {
			n.mu.Lock()
			defer n.mu.Unlock()
			n.leave(s, d.Room)
			return nil
		})
	case proto.TSend:
		return with(f, func(d proto.Send) error {
			at, err := n.relay(s, d)
			if d.Alone && at > 0 {
				// Not while holding n.mu, as it can take a while.
				err = errors.Join(n.backlog.empty(d.Room, at), n.files.empty(d.Room, math.MaxInt64))
			}
			return err
		})
	case proto.TBox:
		return with(f, func(d proto.Box) error {
			out, err := n.box(s, d)
			if err != nil {
				out.Error = err.Error()
			}
			s.send(proto.TBox, out)
			n.mu.Lock()
			defer n.mu.Unlock()
			s.owed += len(out.Data)
			return err
		})
	case proto.TCallJoin:
		return with(f, func(d proto.CallJoin) error {
			if err := n.joinCall(s, d); err != nil {
				s.send(proto.TFailed, proto.CallFailed{Reason: err.Error()})
				return err
			}
			return nil
		})
	case proto.TCallLeave:
		n.mu.Lock()
		defer n.mu.Unlock()
		n.leaveCall(s)
		return nil
	case proto.TPublish:
		return with(f, func(d proto.Share) error { return n.publish(s, d) })
	case proto.TUnpublish:
		return with(f, func(d proto.Unpublish) error { return n.unpublish(s, d.ID) })
	case proto.TWatch:
		return with(f, func(d proto.Watch) error {
			if len(d.IDs) > maxPerCall*sfu.MaxShares {
				return errors.New("watching too much")
			}
			peer, err := n.peer(s)
			if err == nil {
				peer.Watch(d.IDs)
			}
			return err
		})
	case proto.TStill:
		return with(f, func(d proto.Still) error { return n.still(s, d) })
	case proto.TStatus:
		return with(f, func(d proto.Status) error {
			if len(d.View) > maxView || len(d.Most) > maxView {
				return errors.New("bad view")
			}
			peer, err := n.peer(s)
			if err != nil {
				return err
			}
			peer.Deafen(d.Deafened, func() {
				n.mu.Lock()
				defer n.mu.Unlock()
				s.status = d
				s.owed += n.announceCalls(s.room)
			})
			return nil
		})
	case proto.TRTC:
		return with(f, func(d proto.RTC) error { return n.rtc(s, d) })
	}
	return fmt.Errorf("unknown frame type")
}

func with[T any](f proto.Frame, do func(T) error) error {
	var data T
	if err := json.Unmarshal(f.Data, &data); err != nil {
		return err
	}
	return do(data)
}

func (n *Node) join(s *session, d proto.Join) error {
	if d.Room == "" || len(d.Room) > 64 || len(d.Profile) > maxProfile {
		return errors.New("bad room or profile")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	r := n.rooms[d.Room]
	if r == nil {
		r = &room{members: map[*session][]byte{}, calls: map[string]*call{}}
		n.rooms[d.Room] = r
	}
	rejoining := s.rooms[d.Room]
	if !rejoining && (len(r.members) >= maxSessionsPerRoom || len(s.rooms) >= maxRoomsPerSession) {
		n.tidy(d.Room)
		return errors.New("room is full")
	}
	r.members[s] = d.Profile
	s.rooms[d.Room] = true
	sent := n.announceMembers(d.Room)
	if rejoining {
		s.owed += sent // only to change the profile
		return nil
	}
	// Entering costs no more than the frame. Apps enter all their rooms at once
	// when they connect, and while they pay the node doesn't hear their pings.
	s.send(proto.TCalls, r.describeCalls(d.Room))
	select {
	case s.replays <- d:
	default:
		s.kick(errors.New("joining too fast"))
	}
	return nil
}

// replay sends stored payloads to an app that entered a room. The app already
// receives new ones by then, so together it misses nothing.
func (n *Node) replay(ctx context.Context, s *session) {
	for {
		var d proto.Join
		select {
		case d = <-s.replays:
		case <-ctx.Done():
			return
		}
		for done := false; !done; {
			for s.queued.Load() > backlogWindow {
				select {
				case <-s.drained:
				case <-ctx.Done():
					return
				}
			}
			n.mu.Lock()
			left := !s.rooms[d.Room]
			n.mu.Unlock()
			if left {
				break
			}
			last, gone, err := n.backlog.place(d.Room, d.Since) // first, or it could be past one that comes in now
			items, err2 := n.backlog.after(d.Room, d.Since)
			if err := errors.Join(err, err2); err != nil {
				if ctx.Err() == nil {
					slog.Error("read backlog", "error", err)
					s.kick(err)
				}
				return
			}
			if done = len(items) == 0; !done {
				d.Since = items[len(items)-1].N
			}
			s.send(proto.TBacklog, proto.Backlog{Room: d.Room, Items: items, Done: done, N: last, Gone: gone})
		}
	}
}

// leave, drop and the other helpers below expect n.mu to be held.
func (n *Node) leave(s *session, name string) {
	r := n.rooms[name]
	if r == nil || !s.rooms[name] {
		return
	}
	if s.room == name {
		n.leaveCall(s)
	}
	delete(r.members, s)
	delete(s.rooms, name)
	s.owed += n.announceMembers(name)
	n.tidy(name)
}

func (n *Node) drop(s *session) {
	for name := range maps.Clone(s.rooms) {
		n.leave(s, name)
	}
}

func (n *Node) tidy(name string) {
	if r := n.rooms[name]; r != nil && len(r.members) == 0 {
		delete(n.rooms, name)
	}
}

// relay returns the number that the payload is stored as, or 0 if it isn't.
func (n *Node) relay(s *session, d proto.Send) (int64, error) {
	if len(d.Data) > proto.MaxPayload {
		return 0, errors.New("payload too large")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !s.rooms[d.Room] {
		return 0, errors.New("not in that room")
	}
	msg := proto.Message{Room: d.Room, From: s.id, Data: d.Data}
	if d.Keep {
		// Storing while holding the lock keeps delivery in storage order, which
		// is what lets apps remember their position as a single number.
		var err error
		msg.N, err = n.backlog.add(d.Room, d.Data, &s.source.messages)
		if errors.Is(err, errTooMuch) {
			// Those who are online still get it. Without a confirmation the app
			// tries again later.
			d.Keep = false
		} else if err != nil {
			slog.Error("store payload", "error", err)
			return 0, err
		}
	}
	frame := encode(proto.TMessage, msg)
	for member := range n.rooms[d.Room].members {
		if member != s && (d.To == "" || d.To == member.id) {
			if d.Keep {
				member.sendRaw(frame)
			} else {
				member.offer(frame)
			}
			s.owed += len(frame)
		}
	}
	if d.Keep {
		s.send(proto.TAck, proto.Ack{Room: d.Room, Ref: d.Ref, N: msg.N})
	}
	return msg.N, nil
}

// announceMembers and announceCalls return how many bytes they sent, which is
// owed by whoever caused it.
func (n *Node) announceMembers(name string) int {
	r := n.rooms[name]
	if r == nil {
		return 0
	}
	list := proto.Members{Room: name, Members: make([]proto.Member, 0, len(r.members))}
	for s, profile := range r.members {
		list.Members = append(list.Members, proto.Member{Session: s.id, Key: s.key, Profile: profile})
	}
	frame := encode(proto.TMembers, list)
	for s := range r.members {
		s.sendRaw(frame)
	}
	return len(frame) * len(r.members)
}

func (r *room) describeCalls(name string) proto.Calls {
	out := proto.Calls{Room: name, Calls: []proto.Call{}}
	for _, id := range slices.Sorted(maps.Keys(r.calls)) {
		c := proto.Call{ID: id}
		for _, s := range r.calls[id].participants {
			c.Participants = append(c.Participants, proto.Participant{
				Session: s.id, Key: s.key, Muted: s.status.Muted, Deafened: s.status.Deafened, View: s.status.View, Most: s.status.Most,
				Shares: append([]proto.Share{}, s.shares...),
			})
		}
		out.Calls = append(out.Calls, c)
	}
	return out
}

func (n *Node) announceCalls(name string) int {
	r := n.rooms[name]
	if r == nil {
		return 0
	}
	frame := encode(proto.TCalls, r.describeCalls(name))
	for s := range r.members {
		s.sendRaw(frame)
	}
	return len(frame) * len(r.members)
}

func (n *Node) joinCall(s *session, d proto.CallJoin) error {
	if n.cfg.SFU == nil {
		return errors.New("this node does not carry calls")
	}
	if d.Call == "" || len(d.Call) > 64 {
		return errors.New("bad call id")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.leaveCall(s)
	if !s.rooms[d.Room] {
		return errors.New("not in that room")
	}
	r := n.rooms[d.Room]
	c := r.calls[d.Call]
	if c != nil && len(c.participants) >= maxPerCall {
		return fmt.Errorf("the call is full (%d people)", maxPerCall)
	}
	if c == nil {
		c = &call{sfu: n.cfg.SFU.NewCall()}
	}
	// Before anything can be offered, or the app misses that and hears nobody.
	s.send(proto.TJoined, struct{}{})
	peer, err := c.sfu.Join(
		func(sdp string) { s.send(proto.TRTC, proto.RTC{Target: proto.TargetSub, SDP: sdp}) },
		func(share string, turn bool) { s.send(proto.TSlow, proto.CallSlow{ID: share, Turn: turn}) })
	if err != nil {
		slog.Error("join call", "error", err)
		return errors.New("the node could not set up the call")
	}
	s.room, s.call, s.peer, s.shares, s.stills, s.status = d.Room, d.Call, peer, nil, map[string][]byte{}, proto.Status{}
	c.participants = append(c.participants, s)
	r.calls[d.Call] = c
	s.owed += n.announceCalls(d.Room)
	return nil
}

func (n *Node) leaveCall(s *session) {
	if s.peer == nil {
		return
	}
	go s.peer.Close() // waits for the network, so not while holding the lock
	name, r := s.room, n.rooms[s.room]
	c := r.calls[s.call]
	c.participants = slices.DeleteFunc(c.participants, func(p *session) bool { return p == s })
	if len(c.participants) == 0 {
		delete(r.calls, s.call)
	}
	s.room, s.call, s.peer, s.shares, s.stills = "", "", nil, nil, nil
	s.owed += n.announceCalls(name)
}

func (n *Node) peer(s *session) (*sfu.Peer, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s.peer == nil {
		return nil, errors.New("not in a call")
	}
	return s.peer, nil
}

func (n *Node) publish(s *session, d proto.Share) error {
	camera := d.Kind == proto.KindCamera || d.Kind == proto.KindSmall
	if d.Kind != proto.KindMic && d.Kind != proto.KindScreen && !camera {
		return errors.New("unknown kind of share")
	}
	peer, err := n.peer(s)
	if err != nil {
		return err
	}
	n.mu.Lock()
	another := camera &&
		slices.ContainsFunc(s.shares, func(v proto.Share) bool { return v.Kind == d.Kind && v.ID != d.ID })
	taken := n.taken(s, d.ID)
	n.mu.Unlock()
	if another {
		return errors.New("only one camera each")
	}
	if taken {
		return errors.New("that share id is taken")
	}
	if err := peer.Publish(d.ID, d.Kind == proto.KindMic); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	known := slices.ContainsFunc(s.shares, func(v proto.Share) bool { return v.ID == d.ID })
	if s.peer == peer && !known {
		s.shares = append(s.shares, d)
		s.owed += n.announceCalls(s.room)
	}
	return nil
}

// taken tells whether someone else in the room has a share with this id, also in another call. Then
// members who ask for the picture of one screen would get that of the other. Expects n.mu.
func (n *Node) taken(s *session, id string) bool {
	r := n.rooms[s.room]
	if r == nil {
		return false
	}
	for _, c := range r.calls {
		for _, p := range c.participants {
			if p != s && slices.ContainsFunc(p.shares, func(v proto.Share) bool { return v.ID == id }) {
				return true
			}
		}
	}
	return false
}

func (n *Node) unpublish(s *session, id string) error {
	peer, err := n.peer(s)
	if err != nil {
		return err
	}
	peer.Unpublish(id)
	n.mu.Lock()
	defer n.mu.Unlock()
	s.shares = slices.DeleteFunc(s.shares, func(v proto.Share) bool { return v.ID == id })
	delete(s.stills, id)
	s.owed += n.announceCalls(s.room)
	return nil
}

// still keeps a picture of someone's screen, or gives it to a member who asks.
func (n *Node) still(s *session, d proto.Still) error {
	if len(d.Data) > proto.MaxStill {
		return errors.New("picture too large")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(d.Data) > 0 {
		if !slices.Contains(s.shares, proto.Share{ID: d.ID, Kind: proto.KindScreen}) {
			return errors.New("no such screen")
		}
		d.Room = s.room
		s.stills[d.ID] = encode(proto.TStill, d)
		return nil
	}
	if !s.rooms[d.Room] {
		return errors.New("not in that room")
	}
	for _, c := range n.rooms[d.Room].calls {
		for _, p := range c.participants {
			if frame := p.stills[d.ID]; frame != nil {
				s.offer(frame)
				s.owed += len(frame)
			}
		}
	}
	return nil
}

func (n *Node) rtc(s *session, d proto.RTC) error {
	peer, err := n.peer(s)
	if err != nil {
		return err
	}
	if d.Target == proto.TargetSub {
		return peer.Answer(d.SDP)
	}
	answer, err := peer.Offer(d.SDP)
	if errors.Is(err, sfu.ErrOfferTooLarge) {
		s.kick(err)
		return err
	}
	if err != nil {
		s.send(proto.TFailed, proto.CallFailed{Reason: "the node could not read our media offer"})
		return err
	}
	s.send(proto.TRTC, proto.RTC{Target: proto.TargetPub, SDP: answer})
	return nil
}
