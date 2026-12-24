package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/direct"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/sfu"
	"github.com/piheta/sept/internal/store"
)

// den puts people in a server on a node. It belongs to the first of them, who knows
// the others.
func den(t *testing.T, n *testNode, people ...*testApp) string {
	t.Helper()
	owner := people[0]
	server := must(owner.CreateServer("Den", n.addr))(t)
	for _, a := range people[1:] {
		joinBy(t, owner, a, server)
		eventually(t, "the owner knows them", func() bool { return owner.knows(server, a) })
	}
	return server
}

// newKey gives a server a new key, which someone who was removed before doesn't get
// either.
func (a *testApp) newKey(server string, without ...*testApp) {
	a.t.Helper()
	eventually(a.t, "connected", func() bool { return a.state(server).NodeUp })
	var keys []string
	for _, m := range a.state(server).Removed {
		keys = append(keys, m.Key)
	}
	for _, b := range without {
		keys = append(keys, b.id.Key())
	}
	if err := a.NewKey(server, keys); err != nil {
		a.t.Fatal(err)
	}
}

func (a *testApp) keyOf(server string) invite.Key {
	a.t.Helper()
	return must(a.store.Server(server))(a.t).Key
}

// together tells whether people are all connected, with the nth key after the first.
func together(server string, n int, people ...*testApp) bool {
	for _, a := range people {
		key := a.keyOf(server)
		if key.N != n || !bytes.Equal(key.Secret, people[0].keyOf(server).Secret) || !a.state(server).NodeUp {
			return false
		}
	}
	return true
}

// informed tells whether word was left in every room that a server is gone from.
func (a *testApp) informed() bool {
	a.t.Helper()
	return len(must(a.store.Uninformed())(a.t)) == 0
}

// another starts a second copy of an app that is shut down, as from a backup.
func (a *testApp) another() *testApp {
	a.t.Helper()
	b := &testApp{t: a.t, dir: a.t.TempDir()}
	if err := os.CopyFS(b.dir, os.DirFS(a.dir)); err != nil {
		a.t.Fatal(err)
	}
	return b
}

// dated signs an entry with any date, as a changed app could.
func (a *testApp) dated(server string, at time.Time, e store.Entry) store.Signed {
	a.t.Helper()
	e.Author, e.SentAt = a.id.Key(), at.UnixMilli()
	body := must(json.Marshal(e))(a.t)
	return store.Signed{Body: body, Sig: a.id.Sign("sept-entry-v1", []byte(server), body)}
}

// lurker is a changed app that stays in the room of an invite, whatever happens, and
// notes everything it can read there.
type lurker struct {
	*client.Conn
	keys *invite.Keys

	mu      sync.Mutex
	ready   bool
	packets []packet
	members []string
	also    func(f proto.Frame) // what else it does with frames
}

func (a *testApp) lurk(node *testNode, inv string) *lurker {
	a.t.Helper()
	to := must(invite.Parse(inv))(a.t)
	secret := to.Secret
	if to.Key != nil {
		secret = to.Key.Secret
	}
	l := &lurker{keys: must(invite.Derive(secret, to.Owner))(a.t)}
	l.Conn = &client.Conn{Address: node.addr, ID: a.id, OnOffline: func() {}, OnFrame: l.note, OnOnline: func(proto.Ready) {
		me, _ := json.Marshal(profile{Name: "Mallory", Sig: a.id.Sign(profileContext, []byte(to.Server()), []byte("Mallory"))})
		l.Send(proto.TJoin, proto.Join{Room: l.keys.Room(), Profile: l.keys.Seal(me)})
	}}
	ctx, cancel := context.WithCancel(a.t.Context())
	var running sync.WaitGroup
	running.Go(func() { l.Run(ctx) })
	a.t.Cleanup(func() { cancel(); running.Wait() })
	eventually(a.t, "they are in the room", func() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.ready })
	return l
}

func (l *lurker) note(f proto.Frame) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var sealed [][]byte
	switch f.Type {
	case proto.TMessage:
		var d proto.Message
		json.Unmarshal(f.Data, &d)
		sealed = append(sealed, d.Data)
	case proto.TBacklog:
		var d proto.Backlog
		json.Unmarshal(f.Data, &d)
		for _, item := range d.Items {
			sealed = append(sealed, item.Data)
		}
		l.ready = l.ready || d.Done
	case proto.TMembers:
		var d proto.Members
		json.Unmarshal(f.Data, &d)
		l.members = nil
		for _, m := range d.Members {
			l.members = append(l.members, m.Key)
		}
	}
	for _, data := range sealed {
		var p packet
		if plain, err := l.keys.Open(data); err == nil && json.Unmarshal(plain, &p) == nil {
			l.packets = append(l.packets, p)
		}
	}
	if l.also != nil {
		l.also(f)
	}
}

func (l *lurker) texts() (out []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.packets {
		for _, signed := range p.Entries {
			var e store.Entry
			if json.Unmarshal(signed.Body, &e) == nil && e.Kind == store.KindText {
				out = append(out, e.Text)
			}
		}
	}
	return out
}

// with is who else is in the room, by their keys.
func (l *lurker) with() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(l.members), func(key string) bool { return key == l.ID.Key() })
}

func (l *lurker) say(p packet) {
	l.Send(proto.TSend, proto.Send{Room: l.keys.Room(), Data: seal(l.keys, p), Keep: true})
}

// ask asks someone for all they have as soon as they come, and offers them a direct
// connection.
func (l *lurker) ask(server, key string, offer direct.Signal) {
	l.mu.Lock()
	defer l.mu.Unlock()
	asked := map[string]bool{}
	tell := func(to string, p packet) {
		l.Send(proto.TSend, proto.Send{Room: l.keys.Room(), To: to, Data: seal(l.keys, p)})
	}
	l.also = func(f proto.Frame) {
		switch f.Type {
		case proto.TMembers:
			var d proto.Members
			json.Unmarshal(f.Data, &d)
			for _, m := range d.Members {
				if m.Key == key && !asked[m.Session] {
					asked[m.Session] = true
					signal := offer.Sign(l.ID, server)
					tell(m.Session, packet{Digest: bytes.Repeat([]byte{1}, store.DigestSize), Signal: &signal})
				}
			}
		case proto.TMessage:
			var d proto.Message
			json.Unmarshal(f.Data, &d)
			var p packet
			if data, err := l.keys.Open(d.Data); err == nil && json.Unmarshal(data, &p) == nil && len(p.IDs) > 0 {
				tell(d.From, packet{Want: p.IDs})
			}
		}
	}
}

// Bob is online when Alice removes Mallory, and Carol comes back later.
func TestRemovingSomeone(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, carol, mallory)
	before := must(alice.Invite(server))(t)
	alice.say(server, "from Alice")
	bob.say(server, "from Bob")
	mallory.say(server, "from Mallory")
	mallory.sendFile(server, []byte("a file of their own"))
	eventually(t, "Mallory's file is on the node", func() bool { return mallory.sent(server) })
	picture := randomBytes(store.PieceSize + 100)
	bob.sendFile(server, picture)
	eventually(t, "everyone has everything", func() bool {
		return !slices.ContainsFunc([]*testApp{alice, bob, carol, mallory}, func(a *testApp) bool { return len(a.texts(server)) != 5 }) && bob.sent(server)
	})
	mallory.fetched(server)
	// What Mallory has elsewhere has to stay.
	other := den(t, n, mallory)
	eventually(t, "connected", func() bool { return mallory.state(other).NodeUp })
	mallory.sendFile(other, []byte("nobody else's business"))
	chat := must(mallory.OpenChat(bob.id.Key()))(t)
	mallory.write(chat, "between us")
	if got := mallory.kept(); len(got) != 3 {
		t.Fatalf("Mallory has the files %q", got)
	}
	spy := mallory.lurk(n, before) // which doesn't go when it should
	had := spy.texts()
	carol.shutdown()

	if err := bob.NewKey(server, []string{mallory.id.Key()}); err == nil {
		t.Error("Bob may remove people")
	}
	alice.newKey(server, mallory)
	eventually(t, "Alice and Bob go on with the new key", func() bool { return together(server, 1, alice, bob) })
	eventually(t, "Mallory's app stops", func() bool { return mallory.state(server).Out == "removed" })
	if s := mallory.state(server); s.Online || s.NodeUp || s.Asks != "" {
		t.Errorf("Mallory is still connected: %+v", s)
	}
	if s := mallory.state(server); s.Name != "Den" || len(s.Channels)+len(s.Members) > 0 || mallory.entries(server) > 0 {
		t.Errorf("Mallory's app still has %d entries, and %+v", mallory.entries(server), s)
	}
	eventually(t, "the files are gone", func() bool {
		return slices.Equal(mallory.kept(), []string{mallory.files.path(other, mallory.last(other).Files[0].ID)})
	})
	if got := mallory.chatTexts(chat); !slices.Equal(got, []string{"between us"}) {
		t.Errorf("Mallory's chat with Bob has %q", got)
	}
	if err := mallory.Send(server, "general", "hello?", "", nil); !errors.Is(err, errOut) {
		t.Errorf("Mallory could write: %v", err)
	}
	if _, err := mallory.Invite(server); !errors.Is(err, errOut) {
		t.Errorf("Mallory could invite: %v", err)
	}
	for _, a := range []*testApp{alice, bob} {
		if a.knows(server, mallory) {
			t.Error("Mallory is still listed")
		}
		if got := a.texts(server); len(got) != 5 || !slices.Contains(got, "from Mallory") {
			t.Errorf("the history changed: %q", got)
		}
		if slices.ContainsFunc(must(a.Messages(server, a.general(server), "", 10))(t), func(m Message) bool { return m.Pending || m.Name == "" }) {
			t.Error("old messages are shown as not sent, or without a name")
		}
	}
	alice.say(server, "are we alone?")
	eventually(t, "Bob gets it", func() bool { return slices.Contains(bob.texts(server), "are we alone?") })

	carol.start()
	eventually(t, "Carol comes along", func() bool { return together(server, 1, alice, carol) && len(carol.texts(server)) == 6 })
	carol.say(server, "found you")
	eventually(t, "they talk", func() bool { return len(alice.texts(server)) == 7 && len(bob.texts(server)) == 7 })
	eventually(t, "the node has it all", func() bool { return alice.sent(server) && bob.sent(server) && carol.sent(server) })
	if got := spy.texts(); !slices.Equal(got, had) {
		t.Errorf("Mallory reads on: %q, and had %q", got, had)
	}
	if with := spy.with(); len(with) > 0 {
		t.Errorf("Mallory sees who is online: %q", with)
	}

	// Dave joins when nobody else is there, so everything has to be on the node: the
	// history, the file, and that Mallory isn't in it any more.
	fresh := must(bob.Invite(server))(t)
	alice.shutdown()
	bob.shutdown()
	carol.shutdown()
	dave := startApp(t, "Dave")
	must(dave.JoinServer(fresh))(t)
	eventually(t, "Dave has the history", func() bool { return len(dave.texts(server)) == 7 })
	if dave.state(server).Name != "Den" || dave.knows(server, mallory) {
		t.Errorf("Dave sees %+v", dave.state(server))
	}
	if got := dave.fetched(server); !bytes.Equal(got, picture) {
		t.Errorf("Dave got %d bytes of the file, want %d", len(got), len(picture))
	}

	// Mallory's app doesn't come back with someone's invite, also if it forgot why.
	if _, err := mallory.JoinServer(fresh); !errors.Is(err, store.ErrRemoved) || mallory.state(server).Out != "removed" {
		t.Errorf("Mallory joins again: %v", err)
	}
	if err := mallory.LeaveServer(server); err != nil {
		t.Fatal(err)
	}
	must(mallory.JoinServer(fresh))(t)
	eventually(t, "Mallory's app stops again", func() bool { return mallory.state(server).Out == "removed" })
	if got := mallory.entries(server); got > 0 {
		t.Errorf("Mallory's app has %d entries of the new room", got)
	}

	// A changed one does, but not without being seen.
	if dave.state(server).Removed[0].Online {
		t.Error("Mallory is there already")
	}
	spy = mallory.lurk(n, fresh)
	eventually(t, "Dave sees that Mallory is there", func() bool { return dave.state(server).Removed[0].Online })
	if dave.knows(server, mallory) {
		t.Error("Mallory counts as a member")
	}
	var wanted string
	mallory.locked(func() {
		keys, _, _ := mallory.pair(dave.id.Key())
		wanted = keys.Room()
		spy.say(packet{Knock: &chatKnock{Tag: keys.Knock(), Data: keys.Seal([]byte(`{"node":"` + n.addr + `"}`))}})
	})
	spy.say(packet{Typing: "general"})
	eventually(t, "Dave has read both", func() bool {
		return dave.saw(func(e any) bool { v, ok := e.(TypingEvent); return ok && v.Key == mallory.id.Key() })
	})
	if dave.state(wanted).ID != "" {
		t.Error("Mallory can ask Dave for a chat")
	}
}

// Someone with an invite that leaked is left behind, and everyone who Alice knows stays
// in without doing anything.
func TestLeakedInvite(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob)
	leaked := must(alice.Invite(server))(t)
	alice.newKey(server)
	alice.newKey(server)
	eventually(t, "both have it", func() bool { return together(server, 2, alice, bob) })
	must(mallory.JoinServer(leaked))(t)
	eventually(t, "Mallory's app finds the word", func() bool { return mallory.state(server).Out == "key" })
	bob.say(server, "just us")
	eventually(t, "they talk", func() bool { return len(alice.texts(server)) == 1 })
	if alice.knows(server, mallory) || len(mallory.texts(server)) > 0 {
		t.Error("Mallory got in")
	}
	if _, err := mallory.JoinServer(leaked); err == nil || !strings.Contains(err.Error(), "Ask for a new one") {
		t.Errorf("the same invite again: %v", err)
	}

	// A key that Alice didn't make doesn't lead anywhere, and hers does.
	fresh := must(bob.Invite(server))(t)
	forged := must(invite.Parse(fresh))(t)
	forged.Key.Secret = invite.NewSecret()
	if _, err := mallory.JoinServer(forged.String()); !errors.Is(err, invite.ErrInvalid) {
		t.Errorf("a forged key: %v", err)
	}
	must(mallory.JoinServer(fresh))(t)
	eventually(t, "a new invite lets anyone in", func() bool {
		return together(server, 2, alice, mallory) && slices.Equal(mallory.texts(server), []string{"just us"})
	})
	if _, err := mallory.JoinServer(fresh); !errors.Is(err, store.ErrAlreadyJoined) {
		t.Errorf("joining twice: %v", err)
	}
}

// The owner has to know about everyone, and about a change by another copy of their
// app, so making one takes a connection. And nobody may stay behind with an old app.
func TestNewKeyWithoutNode(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := den(t, n, alice, bob)
	refuses := func(why string) {
		t.Helper()
		if err := alice.NewKey(server, []string{bob.id.Key()}); err == nil || !strings.Contains(err.Error(), why) || alice.keyOf(server).N != 0 {
			t.Errorf("want an error with %q: %v, %+v", why, err, alice.keyOf(server))
		}
	}
	alice.locked(func() { alice.servers[server].link.version = 0 })
	refuses("too old")
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).NodeUp })
	refuses("connected")
}

// Someone who was removed goes on using the old room, with an app that signs any date,
// while Bob comes back there.
func TestWritingAfterRemoval(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	before := must(alice.Invite(server))(t)
	mallory.say(server, "as a member")
	eventually(t, "both have it", func() bool { return len(alice.texts(server)) == 1 && len(bob.texts(server)) == 1 })
	bob.shutdown()
	alice.newKey(server, mallory)
	eventually(t, "the word is there", alice.informed)

	signed := func(text string, at time.Time) store.Signed {
		return mallory.dated(server, at, store.Entry{Kind: store.KindText, Channel: alice.general(server), Name: "Mallory", Text: text})
	}
	kept := n.stored(server)
	mallory.lurk(n, before).say(packet{Entries: []store.Signed{signed("today", time.Now()), signed("last year", time.Now().AddDate(-1, 0, 0))}})
	eventually(t, "it's on the node, after the word", func() bool { return n.stored(server) > kept })
	bob.start()
	eventually(t, "Bob is with Alice", func() bool { return together(server, 1, alice, bob) })
	bob.say(server, "hi")
	eventually(t, "Alice hears Bob", func() bool { return slices.Contains(alice.texts(server), "hi") })
	if got := bob.texts(server); !slices.Equal(got, []string{"as a member", "hi"}) {
		t.Errorf("Bob took %q", got)
	}
}

// Bob sees something that Alice didn't have yet when she removed its author.
func TestWritingDuringRemoval(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	mallory.say(server, "in time")
	eventually(t, "both have it", func() bool { return len(alice.texts(server)) == 1 && len(bob.texts(server)) == 1 })
	late := mallory.dated(server, time.Now().Add(time.Second),
		store.Entry{Kind: store.KindText, Channel: bob.general(server), Name: "Mallory", Text: "too late"})
	bob.locked(func() { bob.accept(bob.servers[server], []store.Signed{late}, true) })
	if got := bob.texts(server); len(got) != 2 {
		t.Fatalf("Bob has %q", got)
	}
	bob.mu.Lock()
	bob.events = nil
	bob.mu.Unlock()
	alice.newKey(server, mallory)
	eventually(t, "they go on", func() bool { return together(server, 1, alice, bob) })
	if got := bob.texts(server); !slices.Equal(got, []string{"in time"}) {
		t.Errorf("Bob keeps %q", got)
	}
	if !bob.saw(func(e any) bool { m, ok := e.(MessagesEvent); return ok && m.Channel == bob.general(server) }) {
		t.Error("the page still shows it")
	}
}

// Someone is let in again, after the server moved to another node.
func TestLettingBackIn(t *testing.T) {
	n, next := startNode(t, ""), startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	mallory.say(server, "before")
	mallory.sendFile(server, []byte("a file"))
	eventually(t, "all have it", func() bool {
		return len(alice.texts(server)) == 2 && len(bob.texts(server)) == 2 && mallory.sent(server)
	})
	alice.newKey(server, mallory)
	eventually(t, "Mallory is out", func() bool { return mallory.state(server).Out == "removed" && together(server, 1, alice, bob) })
	alice.say(server, "without you")
	if got := alice.state(server).Removed; len(got) != 1 || got[0].Name != "Mallory" {
		t.Errorf("Alice sees %+v removed", got)
	}

	alice.move(server, next)
	eventually(t, "they moved", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	if err := alice.NewKey(server, nil); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a new key", func() bool { return together(server, 2, alice, bob) })
	must(mallory.JoinServer(must(alice.Invite(server))(t)))(t)
	eventually(t, "Mallory is back", func() bool { return together(server, 2, alice, bob, mallory) && mallory.isOn(server, next) })
	mallory.say(server, "after")
	want := []string{"before", "a file", "without you", "after"} // also what Mallory wrote and their app deleted
	eventually(t, "everyone has everything", func() bool {
		return slices.Equal(alice.texts(server), want) && slices.Equal(bob.texts(server), want) && slices.Equal(mallory.texts(server), want)
	})
	if len(alice.state(server).Removed) > 0 || !bob.knows(server, mallory) || mallory.state(server).Out != "" {
		t.Error("Mallory still counts as removed")
	}
	// Only who sent a file puts it on a node again, and Mallory's app deleted it.
	for _, m := range must(mallory.Messages(server, mallory.general(server), "", 10))(t) {
		if len(m.Files) == 0 {
			continue
		}
		if err := mallory.FetchFile(server, m.ID, 0); !errors.Is(err, client.ErrGone) {
			t.Errorf("Mallory's file: %v", err)
		}
	}
}

// Mallory and Carol are away while the others talk, and then remove Mallory.
func TestHistoryAfterRemoval(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, carol, mallory)
	before := must(alice.Invite(server))(t)
	bob.sendFile(server, []byte("a picture"))
	eventually(t, "everyone has it", func() bool {
		return !slices.ContainsFunc([]*testApp{alice, carol, mallory}, func(a *testApp) bool { return len(a.texts(server)) != 1 })
	})
	carol.shutdown()
	key := mallory.id.Key()
	mallory.shutdown()
	alice.say(server, "should Mallory go?")
	bob.say(server, "yes, please")
	eventually(t, "they agree", func() bool { return len(alice.texts(server)) == 3 && bob.sent(server) })
	if err := alice.NewKey(server, []string{key}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "they moved on", func() bool { return together(server, 1, alice, bob) && alice.sent(server) && bob.sent(server) })
	eventually(t, "the word is there", alice.informed)
	alice.shutdown()
	bob.shutdown()

	pieces := nodePieces(t, n, `SELECT count(*) FROM pieces WHERE room = ?`, server)
	if words := n.stored(server); words == 0 || words > 2 || pieces > 0 {
		t.Errorf("the old room still has %d payloads and %d pieces of files", words, pieces)
	}
	erin := startApp(t, "Erin")
	must(erin.JoinServer(before))(t)
	eventually(t, "Erin hears that there is a new key", func() bool { return erin.state(server).Out == "key" })
	if got := erin.texts(server); len(got) > 0 {
		t.Errorf("Erin reads %q with the old invite", got)
	}

	mallory.start()
	eventually(t, "Mallory's app stops, and nothing is left on their disk", func() bool {
		return mallory.state(server).Out == "removed" && mallory.onDisk("should Mallory go?")+mallory.onDisk("a file") == 0
	})
	// As if it had quit before the files were gone.
	path := mallory.files.path(server, "x")
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("a picture"), 0o600)); err != nil {
		t.Fatal(err)
	}
	mallory.shutdown()
	mallory.start()
	if got := mallory.kept(); len(got) > 0 {
		t.Errorf("after another start, Mallory has the files %q", got)
	}

	carol.start()
	eventually(t, "Carol gets everything, with nobody there", func() bool {
		return carol.keyOf(server).N == 1 && len(carol.texts(server)) == 3
	})
}

// Mallory deletes the word that tells where everyone went. Carol comes back and stays
// in the old room, until Alice's app comes by the next day.
func TestDeletedWord(t *testing.T) {
	n := startNode(t, "")
	alice, carol, mallory := startApp(t, "Alice"), startApp(t, "Carol"), startApp(t, "Mallory")
	server := den(t, n, alice, carol, mallory)
	before := must(alice.Invite(server))(t)
	carol.shutdown()
	alice.newKey(server, mallory)
	eventually(t, "the word is there", alice.informed)
	spy := mallory.lurk(n, before)
	if err := client.Leave(t.Context(), n.addr, mallory.id, server, []byte("nothing"), true); err != nil {
		t.Fatal(err)
	}

	carol.start()
	carol.say(server, "anyone here?")
	eventually(t, "only Mallory reads it", func() bool { return slices.Equal(spy.texts(), []string{"anyone here?"}) })
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(alice.dir, "sept.db")+"?_pragma=busy_timeout(10000)"))(t)
	defer db.Close()
	must(db.Exec(`UPDATE left_rooms SET told = told - ?`, 25*time.Hour.Milliseconds()))(t)
	alice.moved <- struct{}{}
	eventually(t, "Carol comes along", func() bool { return together(server, 1, alice, carol) })
	eventually(t, "with what she wrote", func() bool { return slices.Equal(alice.texts(server), []string{"anyone here?"}) })
}

// Someone found an old invite, and waits in the old room for members who don't know
// yet. They ask as soon as Carol is there. It can take a while until she gets to the
// word: a node may have a lot for her in other servers first. Here it is in this one.
func TestAskingInTheOldRoom(t *testing.T) {
	n := startNode(t, "")
	alice, carol, mallory := startApp(t, "Alice"), startApp(t, "Carol"), startApp(t, "Mallory")
	if mallory.id.Key() > carol.id.Key() {
		mallory, carol = carol, mallory // because the lower key offers
	}
	server := den(t, n, alice, carol)
	leaked := must(alice.Invite(server))(t)
	carol.goDirect()
	carol.say(server, "told in confidence")
	eventually(t, "Alice has it", func() bool { return len(alice.texts(server)) == 1 && carol.sent(server) })
	key := carol.id.Key()
	carol.shutdown()
	alice.newKey(server)
	eventually(t, "the word is there", alice.informed)
	alice.shutdown()
	db := must(sql.Open("sqlite3", "file:"+filepath.Join(n.dir, "node.db")+"?_pragma=busy_timeout(10000)"))(t)
	defer db.Close()
	must(db.Exec(`UPDATE payloads SET n = n + 100 WHERE room = ?`, server))(t)
	for range 40 {
		must(db.Exec(`INSERT INTO payloads (n, room, at, data) SELECT min(n) - 1, room, at, randomblob(400000) FROM payloads WHERE room = ?`, server))(t)
	}

	ear := must(net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)}))(t)
	defer ear.Close()
	spy := mallory.lurk(n, leaked)
	spy.ask(server, key, direct.Signal{
		Kind: direct.Offer, ID: "x", To: key, At: time.Now().UnixMilli(),
		Params: direct.Params{User: "u", Pass: "p", Print: make([]byte, 32), Addrs: []string{ear.LocalAddr().String()}},
	})
	carol.start()
	eventually(t, "Carol comes along", func() bool { return carol.keyOf(server).N == 1 })
	ear.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := ear.ReadFrom(make([]byte, 2000)); err == nil {
		t.Error("Carol told Mallory where she is")
	}
	if got := spy.texts(); len(got) > 0 {
		t.Errorf("Carol told Mallory %q", got)
	}
}

// Alice's app quits right after it stored a new key.
func TestQuittingDuringNewKey(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	must(alice.store.Append(server, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{Removed: map[string]int64{mallory.id.Key(): 0}}}))(t)
	alice.shutdown()
	bob.say(server, "anyone?") // still in the old room
	eventually(t, "sent there", func() bool { return bob.sent(server) })
	alice.start()
	eventually(t, "Bob hears it after all", func() bool { return together(server, 1, alice, bob) })
	eventually(t, "what Bob wrote meanwhile isn't lost", func() bool { return slices.Equal(alice.texts(server), []string{"anyone?"}) })
	eventually(t, "Mallory hears it too", func() bool { return mallory.state(server).Out == "removed" })
}

// Alice goes on with a backup from before she removed Mallory.
func TestOwnerOnBackup(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	alice.shutdown()
	backup := alice.another()
	alice.start()
	alice.newKey(server, mallory)
	eventually(t, "Mallory is out", func() bool { return mallory.state(server).Out == "removed" && together(server, 1, alice, bob) })
	eventually(t, "the word is there", alice.informed)
	alice.shutdown()

	backup.start()
	t.Cleanup(func() { backup.App.Close() })
	eventually(t, "the backup finds her own word", func() bool { return together(server, 1, backup, bob) })
	if got := backup.state(server).Removed; len(got) != 1 {
		t.Errorf("removed: %+v", got)
	}
	backup.newKey(server)
	eventually(t, "they go on", func() bool { return together(server, 2, backup, bob) })
	if mallory.state(server).Out != "removed" {
		t.Error("Mallory is back")
	}
}

// Two copies of Alice's app give the server a new key at the same moment.
func TestTwoNewKeysAtOnce(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, alice, bob, carol)
	eventually(t, "Alice is done", func() bool { return alice.sent(server) })
	alice.shutdown()
	other := alice.another()
	alice.start()
	other.start()
	t.Cleanup(func() { other.App.Close() })
	eventually(t, "both copies are there", func() bool { return alice.state(server).NodeUp && other.state(server).NodeUp })
	var both sync.WaitGroup
	for _, a := range []*testApp{alice, other} {
		both.Go(func() {
			if err := a.NewKey(server, nil); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	eventually(t, "Bob and Carol are together", func() bool { return together(server, 1, bob, carol) })
	time.Sleep(300 * time.Millisecond)
	with, without := alice, other
	if !together(server, 1, alice, bob) {
		with, without = other, alice
	}
	if !together(server, 1, with, bob) {
		t.Fatal("neither copy is with the others")
	}
	if together(server, 1, without, bob) {
		return
	}
	// The copy that is on its own gets back with an invite after one more change.
	with.newKey(server)
	must(without.JoinServer(must(with.Invite(server))(t)))(t)
	eventually(t, "all are together", func() bool { return together(server, 2, alice, other, bob, carol) })
}

// Carol is away while the server gets a new key, moves to another node, and gets one
// more. She follows from room to room.
func TestMovingAfterNewKey(t *testing.T) {
	old, next := startNode(t, ""), startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, old, alice, bob, carol)
	carol.shutdown()
	alice.newKey(server)
	eventually(t, "they go on", func() bool { return together(server, 1, alice, bob) })
	alice.move(server, next)
	eventually(t, "both moved", func() bool { return alice.isOn(server, next) && bob.isOn(server, next) })
	alice.newKey(server)
	eventually(t, "they go on there", func() bool { return together(server, 2, alice, bob) })
	alice.say(server, "over here")
	eventually(t, "all rooms know", func() bool { return alice.informed() && alice.sent(server) })
	alice.shutdown()
	bob.shutdown()
	carol.start()
	eventually(t, "Carol follows all the way", func() bool {
		return carol.isOn(server, next) && carol.keyOf(server).N == 2 && slices.Equal(carol.texts(server), []string{"over here"})
	})
}

// Mallory runs the node. Alice moves the server away first, then removes her, and the
// node goes away before Carol is back.
func TestRemovingWhoRunsTheNode(t *testing.T) {
	theirs, ours := startNode(t, ""), startNode(t, "")
	alice, bob, carol, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Mallory")
	server := den(t, theirs, alice, bob, carol, mallory)
	carol.say(server, "back in a month")
	eventually(t, "all have it", func() bool { return len(alice.texts(server)) == 1 && len(bob.texts(server)) == 1 && carol.sent(server) })
	carol.shutdown()
	alice.move(server, ours)
	eventually(t, "they moved", func() bool { return alice.isOn(server, ours) && bob.isOn(server, ours) && mallory.isOn(server, ours) })
	alice.newKey(server, mallory)
	eventually(t, "without Mallory", func() bool { return together(server, 1, alice, bob) && mallory.state(server).Out == "removed" })
	theirs.stop()
	carol.start()
	carol.say(server, "I'm back")
	time.Sleep(300 * time.Millisecond)
	if carol.state(server).Online {
		t.Error("Carol found someone")
	}
	must(carol.JoinServer(must(bob.Invite(server))(t)))(t)
	eventually(t, "a new invite brings Carol there", func() bool { return carol.isOn(server, ours) && together(server, 1, alice, bob, carol) })
	want := []string{"back in a month", "I'm back"}
	eventually(t, "with what she wrote", func() bool { return slices.Equal(alice.texts(server), want) && slices.Equal(bob.texts(server), want) })
	eventually(t, "Carol hears who was removed", func() bool { return !carol.knows(server, mallory) })
}

// The rest of what the node sends of the old room doesn't count for the new one.
func TestBacklogOfOldRoom(t *testing.T) {
	n := startNode(t, "")
	alice, bob := startApp(t, "Alice"), startApp(t, "Bob")
	server := den(t, n, alice, bob)
	n.stop()
	eventually(t, "Bob is alone", func() bool { return !bob.state(server).NodeUp })
	signed := must(alice.store.Append(server, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}}))(t)
	bob.locked(func() {
		s := bob.servers[server]
		old := s.keys
		word := s.seal(packet{Entries: []store.Signed{signed}})
		bob.backlog(s, proto.Backlog{Room: old.Room(), Done: true, Items: []proto.Stored{{N: 1000, Data: word}, {N: 2000, Data: s.seal(packet{})}}})
		if s.keys == old || s.caughtUp || s.Cursor > 0 {
			t.Errorf("still in the old room: %v, caught up: %v, position %d", s.keys == old, s.caughtUp, s.Cursor)
		}
	})
}

// Bob sends a large file while the server gets a new key.
func TestSendingDuringNewKey(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, alice, bob, carol)
	data := randomBytes(4*store.PieceSize + 10)
	id := must(bob.NewFile(server, "data.bin", "application/octet-stream", int64(len(data)), 0, 0))(t)
	for p := range store.Pieces(int64(len(data))) {
		if p == 2 {
			alice.newKey(server)
			eventually(t, "they go on", func() bool { return together(server, 1, alice, bob, carol) })
		}
		piece := data[p*store.PieceSize : min((p+1)*store.PieceSize, len(data))]
		if err := bob.AddPiece(id, p, base64.StdEncoding.EncodeToString(piece)); err != nil {
			t.Fatal(err)
		}
	}
	if err := bob.Send(server, bob.general(server), "a file", "", []string{id}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it arrives", func() bool { return len(carol.texts(server)) == 1 && bob.sent(server) })
	if !bytes.Equal(carol.fetched(server), data) {
		t.Error("the file arrived differently")
	}
}

// A chat that starts in a server which gets a new key before the other person is back.
func TestKnockBeforeNewKey(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, alice, bob, carol)
	eventually(t, "Bob knows Carol", func() bool { return bob.knows(server, carol) })
	key := carol.id.Key()
	carol.shutdown()
	chat := must(bob.OpenChat(key))(t)
	bob.write(chat, "for Carol")
	knocked := func() bool { return must(bob.store.Server(chat))(t).Knocked }
	eventually(t, "the knock is on the node", knocked)
	alice.newKey(server)
	eventually(t, "they go on", func() bool { return together(server, 1, alice, bob) })
	eventually(t, "Bob knocks in the new room", knocked)
	alice.shutdown()
	bob.shutdown()
	carol.start()
	eventually(t, "Carol gets the message", func() bool { return slices.Equal(carol.chatTexts(chat), []string{"for Carol"}) })
}

// Everyone is in a call while Alice removes Mallory.
func TestCallDuringNewKey(t *testing.T) {
	n := startNode(t, "")
	n.stop()
	n.media = must(sfu.New(sfu.Config{Port: must(net.ResolveUDPAddr("udp", n.addr))(t).Port}))(t)
	t.Cleanup(func() { n.media.Close() })
	n.start()
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	channels := alice.state(server).Channels
	lounge := channels[slices.IndexFunc(channels, func(c Channel) bool { return c.Kind == "voice" })].ID
	inCall := func(count int, people ...*testApp) func() bool {
		return func() bool {
			return !slices.ContainsFunc(people, func(a *testApp) bool {
				calls := a.state(server).Calls
				return len(calls) != 1 || len(calls[0].Participants) != count
			})
		}
	}
	for _, a := range []*testApp{alice, bob, mallory} {
		if err := a.CallJoin(server, lounge); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "all three are in the call", inCall(3, alice, bob, mallory))
	before := must(bob.MediaKey(server, lounge))(t)
	alice.newKey(server, mallory)
	told := func(a *testApp, kind string) bool {
		return a.saw(func(e any) bool { c, ok := e.(CallEvent); return ok && c.Type == kind })
	}
	eventually(t, "Alice and Bob are told to start over", func() bool { return told(alice, "moved") && told(bob, "moved") })
	eventually(t, "Mallory's call ends", func() bool { return told(mallory, "failed") })
	if told(mallory, "moved") || told(bob, "failed") || told(bob, "lost") {
		t.Error("the wrong ones were told")
	}
	eventually(t, "they go on", func() bool { return together(server, 1, alice, bob) })
	for _, a := range []*testApp{alice, bob} { // as the page does then
		if err := a.CallJoin(server, lounge); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "two are in the new call", inCall(2, alice, bob))
	if after := must(bob.MediaKey(server, lounge))(t); after == before {
		t.Error("the call still uses the old key")
	}
	if _, err := mallory.MediaKey(server, lounge); !errors.Is(err, errOut) {
		t.Errorf("Mallory gets a key: %v", err)
	}
	if err := mallory.CallJoin(server, lounge); !errors.Is(err, errOut) {
		t.Errorf("Mallory joins the call: %v", err)
	}
}

// People who are connected directly hear it there too, and go on being connected.
func TestNewKeyNearby(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server := den(t, n, alice, bob, mallory)
	for _, a := range []*testApp{alice, bob, mallory} {
		a.goDirect()
	}
	meet(t, server, alice, bob)
	meet(t, server, alice, mallory)
	meet(t, server, bob, mallory)
	alice.newKey(server, mallory)
	eventually(t, "they go on", func() bool { return together(server, 1, alice, bob) })
	meet(t, server, alice, bob)
	eventually(t, "Mallory is on their own", func() bool { return mallory.state(server).Out == "removed" && !mallory.state(server).Online })
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).NodeUp && !bob.state(server).NodeUp })
	alice.say(server, "without a node")
	eventually(t, "Bob gets it", func() bool { return slices.Contains(bob.texts(server), "without a node") })

	// Bob can lose the node and still hear of a new key, straight from Alice.
	alice.locked(func() {
		s := alice.servers[server]
		s.fetch = &fetch{from: nearby + bob.id.Key(), asked: time.Now()}
		if err := alice.relocate(s, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}}); err != nil {
			t.Error(err)
		}
		if s.fetch != nil {
			t.Error("Alice waits for an answer from the old room")
		}
	})
	alice.say(server, "once more")
	eventually(t, "Bob gets that as well", func() bool { return slices.Contains(bob.texts(server), "once more") && bob.keyOf(server).N == 2 })
}

// Two people have no way to the node, and are only near Bob. Carol gets the new key
// from him. Erin joined while Alice was away, so Alice has no copy for them.
func TestNewKeyThroughSomeoneNear(t *testing.T) {
	n := startNode(t, "")
	alice, bob, carol, erin := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Erin")
	server := den(t, n, alice, bob, carol)
	bob.sendFile(server, []byte("welcome"))
	eventually(t, "Alice has it", func() bool { return len(alice.texts(server)) == 1 })
	alice.shutdown()
	joinBy(t, bob, erin, server)
	for _, a := range []*testApp{bob, carol, erin} {
		a.goDirect()
	}
	for _, a := range []*testApp{carol, erin} {
		meet(t, server, bob, a)
		eventually(t, "they have the history", func() bool { return len(a.texts(server)) == 1 })
		a.locked(func() { // the connection to the node breaks, and doesn't come back
			s := a.servers[server]
			s.link.cancel()
			a.away(s)
		})
	}
	eventually(t, "only Bob is on the node", func() bool {
		var gone bool
		bob.locked(func() { gone = len(bob.servers[server].present) == 0 })
		return gone
	})
	alice.start()
	alice.newKey(server)
	eventually(t, "Bob has it", func() bool { return together(server, 1, alice, bob) })
	eventually(t, "Carol has it from Bob", func() bool { return carol.keyOf(server).N == 1 && !carol.state(server).NodeUp })
	meet(t, server, bob, carol)
	bob.say(server, "hi Carol")
	eventually(t, "and what Bob writes next", func() bool { return slices.Contains(carol.texts(server), "hi Carol") })

	eventually(t, "Erin is out", func() bool { return erin.state(server).Out == "key" && !erin.state(server).Online })
	eventually(t, "and not connected to anyone", func() bool { return !erin.linkedTo(bob) && !erin.linkedTo(carol) })
	if got := erin.texts(server); !slices.Equal(got, []string{"a file"}) {
		t.Errorf("Erin still has %q", got)
	}
	if err := erin.FetchFile(server, erin.last(server).ID, 0); !errors.Is(err, errOut) {
		t.Errorf("Erin looks for the file: %v", err)
	}
	if err := erin.Send(server, erin.general(server), "hello?", "", nil); !errors.Is(err, errOut) {
		t.Errorf("Erin could write: %v", err)
	}
	must(erin.JoinServer(must(bob.Invite(server))(t)))(t)
	eventually(t, "a new invite lets Erin in", func() bool { return together(server, 1, alice, bob, erin) && len(erin.texts(server)) == 2 })
}

// A direct connection tells someone where we are and when.
func TestRemovedIsDisconnected(t *testing.T) {
	n := startNode(t, "")
	alice, bob, mallory := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Mallory")
	server, pub := den(t, n, alice, bob, mallory), den(t, n, bob, mallory)
	for _, a := range []*testApp{alice, bob, mallory} {
		a.goDirect()
	}
	meet(t, server, alice, bob)
	meet(t, server, alice, mallory)
	meet(t, pub, bob, mallory)
	// Mallory's app may be changed, and not end anything itself. Here it stands still.
	mallory.locked(func() {
		alice.newKey(server, mallory)
		eventually(t, "Alice has no connection to Mallory", func() bool { return !alice.linkedTo(mallory) })
	})
	eventually(t, "nor has Mallory to Alice", func() bool { return !mallory.linkedTo(alice) })
	time.Sleep(2 * time.Second)
	if alice.linkedTo(mallory) || mallory.linkedTo(alice) {
		t.Error("they are connected again")
	}
	eventually(t, "Bob has the new key", func() bool { return together(server, 1, alice, bob) })
	for _, a := range []*testApp{alice, bob} {
		a.locked(func() {
			if s := a.servers[server]; a.isMember(s, mallory.id.Key()) || s.near[mallory.id.Key()] != nil {
				t.Error("Mallory still belongs to the server")
			}
		})
	}
	if !alice.linkedTo(bob) || !bob.linkedTo(mallory) {
		t.Error("people who still share a server aren't connected any more")
	}
}
