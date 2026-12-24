// Package app is the part of Sept that runs on the user's machine: it owns the
// identity, the local history and the connections to nodes. The UI talks to the
// exported methods of App and listens to its events.
package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/direct"
	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

type App struct {
	// AskWhere asks the user where to save a file with the given name. It returns
	// "" if they don't want to after all.
	AskWhere func(name string) (path string, err error)
	// TooOld is called once when a node starts to turn us away because this version of
	// Sept is too old for it. Only an update helps.
	TooOld func()

	store *store.Store
	files *files
	id    *identity.Identity
	emit  func(event string, data any)

	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup
	changed chan struct{}

	mu      sync.Mutex
	links   map[string]*link   // by node address
	servers map[string]*server // by id
	call    string             // id of the server on whose node we are in a call
	part    part               // the call we are in, on the node or not

	// Direct connections, see direct.go.
	port   int
	socket *direct.Socket // nil while they are turned off
	unplug func()         // closes it
	peers  map[string]*peer
	sought chan struct{}
	moved  chan struct{}    // one of our servers did, see leaveWord
	seen   []netip.AddrPort // our addresses, as others last saw them

	// Private chats, see chats.go.
	pairs    map[string]*paired // by key
	knocks   map[int64]string   // chats by the Ref of their stored knock
	knockRef int64
}

// part is what we do in a call.
type part struct {
	server string // empty if we aren't in one
	presence
}

// link is the connection to one node, shared by all servers on it.
type link struct {
	conn    *client.Conn
	cancel  context.CancelFunc
	refused string // why the node doesn't let us in, or ""
	// What the node said when we connected.
	version int      // see proto.Version, 0 for nodes up to 0.6
	storage string   // its database
	session string   // us
	addrs   []string // where it can tell us our own address, see whereabouts
	cameras bool     // it carries them, which nodes up to 0.3 don't
}

// server is the live state of a server, guarded by App.mu.
type server struct {
	store.Server
	keys     *invite.Keys
	link     *link
	caughtUp bool              // connected, and the node has sent everything it stored
	sending  time.Time         // when we sent entries the node hasn't confirmed yet
	sent     []int64           // which ones, see Store.Unsent
	moving   bool              // while handOver runs
	handing  *int              // set while the node gets files that come before them
	fetch    *fetch            // what we are getting from another member, if anything
	present  map[string]string // keys of who is on the node, by session
	willing  map[string]bool   // those sessions that can be connected to directly
	near     map[string]*near  // who we are connected to directly, by key
	passed   map[string]bool   // our entries that someone near has
	calls    []proto.Call
	fresh    bool            // a chat that we only just heard of
	told     map[string]bool // where we knocked about this chat since we started
}

// New opens the app's data in dir. Events are delivered through emit, possibly
// from several goroutines.
func New(dir string, emit func(event string, data any)) (*App, error) {
	id, err := identity.Load(dir)
	if err != nil {
		return nil, err
	}
	db, err := store.Open(dir, id)
	if err != nil {
		return nil, err
	}
	kept, err := newFiles(dir)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	a := &App{
		store: db, files: kept, id: id, emit: emit, changed: make(chan struct{}, 1),
		links: map[string]*link{}, servers: map[string]*server{},
		port: DirectPort, peers: map[string]*peer{}, sought: make(chan struct{}, 1),
		moved: make(chan struct{}, 1), pairs: map[string]*paired{}, knocks: map[int64]string{},
	}
	a.ctx, a.stop = context.WithCancel(context.Background())
	return a, nil
}

// Start connects to the nodes of all joined servers.
//
//wails:ignore
func (a *App) Start() error {
	servers, err := a.store.Servers()
	if err != nil {
		return err
	}
	a.running.Go(a.publishState)
	a.running.Go(a.resync)
	a.running.Go(a.leaveWord)
	a.mu.Lock()
	defer a.mu.Unlock()
	name, err := a.store.Name()
	if err != nil || name == "" {
		return err
	}
	if on, err := a.store.Direct(); err != nil {
		return err
	} else if on {
		if err := a.openSocket(); err != nil {
			slog.Error("direct connections", "error", err)
		}
	}
	for _, s := range servers {
		if err := a.attach(s.ID); err != nil {
			slog.Error("open server", "server", s.Name, "error", err)
		}
	}
	return nil
}

//wails:ignore
func (a *App) Close() error {
	a.stop()
	a.mu.Lock()
	a.closeSocket()
	a.mu.Unlock()
	a.running.Wait()
	a.files.close()
	a.mu.Lock() // someone near may have been in the middle of telling us something
	defer a.mu.Unlock()
	return a.store.Close()
}

// Busy tells whether restarting would interrupt something: a call, or a file on its way.
//
//wails:ignore
func (a *App) Busy() bool {
	a.mu.Lock()
	inCall := a.part.server != ""
	a.mu.Unlock()
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	return inCall || len(a.files.uploads)+len(a.files.fetches) > 0
}

// KeepsRunning tells whether Sept goes on when its window closes.
//
//wails:ignore
func (a *App) KeepsRunning() bool {
	on, err := a.store.KeepsRunning()
	if err != nil {
		slog.Error("read setting", "error", err)
	}
	return on
}

//wails:ignore
func (a *App) SetKeepsRunning(on bool) error { return a.store.SetKeepsRunning(on) }

// attach starts tracking a stored server and connects to its node. Expects a.mu.
func (a *App) attach(id string) error {
	s, err := a.store.Server(id)
	if err != nil {
		return err
	}
	keys, err := keysOf(s)
	if err != nil {
		return err
	}
	v := &server{
		Server: s, keys: keys, link: a.linkTo(a.addressFor(s)),
		present: map[string]string{}, willing: map[string]bool{}, near: map[string]*near{}, passed: map[string]bool{},
		told: map[string]bool{},
	}
	a.servers[id] = v
	if s.Removed {
		a.cleanUp(id) // in case we quit before that was done
	}
	a.enter(v)
	return nil
}

// keysOf returns the keys that a server uses now. If we got no copy of its new one,
// they are keys that nobody else has.
func keysOf(s store.Server) (*invite.Keys, error) {
	if s.Out() {
		return invite.Derive(invite.NewSecret(), s.Owner)
	}
	return invite.Derive(s.Key.Secret, s.Owner)
}

// room is where a server is on a node. Its owner can change either.
type room struct {
	conn *client.Conn
	id   string
}

func (s *server) room() room { return room{s.link.conn, s.keys.Room()} }

// enter joins the server's room on the node. Harmless while offline: the link
// enters all of its rooms whenever it connects.
func (a *App) enter(s *server) {
	name, err := a.store.Name()
	if err != nil {
		slog.Error("read name", "error", err)
		return
	}
	if found := s.link.storage; found != "" && s.Storage != found {
		if s.Storage != store.Before+found {
			s.Cursor = 0
		} else if err := a.store.LacksNothing(s.ID); err != nil {
			slog.Error("enter after moving", "error", err)
		}
		s.Storage = found
		a.saveCursor(s)
	}
	profile, _ := json.Marshal(a.profile(s, name))
	a.send(s, proto.TJoin, proto.Join{Room: s.keys.Room(), Profile: s.keys.Seal(profile), Since: s.Cursor})
}

func (a *App) profile(s *server, name string) profile {
	return profile{Name: name, Sig: a.id.Sign(profileContext, []byte(s.ID), []byte(name)), Direct: a.socket != nil}
}

func (a *App) send(s *server, kind string, data any) {
	if err := s.link.conn.Send(kind, data); err != nil && !errors.Is(err, client.ErrOffline) {
		slog.Warn("send to node", "type", kind, "error", err)
	}
}

func (a *App) server(id string) (*server, error) {
	if s := a.servers[id]; s != nil {
		return s, nil
	}
	return nil, errors.New("that server is gone")
}

// joined returns a server if we are still in it.
func (a *App) joined(id string) (*server, error) {
	s, err := a.server(id)
	if err == nil && s.Out() {
		return nil, errOut
	}
	return s, err
}

// touch schedules a new state event. Bursts of changes become one event.
func (a *App) touch() {
	select {
	case a.changed <- struct{}{}:
	default:
	}
}

func (a *App) publishState() {
	for {
		select {
		case <-a.changed:
		case <-a.ctx.Done():
			return
		}
		select {
		case <-time.After(25 * time.Millisecond):
		case <-a.ctx.Done():
			return
		}
		select {
		case <-a.changed:
		default:
		}
		state, err := a.GetState()
		if err != nil {
			slog.Error("read state", "error", err)
			continue
		}
		a.emit(EventState, state)
	}
}

func (a *App) GetState() (State, error) {
	state := State{Servers: []Server{}, Nodes: []string{}, Official: []string{}}
	name, err := a.store.Name()
	if err != nil || name == "" {
		return state, err
	}
	shown, err := a.store.Profile()
	if err != nil {
		return state, err
	}
	state.Me = &Me{Key: a.id.Key(), Name: name, Profile: Profile(shown)}
	own, err := a.store.Nodes()
	if err != nil {
		return state, err
	}
	stored, err := a.store.Servers()
	if err != nil {
		return state, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	state.Direct = a.socket != nil
	state.OnlyOwn = own.Only
	for _, address := range own.List {
		state.Nodes = append(state.Nodes, hostOf(address))
	}
	for _, address := range publicNodes {
		if host := hostOf(address); !slices.Contains(state.Nodes, host) {
			state.Official = append(state.Official, host)
		}
	}
	icons, err := a.store.Icons()
	if err != nil {
		return state, err
	}
	// The other person of a chat is online if we see them anywhere.
	anywhere := map[string]bool{}
	for _, s := range a.servers {
		for _, key := range s.present {
			anywhere[key] = true
		}
		for key := range s.near {
			anywhere[key] = true
		}
	}
	for _, v := range stored {
		s := a.servers[v.ID]
		if s == nil {
			continue
		}
		out := Server{
			ID: v.ID, Name: v.Name, Node: hostOf(v.Node), Owner: v.Owner == a.id.Key(), Online: s.reachable() || a.notes(s),
			NodeUp: s.caughtUp, Refused: s.link.refused, Cameras: !s.caughtUp || s.link.cameras,
			Peer: v.Peer, Request: v.Peer != "" && s.Request, Asks: s.asks(), Icon: icons[v.ID], Channels: []Channel{}, Members: []Member{}, Calls: []Call{}, Removed: []Member{},
		}
		if v.Removed {
			out.Out = "removed"
		} else if v.Out() {
			out.Out = "key"
		}
		if v.Peer != "" {
			if out.Latest, err = a.store.Latest(v.ID); err != nil {
				return state, err
			}
		}
		channels, err := a.store.Channels(v.ID)
		if err != nil {
			return state, err
		}
		for _, c := range channels {
			out.Channels = append(out.Channels, Channel(c))
			if c.Kind == "voice" {
				if call := a.describeCall(s, c.ID); len(call.Participants) > 0 {
					out.Calls = append(out.Calls, call)
				}
			}
		}
		online := map[string]bool{a.id.Key(): s.reachable(), v.Peer: v.Peer != "" && anywhere[v.Peer]}
		for _, key := range s.present {
			online[key] = true
		}
		for key, n := range s.near {
			online[key] = true
			for _, other := range n.around {
				online[other] = true
			}
		}
		members, err := a.store.Members(v.ID)
		if err != nil {
			return state, err
		}
		for _, m := range members {
			member := Member{
				Key: m.Key, Name: m.Name, Profile: Profile(m.Profile), Online: online[m.Key], Owner: m.Key == v.Owner,
				Direct: s.near[m.Key] != nil,
			}
			if m.Removed {
				out.Removed = append(out.Removed, member)
			} else {
				out.Members = append(out.Members, member)
			}
		}
		state.Servers = append(state.Servers, out)
	}
	return state, nil
}

// describeCall lists who is in a channel: first those on the node, then those
// who only people near them know about.
func (a *App) describeCall(s *server, channel string) Call {
	out := Call{Channel: channel, Participants: []Participant{}}
	listed := map[string]bool{}
	id := s.keys.Call(channel)
	for _, c := range s.calls {
		if c.ID != id {
			continue
		}
		for _, p := range c.Participants {
			v := Participant{Session: p.Session, Key: p.Key, Muted: p.Muted, Deafened: p.Deafened, View: p.View, Shares: []Share{}}
			for _, s := range p.Shares {
				v.Shares = append(v.Shares, Share(s))
			}
			listed[p.Key] = true
			out.Participants = append(out.Participants, v)
		}
	}
	others := map[string]presence{}
	for key, n := range s.near {
		others[key] = n.call
	}
	if a.part.server == s.ID && a.call == "" {
		others[a.id.Key()] = a.part.presence
	}
	keys := slices.SortedFunc(maps.Keys(others), func(x, y string) int {
		return cmp.Or(cmp.Compare(others[x].Since, others[y].Since), cmp.Compare(x, y))
	})
	for _, key := range keys {
		if p := others[key]; p.Channel == channel && !listed[key] {
			out.Participants = append(out.Participants, Participant{
				Session: p.Session, Key: key, Muted: p.Muted, Deafened: p.Deafened, View: p.View, Shares: slices.Clone(p.Shares),
			})
		}
	}
	return out
}

func (a *App) SetName(name string) error {
	name, err := store.CleanName(name)
	if err != nil {
		return err
	}
	if err := a.store.SetName(name); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.servers {
		a.enter(s) // joining again updates our profile
		a.announce(s)
	}
	a.touch()
	return nil
}

func (a *App) CreateServer(name string) (string, error) {
	name, err := store.CleanName(name)
	if err != nil {
		return "", err
	}
	node, err := a.pick()
	if err != nil {
		return "", err
	}
	id, err := a.add(invite.Invite{Name: name, Node: node, Owner: a.id.Key(), Secret: invite.NewSecret()})
	if err != nil {
		return "", err
	}
	for _, e := range []store.Entry{
		{Kind: store.KindServer, Name: name},
		{Kind: store.KindChannel, Channel: newID(), Name: "general", Type: "text"},
		{Kind: store.KindChannel, Channel: newID(), Name: "Lounge", Type: "voice"},
	} {
		if err := a.write(id, e, ""); err != nil {
			return "", err
		}
	}
	return id, nil
}

func (a *App) JoinServer(text string) (string, error) {
	inv, err := invite.Parse(text)
	if err != nil {
		return "", err
	}
	if inv.Name, err = store.CleanName(inv.Name); err != nil {
		return "", invite.ErrInvalid
	}
	move, err := moveOf(inv)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	if s := a.servers[inv.Server()]; s != nil {
		defer a.mu.Unlock()
		return s.ID, a.rejoin(s, inv.Key, move)
	}
	a.mu.Unlock()
	if err := client.Check(a.ctx, inv.Node, a.id); err != nil {
		slog.Info("join server", "node", hostOf(inv.Node), "error", err)
		if refused, ok := errors.AsType[*client.Refused](err); ok && refused.TooOld {
			return "", err
		}
		return "", errors.New("this server can't be reached. Check your connection, or ask for a new invite")
	}
	id, err := a.add(inv)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[id]; s != nil {
		a.accept(s, move, false)
		a.follow(s)
	}
	return id, nil
}

// rejoin takes from an invite what we don't know yet about a server that we joined
// before: its key, and where it moved to.
func (a *App) rejoin(s *server, key *invite.Key, move []store.Signed) error {
	var newer bool
	var err error
	if key != nil { // before the move, which someone who was removed doesn't take
		newer, err = a.store.Adopt(s.ID, *key)
	}
	_, news := a.accept(s, move, false)
	if len(news) > 0 {
		a.spread(s, news, "")
	}
	a.follow(s)
	switch {
	case err != nil:
		return err
	case s.Out():
		return errors.New("this invite doesn't work any more. Ask for a new one")
	case len(news) == 0 && !newer:
		return store.ErrAlreadyJoined
	}
	return nil
}

// add puts us in a server whose node was found to work.
func (a *App) add(inv invite.Invite) (string, error) {
	if name, err := a.store.Name(); err != nil || name == "" {
		return "", errors.Join(err, errors.New("pick a name first"))
	}
	s := store.Server{ID: inv.Server(), Name: inv.Name, Node: inv.Node, Owner: inv.Owner, Secret: inv.Secret}
	if inv.Key != nil {
		s.Key = *inv.Key
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.store.AddServer(s); err != nil {
		return "", err
	}
	a.touch()
	return s.ID, a.attach(s.ID)
}

func (a *App) LeaveServer(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	if err := a.store.RemoveServer(id); err != nil {
		return err
	}
	a.drop(s)
	return nil
}

// drop lets go of a server that is gone from the store: it tells the node and
// everyone near, and removes its files. Expects a.mu.
func (a *App) drop(s *server) {
	a.hangUp(s, "You left the server.")
	a.quit(s)
	a.cleanUp(s.ID)
	delete(a.servers, s.ID)
	a.partWays()
	a.touch()
	a.release(s.link)
}

// cleanUp removes what is left on the disk of a server that the store has nothing of
// any more. Expects a.mu.
func (a *App) cleanUp(server string) {
	if err := a.store.Scrub(); err != nil {
		slog.Error("clean up the database", "error", err)
	}
	if err := os.RemoveAll(filepath.Join(a.files.dir, server)); err != nil {
		slog.Error("remove files", "error", err)
	}
	a.tidy()
}

// hangUp ends the call we are in, if it is in this server.
func (a *App) hangUp(s *server, why string) {
	if a.part.server == s.ID {
		a.call, a.part = "", part{}
		a.emit(EventCall, CallEvent{Type: "failed", Reason: why})
	}
}

// quit leaves the room of a server, on the node and with everyone near.
func (a *App) quit(s *server) {
	a.send(s, proto.TLeave, proto.Leave{Room: s.keys.Room()})
	for _, n := range s.near {
		a.over(s, n.link, packet{Bye: true})
	}
	clear(s.near)
	s.fetch = nil
	for _, p := range a.peers {
		delete(p.greeted, s.ID) // in case we come back
	}
}

func (a *App) RenameServer(id, name string) error {
	name, err := store.CleanName(name)
	if err != nil {
		return err
	}
	if err := a.requireOwner(id); err != nil {
		return err
	}
	return a.write(id, store.Entry{Kind: store.KindServer, Name: name}, "")
}

func (a *App) requireOwner(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err == nil && s.Owner != a.id.Key() {
		err = errors.New("only the owner can change this server")
	}
	return err
}

func (a *App) Invite(id string) (string, error) {
	s, err := a.store.Server(id) // for the current name
	if err != nil {
		return "", err
	}
	if s.Out() {
		return "", errOut
	}
	inv := invite.Invite{Name: s.Name, Node: s.Node, Owner: s.Owner, Secret: s.Secret}
	if s.Key.N > 0 {
		inv.Key = &s.Key
	}
	move, err := a.store.Moved(id)
	if err == nil && move != nil {
		inv.Move, err = json.Marshal(move)
	}
	return inv.String(), err
}

func (a *App) SaveChannel(server, id, name, kind string) (string, error) {
	name, err := store.CleanName(name)
	if err != nil {
		return "", err
	}
	if err := a.requireOwner(server); err != nil {
		return "", err
	}
	if id == "" {
		id = newID()
	}
	return id, a.write(server, store.Entry{Kind: store.KindChannel, Channel: id, Name: name, Type: kind}, "")
}

func (a *App) DeleteChannel(server, id string) error {
	if err := a.requireOwner(server); err != nil {
		return err
	}
	channels, err := a.store.Channels(server)
	if err != nil {
		return err
	}
	for _, c := range channels {
		if c.ID == id {
			return a.write(server, store.Entry{Kind: store.KindChannel, Channel: id, Name: c.Name, Type: c.Kind, Off: true}, "")
		}
	}
	return errors.New("that channel is gone")
}

// maxPage keeps a single request from loading an entire history.
const maxPage = 1000

func (a *App) Messages(server, channel, before string, limit int) ([]Message, error) {
	messages, err := a.store.Messages(server, channel, before, min(max(limit, 1), maxPage))
	a.notPending(server, messages)
	return describe(messages), err
}

// notPending clears the mark of messages that someone has, though the node
// doesn't.
func (a *App) notPending(server string, messages []store.Message) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[server]; s != nil {
		for i, m := range messages {
			messages[i].Pending = m.Pending && !s.passed[m.ID]
		}
	}
}

func (a *App) Search(server, query string) ([]Message, error) {
	if query = strings.TrimSpace(query); query == "" {
		return []Message{}, nil
	}
	messages, err := a.store.Search(server, query, 100)
	a.notPending(server, messages)
	return describe(messages), err
}

// Send writes a message. files are ids from NewFile, with all pieces added.
func (a *App) Send(server, channel, text, replyTo string, files []string) error {
	name, err := a.store.Name()
	if err != nil {
		return err
	}
	list, err := a.finish(server, files)
	if err != nil {
		return err
	}
	if err := a.writeAnd(server, store.Entry{
		Kind: store.KindText, Channel: channel, Name: name, Text: text, Target: replyTo, Files: list,
	}, channel, a.flushWith(files)); err != nil {
		return err
	}
	a.files.done(files)
	return nil
}

// flushWith is flush for a message with these uploads. The node may lack some of
// them if it only just came back, or the server moved to it.
func (a *App) flushWith(files []string) func(s *server) {
	return func(s *server) {
		if s.caughtUp && !a.files.allIn(s.room(), files) {
			a.catchUp(s)
		} else {
			a.flush(s)
		}
	}
}

func (a *App) Edit(server, id, text string) error {
	channel, err := a.ownMessage(server, id)
	if err != nil {
		return err
	}
	if files, _, err := a.store.Files(server, id); err != nil || (len(files) == 0 && strings.TrimSpace(text) == "") {
		return errors.Join(err, errors.New("the message is empty"))
	}
	return a.write(server, store.Entry{Kind: store.KindEdit, Target: id, Text: text}, channel)
}

func (a *App) Remove(server, id string) error {
	channel, err := a.ownMessage(server, id)
	if err != nil {
		return err
	}
	if err := a.write(server, store.Entry{Kind: store.KindDelete, Target: id}, channel); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[server]; s != nil {
		a.forget(s, id, a.id.Key())
	}
	return nil
}

func (a *App) ownMessage(server, id string) (channel string, err error) {
	channel, author, err := a.store.ChannelOf(server, id)
	if err == nil && author != a.id.Key() {
		err = errors.New("you can only change your own messages")
	}
	return channel, err
}

func (a *App) React(server, id, emote string, on bool) error {
	channel, _, err := a.store.ChannelOf(server, id)
	if err != nil {
		return err
	}
	return a.write(server, store.Entry{Kind: store.KindReact, Target: id, Emote: emote, Off: !on}, channel)
}

func (a *App) MarkRead(server, channel string) error {
	if err := a.store.MarkRead(server, channel); err != nil {
		return err
	}
	a.touch()
	return nil
}

func (a *App) Typing(server, channel string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(server)
	if err != nil {
		return err
	}
	a.relay(s, "", packet{Typing: channel})
	return nil
}

// write appends to our own log and passes it on as soon as there is a
// connection. channel is the one to refresh in the UI, if any.
func (a *App) write(id string, e store.Entry, channel string) error {
	return a.writeAnd(id, e, channel, a.flush)
}

// writeAnd lets pass give the entry to the node.
func (a *App) writeAnd(id string, e store.Entry, channel string, pass func(s *server)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.writeLocked(id, e, channel, pass)
}

// writeLocked is writeAnd for those that hold a.mu already.
func (a *App) writeLocked(id string, e store.Entry, channel string, pass func(s *server)) error {
	s, err := a.joined(id)
	if err != nil {
		return err
	}
	signed, err := a.store.Append(id, e)
	if err != nil {
		return err
	}
	if s.Request && e.Kind == store.KindText {
		if err := a.admit(s); err != nil {
			return err
		}
	}
	a.spread(s, []store.Signed{signed}, "")
	pass(s)
	a.reachOut(s)
	if channel != "" {
		a.emit(EventMessages, MessagesEvent{Server: id, Channel: channel})
	}
	// A private chat moves up the list, and may have stopped being a request.
	if channel == "" || s.Peer != "" {
		a.touch()
	}
	return nil
}

func newID() string { return uuid.NewString() }

// MediaKey is the key the webview derives its frame encryption keys from, for a
// call in the given channel.
func (a *App) MediaKey(id, channel string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.joined(id)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(s.keys.Media(channel)), nil
}

// CallJoin enters a call, and leaves any other. An event says when we are in.
func (a *App) CallJoin(id, channel string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.joined(id)
	if err != nil {
		return err
	}
	if !s.reachable() {
		return errors.New("not connected to this server's node")
	}
	if prev := a.servers[a.call]; prev != nil && (prev.link != s.link || !s.caughtUp) {
		a.send(prev, proto.TCallLeave, struct{}{})
	}
	before := a.servers[a.part.server]
	a.part = part{server: id, presence: presence{Channel: channel, Session: rand.Text(), Since: time.Now().UnixMilli(), Shares: []Share{}}}
	if before != nil && before != s {
		a.announce(before)
	}
	if s.caughtUp {
		return a.joinOnNode(s)
	}
	a.call = ""
	a.announce(s)
	a.touch()
	a.emit(EventCall, CallEvent{Type: "joined", Direct: true})
	return nil
}

// CallReturn joins the call we are in on the node as well, after that was gone.
func (a *App) CallReturn() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[a.part.server]
	if s == nil || !s.caughtUp {
		return errors.New("not connected to this server's node")
	}
	return a.joinOnNode(s)
}

func (a *App) joinOnNode(s *server) error {
	a.call, a.part.Session = s.ID, s.link.session
	a.announce(s)
	a.look() // people in our call come first
	return s.link.conn.Send(proto.TCallJoin, proto.CallJoin{Room: s.keys.Room(), Call: s.keys.Call(a.part.Channel)})
}

// inCall sends a frame about the call we are in.
func (a *App) inCall(kind string, data any) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sendInCall(kind, data)
}

func (a *App) sendInCall(kind string, data any) error {
	s := a.servers[a.call]
	if s == nil {
		return errors.New("not in a call")
	}
	return s.link.conn.Send(kind, data)
}

// inPart changes what others see of us in a call, and tells the node if we are in
// the call there.
func (a *App) inPart(kind string, data any, change func(p *presence)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[a.part.server]
	if s == nil {
		return errors.New("not in a call")
	}
	change(&a.part.presence)
	a.announce(s)
	if a.call == "" {
		a.touch()
		return nil
	}
	return a.sendInCall(kind, data)
}

func (a *App) CallLeave() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[a.part.server]
	if s == nil {
		return errors.New("not in a call")
	}
	a.part = part{}
	a.announce(s)
	a.touch()
	if a.call == "" {
		return nil
	}
	err := a.sendInCall(proto.TCallLeave, struct{}{})
	a.call = ""
	return err
}

// CallTell passes something on to the web view of someone near who is in the call.
// They use it to set up a connection of their own, over the addresses from
// CallTunnel.
func (a *App) CallTell(key, data string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[a.part.server]
	if s == nil || s.near[key] == nil {
		return errors.New("no direct connection")
	}
	a.over(s, s.near[key].link, packet{Tell: &tell{Channel: a.part.Channel, Data: data}})
	return nil
}

// CallTunnel returns the addresses where our web view reaches the one of someone
// near, see direct.Link.OpenTunnel.
func (a *App) CallTunnel(key string) ([]string, error) {
	a.mu.Lock()
	var link *direct.Link
	if s := a.servers[a.part.server]; s != nil && s.near[key] != nil {
		link = s.near[key].link
	}
	a.mu.Unlock()
	if link == nil {
		return nil, errors.New("no direct connection")
	}
	return link.OpenTunnel()
}

func (a *App) CallOffer(sdp string) error {
	return a.inCall(proto.TRTC, proto.RTC{Target: proto.TargetPub, SDP: sdp})
}

func (a *App) CallAnswer(sdp string) error {
	return a.inCall(proto.TRTC, proto.RTC{Target: proto.TargetSub, SDP: sdp})
}

func (a *App) CallPublish(id, kind string) error {
	a.mu.Lock()
	s := a.servers[a.call]
	refused := kind == proto.KindCamera && s != nil && !s.link.cameras
	a.mu.Unlock()
	if refused {
		return errors.New("this server's node is too old for cameras")
	}
	return a.inPart(proto.TPublish, proto.Share{ID: id, Kind: kind}, func(p *presence) {
		if share := (Share{ID: id, Kind: kind}); !slices.Contains(p.Shares, share) {
			p.Shares = append(slices.Clone(p.Shares), share)
		}
	})
}

func (a *App) CallUnpublish(id string) error {
	return a.inPart(proto.TUnpublish, proto.Unpublish{ID: id}, func(p *presence) {
		p.Shares = slices.DeleteFunc(slices.Clone(p.Shares), func(s Share) bool { return s.ID == id })
	})
}

func (a *App) CallWatch(ids []string) error {
	return a.inCall(proto.TWatch, proto.Watch{IDs: ids})
}

func (a *App) CallStatus(muted, deafened bool, view string) error {
	return a.inPart(proto.TStatus, proto.Status{Muted: muted, Deafened: deafened, View: view}, func(p *presence) {
		p.Muted, p.Deafened, p.View = muted, deafened, view
	})
}
