package app

import (
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/piheta/sept/internal/store"
)

var errOut = errors.New("you aren't in this server any more")

// renewWithin is how long it takes at most until a server gets a new key by itself. Each of the
// owner's devices waits for a moment of its own, so that they don't all make one.
var renewWithin = 5 * time.Second

// NewKey gives a server of ours a new key. Everyone in it gets that, except those in
// without, by their keys: they are removed. Older invites stop working.
//
// We have to know about everyone for that, and about a key that another device of ours made, see ready.
func (a *App) NewKey(id string, without []string) error {
	if err := a.requireOwner(id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	if err := s.ready(); err != nil {
		return err
	}
	removed := map[string]int64{}
	for _, key := range without {
		removed[key] = 0 // the store knows until when they count
	}
	whole := s.whole()
	if err := a.relocate(s, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Removed: removed}}); err != nil || !whole {
		return err
	}
	_, err = a.store.Keep(s.ID) // at once, before someone passes on more of theirs
	return err
}

// renewSoon is for when someone may have removed a device, which still has the keys of the
// servers it was in, or when someone may not know the way to our chat. Expects a.mu.
func (a *App) renewSoon() {
	if a.renewing {
		return
	}
	a.renewing = true
	a.running.Go(func() {
		select {
		case <-time.After(rand.N(renewWithin)):
		case <-a.ctx.Done():
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.renewing = false
		a.renew()
	})
}

// renew gives those of our servers a new key that need one, for everyone who is in them now.
// Those that we aren't connected to have their turn once we are. Then those who are online hear
// where our chats are, and our other devices where our servers are. Expects a.mu.
func (a *App) renew() {
	for _, s := range a.servers {
		a.keep(s)
	}
	stale, err := a.store.Stale()
	if err != nil {
		slog.Error("find old keys", "error", err)
	}
	for _, id := range stale {
		s := a.servers[id]
		if s == nil || s.ready() != nil {
			continue
		}
		node := s.Node
		err := a.relocate(s, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}})
		if err == nil && (s.Peer == "" || a.notes(s)) { // a device of ours could still say with an old date that it moved
			err = a.relocate(s, store.Entry{Kind: store.KindNode, Nodes: []string{node}})
		}
		if err != nil {
			slog.Error("renew key", "server", s.Name, "error", err)
		}
	}
	for _, s := range a.servers {
		a.reachOut(s)
	}
	a.shareNews()
}
