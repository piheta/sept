package app

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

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

// chatKnock tells someone that we started a private chat with them. Tag tells them
// which, and Data is a knockData sealed with the chat's keys.
type chatKnock struct {
	Tag  string `json:"tag"`
	Data []byte `json:"data"`
}

type knockData struct {
	// Node is where the chat is, as [token@]host:port.
	Node string `json:"node"`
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
	if err := a.attach(v); err != nil {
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
	if err := a.attach(v); err != nil {
		return "", err
	}
	a.touch()
	return v.ID, nil
}

// notes tells whether s is our chat with ourselves.
func (a *App) notes(s *server) bool { return s.Peer == a.id.Key() }

// AcceptChat answers a chat that someone else started.
func (a *App) AcceptChat(id string) error {
	if err := a.store.Accept(id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[id]; s != nil {
		s.Request = false
	}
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
	a.send(s, proto.TLeave, proto.Leave{Room: id})
	if p := a.peers[s.Peer]; p != nil {
		delete(p.greeted, id)
	}
	if err := os.RemoveAll(filepath.Join(a.files.dir, id)); err != nil {
		slog.Error("remove files", "error", err)
	}
	delete(a.servers, id)
	a.tidy()
	a.touch()
	a.release(s.link)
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
			a.send(via, proto.TSend, proto.Send{Room: via.ID, To: to, Data: via.seal(p), Keep: true, Ref: a.knockRef})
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
	data, err := json.Marshal(knockData{Node: chat.Node})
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
		if m.Key == a.id.Key() {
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
		a.answer(store.Server{ID: keys.Room(), Node: d.Node, Secret: secret, Peer: m.Key, Request: true}, m.Name)
		return
	}
}

// answer joins a chat that someone knocked about. Expects a.mu.
func (a *App) answer(v store.Server, name string) {
	if declined, err := a.store.Declined(v.Peer); err != nil || declined {
		return
	}
	if chat := a.servers[v.ID]; chat != nil {
		a.heard(chat) // they knocked, so they have it
		_, ours := invite.SplitToken(chat.Node)
		_, theirs := invite.SplitToken(v.Node)
		if ours == theirs {
			return
		}
		// We both started one, on different nodes. Both keep the one on the node
		// whose address comes first, and tell the other about it.
		if theirs < ours {
			if err := a.store.MoveChat(chat.ID, v.Node); err != nil {
				slog.Error("move chat", "error", err)
				return
			}
			a.running.Go(func() { a.follow(chat.ID) })
		} else if shared, err := a.store.Shared(v.Peer); err == nil && len(shared) > 0 {
			chat.Knock, chat.Knocked, chat.told = shared[0], false, map[string]bool{}
			if err := a.store.SetKnock(chat.ID, chat.Knock, false); err != nil {
				slog.Error("save knock", "error", err)
			}
			a.reachOut(chat)
		}
		return
	}
	if err := a.store.AddChat(v, name); err != nil {
		slog.Error("add chat", "error", err)
		return
	}
	if err := a.attach(v); err != nil {
		slog.Error("open chat", "error", err)
		return
	}
	chat := a.servers[v.ID]
	chat.fresh = true
	if p := a.peers[v.Peer]; p != nil {
		a.greet(chat, p)
	}
	a.touch()
}

// forgetDelivered lets the node delete what the other person of a chat sent us,
// now that we have it. Expects a.mu.
func (a *App) forgetDelivered(s *server) {
	if s.Peer != "" && s.Cursor > 0 {
		a.send(s, proto.TForget, proto.Forget{Room: s.ID, Upto: s.Cursor})
	}
}
