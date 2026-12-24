package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	waitingFile = "waiting"      // the file of a release, as it was signed
	waitingJSON = "waiting.json" // its manifest, with the signature
	notesJSON   = "notes.json"
	startsFile  = "starts" // one byte for each start since the last one that went well
	lockFile    = "lock"   // next to the data, and locked while a Sept uses that
	unfinished  = ".part"
	// aside starts the names of folders next to the app, which hold the new version for a
	// moment, and the one before until the new one has shown that it works.
	aside = ".sept-"
)

// place is where the app is, and where an update waits to take its place.
type place struct {
	app    string      // what an update replaces: the program, or the whole app on a Mac
	inside string      // where the program is in there, on a Mac
	self   os.FileInfo // the program as it was when we started
	dir    string      // among the app's data
}

// notes is what the next start has to know.
type notes struct {
	// Trial is a version that took the place of the app, and hasn't shown yet that it
	// works. Previous is the folder with the one before.
	Trial    string `json:"trial"`
	Previous string `json:"previous"`
	Run      run    `json:"run"`
	// Failed is a version that didn't work here.
	Failed string `json:"failed"`
}

// run is how the first run of a version on trial went.
type run string

const (
	started run = "started" // and it ended without a word, if nothing runs now
	closed  run = "closed"  // someone quit it before it could show anything
)

func newPlace(data string) place {
	p := place{dir: filepath.Join(data, "update")}
	path, err := os.Executable()
	if err != nil {
		return p
	}
	p.app = path
	if app, _, ok := strings.Cut(path, ".app/Contents/MacOS/"); ok && runtime.GOOS == "darwin" {
		p.app = app + ".app"
		p.inside = strings.TrimPrefix(path, p.app)
	}
	p.self, _ = identify(path)
	return p
}

// identify tells a file from another one that takes its name later.
func identify(path string) (os.FileInfo, error) {
	f, err := os.Open(path) // or Windows would look at the name again when we compare
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func (p place) file(name string) string { return filepath.Join(p.dir, name) }

// alone waits until no other Sept uses the data, and keeps the others out until the file it
// returns is closed.
func (p place) alone(wait time.Duration) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(filepath.Dir(p.dir), lockFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	for until := time.Now().Add(wait); ; time.Sleep(50 * time.Millisecond) {
		if err = lock(f); err == nil {
			return f, nil
		}
		if time.Now().After(until) {
			return nil, errors.Join(errors.New("another Sept uses the data"), err, f.Close())
		}
	}
}

// stored is the app in a folder of ours. On a Mac it has no extension there, or the system
// would find it when it looks for Sept.
func stored(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "sept.exe")
	}
	return filepath.Join(dir, "sept")
}

// write replaces a file in one step.
func (p place) write(name string, data []byte) error {
	path := p.file(name)
	f, err := os.OpenFile(path+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return rename(path+".new", path)
}

func (p place) notes() (n notes) {
	if data, err := os.ReadFile(p.file(notesJSON)); err == nil {
		if err := json.Unmarshal(data, &n); err != nil {
			slog.Warn("read notes about updates", "error", err)
		}
	}
	return n
}

func (p place) remember(f func(n *notes)) error {
	n := p.notes()
	f(&n)
	data, _ := json.Marshal(n)
	err := errors.Join(os.MkdirAll(p.dir, 0o700), p.write(notesJSON, data))
	if err != nil {
		slog.Error("keep notes about updates", "error", err)
	}
	return err
}

// writable tells whether we can replace the app. We can't if an administrator installed
// it, or if macOS runs a fresh download from a read-only copy, which it stops doing once
// the app is moved.
func (p place) writable() bool {
	if p.app == "" || !ours(p.app) {
		return false
	}
	probe, err := os.MkdirTemp(filepath.Dir(p.app), aside+"*")
	return err == nil && os.Remove(probe) == nil
}

// part returns the file that a version is downloaded to, and removes those of others.
func (p place) part(version string) (string, error) {
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(p.dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), unfinished) && e.Name() != version+unfinished {
			os.Remove(p.file(e.Name()))
		}
	}
	return p.file(version + unfinished), err
}

// keep makes a downloaded file the one that waits. There is only ever one.
func (p place) keep(part string, manifest []byte) error {
	p.drop()
	if err := os.Rename(part, p.file(waitingFile)); err != nil {
		return err
	}
	return p.write(waitingJSON, manifest)
}

func (p place) drop() {
	os.Remove(p.file(waitingJSON))
	os.Remove(p.file(waitingFile))
}

func (p place) waiting() (Manifest, error) {
	data, err := os.ReadFile(p.file(waitingJSON))
	if err != nil {
		return Manifest{}, err
	}
	return Open(data, Trusted())
}

// holds tells whether this is the file that waits. What is in it gets checked by unpack.
func (p place) holds(f File) bool {
	m, err := p.waiting()
	if err != nil {
		return false
	}
	info, err := os.Stat(p.file(waitingFile))
	mine := m.Files[runtime.GOOS+"/"+runtime.GOARCH]
	return err == nil && info.Size() == f.Size && bytes.Equal(mine.SHA256, f.SHA256)
}

// unpack puts the app that is in a downloaded file next to this one, where they only have
// to trade places. It returns the folder, see stored.
func (p place) unpack(file string, f File) (_ string, err error) {
	now, err := os.Stat(p.app + p.inside)
	if err != nil {
		return "", errors.New("Sept was moved while it was open. Quit it and open it again")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	if hash := sha256.Sum256(data); !bytes.Equal(hash[:], f.SHA256) {
		return "", errDamaged
	}
	p.sweep()
	dir, err := os.MkdirTemp(filepath.Dir(p.app), aside+"*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	hide(dir)
	app, err := extract(data, f.Name, dir)
	if err != nil {
		return "", err
	}
	if err := os.Rename(app, stored(dir)); err != nil {
		return "", err
	}
	if err := os.Chmod(stored(dir)+p.inside, now.Mode().Perm()); err != nil {
		return "", err
	}
	// It has to be on the disk before it takes the place of the app, or a power cut could
	// leave an empty one there.
	return dir, filepath.WalkDir(stored(dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := trust(path); err != nil || d.IsDir() {
			return err
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		return errors.Join(f.Sync(), f.Close())
	})
}

// extract writes the app that is in a file of a release to dir, and returns its path.
func extract(data []byte, name, dir string) (string, error) {
	in := io.Reader(bytes.NewReader(data))
	switch {
	case strings.HasSuffix(name, ".zip"): // a Mac's, without links in it
		files, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", err
		}
		if err := os.CopyFS(dir, files); err != nil {
			return "", err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", err
		}
		if len(entries) != 1 || filepath.Ext(entries[0].Name()) != ".app" {
			return "", errors.New("the update has something else in it than the app")
		}
		return filepath.Join(dir, entries[0].Name()), nil
	case strings.HasSuffix(name, ".tar.gz"):
		unzipped, err := gzip.NewReader(in)
		if err != nil {
			return "", err
		}
		files := tar.NewReader(unzipped)
		if h, err := files.Next(); err != nil {
			return "", err
		} else if h.Typeflag != tar.TypeReg {
			return "", errors.New("the update has something else in it than the app")
		}
		in = files
	}
	path := stored(dir)
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, in)
	return path, errors.Join(err, out.Close())
}

// runs opens a program just to hear its version, see Try.
var runs = func(ctx context.Context, program string, manifest []byte) (version string, err error) {
	cmd := exec.CommandContext(ctx, program, "-try")
	cmd.Stdin = bytes.NewReader(manifest)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Try is the answer of a version that is asked whether it runs here. It has to trust the
// manifest it came with, or there would never be an update after it.
func Try(version string) {
	data, err := io.ReadAll(os.Stdin)
	if err == nil {
		_, err = Open(data, Trusted())
	}
	if err != nil {
		slog.Error("read our own release", "error", err)
		os.Exit(1)
	}
	fmt.Println(version)
}

// try finds out whether the version in a downloaded file runs here. One that doesn't, or
// that is another than it should be, would leave people without Sept or updating forever.
func (p place) try(ctx context.Context, file, version string, f File, manifest []byte) error {
	dir, err := p.unpack(file, f)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	got, err := runs(ctx, stored(dir)+p.inside, manifest)
	var ended *exec.ExitError
	if ctx.Err() != nil || (err != nil && !errors.As(err, &ended)) {
		return errors.Join(ctx.Err(), err) // that says nothing about the version
	}
	if err != nil || got != version || !opens(stored(dir)) {
		slog.Error("the update doesn't run", "version", version, "got", got, "error", err)
		os.Remove(file)
		p.remember(func(n *notes) { n.Failed = version })
		return errors.New("version " + version + " doesn't work here")
	}
	return nil
}

// install lets the version in dir and the app trade places.
func (p place) install(dir, version string) error {
	if now, err := identify(p.app + p.inside); err != nil || !os.SameFile(now, p.self) {
		// Another copy of Sept, or a person. It isn't up to us to replace that.
		return errors.Join(errors.New("something else took the place of the app"), err, os.RemoveAll(dir))
	}
	if err := p.remember(func(n *notes) { *n = notes{Trial: version, Previous: dir} }); err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	err := trade(p.app, stored(dir))
	if err != nil {
		p.remember(func(n *notes) { *n = notes{Failed: version} })
		os.RemoveAll(dir)
	}
	p.drop()
	return err
}

// undo brings back the version before.
func (p place) undo() error {
	n := p.notes()
	if n.Trial == "" {
		return errors.New("nothing to go back to")
	}
	previous := stored(n.Previous)
	os.Rename(previous+next, previous) // if we were killed while we did this
	err := trade(p.app, previous)
	if _, gone := os.Lstat(p.app); errors.Is(gone, fs.ErrNotExist) { // a virus scanner may have taken it
		err = rename(previous, p.app)
	}
	if err != nil {
		return err
	}
	p.remember(func(n *notes) { n.Trial, n.Run, n.Failed = "", "", n.Trial })
	p.clean()
	return nil
}

// settle ends a trial, and removes the version before.
func (p place) settle() {
	p.remember(func(n *notes) { n.Trial, n.Run = "", "" })
	p.clean()
}

// clean removes what the last update left next to the app. Windows can't do that while it
// runs, so the next start tries again. Nothing else may look into that folder at a start:
// if it is Documents or Downloads, a Mac would ask someone who waits for the window.
func (p place) clean() {
	if dir := p.notes().Previous; dir != "" && remove(dir) == nil {
		p.remember(func(n *notes) { n.Previous = "" })
	}
}

// starts counts this start and those before it that ended early.
func (p place) starts() int64 {
	os.MkdirAll(p.dir, 0o700)
	f, err := os.OpenFile(p.file(startsFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0
	}
	defer f.Close()
	f.WriteString(".")
	info, err := f.Stat()
	if err != nil {
		return 0
	}
	return info.Size()
}

// remove deletes a folder that is ours.
func remove(dir string) error {
	if !strings.HasPrefix(filepath.Base(dir), aside) {
		return nil
	}
	return os.RemoveAll(dir)
}

// sweep removes what other updates left there, such as one that was cut off. Up to 0.6.1
// the version before got another name on Windows.
func (p place) sweep() {
	dir, previous := filepath.Dir(p.app), p.notes().Previous
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), filepath.Base(p.app)+".old.") {
			os.Remove(path)
		}
		// Another copy may be unpacking right now.
		if info, err := e.Info(); err == nil && path != previous && time.Since(info.ModTime()) > time.Hour {
			remove(path)
		}
	}
}

// trade lets two files or folders trade places. In one step where the system can do that,
// so that there is an app at any time, whatever happens.
func trade(a, b string) error {
	if err := swap(a, b); !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return tradeInSteps(a, b)
}

// next is what tradeInSteps calls the app that comes, for a moment.
const next = ".next"

// tradeInSteps leaves a where it is until b can be moved, so that there is no app only for
// the moment between two renames. Whatever stops it, undo finds the version before in b.
func tradeInSteps(a, b string) error {
	if err := rename(b, b+next); err != nil {
		return err
	}
	if err := rename(a, b); err != nil {
		return errors.Join(err, rename(b+next, b))
	}
	if err := rename(b+next, a); err != nil {
		return errors.Join(err, rename(b, a), rename(b+next, b))
	}
	return nil
}

var (
	move    = os.Rename
	patient = runtime.GOOS == "windows"
)

// rename is patient, because Windows refuses while something looks through a new file.
func rename(from, to string) (err error) {
	for range 20 {
		if err = move(from, to); err == nil || !patient {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// reopen starts the app again once this process has ended. After an update the version
// before does that, as we know that it runs. See Watch.
func (p place) reopen(args []string) error {
	program := p.app + p.inside
	if n := p.notes(); n.Trial != "" {
		program = stored(n.Previous) + p.inside
	}
	in, out, err := os.Pipe()
	if err != nil {
		return err
	}
	defer in.Close()
	held = out
	return launch(program, append([]string{"-watch", p.app}, args...), in)
}

// held closes when this process ends, which is what Watch waits for.
var held *os.File

// Watch opens the app once the process that started us has ended. If that is a new version,
// it brings back the one before in case the new one ends without having shown that it works.
// Otherwise nobody would notice that Sept is gone, when it restarted by itself.
func Watch(data, app string, args []string) {
	io.Copy(io.Discard, os.Stdin)
	p := place{app: app, dir: filepath.Join(data, "update")}
	trial := func() bool { return p.notes().Trial != "" }
	watching := trial()
	cmd := opening(app, args, watching)
	if err := cmd.Start(); err != nil {
		slog.Error("open the app", "error", err)
	}
	if !watching {
		return
	}
	ended := make(chan struct{})
	go func() {
		cmd.Wait()
		close(ended)
	}()
	for trial() {
		select {
		case <-time.After(time.Second):
		case <-ended:
			// Ours ended at once if someone else opened Sept just before. Then theirs is the
			// one on trial, and has the data by now.
			time.Sleep(time.Second)
			data, err := p.alone(0)
			if err != nil || p.notes().Run == closed || p.undo() != nil {
				return
			}
			data.Close()
			opening(app, args, false).Start()
			return
		}
	}
	if runtime.GOOS == "darwin" {
		cmd.Process.Kill() // only the one that waits for the app to end, see opening
	}
}
