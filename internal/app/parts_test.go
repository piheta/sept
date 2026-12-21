package app

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func (a *testApp) setIcon(server string, still, gif []byte) error {
	id := ""
	if gif != nil {
		id = a.upload("", "icon.gif", "image/gif", gif)
	}
	return a.SetServerIcon(server, base64.StdEncoding.EncodeToString(still), id)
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

func TestServerIcon(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	still := jpegOf(t, 256, 256)
	if err := bob.setIcon(server, still, nil); err == nil {
		t.Error("Bob changed the icon of Alice's server")
	}
	if err := alice.setIcon(server, still, nil); err != nil {
		t.Fatal(err)
	}
	icon := alice.state(server).Icon
	eventually(t, "Bob sees the icon", func() bool { return bob.state(server).Icon == icon && icon != "" })
	if !bytes.Equal(bob.picture(icon), still) {
		t.Error("Bob's picture differs")
	}

	// A GIF reaches Bob through the node.
	wave := gifOf(t, 120, 400_000)
	if err := alice.setIcon(server, still, wave); err != nil {
		t.Fatal(err)
	}
	icon = alice.state(server).Icon
	_, gif, moves := strings.Cut(icon, ".")
	if !moves {
		t.Fatalf("icon %q has no GIF", icon)
	}
	eventually(t, "Bob sees the GIF", func() bool {
		_, err := bob.FetchGIF(gif)
		return bob.state(server).Icon == icon && err == nil
	})
	url := must(bob.FetchGIF(gif))(t)
	w := httptest.NewRecorder()
	bob.ServeHTTP(w, httptest.NewRequest(http.MethodGet, url, nil))
	if !bytes.Equal(w.Body.Bytes(), wave) {
		t.Error("Bob's GIF differs")
	}

	// Removing it leaves nothing behind.
	if err := alice.setIcon(server, nil, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob sees no icon", func() bool { return bob.state(server).Icon == "" && len(bob.gifs()) == 0 })
	if alice.state(server).Icon != "" || len(alice.gifs()) != 0 {
		t.Errorf("Alice still has %q, %v", alice.state(server).Icon, alice.gifs())
	}
	if err := alice.setIcon(server, still, []byte("not a GIF")); err == nil {
		t.Error("text was accepted as a GIF")
	}
}

func TestArrangeChannels(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	must(alice.SaveChannel(server, "", "music", "text"))(t)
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
	must(alice.SaveChannel(server, "", "art", "text"))(t)
	want = append(want, "art")
	eventually(t, "Bob sees the new channel last", func() bool { return slices.Equal(bob.channelNames(server), want) })
	if err := alice.ArrangeChannels(server, []string{"gone"}); err == nil {
		t.Error("an order of unknown channels was accepted")
	}
}
