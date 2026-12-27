package app

import (
	"cmp"
	"errors"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/store"
)

// NewWords returns twelve words for someone new, see identity.Words. They are written down nowhere.
func (a *App) NewWords() string { return identity.NewWords() }

// SetUp makes this device that of someone with words: the first one of someone new, or with back, one
// of someone who lost all of theirs. The words only say who that is. Friends have to do the rest:
// they send new invites, and their chats with us come back once we meet somewhere.
func (a *App) SetUp(name, words string, back bool) error {
	name, err := store.CleanName(name)
	if err != nil {
		return err
	}
	w, err := identity.OpenWords(words)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if before, err := a.store.Name(); err != nil || before != "" {
		return cmp.Or(err, errors.New("delete everything on this device first"))
	}
	at := int64(1) // so what the words say later counts more, whatever the clocks say
	if back {
		at = max(time.Now().UnixMilli(), 2)
	}
	if err := a.store.Become(w.Person); err != nil {
		return err
	}
	notes, err := a.store.AddChat(w.Person, "", "") // for the list of our devices
	if err == nil {
		err = a.store.Learn(identity.List{Person: w.Person, Links: []identity.Link{w.Add(a.id, at)}})
	}
	if err == nil {
		err = a.store.SetName(name)
	}
	if err != nil {
		return errors.Join(err, a.store.RemoveServer(notes), a.store.Become(a.id.Key()))
	}
	a.touch()
	return a.attach(notes)
}
