package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	mathrand "math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/piheta/sept/internal/direct"
	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// People who both turned it on are connected to each other directly, once for all
// servers they share. The node only introduces them: their signals, which have
// the addresses in them, go through it like any other sealed packet. Without a
// node, someone who is connected to both does the same, and failing that we
// knock at the addresses we remember.
//
// What they send each other then takes the shortest way. The node still gets a
// copy of every entry and file, for members who are offline or don't do this.

const (
	// DirectPort is where others can reach us if our router lets them in. Most
	// don't have to do anything for that, see package direct.
	DirectPort = 7377
	// maxLinks keeps a large server from being a burden.
	maxLinks = 32
	// answerWithin and connectWithin are how long each step may take.
	answerWithin  = 8 * time.Second
	connectWithin = 12 * time.Second
	// pieceWithin is how long a piece of a file may take.
	pieceWithin = 30 * time.Second
	// maxKnock is what fits in one packet on any network.
	maxKnock = 1200
	// nearby marks what is a key and not a session, see relay.
	nearby = "near:"
)

// pauses are how long we wait before trying to connect to someone again.
var pauses = []time.Duration{5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute}

// peer is someone who we are or would like to be connected to.
type peer struct {
	key     string
	link    *direct.Link    // nil unless connected
	greeted map[string]bool // the servers we have told them about over the link
	// While connecting, cancel gives up. answer gets what they say to our offer.
	cancel context.CancelFunc
	offer  string
	answer chan direct.Params
	failed int
	next   time.Time // when to try again
	said   int64     // when we signed our last signal, and they theirs
	heard  int64
	addrs  []string // where they were the last time
}

// near is a member of a server who we are connected to directly.
type near struct {
	link   *direct.Link
	around []string // who they are connected to themselves
	call   presence
}

// hello starts a conversation about a server, and updates what it said before.
type hello struct {
	Profile profile  `json:"profile"`
	Around  []string `json:"around,omitempty"`
	Call    presence `json:"call"`
}

// presence is someone's part in a call, as they announce it themselves.
type presence struct {
	Channel  string  `json:"channel,omitempty"` // empty if they aren't in one
	Session  string  `json:"session,omitempty"`
	Since    int64   `json:"since,omitempty"`
	Muted    bool    `json:"muted,omitempty"`
	Deafened bool    `json:"deafened,omitempty"`
	View     string  `json:"view,omitempty"` // as in proto.Status
	Shares   []Share `json:"shares,omitempty"`
}

// SetDirect turns direct connections on or off. They show others our address, so
// they are off until someone asks for them.
func (a *App) SetDirect(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on == (a.socket != nil) {
		return nil
	}
	if on {
		if err := a.openSocket(); err != nil {
			return err
		}
	}
	if err := a.store.SetDirect(on); err != nil {
		return err
	}
	if !on {
		a.closeSocket()
	}
	for _, s := range a.servers {
		a.enter(s) // tells everyone
	}
	a.touch()
	return nil
}

// openSocket expects a.mu, like everything below that doesn't say otherwise.
func (a *App) openSocket() error {
	knocks := make(chan knock, 64)
	socket, err := direct.Listen(a.port, func(data []byte, from netip.AddrPort) {
		select {
		case knocks <- knock{data, from}:
		default: // someone is trying to annoy us
		}
	})
	if err != nil {
		return err
	}
	known, err := a.store.Addresses()
	if err != nil {
		slog.Error("read addresses", "error", err)
	}
	for key, addrs := range known {
		a.peer(key).addrs = addrs
	}
	a.socket = socket
	ctx, cancel := context.WithCancel(a.ctx)
	a.running.Go(func() { a.mingle(ctx, knocks) })
	a.unplug = func() {
		cancel()
		a.running.Go(func() {
			if err := socket.Close(); err != nil {
				slog.Warn("close direct connections", "error", err)
			}
		})
	}
	return nil
}

func (a *App) closeSocket() {
	if a.socket == nil {
		return
	}
	for _, p := range a.peers {
		a.disconnect(p)
	}
	a.unplug()
	a.socket, a.unplug, a.seen = nil, nil, nil
}

// disconnect ends the connection to someone, or the attempt to make one.
func (a *App) disconnect(p *peer) {
	if p.cancel != nil {
		p.cancel()
	}
	a.unlink(p)
	delete(a.peers, p.key)
}

// partWays disconnects from everyone who we share nothing with any more. A
// connection tells them where we are, and when.
func (a *App) partWays() {
	for _, p := range a.peers {
		shared := false
		for _, s := range a.servers {
			shared = shared || a.isMember(s, p.key)
		}
		if !shared {
			a.disconnect(p)
		}
	}
}

func (a *App) peer(key string) *peer {
	p := a.peers[key]
	if p == nil {
		p = &peer{key: key}
		a.peers[key] = p
	}
	return p
}

type knock struct {
	data []byte
	from netip.AddrPort
}

// mingle looks for people to connect to until ctx ends. Called without a.mu.
func (a *App) mingle(ctx context.Context, knocks <-chan knock) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case k := <-knocks:
			a.mu.Lock()
			if ctx.Err() == nil {
				a.knocked(k)
			}
			a.mu.Unlock()
			continue
		case <-tick.C:
		case <-a.sought:
		case <-ctx.Done():
			return
		}
		a.mu.Lock()
		if ctx.Err() == nil {
			a.seek(ctx)
		}
		a.mu.Unlock()
	}
}

// look makes mingle have a look now.
func (a *App) look() {
	select {
	case a.sought <- struct{}{}:
	default:
	}
}

// seek tries to connect to everyone who it is time for.
func (a *App) seek(ctx context.Context) {
	links := a.linked()
	for _, key := range a.wanted() {
		p := a.peer(key)
		if p.link != nil || p.cancel != nil || time.Now().Before(p.next) {
			continue
		}
		if links >= maxLinks {
			return
		}
		links++
		p.next = time.Now().Add(pauses[min(p.failed, len(pauses)-1)])
		if a.id.Key() < key {
			a.connect(ctx, p, nil)
		} else {
			// One side offers, or both would at the same time. This reminds them.
			p.failed++
			a.tell(p, direct.Signal{Kind: direct.Ready})
		}
	}
}

// linked counts the connections we have or are making.
func (a *App) linked() (n int) {
	for _, p := range a.peers {
		if p.link != nil || p.cancel != nil {
			n++
		}
	}
	return n
}

// wanted lists who we could be connected to, people in our call first.
func (a *App) wanted() []string {
	var out []string
	add := func(key string) {
		if key != a.id.Key() && !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	if s := a.servers[a.part.server]; s != nil {
		id := s.keys.Call(a.part.Channel)
		for _, c := range s.calls {
			for _, p := range c.Participants {
				if c.ID == id && s.willing[p.Session] {
					add(p.Key)
				}
			}
		}
	}
	for _, s := range a.servers {
		for session := range s.willing {
			add(s.present[session])
		}
		for _, n := range s.near {
			for _, key := range n.around {
				add(key)
			}
		}
		if s.caughtUp {
			continue
		}
		for key, p := range a.peers {
			if len(p.addrs) > 0 && p.link == nil && time.Now().After(p.next) && a.isMember(s, key) {
				add(key)
			}
		}
	}
	return out
}

// isMember tells whether someone is in a server together with us.
func (a *App) isMember(s *server, key string) bool {
	name, err := a.store.NameOf(s.ID, key)
	return err == nil && name != "" && !s.Out()
}

// connect starts a connection, with an offer of ours or an answer to theirs.
func (a *App) connect(ctx context.Context, p *peer, offer *direct.Signal) {
	if p.cancel != nil {
		p.cancel() // the newest wins
	}
	ctx, cancel := context.WithCancel(ctx)
	p.cancel = cancel
	p.offer, p.answer = "", nil
	socket := a.socket
	a.running.Go(func() {
		defer cancel()
		ready := make(chan struct{})
		h := a.handlers(p, func() bool {
			select {
			case <-ready:
			case <-ctx.Done():
			}
			select {
			case <-ready:
				return true
			default:
				return false
			}
		})
		link, theirs, err := a.negotiate(ctx, socket, p, offer, h)
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() != nil { // turned off, or there is a newer attempt
			if link != nil {
				a.running.Go(link.Close)
			}
			return
		}
		p.cancel, p.offer, p.answer = nil, "", nil
		if err != nil {
			slog.Info("no direct connection", "error", err)
			p.failed++
			p.next = time.Now().Add(pauses[min(p.failed, len(pauses))-1])
			return
		}
		a.unlink(p)
		p.link, p.greeted, p.failed = link, map[string]bool{}, 0
		p.addrs = theirs.Addrs
		if at := link.Remote().String(); link.Remote().IsValid() && !slices.Contains(p.addrs, at) {
			p.addrs = append([]string{at}, p.addrs...)
		}
		if err := a.store.SetAddresses(p.key, p.addrs); err != nil {
			slog.Error("remember address", "error", err)
		}
		close(ready)
		slog.Info("connected directly", "link", link.ID)
		a.running.Go(func() {
			<-link.Done()
			slog.Info("direct connection ended", "link", link.ID)
			a.mu.Lock()
			defer a.mu.Unlock()
			if p.link == link {
				a.unlink(p)
				p.next = time.Now().Add(time.Second)
			}
		})
		for _, s := range a.servers {
			if a.isMember(s, p.key) {
				a.greet(s, p)
			}
		}
	})
}

// negotiate is called without a.mu.
func (a *App) negotiate(ctx context.Context, socket *direct.Socket, p *peer, offer *direct.Signal, h direct.Handlers) (*direct.Link, direct.Params, error) {
	var theirs direct.Params
	attempt, err := socket.NewAttempt()
	if err != nil {
		return nil, theirs, err
	}
	defer attempt.Close() // does nothing once there is a link
	ours := attempt.Params(a.whereabouts(ctx, socket))

	id, answer := rand.Text(), make(chan direct.Params, 1)
	a.mu.Lock()
	if ctx.Err() != nil {
		a.mu.Unlock()
		return nil, theirs, ctx.Err()
	}
	if offer != nil {
		id, theirs = offer.ID, offer.Params
		a.tell(p, direct.Signal{Kind: direct.Answer, ID: id, Params: ours})
	} else {
		p.offer, p.answer = id, answer
		a.tell(p, direct.Signal{Kind: direct.Offer, ID: id, Params: ours})
	}
	a.mu.Unlock()
	if offer == nil {
		select {
		case theirs = <-answer:
		case <-time.After(answerWithin):
			return nil, theirs, errors.New("no answer")
		case <-ctx.Done():
			return nil, theirs, ctx.Err()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, connectWithin)
	defer cancel()
	link, err := attempt.Connect(ctx, id, offer == nil, theirs, h)
	return link, theirs, err
}

// whereabouts finds out our addresses on the internet. Called without a.mu.
func (a *App) whereabouts(ctx context.Context, socket *direct.Socket) []netip.AddrPort {
	var ask, inside []netip.AddrPort
	var home netip.Addr // the public address of a node
	a.mu.Lock()
	for _, l := range a.links {
		for _, text := range l.addrs {
			at, err := netip.ParseAddrPort(text)
			if err != nil {
				continue
			}
			if !direct.Global(at.Addr()) {
				inside = append(inside, at)
				continue
			}
			ask = append(ask, at)
			if !home.IsValid() && at.Addr().Is4() {
				home = at.Addr()
			}
		}
	}
	if len(ask) == 0 && len(inside) == 0 {
		for _, p := range a.peers {
			if p.link != nil && p.link.Remote().IsValid() {
				ask = append(ask, p.link.Remote())
			}
		}
	}
	last := a.seen
	a.mu.Unlock()

	seen := socket.Seen(ctx, ask)
	if len(seen) == 0 {
		// Many routers can't reach their own public address from the inside. Not
		// tried right away, since some systems warn about apps that do.
		seen = socket.Seen(ctx, inside)
	}
	if len(seen) == 0 {
		return last // most likely still right
	}
	if home.IsValid() && slices.ContainsFunc(seen, func(at netip.AddrPort) bool { return at.Addr().Is4() && !direct.Global(at.Addr()) }) {
		// The node is in our own network, so it doesn't see what others see. But it
		// knows its public address, which then is ours too, and most routers keep
		// the port.
		seen = append(seen, netip.AddrPortFrom(home, uint16(socket.Port())))
	}
	a.mu.Lock()
	a.seen = seen
	a.mu.Unlock()
	return seen
}

// tell signs a signal and sends it in the best way there is.
func (a *App) tell(p *peer, signal direct.Signal) {
	p.said = max(time.Now().UnixMilli(), p.said+1)
	signal.To, signal.At = p.key, p.said
	for _, s := range a.servers {
		signed := signal.Sign(a.id, s.ID)
		if a.pass(s, p.key, &signed) {
			return
		}
	}
	for _, s := range a.servers {
		if s.caughtUp || len(p.addrs) == 0 || !a.isMember(s, p.key) {
			continue
		}
		signed := signal.Sign(a.id, s.ID)
		data := s.seal(packet{Signal: &signed})
		if len(data) > maxKnock {
			slog.Warn("signal too large", "bytes", len(data))
			return
		}
		for _, text := range p.addrs {
			if at, err := netip.ParseAddrPort(text); err == nil {
				a.socket.Knock(data, at)
			}
		}
		return
	}
}

// pass hands a signal on to who it is for, or to someone who is connected to them.
func (a *App) pass(s *server, to string, signal *direct.Signal) bool {
	if s.caughtUp {
		for session, key := range s.present {
			if key == to {
				a.relay(s, session, packet{Signal: signal})
				return true
			}
		}
	}
	if s.near[to] != nil {
		a.relay(s, nearby+to, packet{Signal: signal})
		return true
	}
	if signal.From != a.id.Key() {
		return false // one person in between is enough
	}
	for key, n := range s.near {
		if slices.Contains(n.around, to) {
			a.relay(s, nearby+key, packet{Signal: signal})
			return true
		}
	}
	return false
}

// knocked handles what came in from an address we may not know.
func (a *App) knocked(k knock) {
	for _, s := range a.servers {
		data, err := s.keys.Open(k.data)
		if err != nil {
			continue
		}
		var p packet
		if json.Unmarshal(data, &p) != nil || p.Signal == nil || !p.Signal.Valid(s.ID) || !a.isMember(s, p.Signal.From) {
			return
		}
		if from := a.peer(p.Signal.From); p.Signal.At > from.heard {
			if at := k.from.String(); !slices.Contains(from.addrs, at) {
				from.addrs = append([]string{at}, from.addrs[:min(len(from.addrs), 8)]...)
			}
		}
		a.signalled(s, p.Signal.From, *p.Signal)
		return
	}
}

// signalled handles a signal that the member via gave us.
func (a *App) signalled(s *server, via string, signal direct.Signal) {
	if signal.To != a.id.Key() {
		if signal.From == via {
			a.pass(s, signal.To, &signal)
		}
		return
	}
	if a.socket == nil || signal.From == a.id.Key() || !signal.Valid(s.ID) {
		return
	}
	p := a.peer(signal.From)
	if signal.At <= p.heard {
		return
	}
	p.heard = signal.At
	switch signal.Kind {
	case direct.Ready:
		// They wouldn't ask if we were still connected.
		a.unlink(p)
		if p.cancel == nil && a.id.Key() < p.key {
			p.failed, p.next = 0, time.Time{}
			a.look()
		}
	case direct.Offer:
		if a.id.Key() > p.key && a.linked() < 2*maxLinks {
			a.connect(a.ctx, p, &signal)
		}
	case direct.Answer:
		if p.answer != nil && signal.ID == p.offer {
			p.answer <- signal.Params
			p.answer = nil
		}
	}
}

// unlink forgets a connection that ended, and ends it if it didn't.
func (a *App) unlink(p *peer) {
	if p.link == nil {
		return
	}
	link := p.link
	p.link = nil
	a.running.Go(link.Close) // waits for the network
	for _, s := range a.servers {
		a.depart(s, p.key)
	}
}

// depart handles that someone isn't near any more in a server.
func (a *App) depart(s *server, key string) {
	if s.near[key] == nil {
		return
	}
	delete(s.near, key)
	if fetching(s) == nearby+key {
		s.fetch = nil
	}
	a.announce(s)
	a.touch()
}

// greet starts talking to someone about a server, over a connection we have.
func (a *App) greet(s *server, p *peer) {
	if p.link == nil || p.greeted[s.ID] {
		return
	}
	p.greeted[s.ID] = true
	a.over(s, p.link, packet{Hello: a.hello(s)})
}

func (a *App) hello(s *server) *hello {
	name, err := a.store.Name()
	if err != nil {
		slog.Error("read name", "error", err)
	}
	h := &hello{Profile: a.profile(s, name)}
	for key := range s.near {
		h.Around = append(h.Around, key)
	}
	slices.Sort(h.Around)
	if a.part.server == s.ID {
		h.Call = a.part.presence
	}
	return h
}

// announce tells everyone near what changed about us.
func (a *App) announce(s *server) {
	if len(s.near) == 0 {
		return
	}
	p := packet{Hello: a.hello(s)}
	for _, n := range s.near {
		a.over(s, n.link, p)
	}
}

// greeted handles a hello from p.
func (a *App) greeted(s *server, p *peer, h *hello) {
	name, err := store.CleanName(h.Profile.Name)
	if err != nil || !identity.Verify(p.key, profileContext, h.Profile.Sig, []byte(s.ID), []byte(h.Profile.Name)) {
		return
	}
	if err := a.store.SetMember(s.ID, p.key, name); err != nil {
		slog.Error("save member", "error", err)
	}
	n := s.near[p.key]
	fresh := n == nil
	if fresh {
		n = &near{link: p.link}
		s.near[p.key] = n
	}
	n.around, n.call = h.Around, h.Call
	if n.call.Shares == nil {
		n.call.Shares = []Share{}
	}
	a.greet(s, p)
	if fresh {
		a.announce(s)
		a.compare(s)
	}
	if s.Peer == p.key {
		a.heard(s)
	}
	for _, chat := range a.servers {
		if s.Peer == "" && chat.Peer == p.key {
			a.knockLive(chat, s)
		}
	}
	a.touch()
	a.look() // they may be near someone else
}

// over sends a packet through a connection. It carries several servers, so each
// packet starts with which one it is about.
func (a *App) over(s *server, link *direct.Link, p packet) {
	link.Send(append(append([]byte{byte(len(s.ID))}, s.ID...), s.seal(p)...))
}

// handlers get what p sends us. ready waits until we know about the connection,
// and returns false if it was given up instead. Called without a.mu.
func (a *App) handlers(p *peer, ready func() bool) direct.Handlers {
	return direct.Handlers{
		Packet: func(data []byte) {
			if !ready() || len(data) == 0 || len(data) < 1+int(data[0]) {
				return
			}
			id, sealed := string(data[1:1+data[0]]), data[1+data[0]:]
			a.mu.Lock()
			defer a.mu.Unlock()
			if s := a.servers[id]; s != nil && a.ctx.Err() == nil && a.peers[p.key] == p && p.link != nil {
				a.receive(s, nearby+p.key, sealed, true)
			}
		},
		Question: func(data []byte) ([]byte, error) {
			if !ready() {
				return nil, errors.New("no connection")
			}
			return a.handOut(p, data)
		},
	}
}

// who tells which member is behind the sender of a packet: a session on the node,
// or someone near.
func (s *server) who(from string) (key string, ok bool) {
	if key, ok = strings.CutPrefix(from, nearby); ok {
		return key, s.near[key] != nil
	}
	key, ok = s.present[from]
	return key, ok
}

// reachable tells whether there is anybody or a node to talk to.
func (s *server) reachable() bool { return s.caughtUp || len(s.near) > 0 }

// onNode tells whether someone is connected to the node.
func (s *server) onNode(key string) bool {
	if !s.caughtUp {
		return false
	}
	for _, other := range s.present {
		if other == key {
			return true
		}
	}
	return false
}

// spread gives entries to everyone near, except who they came from.
func (a *App) spread(s *server, entries []store.Signed, from string) {
	for key, n := range s.near {
		if nearby+key != from {
			a.over(s, n.link, packet{Entries: entries})
		}
	}
}

// received confirms entries that someone near gave us, and passes on what their
// author could only tell some of us.
func (a *App) received(s *server, from, key string, entries []store.Entry, fresh []store.Signed) {
	var theirs []string
	for _, e := range entries {
		if e.Author == key {
			theirs = append(theirs, e.ID)
		}
	}
	if len(theirs) > 0 {
		a.relay(s, from, packet{Got: theirs})
	}
	if len(fresh) == 0 || s.onNode(key) {
		return // they told everyone themselves
	}
	a.spread(s, fresh, from)
	if s.caughtUp {
		a.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), Data: s.seal(packet{Entries: fresh})})
	}
}

// fromNear handles what only people near send.
func (a *App) fromNear(s *server, key string, p packet) {
	if p.Bye {
		if from := a.peers[key]; from != nil {
			delete(from.greeted, s.ID)
		}
		a.depart(s, key)
	}
	if len(p.Got) > 0 {
		for _, id := range p.Got {
			s.passed[id] = true
		}
		a.refresh(s)
	}
	if p.Tell != nil && a.part.server == s.ID && a.part.Channel == p.Tell.Channel {
		a.emit(EventCall, CallEvent{Type: "tell", Key: key, Data: p.Tell.Data})
	}
}

// catchUp gives the node everything we wrote while it was gone, and what it lacks
// if the server moved to it. Files come before the messages they are in, or people
// would find them missing.
func (a *App) catchUp(s *server) {
	a.handOver(s)
	files, err := a.store.UnsentFiles(s.ID)
	if err != nil {
		slog.Error("read unsent files", "error", err)
	}
	if len(files) == 0 {
		a.flush(s)
		return
	}
	mine, at := new(int), s.room() // a pointer to a struct{} isn't unique
	s.handing = mine
	a.running.Go(func() {
		for _, f := range files {
			if err := a.giveFile(at, a.files.path(s.ID, f.ID()), f); err != nil {
				slog.Info("send file", "server", s.Name, "error", err)
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.servers[s.ID] == s && s.handing == mine {
			s.handing = nil
			a.flush(s)
		}
	})
}

// question asks someone near for a piece of a file. They seal it themselves with
// the key of the file, which gives the same piece that the node would have.
type question struct {
	Server string `json:"server"`
	// Place is where the file is kept, see files.path.
	Place string     `json:"place"`
	File  store.File `json:"file"` // without the parts that don't matter here
	ID    string     `json:"id"`
	N     int        `json:"n"`
}

// handOut answers a question. Called without a.mu.
func (a *App) handOut(p *peer, data []byte) ([]byte, error) {
	var q question
	if err := json.Unmarshal(data, &q); err != nil {
		return nil, err
	}
	a.mu.Lock()
	s := a.servers[q.Server]
	allowed := s != nil && s.near[p.key] != nil && (q.Place == s.ID || q.Place == moving)
	a.mu.Unlock()
	if !allowed || !fileID.MatchString(q.ID) || q.N < 0 || q.N >= store.Pieces(q.File.Size) {
		return nil, errors.New("not for them")
	}
	return pieceOf(a.files.path(q.Place, q.ID), q.File, q.N)
}

// source is someone near who may have a file.
type source struct {
	link *direct.Link
	none atomic.Bool // they don't
}

// nearSources lists who to ask for a file, in random order to spread the work.
func (a *App) nearSources(s *server) []*source {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []*source
	for _, n := range s.near {
		out = append(out, &source{link: n.link})
	}
	mathrand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// askNear gets a sealed piece from someone near, or returns nil.
func askNear(ctx context.Context, sources []*source, server, place string, f store.File, n int) []byte {
	data, _ := json.Marshal(question{Server: server, Place: place, File: store.File{Key: f.Key, Size: f.Size}, ID: f.ID(), N: n})
	for _, from := range sources {
		if from.none.Load() {
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, pieceWithin)
		piece, err := from.link.Ask(ctx, data)
		cancel()
		if err == nil && proto.PieceID(piece) == f.PieceID(n) {
			return piece
		}
		from.none.Store(true)
	}
	return nil
}
