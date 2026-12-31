package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/store"
)

// newDevice is an app where nobody has picked a name yet.
func newDevice(t *testing.T) *testApp {
	t.Helper()
	a := &testApp{t: t, dir: t.TempDir()}
	a.start()
	t.Cleanup(func() {
		if a.App != nil {
			a.App.Close()
		}
	})
	return a
}

// linked returns the newest event about adding a device.
func (a *testApp) linked() (last LinkEvent) {
	a.saw(func(e any) bool {
		if v, ok := e.(LinkEvent); ok {
			last = v
		}
		return false
	})
	return last
}

// offers returns a code of someone who only uses the given node, or none of their own.
func (a *testApp) offers(n *testNode) string {
	a.t.Helper()
	if n != nil {
		if err := a.AddNode(n.addr); err != nil {
			a.t.Fatal(err)
		}
	}
	return must(a.OfferLink())(a.t)
}

// linksTo makes b another device of a's person, the way people do.
func (a *testApp) linksTo(b *testApp, n *testNode) {
	a.t.Helper()
	name := must(a.store.Name())(a.t)
	if err := b.LinkTo(a.offers(n)); err != nil {
		a.t.Fatal(err)
	}
	eventually(a.t, "the new device asks", func() bool { return b.linked().Asks == name })
	if err := b.AcceptLink(); err != nil {
		a.t.Fatal(err)
	}
	eventually(a.t, "the old device asks", func() bool { return a.linked().Asks == deviceName() })
	if err := a.AcceptLink(); err != nil {
		a.t.Fatal(err)
	}
	eventually(a.t, "it is linked", func() bool { return b.linked().Done && b.store.Me() == a.store.Me() })
}

func (a *testApp) in(server string) bool { return a.state(server).ID != "" }

func (a *testApp) me() Me {
	a.t.Helper()
	return *must(a.GetState())(a.t).Me
}

// Alice has servers, chats, notes and a picture on her computer, some of it from before 0.9. She
// links a new phone with the code, and it has all of that. Whatever she then does on one of them
// happens on both.
func TestLink(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, bob := startApp(t, "Alice"), newDevice(t), startApp(t, "Bob")
	notes := desk.oldChat(desk.id.Key(), "", "buy milk")
	unheard := desk.oldChat(must(identity.Load(t.TempDir()))(t).Key(), n.addr, "are you there?") // whoever that is, they haven't updated yet
	desk.shutdown()
	desk.start()
	server := den(t, n, desk, bob)
	desk.say(server, "hello")
	picture := base64.StdEncoding.EncodeToString(jpegOf(t, 32, 32))
	if err := desk.SetPicture("picture", picture, ""); err != nil {
		t.Fatal(err)
	}
	chat := must(desk.OpenChat(bob.id.Key()))(t)
	desk.write(chat, "psst")
	list := randomBytes(300_000)
	if err := desk.Send(notes, store.ChatChannel, "", "", []string{desk.upload(notes, "list.bin", "application/octet-stream", list)}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob has the chat", func() bool { return slices.Equal(bob.chatTexts(chat), []string{"psst"}) })

	desk.linksTo(phone, n)
	eventually(t, "the phone has it all", func() bool {
		return slices.Equal(phone.texts(server), []string{"hello"}) && slices.Equal(phone.chatTexts(chat), []string{"psst"}) &&
			slices.Equal(phone.chatTexts(notes), []string{"buy milk", ""}) && slices.Equal(phone.chatTexts(unheard), []string{"are you there?"}) &&
			phone.state(server).Owner
	})
	message := must(phone.Messages(notes, store.ChatChannel, "", 1))(t)[0]
	eventually(t, "it gets the file", func() bool { _, err := phone.FetchFile(notes, message.ID, 0, true); return err == nil })
	if got := phone.get(notes, message.Files[0].ID, message.Files[0].Type); !bytes.Equal(got.Body.Bytes(), list) {
		t.Error("the file changed")
	}
	if desk.keyOf(notes).N != 1 {
		t.Error("the notes still have the key that came from hers")
	}
	eventually(t, "both show the same", func() bool {
		on, off := desk.me(), phone.me()
		return on.Name == "Alice" && off.Name == "Alice" && on.Profile == off.Profile && on.Profile.Picture != "" &&
			slices.Equal(on.Devices, off.Devices) && len(on.Devices) == 2 && on.Devices[1] == Device{phone.id.Key(), deviceName(), desk.id.Key()}
	})
	eventually(t, "Bob sees one Alice", func() bool { return len(bob.state(server).Members) == 2 && bob.knowsDevice(server, phone) })

	// From now on they go together.
	other := must(phone.CreateServer("Boats", n.addr))(t)
	eventually(t, "a new server", func() bool { return desk.general(other) != "" && desk.state(other).Owner })
	desk.write(notes, "and bread")
	eventually(t, "a note", func() bool { return slices.Contains(phone.chatTexts(notes), "and bread") })
	if err := phone.SetName("Alicia"); err != nil {
		t.Fatal(err)
	}
	if err := phone.SetPicture("picture", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := phone.SetAbout("likes trains"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a new name and profile", func() bool { return desk.me().Name == "Alicia" && desk.me().Profile == Profile{About: "likes trains"} })
	desk.newKey(server)
	eventually(t, "a new key", func() bool { return same(server, desk, phone, bob) })
	phone.shutdown()
	if err := desk.LeaveServer(other); err != nil {
		t.Fatal(err)
	}
	third := must(desk.CreateServer("Trains", n.addr))(t)
	eventually(t, "all is told", func() bool { return desk.sent(notes) && desk.sent(third) && desk.informed() })
	desk.shutdown()
	phone.start()
	eventually(t, "it does what the other did", func() bool { return !phone.in(other) && phone.general(third) != "" })
}

// knowsDevice tells whether a knows whose device b is, and could seal something for it.
func (a *testApp) knowsDevice(server string, b *testApp) bool {
	a.t.Helper()
	return must(a.store.Seals(store.Server{ID: server, Peer: b.store.Me()}))(a.t)[b.id.Key()] != nil
}

// Only someone with the code gets in, and only if a person agrees on both sides.
func TestLinkNeedsBoth(t *testing.T) {
	n := startNode(t, "")
	desk, phone, thief := startApp(t, "Alice"), newDevice(t), newDevice(t)
	code := desk.offers(n)
	for _, wrong := range []string{"hello", "", "K7QM2-XH4R", code[:11]} { // the last has no node
		if err := phone.LinkTo(wrong); err == nil {
			t.Errorf("%q leads somewhere", wrong)
		}
	}
	if err := phone.LinkTo("AAAAA-AAAAA" + code[11:]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if phone.linked() != (LinkEvent{}) || desk.linked() != (LinkEvent{}) {
		t.Error("a wrong code led somewhere")
	}
	// However someone types it.
	if err := phone.LinkTo(" " + strings.ToLower(strings.NewReplacer("-", " ", "O", "0").Replace(code))); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it asks", func() bool { return phone.linked().Asks == "Alice" })
	if err := phone.AcceptLink(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the desk asks too", func() bool { return desk.linked().Asks == deviceName() })
	desk.CancelLink()
	eventually(t, "the phone hears the answer", func() bool { return strings.Contains(phone.linked().Reason, "said no") })
	if err := desk.AcceptLink(); err == nil || phone.store.Me() != phone.id.Key() || len(desk.me().Devices) > 1 {
		t.Errorf("it was added all the same: %v", err)
	}
	gift := must(json.Marshal(must(desk.store.Invite(must(desk.shareNotes())(t)))(t)))(t)
	gift = must(identity.SealFor(phone.id.SealKey(), giftContext, gift))(t)
	phone.locked(func() {
		if err := phone.belong(linkPacket{Person: desk.id.Key(), Name: "Alice"}, gift); err == nil || phone.store.Me() != phone.id.Key() || len(must(phone.store.Servers())(t)) > 0 {
			t.Errorf("it isn't on her list, and still is hers: %v", err)
		}
	})

	// Someone read the next code as well, and is first.
	code = desk.offers(n)
	if err := thief.LinkTo(code); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the thief is there", func() bool { return thief.linked().Asks == "Alice" })
	if err := phone.LinkTo(code); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both notice", func() bool {
		return strings.Contains(desk.linked().Reason, "someone else") && strings.Contains(phone.linked().Reason, "someone else")
	})
	if err := startApp(t, "Bob").LinkTo(code); err == nil || !strings.Contains(err.Error(), "delete") {
		t.Errorf("Bob would lose who he is: %v", err)
	}
}

// Most people have no node of their own. Their codes are short, and their devices meet on the
// official one, where the notes go as well.
func TestLinkWithoutOwnNode(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	publicNodes = []string{n.addr}
	t.Cleanup(func() { publicNodes = nil }) // once the apps have stopped
	desk, phone := startApp(t, "Alice"), newDevice(t)
	if code := desk.offers(nil); len(code) != codeSize+1 {
		t.Errorf("%q takes long to type", code)
	}
	desk.linksTo(phone, nil)
	notes := must(desk.OpenChat(desk.id.Key()))(t)
	desk.write(notes, "buy milk")
	eventually(t, "the phone has the notes", func() bool {
		return desk.isOn(notes, n) && phone.isOn(notes, n) && slices.Equal(phone.chatTexts(notes), []string{"buy milk"})
	})
}

// The phone misses the answer, and gets it with the next code. Then the node of its notes is
// gone, and adding one more device puts them on another.
func TestLinkAgain(t *testing.T) {
	quickly(t)
	n, next := startNode(t, ""), startNode(t, "")
	desk, phone, tablet, bob := startApp(t, "Alice"), newDevice(t), newDevice(t), startApp(t, "Bob")
	server := den(t, n, desk, bob)
	if err := phone.LinkTo(desk.offers(n)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it asks", func() bool { return phone.linked().Asks == "Alice" })
	if err := phone.AcceptLink(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the desk asks too", func() bool { return desk.linked().Asks != "" })
	phone.shutdown()
	if err := desk.AcceptLink(); err != nil {
		t.Fatal(err)
	}
	phone.start()
	desk.linksTo(phone, n)
	eventually(t, "the phone is there", func() bool { return phone.general(server) != "" && len(phone.me().Devices) == 2 })

	notes := must(desk.OpenChat(desk.id.Key()))(t)
	desk.move(server, next)
	eventually(t, "the notes came along", func() bool {
		return desk.isOn(notes, next) && phone.isOn(notes, next) && phone.isOn(server, next) && bob.isOn(server, next)
	})
	next.stop()
	eventually(t, "that node is gone", func() bool { return !desk.state(notes).Online && !phone.state(notes).Online })
	desk.linksTo(tablet, n)
	eventually(t, "they are on the other one", func() bool { return desk.isOn(notes, n) && tablet.isOn(notes, n) && len(tablet.me().Devices) == 3 })
}

// Bob has three devices, and removes the phone while it's off. It locks itself when it finds
// that out, and the tablet stays although the phone added it. Once everything on the phone is
// deleted, it can come back. Then he removes both. What he wrote there stays.
func TestRemovingDevices(t *testing.T) {
	quickly(t)
	renewWithin = 1 // whoever hears of a removal but not of the new keys makes some, too
	n := startNode(t, "")
	desk, phone, tablet, alice := startApp(t, "Bob"), newDevice(t), newDevice(t), startApp(t, "Alice")
	old, server := den(t, n, desk), den(t, n, desk, alice)
	own := []string{den(t, n, desk), den(t, n, desk)}
	desk.linksTo(phone, n)
	phone.linksTo(tablet, n)
	notes := must(desk.OpenChat(desk.id.Key()))(t)
	eventually(t, "all are there", func() bool {
		return same(server, desk, phone, tablet, alice) && same(old, desk, phone, tablet) && same(own[0], desk, phone, tablet) && same(own[1], desk, phone, tablet)
	})
	// Only a thief would say these, and nobody goes along: to leave the notes, and that two servers
	// have other keys. One isn't signed, and the other leaves no higher number for the next.
	now, far := time.Now(), time.Now().AddDate(1, 0, 0).UnixMilli()
	keys := []invite.Key{{N: 5, At: 5, Secret: invite.NewSecret()}, must(invite.NewKey(phone.id, own[1], desk.id.Key(), int(far), far))(t)}
	phone.locked(func() {
		phone.share("server/"+notes, left)
		for i, key := range keys {
			inv := must(phone.store.Invite(own[i]))(t)
			inv.Key = &key
			phone.share("server/"+own[i], string(must(json.Marshal(inv))(t)))
		}
	})
	if err := phone.LeaveServer(old); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the others know", func() bool { return !desk.in(old) && !tablet.in(old) && alice.knowsDevice(server, phone) })
	ahead := phone.dated(server, now.Add(time.Hour), store.Entry{Kind: store.KindText, Channel: phone.general(server), Text: "from the phone"}) // its clock is wrong
	for _, a := range []*testApp{phone, tablet, desk, alice} {
		a.locked(func() { a.accept(a.servers[server], []store.Signed{ahead}, false) })
	}
	moves := phone.dated(own[0], now, store.Entry{Kind: store.KindNode, Nodes: []string{"localhost:9"}})
	was, gone := desk.keyOf(notes).N, phone.id.Key()
	phone.shutdown()
	list := must(desk.store.Own())(t)
	list.Merge([]identity.Link{desk.id.Change(list, identity.Link{At: now.UnixMilli(), Remove: gone})})
	tablet.locked(func() { tablet.relisted(list) })
	if len(tablet.me().Devices) != 3 {
		t.Error("the tablet heard of it in a server, and makes new keys before the desk has told it about those")
	}

	if err := desk.RemoveDevices([]string{gone}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "everything has a new key", func() bool {
		for _, id := range own {
			if key := desk.keyOf(id); key.N == 0 || key.N >= 5 || !same(id, desk, tablet) {
				return false
			}
		}
		return desk.keyOf(notes).N > was && desk.keyOf(server).N > 0 && same(notes, desk, tablet) && same(server, desk, tablet, alice) && desk.informed()
	})
	desk.write(notes, "xylophone")
	eventually(t, "the tablet goes on", func() bool {
		return slices.Contains(tablet.chatTexts(notes), "xylophone") && len(tablet.me().Devices) == 2
	})
	desk.locked(func() { desk.accept(desk.servers[own[0]], []store.Signed{moves}, false) })
	if desk.in(old) || tablet.in(old) || !desk.isOn(own[0], n) {
		t.Error("they are back in the server that he left on the phone, or went where a thief says")
	}
	if got := alice.texts(server); !slices.Equal(got, []string{"from the phone"}) {
		t.Errorf("what he wrote on the phone is gone: %q", got)
	}
	phone.start()
	locked := func(a *testApp) bool { return a.me().Removed && !a.in(server) && a.LeaveServer(server) != nil }
	eventually(t, "the phone is locked", func() bool { return locked(phone) })
	phone.shutdown()
	phone.start()
	if !locked(phone) || phone.onDisk("xylophone") > 0 {
		t.Error("the phone isn't locked after a restart, or has what came later")
	}

	again := 0
	phone.StartOver = func() { again++ }
	if err := phone.Erase(); err != nil {
		t.Fatal(err)
	}
	phone.shutdown()
	phone.start()
	if left := phone.onDisk("from the phone"); again != 1 || left > 0 || phone.id.Key() == gone || must(phone.GetState())(t).Me != nil {
		t.Errorf("started over %d times, and the text is still there %d times", again, left)
	}
	alice.say(server, "hi")
	tablet.linksTo(phone, n)
	tablet.say(server, "from the tablet")
	eventually(t, "it's a new one", func() bool { return len(desk.me().Devices) == 3 && len(phone.texts(server)) == 3 })
	for _, c := range phone.state(server).Channels {
		if c.Unread > 0 {
			t.Error("what Alice wrote before is new for him")
		}
	}
	servers := func(a *testApp) (ids []string) {
		for _, s := range must(a.GetState())(t).Servers {
			if s.Peer == "" {
				ids = append(ids, s.ID)
			}
		}
		return ids
	}
	if want, got := servers(desk), servers(phone); len(want) != 3 || !slices.Equal(got, want) {
		t.Errorf("the servers are in another order: %q, want %q", got, want)
	}
	if err := desk.RemoveDevices([]string{tablet.id.Key(), phone.id.Key()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both are out", func() bool { return locked(tablet) && locked(phone) && len(desk.me().Devices) == 1 })
	if got := alice.texts(server); len(got) != 3 {
		t.Errorf("Alice only has %q", got)
	}
}

// Someone talked Bob into adding a device. It can't take over at once, and so it adds more than
// Bob can remove one by one. He throws them all out. Another one was there for days, and those that
// it added removed each other, until the list hardly fitted into an entry.
func TestStrangersDevice(t *testing.T) {
	n := startNode(t, "")
	desk, his := startApp(t, "Bob"), newDevice(t)
	desk.linksTo(his, n)
	notes := must(his.OpenChat(his.store.Me()))(t)
	eventually(t, "it is connected", func() bool { return his.state(notes).Online })
	if err := his.RemoveDevices([]string{desk.id.Key()}); err == nil || !strings.Contains(err.Error(), "tomorrow") {
		t.Errorf("removing at once: %v", err)
	}
	all := []string{his.id.Key()}
	for range 25 {
		id := must(identity.Load(t.TempDir()))(t)
		his.locked(func() { must(his.relist(identity.Link{Add: id.Key(), Yes: id.Join(his.store.Me())}))(t) })
		all = append(all, id.Key())
	}
	his.locked(his.showProfile)
	eventually(t, "Bob sees them", func() bool { return len(desk.me().Devices) == 27 })
	desk.locked(func() {
		if _, err := desk.addDevice(notes, linkPacket{}); err == nil || !strings.Contains(err.Error(), "ten devices") {
			t.Errorf("one more: %v", err)
		}
	})
	if err := desk.RemoveDevices(all); err != nil {
		t.Fatal(err)
	}
	eventually(t, "they are out", func() bool { return his.me().Removed && len(desk.me().Devices) == 1 })

	list, before := must(desk.store.Own())(t), time.Now().AddDate(0, 0, -7).UnixMilli()
	short := len(list.Links)
	add := func(by *identity.Identity) *identity.Identity {
		id := must(identity.Load(t.TempDir()))(t)
		list.Links = append(list.Links, by.Change(list, identity.Link{At: before, Add: id.Key(), Yes: id.Join(list.Person)}))
		return id
	}
	phone, last := add(desk.id), []*identity.Identity{}
	for len(must(json.Marshal(list))(t)) <= 96<<10 {
		id := add(phone)
		for _, other := range last {
			list.Links = append(list.Links, id.Change(list, identity.Link{At: time.Now().UnixMilli(), Remove: other.Key()}))
		}
		last = append(last, id)[max(0, len(last)-6):]
	}
	desk.locked(func() {
		if err := desk.store.Learn(list); err != nil {
			t.Fatal(err)
		}
		desk.renew() // with keys that go by all of that
	})
	on, _ := must(desk.store.Own())(t).Devices()
	if err := desk.RemoveDevices(on[1:]); err != nil {
		t.Fatal(err)
	}
	if got := must(desk.store.Own())(t); len(got.Links) != short+2 {
		t.Errorf("the list still has %d links", len(got.Links))
	}
}

// A thief has Bob's phone, and uses up all the devices that Bob can ever add. For that he only needs
// one of his own, again and again with other dates. Once Bob removed both, there is room again.
func TestNoRoomForDevices(t *testing.T) {
	quickly(t)
	n := startNode(t, "")
	desk, phone, next := startApp(t, "Bob"), newDevice(t), newDevice(t)
	desk.linksTo(phone, n)
	list, now := must(desk.store.Own())(t), time.Now().UnixMilli()
	old, his := must(identity.Load(t.TempDir()))(t), must(identity.Load(t.TempDir()))(t)
	says := func(by *identity.Identity, link identity.Link) {
		list.Links = append(list.Links, by.Change(list, link))
	}
	says(desk.id, identity.Link{At: now, Add: old.Key(), Yes: old.Join(list.Person)})
	says(phone.id, identity.Link{At: now, Remove: old.Key()}) // by Bob, and that has to stay
	for i := range int64(60) {
		says(phone.id, identity.Link{At: now + i, Add: his.Key(), Yes: his.Join(list.Person)})
	}
	desk.locked(func() {
		if err := desk.store.Learn(list); err != nil {
			t.Fatal(err)
		}
	})
	if err := desk.RemoveDevices([]string{phone.id.Key(), his.Key()}); err != nil {
		t.Fatal(err)
	}
	desk.linksTo(next, n)
	if got := desk.me().Devices; len(got) != 2 {
		t.Errorf("he has %+v", got)
	}
}

// Two people write to Bob for the first time. He answers one on his phone, and doesn't want to
// hear from the other. His desk goes along, also if it only finds the request afterwards.
func TestRequestsOnTwoDevices(t *testing.T) {
	quickly(t)
	n, notes := startNode(t, ""), startNode(t, "")
	alice, carol, desk, phone := startApp(t, "Alice"), startApp(t, "Carol"), startApp(t, "Bob"), newDevice(t)
	server := den(t, n, alice, carol, desk)
	desk.linksTo(phone, notes)
	var chats []string
	for _, a := range []*testApp{alice, carol} {
		eventually(t, "both can be reached", func() bool { return a.knowsDevice(server, phone) })
		chats = append(chats, must(a.OpenChat(desk.id.Key()))(t))
	}
	silent := func() {
		t.Helper()
		desk.locked(func() {
			desk.shareNews()
			if _, said, err := desk.store.Said(); err != nil || said["server/"+chats[0]] != "" {
				t.Errorf("the desk says that he took it: %v", err)
			}
		})
	}
	must(desk.OpenChat(alice.id.Key()))(t) // he only had a look
	silent()
	alice.write(chats[0], "hi")
	eventually(t, "both hear", func() bool { return desk.state(chats[0]).Request && phone.state(chats[0]).Request })
	silent()
	phone.write(chats[0], "hi Alice")
	eventually(t, "the desk takes it too", func() bool {
		return !desk.state(chats[0]).Request && slices.Contains(desk.chatTexts(chats[0]), "hi Alice")
	})
	if unread := desk.state(chats[0]).Channels[0].Unread; unread != 0 {
		t.Errorf("%d unread, but he answered on his phone", unread)
	}
	phone.locked(func() { // the desk could have said that before it knew
		if err := phone.goAlong(chats[0], declined); err != nil || phone.servers[chats[0]] == nil {
			t.Errorf("what he wrote to Alice is gone: %v", err)
		}
	})

	desk.shutdown()
	carol.write(chats[1], "hello?")
	eventually(t, "the phone hears", func() bool { return phone.state(chats[1]).Request })
	if err := phone.DeclineChat(chats[1]); err != nil {
		t.Fatal(err)
	}
	eventually(t, "that is told", func() bool { return phone.sent(must(phone.OpenChat(phone.store.Me()))(t)) })
	n.stop()
	desk.start()
	eventually(t, "the desk knows", func() bool {
		_, said, err := desk.store.Said()
		return err == nil && said["server/"+chats[1]] == declined
	})
	n.start()
	eventually(t, "it is back in the server", func() bool { return desk.state(server).Online })
	if desk.in(chats[1]) || phone.in(chats[1]) {
		t.Error("she is back")
	}
}

// Bob is in a call at his desk and joins one on his phone, in the same server or in another. The
// desk leaves, and the other way round.
func TestCallOnTwoDevices(t *testing.T) {
	n := callNode(t)
	desk, phone, alice := startApp(t, "Bob"), newDevice(t), startApp(t, "Alice")
	one, two := den(t, n, desk, alice), den(t, n, desk, alice)
	desk.linksTo(phone, n)
	eventually(t, "they know each other everywhere", func() bool {
		return desk.knowsDevice(one, phone) && desk.knowsDevice(two, phone) && phone.knowsDevice(one, desk) && phone.knowsDevice(two, desk)
	})
	join := func(a *testApp, server string) {
		t.Helper()
		channels := desk.state(server).Channels
		must(a.CallJoin(server, channels[slices.IndexFunc(channels, func(c Channel) bool { return c.Kind == "voice" })].ID))(t)
	}
	in := func(a *testApp) (server string) { a.locked(func() { server = a.call }); return server }
	join(desk, one)
	join(alice, one)
	for _, a := range []*testApp{desk, phone} {
		eventually(t, "both are in", func() bool { c := a.state(one).Calls; return len(c) == 1 && len(c[0].Participants) == 2 })
	}
	if in(desk) != one {
		t.Fatal("it left for someone else")
	}
	for i, server := range []string{one, two, one} {
		on, off := phone, desk
		if i == 1 {
			on, off = desk, phone
		}
		join(on, server)
		eventually(t, "the other device leaves", func() bool { return in(off) == "" && in(on) == server })
		if !off.saw(func(e any) bool { v, ok := e.(CallEvent); return ok && strings.Contains(v.Reason, "another device") }) {
			t.Error("it doesn't say why")
		}
	}
}

// Alice writes to Bob on a node that he doesn't use. He accepts that on one device, and the other goes along.
func TestAcceptOnOneDevice(t *testing.T) {
	quickly(t)
	n, far := startNode(t, ""), startNode(t, "")
	alice, desk, phone := startApp(t, "Alice"), startApp(t, "Bob"), newDevice(t)
	server := den(t, n, alice, desk)
	desk.linksTo(phone, n)
	eventually(t, "both can be reached", func() bool { return alice.knowsDevice(server, desk) && alice.knowsDevice(server, phone) })
	chat := must(alice.OpenChat(desk.id.Key()))(t)
	alice.locked(func() { must(0, alice.moveChat(alice.servers[chat], far.addr))(t) })
	alice.write(chat, "hi")
	eventually(t, "both are asked", func() bool { return desk.state(chat).Asks == far.addr && phone.state(chat).Asks == far.addr })
	desk.locked(desk.shareNews) // there's nothing to say about it yet
	must(0, desk.AcceptChat(chat))(t)
	eventually(t, "the phone has it, too", func() bool { return !phone.state(chat).Request && slices.Equal(phone.chatTexts(chat), []string{"hi"}) })
}
