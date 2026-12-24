package update

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/app"
)

// The whole of Sept, hidden in the tray, restarts by itself into a newer one. The other tests
// use a program without a window, a page and a tray, and those hold on to files.
func TestSeptItself(t *testing.T) {
	if os.Getenv("SEPT_ITSELF") == "" {
		t.Skip("builds the app, which needs its page, and ends every sept.exe")
	}
	key := testKey(t)
	files := http.NewServeMux()
	server := httptest.NewServer(files)
	defer server.Close()

	source, err := filepath.Abs("../../main.go")
	if err != nil {
		t.Fatal(err)
	}
	const wait, short = "alone = 10 * time.Minute", "alone = 5 * time.Second"
	if strings.Count(read(source), wait) != 1 {
		t.Fatalf("main.go doesn't have %q", wait)
	}
	builds := t.TempDir()
	impatient := filepath.Join(builds, "main.go")
	write(t, impatient, strings.Replace(read(source), wait, short, 1))
	overlay, _ := json.Marshal(map[string]any{"Replace": map[string]string{source: impatient}})
	write(t, filepath.Join(builds, "overlay.json"), string(overlay))
	built := map[string]string{}
	for _, version := range []string{"1.0.0", "1.1.0"} {
		path := filepath.Join(builds, version+".exe")
		cmd := exec.Command("go", "build", "-overlay", filepath.Join(builds, "overlay.json"), "-tags", "production", "-o", path,
			"-ldflags", "-H windowsgui -X main.version="+version+
				" -X github.com/piheta/sept/internal/update.home="+server.URL+
				" -X github.com/piheta/sept/internal/update.trusted="+trusted, "../..")
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, text)
		}
		built[version] = read(path)
	}
	manifest, err := Sign(Manifest{Version: "1.1.0", Files: map[string]File{"windows/amd64": fileOf("sept.exe", []byte(built["1.1.0"]))}}, key)
	if err != nil {
		t.Fatal(err)
	}
	files.HandleFunc("/latest/download/"+ManifestName, func(w http.ResponseWriter, _ *http.Request) { w.Write(manifest) })
	files.HandleFunc("/download/v1.1.0/sept.exe", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, built["1.1.0"]) })

	// Someone who has been here before, as the first steps of a new person aren't interrupted.
	data := t.TempDir()
	person, err := app.New(data, func(string, any) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := person.SetName("Test"); err != nil {
		t.Fatal(err)
	}
	if err := person.Close(); err != nil {
		t.Fatal(err)
	}

	place := place{app: filepath.Join(t.TempDir(), "sept.exe"), dir: filepath.Join(data, "update")}
	write(t, place.app, built["1.0.0"])
	said, err := os.Create(filepath.Join(builds, "said"))
	if err != nil {
		t.Fatal(err)
	}
	defer said.Close()
	sept := exec.Command(place.app, Background)
	sept.Env = append(os.Environ(), "SEPT_DATA="+data)
	sept.Stdout, sept.Stderr = said, said
	if err := sept.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		exec.Command("taskkill", "/F", "/T", "/IM", "sept.exe").Run()
		sept.Wait()
		time.Sleep(2 * time.Second) // its files are free a moment later
	}()

	began := time.Now()
	for ; ; time.Sleep(time.Second) {
		notes := place.notes()
		if notes.Failed == "" && notes.Trial == "" && read(place.app) == built["1.1.0"] {
			break // the page of the new one was up for a while
		}
		if notes.Failed != "" || time.Since(began) > 4*time.Minute {
			t.Fatalf("no newer Sept after %v, but %+v\n%s", time.Since(began), notes, read(said.Name()))
		}
	}
	t.Logf("restarted into the new version after %v", time.Since(began).Round(time.Second))
	if lock, err := place.alone(0); err == nil {
		lock.Close()
		t.Error("the new version doesn't run")
	}
	windows, err := exec.Command("powershell", "-NoProfile", "-Command", "(Get-Process sept).MainWindowHandle").Output()
	if got := strings.Fields(string(windows)); err != nil || fmt.Sprint(got) != "[0]" {
		t.Errorf("a window came up, or more than one Sept runs: %v, %v", got, err)
	}
}
