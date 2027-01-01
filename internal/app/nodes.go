package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"slices"
	"time"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Nobody has to know about nodes to create a server: it goes on one of the user's
// own if they have any, and otherwise on a public one. Everyone in a server uses
// the same node, so only its owner can move it. See package store for how.

// publicNodes are for everyone, and ours to run. Servers keep the address of the node
// they are on, so one that was in a release has to stay reachable by the same name and
// with the same key.
var publicNodes = []string{"~CCS0NmChQGoPGCdsymh37LUysPIF--ZjQMjsrBCOHDY@node-se-1.sept.chat:7378"}

// tellEvery is how often we try to reach the nodes that servers of ours left, at
// first and at most.
var tellEvery = [2]time.Duration{time.Minute, 30 * time.Minute}

func hostOf(address string) string {
	_, host := invite.SplitToken(address)
	return host
}

// AddNode makes a node the last one that new servers go on.
func (a *App) AddNode(address string) error {
	address, err := invite.NormalizeNode(address)
	if err != nil {
		return err
	}
	if err := client.Check(a.ctx, address, a.id); err != nil {
		return err
	}
	return a.changeNodes(func(n *store.Nodes) error {
		if at := indexOf(n.List, hostOf(address)); at >= 0 {
			n.List[at] = address // it may have a new token
			return nil
		}
		n.List = append(n.List, address)
		return nil
	})
}

// RemoveNode forgets one of our nodes. Servers stay where they are.
func (a *App) RemoveNode(host string) error {
	return a.changeNodes(func(n *store.Nodes) error {
		n.List = slices.DeleteFunc(n.List, func(address string) bool { return hostOf(address) == host })
		n.Only = n.Only && len(n.List) > 0
		return nil
	})
}

// PreferNode puts one of our nodes before the others.
func (a *App) PreferNode(host string) error {
	return a.changeNodes(func(n *store.Nodes) error {
		at := indexOf(n.List, host)
		if at < 0 {
			return errors.New("that node is gone")
		}
		address := n.List[at]
		n.List = slices.Insert(slices.Delete(n.List, at, at+1), 0, address)
		return nil
	})
}

// OnlyOwnNodes keeps new servers off public nodes.
func (a *App) OnlyOwnNodes(on bool) error {
	return a.changeNodes(func(n *store.Nodes) error {
		n.Only = on
		return nil
	})
}

func indexOf(nodes []string, host string) int {
	return slices.IndexFunc(nodes, func(address string) bool { return hostOf(address) == host })
}

func (a *App) changeNodes(change func(n *store.Nodes) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, err := a.store.Nodes()
	if err != nil {
		return err
	}
	if err := change(&n); err != nil {
		return err
	}
	a.touch()
	return a.store.SetNodes(n)
}

// others are the public nodes that servers of ours may go on.
func others(own store.Nodes) []string {
	if own.Only {
		return nil
	}
	return publicNodes
}

// pick finds a node for a server: the first of ours that works, or else whichever
// public one answers first.
func (a *App) pick() (string, error) {
	own, err := a.store.Nodes()
	if err != nil {
		return "", err
	}
	ours, public := own.List, others(own)
	if len(ours)+len(public) == 0 {
		return "", errors.New("there is no node to put it on: add one in the settings")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	results := make([]chan error, len(ours))
	for i, address := range ours {
		results[i] = make(chan error, 1)
		go func() { results[i] <- client.Check(ctx, address, a.id) }()
	}
	var failed error
	for i, address := range ours {
		err := <-results[i]
		if err == nil {
			return address, nil
		}
		slog.Info("own node not usable", "node", hostOf(address), "error", err)
		if failed == nil {
			failed = err
		}
	}
	type answer struct {
		address string
		err     error
	}
	answers := make(chan answer, len(public))
	for _, address := range public {
		go func() { answers <- answer{address, client.Check(ctx, address, a.id)} }()
	}
	for range public {
		v := <-answers
		if v.err == nil {
			return v.address, nil
		}
		slog.Info("public node not usable", "node", hostOf(v.address), "error", v.err)
	}
	if len(ours) == 1 && len(public) == 0 {
		return "", failed
	}
	return "", errors.New("no node can be reached right now")
}

// MoveServer puts a server of ours on another one of our nodes, or on a public one. Everyone who can
// still be reached comes along. The others need a new invite.
func (a *App) MoveServer(id, host string) error {
	if err := a.requireOwner(id); err != nil {
		return err
	}
	now, err := a.store.Server(id)
	if err != nil {
		return err
	}
	own, err := a.store.Nodes()
	if err != nil {
		return err
	}
	nodes := slices.Concat(own.List, others(own))
	at := indexOf(nodes, host)
	if at < 0 {
		return errors.New("that node is gone")
	}
	address := nodes[at]
	if address == now.Node {
		return errors.New("the server is on that node already")
	}
	if err := client.Check(a.ctx, address, a.id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	move := store.Entry{Kind: store.KindNode, Nodes: []string{address}}
	if notes := a.shared(); notes != nil && hostOf(notes.Node) == hostOf(s.Node) { // the node may be about to go
		if err := a.relocate(notes, move); err != nil {
			return err
		}
	}
	return a.relocate(s, move)
}

// goodbye is the Ref of our word that a server goes to another room.
const goodbye = math.MaxInt64

// relocate writes an entry that puts a server of ours in another room, and goes there once the old one has word of
// that. The others leave when they read it, and the node sends everything in order. So by then we have all that they
// have from there. Expects a.mu.
func (a *App) relocate(s *server, e store.Entry) error {
	if err := a.hurry(s); err != nil {
		return err
	}
	if _, err := a.store.Append(s.ID, e); err != nil {
		return err
	}
	word, err := a.store.Word(s.ID)
	// The old room gets nothing else that it lacks, as not everyone there may come along.
	a.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), Data: s.seal(packet{Entries: word}), Keep: true, Ref: goodbye})
	s.brings, s.leaving = true, time.Now()
	s.sending, s.sent = time.Time{}, nil // what is still on its way there goes to the new one as well
	if !s.connected() {
		a.follow(s, false)
	}
	return err
}

// follow goes to the room that a server is in now, if we are still in another one:
// on another node, or from before it got a new key. read tells whether we have all that
// the others have from there. Expects a.mu.
func (a *App) follow(s *server, read bool) {
	now, err := a.store.Server(s.ID)
	if err == nil && read && len(s.turns) > 0 && (now.Node != s.Node || !bytes.Equal(now.Key.Secret, s.Key.Secret)) {
		s.leaving = time.Now() // so the old room gets nothing else, see flush
		if a.hurry(s) != nil { // what waits is from there, or anyone could have us think that we lack something
			return
		}
		now, err = a.store.Server(s.ID)
	}
	s.leaving = time.Time{}
	if err != nil {
		slog.Error("read server", "error", err)
		return
	}
	rekeyed := !bytes.Equal(now.Key.Secret, s.Key.Secret)
	if now.Node == s.Node && !rekeyed {
		return
	}
	keys, err := keysOf(now)
	if err != nil {
		slog.Error("read key", "error", err)
		return
	}
	slog.Info("server moved", "server", s.Name, "node", hostOf(now.Node), "key", now.Key.N)
	a.send(s, proto.TLeave, proto.Leave{Room: s.keys.Room()})
	if rekeyed {
		a.refresh(s) // what someone wrote after they were removed is gone
	}
	if now.Out() {
		a.hangUp(s, "You aren't in "+s.Name+" any more.")
		if now.Removed {
			a.cleanUp(s.ID)
		}
	}
	a.away(s)
	old := s.link
	s.Server, s.keys = now, keys
	if !read {
		a.missed(s) // the old room may have had more, and whoever left it could be gone before the new one has that
	}
	if a.ctx.Err() != nil {
		return // we go there at the next start
	}
	s.link = a.linkTo(a.addressFor(now))
	a.release(old)
	a.enter(s)
	for _, chat := range a.servers {
		if chat.Knocked && (chat.Knock == s.ID || chat == s) { // the new room doesn't have it, or it's about the old one
			a.setKnock(chat, chat.Knock, false)
		}
	}
	select {
	case a.moved <- struct{}{}:
	default:
	}
	a.renewSoon() // our other devices may not know yet
	a.touch()
}

// linkTo returns the connection to a node, and starts it if there is none. Expects
// a.mu, like release.
func (a *App) linkTo(node string) *link {
	if node == "" {
		return &link{conn: &client.Conn{}} // never connects: notes, and chats that wait
	}
	if l := a.links[node]; l != nil {
		return l
	}
	l := &link{asking: make(chan struct{}, cardsAtOnce)}
	l.conn = &client.Conn{
		Address: node, ID: a.id,
		OnOnline:  func(ready proto.Ready) { a.online(l, ready) },
		OnOffline: func() { a.offline(l) },
		OnRefused: func(why *client.Refused) { a.refused(l, why) },
		OnFrame:   func(f proto.Frame) { a.frame(l, f) },
	}
	a.links[node] = l
	var ctx context.Context
	ctx, l.cancel = context.WithCancel(a.ctx)
	a.running.Go(func() { l.conn.Run(ctx) })
	return l
}

// release ends a connection that no server uses any more.
func (a *App) release(l *link) {
	if l.cancel == nil {
		return // it never connected
	}
	for _, s := range a.servers {
		if s.link == l {
			return
		}
	}
	l.cancel()
	delete(a.links, l.conn.Address)
}

// handOver sends the node the files of our messages that were on another one, and
// after its files each message. Newest first, and next to everything else, since
// it can be a lot. Expects a.mu.
func (a *App) handOver(s *server) {
	if s.moving {
		return
	}
	s.moving = true
	at := s.room()
	a.running.Go(func() {
		for {
			row, files, err := a.store.Parked(s.ID)
			for _, f := range files {
				if err == nil {
					err = a.giveFile(at, a.files.path(s.ID, f.ID()), f)
				}
				if errors.Is(err, os.ErrNotExist) {
					err = nil // we deleted it, or removed it from this device
				}
			}
			a.mu.Lock()
			if err != nil {
				slog.Info("hand over files", "server", s.Name, "error", err)
			}
			if row == 0 || a.ctx.Err() != nil || a.servers[s.ID] != s || s.room() != at || !s.caughtUp {
				// What is left has its turn when we are connected again.
				s.moving = false
				again := row != 0 && a.servers[s.ID] == s && s.caughtUp
				if again && a.ctx.Err() == nil {
					a.handOver(s)
				}
				a.mu.Unlock()
				return
			}
			if err := a.store.Unpark(row); err != nil {
				slog.Error("hand over message", "error", err)
			}
			a.flush(s)
			a.mu.Unlock()
		}
	})
}

// leaveWord tells members who were offline where servers of ours went. They look in
// the old rooms, so it leaves word there, and again every day. Once the server has
// another key, nothing else stays there: others may come with the old one too.
func (a *App) leaveWord() {
	wait := tellEvery[0]
	for {
		left, err := a.store.Uninformed()
		if err != nil {
			slog.Error("read old rooms", "error", err)
		}
		for _, l := range left {
			if err := a.inform(l); err != nil {
				slog.Info("no word left in old room", "node", hostOf(l.Node), "error", err)
			}
		}
		select {
		case <-time.After(wait):
			wait = min(wait*2, tellEvery[1])
		case <-a.moved:
			wait = tellEvery[0]
		case <-a.ctx.Done():
			return
		}
	}
}

func (a *App) inform(l store.Left) error {
	word, err := a.store.Word(l.Server)
	if err != nil {
		return err
	}
	keys, err := invite.Derive(l.Key, l.Owner)
	if err != nil {
		return err
	}
	if err := client.Leave(a.ctx, l.Node, a.id, keys.Room(), seal(keys, packet{Entries: word}), l.Alone); err != nil {
		return err
	}
	return a.store.Informed(l)
}
