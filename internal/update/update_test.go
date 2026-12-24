package update

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestTradingPlaces(t *testing.T) {
	for name, trade := range map[string]func(a, b string) error{"at once": trade, "in steps": tradeInSteps} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		write(t, a, "old")
		write(t, b, "new")
		if err := trade(a, b); err != nil || read(a) != "new" || read(b) != "old" {
			t.Errorf("%s: %v, %q and %q", name, err, read(a), read(b))
		}
		if err := trade(a, filepath.Join(dir, "missing")); err == nil || read(a) != "new" {
			t.Errorf("%s, without the other: %v, %q", name, err, read(a))
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 2 {
			t.Errorf("%s: left %v", name, entries)
		}
	}
}

func TestBrokenArchive(t *testing.T) {
	folder, file := t.TempDir(), filepath.Join(t.TempDir(), "file")
	p := place{app: filepath.Join(folder, "sept"), dir: t.TempDir()}
	write(t, p.app, "old")
	for _, name := range []string{"sept.zip", "sept.tar.gz"} {
		write(t, file, "not an archive")
		if _, err := p.unpack(file, fileOf(name, []byte("not an archive"))); err == nil {
			t.Error("unpacked ", name)
		}
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Error("left ", entries)
	}
}

func TestErrorsInWords(t *testing.T) {
	deep := &fs.PathError{Op: "Copy", Path: "/home/me", Err: &fs.PathError{Op: "write", Path: "/home/me", Err: errors.New("no space left on device")}}
	if got := inWords(deep).Error(); got != "no space left on device" {
		t.Error(got)
	}
	if inWords(nil) != nil {
		t.Error("makes an error of nothing")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o700)); err != nil {
		t.Fatal(err)
	}
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// TestWholeUpdates builds a program in several versions, and lets it update itself in all
// the ways that Sept does. On a Mac it is an app that macOS has put in quarantine rules.
func TestWholeUpdates(t *testing.T) {
	key := testKey(t)
	system := runtime.GOOS + "/" + runtime.GOARCH
	name, mac := "sept", runtime.GOOS == "darwin"
	switch runtime.GOOS {
	case "windows":
		name = "sept.exe"
	case "darwin":
		name = "sept.zip"
	}
	files := http.NewServeMux()
	var latest atomic.Pointer[[]byte]
	files.HandleFunc("/latest/download/"+ManifestName, func(w http.ResponseWriter, _ *http.Request) { w.Write(*latest.Load()) })
	server := httptest.NewServer(files)
	defer server.Close()

	builds := t.TempDir()
	manifests := map[string][]byte{}
	for _, b := range []struct{ version, says, crashes, trusts, needs string }{
		{"1.0.0", "1.0.0", "", trusted, "13.0.0"},
		{"1.1.0", "1.1.0", "", trusted, "13.0.0"},
		{"1.2.0", "1.2.0", "", trusted, "13.0.0"},
		{"1.3.0", "1.3.0", "yes", trusted, "13.0.0"},        // when it is opened
		{"1.4.0", "1.1.0", "", trusted, "13.0.0"},           // packed the wrong file, and would update forever
		{"1.5.0", "1.5.0", "", trusted[1:] + "=", "13.0.0"}, // would take no update after it
		{"1.6.0", "1.6.0", "", trusted, "99.0"},             // for a later macOS, which only the system checks
		{"1.7.0", "1.7.0", "taken", trusted, "13.0.0"},      // a virus scanner takes it once it runs
	} {
		dir := filepath.Join(builds, b.version)
		path := filepath.Join(dir, name)
		if mac {
			path = filepath.Join(dir, "Test.app", "Contents", "MacOS", "sept")
		}
		cmd := exec.Command("go", "build", "-o", path, "-ldflags",
			"-X main.version="+b.says+" -X main.crashes="+b.crashes+
				" -X github.com/piheta/sept/internal/update.home="+server.URL+
				" -X github.com/piheta/sept/internal/update.trusted="+b.trusts, "./testdata/app")
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, text)
		}
		if mac {
			app := filepath.Join(dir, "Test.app")
			write(t, filepath.Join(app, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>
				<key>CFBundleExecutable</key><string>sept</string><key>CFBundleIdentifier</key><string>test.sept.update</string>
				<key>CFBundlePackageType</key><string>APPL</string><key>LSBackgroundOnly</key><true/>
				<key>LSMinimumSystemVersion</key><string>`+b.needs+`</string>
				<key>LSFileQuarantineEnabled</key><true/></dict></plist>`)
			if text, err := exec.Command("codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, text)
			}
		}
		packed := []byte(read(path))
		if mac {
			packed = zipped(t, dir)
		}
		files.HandleFunc("/download/v"+b.version+"/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(packed))
		})
		manifests[b.version], _ = Sign(Manifest{Version: b.version, Files: map[string]File{system: fileOf(name, packed)}}, key)
	}

	// Each step tells the program to do something, or opens it, and waits for what it says.
	type step struct{ do, says string }
	open := func(version string) step { return step{"open", version + " started"} }
	check := func(version string) step { return step{"check " + version, `1.0.0 ready: "` + version + `"`} }
	refuse := func(version string) step {
		return step{"check " + version, `1.0.0 ready: "" version ` + version + " doesn't work here"}
	}
	quit := func(version string) step { return step{"quit", version + " closed"} }
	for _, test := range []struct {
		name  string
		steps []step
		ends  string // the version in place, with nothing else next to it
	}{
		{"quit", []step{open("1.0.0"), check("1.1.0"), quit("1.0.0"), open("1.1.0"), quit("1.1.0")}, "1.1.0"},
		{"ended without quitting", []step{open("1.0.0"), check("1.1.0"), {"crash", ""}, open("1.1.0"), quit("1.1.0")}, "1.1.0"},
		{"restart", []step{open("1.0.0"), check("1.1.0"), {"restart", "1.1.0 started\n"}, quit("1.1.0")}, "1.1.0"},
		{"restart without a window", []step{{"open " + Background, "1.0.0 started " + Background}, check("1.1.0"),
			{"restart", "1.1.0 started " + Background}, quit("1.1.0")}, "1.1.0"},
		{"restart, and quit at once", []step{{"open blank", "1.0.0 started blank"}, check("1.1.0"), {"restart", "1.1.0 started blank"},
			quit("1.1.0"), {"wait", ""}, open("1.1.0"), quit("1.1.0")}, "1.1.0"},
		{"a newer one", []step{open("1.0.0"), check("1.1.0"), check("1.2.0"), {"restart", "1.2.0 started"}, quit("1.2.0")}, "1.2.0"},
		{"restart into one that crashes", []step{open("1.0.0"), check("1.3.0"), {"restart", "1.3.0 started"},
			{"", `1.0.0 failed: "1.3.0"`}, quit("1.0.0"), open("1.0.0"), quit("1.0.0")}, "1.0.0"},
		{"restart into one that is taken away", []step{open("1.0.0"), check("1.7.0"), {"restart", "1.7.0 started"},
			{"", `1.0.0 failed: "1.7.0"`}, quit("1.0.0")}, "1.0.0"},
		{"open one that crashes", []step{open("1.0.0"), check("1.3.0"), quit("1.0.0"), open("1.3.0"),
			{"open", `1.0.0 failed: "1.3.0"`}, check("1.1.0"), quit("1.0.0"), open("1.1.0"), quit("1.1.0")}, "1.1.0"},
		{"one that isn't what it says", []step{open("1.0.0"), refuse("1.4.0"), quit("1.0.0")}, "1.0.0"},
		{"one that couldn't be updated", []step{open("1.0.0"), refuse("1.5.0"), quit("1.0.0")}, "1.0.0"},
		{"one for a later macOS", []step{open("1.0.0"), refuse("1.6.0"), quit("1.0.0")}, "1.0.0"},
		{"opened while it restarts", []step{{"open late", "1.0.0 started late"}, check("1.1.0"), {"restart", "1.0.0 closed"},
			open("1.1.0"), {"", "1.1.0 is second"}, {"wait", ""}, quit("1.1.0")}, "1.1.0"},
		{"opened while it quits", []step{open("1.0.0"), check("1.1.0"), {"linger", "1.0.0 is closing"},
			{"open", "1.0.0 closed"}, {"", "1.1.0 started"}, quit("1.1.0")}, "1.1.0"},
		{"can't open its data", []step{{"break 1.0.0", ""}, {"release 1.1.0", ""}, {"open", "1.0.0 can't open its data"},
			{"", "1.1.0 started"}, quit("1.1.0")}, "1.1.0"},
		{"can't open its data after an update", []step{open("1.0.0"), check("1.1.0"), quit("1.0.0"), {"break 1.1.0", ""},
			{"open", "1.1.0 can't open its data"}, {"", `1.0.0 failed: "1.1.0"`}, quit("1.0.0")}, "1.0.0"},
		{"always ends early", []step{open("1.0.0"), {"crash", ""}, open("1.0.0"), {"crash", ""}, {"release 1.1.0", ""},
			open("1.1.0"), quit("1.1.0")}, "1.1.0"},
		{"another copy was faster", []step{open("1.0.0"), check("1.1.0"), {"replace", ""},
			{"restart", "1.2.0 started"}, quit("1.2.0")}, "1.2.0"},
		{"changed while it waits", []step{open("1.0.0"), check("1.1.0"), {"crash", ""}, {"change", ""}, open("1.0.0"), quit("1.0.0")}, "1.0.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if strings.Contains(test.name, "macOS") && !mac {
				t.Skip("others don't look at that")
			}
			install, data := t.TempDir(), t.TempDir()
			free, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			free.Close()
			if err := os.CopyFS(install, os.DirFS(filepath.Join(builds, "1.0.0"))); err != nil {
				t.Fatal(err)
			}
			app, program := filepath.Join(install, name), filepath.Join(install, name)
			if mac {
				app = filepath.Join(install, "Test.app")
				program = filepath.Join(app, "Contents", "MacOS", "sept")
			}
			os.Chmod(program, 0o755)
			said := filepath.Join(data, "said")
			seen := 0 // of what it says
			for i, step := range test.steps {
				do, more, _ := strings.Cut(step.do, " ")
				switch do {
				case "":
				case "wait": // until Watch has decided
					time.Sleep(3 * time.Second)
				case "break":
					write(t, filepath.Join(data, "broken"), more)
				case "release":
					manifest := manifests[more]
					latest.Store(&manifest)
				case "open":
					args := strings.Fields(more)
					start := exec.Command(program, args...)
					if mac {
						start = exec.Command("open", append([]string{"-n", "-g", app, "--args"}, args...)...)
					}
					start.Env = append(os.Environ(), "SEPT_DATA="+data, "SEPT_TEST_LOCK="+free.Addr().String())
					if err := start.Start(); err != nil {
						t.Fatal(err)
					}
					go start.Wait()
				case "replace":
					if err := errors.Join(rename(app, filepath.Join(data, "before")),
						os.CopyFS(install, os.DirFS(filepath.Join(builds, "1.2.0"))), os.Chmod(program, 0o755)); err != nil {
						t.Fatal(err)
					}
				case "change":
					write(t, filepath.Join(data, "update", waitingFile), read(filepath.Join(data, "update", waitingFile))+"!")
				case "check":
					manifest := manifests[more]
					latest.Store(&manifest)
					fallthrough
				default:
					write(t, filepath.Join(data, "do.new"), do) // the program looks all the time
					if err := rename(filepath.Join(data, "do.new"), filepath.Join(data, "do")); err != nil {
						t.Fatal(err)
					}
				}
				for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					if at := strings.Index(read(said)[seen:], step.says); at >= 0 {
						seen += at + len(step.says)
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("step %d: %q didn't lead to %q, but\n%s", i, step.do, step.says, read(said))
					}
				}
				if step.says == "" {
					time.Sleep(300 * time.Millisecond) // it ends without a word
				}
			}
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				entries, _ := os.ReadDir(install)
				if len(entries) == 1 || runtime.GOOS == "windows" { // which can't delete a program that runs
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("left behind: ", entries)
				}
			}
			ask := exec.Command(program, "-try")
			ask.Stdin = bytes.NewReader(manifests["1.0.0"])
			if out, err := ask.Output(); strings.TrimSpace(string(out)) != test.ends {
				t.Fatalf("ends with %q, %v", out, err)
			}
		})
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
