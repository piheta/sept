package desktop

import (
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowsStayOnTheScreen(t *testing.T) {
	// The second screen, to the left of the first, with a menu bar.
	area := application.Rect{X: -1440, Y: 25, Width: 1440, Height: 875}
	for _, c := range []struct {
		name       string
		x, y       int
		wantX      int
		wantY      int
		wantHeight int
		height     int
	}{
		{"with room", -1000, 100, -1000, 100, 600, 600},
		{"over the right edge", -100, 100, -480, 100, 600, 600},
		{"over the left edge", -1500, 100, -1440, 100, 600, 600},
		{"over the top", -1000, 0, -1000, 25, 600, 600},
		{"over the bottom", -1000, 800, -1000, 300, 600, 600},
		{"too high", -1000, 100, -1000, 25, 875, 2000},
	} {
		got := within(area, c.x, c.y, 480, c.height)
		if got.X != c.wantX || got.Y != c.wantY || got.Height != c.wantHeight || got.Width != 480 {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
}

// An update restarts Sept once its window was closed for a while, but not while a chat is open.
func TestClosedWaitsForChats(t *testing.T) {
	d := New(nil, func(string, any) {})
	if d.Closed() != 0 {
		t.Error("closed while the window is open")
	}
	d.setClosed(time.Now().Add(-time.Hour))
	if d.Closed() < time.Hour {
		t.Error("open while the window is closed")
	}
	place := Place{"lab", "general"}
	d.chats = append(d.chats, &chatWindow{place: place})
	if d.Closed() != 0 {
		t.Error("closed while a chat is open")
	}
	d.HoldChat(place, true)
	if !d.holds(place) || d.holds(Place{"lab", "dev"}) {
		t.Error("the wrong chat holds")
	}
	d.ChatInFront(Place{"lab", "dev"}, true)
	if d.Chats()[0].Front {
		t.Error("the wrong chat is in front")
	}
	d.ChatInFront(place, true)
	if !d.Chats()[0].Front {
		t.Error("nobody looks at the chat")
	}
	d.forget(place)
	// The clock of Windows may not have moved since, so it can be 0.
	if closed := d.Closed(); !d.isClosed() || len(d.Chats()) > 0 || closed > time.Minute {
		t.Errorf("closed for %v once the last chat is", closed)
	}
}
