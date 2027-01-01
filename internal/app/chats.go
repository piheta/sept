package app

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// A private chat is a server of two, see package store. Whoever writes first puts
// it on the node of a server the two share, and knocks there: with an invite that only
// the other can open. The node stores the knock, so it reaches them whenever they come,
// and while we see them online we knock again, directly to them, until they show up in
// the chat.
//
// A knock names the node, so anyone we share a server with could make our app
// connect anywhere, and show their node where we are. So a chat that someone
// else put on a node we don't use waits until we accept it, see addressFor.

// chatKnock is for the other person of a private chat. It has an invite to that, and a box for
// each of their devices with the code to open it. Nobody else can tell whom it is for.
type chatKnock struct {
	Invite []byte   `json:"invite"`
	Boxes  [][]byte `json:"boxes"`
}

const knockContext = "sept-knock-v2"

// chatWith returns our private chat with someone, if there is one. Expects a.mu.
func (a *App) chatWith(key string) *server {
	for _, s := range a.servers {
		if s.Peer == key {
			return s
		}
	}
	return nil
}

// OpenChat returns the private chat with someone, and starts one if there is
// none. It goes on the node of a server we share with them, preferably one where
// they are online. They only hear of it once we write something.
//
// Our own key opens our notes, which only our devices have.
func (a *App) OpenChat(key string) (string, error) {
	if !identity.ValidKey(key) {
		return "", errors.New("that isn't someone's key")
	}
	shared, err := a.store.Shared(key)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.chatWith(key); s != nil {
		return s.ID, nil
	}
	var node, knock string
	if key != a.store.Me() {
		var via *server
		for _, id := range shared {
			if s := a.servers[id]; s != nil && (via == nil || (a.onNode(s, key) && !a.onNode(via, key))) {
				via = s
			}
		}
		if via == nil {
			return "", errors.New("you can only write to people you share a server with")
		}
		node, knock = via.Node, via.ID
	}
	id, err := a.store.AddChat(key, node, knock)
	if err == nil {
		err = a.attach(id)
	}
	if err != nil {
		return "", err
	}
	a.touch()
	return id, nil
}

// bare tells whether there is nothing to read in a chat. Whoever clicks on a name starts one, so
// nobody else hears of those, not even our other devices. Expects a.mu.
func (a *App) bare(s *server) bool {
	if s.Peer == "" || a.notes(s) || s.Knock == "" { // or the other person knows of it
		return false
	}
	latest, err := a.store.Latest(s.ID)
	return err != nil || latest == 0
}

// notes tells whether s is our chat with ourselves, and alone whether that is only on this device.
func (a *App) notes(s *server) bool { return s.Peer == a.store.Me() }
func (a *App) alone(s *server) bool { return a.notes(s) && s.Node == "" }

// AcceptChat answers a chat that someone else started, or agrees to the node that
// they use for it.
func (a *App) AcceptChat(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	if s.Offer != "" {
		return a.moveChat(s, s.Offer)
	}
	if err := a.admit(s); err != nil {
		return err
	}
	a.touch()
	return nil
}

// admit makes a request a chat like any other, and connects it if it waited for
// that. Expects a.mu.
func (a *App) admit(s *server) error {
	if err := a.store.Accept(s.ID); err != nil {
		return err
	}
	s.Request = false
	if s.waits() {
		s.link = a.linkTo(a.addressFor(s.Server))
		a.enter(s)
	}
	a.shareServer(s)
	return nil
}

// addressFor returns the address to connect to for a server or chat, or "" for a
// server we are out of, or a request on a node that we don't use. The official one
// counts as used, unless we only want nodes of our own. A chat uses the address of a
// server that the two share on its node, as only servers hear of a new token, or that
// of our own node. That address is never stored in the chat: its Node goes into
// knocks, and what we know about a node is nothing to tell others.
func (a *App) addressFor(v store.Server) string {
	if v.Out() {
		return ""
	}
	if v.Peer == "" {
		return v.Node
	}
	shared, err := a.store.Shared(v.Peer)
	if err != nil {
		slog.Error("read servers", "error", err)
	}
	for _, id := range shared {
		if s, err := a.store.Server(id); err == nil && hostOf(s.Node) == hostOf(v.Node) {
			return s.Node
		}
	}
	own, err := a.store.Nodes()
	if err != nil {
		slog.Error("read nodes", "error", err)
	}
	if i := indexOf(own.List, hostOf(v.Node)); i >= 0 {
		return own.List[i]
	}
	if v.Request && !slices.Contains(others(own), v.Node) {
		return ""
	}
	return v.Node
}

// waits tells whether a chat only connects once we accept it. It has a link that
// never does, like our notes and servers that we are out of.
func (s *server) waits() bool { return s.Peer != "" && s.Node != "" && s.link.cancel == nil }

// asks is the node that a chat connects to only if we accept that, or "".
func (s *server) asks() string {
	if s.waits() {
		return hostOf(s.Node)
	}
	return hostOf(s.Offer)
}

// moveChat puts a chat on another node. Expects a.mu.
func (a *App) moveChat(chat *server, node string) error {
	if err := a.store.MoveChat(chat.ID, node); err != nil {
		return err
	}
	a.follow(chat, false)
	a.shareServer(chat)
	a.reachOut(chat) // if someone still has to hear of it
	return nil
}

// setOffer notes the node that the other person uses for a chat. Expects a.mu.
func (a *App) setOffer(chat *server, node string) error {
	if chat.Offer == node {
		return nil
	}
	if err := a.store.SetOffer(chat.ID, node); err != nil {
		return err
	}
	chat.Offer = node
	a.touch()
	return nil
}

// DeclineChat forgets a chat that someone else started, and what they say there
// from now on. Writing to them undoes that.
func (a *App) DeclineChat(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(id)
	if err != nil {
		return err
	}
	if s.Peer == "" || !s.Request {
		return errors.New("that isn't a message request")
	}
	a.share("server/"+id, declined)
	return a.decline(s)
}

// decline does that on this device. Expects a.mu.
func (a *App) decline(s *server) error {
	if err := a.store.Decline(s.ID); err != nil {
		return err
	}
	a.drop(s)
	return nil
}

// reachOut knocks wherever the other person of a chat can hear it: stored on the node of the
// server we chose for that, until they know, and directly to those of their devices that are
// online, but not in the chat. They may have lost their way to it, too, as may our own devices
// to our notes. Only once there is something to read. Expects a.mu.
func (a *App) reachOut(chat *server) {
	if chat.Peer == "" || a.alone(chat) || a.bare(chat) || chat.Key.N == 0 || chat.holds() { // or it gets its first key soon, see renew
		return
	}
	seals, err := a.store.Seals(chat.Server) // only those devices can read it
	if err != nil {
		slog.Error("read whom to knock for", "error", err)
		return
	}
	knock := func(s *server, to string, ref int64) {
		p, err := a.knockFor(chat, seals)
		if err != nil {
			slog.Error("knock", "error", err)
			return
		}
		a.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), To: to, Data: s.seal(p), Keep: ref != 0, Ref: ref})
	}
	if via := a.servers[chat.Knock]; via != nil && !chat.Knocked && via.caughtUp {
		a.knockRef--
		a.knocks[a.knockRef] = chat.ID
		knock(via, via.link.session, a.knockRef) // nobody gets it right away, but from the backlog
	}
	there := slices.Collect(maps.Values(chat.present))
	for _, s := range a.servers {
		if s.Peer != "" || chat.Knock == "" && !chat.caughtUp {
			continue
		}
		for session, device := range s.present {
			about := chat.keys.Room() + s.keys.Room() + session // in a room that they were just leaving, they don't hear it
			if seals[device] != nil && !chat.told[about] && !slices.Contains(there, device) {
				chat.told[about] = true
				knock(s, session, 0)
			}
		}
	}
}

func (a *App) knockFor(chat *server, seals map[string][]byte) (packet, error) {
	inv, err := a.store.Invite(chat.ID)
	inv.Peer = a.store.Me() // for them it's with us
	data, err2 := json.Marshal(inv)
	return packet{Knock: sealKnock(data, seals)}, errors.Join(err, err2)
}

func sealKnock(inv []byte, seals map[string][]byte) *chatKnock {
	code := rand.Text()
	k := &chatKnock{Invite: invite.Box(code).Seal(inv)}
	for _, seal := range seals {
		if box, err := identity.SealFor(seal, knockContext, []byte(code)); err == nil {
			k.Boxes = append(k.Boxes, box)
		}
	}
	return k
}

// knockStored handles the node's confirmation of a knock. Expects a.mu.
func (a *App) knockStored(ref int64) {
	chat := a.servers[a.knocks[ref]]
	delete(a.knocks, ref)
	if chat != nil && chat.Knock != "" {
		a.setKnock(chat, chat.Knock, true)
	}
}

// heard records that the other person of a chat knows about it. Expects a.mu.
func (a *App) heard(chat *server) {
	if chat.Knock != "" {
		a.setKnock(chat, "", false)
	}
}

func (a *App) setKnock(chat *server, via string, stored bool) {
	chat.Knock, chat.Knocked = via, stored
	if err := a.store.SetKnock(chat.ID, via, stored); err != nil {
		slog.Error("save knock", "error", err)
	}
	a.shareServer(chat) // until now, it may have been bare
}

// cameBack is for what a device wrote in a server. If someone's words brought them back on it, it may
// know nothing of our chat with them, so we tell it. If it's ours, that goes for our notes. They have
// to be on a node for that, and the device that was there before sees to it. Expects a.mu.
func (a *App) cameBack(s *server, e store.Entry) {
	chat, link := a.chatWith(e.Author), e.Devices.Added(e.Device)
	if chat == nil || link.Words == nil || link.At <= 1 { // that is their first device, see SetUp
		return
	}
	a.setKnock(chat, s.ID, false)
	a.reachOut(chat)
	if own, err := a.store.Own(); err == nil && a.alone(chat) && own.Added(a.id.Key()).At < link.At {
		a.running.Go(func() {
			if _, err := a.shareNotes(); err != nil {
				slog.Warn("share notes", "error", err)
			}
		})
	}
}

// knockedAt handles a knock in a server. Expects a.mu.
func (a *App) knockedAt(s *server, k chatKnock) {
	for _, box := range k.Boxes {
		code, err := a.id.Unseal(knockContext, box)
		if err != nil {
			continue // it's for someone else
		}
		var inv invite.Invite
		data, err := invite.Box(string(code)).Open(k.Invite)
		if err == nil {
			err = json.Unmarshal(data, &inv)
		}
		if err == nil {
			err = a.answer(s, inv)
		}
		if err != nil {
			slog.Warn("bad knock", "error", err)
		}
		return
	}
}

// answer takes the invite to a chat that someone in a server knocked with. Until we accept a
// chat on a node that we don't use, we don't get its messages, so the knock is what we hear
// of. Expects a.mu.
func (a *App) answer(s *server, inv invite.Invite) error {
	name, err := a.store.NameOf(s.ID, inv.Peer)
	if err != nil {
		return err
	}
	inv.Name, inv.Owner = "", "" // that's only for servers
	id := inv.Server(a.store.Me())
	if node, err := invite.NormalizeNode(inv.Node); err != nil || node != inv.Node || id == "" || inv.Key == nil {
		return invite.ErrInvalid
	}
	if name == "" { // we may be about to hear who that is, see accept
		if len(s.early) < 100 {
			s.early = append(s.early, inv)
		}
		return nil
	}
	chat := a.chatWith(inv.Peer)
	if inv.Peer == a.store.Me() { // another device of ours, which signed all that counts here
		if chat == nil {
			return invite.ErrInvalid
		}
		if _, _, err := a.store.Take(inv, false); err != nil {
			return err
		}
		// Our words may have brought us back, and then nobody knew where our notes are. But this
		// can also come from a device that we lost, and a node sees where we are.
		if a.alone(chat) && a.addressFor(store.Server{Node: inv.Node, Peer: inv.Peer, Request: true}) != "" {
			err = a.moveChat(chat, inv.Node)
		} else {
			a.follow(chat, false)
		}
		if !chat.Key.Same(*inv.Key) {
			a.tell(s, chat, inv)
		}
		return err
	}
	turnedDown, err := a.store.Declined(inv.Peer)
	_, said, err2 := a.store.Said()
	if err := errors.Join(err, err2); err != nil || turnedDown || said["server/"+id] == declined {
		return err
	}
	ask := func(text string, request bool) {
		a.emit(EventNotify, NotifyEvent{Server: id, Channel: store.ChatChannel, Name: name, Text: text, Chat: true, Request: request})
	}
	other := chat != nil && chat.ID != id // up to 0.8, chats had other ids, and such a one stays
	if other && (len(chat.Secret) > 0 && !a.bare(chat) || chat.Knock == "") {
		a.tell(s, chat, inv)
		return nil
	}
	asked, wrote := chat != nil && chat.Request, other && !a.bare(chat)
	if _, _, err := a.store.Take(inv, true); err != nil {
		return err
	}
	if other { // what we wrote in ours is in theirs now
		_ = os.Rename(filepath.Join(a.files.dir, chat.ID), filepath.Join(a.files.dir, id)) // if there were files
		a.share("server/"+chat.ID, left)
		a.drop(chat)
	}
	if other || chat == nil {
		if err := a.attach(id); err != nil {
			return err
		}
		chat = a.servers[id]
		a.touch()
	} else {
		a.follow(chat, false)
	}
	if wrote && !chat.waits() { // that's no reason to go to any node
		if err := a.admit(chat); err != nil {
			return err
		}
	}
	chat.fresh = !chat.caughtUp // what they wrote there is news
	if chat.waits() && !asked {
		ask("On a node you don't use", true)
	}
	// If we both started one, both keep the key that counts, and the node whose address comes
	// first. Whoever has something else hears of it. If we don't use that node, ours stays as
	// it is until we agree to move it.
	ours, theirs := hostOf(chat.Node), hostOf(inv.Node)
	if !chat.Key.Same(*inv.Key) || theirs > ours {
		a.tell(s, chat, inv)
		return nil
	}
	a.heard(chat) // they knocked, so they have it
	switch {
	case ours == theirs:
		return a.setOffer(chat, "")
	case chat.Request || a.addressFor(store.Server{Node: inv.Node, Peer: inv.Peer, Request: true}) != "":
		return a.moveChat(chat, inv.Node)
	case chat.Offer == "":
		ask("Uses another node for your chat", false)
	}
	return a.setOffer(chat, inv.Node)
}

// tell has the other person hear about a chat again, after they knocked in a server with
// something else. Once for each such thing, or two who don't agree would never stop.
func (a *App) tell(s, chat *server, inv invite.Invite) {
	about := string(inv.Key.Sig) + inv.Node
	if chat.told[about] {
		return
	}
	chat.told = map[string]bool{about: true}
	a.setKnock(chat, s.ID, false)
	a.reachOut(chat)
	a.renewSoon() // it may have no key to tell them yet
}
