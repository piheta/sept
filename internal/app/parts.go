package app

import (
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/piheta/sept/internal/store"
)

// The owner of a server can change all of this, and whoever has a role that lets them. If we can't,
// the store says so.

// EditServer changes the name of a server, and what it says about itself.
func (a *App) EditServer(id, name, about string) error {
	name, err := store.CleanName(name)
	if err != nil {
		return err
	}
	old, err := a.store.Server(id)
	if about = strings.TrimSpace(about); err == nil && about != old.About {
		err = a.write(id, store.Entry{Kind: store.KindPart, Type: store.PartAbout, Text: about}, "")
	}
	if err == nil && name != old.Name {
		err = a.write(id, store.Entry{Kind: store.KindServer, Name: name}, "")
	}
	return err
}

// SetServerPicture changes the icon or the background of a server, like SetPicture.
func (a *App) SetServerPicture(id, part, data, gif string) error {
	if part != store.PartIcon && part != store.PartBackground {
		return errors.New("no such picture")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	defer a.tidy()
	e, err := a.pictureFrom(data, gif)
	if err != nil {
		return err
	}
	e.Kind, e.Type = store.KindPart, part
	if err := a.writeLocked(id, e, "", a.flush); err != nil {
		return err
	}
	a.sharePictures(a.servers[id])
	return nil
}

// sharePictures gives the node of a server the GIFs of its icon and background if we can change
// those, again if the node has dropped them by now. Members see the still pictures until they are
// there. Expects a.mu.
func (a *App) sharePictures(s *server) {
	roles, err := a.store.Roles(s.ID)
	list, err2 := a.store.Moving()
	if err := errors.Join(err, err2); err != nil {
		slog.Error("read GIFs", "error", err)
		return
	}
	if me := a.store.Me(); s.Owner != me && !slices.Contains(roles.Can(me), store.CanPage) || !s.caughtUp {
		return
	}
	for _, m := range list {
		if !m.Owned || m.Server != s.ID {
			continue
		}
		path := a.files.path(moving, m.ID)
		if _, err := os.Stat(path); err != nil {
			continue // set on another device, which shares it
		}
		at, f := s.room(), m.File
		a.running.Go(func() {
			if err := a.giveFile(at, path, f); err != nil {
				slog.Info("send GIF", "server", s.Name, "error", err)
			}
		})
	}
}

// ArrangeChannels puts the channels of a server in the given order, which everyone
// sees. Channels it leaves out come after the others.
func (a *App) ArrangeChannels(id string, order []string) error {
	channels, err := a.store.Channels(id)
	if err != nil {
		return err
	}
	known := make(map[string]bool, len(channels))
	for _, c := range channels {
		known[c.ID] = true
	}
	var keep []string
	for _, channel := range order {
		if known[channel] {
			keep = append(keep, channel)
			known[channel] = false // once
		}
	}
	if len(keep) == 0 {
		return errors.New("that server has none of those channels")
	}
	return a.write(id, store.Entry{Kind: store.KindPart, Type: store.PartOrder, Order: keep}, "")
}
