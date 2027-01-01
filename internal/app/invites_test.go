package app

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/store"
)

// An invite waits on the node for a week, also while whoever made it is away. Ending the earlier
// ones only ends those that the same device made for the same server.
func TestInviteLinks(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
	server, other := den(t, n, alice, bob), must(alice.CreateServer("Shed", n.addr))(t)
	first, second := alice.inviteTo(server), must(alice.Invite(server, false))(t)
	his, elsewhere := bob.inviteTo(server), alice.inviteTo(other)
	if want := len("sept://join/") + 26 + len("@") + len(n.addr); len(first) != want || !second.Others || second.Link == first {
		t.Errorf("the links are %s and %+v", first, second)
	}
	last := must(alice.Invite(server, true))(t)
	again := must(alice.Invite(server, false))(t)
	if last.Others || !again.Others {
		t.Errorf("the only one is %+v, and the one after it %+v", last, again)
	}
	alice.shutdown()

	joined := make(chan error)
	for _, a := range []*testApp{carol, dave} {
		go func() {
			_, err := a.JoinServer(last.Link)
			joined <- err
		}()
	}
	for range 2 {
		if err := <-joined; err != nil {
			t.Error(err)
		}
	}
	eventually(t, "both are in", func() bool { return carol.reaches(server, bob) && dave.reaches(server, bob) })

	erin := startApp(t, "Erin")
	for link, want := range map[string]error{first: invite.ErrEnded, second.Link: invite.ErrEnded, his: nil, elsewhere: nil,
		strings.TrimPrefix(his, "sept://"): invite.ErrInvalid, his[:len(his)-len(n.addr)-1]: invite.ErrInvalid} {
		if _, err := erin.openInvite(link); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", link, err, want)
		}
	}
	for _, days := range []time.Duration{6, 2} {
		n.stop()
		if _, err := bob.Invite(server, false); err == nil || !strings.Contains(err.Error(), "can't be reached") {
			t.Errorf("without the node: %v", err)
		}
		db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "boxes.db")))(t)
		must(db.Exec(`UPDATE boxes SET at = at - ?`, (days * 24 * time.Hour).Milliseconds()))(t)
		db.Close()
		n.start()
		if days == 6 {
			must(erin.openInvite(his))(t)
		}
	}
	eventually(t, "it ends after a week", func() bool { _, err := erin.openInvite(his); return errors.Is(err, invite.ErrEnded) })
}

// counted is another address of a node, which counts who comes.
func counted(t *testing.T, n *testNode) (addr string, came *atomic.Int32) {
	t.Helper()
	l := must(net.Listen("tcp", "127.0.0.1:0"))(t)
	t.Cleanup(func() { l.Close() })
	came = &atomic.Int32{}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			came.Add(1)
			go func() {
				defer in.Close()
				out, err := net.Dial("tcp", n.addr)
				if err != nil {
					return
				}
				defer out.Close()
				go func() { _, _ = io.Copy(out, in); out.Close() }()
				_, _ = io.Copy(in, out)
			}()
		}
	}()
	return l.Addr().String(), came
}

// flag is a picture that is green, with a red part on both sides.
func flag(t *testing.T) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 300, 200))
	draw.Draw(picture, picture.Rect, image.NewUniform(color.RGBA{200, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(picture, image.Rect(50, 0, 250, 200), image.NewUniform(color.RGBA{0, 200, 0, 255}), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// Bob sees what an invite in a chat leads to without joining, and his app asks the node once. What
// someone put in there in place of a name or a picture doesn't get far.
func TestInviteCards(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	shed := must(alice.CreateServer("Shed", n.addr))(t)
	plain := alice.inviteTo(shed)
	addr, came := counted(t, n)
	here := must(alice.CreateServer("Den", addr))(t)
	joinBy(t, alice, bob, here)
	if err := alice.SetServerPicture(shed, store.PartIcon, base64.StdEncoding.EncodeToString(flag(t)), ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both are connected", func() bool { return alice.state(here).Online && bob.state(here).Online })
	came.Store(0)
	at := func(link string) string { return strings.Replace(link, n.addr, addr, 1) }

	link := at(alice.inviteTo(shed))
	var all sync.WaitGroup
	for range 10 {
		all.Go(func() {
			if c, err := bob.ReadInvite(here, link, false); err != nil || c.ID != shed || c.Name != "Shed" || c.Node != n.addr || c.Problem != "" {
				t.Errorf("the card is %+v, %v", c, err)
			}
		})
	}
	all.Wait()
	data, _ := strings.CutPrefix(must(bob.ReadInvite(here, link, true))(t).Icon, "data:image/jpeg;base64,")
	icon := must(jpeg.Decode(bytes.NewReader(must(base64.StdEncoding.DecodeString(data))(t))))(t)
	if size := icon.Bounds().Size(); size != image.Pt(iconSide, iconSide) || len(data) > 8<<10 || came.Load() != 1 {
		t.Errorf("the picture is %v in %d bytes, and the node was asked %d times", size, len(data), came.Load())
	}
	for _, at := range []image.Point{{1, 1}, {iconSide / 2, iconSide / 2}, {iconSide - 2, iconSide - 2}} {
		if r, g, _, _ := icon.At(at.X, at.Y).RGBA(); r>>8 > 20 || g>>8 < 180 || g>>8 > 220 {
			t.Errorf("at %v it has %d of red and %d of green", at, r>>8, g>>8)
		}
	}
	if len(must(bob.GetState())(t).Servers) > 1 {
		t.Error("Bob is in the server")
	}
	if c := must(bob.ReadInvite(here, at(plain), false))(t); c.Name != "Shed" || c.Icon != "" {
		t.Errorf("without a picture, the card is %+v", c)
	}

	forged := must(alice.openInvite(alice.inviteTo(shed)))(t)
	for what, icon := range map[string][]byte{"heavy": append(jpegOf(t, 9, 9), make([]byte, store.MaxPicture)...), "large": jpegOf(t, 3000, 9), "no picture": []byte("<svg>")} {
		forged.Icon = icon
		if c, err := bob.ReadInvite(here, at(alice.pass(forged)), false); err != nil || c.Name != "Shed" || c.Icon != "" {
			t.Errorf("%s: %.200v, %v", what, c, err)
		}
	}
	forged.Name = strings.Repeat("x", store.MaxName+1)
	if c, err := bob.ReadInvite(here, at(alice.pass(forged)), false); !errors.Is(err, invite.ErrInvalid) || c.Name != "" {
		t.Errorf("with a long name: %+v, %v", c, err)
	}

	ended := must(alice.Invite(shed, false))(t).Link
	must(alice.Invite(shed, true))(t)
	if c := must(bob.ReadInvite(here, at(ended), false))(t); c.Problem != "ended" || c.Node != addr || c.Name != "" {
		t.Errorf("once it ended, the card is %+v", c)
	}

	// One that was read, and ends after that, says so once someone wanted to join.
	if _, err := bob.JoinServer(link); !errors.Is(err, invite.ErrEnded) {
		t.Errorf("joining with an invite that ended: %v", err)
	}
	if c := must(bob.ReadInvite(here, link, true))(t); c.Problem != "ended" {
		t.Errorf("after that, the card is %+v", c)
	}

	// It can't be reached for a moment. Only a click tries again soon.
	late := at(alice.inviteTo(shed))
	n.stop()
	if c := must(bob.ReadInvite(here, late, false))(t); c.Problem != "away" || c.Node != addr {
		t.Errorf("without the node, the card is %+v", c)
	}
	n.start()
	if c := must(bob.ReadInvite(here, late, false))(t); c.Problem != "away" {
		t.Errorf("right after that, it's %+v", c)
	}
	if c := must(bob.ReadInvite(here, late, true))(t); c.Name != "Shed" {
		t.Errorf("after a click, it's %+v", c)
	}
}

// After the owner removed someone, older invites lead nowhere, but the node still has them.
func TestInviteCardOfOldKey(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	here, shed := den(t, n, alice, bob), must(alice.CreateServer("Shed", n.addr))(t)
	joinBy(t, alice, carol, shed)
	link := alice.inviteTo(shed)
	alice.newKey(shed, carol)
	if c := must(bob.ReadInvite(here, link, false))(t); c.Name != "Shed" {
		t.Errorf("before he joins, the card is %+v", c)
	}
	must(bob.JoinServer(link))(t)
	eventually(t, "Bob hears that he needs a new one", func() bool { return bob.state(shed).Out != "" })
	if _, err := bob.JoinServer(link); !errors.Is(err, invite.ErrEnded) {
		t.Errorf("joining once more: %v", err)
	}
	if c := must(bob.ReadInvite(here, link, true))(t); c.Problem != "ended" || c.Name != "" {
		t.Errorf("after that, the card is %+v", c)
	}
}

// A node that takes connections and never says anything only holds up the invites that wait on it.
func TestInviteCardsOfSlowNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	here, there := den(t, n, alice, bob), must(alice.CreateServer("Far", n.addr))(t)
	joinBy(t, alice, bob, there)
	slow := must(net.Listen("tcp", "127.0.0.1:0"))(t)
	defer slow.Close()
	bob.locked(func() { bob.servers[there].link = bob.linkTo(slow.Addr().String()) })
	for i := range 2 * cardsAtOnce {
		link := linkPrefix + strings.Repeat(string(rune('A'+i)), 26) + "@" + slow.Addr().String()
		go func() { _, _ = bob.ReadInvite(there, link, false) }()
	}
	eventually(t, "it's asked", func() (all bool) {
		bob.locked(func() { all = len(bob.cards) == 2*cardsAtOnce })
		return all
	})
	began := time.Now()
	if c := must(bob.ReadInvite(here, alice.inviteTo(here), false))(t); c.Name != "Den" || time.Since(began) > 5*time.Second {
		t.Errorf("after %v, the card is %+v", time.Since(began), c)
	}
}

// By itself, an app asks for an invite only on the node of the server that it was written in, and by its
// own address of that. Anywhere else it takes a click, also on the official node and on one of its own.
func TestInviteToAnotherNode(t *testing.T) {
	n, other := startNode(t, "secret"), startNode(t, "")
	addr, came := counted(t, other)
	publicNodes = []string{addr}
	t.Cleanup(func() { publicNodes = nil }) // once the apps have stopped
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	here := must(alice.CreateServer("Den", "secret@"+n.addr))(t)
	joinBy(t, alice, bob, here)
	shed := must(alice.CreateServer("Shed", "secret@"+n.addr))(t)
	hut := must(carol.CreateServer("Hut", other.addr))(t)
	if err := bob.AddNode(addr); err != nil {
		t.Fatal(err)
	}
	came.Store(0)
	code, _, _ := strings.Cut(carol.inviteTo(hut), "@")

	for _, link := range []string{code, code + "@" + addr} {
		for _, server := range []string{here, hut, ""} {
			if c := must(bob.ReadInvite(server, link, false))(t); c != (InviteCard{Node: addr}) || came.Load() > 0 {
				t.Errorf("in %q, the card is %+v, and %d came", server, c, came.Load())
			}
		}
	}
	if c := must(bob.ReadInvite("", code, true))(t); c.ID != hut || c.Name != "Hut" || came.Load() != 1 {
		t.Errorf("after a click, the card is %+v, and %d came", c, came.Load())
	}
	if c := must(bob.ReadInvite(here, code, false))(t); c.Name != "Hut" || came.Load() != 1 {
		t.Errorf("when it's drawn again, the card is %+v, and %d came", c, came.Load())
	}

	// Only Bob knows the right token of the node that they are on.
	code, _, _ = strings.Cut(alice.inviteTo(shed), "@")
	for _, address := range []string{n.addr, "wrong@" + n.addr, "~" + strings.Repeat("A", 43) + "@" + n.addr} {
		if c := must(bob.ReadInvite("", code+"@"+address, false))(t); c != (InviteCard{Node: n.addr}) {
			t.Errorf("by %s in a profile, the card is %+v", address, c)
		}
		if c := must(bob.ReadInvite(here, code+"@"+address, false))(t); c.Name != "Shed" || c.Node != n.addr {
			t.Errorf("by %s, the card is %+v", address, c)
		}
	}
}
