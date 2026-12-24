package app

import (
	"errors"

	"github.com/piheta/sept/internal/store"
)

var errOut = errors.New("you aren't in this server any more")

// NewKey gives a server of ours a new key. Everyone in it gets that, except those in
// without, by their keys: they are removed. Older invites stop working.
//
// It takes a connection, so that we know about everyone, and about a key that
// another copy of our app made. And it takes a node that turns away apps from before
// there were new keys, or people with one of those would stay behind.
func (a *App) NewKey(id string, without []string) error {
	if err := a.requireOwner(id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	switch {
	case err != nil:
		return err
	case !s.caughtUp:
		return errors.New("not connected to this server's node")
	case s.link.version < 1:
		return errors.New("this server's node is too old. Update it, or move the server to another one")
	}
	removed := map[string]int64{}
	for _, key := range without {
		removed[key] = 0 // the store knows until when they count
	}
	return a.relocate(s, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Removed: removed}})
}
