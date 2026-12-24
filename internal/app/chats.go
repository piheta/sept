package app

import (
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// A private chat is a server of two, see package store. Whoever writes first puts
// it on the node of a server the two share, and knocks there: a packet that only
// the other can recognise, which says where the chat is. The node stores the
// knock, so it reaches them whenever they come, and while we see them online we
// knock again, directly to them, until they show up in the chat. People near each
// other knock over their direct connection, so this works without a node too.
//
// The node keeps what we write in a chat only until the other person has it.
//
// A knock names the node, so anyone we share a server with could make our app
// connect anywhere, and show their node where we are. So a chat that someone
// else put on a node we don't use waits until we accept it, see addressFor.

// chatKnock tells someone that we started a private chat with them. Tag tells them
// which, and Data is a knockData sealed with the chat's keys.
type chatKnock struct {
	Tag  string `json:"tag"`
	Data []byte `json:"data"`
}

type knockData struct {
	// Node is where the chat is, as [token@]host:port.
	Node string `json:"node"`
	// From is who knocks. A node also gives us what we left there ourselves. Up to 0.7,
	// apps didn't say.
	From string `json:"from,omitempty"`
}

// pair returns the keys of our private chat with someone, and its secret.
// Expects a.mu.
func (a *App) pair(key string) (*invite.Keys, []byte, error) {
	if v := a.pairs[key]; v != nil {
		return v.keys, v.secret, nil
	}
	agreed, err := a.id.Agree(key)
	if err != nil {
		return nil, nil, err
	}
	secret := invite.Pair(agreed, a.id.Key(), key)
	keys, err := invite.Derive(secret, "")
	if err != nil {
		return nil, nil, err
	}
	a.pairs[key] = &paired{keys, secret}
	return keys, secret, nil
}

type paired struct {
	keys   *invite.Keys
	secret []byte
}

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
// Our own key opens our notes, which stay on this device.
func (a *App) OpenChat(key string) (string, error) {
	if key == a.id.Key() {
		return a.openNotes()
	}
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
	var via *server
	for _, id := range shared {
		if s := a.servers[id]; s != nil && (via == nil || (s.onNode(key) && !via.onNode(key))) {
			via = s
		}
	}
	if via == nil {
		return "", errors.New("you can only write to people you share a server with")
	}
	name, err := a.store.NameOf(via.ID, key)
	if err != nil {
		return "", err
	}
	keys, secret, err := a.pair(key)
	if err != nil {
		return "", err
	}
	v := store.Server{ID: keys.Room(), Node: via.Node, Secret: secret, Peer: key, Knock: via.ID}
	if err := a.store.AddChat(v, name); err != nil {
		return "", err
	}
	if err := a.attach(v.ID); err != nil {
		return "", err
	}
	a.reachOut(a.servers[v.ID])
	a.touch()
	return v.ID, nil
}

// openNotes returns our chat with ourselves, and starts it if there is none.
func (a *App) openNotes() (string, error) {
	name, err := a.store.Name()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	me := a.id.Key()
	if s := a.chatWith(me); s != nil {
		return s.ID, nil
	}
	keys, secret, err := a.pair(me)
	if err != nil {
		return "", err
	}
	v := store.Server{ID: keys.Room(), Secret: secret, Peer: me}
	if err := a.store.AddChat(v, name); err != nil {
		return "", err
	}
	if err := a.attach(v.ID); err != nil {
		return "", err
	}
	a.touch()
	return v.ID, nil
}

// notes tells whether s is our chat with ourselves.
func (a *App) notes(s *server) bool { return s.Peer == a.id.Key() }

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
	return nil
}

// addressFor returns the address to connect to for a server or chat, or "" for a
// server we are out of, or a request on a node that we don't use. A chat uses the
// address of a server that the two share on its node, as only servers hear of a new
// token, or that of our own node. That address is never stored in the chat: its Node
// goes into knocks, and what we know about a node is nothing to tell others.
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
	if v.Request {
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
	a.follow(chat)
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
	if err := a.store.Decline(id); err != nil {
		return err
	}
	a.drop(s)
	return nil
}

// reachOut knocks wherever the other person of a chat can hear it: stored on the
// node of the server we chose for that, and directly to them where they are
// online. Only once there is something to read, and only until they know.
// Expects a.mu.
func (a *App) reachOut(chat *server) {
	if chat == nil || chat.Knock == "" {
		return
	}
	if wrote, err := a.store.Wrote(chat.ID); err != nil || !wrote {
		return
	}
	if via := a.servers[chat.Knock]; via != nil && !chat.Knocked && via.caughtUp {
		a.knockRef--
		a.knocks[a.knockRef] = chat.ID
		to := via.link.session // nobody else gets it right away, they get it from the backlog
		for session, key := range via.present {
			if key == chat.Peer {
				to = session
			}
		}
		if p, err := a.knockFor(chat); err == nil {
			a.send(via, proto.TSend, proto.Send{Room: via.keys.Room(), To: to, Data: via.seal(p), Keep: true, Ref: a.knockRef})
		}
	}
	for _, s := range a.servers {
		if s.Peer == "" {
			a.knockLive(chat, s)
		}
	}
}

// knockLive knocks in a server, to the other person of a chat if they are there.
// Expects a.mu.
func (a *App) knockLive(chat, s *server) {
	if chat.Knock == "" {
		return
	}
	if n := s.near[chat.Peer]; n != nil && !chat.told[nearby+n.link.ID] {
		if p, err := a.knockFor(chat); err == nil {
			chat.told[nearby+n.link.ID] = true
			a.over(s, n.link, p)
		}
	}
	for session, key := range s.present {
		if key == chat.Peer && !chat.told[session] {
			if p, err := a.knockFor(chat); err == nil {
				chat.told[session] = true
				a.relay(s, session, p)
			}
		}
	}
}

func (a *App) knockFor(chat *server) (packet, error) {
	data, err := json.Marshal(knockData{Node: chat.Node, From: a.id.Key()})
	if err != nil {
		return packet{}, err
	}
	return packet{Knock: &chatKnock{Tag: chat.keys.Knock(), Data: chat.keys.Seal(data)}}, nil
}

// knockStored handles the node's confirmation of a knock. Expects a.mu.
func (a *App) knockStored(ref int64) {
	chat := a.servers[a.knocks[ref]]
	delete(a.knocks, ref)
	if chat == nil || chat.Knock == "" {
		return
	}
	chat.Knocked = true
	if err := a.store.SetKnock(chat.ID, chat.Knock, true); err != nil {
		slog.Error("save knock", "error", err)
	}
}

// heard records that the other person of a chat knows about it. Expects a.mu.
func (a *App) heard(chat *server) {
	if chat.Knock == "" {
		return
	}
	chat.Knock, chat.Knocked = "", false
	if err := a.store.SetKnock(chat.ID, "", false); err != nil {
		slog.Error("save knock", "error", err)
	}
}

// knockedAt handles a knock in a server. Only the two people of a chat can make or
// recognise one, so we try the chats with everyone in the server. Expects a.mu.
func (a *App) knockedAt(s *server, k chatKnock) {
	members, err := a.store.Members(s.ID)
	if err != nil {
		slog.Error("read members", "error", err)
		return
	}
	for _, m := range members {
		if m.Key == a.id.Key() || m.Removed {
			continue
		}
		keys, secret, err := a.pair(m.Key)
		if err != nil || keys.Knock() != k.Tag {
			continue
		}
		var d knockData
		data, err := keys.Open(k.Data)
		if err == nil {
			err = json.Unmarshal(data, &d)
		}
		if clean, _ := invite.NormalizeNode(d.Node); err != nil || clean != d.Node {
			slog.Warn("bad knock", "error", err)
			return
		}
		if d.From == a.id.Key() {
			return
		}
		a.answer(store.Server{ID: keys.Room(), Node: d.Node, Secret: secret, Peer: m.Key, Request: true}, m.Name)
		return
	}
}

// answer joins a chat that someone knocked about. Until we accept that it is on a
// node that we don't use, we don't get its messages, so the knock is what we hear
// of. Expects a.mu.
func (a *App) answer(v store.Server, name string) {
	ask := func(text string, request bool) {
		a.emit(EventNotify, NotifyEvent{Server: v.ID, Channel: store.ChatChannel, Name: name, Text: text, Chat: true, Request: request})
	}
	if declined, err := a.store.Declined(v.Peer); err != nil || declined {
		return
	}
	if chat := a.servers[v.ID]; chat != nil {
		a.heard(chat) // they knocked, so they have it
		_, ours := invite.SplitToken(chat.Node)
		_, theirs := invite.SplitToken(v.Node)
		// If we both started one, on different nodes, both keep the one on the node
		// whose address comes first, and tell the other about it. If we don't use
		// that node, ours stays as it is until we agree to move it.
		var err error
		switch {
		case ours == theirs:
			err = a.setOffer(chat, "")
		case theirs > ours:
			var shared []string
			if shared, err = a.store.Shared(v.Peer); err == nil && len(shared) > 0 {
				chat.Knock, chat.Knocked, chat.told = shared[0], false, map[string]bool{}
				err = a.store.SetKnock(chat.ID, chat.Knock, false)
				a.reachOut(chat)
			}
		case chat.Request || a.addressFor(v) != "":
			err = a.moveChat(chat, v.Node)
		default:
			if chat.Offer == "" {
				ask("Uses another node for your chat", false)
			}
			err = a.setOffer(chat, v.Node)
		}
		if err != nil {
			slog.Error("agree on a chat's node", "error", err)
		}
		return
	}
	if err := a.store.AddChat(v, name); err != nil {
		slog.Error("add chat", "error", err)
		return
	}
	if err := a.attach(v.ID); err != nil {
		slog.Error("open chat", "error", err)
		return
	}
	chat := a.servers[v.ID]
	chat.fresh = true
	if chat.waits() {
		ask("On a node you don't use", true)
	}
	if p := a.peers[v.Peer]; p != nil {
		a.greet(chat, p)
	}
	a.touch()
}

// forgetDelivered lets the node delete what the other person of a chat sent us,
// now that we have it. Expects a.mu.
func (a *App) forgetDelivered(s *server) {
	if s.Peer != "" && s.Cursor > 0 {
		a.send(s, proto.TForget, proto.Forget{Room: s.keys.Room(), Upto: s.Cursor})
	}
}
