package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Adding a device. One that we have shows a code, and someone types that on the new one. Both go
// to a room that only the code leads to, on a node that keeps nothing of it. Each has one thing
// to say there, and says it again whenever someone comes:
//
//	ours: who we are
//	new:  its keys and what it's called, once someone agreed there to become that person
//	ours: an invite to our notes, once someone agreed here to add it
//
// Whoever has the code can be either of the two, so a person has to agree on both sides. The
// invite is sealed for the new device as well. Someone who kept all of this and finds the code
// one day still can't read it.

const (
	linkWithin   = 10 * time.Minute
	nobodyWithin = 20 * time.Second
	codeSize     = 10 // letters and digits, with 5 bits each
	giftContext  = "sept-gift-v1"
)

var (
	errLink = errors.New("that didn't work. Start again")
	errLate = errors.New("that took too long. Start again")
)

type linkPacket struct {
	Name   string `json:"name,omitempty"` // the person's, or the new device's
	Person string `json:"person,omitempty"`
	Gift   []byte `json:"gift,omitempty"` // the invite
	Key    string `json:"key,omitempty"`  // of the new device, like those that follow
	Seal   []byte `json:"seal,omitempty"`
	Yes    []byte `json:"yes,omitempty"` // see identity.Join
	No     bool   `json:"no,omitempty"`
}

// linking is what goes on from OfferLink or LinkTo until the page knows how it went.
type linking struct {
	conn *client.Conn
	keys *invite.Keys
	stop context.CancelFunc
	says linkPacket
	asks linkPacket // what the other device said, and someone has to agree to
}

func (l *linking) say() {
	data, _ := json.Marshal(l.says)
	_ = l.conn.Send(proto.TSend, proto.Send{Room: l.keys.Room(), Data: l.keys.Seal(data)}) // it's said again
}

// linkKeys takes long on purpose, or a node could try all codes on what it saw.
func linkKeys(code string) (*invite.Keys, error) {
	code = strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I", "8", "B").Replace(strings.ToUpper(code))
	if len(code) != codeSize || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return nil, errors.New("that isn't a code from Sept")
	}
	return invite.Derive(argon2.IDKey([]byte(code), []byte("sept-code-v1"), 1, 64<<10, 4, 32), "")
}

// OfferLink returns a code that adds one device to ours, within ten minutes.
func (a *App) OfferLink() (string, error) {
	name, err := a.store.Name()
	own, err2 := a.store.Nodes()
	if err := errors.Join(err, err2); err != nil {
		return "", err
	}
	node, spelled := "", ""
	if public := others(own); len(public) > 0 && client.Check(a.ctx, public[0], a.id) == nil {
		node = public[0]
	} else if node, err = a.pick(); err != nil {
		return "", err
	} else {
		spelled = "@" + node // the new device can't know that
	}
	code := rand.Text()[:codeSize]
	keys, err := linkKeys(code)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.meet(node, keys, linkPacket{Person: a.store.Me(), Name: name}, func(l *linking, p linkPacket) {
		if p.Key != "" {
			a.ask(l, p)
		}
	})
	return code[:5] + "-" + code[5:] + spelled, nil
}

// LinkTo makes this device one of those of whoever shows the code on another. It has to be new.
func (a *App) LinkTo(code string) error {
	if name, err := a.store.Name(); err != nil || name != "" {
		return cmp.Or(err, errors.New("delete everything on this device first"))
	}
	code, node, spelled := strings.Cut(strings.TrimSpace(code), "@")
	keys, err := linkKeys(code)
	if err != nil {
		return err
	}
	if !spelled && len(publicNodes) > 0 {
		node = publicNodes[0]
	} else if node, err = invite.NormalizeNode(node); err != nil {
		return err
	}
	if err := client.Check(a.ctx, node, a.id); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.meet(node, keys, linkPacket{}, func(l *linking, p linkPacket) {
		if p.Person != "" {
			a.ask(l, p)
		} else if p.Gift != nil && l.says.Key != "" {
			var reason string
			if err := a.belong(l.asks, p.Gift); err != nil {
				slog.Error("become one of someone's devices", "error", err)
				reason = errLink.Error()
			}
			a.endLink(l, reason)
			l.stop()
		}
	})
	time.AfterFunc(nobodyWithin, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if l.asks.Name == "" {
			a.endLink(l, "no device answers to that code")
			l.stop()
		}
	})
	return nil
}

// AcceptLink agrees to what the other device asks.
func (a *App) AcceptLink() error {
	a.mu.Lock()
	l := a.linking
	if l == nil || l.asks.Name == "" {
		a.mu.Unlock()
		return errLate
	}
	if person := l.asks.Person; person != "" { // we are the new one
		defer a.mu.Unlock()
		l.says = linkPacket{Name: deviceName(), Key: a.id.Key(), Seal: a.id.SealKey(), Yes: a.id.Join(person)}
		l.say()
		return nil
	}
	a.mu.Unlock()
	notes, err := a.shareNotes()
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.linking != l {
		return errLate
	}
	gift, err := a.addDevice(notes, l.asks)
	if err != nil {
		return err
	}
	l.says = linkPacket{Gift: gift}
	l.say()
	a.endLink(l, "")
	return nil
}

// CancelLink ends what OfferLink or LinkTo began, or doesn't agree to what the other device asks.
func (a *App) CancelLink() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if l := a.linking; l != nil {
		l.says = linkPacket{No: true}
		l.say()
		a.linking = nil
	}
}

// meet goes where a code leads, and has hear deal with what the other device says there. Expects
// a.mu, like what follows.
func (a *App) meet(node string, keys *invite.Keys, says linkPacket, hear func(l *linking, p linkPacket)) *linking {
	if a.linking != nil {
		a.linking.stop()
	}
	ctx, stop := context.WithTimeout(a.ctx, linkWithin)
	l := &linking{keys: keys, stop: stop, says: says}
	a.linking = l
	l.conn = &client.Conn{
		Address: node, ID: a.id, OnOffline: func() {},
		OnOnline: func(proto.Ready) { _ = l.conn.Send(proto.TJoin, proto.Join{Room: keys.Room()}) },
		OnRefused: func(why *client.Refused) {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.endLink(l, why.Reason)
		},
		OnFrame: func(f proto.Frame) {
			a.mu.Lock()
			defer a.mu.Unlock()
			var there proto.Members
			var d proto.Message
			var p linkPacket
			switch {
			case f.Type == proto.TMembers && json.Unmarshal(f.Data, &there) == nil:
				logins := map[string]bool{}
				for _, m := range there.Members {
					logins[m.Key] = true
				}
				if len(logins) > 2 {
					a.endLink(l, "someone else used that code. Start again")
					return
				}
				l.say()
			case f.Type == proto.TMessage && json.Unmarshal(f.Data, &d) == nil && a.linking == l:
				if data, err := keys.Open(d.Data); err != nil || json.Unmarshal(data, &p) != nil {
					return
				}
				if p.No {
					a.endLink(l, "the other device said no")
				} else {
					hear(l, p)
				}
			}
		},
	}
	a.running.Go(func() {
		defer stop()
		l.conn.Run(ctx)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.endLink(l, errLate.Error())
	})
	return l
}

// ask has someone agree to what the other device said first.
func (a *App) ask(l *linking, p linkPacket) {
	name, err := store.CleanName(p.Name)
	if err != nil || l.asks.Name != "" {
		return
	}
	p.Name, l.asks = name, p
	a.emit(EventLink, LinkEvent{Asks: name})
}

// endLink tells the page how it went. We stay in the room until the time is up, in case the
// other device didn't hear the last thing we said.
func (a *App) endLink(l *linking, reason string) {
	if a.linking == l {
		a.linking = nil
		a.emit(EventLink, LinkEvent{Done: reason == "", Reason: reason})
	}
}

// addDevice puts a new device on our list, and returns what it takes for it to be one of ours.
func (a *App) addDevice(notes string, p linkPacket) (gift []byte, err error) {
	list, err := a.store.Own()
	if err != nil {
		return nil, err
	}
	on, out := list.Devices()
	if _, removed := out[p.Key]; removed {
		return nil, errors.New("that device was removed before. Delete everything on it first")
	}
	if !slices.Contains(on, p.Key) { // or it didn't hear us the last time
		if len(on) >= identity.MaxDevices {
			return nil, errors.New("you have ten devices already. Remove one first")
		}
		if counts, err := a.relist(identity.Link{Add: p.Key, Yes: p.Yes}); err != nil || !counts {
			return nil, cmp.Or(err, errors.New("you have added 50 devices over time, and there is no room for more"))
		}
	}
	a.share("device/"+a.id.Key(), deviceName()) // first, so that the others can say what was added
	a.share("device/"+p.Key, p.Name)
	a.showProfile()
	inv, err := a.store.Invite(notes)
	list, err2 := a.store.Own()
	if err := errors.Join(err, err2); err != nil {
		return nil, err
	}
	inv.List = &list
	data, err := json.Marshal(inv)
	if err != nil {
		return nil, err
	}
	return identity.SealFor(p.Seal, giftContext, data)
}

// belong makes this device one of the person's that someone agreed to become.
func (a *App) belong(who linkPacket, gift []byte) error {
	data, err := a.id.Unseal(giftContext, gift)
	if err != nil {
		return err
	}
	var inv invite.Invite
	if err := json.Unmarshal(data, &inv); err != nil {
		return err
	}
	if err := a.store.Become(who.Person); err != nil {
		return err
	}
	id, _, err := a.store.Take(inv, false)
	if removed, err2 := a.store.Removed(); err != nil || err2 != nil || removed { // or it isn't on their list, whatever they say
		return errors.Join(invite.ErrInvalid, err, err2, a.store.RemoveServer(id), a.store.Become(a.id.Key()))
	}
	if err := a.store.SetName(who.Name); err != nil {
		return err
	}
	a.touch()
	return a.attach(id)
}
