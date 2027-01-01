// Package app is the part of Sept that runs on the user's machine: it owns the
// identity, the local history and the connections to nodes. The UI talks to the
// exported methods of App and listens to its events.
package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/piheta/sept/internal/client"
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
	// StartOver closes Sept and opens it again.
	StartOver func()

	store *store.Store
	files *files
	id    *identity.Identity
	emit  func(event string, data any)

	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup
	changed chan struct{}

	mu       sync.Mutex
	links    map[string]*link   // by node address
	servers  map[string]*server // by id
	call     string             // id of the server we are in a call in, also while its node is gone
	moved    chan struct{}      // one of our servers did, see leaveWord
	renewing bool               // see renewSoon
	turning  bool               // see takeTurns
	rest     time.Time          // until when nobody has a turn who used up their time, see spend
	linking  *linking           // while someone adds a device, see link.go

	cards map[string]*card // what we know of the invites in chats, see ReadInvite

	// Private chats, see chats.go.
	knocks   map[int64]string // by the Ref of their stored knock
	knockRef int64
}

// link is the connection to one node, shared by all servers on it.
type link struct {
	conn    *client.Conn
	cancel  context.CancelFunc
	refused string        // why the node doesn't let us in, or ""
	asking  chan struct{} // has room for the invites that we ask for by ourselves, see ReadInvite
	// What the node said when we connected.
	storage string // its database
	session string // us
	last    int64  // the position of the newest that it sent us since, in any room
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
	present  map[string]string // which other devices are on the node, by session. See person
	calls    []proto.Call
	met      map[string]bool          // the devices that had nothing more than we do, since we may lack something
	sure     bool                     // one of those says that they lack nothing
	leaving  time.Time                // since when our word is on its way to the room that it leaves, see relocate
	brings   bool                     // we brought it to this room, and haven't left word there yet that this is all, see vouch
	fresh    bool                     // a chat that we only just heard of
	early    []invite.Invite          // to chats, from people we don't know yet, see answer
	told     map[string]bool          // what we said about it since we started, see reachOut and shareNews
	turns    []*turn                  // of people whose devices we have to work out first, see wait
	spent    map[string]time.Duration // how much time each had for that
	words    [][]byte                 // digests of all there is that we haven't compared with ours yet, see vouched
}

// New opens the app's data in dir. Events are delivered through emit, possibly
// from several goroutines.
func New(dir string, emit func(event string, data any)) (*App, error) {
	if err := erase(dir); err != nil {
		return nil, err
	}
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
		links: map[string]*link{}, servers: map[string]*server{}, moved: make(chan struct{}, 1),
		knocks: map[int64]string{}, cards: map[string]*card{},
	}
	a.ctx, a.stop = context.WithCancel(context.Background())
	return a, nil
}

// Start connects to the nodes of all joined servers.
//
//wails:ignore
func (a *App) Start() error {
	servers, err := a.store.Servers()
	removed, err2 := a.store.Removed()
	if err := errors.Join(err, err2); err != nil || removed {
		return err // see lockOut
	}
	a.running.Go(a.publishState)
	a.running.Go(a.resync)
	a.running.Go(a.leaveWord)
	a.running.Go(a.sweep)
	a.mu.Lock()
	defer a.mu.Unlock()
	name, err := a.store.Name()
	if err != nil || name == "" {
		return err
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
	a.running.Wait()
	a.files.close()
	return a.store.Close()
}

// erasing is the file that says that everything is to be deleted.
const erasing = "delete-everything"

// Erase deletes everything that Sept has on this device, also who we are. That happens at the
// next start, as nothing uses it then.
func (a *App) Erase() error {
	if err := os.WriteFile(filepath.Join(filepath.Dir(a.files.dir), erasing), nil, 0o600); err != nil {
		return err
	}
	a.StartOver()
	return nil
}

func erase(dir string) error {
	mark := filepath.Join(dir, erasing)
	if _, err := os.Stat(mark); err != nil {
		return nil
	}
	if err := errors.Join(store.Erase(dir), os.RemoveAll(filepath.Join(dir, "files")), identity.Erase(dir)); err != nil {
		return err
	}
	return os.Remove(mark)
}

// Busy tells whether restarting would interrupt something: a call, or a file on its way.
//
//wails:ignore
func (a *App) Busy() bool {
	a.mu.Lock()
	inCall := a.call != ""
	a.mu.Unlock()
	a.files.mu.Lock()
	defer a.files.mu.Unlock()
	return inCall || len(a.files.uploads)+len(a.files.fetches) > 0
}

// Settle is for once this version has shown that it works, see store.Settle.
//
//wails:ignore
func (a *App) Settle() {
	if err := a.store.Settle(); err != nil {
		slog.Error("keep the new database", "error", err)
	}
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
	v := &server{Server: s, keys: keys, link: a.linkTo(a.addressFor(s)), present: map[string]string{}, met: map[string]bool{}, told: map[string]bool{}, spent: map[string]time.Duration{}}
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
	if s.link.session == "" {
		return // the connection may be open, but we don't know yet how far we are in the node's database
	}
	name, err := a.store.Name()
	if err != nil {
		slog.Error("read name", "error", err)
		return
	}
	if found := s.link.storage; found != "" && s.Storage != found {
		if s.Storage != store.Before+found {
			s.Cursor = 0
			if s.Storage != "" && !strings.HasPrefix(s.Storage, store.Before) {
				a.missed(s) // the node lost what it had for us
			}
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
	p := profile{Name: name, Key: a.id.Key()}
	p.Sig = a.id.Sign(profileContext, p.parts(s.ID, a.id.Key())...)
	return p
}

func (a *App) send(s *server, kind string, data any) {
	if err := s.link.conn.Send(kind, data); err != nil && !errors.Is(err, client.ErrOffline) {
		slog.Warn("send to node", "type", kind, "error", err)
	}
}

// server finds one for the page. What we do there goes by all that came in, see hurry. Expects a.mu.
func (a *App) server(id string) (*server, error) {
	if s := a.servers[id]; s != nil && (!s.holds() || a.hurry(s) == nil) {
		return s, nil
	}
	return nil, errGone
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

// publishState tells the page how things are now, whenever they changed. Nothing else does that, or it could hear
// something old last.
func (a *App) publishState() {
	for {
		select {
		case <-a.changed:
		case <-a.ctx.Done():
			// Either Sept quits, or another device of ours removed this one, see lockOut.
			if removed, err := a.store.Removed(); err == nil && removed {
				a.sendState()
			}
			return
		}
		select {
		case <-time.After(25 * time.Millisecond):
		case <-a.ctx.Done():
			continue
		}
		select {
		case <-a.changed:
		default:
		}
		a.sendState()
	}
}

func (a *App) sendState() {
	state, err := a.GetState()
	if err != nil {
		slog.Error("read state", "error", err)
		return
	}
	a.emit(EventState, state)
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
	me := a.store.Me()
	state.Me = &Me{Key: me, Device: a.id.Key(), Name: name, Profile: Profile(shown)}
	if state.Me.Devices, err = a.devices(); err != nil {
		return state, err
	}
	if state.Me.Removed, err = a.store.Removed(); err != nil {
		return state, err
	}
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
	state.OnlyOwn = own.Only
	for _, address := range own.List {
		state.Nodes = append(state.Nodes, hostOf(address))
	}
	for _, address := range publicNodes {
		if host := hostOf(address); !slices.Contains(state.Nodes, host) {
			state.Official = append(state.Official, host)
		}
	}
	// The other person of a chat is online if we see them anywhere.
	anywhere := map[string]bool{}
	present := map[string]map[string][]string{}
	for id, s := range a.servers {
		present[id] = a.people(s)
		for key := range present[id] {
			anywhere[key] = true
		}
	}
	for _, v := range stored {
		s := a.servers[v.ID]
		if s == nil {
			continue
		}
		out := Server{
			ID: v.ID, Name: v.Name, Node: hostOf(v.Node), Owner: v.Owner == me, Online: s.caughtUp || a.alone(s),
			Refused: s.link.refused, Peer: v.Peer, Request: v.Peer != "" && s.Request, Asks: s.asks(),
			Icon: v.Icon, Background: v.Background, About: v.About, Since: v.Since,
			Plans: []Plan{}, Pinned: []Message{}, Channels: []Channel{}, Roles: []Role{}, Members: []Member{}, Calls: []Call{}, Removed: []Member{},
		}
		if v.Removed {
			out.Out = "removed"
		} else if v.Out() {
			out.Out = "key"
		}
		var roles store.Roles
		if v.Peer != "" {
			if out.Latest, err = a.store.Latest(v.ID); err != nil {
				return state, err
			}
		} else {
			plans, err := a.store.Plans(v.ID)
			pinned, err2 := a.store.Pinned(v.ID)
			var err3 error
			roles, err3 = a.store.Roles(v.ID)
			if err := errors.Join(err, err2, err3); err != nil {
				return state, err
			}
			for _, r := range roles.List {
				r.Can = append([]string{}, r.Can...)
				out.Roles = append(out.Roles, Role(r))
			}
			for _, p := range plans {
				out.Plans = append(out.Plans, Plan(p))
			}
			out.Pinned = describe(pinned)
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
		online := map[string]bool{me: s.caughtUp, v.Peer: v.Peer != "" && anywhere[v.Peer]}
		for key := range present[v.ID] {
			online[key] = true
		}
		members, err := a.store.Members(v.ID)
		if err != nil {
			return state, err
		}
		for _, m := range members {
			member := Member{Key: m.Key, Name: m.Name, Profile: Profile(m.Profile), Online: online[m.Key], Owner: m.Key == v.Owner,
				Roles: append([]string{}, roles.Has[m.Key]...)}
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

// describeCall lists who is in a channel, going by what they told us and not by what the node
// says of them. Expects a.mu.
func (a *App) describeCall(s *server, channel string) Call {
	out := Call{Channel: channel, Participants: []Participant{}}
	id := s.keys.Call(channel)
	for _, c := range s.calls {
		if c.ID != id {
			continue
		}
		for _, p := range c.Participants {
			device, key := s.present[p.Session], a.person(s, p.Session)
			if p.Session == s.link.session {
				device, key = a.id.Key(), a.store.Me()
			}
			if key == "" {
				continue
			}
			v := Participant{Session: p.Session, Key: key, Device: device, Muted: p.Muted, Deafened: p.Deafened, View: p.View, Most: p.Most, Shares: []Share{}}
			for _, s := range p.Shares {
				v.Shares = append(v.Shares, Share(s))
			}
			out.Participants = append(out.Participants, v)
		}
	}
	return out
}

func (a *App) SetName(name string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.rename(name); err != nil {
		return err
	}
	a.share("name", name)
	return nil
}

// rename changes our name on this device. Expects a.mu.
func (a *App) rename(name string) error {
	name, err := store.CleanName(name)
	if err != nil {
		return err
	}
	if before, err := a.store.Name(); err != nil || before == name {
		return err
	}
	if err := a.store.SetName(name); err != nil {
		return err
	}
	for _, s := range a.servers {
		a.enter(s) // joining again updates our profile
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
	id, err := a.take(invite.Invite{Name: name, Node: node, Owner: a.store.Me(), Secret: invite.NewSecret()})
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
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[id]; s != nil {
		a.whole(s) // nobody has anything else
	}
	return id, nil
}

// take puts us in the server of an invite. If we are in it, it takes what we don't know yet: its
// key, and where it moved to.
func (a *App) take(inv invite.Invite) (string, error) {
	if name, err := a.store.Name(); err != nil || name == "" {
		return "", errors.Join(err, errors.New("pick a name first"))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, news, err := a.store.Take(inv, false)
	if err != nil {
		return "", err
	}
	s := a.servers[id]
	if s == nil {
		a.touch()
		if err := a.attach(id); err != nil {
			return id, err
		}
		a.shareServer(a.servers[id])
		return id, nil
	}
	a.follow(s, false)
	if s.Out() {
		return id, invite.ErrEnded
	} else if !news {
		return id, store.ErrAlreadyJoined
	}
	return id, nil
}

func (a *App) LeaveServer(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	a.share("server/"+id, left)
	return a.leave(s)
}

// leave does that on this device. Expects a.mu.
func (a *App) leave(s *server) error {
	if err := a.store.RemoveServer(s.ID); err != nil {
		return err
	}
	a.drop(s)
	return nil
}

// drop lets go of a server that is gone from the store: it tells the node, and removes
// its files. Expects a.mu.
func (a *App) drop(s *server) {
	a.hangUp(s, "You left the server.")
	a.send(s, proto.TLeave, proto.Leave{Room: s.keys.Room()})
	a.cleanUp(s.ID)
	delete(a.servers, s.ID)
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
	if a.call == s.ID {
		a.call = ""
		a.emit(EventCall, CallEvent{Type: "ended", Reason: why})
	}
}

func (a *App) requireOwner(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err == nil && s.Owner != a.store.Me() {
		err = errors.New("only the owner can change this server")
	}
	return err
}

// SaveChannel changes a channel, or without an id makes a new one. write are the roles that can write
// in it besides the owner, or nil if everyone can.
func (a *App) SaveChannel(server, id, name, kind string, write []string) (string, error) {
	name, err := store.CleanName(name)
	if err != nil {
		return "", err
	}
	if id == "" {
		id = newID()
	} else if _, err := a.channel(server, id); err != nil {
		return "", err
	}
	return id, a.write(server, store.Entry{Kind: store.KindChannel, Channel: id, Name: name, Type: kind, Write: write}, id)
}

func (a *App) DeleteChannel(server, id string) error {
	c, err := a.channel(server, id)
	if err != nil {
		return err
	}
	return a.write(server, store.Entry{Kind: store.KindChannel, Channel: id, Name: c.Name, Type: c.Kind, Off: true}, "")
}

// channel finds a channel, unless someone else deleted it meanwhile.
func (a *App) channel(server, id string) (store.Channel, error) {
	channels, err := a.store.Channels(server)
	if err != nil {
		return store.Channel{}, err
	}
	for _, c := range channels {
		if c.ID == id {
			return c, nil
		}
	}
	return store.Channel{}, errors.New("that channel is gone")
}

// maxPage keeps a single request from loading an entire history.
const maxPage = 1000

func (a *App) Messages(server, channel, before string, limit int) ([]Message, error) {
	messages, err := a.store.Messages(server, channel, before, min(max(limit, 1), maxPage))
	return describe(messages), err
}

func (a *App) Search(server, query string) ([]Message, error) {
	if query = strings.TrimSpace(query); query == "" {
		return []Message{}, nil
	}
	messages, err := a.store.Search(server, query, 100)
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
	channel, author, err := a.store.ChannelOf(server, id)
	if err == nil && author != a.store.Me() {
		err = errors.New("you can only change your own messages")
	}
	if err != nil {
		return err
	}
	if files, _, err := a.store.Files(server, id); err != nil || (len(files) == 0 && strings.TrimSpace(text) == "") {
		return errors.Join(err, errors.New("the message is empty"))
	}
	return a.write(server, store.Entry{Kind: store.KindEdit, Target: id, Text: text}, channel)
}

// Remove deletes a message. For those of others that takes a role.
func (a *App) Remove(server, id string) error {
	channel, _, err := a.store.ChannelOf(server, id)
	if err != nil {
		return err
	}
	if err := a.write(server, store.Entry{Kind: store.KindDelete, Target: id}, channel); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[server]; s != nil {
		a.forget(s, id, false)
	}
	return nil
}

func (a *App) React(server, id, emote string, on bool) error {
	channel, _, err := a.store.ChannelOf(server, id)
	if err != nil {
		return err
	}
	return a.write(server, store.Entry{Kind: store.KindReact, Target: id, Emote: emote, Off: !on}, channel)
}

// Pin shows a message on the server's page, for everyone, or takes it off again.
func (a *App) Pin(server, id string, on bool) error {
	if _, _, err := a.store.ChannelOf(server, id); err != nil {
		return err
	}
	return a.write(server, store.Entry{Kind: store.KindPart, Type: store.PartPin + id, Off: !on}, "")
}

// SavePlan changes one of our plans, or without an ID makes a new one. Then we are coming. Others
// say so with React, and Remove takes it back.
func (a *App) SavePlan(server string, plan Plan) error {
	text, err := store.Plan(plan).Text()
	if err != nil {
		return err
	}
	if plan.ID != "" {
		return a.Edit(server, plan.ID, text)
	}
	name, err := a.store.Name()
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.joined(server); err != nil {
		return err
	}
	made, err := a.store.Append(server, store.Entry{Kind: store.KindText, Channel: store.PlanChannel, Name: name, Text: text})
	if err != nil {
		return err
	}
	return a.writeLocked(server, store.Entry{Kind: store.KindReact, Target: made.ID(server), Emote: store.Going}, "", a.flush)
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
	if err == nil && (e.Write != nil || e.Roles != nil) { // which our app also lists something for
		var takes bool
		if err = a.hurry(s); err == nil {
			takes, err = a.takes(id, e)
		}
		if err == nil {
			err = s.ready(takes)
		}
	}
	if err != nil {
		return err
	}
	if _, err := a.store.Append(id, e); err != nil {
		return err
	}
	if s.Request && e.Kind == store.KindText {
		if err := a.admit(s); err != nil {
			return err
		}
	}
	pass(s)
	a.reachOut(s)
	if channel != "" {
		a.emit(EventMessages, MessagesEvent{Server: id, Channel: channel})
	}
	a.touch()
	return nil
}

// takes tells whether someone may lose something by a change to roles, or to who can write in a channel. Only then
// it matters whether our list of what they did lacks something. Another device of ours, also one that is gone by
// now, may have given them more than we know of.
func (a *App) takes(server string, e store.Entry) (bool, error) {
	if e.Roles == nil { // nobody wrote in a new channel yet
		channels, err := a.store.Channels(server)
		return slices.ContainsFunc(channels, func(c store.Channel) bool { return c.ID == e.Channel }), err
	}
	before, err := a.store.Roles(server)
	own, err2 := a.store.Own()
	if err := errors.Join(err, err2); err != nil {
		return true, err
	}
	on, out := own.Devices()
	if len(on)+len(out) > 1 {
		return true, nil
	}
	for person, had := range before.Has {
		has, can := e.Roles.Has[person], e.Roles.Can(person)
		if slices.ContainsFunc(had, func(id string) bool { return !slices.Contains(has, id) }) ||
			slices.ContainsFunc(before.Can(person), func(what string) bool { return !slices.Contains(can, what) }) {
			return true, nil
		}
	}
	return false, nil
}

func newID() string { return uuid.NewString() }

// CallJoin enters a call, and leaves any other. An event says when we are in. It
// returns the key that the webview derives its frame encryption keys from.
func (a *App) CallJoin(id, channel string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.joined(id)
	if err != nil {
		return "", err
	}
	if !s.caughtUp {
		return "", errors.New("not connected to this server's node")
	}
	if prev := a.servers[a.call]; prev != nil && prev.link != s.link {
		a.send(prev, proto.TCallLeave, struct{}{})
	}
	a.call = id
	return base64.StdEncoding.EncodeToString(s.keys.Media(channel)),
		s.link.conn.Send(proto.TCallJoin, proto.CallJoin{Room: s.keys.Room(), Call: s.keys.Call(channel)})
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

func (a *App) CallLeave() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	err := a.sendInCall(proto.TCallLeave, struct{}{})
	a.call = ""
	return err
}

func (a *App) CallOffer(sdp string) error {
	return a.inCall(proto.TRTC, proto.RTC{Target: proto.TargetPub, SDP: sdp})
}

func (a *App) CallAnswer(sdp string) error {
	return a.inCall(proto.TRTC, proto.RTC{Target: proto.TargetSub, SDP: sdp})
}

func (a *App) CallPublish(id, kind string) error {
	return a.inCall(proto.TPublish, proto.Share{ID: id, Kind: kind})
}

func (a *App) CallUnpublish(id string) error {
	return a.inCall(proto.TUnpublish, proto.Unpublish{ID: id})
}

func (a *App) CallWatch(ids []string) error {
	return a.inCall(proto.TWatch, proto.Watch{IDs: ids})
}

func (a *App) CallStatus(muted, deafened bool, view, most string) error {
	return a.inCall(proto.TStatus, proto.Status{Muted: muted, Deafened: deafened, View: view, Most: most})
}
