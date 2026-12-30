package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// github is one without a network, so that time in a test can be made up.
type github struct {
	t   *testing.T
	key ed25519.PrivateKey

	mu      sync.Mutex
	latest  string // the manifest is about this version
	offline bool
	cut     int            // a download ends after this many bytes, if set
	hangs   bool           // instead of ending
	damages bool           // a byte of each download
	slow    bool           // a byte every second
	served  map[string]int // bytes of each path
	asked   int            // for the latest

	quiet bool // nobody would notice a restart
	idle  int  // how often it wanted to
	quits int
	runs  func(version string) (string, error) // what opening a version leads to
}

// contents is the program of a version. It isn't a real one, see alone.
func contents(version string) []byte { return bytes.Repeat([]byte(version+"\n"), 100) }

func (g *github) set(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f()
}

func (g *github) count(n *int) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return *n
}

// files returns how often a version was downloaded.
func (g *github) files(version string) float64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return float64(g.served["/download/v"+version+"/sept"]) / float64(len(contents(version)))
}

type body func([]byte) (int, error)

func (b body) Read(p []byte) (int, error) { return b(p) }

func (g *github) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.offline {
		return nil, io.ErrUnexpectedEOF
	}
	path := strings.TrimPrefix(r.URL.String(), home)
	answer := func(status int, data []byte) (*http.Response, error) {
		g.served[path] += len(data)
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(data)), Request: r}, nil
	}
	if path == "/latest/download/"+ManifestName {
		g.asked++
		if g.latest == "" {
			return answer(http.StatusNotFound, nil)
		}
		data, err := Sign(Manifest{Version: g.latest, Files: map[string]File{
			runtime.GOOS + "/" + runtime.GOARCH: fileOf("sept", contents(g.latest)),
		}}, g.key)
		if err != nil {
			g.t.Error(err)
		}
		return answer(http.StatusOK, data)
	}
	data := contents(strings.Split(path, "/")[2][1:])
	status := http.StatusOK
	if from, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
		at, err := strconv.Atoi(strings.TrimSuffix(from, "-"))
		if err != nil {
			g.t.Error(err)
		}
		data, status = data[at:], http.StatusPartialContent
	}
	if g.damages {
		data[0]++
	}
	if g.slow {
		res, err := answer(status, data)
		rest := res.Body
		res.Body = io.NopCloser(body(func(p []byte) (int, error) {
			time.Sleep(time.Second)
			return rest.Read(p[:1])
		}))
		return res, err
	}
	if g.cut == 0 || g.cut >= len(data) {
		return answer(status, data)
	}
	res, err := answer(status, data[:g.cut])
	rest, hangs := res.Body, g.hangs
	res.Body = io.NopCloser(body(func(p []byte) (int, error) {
		n, err := rest.Read(p)
		if err != io.EOF {
			return n, err
		}
		if hangs {
			<-r.Context().Done()
			return 0, r.Context().Err()
		}
		return 0, io.ErrUnexpectedEOF
	}))
	return res, err
}

type looking struct {
	*Updates
	*github
	folder string // of the app
}

// look starts a Sept of version 1.0.0 that only has a folder and made-up time.
func look(t *testing.T, latest string) *looking {
	l := &looking{github: &github{t: t, key: testKey(t), latest: latest, served: map[string]int{}}, folder: t.TempDir()}
	l.Updates = New("v1.0.0", t.TempDir(), func(event string, _ any) {
		if event == EventIdle {
			l.set(func() { l.idle++ })
		}
	})
	l.source.client = &http.Client{Transport: l.github}
	l.place.app, l.place.inside = filepath.Join(l.folder, "sept"), ""
	write(t, l.place.app, "1.0.0")
	l.place.self, _ = identify(l.place.app)
	l.Idle = func() (quiet bool) {
		l.set(func() { quiet = l.quiet })
		return quiet
	}
	l.Reopen = func() []string { return nil }
	l.Works = func() {}
	l.Quit = func() { l.set(func() { l.quits++ }) }
	l.runs = func(version string) (string, error) { return version, nil }
	before := runs
	runs = func(_ context.Context, program string, _ []byte) (got string, err error) {
		version, _, _ := strings.Cut(read(program), "\n")
		l.set(func() { got, err = l.runs(version) })
		return got, err
	}
	t.Cleanup(func() { runs = before })
	return l
}

// after lets time pass, and compares what is left then.
func (l *looking) after(d time.Duration, stage Stage, next, waits string) {
	l.t.Helper()
	time.Sleep(d)
	synctest.Wait()
	got := l.now()
	if got.Stage != stage || got.Next != next || l.waiting() != waits {
		l.t.Errorf("after %v: %+v with %q waiting", d, got, l.waiting())
	}
}

func (l *looking) now() Status {
	l.Updates.mu.Lock()
	defer l.Updates.mu.Unlock()
	return l.status
}

// lies returns the names of the files that updates keep.
func (l *looking) lies() string {
	entries, _ := os.ReadDir(l.place.dir)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	next, _ := os.ReadDir(l.folder)
	return fmt.Sprint(names, len(next))
}

func TestLooking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.0.0")
		l.Start()
		defer l.Close()
		l.after(9*time.Second, StageNone, "", "")
		if l.count(&l.asked) != 0 {
			t.Error("looked while Sept was still opening")
		}
		l.after(2*time.Second, StageNone, "", "")
		l.set(func() { l.latest = "1.1.0" })
		l.after(59*time.Minute, StageNone, "", "")
		l.after(2*time.Minute, StageReady, "1.1.0", "1.1.0")
		l.after(3*time.Hour, StageReady, "1.1.0", "1.1.0")
		if asked, files := l.count(&l.asked), l.files("1.1.0"); asked != 5 || files != 1 {
			t.Errorf("asked %d times, and downloaded it %v times", asked, files)
		}

		// One that takes the place of the one that waits.
		l.set(func() { l.latest = "1.2.0" })
		l.after(time.Hour, StageReady, "1.2.0", "1.2.0")
		if got := l.lies(); got != "[waiting waiting.json] 1" {
			t.Error("keeps ", got)
		}

		// And one that was taken back.
		l.set(func() { l.latest = "1.0.0" })
		l.after(time.Hour, StageNone, "", "")
		if got := l.lies(); got != "[] 1" {
			t.Error("keeps ", got)
		}
	})
}

func TestBadConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.1.0")
		l.offline = true
		l.Start()
		defer l.Close()
		l.after(11*time.Second, StageNone, "", "")

		// It tries again soon, and goes on where it was.
		l.set(func() { l.offline, l.cut = false, 400 })
		l.after(5*time.Minute, StageNone, "", "")
		l.set(func() { l.cut = 0 })
		l.after(5*time.Minute, StageReady, "1.1.0", "1.1.0")
		if got := l.files("1.1.0"); got != 1 {
			t.Errorf("downloaded it %v times", got)
		}

		// A line that goes dead, and a newer release before it is back. The older one still
		// waits, but the button only offers the newest.
		l.set(func() { l.latest, l.cut, l.hangs = "1.2.0", 100, true })
		l.after(time.Hour, StageDownloading, "1.2.0", "1.1.0")
		l.set(func() { l.latest, l.cut = "1.3.0", 0 })
		l.after(10*time.Minute, StageReady, "1.3.0", "1.3.0")
		if got := l.lies(); got != "[waiting waiting.json] 1" {
			t.Error("keeps ", got)
		}
		l.set(func() { l.offline = true })
		if err := l.Check(); err == nil || strings.Contains(err.Error(), "github") {
			t.Errorf("says: %v", err)
		}
		l.after(0, StageReady, "1.3.0", "1.3.0")
	})
}

// A download that isn't what was signed never waits, and doesn't start over all the time.
func TestDamagedDownload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.1.0")
		l.damages = true
		l.Start()
		defer l.Close()
		l.after(30*time.Minute, StageNone, "", "")
		if got := l.files("1.1.0"); got != 1 {
			t.Errorf("downloaded it %v times", got)
		}
		l.set(func() { l.damages = false })
		l.after(time.Hour, StageReady, "1.1.0", "1.1.0")
	})
}

func TestWhatIsLeftOut(t *testing.T) {
	for latest, wants := range map[string]string{
		"": "", "0.9.0": "", "1.0.0": "", "1.1.0-rc.1": "", "1.0.1": "1.0.1", "1.10.0": "1.10.0",
	} {
		synctest.Test(t, func(t *testing.T) {
			l := look(t, latest)
			if err := l.Check(); err != nil || l.waiting() != wants {
				t.Errorf("%q: %q, %v", latest, l.waiting(), err)
			}
			l.status.Current = "1.1.0-rc.0" // who runs a prerelease gets others
			if l.Check(); latest == "1.1.0-rc.1" && l.waiting() != latest {
				t.Errorf("%q isn't for prereleases", latest)
			}
			l.status.Current = "" // not a release
			if l.waiting() != "" {
				t.Errorf("%q replaces a build that isn't a release", latest)
			}
		})
	}
}

func TestVersionThatFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.6.6")
		l.runs = func(string) (string, error) { return "", errors.New("made-up trouble") }
		l.Start()
		defer l.Close()
		l.after(5*time.Hour, StageNone, "", "")
		if l.now().Failed != "" || l.files("1.6.6") != 1 {
			// That it couldn't be opened says nothing about it. The file is kept for that.
			t.Errorf("%+v after %v files", l.now(), l.files("1.6.6"))
		}
		l.set(func() { l.runs = func(string) (string, error) { return "1.6.5", nil } })
		l.after(5*time.Hour, StageNone, "", "")
		if l.now().Failed != "1.6.6" || l.files("1.6.6") != 1 {
			t.Errorf("%+v after %v files", l.now(), l.files("1.6.6"))
		}
		if l.Refused(); l.now().Failed != "1.6.6" || l.files("1.6.6") != 1 {
			t.Errorf("a node that refuses us makes it try again: %+v after %v files", l.now(), l.files("1.6.6"))
		}
		if err := l.Check(); err == nil || l.files("1.6.6") != 2 {
			t.Errorf("a click doesn't try again: %v", err)
		}
		l.set(func() {
			l.latest, l.runs = "1.7.0", func(version string) (string, error) { return version, nil }
		})
		l.after(time.Hour, StageReady, "1.7.0", "1.7.0")
	})
}

func TestQuietMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.1.0")
		l.Start()
		defer l.Close()
		l.after(time.Hour, StageReady, "1.1.0", "1.1.0")
		if l.count(&l.idle) != 0 {
			t.Error("wants to restart while someone is there")
		}
		l.set(func() { l.quiet = true })
		l.after(3*time.Minute, StageReady, "1.1.0", "1.1.0")
		if l.count(&l.idle) != 3 {
			t.Errorf("asked the page %d times", l.count(&l.idle))
		}

		// A file that someone changed never gets into place, and is downloaded again.
		write(t, l.place.file(waitingFile), "something else")
		if err := l.Restart(); err != errDamaged || l.count(&l.quits) != 0 || read(l.place.app) != "1.0.0" {
			t.Errorf("%v, quit %d times, and it is %q", err, l.count(&l.quits), read(l.place.app))
		}
		l.after(time.Minute, StageReady, "1.1.0", "1.1.0")
		if l.files("1.1.0") != 2 || l.count(&l.idle) != 4 {
			t.Errorf("downloaded it %v times, and asked the page %d times", l.files("1.1.0"), l.count(&l.idle))
		}

		// While it can't be unpacked, only a click tries that again.
		if runtime.GOOS != "windows" {
			os.Chmod(l.place.file(waitingFile), 0)
			if err := l.Restart(); err == nil || strings.Contains(err.Error(), "/") {
				t.Error(err)
			}
			l.after(10*time.Minute, StageReady, "1.1.0", "1.1.0")
			if l.count(&l.idle) != 4 {
				t.Error("still wants to restart")
			}
			os.Chmod(l.place.file(waitingFile), 0o600)
		}
		if err := l.Restart(); err != nil {
			t.Error(err)
		}
		l.Restart() // two clicks
		synctest.Wait()
		if l.count(&l.quits) != 1 {
			t.Errorf("quit %d times", l.count(&l.quits))
		}
	})
}

func TestPageThatNeverComesUp(t *testing.T) {
	for _, shown := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			l := look(t, "1.0.0")
			previous := filepath.Join(l.folder, aside+"1")
			write(t, stored(previous), "0.9.0")
			l.place.remember(func(n *notes) { *n = notes{Trial: "1.0.0", Previous: previous} })
			l.Begin()
			if shown && !l.Shown().Updated {
				t.Error("the page can't say that this version is new")
			}
			l.Start()
			l.after(3*time.Minute, StageNone, "", "")
			l.Close()
			quits := l.count(&l.quits)
			if n := l.place.notes(); shown && (quits != 0 || n != notes{} || l.lies() != "[notes.json] 1") {
				t.Errorf("it works, but: quit %d times, %+v, %s", quits, n, l.lies())
			}
			if shown {
				return
			}
			l.restarting = false // the test isn't a program that could be opened again
			l.Finish()
			if quits != 1 || read(l.place.app) != "0.9.0" || l.place.notes() != (notes{Failed: "1.0.0"}) {
				t.Errorf("quit %d times, then %q with %+v", quits, read(l.place.app), l.place.notes())
			}
		})
	}
}

// A Mac asks about Documents and Downloads when an app looks into them, and nobody should
// have to answer that before the window comes up.
func TestStartLeavesTheFolderAlone(t *testing.T) {
	l := look(t, "1.0.0")
	stray, previous := filepath.Join(l.folder, aside+"1"), filepath.Join(l.folder, aside+"2")
	for _, dir := range []string{stray, previous} {
		write(t, stored(dir), "0.9.0")
		os.Chtimes(dir, time.Time{}, time.Now().Add(-2*time.Hour))
	}
	names := func() string {
		entries, _ := os.ReadDir(l.folder)
		return fmt.Sprint(entries)
	}
	before := names()
	if l.Begin(); names() != before {
		t.Errorf("a start left %s of %s", names(), before)
	}
	// An update tidies up, but keeps the way back.
	l.place.remember(func(n *notes) { *n = notes{Trial: "1.0.0", Previous: previous} })
	l.set(func() { l.latest = "1.1.0" })
	if err := l.Check(); err != nil || read(stored(previous)) == "" || read(stored(stray)) != "" {
		t.Errorf("%v, left %s", err, names())
	}
}

// Sept was killed after the new version took its place, and before the file that waited was
// gone. The new one doesn't work, and must not come back again and again.
func TestFailedVersionStillWaits(t *testing.T) {
	l := look(t, "1.1.0")
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
	file, manifest := read(l.place.file(waitingFile)), read(l.place.file(waitingJSON))
	l.Finish()
	write(t, l.place.file(waitingFile), file)
	write(t, l.place.file(waitingJSON), manifest)
	if err := l.place.undo(); err != nil || read(l.place.app) != "1.0.0" {
		t.Fatalf("%v, and it is %q", err, read(l.place.app))
	}
	if got := l.waiting(); got != "" {
		t.Errorf("%s failed, and would be installed again", got)
	}
	if l.Begin(); read(l.place.app) != "1.0.0" || read(l.place.file(waitingFile)) != "" {
		t.Errorf("starts as %q, and keeps the file", read(l.place.app))
	}
	if l.Shown().Updated {
		t.Error("says that the old version is new")
	}
}

func TestGoingBack(t *testing.T) {
	previous := func(l *looking, version string) string {
		dir := filepath.Join(l.folder, aside+"1")
		write(t, stored(dir), version)
		l.place.remember(func(n *notes) { *n = notes{Trial: "1.1.0", Previous: dir, Run: started} })
		return dir
	}
	t.Run("without an app", func(t *testing.T) { // a virus scanner took it
		l := look(t, "")
		previous(l, "0.9.0")
		os.Remove(l.place.app)
		if err := l.place.undo(); err != nil || read(l.place.app) != "0.9.0" {
			t.Errorf("%v, and it is %q", err, read(l.place.app))
		}
	})
	t.Run("killed on the way", func(t *testing.T) { // Windows only, see tradeInSteps
		l := look(t, "")
		dir := previous(l, "0.9.0")
		os.Rename(stored(dir), stored(dir)+next)
		if err := l.place.undo(); err != nil || read(l.place.app) != "0.9.0" {
			t.Errorf("%v, and it is %q", err, read(l.place.app))
		}
	})
	t.Run("killed right after", func(t *testing.T) { // the notes don't know yet
		l := look(t, "")
		dir := previous(l, "1.1.0")
		if l.Begin(); read(l.place.app) != "1.0.0" || read(stored(dir)) != "" || l.place.notes().Trial != "" {
			t.Errorf("it is %q, with %+v", read(l.place.app), l.place.notes())
		}
	})
}

// Windows doesn't move a file that a virus scanner looks through. Sept may be killed while
// it waits for that, so the app stays where it is until then.
func TestVirusScanner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir, began := t.TempDir(), time.Now()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		write(t, a, "old")
		write(t, b, "new")
		scanning := func() bool { return time.Since(began) < 3*time.Second }
		patient, move = true, func(from, to string) error {
			switch {
			case from == b && scanning():
				return errors.New("used by another process")
			case from == a && scanning():
				t.Error("the app is moved away while the new one can't be moved")
			}
			return os.Rename(from, to)
		}
		defer func() { patient, move = runtime.GOOS == "windows", os.Rename }()
		if err := tradeInSteps(a, b); err != nil || read(a) != "new" || read(b) != "old" {
			t.Errorf("%v, %q and %q", err, read(a), read(b))
		}
		began = time.Now().Add(time.Hour) // for longer than we wait
		if err := tradeInSteps(a, b); err == nil || read(a) != "new" || read(b) != "old" {
			t.Errorf("%v, %q and %q", err, read(a), read(b))
		}
	})
}

// Sept may be killed after any of the renames. The version before has to be in one of the two
// places then, where undo looks for it.
func TestKilledWhileTrading(t *testing.T) {
	defer func() { patient, move = runtime.GOOS == "windows", os.Rename }()
	patient = false
	for n := range 4 {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		write(t, a, "old")
		write(t, b, "new")
		left := n
		move = func(from, to string) error {
			if left--; left < 0 {
				return errors.New("killed")
			}
			return os.Rename(from, to)
		}
		tradeInSteps(a, b)
		if read(a) != "old" && read(b) != "old" {
			t.Errorf("after %d renames, a is %q and b is %q, so there is no way back", n, read(a), read(b))
		}
	}
}

// Sept ended early twice, and may get help. But people don't wait for it forever.
func TestRescueOnASlowLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := look(t, "1.1.0")
		defer l.Close()
		l.slow = true
		for range 2 {
			l.Begin()
		}
		if l.count(&l.asked) != 0 {
			t.Error("looked for help while nothing was wrong")
		}
		began := time.Now()
		l.Begin()
		if took := time.Since(began); took != 2*time.Minute {
			t.Errorf("the third start took %v", took)
		}
		// The download goes on meanwhile, and once is enough.
		l.after(10*time.Minute, StageReady, "1.1.0", "1.1.0")
		if got := l.files("1.1.0"); got != 1 {
			t.Errorf("downloaded it %v times", got)
		}
	})
}

func TestFolderWithoutAccess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folders can't be made read-only there")
	}
	l := look(t, "1.1.0")
	os.Chmod(l.folder, 0o500)
	defer os.Chmod(l.folder, 0o700)
	if err := l.Check(); err != nil || !l.status.Fixed || l.status.Next != "1.1.0" || l.files("1.1.0") != 0 {
		t.Errorf("%v, %+v, %v files", err, l.status, l.files("1.1.0"))
	}
}
