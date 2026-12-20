// A program without windows that updates itself, see TestUpdatingItself.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"github.com/piheta/sept/internal/update"
)

var version string

type host struct{ quit chan struct{} }

func (host) Emit(string, ...any) bool                              { return true }
func (host) OnEvent(string, func(any)) func()                      { return func() {} }
func (host) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (h host) Quit()                                               { close(h.quit) }

func main() {
	updater.HandleHelperMode()
	if err := run(); err != nil {
		say("failed", err.Error())
		os.Exit(1)
	}
}

// say leaves a file for the test to find.
func say(name, text string) {
	dir := os.Getenv("SEPT_TEST_OUT")
	os.WriteFile(filepath.Join(dir, name+".tmp"), []byte(text), 0o600)
	os.Rename(filepath.Join(dir, name+".tmp"), filepath.Join(dir, name))
}

func run() error {
	say("started-"+version, "")
	if version != "1.0.0" {
		return nil
	}
	h := host{make(chan struct{})}
	u := update.New(version, func(update.Status) {})
	if err := u.Start(updater.New(h)); err != nil {
		return err
	}
	if err := u.Check(); err != nil {
		return err
	}
	if s := u.Status(); s.Next != "1.1.0" || s.Fixed {
		return fmt.Errorf("unexpected: %+v", s)
	}
	if err := u.Download(); err != nil {
		return err
	}
	if err := u.Restart(); err != nil {
		return err
	}
	select {
	case <-h.quit:
	case <-time.After(10 * time.Second):
		return fmt.Errorf("wasn't asked to quit")
	}
	u.Close()
	return nil
}
