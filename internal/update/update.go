// Package update replaces the app with a newer release from GitHub, once someone
// asks for it.
package update

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// Event carries a Status whenever it changes.
const Event = "update"

const (
	firstCheck = 10 * time.Second
	checkEvery = 6 * time.Hour
)

type Stage string

const (
	StageNone        Stage = ""
	StageChecking    Stage = "checking"
	StageDownloading Stage = "downloading"
	StageReady       Stage = "ready" // waits for Restart
)

type Status struct {
	// Current is empty for builds that aren't releases. Those don't update.
	Current string `json:"current"`
	// Next is the newer version, if there is one.
	Next  string `json:"next"`
	Stage Stage  `json:"stage"`
	// Done is how much of it has been downloaded, in percent.
	Done int `json:"done"`
	// Fixed means that the app can't replace itself, because of where it is.
	Fixed bool `json:"fixed"`
}

type Updates struct {
	emit    func(Status)
	engine  *updater.Updater
	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup

	mu         sync.Mutex
	status     Status
	restarting bool
}

// New takes the version of this build, and what to tell about changes.
func New(version string, emit func(Status)) *Updates {
	u := &Updates{emit: emit, status: Status{Current: strings.TrimPrefix(version, "v")}}
	u.ctx, u.stop = context.WithCancel(context.Background())
	return u
}

// Start looks for updates from now on.
//
//wails:ignore
func (u *Updates) Start(engine *updater.Updater) error {
	if u.status.Current == "" {
		return nil
	}
	if err := engine.Init(updater.Config{
		CurrentVersion: u.status.Current,
		Providers:      []updater.Provider{newSource(u.progress)},
		Window:         updater.WindowNone,
	}); err != nil {
		return err
	}
	u.engine = engine
	u.running.Go(func() {
		wait := firstCheck
		for {
			select {
			case <-u.ctx.Done():
				return
			case <-time.After(wait):
			}
			sweep()
			if err := u.Check(); err != nil {
				slog.Info("look for updates", "error", err)
			}
			wait = checkEvery
		}
	})
	return nil
}

// Close gives up a download, and forgets one that nobody restarted for.
//
//wails:ignore
func (u *Updates) Close() {
	// Under the lock, so that begin either counts its work before this waits,
	// or sees that we are closing.
	u.mu.Lock()
	u.stop()
	u.mu.Unlock()
	u.running.Wait()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.status.Stage == StageReady && !u.restarting {
		if dir := filepath.Dir(u.engine.DownloadedPath()); strings.HasPrefix(filepath.Base(dir), "wails-update-") {
			os.RemoveAll(dir)
		}
	}
}

func (u *Updates) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *Updates) change(f func(s *Status)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	f(&u.status)
	u.emit(u.status)
}

func (u *Updates) progress(percent int) { u.change(func(s *Status) { s.Done = percent }) }

// begin enters a stage, unless something else is going on.
func (u *Updates) begin(stage Stage) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.engine == nil || u.status.Stage != StageNone || u.ctx.Err() != nil {
		return false
	}
	u.status.Stage, u.status.Done = stage, 0
	u.emit(u.status)
	u.running.Add(1)
	return true
}

// Check looks for a newer release.
func (u *Updates) Check() error {
	if !u.begin(StageChecking) {
		return nil
	}
	defer u.running.Done()
	found, err := u.engine.Check(u.ctx)
	fixed := found != nil && !replaceable()
	u.change(func(s *Status) {
		s.Stage = StageNone
		if err == nil {
			s.Next, s.Fixed = "", fixed
			if found != nil {
				s.Next = found.Version
			}
		}
	})
	return plain(err)
}

// Download gets the newer release that Check found, and makes it ready to start.
func (u *Updates) Download() error {
	if u.Status().Next == "" {
		return errors.New("there is nothing to update to")
	}
	if !u.begin(StageDownloading) {
		return nil
	}
	defer u.running.Done()
	err := u.engine.DownloadAndInstall(u.ctx)
	if err == nil {
		err = trust(u.engine.DownloadedPath())
	}
	u.change(func(s *Status) {
		s.Stage = StageReady
		if err != nil {
			s.Stage = StageNone
		}
	})
	return plain(err)
}

// Restart closes the app and starts the new version.
func (u *Updates) Restart() error {
	u.mu.Lock()
	if u.status.Stage != StageReady || u.restarting {
		u.mu.Unlock()
		return nil
	}
	u.restarting = true
	u.mu.Unlock()
	err := u.engine.Restart(u.ctx)
	if err != nil {
		u.mu.Lock()
		u.restarting = false
		u.mu.Unlock()
	}
	return plain(err)
}

// plain returns the innermost reason, without the updater's own prefixes.
func plain(err error) error {
	if err == nil {
		return nil
	}
	slog.Error("update", "error", err)
	text := err.Error()
	for _, prefix := range []string{"updater: ", "all providers failed: ", "Sept: "} {
		text = strings.TrimPrefix(text, prefix)
	}
	return errors.New(text)
}

// place is what an update replaces: the program, or the whole app on a Mac.
func place() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		if app, _, ok := strings.Cut(path, ".app/Contents/MacOS/"); ok {
			return app + ".app", nil
		}
	}
	return path, nil
}

// replaceable tells whether we may write where the app is. We can't if an
// administrator installed it, or if macOS runs a fresh download from a read-only
// copy, which it stops doing once the app is moved.
func replaceable() bool {
	path, err := place()
	if err != nil {
		return false
	}
	probe, err := os.MkdirTemp(filepath.Dir(path), ".sept-*")
	if err != nil {
		return false
	}
	return os.Remove(probe) == nil
}

// sweep removes the previous version. Windows can't do that while it is running,
// and the updater leaves it behind.
func sweep() {
	if runtime.GOOS != "windows" {
		return
	}
	path, err := place()
	if err != nil {
		return
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(path)+".old.") {
			os.Remove(filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
}
