package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	old, _, err := a.store.NodeOf(id)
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
	if address == old {
		return errors.New("the server is on that node already")
	}
	if err := client.Check(a.ctx, address, a.id); err != nil {
		return err
	}
	if err := a.write(id, store.Entry{Kind: store.KindNode, Nodes: []string{address}}, ""); err != nil {
		return err
	}
	a.follow(id)
	select {
	case a.moved <- struct{}{}:
	default:
	}
	return nil
}

// follow connects to the node that a server is on, if that isn't the one we know.
func (a *App) follow(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[id]
	if s == nil || a.ctx.Err() != nil {
		return
	}
	node, storage, err := a.store.NodeOf(id)
	if err != nil {
		slog.Error("read node", "error", err)
		return
	}
	if node == s.Node {
		return
	}
	slog.Info("server moved", "server", s.Name, "node", hostOf(node))
	a.send(s, proto.TLeave, proto.Leave{Room: id})
	a.away(s)
	old := s.link
	s.Node, s.Storage = node, storage
	s.link = a.linkTo(a.addressFor(s.Server))
	a.release(old)
	a.enter(s)
	for _, chat := range a.servers {
		if chat.Knock == s.ID && chat.Knocked { // the new node doesn't have it
			chat.Knocked = false
			if err := a.store.SetKnock(chat.ID, s.ID, false); err != nil {
				slog.Error("save knock", "error", err)
			}
		}
	}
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
	l := &link{}
	l.conn = &client.Conn{
		Address: node, ID: a.id,
		OnOnline:  func(ready proto.Ready) { a.online(l, ready) },
		OnOffline: func() { a.offline(l) },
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
	conn := s.link.conn
	a.running.Go(func() {
		for {
			row, files, err := a.store.Parked(s.ID)
			for _, f := range files {
				if err == nil {
					err = a.giveFile(conn, s.ID, a.files.path(s.ID, f.ID()), f)
				}
				if errors.Is(err, os.ErrNotExist) {
					err = nil // we deleted it, or removed it from this device
				}
			}
			a.mu.Lock()
			if err != nil {
				slog.Info("hand over files", "server", s.Name, "error", err)
			}
			if row == 0 || a.ctx.Err() != nil || a.servers[s.ID] != s || s.link.conn != conn || !s.caughtUp {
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

// leaveWord tells the nodes that servers of ours were on where those are now, until
// each has heard it. Members who were offline come looking there.
func (a *App) leaveWord() {
	wait := tellEvery[0]
	for {
		left, err := a.store.Uninformed()
		if err != nil {
			slog.Error("read old nodes", "error", err)
		}
		for _, l := range left {
			if err := a.inform(l); err != nil {
				slog.Info("old node not informed", "node", hostOf(l.Node), "error", err)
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
	entry, id, err := a.store.Moved(l.Server)
	if err != nil || entry == nil {
		return err
	}
	name, err := a.store.Name()
	if err != nil {
		return err
	}
	a.mu.Lock()
	s := a.servers[l.Server]
	if s == nil {
		a.mu.Unlock()
		return nil
	}
	profile, _ := json.Marshal(a.profile(s, name))
	hello, word := s.keys.Seal(profile), s.seal(packet{Entries: []store.Signed{*entry}})
	a.mu.Unlock()
	if err := client.Leave(a.ctx, l.Node, a.id, l.Server, hello, word); err != nil {
		return err
	}
	return a.store.Informed(l, id)
}

// moveOf reads the part of an invite that tells where the server moved to.
func moveOf(inv invite.Invite) ([]store.Signed, error) {
	if len(inv.Move) == 0 {
		return nil, nil
	}
	var entry store.Signed
	if err := json.Unmarshal(inv.Move, &entry); err != nil {
		return nil, fmt.Errorf("%w: %w", invite.ErrInvalid, err)
	}
	return []store.Signed{entry}, nil
}
