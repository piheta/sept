package app

import (
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/piheta/sept/internal/client"
	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/invite"
	"github.com/piheta/sept/internal/proto"
	"github.com/piheta/sept/internal/store"
)

// Messages spread in two ways. New entries go through the node, which stores
// them sealed for members who are offline. And members who are online together
// compare what they have and fill each other's gaps, which covers anything the
// node no longer has:
//
//	A to B: Digest, a summary of everything A has
//	B to A: IDs, what B has in the Buckets where the two differ, and whether that is All of it
//	A to B: IDs, what B turns out to lack there
//
// Each then asks the other for the entries it lacks, one Want at a time.

const (
	profileContext = "sept-profile-v2"
	// giveUp is how long we wait for an answer before trying again.
	giveUp = 30 * time.Second
	// batchBytes keeps a sealed packet, base64 included, under proto.MaxPayload.
	batchBytes = 256 << 10
	// idBytes is what an id takes up in a packet, and wantAtOnce how many we ask
	// for together.
	idBytes    = 25
	wantAtOnce = 2000
	// recent is how old a message can be and still be worth a notification.
	recent = 2 * time.Minute
)

var resyncEvery = 2 * time.Minute

// newFor is how long a device is new in a server, see agreed.
var newFor = 7 * 24 * time.Hour

// profile is how the others in a room know who we are: the node only passes it on, sealed
// for them. Key is this device, and signs it.
type profile struct {
	Name string `json:"name"`
	Key  string `json:"key"`
	Sig  []byte `json:"sig"`
}

// parts are what it signs. The login is the key that the node knows us by, and reports. So
// nobody else can use the profile.
func (p profile) parts(server, login string) [][]byte {
	return [][]byte{[]byte(server), []byte(p.Name), []byte(login)}
}

// packet is what members send each other, sealed with the server's key.
type packet struct {
	Entries []store.Signed `json:"entries,omitempty"`
	// Answer marks the reply to a Want, even if it has no entries.
	Answer  bool     `json:"answer,omitempty"`
	Digest  []byte   `json:"digest,omitempty"`
	Buckets []byte   `json:"buckets,omitempty"`
	IDs     []string `json:"ids,omitempty"`
	All     bool     `json:"all,omitempty"`
	// Whole says, next to a Digest or All, that whoever sends this lacks nothing, see agreed.
	Whole  bool     `json:"whole,omitempty"`
	Want   []string `json:"want,omitempty"`
	Typing string   `json:"typing,omitempty"`
	// Knock tells someone about a private chat, see chats.go.
	Knock *chatKnock `json:"knock,omitempty"`
}

// fetch is a list of entries we are getting from another member.
type fetch struct {
	from   string // their session
	ids    []string
	all    bool // they have nothing else that we lack
	whole  bool // and nobody else does either, as far as they know
	gained bool
	asked  time.Time
}

// relay sends a packet to one session, or to everyone online if to is empty.
func (a *App) relay(s *server, to string, p packet) {
	if to == "" && len(s.present) == 0 {
		return
	}
	a.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), To: to, Data: s.seal(p)})
}

func (s *server) seal(p packet) []byte { return seal(s.keys, p) }

func seal(keys *invite.Keys, p packet) []byte {
	data, err := json.Marshal(p)
	if err != nil {
		panic(err) // only strings, numbers and bytes
	}
	return keys.Seal(data)
}

// flush sends our oldest unconfirmed entries. The next batch follows once the
// node confirms this one.
func (a *App) flush(s *server) {
	if time.Since(s.sending) < giveUp || !s.caughtUp || s.handing != nil {
		return
	}
	entries, rows, err := a.store.Unsent(s.ID, 50)
	if err != nil {
		slog.Error("read unsent", "error", err)
		return
	}
	size := 0
	for i, e := range entries {
		if size += e.Size(); size > batchBytes && i > 0 {
			entries, rows = entries[:i], rows[:i]
			break
		}
	}
	if len(entries) == 0 {
		return
	}
	s.sending, s.sent = time.Now(), rows
	a.send(s, proto.TSend, proto.Send{Room: s.keys.Room(), Data: s.seal(packet{Entries: entries}), Keep: true, Ref: rows[len(rows)-1]})
}

// catchUp gives the node everything we wrote while it was gone, and what it lacks
// if the server moved to it. Files come before the messages they are in, or people
// would find them missing.
func (a *App) catchUp(s *server) {
	a.handOver(s)
	files, err := a.store.UnsentFiles(s.ID)
	if err != nil {
		slog.Error("read unsent files", "error", err)
	}
	if len(files) == 0 {
		a.flush(s)
		return
	}
	mine, at := new(int), s.room() // a pointer to a struct{} isn't unique
	s.handing = mine
	a.running.Go(func() {
		for _, f := range files {
			if err := a.giveFile(at, a.files.path(s.ID, f.ID()), f); err != nil {
				slog.Info("send file", "server", s.Name, "error", err)
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.servers[s.ID] == s && s.handing == mine {
			s.handing = nil
			a.flush(s)
		}
	})
}

func (a *App) online(l *link, ready proto.Ready) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l.storage, l.session, l.refused = ready.Storage, ready.Session, ""
	for _, s := range a.servers {
		if s.link == l {
			a.enter(s)
		}
	}
}

func (a *App) offline(l *link) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l.session = ""
	for _, s := range a.servers {
		if s.link == l {
			a.away(s)
		}
	}
	a.touch()
}

func (a *App) refused(l *link, why *client.Refused) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if l.refused == why.Reason {
		return // we keep trying, and it keeps saying so
	}
	l.refused = why.Reason
	a.touch()
	if why.TooOld && a.TooOld != nil {
		go a.TooOld()
	}
}

// away forgets what we know from the node of a server. Expects a.mu.
func (a *App) away(s *server) {
	s.caughtUp, s.sending, s.sent, s.handing, s.fetch, s.calls = false, time.Time{}, nil, nil, nil, nil
	clear(s.present)
	if a.call == s.ID {
		a.emit(EventCall, CallEvent{Type: "lost"})
	}
}

func (a *App) frame(l *link, f proto.Frame) {
	var err error
	switch f.Type {
	case proto.TBacklog:
		err = on(a, l, f, func(d proto.Backlog) string { return d.Room }, a.backlog)
	case proto.TMembers:
		err = on(a, l, f, func(d proto.Members) string { return d.Room }, a.members)
	case proto.TMessage:
		err = on(a, l, f, func(d proto.Message) string { return d.Room }, a.message)
	case proto.TAck:
		err = on(a, l, f, func(d proto.Ack) string { return d.Room }, a.acked)
	case proto.TCalls:
		err = on(a, l, f, func(d proto.Calls) string { return d.Room }, func(s *server, d proto.Calls) { a.setCalls(s, d.Calls) })
	case proto.TStill:
		err = on(a, l, f, func(d proto.Still) string { return d.Room }, a.still)
	case proto.TJoined:
		a.callEvent(l, CallEvent{Type: "joined"})
	case proto.TFailed:
		var d proto.CallFailed
		if err = json.Unmarshal(f.Data, &d); err == nil {
			a.callEvent(l, CallEvent{Type: "failed", Reason: d.Reason})
		}
	case proto.TRTC:
		var d proto.RTC
		if err = json.Unmarshal(f.Data, &d); err == nil {
			kind := "answer"
			if d.Target == proto.TargetSub {
				kind = "offer"
			}
			a.callEvent(l, CallEvent{Type: kind, SDP: d.SDP})
		}
	}
	if err != nil {
		slog.Warn("bad frame from node", "type", f.Type, "error", err)
	}
}

// callEvent passes on what a node says about our call, if the call is there.
func (a *App) callEvent(l *link, e CallEvent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.servers[a.call]; s != nil && s.link == l {
		a.emit(EventCall, e)
	}
}

// on decodes a frame and runs handle with the server it is about. Nodes have no
// say in servers that live elsewhere.
func on[T any](a *App, l *link, f proto.Frame, room func(T) string, handle func(*server, T)) error {
	var d T
	if err := json.Unmarshal(f.Data, &d); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.servers {
		if s.link == l && s.keys.Room() == room(d) {
			handle(s, d)
			break
		}
	}
	return nil
}

func (a *App) backlog(s *server, d proto.Backlog) {
	at := s.room()
	for _, item := range d.Items {
		// A chat we only just heard of has news in its history.
		a.receive(s, "", item.Data, s.fresh)
		if s.room() != at || a.servers[s.ID] != s {
			return // the rest is from the room we left, maybe by someone who was removed
		}
		s.Cursor = item.N
	}
	if len(d.Items) > 0 {
		a.saveCursor(s)
	}
	if d.Done && !s.caughtUp {
		s.caughtUp, s.fresh = true, false
		if s.whole() {
			a.whole(s)
		}
		a.introduce(s) // only now do we know what is already there
		a.renewSoon()
		a.sharePictures(s)
		a.catchUp(s)
		a.compare(s)
		for _, chat := range a.servers {
			if chat.Knock == s.ID {
				a.reachOut(chat)
			}
		}
		if a.notes(s) {
			a.inStep()
		}
		a.touch()
	}
}

func (a *App) saveCursor(s *server) {
	if err := a.store.SetCursor(s.ID, s.Storage, s.Cursor); err != nil {
		slog.Error("save position", "error", err)
	}
}

func (a *App) members(s *server, d proto.Members) {
	clear(s.present)
	for _, m := range d.Members {
		data, err := s.keys.Open(m.Profile)
		if err != nil {
			continue // someone with the room id but not the secret
		}
		var p profile
		if json.Unmarshal(data, &p) != nil || p.Key == a.id.Key() || !identity.Verify(p.Key, profileContext, p.Sig, p.parts(s.ID, m.Key)...) {
			continue
		}
		if p.Name, err = store.CleanName(p.Name); err != nil {
			continue
		}
		s.present[m.Session] = p.Key
		if key := a.person(s, m.Session); key != "" && key != a.store.Me() {
			if err := a.store.SetMember(s.ID, key, p.Name); err != nil {
				slog.Error("save member", "error", err)
			}
		}
	}
	if s.Peer != "" && a.onNode(s, s.Peer) {
		a.heard(s)
	}
	a.renewSoon() // whoever came may not know the way to our chat
	if s.fetch != nil && s.present[s.fetch.from] == "" {
		s.fetch = nil
		a.compare(s)
	}
	a.touch()
}

// person returns who is behind another session on the node, or "" if they have no say: we
// don't know them, they removed that device, or it's a private chat of two others. We may
// only hear later whose a device is, so it isn't kept anywhere. Expects a.mu.
func (a *App) person(s *server, session string) string {
	device := s.present[session]
	if device == "" {
		return ""
	}
	key, err := a.store.Person(s.ID, device)
	if err != nil {
		slog.Error("read whose a device is", "error", err)
	}
	if s.Peer != "" && key != s.Peer && key != a.store.Me() {
		return ""
	}
	return key
}

// people lists who else is on the node, with their sessions. That can be us too, on another
// device. Expects a.mu.
func (a *App) people(s *server) map[string][]string {
	out := map[string][]string{}
	for session := range s.present {
		if key := a.person(s, session); key != "" {
			out[key] = append(out[key], session)
		}
	}
	return out
}

// onNode tells whether someone is connected to the node. Expects a.mu.
func (a *App) onNode(s *server, key string) bool {
	return s.caughtUp && len(a.people(s)[key]) > 0
}

// compare starts a comparison with a random member. Everyone online has compared
// with someone before, so one is enough. But if someone brings the history of a chat,
// all devices of the other person may lack that.
func (a *App) compare(s *server) {
	if s.fetch != nil && time.Since(s.fetch.asked) < giveUp && a.person(s, s.fetch.from) != "" {
		return
	}
	s.fetch = nil
	sessions := slices.Concat(slices.Collect(maps.Values(a.people(s)))...) // others have no say
	if !s.caughtUp || len(sessions) == 0 {
		return
	}
	digest, err := a.store.Digest(s.ID)
	if err != nil {
		slog.Error("compare entries", "error", err)
		return
	}
	to := sessions[rand.IntN(len(sessions))]
	if s.Peer != "" {
		to = ""
	}
	a.relay(s, to, packet{Digest: digest, Whole: s.whole()})
}

// compared answers a digest with what we have where it differs from ours.
func (a *App) compared(s *server, from string, asks packet) error {
	ours, err := a.store.Digest(s.ID)
	if err != nil || len(asks.Digest) != len(ours) {
		return err
	}
	differing := store.Differing(ours, asks.Digest)
	if len(differing) == 0 {
		a.agreed(s, a.person(s, from), asks.Whole) // both of us know now
	}
	lists, err := a.store.IDs(s.ID, differing)
	if err != nil {
		return err
	}
	// What doesn't fit has its turn in a later comparison. The order is random so
	// that entries one of us refuses can't keep the rest from being compared.
	rand.Shuffle(len(differing), func(i, j int) { differing[i], differing[j] = differing[j], differing[i] })
	var p packet
	for _, b := range differing {
		if len(p.Buckets) > 0 && (len(p.IDs)+len(lists[b]))*idBytes > batchBytes {
			break
		}
		p.Buckets, p.IDs = append(p.Buckets, b), append(p.IDs, lists[b]...)
	}
	p.All, p.Whole = len(p.Buckets) == len(differing), s.whole()
	a.relay(s, from, p)
	return nil
}

// listed handles what another member has: we offer what they lack in return, and
// start fetching what we lack.
func (a *App) listed(s *server, from string, p packet) error {
	if len(p.Buckets) > 0 {
		lists, err := a.store.IDs(s.ID, p.Buckets)
		if err != nil {
			return err
		}
		theirs := make(map[string]bool, len(p.IDs))
		for _, id := range p.IDs {
			theirs[id] = true
		}
		var offer []string
		for _, ids := range lists {
			for _, id := range ids {
				if !theirs[id] && len(offer)*idBytes < batchBytes {
					offer = append(offer, id)
				}
			}
		}
		if len(offer) > 0 {
			a.relay(s, from, packet{IDs: offer})
		}
	}
	if s.fetch != nil && time.Since(s.fetch.asked) < giveUp {
		return nil // one at a time; we compare again when it's done
	}
	lacking, err := a.store.Lacking(s.ID, p.IDs)
	if err != nil {
		return err
	}
	s.fetch = &fetch{from: from, ids: lacking, all: p.All, whole: p.Whole}
	a.want(s)
	return nil
}

// want asks for the next entries of a fetch, or ends it.
func (a *App) want(s *server) {
	f := s.fetch
	if len(f.ids) > 0 {
		f.asked = time.Now()
		a.relay(s, f.from, packet{Want: f.ids[:min(len(f.ids), wantAtOnce)]})
		return
	}
	s.fetch = nil
	if f.gained {
		a.compare(s) // there may be more than one comparison covers
	} else if f.all {
		a.agreed(s, a.person(s, f.from), f.whole)
	}
}

// agreed is for when someone has nothing that we lack. That could be a lie. So a device that is new goes
// by another one of ours, or waits for a week, in which it asks many others. whole is whether they say that
// they lack nothing: two new devices of ours can lack the same. In our notes there is nobody else to ask.
func (a *App) agreed(s *server, who string, whole bool) {
	if who == "" || who == a.store.Me() && !whole && s.Whole == 0 && s.Peer != who {
		return // they have no say here, see person, or don't know either
	}
	if !s.met {
		s.met = true
		a.renewSoon() // that waited for it
	}
	if !s.wasWhole(24*time.Hour) && (who == a.store.Me() || time.Since(time.UnixMilli(s.Joined)) > newFor) {
		a.whole(s)
	}
}

// ready tells why we can't change something yet for which our app also says who is in a server, or what
// stays there. A device that hasn't met anyone would leave out all that it hasn't heard of.
func (s *server) ready() error {
	if !s.caughtUp {
		return errors.New("not connected to this server's node")
	} else if s.Peer == "" && s.Whole == 0 && !s.met {
		return errors.New("this device is new here. Try again when someone else is online")
	}
	return nil
}

// missed is for when the node may not have all that others wrote while we were away. That is as if we had
// been away for longer than it keeps things.
func (a *App) missed(s *server) {
	a.setWhole(s, min(s.Whole, time.Now().Add(-store.KeepFor).UnixMilli()))
}

// whole tells whether we have everything of a server that others have. What they wrote while we were away
// waits on the node for a month.
func (s *server) whole() bool { return s.caughtUp && s.wasWhole(store.KeepFor) }

// wasWhole tells whether we had everything not longer ago than that. A date that is ahead says nothing:
// our clock was wrong then.
func (s *server) wasWhole(ago time.Duration) bool {
	since := time.Since(time.UnixMilli(s.Whole))
	return since > -time.Minute && since < ago
}

func (a *App) whole(s *server) {
	a.setWhole(s, time.Now().UnixMilli())
	a.keep(s)
}

func (a *App) setWhole(s *server, at int64) {
	s.Whole = at
	if err := a.store.SetWhole(s.ID, at); err != nil {
		slog.Error("save whether we have everything", "error", err)
	}
}

// keep lists what stays of the devices and people who are out, as far as that's up to us.
func (a *App) keep(s *server) {
	if !s.whole() {
		return
	}
	news, err := a.store.Keep(s.ID)
	if err != nil {
		slog.Error("list what stays", "server", s.Name, "error", err)
	} else if news {
		a.recount(s)
		a.flush(s)
	}
}

// answered continues a fetch after entries came in.
func (a *App) answered(s *server) error {
	f := s.fetch
	left, err := a.store.Lacking(s.ID, f.ids)
	if err != nil {
		return err
	}
	if len(left) < len(f.ids) {
		f.gained = true
	} else {
		// They don't have these after all, or we refused them.
		left = left[min(len(left), wantAtOnce):]
	}
	f.ids = left
	a.want(s)
	return nil
}

// resync repairs whatever slipped through, such as entries the node failed to
// store, or a member who left before answering.
func (a *App) resync() {
	tick := time.NewTicker(resyncEvery)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-a.ctx.Done():
			return
		}
		a.mu.Lock()
		for _, s := range a.servers {
			a.flush(s)
			a.compare(s)
		}
		a.mu.Unlock()
	}
}

// sweep drops what was deleted or replaced a while ago, now and once a day.
func (a *App) sweep() {
	for {
		if err := a.store.Sweep(time.Now()); err != nil {
			slog.Error("drop what was deleted", "error", err)
		}
		select {
		case <-time.After(24 * time.Hour):
		case <-a.ctx.Done():
			return
		}
	}
}

func (a *App) message(s *server, d proto.Message) {
	a.receive(s, d.From, d.Data, true) // also if the node couldn't store it
	// Until we have caught up, older payloads are still on their way and the
	// position must not jump past them.
	if d.N > 0 && s.caughtUp {
		s.Cursor = d.N
		a.saveCursor(s)
	}
}

func (a *App) acked(s *server, d proto.Ack) {
	if d.Ref < 0 {
		a.knockStored(d.Ref)
		return
	}
	if len(s.sent) == 0 || s.sent[len(s.sent)-1] != d.Ref {
		return // we sent it twice, since the first confirmation took too long
	}
	if err := a.store.MarkSent(s.sent); err != nil {
		slog.Error("mark sent", "error", err)
		return
	}
	s.sending, s.sent = time.Time{}, nil
	if s.caughtUp {
		s.Cursor = max(s.Cursor, d.N)
		a.saveCursor(s)
	}
	a.refresh(s)
	a.flush(s)
}

// recount is for when other messages may count than before, and with them, what deleted some.
func (a *App) recount(s *server) {
	deleted, err := a.store.Deleted(s.ID)
	if err != nil {
		slog.Error("find deleted files", "error", err)
	}
	for _, id := range deleted {
		a.forget(s, id, true)
	}
	a.refresh(s)
}

// refresh makes the UI read all messages again.
func (a *App) refresh(s *server) {
	channels, err := a.store.Channels(s.ID)
	if err != nil {
		slog.Error("read channels", "error", err)
	}
	for _, c := range channels {
		if c.Kind == "text" {
			a.emit(EventMessages, MessagesEvent{Server: s.ID, Channel: c.ID})
		}
	}
}

// receive handles a sealed packet. live is false for history.
func (a *App) receive(s *server, from string, sealed []byte, live bool) {
	data, err := s.keys.Open(sealed)
	if err != nil {
		slog.Warn("unreadable payload", "error", err)
		return
	}
	var p packet
	if err := json.Unmarshal(data, &p); err != nil {
		slog.Warn("malformed packet", "error", err)
		return
	}

	if len(p.Entries) > 0 {
		// What someone found out by comparing is history, and has been around.
		a.accept(s, p.Entries, live && !p.Answer)
	}
	if p.Knock != nil && s.Peer == "" {
		a.knockedAt(s, *p.Knock) // stored ones come from nobody in particular
	}
	key := a.person(s, from)
	if key == "" || !s.caughtUp {
		// History, or from someone who can't prove to be a member. Or the server may have
		// left them behind in this room, and we haven't read about it yet.
		return
	}
	if p.Typing != "" && key != a.store.Me() {
		a.emit(EventTyping, TypingEvent{Server: s.ID, Channel: p.Typing, Key: key})
	}
	if p.Digest != nil {
		err = a.compared(s, from, p)
	}
	if err == nil && (p.All || len(p.Buckets) > 0 || len(p.IDs) > 0) {
		err = a.listed(s, from, p)
	}
	if err == nil && len(p.Want) > 0 {
		var entries []store.Signed
		if entries, err = a.store.Entries(s.ID, p.Want, batchBytes); err == nil {
			a.relay(s, from, packet{Entries: entries, Answer: true})
		}
	}
	if err == nil && p.Answer && s.fetch != nil && s.fetch.from == from {
		err = a.answered(s)
	}
	if err != nil {
		slog.Error("compare entries", "error", err)
	}
}

func (a *App) notify(s *server, e store.Entry) {
	// The name in the entry is whatever its author wrote there.
	name, err := a.store.NameOf(s.ID, e.Author)
	if err != nil {
		slog.Error("read name", "error", err)
	}
	channel, text := e.Channel, e.Text
	if channel == store.PlanChannel {
		plan, err := store.ReadPlan(text)
		if err != nil {
			return
		}
		channel, text = "", plan.Name
	} else if text == "" && len(e.Files) > 0 {
		text = e.Files[0].Name
	}
	a.emit(EventNotify, NotifyEvent{
		Server: s.ID, Channel: channel, Name: name, Text: text,
		Mention: strings.Contains(e.Text, store.MentionOf(a.store.Me())), Chat: s.Peer != "", Request: s.Request,
	})
}

// accept stores entries, tells the UI which channels changed, and goes where they lead.
func (a *App) accept(s *server, entries []store.Signed, live bool) {
	var channels []string
	refresh := func(channel string) {
		if channel != "" && !slices.Contains(channels, channel) {
			channels = append(channels, channel)
		}
	}
	whose, moves, ours, rules := false, false, false, false
	var deleted []string
	heard := identity.List{Person: a.store.Me()}
	for _, signed := range entries {
		e, fresh, err := a.store.Receive(s.ID, signed)
		if err != nil {
			slog.Warn("rejected entry", "error", err)
			continue
		}
		whose = whose || e.Devices != nil
		if e.Devices != nil && e.Devices.Person == heard.Person {
			heard.Links = append(heard.Links, e.Devices.Links...)
		}
		if e.Devices != nil || e.Seal != nil { // someone removed a device, or a chat can have its first key now
			a.renewSoon()
		}
		if e.Author == s.Peer {
			a.heard(s) // they wrote, so they have it
		}
		if !fresh {
			continue
		}
		if e.Devices != nil && s.Peer == "" {
			a.cameBack(s, e)
		}
		switch e.Kind {
		case store.KindNode, store.KindKey:
			moves = true
		case store.KindChannel, store.KindKeep:
			rules = true
		case store.KindText:
			refresh(e.Channel)
			if s.Request && e.Author == a.store.Me() { // we wrote here before our words brought us back
				if err := a.admit(s); err != nil {
					slog.Error("accept chat", "error", err)
				}
			}
			if live && e.Author != a.store.Me() && time.Since(time.UnixMilli(e.SentAt)) < recent {
				a.notify(s, e)
			}
		case store.KindEdit, store.KindDelete, store.KindReact:
			if channel, _, err := a.store.ChannelOf(s.ID, e.Target); err == nil {
				refresh(channel)
			}
			if e.Kind == store.KindDelete {
				deleted = append(deleted, e.Target)
			}
		case store.KindProfile, store.KindPart:
			a.tidy() // it may have replaced a GIF
			ours = ours || e.Kind == store.KindPart && a.notes(s)
			rules = rules || e.Roles != nil
		}
	}
	for _, id := range deleted {
		a.forget(s, id, false)
	}
	if len(heard.Links) > 0 {
		a.relisted(heard)
		if a.servers[s.ID] != s {
			return // they removed this one
		}
	}
	for _, c := range channels {
		a.emit(EventMessages, MessagesEvent{Server: s.ID, Channel: c})
	}
	if whose || rules {
		a.recount(s) // messages may be from someone else than we thought
	}
	if whose || moves {
		a.follow(s)
	}
	if ours && s.caughtUp {
		a.inStep()
	}
	early := s.early // we may know now who they are from
	s.early = nil
	for _, inv := range early {
		if err := a.answer(s, inv); err != nil {
			slog.Warn("bad knock", "error", err)
		}
	}
	a.touch()
}
