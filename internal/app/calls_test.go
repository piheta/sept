package app

import (
	"net"
	"slices"
	"testing"

	"github.com/piheta/sept/internal/sfu"
)

// callNode is a node that carries calls.
func callNode(t *testing.T) *testNode {
	t.Helper()
	n := startNode(t, "")
	n.stop()
	n.media = must(sfu.New(sfu.Config{Port: must(net.ResolveUDPAddr("udp", n.addr))(t).Port}))(t)
	t.Cleanup(func() { n.media.Close() })
	n.start()
	return n
}

// Joining a call leaves the one before, wherever that was. The page counts on it.
func TestFromCallToCall(t *testing.T) {
	n, other := callNode(t), callNode(t)
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	den := must(alice.CreateServer("Den", n.addr))(t)
	attic := must(alice.App.CreateServer("Attic"))(t) // on the same node
	away := must(alice.CreateServer("Away", other.addr))(t)
	for _, server := range []string{den, attic, away} {
		joinBy(t, alice, bob, server)
		eventually(t, "both are on the node", func() bool { return alice.state(server).Online && bob.state(server).Online })
	}
	office := must(alice.SaveChannel(den, "", "Office", "voice", nil))(t)
	lounge := func(server string) string {
		channels := alice.state(server).Channels
		return channels[slices.IndexFunc(channels, func(c Channel) bool { return c.Name == "Lounge" })].ID
	}
	for _, to := range [][2]string{
		{den, lounge(den)}, {den, office}, {attic, lounge(attic)}, {away, lounge(away)}, {den, lounge(den)}, {away, lounge(away)},
	} {
		must(alice.CallJoin(to[0], to[1]))(t)
		eventually(t, "Bob sees her there and nowhere else", func() bool {
			var in [][2]string
			for _, server := range []string{den, attic, away} {
				for _, c := range bob.state(server).Calls {
					in = append(in, [2]string{server, c.Channel})
				}
			}
			return slices.Equal(in, [][2]string{to})
		})
	}
	if err := alice.CallLeave(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "she is out", func() bool { return len(bob.state(away).Calls) == 0 })
}
