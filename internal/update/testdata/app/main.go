// A program without windows that updates itself like Sept, see TestWholeUpdates.
package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/piheta/sept/internal/update"
)

var version, crashes string

var data = os.Getenv("SEPT_DATA")

// first is the lock of Wails, which a second start finds. It opens when the first one quits.
var first net.Listener

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-try" {
		update.Try(version)
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "-watch" {
		update.Watch(data, os.Args[2], os.Args[3:])
		return
	}
	u := update.New(version, data, func(string, any) {})
	if len(os.Args) == 2 && os.Args[1] == "late" { // lets another copy be first
		time.Sleep(time.Second)
	}
	var err error
	if first, err = net.Listen("tcp", os.Getenv("SEPT_TEST_LOCK")); err != nil {
		say("%s is second", version)
		return
	}
	if err := u.Alone(); err != nil {
		say("%s isn't alone: %v", version, err)
		return
	}
	u.Begin()
	if broken, _ := os.ReadFile(filepath.Join(data, "broken")); string(broken) == version {
		say("%s can't open its data", version)
		u.Rescue()
		os.Exit(1)
	}
	say("%s started%s", version, strings.Join(append([]string{""}, os.Args[1:]...), " "))
	if crashes != "" {
		if crashes == "taken" {
			app, _ := os.Executable()
			if bundle, _, ok := strings.Cut(app, ".app/Contents/MacOS/"); ok {
				app = bundle + ".app"
			}
			os.Rename(app, filepath.Join(data, "taken"))
		}
		os.Exit(3)
	}
	quit, slow := make(chan struct{}), false
	u.Quit = sync.OnceFunc(func() { close(quit) })
	u.Reopen = func() []string { return os.Args[1:] }
	u.Works = func() {}
	if len(os.Args) < 2 || os.Args[1] != "blank" { // as if its page wasn't up yet
		say("%s failed: %q", version, u.Shown().Failed)
	}
	go func() {
		for ; ; time.Sleep(20 * time.Millisecond) {
			do, err := os.ReadFile(filepath.Join(data, "do"))
			if err != nil || os.Remove(filepath.Join(data, "do")) != nil {
				continue
			}
			switch string(do) {
			case "check":
				err := u.Check()
				say("%s ready: %q %v", version, u.Shown().Next, err)
			case "restart":
				if err := u.Restart(); err != nil {
					say("%s restart: %v", version, err)
				}
			case "quit", "linger":
				slow = string(do) == "linger"
				u.Quit()
			case "crash":
				os.Exit(3)
			}
		}
	}()
	select {
	case <-quit:
	case <-time.After(2 * time.Minute): // the test is gone
		return
	}
	first.Close()
	if slow {
		say("%s is closing", version)
		time.Sleep(2 * time.Second)
	}
	u.Close()
	u.Finish()
	say("%s closed", version)
}

func say(format string, args ...any) {
	f, err := os.OpenFile(filepath.Join(data, "said"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintf(f, format+"\n", args...)
}
