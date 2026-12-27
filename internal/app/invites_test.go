package app

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/invite"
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
