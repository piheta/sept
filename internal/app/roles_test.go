package app

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/store"
)

func (a *testApp) gives(server, role string, on bool, to *testApp) {
	a.t.Helper()
	if err := a.GiveRole(server, to.store.Me(), role, on); err != nil {
		a.t.Fatal(err)
	}
}

// can tells how much someone's roles let them do, in their own app.
func (a *testApp) can(server string) int {
	return len(must(a.store.Roles(server))(a.t).Can(a.store.Me()))
}

func (a *testApp) said(server, channel string) (out []string) {
	a.t.Helper()
	for _, m := range must(a.Messages(server, channel, "", 1000))(a.t) {
		out = append(out, m.Text)
	}
	return out
}

// Bob is an admin for a while, and changes all that he can. It stays once he loses the role, for
// everyone, also if they were away. What his app writes after that doesn't count, whatever date it has.
func TestAdmin(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
	server := den(t, n, alice, bob, carol, dave)
	general := alice.general(server)
	news, old := must(alice.SaveChannel(server, "", "news", "text", nil))(t), must(alice.SaveChannel(server, "", "old", "text", nil))(t)
	alice.say(server, "welcome")
	eventually(t, "all have it", func() bool {
		return !slices.ContainsFunc([]*testApp{bob, carol, dave}, func(a *testApp) bool { return !level(server, alice, a) })
	})
	tries := func(a *testApp) (did []string) {
		_, add := a.SaveChannel(server, "", "mine", "text", nil)
		_, role := a.SaveRole(server, Role{Name: "Boss", Can: store.Admin.Can})
		for what, err := range map[string]error{
			"edits": a.EditServer(server, "Mine", ""), "adds": add, "deletes": a.DeleteChannel(server, old),
			"arranges": a.ArrangeChannels(server, []string{news}), "removes": a.Remove(server, alice.last(server).ID),
			"makes a role": role, "takes a role": a.GiveRole(server, a.store.Me(), store.Admin.ID, true), "resets": a.NewKey(server, nil),
		} {
			if err == nil {
				did = append(did, what)
			}
		}
		return did
	}
	if did := tries(carol); len(did) > 0 {
		t.Errorf("Carol %v", did)
	}
	dave.shutdown()
	alice.gives(server, store.Admin.ID, true, bob)
	eventually(t, "Bob is an admin", func() bool { return bob.can(server) == 3 })
	then := time.Now()
	must(0, bob.EditServer(server, "Bob's den", "all of it"))(t)
	added := must(bob.SaveChannel(server, "", "added", "text", nil))(t)
	must(bob.SaveChannel(server, news, "the news", "text", []string{store.Admin.ID}))(t)
	must(0, bob.DeleteChannel(server, old))(t)
	if _, err := bob.SaveChannel(server, old, "old", "text", nil); err == nil {
		t.Error("he changed a channel that is gone")
	}
	must(0, bob.ArrangeChannels(server, []string{added, news, general}))(t)
	must(0, bob.Send(server, news, "hear, hear", "", nil))(t)
	must(0, bob.setPicture(server, store.PartIcon, jpegOf(t, 256, 256), gifOf(t, 120, 400_000)))(t)
	sees := func(a *testApp) bool {
		s := a.state(server)
		return s.Name == "Bob's den" && s.About == "all of it" && slices.Equal(a.channelNames(server), []string{"added", "the news", "general", "Lounge"}) &&
			slices.Equal(a.said(server, news), []string{"hear, hear"}) && slices.Equal(a.texts(server), []string{"welcome"}) &&
			slices.Equal(s.Channels[1].Write, []string{store.Admin.ID}) && s.Channels[2].Write == nil
	}
	eventually(t, "all see it", func() bool { return sees(alice) && sees(bob) && sees(carol) })
	eventually(t, "his icon moves", func() bool {
		_, gif, _ := strings.Cut(carol.state(server).Icon, ".")
		_, err := carol.FetchGIF(gif)
		return err == nil
	})
	if err := carol.Send(server, news, "me too", "", nil); err == nil {
		t.Error("Carol can write there")
	}
	changed := func(a *testApp, at time.Time, entries ...store.Entry) { // someone's app, and everyone hears it
		var forged []store.Signed
		for _, e := range entries {
			forged = append(forged, a.dated(server, at, e))
			at = at.Add(time.Millisecond)
		}
		for _, b := range []*testApp{alice, bob, carol} {
			b.locked(func() { b.accept(b.servers[server], forged, true) })
		}
	}
	changed(carol, time.Now(), store.Entry{Kind: store.KindText, Channel: news, Text: "me too"})
	if alice.notified(func(n NotifyEvent) bool { return n.Text == "me too" }) {
		t.Error("Alice hears of what nobody can see")
	}
	alice.gives(server, store.Admin.ID, false, bob)
	eventually(t, "Bob is out", func() bool { return bob.can(server) == 0 && level(server, alice, bob) && level(server, alice, carol) })
	if did := tries(bob); len(did) > 0 {
		t.Errorf("Bob %v", did)
	}
	boss := store.Roles{List: []store.Role{store.Admin}, Has: map[string][]string{bob.store.Me(): {store.Admin.ID}}}
	for _, at := range []time.Time{then, time.Now(), time.Now().Add(time.Hour)} {
		changed(bob, at, store.Entry{Kind: store.KindServer, Name: "Mine"}, store.Entry{Kind: store.KindChannel, Channel: newID(), Name: "mine", Type: "text"},
			store.Entry{Kind: store.KindChannel, Channel: general, Name: "gone", Type: "text", Off: true}, store.Entry{Kind: store.KindPart, Type: store.PartOrder, Order: []string{general}},
			store.Entry{Kind: store.KindChannel, Channel: general, Name: "general", Type: "text", Write: []string{}}, store.Entry{Kind: store.KindDelete, Target: alice.last(server).ID},
			store.Entry{Kind: store.KindPart, Type: store.PartRoles, Roles: &boss}, store.Entry{Kind: store.KindPart, Type: store.PartAbout, Text: "mine"})
	}
	bob.shutdown()
	dave.start()
	eventually(t, "Dave has it, too", func() bool { return sees(dave) && level(server, alice, dave) })
	for _, a := range []*testApp{alice, carol} {
		if !sees(a) {
			t.Errorf("%s sees %+v", a.me().Name, a.state(server))
		}
	}
}

// Bob deletes what Carol wrote. Her picture leaves everyone's disk, and her app takes it off the node.
// Alice hears of that before she gives him a role for it. Dave is away, and hears of it before he knows
// of the role, or that the phone is Bob's.
func TestDeleteWhatOthersWrote(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol, dave := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol"), startApp(t, "Dave")
	server := den(t, n, alice, bob, carol, dave)
	carol.sendFile(server, randomBytes(store.PieceSize+100))
	everyone := []*testApp{alice, bob, carol, dave}
	for _, a := range everyone {
		eventually(t, "they have it", func() bool { return len(a.texts(server)) == 1 })
		if a != carol {
			a.fetched(server)
		}
		if len(a.kept()) != 1 {
			t.Fatalf("%d files", len(a.kept()))
		}
	}
	message, general := carol.last(server).ID, alice.general(server)
	if err := bob.Remove(server, message); err == nil {
		t.Error("Bob needs no role for it")
	}
	check := func(a *testApp, want int) { // since the page last read them
		t.Helper()
		if texts, files := len(a.texts(server)), len(a.kept()); texts != want || files != want {
			t.Errorf("%s has %d messages and %d files, want %d", a.me().Name, texts, files, want)
		}
		if !a.saw(func(e any) bool { v, ok := e.(MessagesEvent); return ok && v.Channel == general }) {
			t.Errorf("%s still sees what was there before", a.me().Name)
		}
		a.mu.Lock()
		a.events = nil
		a.mu.Unlock()
	}
	dave.shutdown()
	phone := newDevice(t)
	bob.linksTo(phone, n)
	eventually(t, "the phone has it", func() bool { return phone.in(server) && level(server, alice, phone) && level(server, carol, phone) })
	early := bob.dated(server, time.Now(), store.Entry{Kind: store.KindDelete, Target: message})
	alice.locked(func() { alice.accept(alice.servers[server], []store.Signed{early}, true) })
	check(alice, 1)
	mods := must(alice.SaveRole(server, Role{Name: "Mods", Can: []string{store.CanDelete}}))(t)
	check(alice, 1)
	alice.gives(server, mods, true, bob)
	check(alice, 0)
	eventually(t, "Bob may", func() bool { return phone.can(server) == 1 })
	must(0, phone.Remove(server, message))(t)
	for _, a := range []*testApp{alice, bob, carol} {
		eventually(t, "it's gone", func() bool { return len(a.texts(server)) == 0 && len(a.kept()) == 0 })
	}
	eventually(t, "it's gone from the node", func() bool { return nodePieces(t, n, `SELECT count(*) FROM pieces`) == 0 })

	n.stop()
	dave.start()
	every := make([]byte, 256)
	for i := range every {
		every[i] = byte(i)
	}
	var ids []string
	for _, some := range must(carol.store.IDs(server, every))(t) {
		ids = append(ids, some...)
	}
	// Not what Bob did before he had the role. That may have come from Alice by now.
	entries := slices.DeleteFunc(must(carol.store.Entries(server, ids, 1<<30))(t), func(e store.Signed) bool { return bytes.Equal(e.Sig, early.Sig) })
	for i, kind := range []string{store.KindDelete, store.KindPart, store.KindProfile} {
		dave.locked(func() {
			dave.accept(dave.servers[server], slices.DeleteFunc(slices.Clone(entries), func(e store.Signed) bool {
				return !bytes.Contains(e.Body, []byte(`"kind":"`+kind+`"`))
			}), false)
		})
		check(dave, []int{1, 1, 0}[i])
	}
}

// The owner changes roles, and everyone sees that. A role that goes is taken from everyone, and so
// are those of someone who is removed.
func TestRoles(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	alice, bob, carol := startApp(t, "Alice"), startApp(t, "Bob"), startApp(t, "Carol")
	server := den(t, n, alice, bob, carol)
	looks := func(a *testApp) (out []string) {
		s := a.state(server)
		for _, r := range s.Roles {
			line := r.Name + " " + r.Colour + ":"
			for _, m := range s.Members {
				if slices.Contains(m.Roles, r.ID) {
					line += " " + m.Name
				}
			}
			out = append(out, line)
		}
		return out
	}
	check := func(want ...string) {
		t.Helper()
		for _, a := range []*testApp{alice, carol} {
			eventually(t, a.me().Name+" sees that", func() bool { return slices.Equal(looks(a), want) })
		}
	}
	check("Admin amber:")
	crew := must(alice.SaveRole(server, Role{Name: "  The   Crew ", Colour: "blue"}))(t)
	band := must(alice.SaveRole(server, Role{Name: "Band", Colour: "green"}))(t)
	alice.gives(server, crew, true, bob)
	before := must(alice.store.Digest(server))(t)
	alice.gives(server, crew, true, bob) // clicked twice
	if !bytes.Equal(must(alice.store.Digest(server))(t), before) {
		t.Error("she wrote something, and nothing is different")
	}
	alice.gives(server, crew, true, carol)
	alice.gives(server, band, true, bob)
	alice.gives(server, store.Admin.ID, true, bob)
	check("Admin amber: Bob", "The Crew blue: Bob Carol", "Band green: Bob")
	if err := errors.Join(alice.ArrangeRoles(server, []string{band, "gone", crew}), alice.DeleteRole(server, store.Admin.ID)); err != nil {
		t.Fatal(err)
	}
	must(alice.SaveRole(server, Role{ID: crew, Name: "Crew", Colour: "pink"}))(t)
	alice.gives(server, crew, false, carol)
	check("Band green: Bob", "Crew pink: Bob")
	if _, err := alice.SaveRole(server, Role{ID: store.Admin.ID, Name: "Admin"}); err == nil {
		t.Error("she changed a role that she had deleted on another device")
	}
	if err := alice.NewKey(server, []string{bob.store.Me(), alice.store.Me()}); err == nil {
		t.Error("she removed herself")
	}
	check("Band green: Bob", "Crew pink: Bob")
	if has := must(alice.store.Roles(server))(t).Has; len(has) != 1 || len(has[bob.store.Me()]) != 2 {
		t.Errorf("they have %v", has)
	}
	if err := alice.NewKey(server, []string{bob.store.Me()}); err != nil {
		t.Fatal(err)
	}
	check("Band green:", "Crew pink:")
	eventually(t, "Bob has none any more", func() bool { return len(must(carol.store.Roles(server))(t).Has) == 0 })
	n.stop()
	eventually(t, "the node is gone", func() bool { return !alice.state(server).Online })
	if err := alice.DeleteRole(server, crew); err == nil {
		t.Error("she can't know what others did")
	}
}
