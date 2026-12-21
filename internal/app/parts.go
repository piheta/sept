package app

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"os"

	"github.com/piheta/sept/internal/store"
)

// SetServerIcon changes the icon of a server we own, given as a JPEG in base64.
// Without data it is removed. If it stands for a GIF, gif is the id of that from
// NewFile, with all pieces added.
func (a *App) SetServerIcon(id, data, gif string) error {
	picture, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return err
	}
	if err := a.requireOwner(id); err != nil {
		return err
	}
	a.mu.Lock() // keeps the GIF from being tidied up before it is in use
	defer a.mu.Unlock()
	defer a.tidy() // the GIF this replaces, or this one if it went wrong
	e := store.Entry{Kind: store.KindPart, Type: store.PartIcon, Data: picture}
	if gif != "" {
		list, err := a.finish(moving, []string{gif})
		if err != nil {
			return err
		}
		a.files.done([]string{gif})
		if err := checkGIF(a.files.path(moving, list[0].ID())); err != nil {
			return err
		}
		e.Files = list
	}
	if err := a.writeLocked(id, e, "", a.flush); err != nil {
		return err
	}
	a.shareIcon(a.servers[id])
	return nil
}

// shareIcon gives the node of a server we own the GIF of its icon, again if the
// node has dropped it by now. Members see the still picture until it's there.
// Expects a.mu.
func (a *App) shareIcon(s *server) {
	if s.Owner != a.id.Key() || !s.caughtUp {
		return
	}
	list, err := a.store.Moving()
	if err != nil {
		slog.Error("read icons", "error", err)
		return
	}
	for _, m := range list {
		if !m.Icon || m.Server != s.ID {
			continue
		}
		path := a.files.path(moving, m.ID)
		if _, err := os.Stat(path); err != nil {
			continue // set on another device of ours, which shares it
		}
		conn, f := s.link.conn, m.File
		a.running.Go(func() {
			if err := a.giveFile(conn, s.ID, path, f); err != nil {
				slog.Info("send icon", "server", s.Name, "error", err)
			}
		})
	}
}

// ArrangeChannels puts the channels of a server we own in the given order, which
// everyone sees. Channels it leaves out come after the others.
func (a *App) ArrangeChannels(id string, order []string) error {
	if err := a.requireOwner(id); err != nil {
		return err
	}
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
