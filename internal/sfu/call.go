package sfu

import (
	"errors"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

var validID = regexp.MustCompile(`^[A-Za-z0-9{}_-]{1,64}$`)

// MaxShares limits how many microphones, screens and cameras one participant can send.
const MaxShares = 8

// What someone's offer may have. Each share takes a section for its picture and one for its sound.
// An app that uses all of its shares needs 15, in 25 KB, and uses them again for the next ones.
const (
	maxSections = 3 * MaxShares
	maxOffer    = 128 << 10
)

// ErrOfferTooLarge means that an offer has more in it than any app needs.
var ErrOfferTooLarge = errors.New("offer too large")

// Call is a set of peers who can receive each other's streams.
type Call struct {
	sfu   *SFU
	turns turns

	mu    sync.Mutex
	peers map[*Peer]struct{}
}

func (s *SFU) NewCall() *Call {
	return &Call{sfu: s, peers: map[*Peer]struct{}{}}
}

// share is a microphone, screen or camera. Its id doubles as the WebRTC stream id.
type share struct {
	id     string
	always bool // sent to everyone without asking, as microphones are
	active bool
	tracks []*track
}

// track is one incoming RTP stream and everyone who gets it.
type track struct {
	owner  *Peer
	remote *webrtc.TrackRemote
	codec  webrtc.RTPCodecCapability
	video  bool

	mu      sync.Mutex
	colours colours
	had     map[*Peer]bool // who got the last full picture and stopped watching
	viewers map[*Peer]*viewer
	since   []*rtp.Packet // the last full picture and what came after it, as long as that isn't much
	last    time.Time     // when we last asked the publisher for a full picture
	wish    uint8         // the number of that wish
	asked   time.Time     // when a viewer last asked us
	full    time.Time     // when all of the last one was there, and zero until then
	until   time.Time     // when we may ask again
	next    time.Time     // the same once it's there, so that viewers can't make them come too often
	waiting bool

	newest uint16    // the last packet,
	open   bool      // whether more of its picture has to come,
	lost   []gap     // and those before it that didn't come yet
	came   time.Time // when we last got one,
	again  time.Time // and when we last asked for lost ones
}

// gap is a lost packet, and when we noticed that.
type gap struct {
	packet uint16
	since  time.Time
}

// viewer is someone who gets a track, and what still has to go out to them before anything else.
type viewer struct {
	track   *track
	share   string
	out     func(*rtp.Packet) error
	colours uint8 // the number under which they hear of the picture's colours, or 0
	before  []*rtp.Packet

	way  *way   // nil for sound, which never waits
	full uint32 // the last full picture that went that way
	cut  bool   // they get nothing until the next one
}

func (v *viewer) send(packet *rtp.Packet, c colours) {
	packet.Extension, packet.Extensions = false, nil
	if packet.Marker && v.colours > 0 { // browsers look for it in a picture's last packet
		_ = packet.SetExtension(v.colours, c[:])
	}
	if v.way == nil {
		v.write(packet)
	} else if !v.way.pass(v, packet) {
		v.track.wantFull()
	}
}

func (v *viewer) write(packet *rtp.Packet) {
	if err := v.out(packet); err != nil {
		slog.Debug("forward packet", "error", err)
	}
}

// next sends the first of what has to go out before anything else.
func (v *viewer) next(c colours) {
	v.send(v.before[0], c)
	v.before = v.before[1:]
}

// Peer is one participant. It has a connection for what it sends and another
// for what it receives, so the two can be renegotiated independently.
type Peer struct {
	call  *Call
	offer func(sdp string)
	pub   *webrtc.PeerConnection
	sub   *webrtc.PeerConnection
	way   *way
	ears  *ears

	// Guarded by call.mu.
	shares  map[string]*share
	watched map[string]bool
	gone    bool

	// subMu serialises changes to sub. Lock it before call.mu, never after.
	subMu    sync.Mutex
	senders  map[*track]*webrtc.RTPSender
	fresh    map[*track]*webrtc.TrackLocalStaticRTP // added since the last offer
	awaiting bool                                   // an offer is out and unanswered
	dirty    bool                                   // something changed in the meantime
}

// Join adds a peer. offer is called with SDP whenever the streams sent to this
// peer change, and the reply belongs in Answer. slow is called with a screen or
// camera that is too much for the peer's line, until it isn't watched any more.
// If others have the same trouble, it isn't the peer's turn to give that up, but
// smaller pictures would help.
func (c *Call) Join(offer func(sdp string), slow func(share string, turn bool)) (*Peer, error) {
	pub, err := c.sfu.connection()
	if err != nil {
		return nil, err
	}
	way, ears := newWay(&c.turns, slow), &ears{}
	sub, err := c.sfu.connection(way.line, ears)
	if err != nil {
		pub.Close()
		return nil, err
	}
	p := &Peer{
		call: c, offer: offer, pub: pub, sub: sub, way: way, ears: ears,
		shares: map[string]*share{}, watched: map[string]bool{},
		senders: map[*track]*webrtc.RTPSender{}, fresh: map[*track]*webrtc.TrackLocalStaticRTP{},
	}
	pub.OnTrack(func(remote *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		p.receive(remote, colourNumber(receiver.GetParameters().HeaderExtensions))
	})
	sub.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			p.refreshVideo()
		}
	})

	c.mu.Lock()
	c.peers[p] = struct{}{}
	c.mu.Unlock()
	go p.sync()
	return p, nil
}

// Close removes the peer and everything it was sharing.
func (p *Peer) Close() {
	c := p.call
	c.mu.Lock()
	if p.gone {
		c.mu.Unlock()
		return
	}
	p.gone = true
	delete(c.peers, p)
	c.mu.Unlock()

	if err := errors.Join(p.pub.Close(), p.sub.Close()); err != nil {
		slog.Debug("close peer", "error", err)
	}
	p.way.close()
	p.subMu.Lock()
	for t := range p.senders {
		t.hide(p, false)
	}
	p.subMu.Unlock()
	c.sync()
}

// Publish announces a share whose media arrives on the stream with the same id.
// Publishing an id again after Unpublish resumes it without renegotiation.
func (p *Peer) Publish(id string, always bool) error {
	if !validID.MatchString(id) {
		return errors.New("invalid share id")
	}
	c := p.call
	c.mu.Lock()
	for other := range c.peers {
		if other != p && other.shares[id] != nil {
			c.mu.Unlock()
			return errors.New("that share id is taken")
		}
	}
	s := p.shares[id]
	if s == nil {
		if len(p.shares) >= MaxShares {
			c.mu.Unlock()
			return errors.New("too many shares")
		}
		s = &share{id: id, always: always}
		p.shares[id] = s
	}
	if s.always != always {
		c.mu.Unlock()
		return errors.New("a microphone can't become a screen")
	}
	s.active = true
	for _, t := range s.tracks {
		t.mu.Lock()
		t.since = nil // that was shared before, and is over
		t.mu.Unlock()
		t.requestKeyframe() // what is shared now may go on without one
	}
	c.mu.Unlock()
	c.sync()
	return nil
}

func (p *Peer) Unpublish(id string) {
	p.call.mu.Lock()
	if s := p.shares[id]; s != nil {
		s.active = false
	}
	p.call.mu.Unlock()
	p.call.sync()
}

// Watch replaces the set of screens and cameras sent to this peer.
func (p *Peer) Watch(ids []string) {
	p.call.mu.Lock()
	p.watched = make(map[string]bool, len(ids))
	for _, id := range ids {
		p.watched[id] = true
	}
	p.call.mu.Unlock()
	p.sync()
}

// Deafen stops all sound to this peer before the others are told, or lets it go on after that. So what they
// see is true. Only what waits for a slow TCP line by then still goes out.
func (p *Peer) Deafen(deaf bool, tell func()) {
	if deaf {
		p.ears.close(true)
	}
	tell()
	p.ears.close(deaf)
}

// Offer handles SDP for what the peer sends, and returns the answer.
func (p *Peer) Offer(sdp string) (string, error) {
	if len(sdp) > maxOffer || strings.Count(sdp, "\nm=") > maxSections {
		return "", ErrOfferTooLarge
	}
	if err := p.pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		return "", err
	}
	// Those of earlier offers count as well.
	if len(p.pub.GetTransceivers()) > maxSections {
		return "", ErrOfferTooLarge
	}
	answer, err := p.pub.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	return describe(p.pub, answer)
}

// Answer handles the reply to an SDP offer for what the peer receives.
func (p *Peer) Answer(sdp string) error {
	p.subMu.Lock()
	if !p.awaiting {
		p.subMu.Unlock()
		return errors.New("unexpected answer")
	}
	if err := p.sub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		p.subMu.Unlock()
		return err
	}
	for t, out := range p.fresh {
		t.show(p, out)
	}
	clear(p.fresh)
	again := p.dirty
	p.awaiting, p.dirty = false, false
	p.subMu.Unlock()

	if again {
		p.sync()
	}
	return nil
}

// describe applies a local description and returns it with our candidates in
// it. Gathering is instant, because all connections share known sockets.
func describe(pc *webrtc.PeerConnection, desc webrtc.SessionDescription) (string, error) {
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(desc); err != nil {
		return "", err
	}
	select {
	case <-gathered:
	case <-time.After(5 * time.Second):
		return "", errors.New("timed out gathering addresses")
	}
	return pc.LocalDescription().SDP, nil
}

// receive copies packets from a publisher to all of its subscribers. The publisher tells a picture's
// colours under the given number.
func (p *Peer) receive(remote *webrtc.TrackRemote, number uint8) {
	p.call.mu.Lock()
	s := p.shares[remote.StreamID()]
	video := remote.Kind() == webrtc.RTPCodecTypeVideo
	// One track of each kind, and microphones don't have a picture: they reach
	// people who never asked for it.
	if s == nil || p.gone || (video && s.always) || slices.ContainsFunc(s.tracks, func(t *track) bool { return t.video == video }) {
		p.call.mu.Unlock()
		slog.Debug("ignoring unannounced track", "stream", remote.StreamID())
		return
	}
	codec := remote.Codec().RTPCodecCapability
	if !video {
		codec = red
	}
	t := &track{owner: p, remote: remote, codec: codec, video: video, colours: coloursFrom(nil), viewers: map[*Peer]*viewer{}, had: map[*Peer]bool{}}
	s.tracks = append(s.tracks, t)
	p.call.mu.Unlock()
	p.call.sync()

	buf := make([]byte, 1600)
	var packet rtp.Packet
	var full uint32            // the last full picture,
	var first, got, all uint16 // its first packet, and how many of all came
	for {
		if video {
			t.askForLost()
			// The library keeps what was sent again until something new comes. That can take a second
			// when a screen stands still, and longer on a slow line. So we never wait long.
			_ = remote.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		}
		n, _, err := remote.Read(buf)
		if late, ok := errors.AsType[net.Error](err); ok && late.Timeout() {
			continue
		}
		if err != nil {
			return // the publisher left
		}
		if err := packet.Unmarshal(buf[:n]); err != nil {
			continue
		}
		// Extension ids are negotiated per connection, so the publisher's would
		// mean something else to a subscriber, and `send` leaves them out.
		said := packet.GetExtension(number)
		t.mu.Lock()
		if video && !t.isNew(&packet) {
			t.mu.Unlock()
			continue
		}
		if video && (packet.Timestamp == full || startsFullPicture(remote.Codec().MimeType, packet.Payload)) {
			if packet.Timestamp != full {
				full, first, got, all = packet.Timestamp, packet.SequenceNumber, 0, 0
				t.full, t.since = time.Time{}, []*rtp.Packet{}
				clear(t.had)
				t.lost = slices.DeleteFunc(t.lost, func(g gap) bool { return g.packet-first > 1<<15 }) // nobody needs those now
			}
			got++
			if packet.Marker {
				all = packet.SequenceNumber - first + 1
			}
			switch {
			case !t.full.IsZero():
			case all > 0 && got >= all:
				t.full, t.until = time.Now(), t.next
			default:
				t.until = time.Now().Add(2 * keyframeInterval) // on a slow line browsers take breaks of a second
			}
		}
		if said != nil || packet.Marker && packet.Timestamp == full {
			t.colours = coloursFrom(said) // a full picture that says nothing takes back what was said
		}
		if len(t.since) >= 1000 || all > 0 && len(t.since) >= 3*int(all) {
			t.since = nil // another full picture is less than that
		} else if t.since != nil {
			t.since = append(t.since, packet.Clone())
		}
		for _, v := range t.viewers {
			if len(v.before) > 0 {
				v.before = append(v.before, packet.Clone())
				v.next(t.colours) // besides those from catchUp, or a moving screen would stay behind
			} else {
				v.send(&packet, t.colours)
			}
		}
		t.mu.Unlock()
	}
}

// keepFor is how old a full picture may be that someone gets first. It's what they see until the
// rest is there, and it can show what was closed before they came.
const keepFor = 10 * time.Second

// show sends the track to someone from now on. They get the last full picture first if we still
// have it: another one would take a while, and the publisher's line would have to carry it. Apps
// take no picture twice, so whoever comes back to the same one needs another.
func (t *track) show(p *Peer, out *webrtc.TrackLocalStaticRTP) {
	t.mu.Lock()
	v := &viewer{track: t, share: t.remote.StreamID(), out: out.WriteRTP, colours: colourNumber(p.senders[t].GetParameters().HeaderExtensions)}
	if t.video {
		v.way = p.way
	} else {
		v.out = p.ears.hear(v.out)
	}
	t.viewers[p] = v
	old := !t.full.IsZero() && time.Since(t.full) > keepFor
	kept := len(t.since) > 0 && !old && !t.had[p]
	if kept {
		v.before = slices.Clone(t.since)
		go t.catchUp(v)
	}
	t.mu.Unlock()
	if !kept {
		t.requestKeyframe()
	}
}

// catchUp sends a packet every two milliseconds, which is 5 Mbit/s. All at once would hold up the
// voices on a slow line.
func (t *track) catchUp(v *viewer) {
	for begin, sent := time.Now(), int64(0); ; time.Sleep(time.Millisecond) {
		t.mu.Lock()
		for ; len(v.before) > 0 && sent <= time.Since(begin).Milliseconds()/2; sent++ {
			v.next(t.colours)
		}
		done := len(v.before) == 0
		t.mu.Unlock()
		if done {
			return
		}
	}
}

// hide stops that. Whoever is still in the call can come back.
func (t *track) hide(p *Peer, back bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.viewers, p)
	if back {
		t.had[p] = !t.full.IsZero()
	}
}

// keyframeInterval bounds how often viewers can make a publisher send a full
// picture, which is expensive for everyone watching.
const keyframeInterval = 750 * time.Millisecond

func (t *track) requestKeyframe() {
	if !t.video {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.wantFull()
}

func (t *track) wantFull() {
	t.asked = time.Now()
	if !t.waiting {
		t.ask()
	}
}

// ask makes the publisher send a full picture, once the last one is there. On a slow line that
// takes seconds, and if everyone who waits for it made it start over, it would never arrive.
// Wishes get lost as well. So each goes out until its picture comes, with a number that browsers
// answer once.
func (t *track) ask() {
	if now := time.Now(); now.After(t.until) {
		if t.asked.Before(t.last) {
			return // it never came, and nobody waits any more
		}
		t.last = now
		t.until = now.Add(2 * keyframeInterval) // a still screen has one picture a second
		t.next = now.Add(keyframeInterval)
		if len(t.viewers) == 0 {
			// It can be over before anyone watches. But browsers ignore a wish within 300 ms of the
			// last one, however often we repeat it.
			t.next = now.Add(keyframeInterval / 2)
		}
		t.wish++
	}
	if t.full.Before(t.last) {
		_ = t.owner.pub.WriteRTCP([]rtcp.Packet{&rtcp.FullIntraRequest{FIR: []rtcp.FIREntry{{SSRC: uint32(t.remote.SSRC()), SequenceNumber: t.wish}}}})
	}
	t.waiting = true
	time.AfterFunc(50*time.Millisecond, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.waiting = false
		// Who starts to watch asks twice. Mostly the first picture serves both, and another
		// would only make everyone's blurry again.
		if t.full.Before(t.asked) {
			t.ask()
		}
	})
}

// isNew says whether a packet wasn't here yet, as browsers send some twice, and takes note of those
// that are missing before it.
func (t *track) isNew(packet *rtp.Packet) bool {
	n := packet.SequenceNumber
	if i := slices.IndexFunc(t.lost, func(g gap) bool { return g.packet == n }); i >= 0 {
		t.lost = slices.Delete(t.lost, i, i+1)
	} else if t.lost != nil && t.newest-n < 1<<15 {
		return false
	} else {
		if t.lost == nil {
			t.lost = []gap{} // the first packet
		} else if len(t.lost)+int(n-t.newest) > 500 {
			// Too much is missing. By themselves, browsers wait for three seconds before they want
			// another full picture.
			t.lost = []gap{}
			if len(t.viewers) > 0 {
				t.wantFull()
			}
		} else {
			for t.newest++; t.newest != n; t.newest++ {
				t.lost = append(t.lost, gap{t.newest, time.Now()})
			}
		}
		t.newest, t.open = n, !packet.Marker
	}
	t.came = time.Now()
	return true
}

// askForLost asks the publisher for what got lost, until it comes. The library would go on after
// that, as it doesn't notice (pion/webrtc issue 3063).
//
// Browsers send whatever waits within two seconds, even if the line can't take that, and then most
// of it gets lost. So we ask for nothing while a picture is on its way, and never for much at once.
func (t *track) askForLost() {
	t.mu.Lock()
	defer t.mu.Unlock()
	quiet := time.Since(t.came)
	if time.Since(t.again) < 100*time.Millisecond || t.open && quiet < 100*time.Millisecond {
		return
	}
	t.lost = slices.DeleteFunc(t.lost, func(g gap) bool { return time.Since(g.since) > 10*time.Second })
	var lost []uint16
	for _, g := range t.lost[:min(len(t.lost), 64)] {
		lost = append(lost, g.packet)
	}
	// When the end of a picture gets lost, nothing shows us that before the next one. Browsers
	// ignore numbers that they haven't used yet.
	for n := t.newest + 1; t.open && quiet < 2*keyframeInterval && len(lost) < 64; n++ {
		lost = append(lost, n)
	}
	if len(lost) > 0 {
		t.again = time.Now()
		_ = t.owner.pub.WriteRTCP([]rtcp.Packet{&rtcp.TransportLayerNack{MediaSSRC: uint32(t.remote.SSRC()), Nacks: rtcp.NackPairsFromSequenceNumbers(lost)}})
	}
}

// startsFullPicture tells whether a packet begins a picture that needs no others. The
// picture is encrypted, but what WebRTC writes in front of it isn't.
func startsFullPicture(codec string, payload []byte) bool {
	switch codec {
	case webrtc.MimeTypeVP8:
		var p codecs.VP8Packet
		picture, err := p.Unmarshal(payload)
		return err == nil && p.S == 1 && p.PID == 0 && len(picture) > 0 && picture[0]&1 == 0
	case webrtc.MimeTypeVP9:
		var p codecs.VP9Packet
		_, err := p.Unmarshal(payload)
		return err == nil && p.B && !p.P
	}
	return false
}

func (p *Peer) refreshVideo() {
	p.subMu.Lock()
	defer p.subMu.Unlock()
	for t := range p.senders {
		t.requestKeyframe()
	}
}

// sync brings every peer's received streams up to date.
func (c *Call) sync() {
	c.mu.Lock()
	peers := make([]*Peer, 0, len(c.peers))
	for p := range c.peers {
		peers = append(peers, p)
	}
	c.mu.Unlock()
	for _, p := range peers {
		go p.sync()
	}
}

func (p *Peer) wanted() (tracks []*track, gone bool) {
	p.call.mu.Lock()
	defer p.call.mu.Unlock()
	for other := range p.call.peers {
		if other == p {
			continue
		}
		for _, s := range other.shares {
			if s.active && (s.always || p.watched[s.id]) {
				tracks = append(tracks, s.tracks...)
			}
		}
	}
	return tracks, p.gone
}

func (p *Peer) sync() {
	p.subMu.Lock()
	defer p.subMu.Unlock()
	if p.awaiting {
		p.dirty = true
		return
	}
	want, gone := p.wanted()
	if gone {
		return
	}

	changed := false
	for t, sender := range p.senders {
		if !slices.Contains(want, t) {
			if err := p.sub.RemoveTrack(sender); err != nil {
				slog.Debug("remove track", "error", err)
			}
			delete(p.senders, t)
			delete(p.fresh, t)
			t.hide(p, true)
			changed = true
		}
	}
	for _, t := range want {
		if p.senders[t] != nil {
			continue
		}
		out, err := webrtc.NewTrackLocalStaticRTP(t.codec, t.remote.Kind().String(), t.remote.StreamID())
		if err != nil {
			slog.Error("forward track", "error", err)
			continue
		}
		sender, err := p.sub.AddTrack(out)
		if err != nil {
			slog.Error("add track", "error", err)
			continue
		}
		p.senders[t], p.fresh[t] = sender, out
		changed = true
		go listen(sender, t)
	}
	if !changed {
		return
	}

	offer, err := p.sub.CreateOffer(nil)
	if err == nil {
		var sdp string
		if sdp, err = describe(p.sub, offer); err == nil {
			p.awaiting = true
			p.offer(sdp)
			return
		}
	}
	slog.Error("offer streams", "error", err)
}

// listen passes a viewer's requests for a fresh picture on to the publisher.
// Reading is also what drives retransmission of lost packets.
func listen(sender *webrtc.RTPSender, t *track) {
	for {
		packets, _, err := sender.ReadRTCP()
		if err != nil {
			return
		}
		for _, packet := range packets {
			switch packet.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				t.requestKeyframe()
			}
		}
	}
}
