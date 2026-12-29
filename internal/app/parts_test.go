package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/store"
)

func (a *testApp) setPicture(server, part string, still, gif []byte) error {
	id := ""
	if gif != nil {
		id = a.upload("", "wave.gif", "image/gif", gif)
	}
	return a.SetServerPicture(server, part, base64.StdEncoding.EncodeToString(still), id)
}

func (a *testApp) picture(id string) []byte {
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/pictures/"+id, nil))
	if w.Code != http.StatusOK {
		return nil
	}
	return w.Body.Bytes()
}

func (a *testApp) channelNames(server string) (out []string) {
	for _, c := range a.state(server).Channels {
		out = append(out, c.Name)
	}
	return out
}

func TestServerPictures(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	still, wave := jpegOf(t, 256, 256), gifOf(t, 120, 400_000)
	for part, of := range map[string]func(*testApp) string{
		store.PartIcon:       func(a *testApp) string { return a.state(server).Icon },
		store.PartBackground: func(a *testApp) string { return a.state(server).Background },
	} {
		if err := bob.setPicture(server, part, still, nil); err == nil {
			t.Errorf("Bob changed the %s of Alice's server", part)
		}
		if err := alice.setPicture(server, part, still, nil); err != nil {
			t.Fatal(err)
		}
		id := of(alice)
		eventually(t, "Bob sees the "+part, func() bool { return of(bob) == id && id != "" })
		if !bytes.Equal(bob.picture(id), still) {
			t.Errorf("Bob's %s differs", part)
		}

		// A GIF reaches Bob through the node.
		if err := alice.setPicture(server, part, still, wave); err != nil {
			t.Fatal(err)
		}
		id = of(alice)
		_, gif, moves := strings.Cut(id, ".")
		if !moves {
			t.Fatalf("%s %q has no GIF", part, id)
		}
		eventually(t, "Bob sees the GIF", func() bool {
			_, err := bob.FetchGIF(gif)
			return of(bob) == id && err == nil
		})
		w := httptest.NewRecorder()
		bob.ServeHTTP(w, httptest.NewRequest(http.MethodGet, must(bob.FetchGIF(gif))(t), nil))
		if !bytes.Equal(w.Body.Bytes(), wave) {
			t.Error("Bob's GIF differs")
		}

		// Removing it leaves nothing behind.
		if err := alice.setPicture(server, part, nil, nil); err != nil {
			t.Fatal(err)
		}
		eventually(t, "Bob sees no "+part, func() bool { return of(bob) == "" && len(bob.gifs()) == 0 })
		if of(alice) != "" || len(alice.gifs()) != 0 {
			t.Errorf("Alice still has %q, %v", of(alice), alice.gifs())
		}
		if err := alice.setPicture(server, part, still, []byte("not a GIF")); err == nil {
			t.Error("text was accepted as a GIF")
		}
	}
	if err := alice.setPicture(server, store.PartOrder, still, nil); err == nil {
		t.Error("a picture was accepted as the order of the channels")
	}
}

// What a server's page shows reaches everyone, also whoever joins later.
func TestServerPage(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.say(server, "the key is under the pot")
	eventually(t, "the message arrives", func() bool { return len(bob.texts(server)) == 1 })
	key := must(bob.Messages(server, bob.general(server), "", 1))(t)[0].ID
	tomorrow := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	if err := errors.Join(
		alice.EditServer(server, "Den", " soup on Sundays\n"),
		bob.Pin(server, key, true),
		alice.SavePlan(server, Plan{Name: "Game night", Start: tomorrow}),
	); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob hears of the plan", func() bool {
		return bob.notified(func(n NotifyEvent) bool { return n.Channel == "" && n.Name == "Alice" && n.Text == "Game night" })
	})
	plan := bob.state(server).Plans[0]
	if !slices.Equal(plan.Going, []string{alice.me().Key}) {
		t.Errorf("%v are coming", plan.Going)
	}
	if err := bob.SavePlan(server, plan); err == nil {
		t.Error("Bob changed Alice's plan")
	}
	if err := bob.Remove(server, plan.ID); err == nil {
		t.Error("Bob took Alice's plan back")
	}
	if err := bob.EditServer(server, "Den", "Bob's"); err == nil {
		t.Error("Bob changed what Alice's server says")
	}
	if err := errors.Join(
		bob.React(server, plan.ID, store.Going, true),
		alice.SavePlan(server, Plan{ID: plan.ID, Name: "Board games", Start: tomorrow}),
	); err != nil {
		t.Fatal(err)
	}
	like := func(a *testApp, plans, pinned int) bool {
		s := a.state(server)
		if len(s.Plans) != plans || len(s.Pinned) != pinned || s.About != "soup on Sundays" || s.Since == 0 || s.Since != alice.state(server).Since {
			return false
		}
		return (plans == 0 || (s.Plans[0].Name == "Board games" && s.Plans[0].Key == alice.me().Key &&
			slices.Equal(s.Plans[0].Going, []string{alice.me().Key, bob.me().Key}))) &&
			(pinned == 0 || s.Pinned[0].Text == "the key is under the pot")
	}
	eventually(t, "both see the same page", func() bool { return like(alice, 1, 1) && like(bob, 1, 1) })
	joinBy(t, bob, carol, server)
	eventually(t, "Carol sees it too", func() bool { return like(carol, 1, 1) })

	if err := errors.Join(alice.Remove(server, plan.ID), alice.Pin(server, key, false)); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*testApp{alice, bob, carol} {
		eventually(t, "the page is empty again", func() bool { return like(a, 0, 0) })
	}
	if err := bob.Pin(server, "nothing", true); err == nil {
		t.Error("Bob pinned a message that isn't there")
	}
}

func TestArrangeChannels(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	must(alice.SaveChannel(server, "", "music", "text", nil))(t)
	joinBy(t, alice, bob, server)
	var ids []string
	for _, c := range alice.state(server).Channels {
		ids = append([]string{c.ID}, ids...)
	}
	if err := bob.ArrangeChannels(server, ids); err == nil {
		t.Error("Bob arranged Alice's channels")
	}
	if err := alice.ArrangeChannels(server, append(ids, "gone")); err != nil {
		t.Fatal(err)
	}
	want := []string{"music", "Lounge", "general"}
	if got := alice.channelNames(server); !slices.Equal(got, want) {
		t.Errorf("Alice has %v", got)
	}
	eventually(t, "Bob sees the order", func() bool { return slices.Equal(bob.channelNames(server), want) })

	// A channel made since comes last.
	must(alice.SaveChannel(server, "", "art", "text", nil))(t)
	want = append(want, "art")
	eventually(t, "Bob sees the new channel last", func() bool { return slices.Equal(bob.channelNames(server), want) })
	if err := alice.ArrangeChannels(server, []string{"gone"}); err == nil {
		t.Error("an order of unknown channels was accepted")
	}
}
