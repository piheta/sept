package app

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/direct"
	"github.com/piheta/sept/internal/sfu"
	"github.com/piheta/sept/internal/store"
)

// goDirect turns on direct connections. Tests use a port of their own, as Sept may
// be running on this machine.
func (a *testApp) goDirect() {
	a.t.Helper()
	a.locked(func() { a.port = 0 })
	if err := a.SetDirect(true); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) isNear(server string, b *testApp) bool {
	for _, m := range a.state(server).Members {
		if m.Key == b.id.Key() {
			return m.Direct
		}
	}
	return false
}

// linkedTo tells whether there is a connection, also without a server in common.
func (a *testApp) linkedTo(b *testApp) (linked bool) {
	a.locked(func() {
		p := a.peers[b.id.Key()]
		linked = p != nil && p.link != nil
	})
	return linked
}

func meet(t *testing.T, server string, a, b *testApp) {
	t.Helper()
	eventually(t, "they connect directly", func() bool { return a.isNear(server, b) && b.isNear(server, a) })
}

// pending tells whether the last message still waits for someone to get it.
func (a *testApp) pending(server string) bool {
	a.t.Helper()
	messages, err := a.Messages(server, a.general(server), "", 1)
	if err != nil || len(messages) == 0 {
		a.t.Fatal("no message", err)
	}
	return messages[0].Pending
}

func (a *testApp) sendFile(server string, data []byte) {
	a.t.Helper()
	id, err := a.NewFile(server, "data.bin", "application/octet-stream", int64(len(data)), 0, 0)
	if err != nil {
		a.t.Fatal(err)
	}
	for n := range store.Pieces(int64(len(data))) {
		piece := data[n*store.PieceSize : min((n+1)*store.PieceSize, len(data))]
		if err := a.AddPiece(id, n, base64.StdEncoding.EncodeToString(piece)); err != nil {
			a.t.Fatal(err)
		}
	}
	if err := a.Send(server, a.general(server), "a file", "", []string{id}); err != nil {
		a.t.Fatal(err)
	}
}

// fetched returns the file in the last message that has one.
func (a *testApp) fetched(server string) []byte {
	a.t.Helper()
	messages, err := a.Messages(server, a.general(server), "", 100)
	messages = slices.DeleteFunc(messages, func(m Message) bool { return len(m.Files) == 0 })
	if err != nil || len(messages) == 0 {
		a.t.Fatal("no message with a file", err)
	}
	last := messages[len(messages)-1]
	if err := a.FetchFile(server, last.ID, 0); err != nil {
		a.t.Fatal(err)
	}
	data, err := os.ReadFile(a.files.path(server, last.Files[0].ID))
	if err != nil {
		a.t.Fatal(err)
	}
	return data
}

func TestDirectWithoutNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	if alice.isNear(server, carol) || carol.isNear(server, alice) {
		t.Fatal("connected to someone who doesn't want that")
	}

	n.stop()
	eventually(t, "the node is gone", func() bool {
		return !alice.state(server).NodeUp && !bob.state(server).NodeUp && !carol.state(server).Online
	})
	if s := alice.state(server); !s.Online {
		t.Error("Alice counts as offline")
	}
	alice.say(server, "still here?")
	eventually(t, "the message arrives without the node", func() bool { return slices.Equal(bob.texts(server), []string{"still here?"}) })
	eventually(t, "Alice knows that it arrived", func() bool { return !alice.pending(server) })
	eventually(t, "Bob is told", func() bool {
		return bob.saw(func(e any) bool { n, ok := e.(NotifyEvent); return ok && n.Text == "still here?" })
	})
	file := make([]byte, 2*store.PieceSize+500)
	rand.Read(file)
	alice.sendFile(server, file)
	eventually(t, "the message with the file arrives", func() bool { return len(bob.texts(server)) == 2 })
	if !bytes.Equal(bob.fetched(server), file) {
		t.Error("the file arrived differently")
	}
	if len(carol.texts(server)) != 0 {
		t.Error("Carol got something without any connection")
	}

	// Once it is back, the others get everything from it, also when nobody is there.
	n.start()
	eventually(t, "the node has everything", func() bool {
		unsent, _, err := alice.store.Unsent(server, 10)
		return err == nil && len(unsent) == 0
	})
	alice.shutdown()
	bob.shutdown()
	eventually(t, "Carol catches up", func() bool { return len(carol.texts(server)) == 2 })
	if !bytes.Equal(carol.fetched(server), file) {
		t.Error("the file arrived differently")
	}
}

// With the node gone, Bob knows both others and brings them together.
func TestIntroduction(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	// Alice and Carol can't reach each other yet, as if Carol's router was slow.
	never := func(a, b *testApp) {
		a.locked(func() { a.peer(b.id.Key()).next = time.Now().Add(time.Hour) })
	}
	never(alice, carol)
	carol.goDirect()
	meet(t, server, bob, carol)
	n.stop()
	eventually(t, "the node is gone", func() bool {
		return !alice.state(server).NodeUp && !bob.state(server).NodeUp && !carol.state(server).NodeUp
	})
	if !alice.isNear(server, carol) {
		carol.say(server, "hello through Bob")
		eventually(t, "Bob passes it on", func() bool { return slices.Contains(alice.texts(server), "hello through Bob") })
	}
	for _, a := range []*testApp{alice, carol} {
		a.locked(func() {
			for _, p := range a.peers {
				p.next = time.Time{}
			}
		})
	}
	meet(t, server, alice, carol)
}

// Two people find each other again where they were the last time.
func TestKnocking(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	n.stop()
	alice.shutdown()
	eventually(t, "Bob is alone", func() bool { return !bob.state(server).Online })
	alice.start() // with another port, so only Alice still knows the way
	meet(t, server, alice, bob)
	bob.say(server, "welcome back")
	eventually(t, "the message arrives", func() bool { return slices.Contains(alice.texts(server), "welcome back") })
}

func TestTurnOffDirect(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	for range 2 {
		alice.goDirect()
		bob.goDirect()
		meet(t, server, alice, bob)
		if err := alice.SetDirect(false); err != nil {
			t.Fatal(err)
		}
		eventually(t, "they are apart", func() bool { return !alice.isNear(server, bob) && !bob.isNear(server, alice) })
		if known := must(alice.store.Addresses())(t); len(known) > 0 {
			t.Errorf("Alice still knows %v", known)
		}
		if alice.state(server); alice.App.socket != nil {
			t.Error("the port is still open")
		}
		bob.say(server, "through the node")
		eventually(t, "the message arrives", func() bool { return slices.Contains(alice.texts(server), "through the node") })
	}
}

func TestDirectCall(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).NodeUp && !bob.state(server).NodeUp })
	var lounge string
	for _, c := range alice.state(server).Channels {
		if c.Kind == "voice" {
			lounge = c.ID
		}
	}
	for _, a := range []*testApp{alice, bob} {
		if err := a.CallJoin(server, lounge); err != nil {
			t.Fatal(err)
		}
		if !a.saw(func(e any) bool { c, ok := e.(CallEvent); return ok && c.Type == "joined" && c.Direct }) {
			t.Error("didn't join directly")
		}
	}
	if err := alice.CallPublish("mic-1", "mic"); err != nil {
		t.Fatal(err)
	}
	if err := alice.CallStatus(true, false, "camera-2"); err != nil {
		t.Fatal(err)
	}
	for _, a := range []*testApp{alice, bob} {
		eventually(t, "the call shows", func() bool {
			calls := a.state(server).Calls
			if len(calls) != 1 || len(calls[0].Participants) != 2 {
				return false
			}
			return slices.ContainsFunc(calls[0].Participants, func(p Participant) bool {
				return p.Key == alice.id.Key() && p.Muted && p.View == "camera-2" && len(p.Shares) == 1 && p.Shares[0].ID == "mic-1"
			})
		})
	}
	if err := alice.CallTell(bob.id.Key(), "hi"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob's web view hears from Alice's", func() bool {
		return bob.saw(func(e any) bool {
			c, ok := e.(CallEvent)
			return ok && c.Type == "tell" && c.Key == alice.id.Key() && c.Data == "hi"
		})
	})
	if addrs, err := alice.CallTunnel(bob.id.Key()); err != nil || len(addrs) == 0 {
		t.Errorf("tunnel at %v: %v", addrs, err)
	}
	if err := bob.CallLeave(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob is out of the call", func() bool {
		calls := alice.state(server).Calls
		return len(calls) == 1 && len(calls[0].Participants) == 1
	})
}

// A camera goes through nodes that carry them. With an older one the app says so,
// and the rest of the call goes on. Without a node there is nothing to wait for.
func TestCamera(t *testing.T) {
	n := startNode(t, "") // without calls, so it says as little about cameras as an old one
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	if s := alice.state(server); !s.NodeUp || s.Cameras {
		t.Errorf("with an old node: up = %v, cameras = %v", s.NodeUp, s.Cameras)
	}
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).NodeUp })
	if !alice.state(server).Cameras {
		t.Error("no cameras without a node")
	}

	port := must(net.ResolveUDPAddr("udp", n.addr))(t).Port
	n.media = must(sfu.New(sfu.Config{Port: port}))(t)
	t.Cleanup(func() { n.media.Close() })
	n.start()
	eventually(t, "the node is back", func() bool { return alice.state(server).NodeUp && bob.state(server).NodeUp })
	if !alice.state(server).Cameras {
		t.Error("no cameras with a new node")
	}
	var lounge string
	for _, c := range alice.state(server).Channels {
		if c.Kind == "voice" {
			lounge = c.ID
		}
	}
	if err := alice.CallJoin(server, lounge); err != nil {
		t.Fatal(err)
	}
	shares := func() (out []string) {
		for _, c := range bob.state(server).Calls {
			for _, s := range c.Participants[0].Shares {
				out = append(out, s.Kind+" "+s.ID)
			}
		}
		return out
	}
	if err := alice.CallPublish("one", "camera"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob sees the camera", func() bool { return slices.Equal(shares(), []string{"camera one"}) })
	if err := alice.CallUnpublish("one"); err != nil {
		t.Fatal(err)
	}

	alice.locked(func() { alice.servers[server].link.cameras = false })
	if err := alice.CallPublish("two", "camera"); err == nil {
		t.Error("an old node got a camera")
	}
	if err := alice.CallPublish("three", "screen"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob sees only the screen", func() bool { return slices.Equal(shares(), []string{"screen three"}) })
}

// Nobody can make someone connect in the name of someone else, or learn their
// address if they turned this off.
func TestForgedSignal(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := must(alice.CreateServer("The Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	joinBy(t, alice, carol, server)
	alice.goDirect()
	offer := direct.Signal{
		Kind: direct.Offer, ID: "x", To: alice.id.Key(), At: time.Now().UnixMilli(),
		Params: direct.Params{User: "u", Pass: "p", Print: make([]byte, 32), Addrs: []string{"127.0.0.1:9"}},
	}
	deliver := func(a *testApp, signal direct.Signal) (busy bool) {
		a.locked(func() {
			s := a.servers[server]
			for session, key := range s.present {
				if key == carol.id.Key() {
					a.receive(s, session, s.seal(packet{Signal: &signal}), false)
				}
			}
			busy = a.linked() > 0
		})
		return busy
	}
	eventually(t, "everyone is there", func() bool { return len(alice.state(server).Members) == 3 })
	signed := offer.Sign(carol.id, server)
	signed.From = bob.id.Key()
	if deliver(alice, signed) {
		t.Error("Alice answers Carol, who claims to be Bob")
	}
	toBob := offer
	toBob.To = bob.id.Key()
	if deliver(bob, toBob.Sign(carol.id, server)) {
		t.Error("Bob answers though he turned this off")
	}
	if carol.id.Key() < alice.id.Key() && !deliver(alice, offer.Sign(carol.id, server)) {
		t.Error("Alice doesn't answer Carol, who may offer")
	}
}

func TestLeavingDisconnects(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := must(alice.CreateServer("Den", n.addr))(t)
	joinBy(t, alice, bob, server)
	alice.goDirect()
	bob.goDirect()
	meet(t, server, alice, bob)
	if err := bob.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	eventually(t, "they aren't connected any more", func() bool { return !alice.linkedTo(bob) && !bob.linkedTo(alice) })
}
