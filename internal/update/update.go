// Package update keeps the app up to date by itself. It downloads the newest release from
// GitHub, and puts it in place of the app when that quits, or when nobody is using it.
// Nobody ever waits for an update: every release is complete, so there is one step to it at
// most.
package update

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/semver"
)

// Background is the argument that opens Sept without its window. The system passes it when
// it starts Sept at login, except on a Mac.
const Background = "-background"

const (
	// Event carries a Status whenever it changes.
	Event = "update"
	// EventIdle asks the page to restart into the update that waits, if nothing that
	// someone was writing would get lost.
	EventIdle = "idle"
)

const (
	firstCheck = 10 * time.Second
	checkEvery = time.Hour
	retryAfter = 5 * time.Minute // when a check failed
	// proven is how long a new version has to run before the one before it goes, and
	// patience how long its page may take to come up.
	proven   = 10 * time.Second
	patience = 2 * time.Minute
)

type Stage string

const (
	StageNone        Stage = ""
	StageChecking    Stage = "checking"
	StageDownloading Stage = "downloading"
	StageReady       Stage = "ready" // waits until the app quits
)

type Status struct {
	// Current is empty for builds that aren't releases. Those don't update.
	Current string `json:"current"`
	// Next is the newer version, if there is one.
	Next  string `json:"next"`
	Stage Stage  `json:"stage"`
	// Fixed means that the app can't replace itself, because of where it is.
	Fixed bool `json:"fixed"`
	// Failed is a version that didn't work here, which is left out.
	Failed string `json:"failed"`
	// Updated means that this version started for the first time after an update.
	Updated bool `json:"updated"`
}

type Updates struct {
	// Idle tells whether nobody would notice if the app restarted.
	Idle func() bool
	// Reopen returns the arguments that open the app the way it is now.
	Reopen func() []string
	// Quit closes the app, which has to call Close and Finish then.
	Quit func()
	// Works is called once this version has shown that it works. The one before doesn't
	// come back by itself after that.
	Works func()

	emit   func(event string, data any)
	source source
	place  place
	data   *os.File // locked, see Alone

	ctx     context.Context
	stop    context.CancelFunc
	running sync.WaitGroup
	looking sync.Mutex // while we look for a release and get it

	mu         sync.Mutex
	status     Status
	began      time.Time
	trial      bool // this version is new, and has to show that it works
	shown      bool // the page is up
	restarting bool // open the app again
	stuck      bool // Restart couldn't. Only a click tries again
	// What Restart got ready for Finish.
	unpacked, version string
}

// New takes the version of this build, where the app keeps its data, and what to tell
// about changes.
func New(version, data string, emit func(event string, data any)) *Updates {
	u := &Updates{emit: emit, source: newSource(), place: newPlace(data), began: time.Now()}
	u.status.Current = strings.TrimPrefix(version, "v")
	u.ctx, u.stop = context.WithCancel(context.Background())
	return u
}

// Start looks for updates from now on.
//
//wails:ignore
func (u *Updates) Start() {
	if u.status.Current != "" {
		u.running.Go(u.run)
	}
}

func (u *Updates) run() {
	// Without the monotonic clock, which stands still while the computer sleeps. After
	// that we want to look soon.
	last, wait := time.Now().Round(0), firstCheck
	for beat := firstCheck; ; beat = time.Minute {
		select {
		case <-u.ctx.Done():
			return
		case <-time.After(beat):
		}
		if now := time.Now().Round(0); now.Sub(last) >= wait || now.Before(last) {
			last, wait = now, checkEvery
			if err := u.check(); offline(err) {
				wait = retryAfter
			}
		}
		u.mu.Lock()
		blank := u.trial && !u.shown && time.Since(u.began) > patience
		waits := u.status.Stage == StageReady && !u.restarting && !u.stuck
		if blank && !u.restarting {
			slog.Error("the page doesn't come up after an update")
			u.restart()
		}
		u.mu.Unlock()
		if waits && u.Idle() {
			u.emit(EventIdle, nil)
		}
	}
}

// Close stops looking for updates.
//
//wails:ignore
func (u *Updates) Close() {
	u.stop()
	u.running.Wait()
	u.looking.Lock() // someone may have asked for a check
	defer u.looking.Unlock()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.shown {
		u.works()
	}
}

// Shown is called by the page once everything it needs is there. Until then, a version
// that is new here hasn't shown that it works.
func (u *Updates) Shown() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.shown {
		u.shown = true
		time.AfterFunc(proven, func() {
			u.mu.Lock()
			defer u.mu.Unlock()
			u.works()
		})
	}
	return u.status
}

// works is for once this start has gone well, which ends the trial of this version. Expects
// u.mu.
func (u *Updates) works() {
	if u.trial {
		u.trial = false
		u.place.settle()
	}
	u.Works()
	os.Remove(u.place.file(startsFile))
}

func (u *Updates) change(f func(s *Status)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	before := u.status
	if f(&u.status); u.status != before {
		u.emit(Event, u.status)
	}
}

// Refused looks for a newer release because a node turned this one away for its age. Not
// for one that didn't work here, or each start would try that again.
//
//wails:ignore
func (u *Updates) Refused() { _ = u.check() }

// Check looks for a newer release at once and gets it, also one that didn't work here
// before.
func (u *Updates) Check() error {
	u.change(func(s *Status) {
		if s.Failed != "" {
			s.Failed = ""
			u.place.remember(func(n *notes) { n.Failed = "" })
		}
	})
	return inWords(u.check())
}

func (u *Updates) check() error {
	u.looking.Lock()
	defer u.looking.Unlock()
	if u.status.Current == "" || u.ctx.Err() != nil {
		return nil
	}
	u.change(func(s *Status) {
		if s.Stage == StageNone {
			s.Stage = StageChecking
		}
	})
	err := u.fetch()
	if err != nil {
		slog.Info("look for updates", "error", err)
	}
	waiting := u.waiting()
	u.change(func(s *Status) {
		s.Stage = StageNone
		if s.Fixed {
			return
		}
		if s.Next = waiting; waiting != "" {
			s.Stage = StageReady
		}
	})
	return err
}

// fetch leaves the newest release waiting, if it is newer than this one.
func (u *Updates) fetch() error {
	ctx, cancel := context.WithTimeout(u.ctx, checkEvery) // there may be a newer one by then
	defer cancel()
	data, err := u.source.latest(ctx)
	if err != nil || data == nil {
		return err
	}
	m, err := Open(data, Trusted())
	if err != nil {
		return err
	}
	f, ok := u.suits(m)
	if !ok {
		u.place.drop() // a version that was taken back shouldn't get any further
	}
	ok = ok && m.Version != u.place.notes().Failed
	fixed := ok && !u.place.writable()
	u.change(func(s *Status) {
		if s.Fixed = fixed; fixed {
			s.Next = m.Version
		}
	})
	if !ok || fixed || u.place.holds(f) {
		return nil
	}
	u.change(func(s *Status) { s.Stage, s.Next = StageDownloading, m.Version })
	part, err := u.place.part(m.Version)
	if err != nil {
		return err
	}
	if err := u.source.download(ctx, m.Version, f, part); err != nil {
		var file *fs.PathError
		if errors.As(err, &file) {
			os.Remove(part) // the disk is full, and needs the space for other things
		}
		return err
	}
	if err := u.place.try(ctx, part, m.Version, f, data); err != nil {
		u.change(func(s *Status) { s.Failed = u.place.notes().Failed })
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.stuck = false
	return u.place.keep(part, data)
}

// suits returns our file of a release that is newer than this one.
func (u *Updates) suits(m Manifest) (File, bool) {
	current := "v" + u.status.Current
	// GitHub never lists a prerelease as the latest, but whoever can change releases could
	// put one there. A stable version only updates to another.
	unasked := semver.Prerelease("v"+m.Version) != "" && semver.Prerelease(current) == ""
	f, ok := m.Files[runtime.GOOS+"/"+runtime.GOARCH]
	return f, ok && !unasked && u.status.Current != "" && semver.Compare("v"+m.Version, current) > 0
}

// waiting returns the version that waits, if it can still replace this one. One that failed
// may have been left there, if Sept was killed in the moment it was installed.
func (u *Updates) waiting() string {
	if m, err := u.place.waiting(); err == nil {
		if _, ok := u.suits(m); ok && m.Version != u.place.notes().Failed {
			return m.Version
		}
	}
	return ""
}

// unpack gets the update that waits ready to take our place, after checking it again.
func (u *Updates) unpack() (dir, version string, err error) {
	m, err := u.place.waiting()
	if err != nil {
		return "", "", err
	}
	f, ok := u.suits(m)
	if !ok {
		return "", "", errDamaged
	}
	dir, err = u.place.unpack(u.place.file(waitingFile), f)
	if errors.Is(err, errDamaged) {
		u.place.drop()
	}
	return dir, m.Version, err
}

// Restart closes the app, and opens it again as the new version.
func (u *Updates) Restart() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.status.Stage != StageReady || u.restarting {
		return nil
	}
	// What can go wrong happens before the app closes.
	dir, version, err := u.unpack()
	if err != nil {
		slog.Error("restart into the update", "error", err)
		u.stuck = true
		go u.check() // gets it again if it was damaged
		return inWords(err)
	}
	u.unpacked, u.version = dir, version
	u.restart()
	return nil
}

// Again does the same without a new version.
//
//wails:ignore
func (u *Updates) Again() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.restart()
}

// restart closes the app, for Finish to open it again. Expects u.mu.
func (u *Updates) restart() {
	u.restarting = true
	go u.Quit() // it waits for run
}

// Alone keeps every other Sept away from the data until this one ends, and has to come before
// anything else that uses it. One that is quitting may still write there, so this waits for it.
// If that one installed an update, this goes on as the new version.
//
//wails:ignore
func (u *Updates) Alone() (err error) {
	if u.data, err = u.place.alone(time.Minute); err != nil {
		return err
	}
	if now, err := identify(u.place.app + u.place.inside); err == nil && !os.SameFile(now, u.place.self) {
		u.place.become()
	}
	return nil
}

// Begin settles what the last run left behind, and has to come before the app opens its
// data. After an update that didn't start it brings back the version before. An update that
// waits because Sept ended without quitting takes its place now. It returns in the version
// to go on with.
//
//wails:ignore
func (u *Updates) Begin() {
	if u.status.Current == "" {
		return
	}
	n := u.place.notes()
	switch {
	case n.Trial == "":
	case n.Trial == u.status.Current && n.Run != started:
		u.trial, u.status.Updated = true, true
		u.place.remember(func(n *notes) { n.Run = started })
		return
	case n.Trial == u.status.Current && u.place.undo() == nil:
		slog.Error("went back from a version that didn't start", "version", n.Trial)
		u.place.become()
	default: // something else took its place, or there is nothing to go back to
		u.place.settle()
	}
	if semver.Compare("v"+n.Failed, "v"+u.status.Current) > 0 {
		u.status.Failed = n.Failed
	}
	u.place.clean()
	if u.waiting() == "" {
		u.place.drop()
	} else if u.install() {
		u.place.become()
	}
	if u.place.starts() > 2 {
		u.Rescue()
	}
}

// Rescue is for a Sept that can't open its data, or that ended early at the last starts. It
// doesn't live long enough to look for a version that can do better, so it does that here.
// It returns if there is none, or none in time. The next start goes on with the download.
//
//wails:ignore
func (u *Updates) Rescue() {
	if u.trial {
		if u.place.undo() == nil {
			u.place.become()
		}
		return
	}
	checked := make(chan struct{})
	go func() {
		defer close(checked)
		u.check()
	}()
	select {
	case <-checked:
	case <-time.After(patience):
		return
	}
	if u.waiting() != "" && u.install() {
		u.place.become()
	}
}

// install puts the update that waits in place of this app.
func (u *Updates) install() bool {
	dir, version, err := u.unpacked, u.version, error(nil)
	if dir == "" {
		dir, version, err = u.unpack()
	}
	if err == nil {
		err = u.place.install(dir, version)
	}
	if err != nil {
		slog.Error("install the update", "error", err)
	}
	return err == nil
}

// Finish installs what waits, and opens the app again if it is restarting. The app has
// closed by then, and nothing comes after this.
//
//wails:ignore
func (u *Updates) Finish() {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.trial && time.Since(u.began) > proven: // its page never came up
		if err := u.place.undo(); err != nil {
			slog.Error("go back to the version before", "error", err)
		}
	case u.trial: // too early to tell
		u.place.remember(func(n *notes) { n.Run = closed })
	case u.waiting() != "":
		u.install()
	}
	os.Remove(u.place.file(startsFile)) // it didn't crash
	if u.restarting {
		if err := u.place.reopen(u.Reopen()); err != nil {
			slog.Error("open the app again", "error", err)
		}
	}
}
