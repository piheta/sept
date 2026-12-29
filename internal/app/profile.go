package app

import (
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/piheta/sept/internal/store"
)

// SetAbout changes what our profile says about us.
func (a *App) SetAbout(text string) error {
	if err := a.store.SetAbout(text); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.showProfile()
	return nil
}

// SetPicture changes the picture or background of our profile, given as a JPEG in
// base64. Without data it is removed. If it stands for a GIF, gif is the id of
// that from NewFile, with all pieces added.
func (a *App) SetPicture(part, data, gif string) error {
	a.mu.Lock() // keeps the GIF from being tidied up before it is in use
	defer a.mu.Unlock()
	defer a.tidy() // the GIF this replaces, or this one if it went wrong
	e, err := a.pictureFrom(data, gif)
	if err == nil {
		err = a.store.SetPicture(part, e)
	}
	if err != nil {
		return err
	}
	a.showProfile()
	return nil
}

// pictureFrom reads what the page has for a picture into an entry. Expects a.mu.
func (a *App) pictureFrom(data, gif string) (e store.Entry, err error) {
	if e.Data, err = base64.StdEncoding.DecodeString(data); err != nil || gif == "" {
		return e, err
	}
	if e.Files, err = a.finish(moving, []string{gif}); err != nil {
		return e, err
	}
	a.files.done([]string{gif})
	return e, checkGIF(a.files.path(moving, e.Files[0].ID()))
}

func checkGIF(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return store.CheckGIF(f)
}

// showProfile passes a change of our profile on to everyone. Expects a.mu.
func (a *App) showProfile() {
	for _, s := range a.servers {
		a.introduce(s)
		a.flush(s)
	}
	a.touch()
}

// introduce writes our profile to a server, unless it is there already: first whose device this
// is. GIFs go to its node before the rest, again if it has dropped them by now. That needs a
// connection, so otherwise it waits for the next one. Expects a.mu.
func (a *App) introduce(s *server) {
	list, err := a.store.Moving()
	if err = errors.Join(a.store.ShowDevice(s.ID), err); err != nil {
		slog.Error("read profile", "error", err)
		return
	}
	var ours []store.File
	for _, m := range list {
		if m.Server == "" {
			ours = append(ours, m.File)
		}
	}
	if len(ours) == 0 {
		a.writeProfile(s)
		return
	}
	if !s.caughtUp {
		return
	}
	at := s.room()
	a.running.Go(func() {
		for _, f := range ours {
			if err := a.giveFile(at, a.files.path(moving, f.ID()), f); err != nil {
				slog.Info("send GIF", "server", s.Name, "error", err) // people see the still picture
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.servers[s.ID] == s {
			a.writeProfile(s)
			a.flush(s)
		}
	})
}

func (a *App) writeProfile(s *server) {
	if err := a.store.ShowProfile(s.ID); err != nil {
		slog.Error("show profile", "server", s.Name, "error", err)
	}
	a.tidy()
}

// FetchGIF returns where ServeHTTP has the GIF of a profile, once it is on this
// device. id is the part after the dot.
func (a *App) FetchGIF(id string) (string, error) {
	list, err := a.store.Moving()
	if err != nil {
		return "", err
	}
	path := a.files.path(moving, id)
	err = errors.New("nobody shows that GIF any more")
	for _, m := range list {
		if m.ID != id {
			continue
		}
		if _, missing := os.Stat(path); missing != nil {
			if m.Server == "" {
				continue
			}
			if err = a.fetch(m.Server, m.File, path); err != nil {
				continue // someone in two servers shows it in both
			}
		}
		if err = checkGIF(path); err != nil {
			return "", errors.Join(err, os.Remove(path))
		}
		return "/files/" + moving + "/" + id + "?type=image/gif", nil
	}
	return "", err
}

// tidy removes GIFs that nobody shows any more. Expects a.mu.
func (a *App) tidy() {
	list, err := a.store.Moving()
	if err != nil {
		slog.Error("tidy up GIFs", "error", err)
		return
	}
	shown := map[string]bool{}
	for _, m := range list {
		shown[m.ID] = true
	}
	found, _ := os.ReadDir(filepath.Join(a.files.dir, moving)) // there may be none
	for _, f := range found {
		if shown[f.Name()] || strings.HasSuffix(f.Name(), unfinished) {
			continue
		}
		if err := os.Remove(filepath.Join(a.files.dir, moving, f.Name())); err != nil {
			slog.Warn("remove GIF", "error", err)
		}
	}
}
