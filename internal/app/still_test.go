package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"testing"

	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
)

func picture(t *testing.T, width int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, width, 180)), nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A member who asks sees what a screen looks like, without being in the call.
func TestStillOfAScreen(t *testing.T) {
	n := callNode(t)
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	den := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, den)
	eventually(t, "both are on the node", func() bool { return alice.state(den).Online && bob.state(den).Online })
	channels := alice.state(den).Channels
	lounge := channels[slices.IndexFunc(channels, func(c Channel) bool { return c.Kind == "voice" })].ID
	small := picture(t, 320)
	show := func(screen string, data []byte, at int64) error {
		return alice.CallStill(screen, base64.StdEncoding.EncodeToString(data), at)
	}
	asked := func(screen string, match func(StillEvent) bool) func() bool {
		return func() bool {
			if err := bob.LookAt(den, screen); err != nil {
				t.Fatal(err)
			}
			return bob.saw(func(event any) bool {
				e, ok := event.(StillEvent)
				return ok && match(e)
			})
		}
	}

	if show("one", small, 1) == nil {
		t.Error("she showed a screen without a call")
	}
	must(alice.CallJoin(den, lounge))(t)
	for _, id := range []string{"one", "two"} {
		if err := alice.CallPublish(id, proto.KindScreen); err != nil {
			t.Fatal(err)
		}
	}
	if show("one", make([]byte, stillSize+1), 9) == nil {
		t.Error("a picture of any size went out")
	}
	if err := errors.Join(show("one", small, 3), show("two", small, 5)); err != nil {
		t.Fatal(err)
	}
	for screen, at := range map[string]int64{"one": 3, "two": 5} {
		eventually(t, "Bob sees "+screen, asked(screen, func(e StillEvent) bool {
			return e.Server == den && e.Screen == screen && e.At == at && bytes.HasPrefix(e.Picture, small)
		}))
	}
	if alice.saw(func(event any) bool { _, ok := event.(StillEvent); return ok }) {
		t.Error("she heard of it")
	}
}

// The node can't tell how much is on a screen, nor pass the picture off as that of another one. And what
// someone's changed app sends can't harm the others.
func TestSealedStill(t *testing.T) {
	keys := func() *server { return &server{keys: must(invite.Derive(invite.NewSecret(), "owner"))(t)} }
	s, full := keys(), picture(t, 320)
	sealed := sealStill(s, "one", full, 7)
	if other := sealStill(s, "one", picture(t, 1), 7); len(other) != len(sealed) || len(sealed) > proto.MaxStill {
		t.Errorf("the pictures have %d and %d bytes", len(other), len(sealed))
	}
	if bytes.Contains(sealed, full[:32]) {
		t.Error("the node can read it")
	}
	if got, at, err := openStill(s, proto.Still{ID: "one", Data: sealed}); err != nil || at != 7 || !bytes.HasPrefix(got, full) {
		t.Errorf("a member can't open it: %v", err)
	}
	for what, bad := range map[string]struct {
		by   *server
		id   string
		data []byte
	}{
		"another screen":    {s, "two", sealed},
		"another key":       {keys(), "one", sealed},
		"what is no JPEG":   {s, "one", sealStill(s, "one", []byte("text"), 7)},
		"a huge picture":    {s, "one", sealStill(s, "one", picture(t, maxStillSide+1), 7)},
		"something shorter": {s, "one", s.keys.Seal([]byte("one"))},
	} {
		if _, _, err := openStill(bad.by, proto.Still{ID: bad.id, Data: bad.data}); err == nil {
			t.Errorf("it opened %s", what)
		}
	}
}
