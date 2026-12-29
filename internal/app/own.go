package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Our devices keep in step through our notes, see store/own.go. What someone decides on one of
// them is told there before it's done. The others then do the same, and whoever comes later. A
// device that finds that the others don't know the way to a server tells them that as well.

// shared returns our notes if they are where our other devices find them. Expects a.mu, like
// everything here that isn't for the page.
func (a *App) shared() *server {
	if s := a.chatWith(a.store.Me()); s != nil && s.Node != "" {
		return s
	}
	return nil
}

// share lets our other devices know something, if there are any.
func (a *App) share(name, value string) {
	notes := a.shared()
	if notes == nil {
		return
	}
	if err := a.writeLocked(notes.ID, store.Entry{Kind: store.KindPart, Type: name, Text: value}, "", a.flush); err != nil {
		slog.Error("tell our other devices", "error", err)
	}
}

// Instead of an invite to a server, a device says one of these.
const (
	left     = "left"
	declined = "declined"
)

// shareServer tells our other devices that we are in a server, and how to get there. It leaves
// that out if they know, and for a chat that isn't more than a request or a click yet.
func (a *App) shareServer(s *server) {
	if a.shared() == nil || a.notes(s) || s.Request || a.bare(s) {
		return
	}
	about := "server/" + s.ID
	_, said, err := a.store.Said()
	var known invite.Invite
	if err == nil && json.Unmarshal([]byte(said[about]), &known) == nil && s.fits(known) {
		return
	}
	inv, err2 := a.store.Invite(s.ID)
	if inv.List != nil && inv.List.Person == a.store.Me() { // they have it already, and it can be long
		inv.List = nil
	}
	data, err3 := json.Marshal(inv)
	if err := errors.Join(err, err2, err3); err != nil {
		slog.Error("tell our other devices", "error", err)
		return
	}
	a.share(about, string(data))
}

// fits tells whether an invite has the key and the node that a server uses.
func (s *server) fits(inv invite.Invite) bool {
	var key invite.Key
	if inv.Key != nil {
		key = *inv.Key
	}
	return s.Key.Same(key) && s.Node == inv.Node && !s.Out() // or we only know that there is one
}

// shareNews tells our other devices where our servers are now, once we know what they said. If
// they see that in another way, neither goes on about it.
func (a *App) shareNews() {
	if notes := a.shared(); notes == nil || !notes.caughtUp {
		return
	}
	stored, err := a.store.Servers() // the new ones of a device are in this order
	if err != nil {
		slog.Error("read servers", "error", err)
	}
	for _, v := range stored {
		s := a.servers[v.ID]
		if s == nil || s.Out() {
			continue
		}
		if way := "way " + string(s.Key.Sig) + s.Node; !s.told[way] {
			s.told[way] = true
			a.shareServer(s)
		}
	}
}

// inStep does what our other devices did, as far as this one hasn't yet.
func (a *App) inStep() {
	about, said, err := a.store.Said()
	if err != nil {
		slog.Error("read what our other devices did", "error", err)
	}
	for _, name := range about {
		var err error
		if id, ok := strings.CutPrefix(name, "server/"); ok {
			err = a.goAlong(id, said[name])
		} else if name == "name" {
			err = a.rename(said[name])
		}
		if err != nil {
			slog.Warn("do what our other device did", "what", name, "error", err)
		}
	}
}

// goAlong does that for one server or chat.
func (a *App) goAlong(id, value string) error {
	s := a.servers[id]
	switch {
	case s != nil && a.notes(s): // our devices are in there, so nobody leaves them
		return nil
	case value == left && s != nil:
		return a.leave(s)
	case value == declined && s != nil && s.Request:
		return a.decline(s)
	case value == left || value == declined:
		return nil
	}
	var inv invite.Invite
	if err := json.Unmarshal([]byte(value), &inv); err != nil || inv.Server(a.store.Me()) != id {
		return invite.ErrInvalid
	}
	if s != nil && s.fits(inv) && !s.Request {
		return nil
	}
	joins := s == nil || s.Request || a.bare(s)
	if _, _, err := a.store.Take(inv, false); err != nil {
		return err
	}
	if joins { // whoever joined it there has read what came before
		if err := a.store.MarkJoined(id); err != nil {
			return err
		}
	}
	if s == nil {
		a.touch()
		return a.attach(id)
	}
	if s.Request {
		if err := a.admit(s); err != nil {
			return err
		}
	}
	if s.Peer != "" && s.Node != inv.Node { // nobody signs where a chat is, so the last one who says it is right
		return a.moveChat(s, inv.Node)
	}
	a.follow(s)
	if !s.fits(inv) && !s.Out() && !s.told[value] { // both made a key, and only we know that ours counts
		s.told[value] = true
		a.shareServer(s)
	}
	return nil
}

// shareNotes makes sure that our notes are on a node that works. Otherwise it finds one, for our
// second device, or if the node they were on is gone. That can take a while, so it takes the
// lock itself.
func (a *App) shareNotes() (id string, err error) {
	if id, err = a.OpenChat(a.store.Me()); err != nil {
		return "", err
	}
	a.mu.Lock()
	notes, err := a.server(id)
	there := err == nil && notes.caughtUp
	a.mu.Unlock()
	if err != nil || there {
		return id, err
	}
	node, err := a.pick()
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if notes.Key.N == 0 { // up to 0.8, it came from the key that this device signs with
		if _, err := a.store.Append(id, store.Entry{Kind: store.KindKey, Key: &store.KeyChange{}}); err != nil {
			return "", err
		}
	}
	if notes.Node == "" {
		return id, a.moveChat(notes, node)
	}
	return id, a.relocate(notes, store.Entry{Kind: store.KindNode, Nodes: []string{node}})
}

// devices describes our own, those that were there first at the beginning.
func (a *App) devices() ([]Device, error) {
	list, err := a.store.Own()
	_, said, err2 := a.store.Said()
	on, _ := list.Devices()
	slices.SortStableFunc(on, func(a, b string) int { return cmp.Compare(list.Added(a).At, list.Added(b).At) })
	out := []Device{}
	for _, key := range on {
		name := "Another device"
		if key == a.id.Key() {
			name = deviceName()
		}
		out = append(out, Device{Key: key, Name: cmp.Or(said["device/"+key], name), By: list.Added(key).By})
	}
	return out, errors.Join(err, err2)
}

// deviceName is what the computer is called.
func deviceName() string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	name, err := store.CleanName(host)
	if err != nil {
		return "Computer"
	}
	return name
}

// RemoveDevices takes some of our devices off the list, by their keys: one, and maybe those that
// it added. The servers that they were in get new keys, see renew.
func (a *App) RemoveDevices(keys []string) error {
	if _, err := a.shareNotes(); err != nil { // or our other devices don't hear of it
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	list, err := a.store.Own()
	about, before, err2 := a.store.Said()
	data, err3 := json.Marshal(list)
	if err := errors.Join(err, err2, err3); err != nil {
		return err
	}
	added := 0
	for _, link := range list.Links {
		if link.Add != "" {
			added++
		}
	}
	var keep []string // everything, so what they wrote stays
	if len(keys) > identity.MaxDevices || added > 40 || len(data) > 96<<10 {
		// Only someone who means harm added that many, left no room for new ones, or made the
		// list so long that it hardly fits into an entry. We can't remove them one by one. But
		// if we don't keep that the first one added them, they never belonged to us.
		list.Links = slices.DeleteFunc(list.Links, func(link identity.Link) bool { return slices.Contains(keys[1:], link.Add) })
		on, _ := list.Devices()
		on = append([]string{a.id.Key()}, on[:min(len(on), identity.MaxDevices)]...)
		keys, keep = keys[:1], list.Proof(on...).IDs()
	}
	var failed error
	for _, key := range keys {
		if counts, err := a.relist(identity.Link{Remove: key, Keep: keep}); err != nil || !counts {
			why := "this device is new. It can remove others from tomorrow on"
			if slices.ContainsFunc(list.Links, func(link identity.Link) bool { return link.Add == key && link.Words != nil }) {
				why = "your 12 words added that one after this one. Only one that they add later can remove it"
			}
			failed = cmp.Or(err, errors.New(why))
			break
		}
	}
	// The new keys and what they are for go out together. Otherwise another device of ours could
	// make some as well, before it hears of these.
	for _, s := range a.servers {
		a.keep(s) // first, as it sends what is there
		a.introduce(s)
		a.compare(s) // the one that we asked last may just have been removed
	}
	a.renew()
	_, now, err := a.store.Said()
	for _, name := range about { // what those devices said doesn't count any more, and until now it did
		if now[name] != before[name] {
			a.share(name, before[name])
		}
	}
	a.showProfile()
	return errors.Join(failed, err)
}

// relist makes a change to the list of our devices, and tells whether it counts. After that,
// others have to be shown.
func (a *App) relist(link identity.Link) (counts bool, err error) {
	list, err := a.store.Own()
	last, err2 := a.store.LastOf(link.Remove)
	if err := errors.Join(err, err2); err != nil {
		return false, err
	}
	link.At = max(time.Now().UnixMilli(), last) // our clock may be behind that of the other device
	if !list.Merge([]identity.Link{a.id.Change(list, link)}) {
		return false, nil
	}
	return true, a.store.Learn(list)
}

// relisted is for when another device of ours may have made one. We go by our notes, which hear of it
// last, once there are new keys everywhere. But our words can have brought us back without those. Or
// they did on another device, and that removed this one.
func (a *App) relisted(heard identity.List) {
	list, err := a.store.Own()
	all := list
	all.Merge(heard.Links)
	if a.shared() == nil || all.Replaced(a.id.Key()) {
		list = all
	}
	if err == nil {
		err = a.store.Learn(list)
	}
	removed, err2 := a.store.Removed()
	if err := errors.Join(err, err2); err != nil {
		slog.Error("take over our devices", "error", err)
	} else if removed {
		a.lockOut()
	} else {
		a.showProfile()
	}
}

// lockOut stops everything here once another device of ours removed this one. What it has stays
// until someone deletes that: a thief may have removed it.
func (a *App) lockOut() {
	for _, s := range a.servers {
		a.hangUp(s, "This device was removed.")
	}
	clear(a.servers)
	a.stop()
	a.running.Go(func() {
		state, err := a.GetState()
		if err != nil {
			slog.Error("read state", "error", err)
			return
		}
		a.emit(EventState, state)
	})
}

// setCalls takes note of the calls in a server. If another device of ours just joined one, the
// call that we are in here ends.
func (a *App) setCalls(s *server, calls []proto.Call) {
	ours := func(calls []proto.Call) (sessions []string) {
		for _, c := range calls {
			for _, p := range c.Participants {
				if a.person(s, p.Session) == a.store.Me() {
					sessions = append(sessions, p.Session)
				}
			}
		}
		return sessions
	}
	before, now, known := ours(s.calls), ours(calls), s.calls != nil // or we don't know who was first
	s.calls = calls
	a.touch()
	in := a.servers[a.call]
	if in != nil && known && slices.ContainsFunc(now, func(v string) bool { return !slices.Contains(before, v) }) {
		a.send(in, proto.TCallLeave, struct{}{})
		a.hangUp(in, "You're in the call on another device now.")
	}
}
