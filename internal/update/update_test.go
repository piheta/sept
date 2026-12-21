package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func fileOf(name string, data []byte) File {
	hash := sha256.Sum256(data)
	return File{Name: name, Size: int64(len(data)), SHA256: hash[:]}
}

func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	before := trusted
	trusted = base64.StdEncoding.EncodeToString(public)
	t.Cleanup(func() { trusted = before })
	return private
}

// publish serves a release the way GitHub does.
func publish(t *testing.T, version string, manifest []byte, files map[string][]byte) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/"+ManifestName, func(w http.ResponseWriter, _ *http.Request) { w.Write(manifest) })
	for name, data := range files {
		mux.HandleFunc("/download/v"+version+"/"+name, func(w http.ResponseWriter, _ *http.Request) { w.Write(data) })
	}
	server := httptest.NewServer(mux)
	before := home
	home = server.URL
	t.Cleanup(func() { server.Close(); home = before })
}

func TestTrustedKey(t *testing.T) {
	if len(Trusted()) != ed25519.PublicKeySize {
		t.Fatal("the app has no valid key to check updates with")
	}
}

func TestManifest(t *testing.T) {
	key := testKey(t)
	good := Manifest{Version: "1.2.0", Files: map[string]File{"linux/amd64": fileOf("sept.tar.gz", []byte("new"))}}
	data, err := Sign(good, key)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := Open(data, Trusted()); err != nil || m.Version != "1.2.0" || m.Files["linux/amd64"].Name != "sept.tar.gz" {
		t.Fatalf("got %+v, %v", m, err)
	}
	_, stranger, _ := ed25519.GenerateKey(nil)
	forged, _ := Sign(good, stranger)
	for name, data := range map[string][]byte{
		"signed by someone else": forged,
		"changed":                bytes.Replace(data, []byte(`"manifest":"e`), []byte(`"manifest":"f`), 1),
		"without a signature":    []byte(`{"manifest":"e30="}`),
		"empty":                  nil,
		"a web page":             []byte("<html>"),
	} {
		if _, err := Open(data, Trusted()); err == nil {
			t.Errorf("accepted one that is %s", name)
		}
	}
	for _, name := range []string{"", "../sept", "a/b"} {
		if _, err := Sign(Manifest{Version: "1.0.0", Files: map[string]File{"x": fileOf(name, []byte("x"))}}, key); err == nil {
			t.Errorf("signed a file called %q", name)
		}
	}
	if _, err := Sign(Manifest{Version: "latest"}, key); err == nil {
		t.Error("signed a version that can't be compared")
	}
}

func TestChecking(t *testing.T) {
	key := testKey(t)
	s := newSource(func(int) {})
	find := func(current string) (string, error) {
		r, err := s.Check(context.Background(), updater.CheckRequest{CurrentVersion: current, Platform: "linux", Arch: "amd64"})
		if r == nil {
			return "", err
		}
		return r.Version, err
	}
	data, _ := Sign(Manifest{Version: "1.10.0", Files: map[string]File{"linux/amd64": fileOf("sept", []byte("new"))}}, key)
	publish(t, "1.10.0", data, map[string][]byte{"sept": []byte("bad")})
	for current, want := range map[string]string{"1.9.0": "1.10.0", "1.10.0": "", "1.11.0": "", "1.10.0-rc.1": "1.10.0"} {
		if got, err := find(current); got != want || err != nil {
			t.Errorf("%s: got %q, %v", current, got, err)
		}
	}

	// A file of the right size, but not the one that was signed.
	u := New("1.9.0", func(Status) {})
	if err := u.Start(updater.New(nobody{})); err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	u.engine = updater.New(nobody{})
	u.engine.Init(updater.Config{CurrentVersion: "1.9.0", Platform: "linux", Arch: "amd64",
		Providers: []updater.Provider{newSource(u.progress)}, Window: updater.WindowNone})
	if err := u.Check(); err != nil {
		t.Fatal(err)
	}
	if err := u.Download(); err == nil {
		t.Error("took a file that nobody signed")
	}
	if s := u.Status(); s.Stage != StageNone || s.Next != "1.10.0" {
		t.Errorf("can't try again: %+v", s)
	}

	// A prerelease at the latest link is only for people who run one.
	data, _ = Sign(Manifest{Version: "1.11.0-rc.1", Files: map[string]File{"linux/amd64": fileOf("sept", []byte("rc"))}}, key)
	publish(t, "1.11.0-rc.1", data, nil)
	for current, want := range map[string]string{"1.10.0": "", "1.11.0-rc.0": "1.11.0-rc.1", "1.10.0-rc.1": "1.11.0-rc.1"} {
		if got, err := find(current); got != want || err != nil {
			t.Errorf("prerelease, %s: got %q, %v", current, got, err)
		}
	}

	publish(t, "", []byte("not found"), nil)
	home += "/nothing"
	if got, err := find("1.0.0"); got != "" || err != nil {
		t.Errorf("without a release: got %q, %v", got, err)
	}
	home = "http://127.0.0.1:1"
	if _, err := find("1.0.0"); err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("offline: %v", err)
	}
}

type nobody struct{}

func (nobody) Emit(string, ...any) bool                              { return true }
func (nobody) OnEvent(string, func(any)) func()                      { return func() {} }
func (nobody) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (nobody) Quit()                                                 {}

// TestUpdatingItself builds a program in two versions, and lets the old one become
// the new one. On a Mac it is an app that macOS has put in quarantine rules.
func TestUpdatingItself(t *testing.T) {
	key := testKey(t)
	install, out, builds := t.TempDir(), t.TempDir(), t.TempDir()
	mac := runtime.GOOS == "darwin"
	name := "sept"
	if runtime.GOOS == "windows" {
		name = "sept.exe"
	}
	build := func(version, path string) {
		cmd := exec.Command("go", "build", "-o", path, "-ldflags",
			"-X main.version="+version+" -X github.com/piheta/sept/internal/update.home="+home+
				" -X github.com/piheta/sept/internal/update.trusted="+trusted, "./testdata/app")
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, text)
		}
	}
	bundle := func(version, dir string) string {
		app := filepath.Join(dir, "Test.app")
		build(version, filepath.Join(app, "Contents", "MacOS", "sept"))
		plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
			<key>CFBundleExecutable</key><string>sept</string><key>CFBundleIdentifier</key><string>test.sept.update</string>
			<key>CFBundlePackageType</key><string>APPL</string><key>LSBackgroundOnly</key><true/>
			<key>LSFileQuarantineEnabled</key><true/></dict></plist>`
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o600); err != nil {
			t.Fatal(err)
		}
		if text, err := exec.Command("codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, text)
		}
		return app
	}

	// The address has to be known before the builds, and the files before the manifest.
	var mu sync.Mutex
	files := map[string][]byte{}
	var manifest []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/latest/download/"+ManifestName {
			w.Write(manifest)
		} else if data, ok := files[strings.TrimPrefix(r.URL.Path, "/download/v1.1.0/")]; ok {
			w.Write(data)
		} else {
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	before := home
	home = server.URL
	defer func() { home = before }()

	var start *exec.Cmd
	mu.Lock()
	if mac {
		app := bundle("1.0.0", install)
		files["sept.zip"] = zipped(t, filepath.Dir(bundle("1.1.0", builds)))
		manifest, _ = Sign(Manifest{Version: "1.1.0", Files: map[string]File{"darwin/" + runtime.GOARCH: fileOf("sept.zip", files["sept.zip"])}}, key)
		start = exec.Command("open", "-n", "-g", app)
	} else {
		build("1.0.0", filepath.Join(install, name))
		build("1.1.0", filepath.Join(builds, name))
		data, err := os.ReadFile(filepath.Join(builds, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = data
		manifest, _ = Sign(Manifest{Version: "1.1.0", Files: map[string]File{runtime.GOOS + "/" + runtime.GOARCH: fileOf(name, data)}}, key)
		start = exec.Command(filepath.Join(install, name))
	}
	mu.Unlock()
	start.Env = append(os.Environ(), "SEPT_TEST_OUT="+out)
	if text, err := start.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(50 * time.Millisecond) {
		if problem, err := os.ReadFile(filepath.Join(out, "failed")); err == nil {
			t.Fatal(string(problem))
		}
		if _, err := os.Stat(filepath.Join(out, "started-1.1.0")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			found, _ := os.ReadDir(out)
			t.Fatal("the new version didn't start, only: ", found)
		}
	}
	// What is left once the helper is done, apart from what Windows can't delete yet.
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var left []string
		entries, _ := os.ReadDir(install)
		for _, e := range entries {
			if !strings.Contains(e.Name(), ".exe.old.") {
				left = append(left, e.Name())
			}
		}
		if len(left) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("left behind: ", left)
		}
	}
}

func zipped(t *testing.T, dir string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		h.Name, h.Method = filepath.ToSlash(rel), zip.Deflate
		to, err := w.CreateHeader(h)
		if err != nil {
			return err
		}
		from, err := os.Open(path)
		if err != nil {
			return err
		}
		defer from.Close()
		_, err = io.Copy(to, from)
		return err
	})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
