package sfu

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

func freePort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func newSFU(t *testing.T) *SFU {
	t.Helper()
	s, err := New(Config{Port: freePort(t)})
	for range 5 { // another test can take the port before we do
		if err == nil {
			break
		}
		s, err = New(Config{Port: freePort(t)})
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// stream counts what a client receives for one share.
type stream struct {
	packets, bytes, lost atomic.Int64
	codec                atomic.Value
	colours              atomic.Value // what the last picture that says it has
}

// client stands in for the app's side of a call.
type client struct {
	interceptor.NoOp
	t        *testing.T
	peer     *Peer
	pub, sub *webrtc.PeerConnection
	wishes   atomic.Int64 // for full pictures
	deaf     atomic.Int64 // how many of those get lost first
	asked    atomic.Int64 // for lost packets
	partly   atomic.Bool  // more of the same picture comes
	slips    atomic.Bool  // the next packet gets lost, and comes again when the node asks for it
	mute     atomic.Int64 // how many times that gets lost as well
	left     atomic.Bool
	colours  atomic.Value // what we say that our pictures have

	mu       sync.Mutex
	received map[string]*stream
}

func join(t *testing.T, call *Call) *client {
	t.Helper()
	c := &client{t: t, received: map[string]*stream{}}
	// Unlike browsers, the library doesn't know RED and colours by itself.
	media := &webrtc.MediaEngine{}
	if err := errors.Join(
		media.RegisterDefaultCodecs(),
		media.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: red, PayloadType: 63}, webrtc.RTPCodecTypeAudio),
		media.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: colourSpace}, webrtc.RTPCodecTypeVideo),
	); err != nil {
		t.Fatal(err)
	}
	line := &interceptor.Registry{}
	line.Add(c)
	if err := webrtc.RegisterDefaultInterceptors(media, line); err != nil {
		t.Fatal(err)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(media), webrtc.WithInterceptorRegistry(line))
	var err error
	if c.pub, err = api.NewPeerConnection(webrtc.Configuration{}); err != nil {
		t.Fatal(err)
	}
	if c.sub, err = api.NewPeerConnection(webrtc.Configuration{}); err != nil {
		t.Fatal(err)
	}
	c.sub.OnTrack(c.count)
	offers := make(chan string, 64)
	if c.peer, err = call.Join(func(sdp string) { offers <- sdp }, func(string, bool) {}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case sdp := <-offers:
				c.answer(sdp)
			case <-done:
				return
			}
		}
	}()
	t.Cleanup(func() { close(done); c.leave() })
	return c
}

// NewInterceptor and BindLocalStream make the client's line lose a packet. Like browsers, it sends
// some twice when the node asks for them.
func (c *client) NewInterceptor(string) (interceptor.Interceptor, error) { return c, nil }

func (c *client) BindLocalStream(info *interceptor.StreamInfo, line interceptor.RTPWriter) interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, a interceptor.Attributes) (int, error) {
		again := header.SSRC != info.SSRC
		if again && c.mute.Add(-1) >= 0 || !again && info.MimeType != red.MimeType && c.slips.Swap(false) {
			return len(payload), nil
		}
		if again {
			twice := *header
			twice.SequenceNumber++
			_, _ = line.Write(&twice, payload, a)
		}
		return line.Write(header, payload, a)
	})
}

func (c *client) leave() {
	c.left.Store(true)
	c.peer.Close()
	c.pub.Close()
	c.sub.Close()
}

func (c *client) answer(sdp string) {
	// Pion starts over with new keys if another offer comes before it began with the first, and
	// then the two may never find each other. Browsers keep theirs.
	for !c.left.Load() && c.sub.RemoteDescription() != nil && c.sub.ICEConnectionState() == webrtc.ICEConnectionStateNew {
		time.Sleep(time.Millisecond)
	}
	if err := c.sub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		if !c.left.Load() {
			c.t.Errorf("apply offer: %v", err)
		}
		return
	}
	answer, err := c.sub.CreateAnswer(nil)
	if err == nil {
		err = c.sub.SetLocalDescription(answer)
	}
	if err == nil {
		err = c.peer.Answer(answer.SDP)
	}
	if err != nil && !c.left.Load() {
		c.t.Errorf("answer: %v", err)
	}
}

func (c *client) count(remote *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
	s := c.stream(remote.StreamID())
	s.codec.Store(remote.Codec().MimeType)
	number := colourNumber(receiver.GetParameters().HeaderExtensions)
	last, started := uint16(0), false
	for {
		p, _, err := remote.ReadRTP()
		if err != nil {
			return
		}
		s.packets.Add(1)
		s.bytes.Add(int64(len(p.Payload)))
		if gap := p.SequenceNumber - last; started && gap > 1 && gap < 1<<15 {
			s.lost.Add(int64(gap - 1))
		}
		last, started = p.SequenceNumber, true
		if p.Marker && number > 0 {
			s.colours.Store(slices.Clone(p.GetExtension(number)))
		}
	}
}

func (c *client) stream(id string) *stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.received[id] == nil {
		c.received[id] = &stream{}
	}
	return c.received[id]
}

// share publishes a stream and returns a function that sends one packet on it. Without a
// payload, the packet gets lost.
func (c *client) share(id, mime string, always bool) func(payload []byte, step uint32) {
	c.t.Helper()
	rate := uint32(90000)
	if mime == webrtc.MimeTypeOpus {
		rate = 48000
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mime, ClockRate: rate}, "t", id)
	if err != nil {
		c.t.Fatal(err)
	}
	sender, err := c.pub.AddTrack(track)
	if err != nil {
		c.t.Fatal(err)
	}
	go func() {
		var wish uint8
		for {
			packets, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, p := range packets {
				switch p := p.(type) {
				case *rtcp.FullIntraRequest:
					// Browsers answer each number once.
					if n := p.FIR[0].SequenceNumber; c.deaf.Add(-1) < 0 && n != wish {
						wish = n
						c.wishes.Add(1)
					}
				case *rtcp.TransportLayerNack:
					for _, pair := range p.Nacks {
						c.asked.Add(int64(len(pair.PacketList())))
					}
				}
			}
		}
	}()
	if err := c.peer.Publish(id, always); err != nil {
		c.t.Fatal(err)
	}
	offer, err := c.pub.CreateOffer(nil)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.pub.SetLocalDescription(offer); err != nil {
		c.t.Fatal(err)
	}
	sdp, err := c.peer.Offer(offer.SDP)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.pub.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		c.t.Fatal(err)
	}
	var seq uint16
	var ts uint32
	return func(payload []byte, step uint32) {
		seq++
		ts += step
		if payload == nil {
			return
		}
		packet := &rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: ts, Marker: !c.partly.Load()}, Payload: payload}
		if said, _ := c.colours.Load().([]byte); said != nil && packet.Marker {
			_ = packet.SetExtension(colourNumber(sender.GetParameters().HeaderExtensions), said)
		}
		_ = track.WriteRTP(packet)
	}
}

// keep sends small packets until the test ends.
func (c *client) keep(send func([]byte, uint32)) {
	done := make(chan struct{})
	c.t.Cleanup(func() { close(done) })
	go func() {
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				send(make([]byte, 100), 900)
			case <-done:
				return
			}
		}
	}()
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

// flows reports whether packets are arriving for a share right now.
func (c *client) flows(id string) bool {
	s := c.stream(id)
	before := s.packets.Load()
	time.Sleep(150 * time.Millisecond)
	return s.packets.Load() > before
}

func TestCall(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob := join(t, call), join(t, call)
	alice.keep(alice.share("alice-mic", webrtc.MimeTypeOpus, true))
	bob.keep(bob.share("bob-mic", webrtc.MimeTypeOpus, true))
	alice.keep(alice.share("alice-screen", webrtc.MimeTypeVP9, false))

	eventually(t, "microphones reach everyone", func() bool { return alice.flows("bob-mic") && bob.flows("alice-mic") })
	if bob.flows("alice-screen") {
		t.Fatal("a screen was sent to someone who is not watching it")
	}
	if alice.flows("alice-mic") {
		t.Fatal("a participant hears themselves")
	}

	if codec := bob.stream("alice-mic").codec.Load(); codec != red.MimeType {
		t.Errorf("a voice comes as %v, so what is in its packets would play as noise", codec)
	}

	before := alice.wishes.Load()
	bob.peer.Watch([]string{"alice-screen"})
	eventually(t, "a watched screen arrives", func() bool { return bob.flows("alice-screen") })
	eventually(t, "a new viewer triggers a full picture", func() bool { return alice.wishes.Load() > before })

	// Someone who joins later gets everything already going on.
	carol := join(t, call)
	carol.peer.Watch([]string{"alice-screen"})
	eventually(t, "late joiners catch up", func() bool {
		return carol.flows("alice-mic") && carol.flows("bob-mic") && carol.flows("alice-screen")
	})

	bob.peer.Watch(nil)
	eventually(t, "unwatching stops the stream", func() bool { return !bob.flows("alice-screen") })
	if !carol.flows("alice-screen") {
		t.Fatal("one viewer leaving stopped the stream for another")
	}

	alice.peer.Unpublish("alice-screen")
	eventually(t, "stopping a share stops it for viewers", func() bool { return !carol.flows("alice-screen") })
	if err := alice.peer.Publish("alice-screen", false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a share can be resumed", func() bool { return carol.flows("alice-screen") })

	if err := bob.peer.Publish("alice-screen", false); err == nil {
		t.Error("a share id could be hijacked")
	}

	alice.leave()
	eventually(t, "leaving ends all of a participant's streams", func() bool { return !carol.flows("alice-mic") })
	if !carol.flows("bob-mic") {
		t.Fatal("one participant leaving disturbed another")
	}
}

// Behind a router, people outside use the public address and people inside the
// local one, so both have to be offered.
func TestPublicAddress(t *testing.T) {
	const public = "192.0.2.1" // reserved for documentation, so nothing answers
	port := freePort(t)
	s, err := New(Config{Port: port, PublicIPs: []string{public}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	call := s.NewCall()
	alice, bob := join(t, call), join(t, call)
	alice.keep(alice.share("voice", webrtc.MimeTypeOpus, true))
	if sdp := alice.pub.RemoteDescription().SDP; !strings.Contains(sdp, fmt.Sprintf(" %s %d typ host", public, port)) {
		t.Errorf("the public address isn't offered:\n%s", sdp)
	}
	eventually(t, "Bob hears Alice on the local network", func() bool { return bob.flows("voice") })
}

// reaches tells whether a call connects if the only way to it is one address.
func reaches(t *testing.T, s *SFU, protocol, address string, port int) bool {
	t.Helper()
	var settings webrtc.SettingEngine
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeTCP4})
	settings.SetIncludeLoopbackCandidate(true)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	connected := make(chan struct{})
	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if state == webrtc.ICEConnectionStateConnected {
			close(connected)
		}
	})
	peer, err := s.NewCall().Join(func(string) {}, func(string, bool) {})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
		t.Fatal(err)
	}
	offer, err := pc.CreateOffer(nil)
	if err == nil {
		err = pc.SetLocalDescription(offer)
	}
	if err != nil {
		t.Fatal(err)
	}
	sdp, err := peer.Offer(offer.SDP)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for line := range strings.Lines(sdp) {
		if !strings.HasPrefix(line, "a=candidate:") ||
			strings.Contains(line, fmt.Sprintf(" %s ", protocol)) && strings.Contains(line, fmt.Sprintf(" %s %d typ ", address, port)) {
			kept = append(kept, line)
		}
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: strings.Join(kept, "")}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-connected:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

// Whatever is said to be public, the addresses that we really have must work. They
// can be among the public ones, as on most rented servers.
func TestEveryAddress(t *testing.T) {
	var own []string
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range ifaces {
		if ip := a.(*net.IPNet).IP; ip.To4() != nil && !ip.IsLinkLocalUnicast() {
			own = append(own, ip.String())
		}
	}
	const public = "192.0.2.1"
	for name, ips := range map[string][]string{
		"none": nil, "another": {public}, "our own": own, "both": append([]string{public}, own...),
		"twice": append([]string{public, public}, append(own, own...)...),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			listener, err := net.Listen("tcp", ":0")
			if err != nil {
				t.Fatal(err)
			}
			port, tcp := freePort(t), listener.Addr().(*net.TCPAddr).Port
			s, err := New(Config{Port: port, PublicIPs: ips, Listener: listener})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			for _, ip := range own {
				if !reaches(t, s, "udp", ip, port) {
					t.Errorf("%s can't be reached over UDP", ip)
				}
				if !reaches(t, s, "tcp", ip, tcp) {
					t.Errorf("%s can't be reached over TCP", ip)
				}
			}
		})
	}
}

// badLine loses what the client says about the way it takes, and what the node says to get to know it.
type badLine struct {
	net.PacketConn
	lost atomic.Int64
}

func (l *badLine) WriteTo(p []byte, to net.Addr) (int, error) {
	if m := (&stun.Message{Raw: p}); stun.IsMessage(p) && m.Decode() == nil && m.Contains(stun.AttrUseCandidate) {
		return len(p), nil
	}
	return l.PacketConn.WriteTo(p, to)
}

func (l *badLine) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, from, err := l.PacketConn.ReadFrom(p)
		if n == 0 || p[0] < 20 || p[0] > 63 {
			return n, from, err
		}
		l.lost.Add(1)
	}
}

// Whoever joins hears nobody until they are connected, so nothing that gets lost may take a second.
func TestJoinOnBadLine(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	line := &badLine{PacketConn: conn}
	mux := ice.NewUDPMuxDefault(ice.UDPMuxParams{UDPConn: line})
	defer mux.Close()
	var settings webrtc.SettingEngine
	settings.SetICEUDPMux(mux)
	settings.SetIncludeLoopbackCandidate(true)
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	peer, err := newSFU(t).NewCall().Join(func(string) {}, func(string, bool) {})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	_, err = pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio)
	offer, more := pc.CreateOffer(nil)
	if err := errors.Join(err, more, pc.SetLocalDescription(offer)); err != nil {
		t.Fatal(err)
	}
	answer, err := peer.Offer(offer.SDP)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	eventually(t, "the node tries three times", func() bool { return line.lost.Load() >= 3 })
	if took := time.Since(start); took > time.Second {
		t.Errorf("the node took %v to try three times", took)
	}
}

// An app can use all of its shares, and no offer may have much more than that.
func TestOfferTooLarge(t *testing.T) {
	call := newSFU(t).NewCall()
	offer := func(sections int) string {
		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		for range sections {
			if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio); err != nil {
				t.Fatal(err)
			}
		}
		offer, err := pc.CreateOffer(nil)
		if err != nil {
			t.Fatal(err)
		}
		return offer.SDP
	}
	all := offer(2*MaxShares - 1)
	for what, c := range map[string]struct {
		offers []string
		want   error
	}{
		"all shares":        {[]string{all}, nil},
		"all shares, again": {[]string{all, all, all}, nil},
		"many sections":     {[]string{offer(maxSections + 1)}, ErrOfferTooLarge},
		"long":              {[]string{all + strings.Repeat("a=x\r\n", maxOffer/5)}, ErrOfferTooLarge},
		"too many together": {[]string{all, renamed(all)}, ErrOfferTooLarge},
	} {
		peer, err := call.Join(func(string) {}, func(string, bool) {})
		if err != nil {
			t.Fatal(err)
		}
		for _, sdp := range c.offers {
			_, err = peer.Offer(sdp)
		}
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", what, err, c.want)
		}
		peer.Close()
	}
}

// renamed gives the sections of an offer other names, so that they count as new ones.
func renamed(sdp string) string {
	sdp = strings.ReplaceAll(sdp, "a=mid:", "a=mid:n")
	return regexp.MustCompile(`a=group:BUNDLE.*`).ReplaceAllStringFunc(sdp, func(group string) string {
		return strings.ReplaceAll(group, " ", " n")
	})
}

// Microphones reach everyone, so nothing else may pass for one.
func TestMicrophoneIsOnlySound(t *testing.T) {
	call := newSFU(t).NewCall()
	mallory, bob := join(t, call), join(t, call)
	mallory.keep(mallory.share("picture", webrtc.MimeTypeVP8, true))
	mallory.keep(mallory.share("voice", webrtc.MimeTypeOpus, true))
	mallory.keep(mallory.share("screen", webrtc.MimeTypeVP8, false))
	if err := mallory.peer.Publish("screen", true); err == nil {
		t.Error("a screen became a microphone")
	}
	eventually(t, "Bob hears the voice", func() bool { return bob.flows("voice") })
	for _, id := range []string{"picture", "screen"} {
		if n := bob.stream(id).packets.Load(); n > 0 {
			t.Errorf("Bob received %d packets of the %s", n, id)
		}
	}
}

// Asking for what is there by now, or while more of a picture comes, would flood a line that has
// trouble already.
func TestLostPacket(t *testing.T) {
	call := newSFU(t).NewCall()
	alice := join(t, call)
	send := alice.share("screen", webrtc.MimeTypeVP9, false)
	eventually(t, "Alice is connected", func() bool {
		return alice.pub.ConnectionState() == webrtc.PeerConnectionStateConnected
	})
	asked := func(step uint32, lose func()) int64 {
		alice.asked.Store(0)
		for i := range 100 {
			if i == 20 {
				lose()
			}
			send(make([]byte, 100), step)
			time.Sleep(10 * time.Millisecond)
		}
		return alice.asked.Load()
	}
	if n := asked(900, func() { alice.slips.Store(true) }); n != 1 {
		t.Errorf("the node asked %d times for a packet that then came, want 1", n)
	}
	if n := asked(900, func() { send(nil, 900) }); n < 2 {
		t.Errorf("the node asked %d times for a packet that never came, want more", n)
	}
	send([]byte{0x08, 1, 2, 3}, 900) // a full picture
	time.Sleep(50 * time.Millisecond)
	if n := asked(900, func() {}); n != 0 {
		t.Errorf("the node asked %d times for what nobody needs any more", n)
	}
	alice.partly.Store(true)
	if n := asked(0, func() { alice.slips.Store(true) }); n != 0 {
		t.Errorf("the node asked %d times while more of the picture came", n)
	}
	eventually(t, "the node asks", func() bool { return alice.asked.Load() > 0 })
}

// After a moment without a line too much is missing to ask for all of it. A browser that watches would
// wait for three seconds before it wants a full picture.
func TestTooMuchLost(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob := join(t, call), join(t, call)
	send := alice.share("screen", webrtc.MimeTypeVP9, false)
	bob.peer.Watch([]string{"screen"})
	eventually(t, "Bob gets the screen", func() bool {
		send([]byte{0x08, 1, 2, 3}, 900)
		return bob.stream("screen").packets.Load() > 0
	})
	time.Sleep(2 * keyframeInterval)
	wishes := alice.wishes.Load()
	for range 600 {
		send(nil, 900)
	}
	send([]byte{0x48, 1, 2, 3}, 900)
	eventually(t, "the node asks for a full picture", func() bool { return alice.wishes.Load() > wishes })
}

// Who starts to watch asks for a full picture twice. Another costs everyone sharpness, but
// someone who asks after it began to arrive may have lost it.
func TestFullPictures(t *testing.T) {
	for codec, begins := range map[string][2][]byte{ // full pictures, and others
		webrtc.MimeTypeVP9: {{0x08, 1, 2, 3}, {0x48, 1, 2, 3}},
		webrtc.MimeTypeVP8: {{0x10, 0, 2, 3}, {0x10, 1, 2, 3}},
	} {
		for what, test := range map[string]struct {
			answer               []byte
			deaf                 int64
			slow, holed, askLate bool
			late, cut            bool
			mute, want           int64
		}{
			"the first serves both":        {answer: begins[0], want: 1},
			"the wish gets lost":           {answer: begins[0], deaf: 3, want: 1},
			"it takes a while":             {answer: begins[0], slow: true, want: 1},
			"a part of it gets lost":       {answer: begins[0], slow: true, holed: true, want: 2},
			"a part of it comes again":     {answer: begins[0], slow: true, late: true, want: 1},
			"its end comes again":          {answer: begins[0], slow: true, cut: true, want: 1},
			"its end takes a second":       {answer: begins[0], slow: true, cut: true, mute: 9, want: 1},
			"one part comes, another not":  {answer: begins[0], slow: true, holed: true, late: true, want: 2},
			"it gets lost":                 {answer: begins[0], askLate: true, want: 2},
			"the publisher doesn't answer": {answer: begins[1], want: 2},
		} {
			t.Run(strings.TrimPrefix(codec, "video/")+" "+what, func(t *testing.T) {
				t.Parallel()
				call := newSFU(t).NewCall()
				alice, bob := join(t, call), join(t, call)
				alice.keep(alice.share("mic", webrtc.MimeTypeOpus, true))
				eventually(t, "Bob hears Alice", func() bool { return bob.flows("mic") })
				alice.deaf.Store(test.deaf)
				send := alice.share("screen", codec, false)
				bob.peer.Watch([]string{"screen"})
				var screen *track
				eventually(t, "the screen reaches the node", func() bool {
					send(begins[1], 900)
					call.mu.Lock()
					defer call.mu.Unlock()
					if tracks := alice.peer.shares["screen"].tracks; len(tracks) > 0 {
						screen = tracks[0]
					}
					return screen != nil
				})
				eventually(t, "the node asks", func() bool { return alice.wishes.Load() == 1 })
				screen.requestKeyframe()
				alice.partly.Store(test.slow)
				send(test.answer, 900)
				for start := time.Now(); test.slow && time.Since(start) < 2*keyframeInterval; {
					screen.requestKeyframe()
					time.Sleep(50 * time.Millisecond)
					send(test.answer, 0)
				}
				if test.holed {
					send(nil, 0)
				}
				if test.late {
					alice.slips.Store(true)
					send(test.answer, 0)
				}
				if alice.partly.Swap(false) {
					alice.mute.Store(test.mute)
					alice.slips.Store(test.cut)
					send(test.answer, 0)
				}
				time.Sleep(200 * time.Millisecond)
				if n := alice.wishes.Load(); n != 1 {
					t.Errorf("the node asked %d times before it had the first full picture", n)
				}
				if test.askLate {
					screen.requestKeyframe()
					send(test.answer, 0) // browsers send some of it twice
				}
				time.Sleep(3 * keyframeInterval) // the node asks again after two, and once more after four
				if n := alice.wishes.Load(); n != test.want {
					t.Errorf("the node asked for %d full pictures, want %d", n, test.want)
				}
				eventually(t, "the node stops asking", func() bool {
					screen.mu.Lock()
					defer screen.mu.Unlock()
					return !screen.waiting
				})
			})
		}
	}
}

// Without a word about a picture's colours, those who watch guess, and show it too dark or in other
// colours. What Chromium says isn't all true either.
func TestColours(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob, carol := join(t, call), join(t, call), join(t, call)
	send := alice.share("screen", webrtc.MimeTypeVP9, false)
	bob.peer.Watch([]string{"screen"})
	full, other := []byte{0x08, 1, 2, 3}, []byte{0x48, 1, 2, 3}
	sees := func(c *client, what string, picture, want []byte) {
		t.Helper()
		var got []byte
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			send(picture, 900)
			if got, _ = c.stream("screen").colours.Load().([]byte); slices.Equal(got, want) {
				return
			}
		}
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}

	sees(bob, "a Mac says nothing", full, []byte{1, 13, 1, 0x10})
	alice.colours.Store([]byte{6, 6, 6, 0x10})
	sees(bob, "Chromium's screen", full, []byte{1, 13, 6, 0x10})
	alice.colours.Store([]byte(nil))
	bob.stream("screen").colours.Store([]byte{})
	sees(bob, "until there is something new", other, []byte{1, 13, 6, 0x10})
	carol.peer.Watch([]string{"screen"})
	sees(carol, "who comes later", other, []byte{1, 13, 6, 0x10})
	alice.colours.Store([]byte{1, 1, 1, 0x20})
	sees(bob, "all numbers in use", other, []byte{1, 13, 1, 0x20})
	alice.colours.Store([]byte{2, 2, 2, 0})
	sees(bob, "it doesn't know", full, []byte{1, 13, 1, 0x10})
}

// Who begins to watch gets the last full picture and what came after it, so nobody has to send
// another one for them.
func TestLastFullPicture(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob, carol, dan := join(t, call), join(t, call), join(t, call), join(t, call)
	alice.keep(alice.share("mic", webrtc.MimeTypeOpus, true))
	send := alice.share("screen", webrtc.MimeTypeVP9, false)
	eventually(t, "everyone hears Alice", func() bool {
		return bob.flows("mic") && carol.flows("mic") && dan.flows("mic")
	})
	begins, other := []byte{0x08, 1, 2, 3}, []byte{0x48, 1, 2, 3}
	picture := func(packets int) {
		alice.partly.Store(true)
		send(begins, 900)
		for range packets - 2 {
			send(other, 0)
		}
		alice.partly.Store(false)
		send(other, 0)
	}
	has := func(c *client, want int64) {
		t.Helper()
		s := c.stream("screen")
		eventually(t, fmt.Sprintf("%d packets arrive", want), func() bool { return s.packets.Load() >= want })
		if s.packets.Load() != want || s.lost.Load() > 0 {
			t.Errorf("%d packets came with %d missing in between, want %d", s.packets.Load(), s.lost.Load(), want)
		}
	}
	asked := func(want int64) {
		t.Helper()
		eventually(t, "the node asks for another", func() bool { return alice.wishes.Load() >= want })
	}

	picture(100)
	var screen *track
	eventually(t, "the screen reaches the node", func() bool {
		call.mu.Lock()
		defer call.mu.Unlock()
		if tracks := alice.peer.shares["screen"].tracks; len(tracks) > 0 {
			screen = tracks[0]
		}
		return screen != nil
	})
	// behind is how much still has to go out to someone before anything new, or -1 for nobody.
	behind := func(c *client) int {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		if v := screen.viewers[c.peer]; v != nil {
			return len(v.before)
		}
		return -1
	}
	eventually(t, "all of the picture is there", func() bool {
		screen.mu.Lock()
		defer screen.mu.Unlock()
		return !screen.full.IsZero()
	})
	bob.peer.Watch([]string{"screen"})
	eventually(t, "Bob watches", func() bool { return behind(bob) >= 0 })
	begin, came := time.Now(), int64(100)
	for ; behind(bob) > 0 && came < 1000; came++ { // as much as a moving screen sends
		send(other, 900)
		time.Sleep(time.Millisecond)
	}
	if took := time.Since(begin); came == 1000 || took < 150*time.Millisecond {
		t.Errorf("after %v he got what came before, and %d packets after that", took, came-100)
	}
	has(bob, came)
	if n := alice.wishes.Load(); n > 0 {
		t.Errorf("the node asked for %d more", n)
	}

	// Bob's app has seen that picture, and wouldn't take it again.
	bob.peer.Watch(nil)
	eventually(t, "Bob stops watching", func() bool { return behind(bob) < 0 })
	bob.peer.Watch([]string{"screen"})
	asked(1)
	has(bob, came)

	// Nobody gets to see what was on a screen long before they came.
	screen.mu.Lock()
	screen.full = screen.full.Add(-keepFor)
	screen.mu.Unlock()
	dan.peer.Watch([]string{"screen"})
	eventually(t, "Dan watches", func() bool { return behind(dan) >= 0 })
	time.Sleep(100 * time.Millisecond)
	has(dan, 0)
	dan.peer.Watch(nil)
	eventually(t, "Dan stops watching", func() bool { return behind(dan) < 0 })

	// Whoever stops in the middle of a picture doesn't have it yet.
	alice.partly.Store(true)
	send(begins, 900)
	dan.peer.Watch([]string{"screen"})
	has(dan, 1)
	dan.peer.Watch(nil)
	eventually(t, "Dan stops watching", func() bool { return behind(dan) < 0 })
	dan.peer.Watch([]string{"screen"})
	has(dan, 2)
	send(other, 0)
	alice.partly.Store(false)
	send(other, 0)
	has(dan, 4)
	dan.peer.Watch(nil)
	eventually(t, "Dan stops watching", func() bool { return behind(dan) < 0 })

	for range 7 {
		send(other, 900)
	}
	has(bob, came+10)
	wishes := alice.wishes.Load()
	carol.peer.Watch([]string{"screen"}) // by now another one is less to send than all of that
	asked(wishes + 1)
	has(carol, 0)

	// What was shared before is over, and what comes now needs a picture of its own.
	picture(3)
	has(carol, 3)
	alice.peer.Unpublish("screen")
	for _, c := range []*client{bob, carol} {
		c.peer.Watch(nil)
		eventually(t, "nobody watches", func() bool { return behind(c) < 0 })
	}
	wishes = alice.wishes.Load()
	if err := alice.peer.Publish("screen", false); err != nil {
		t.Fatal(err)
	}
	asked(wishes + 1)
	dan.peer.Watch([]string{"screen"})
	eventually(t, "Dan watches", func() bool { return behind(dan) >= 0 })
	time.Sleep(100 * time.Millisecond)
	has(dan, 4)

	dan.leave()
	eventually(t, "nothing goes to Dan any more", func() bool { return behind(dan) < 0 })
}

// The first full picture of a camera that comes back can be over before anyone watches. Then the
// next one may come sooner, but not so soon that browsers ignore the wish.
func TestFullPictureForNobody(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob := join(t, call), join(t, call)
	send := alice.share("camera", webrtc.MimeTypeVP9, false)
	begins, other := []byte{0x08, 1, 2, 3}, []byte{0x48, 1, 2, 3}
	var camera *track
	eventually(t, "the camera reaches the node", func() bool {
		send(other, 900)
		call.mu.Lock()
		defer call.mu.Unlock()
		if tracks := alice.peer.shares["camera"].tracks; len(tracks) > 0 {
			camera = tracks[0]
		}
		return camera != nil
	})
	// came sends a full picture, and more than the node keeps after it.
	came := func() {
		t.Helper()
		send(begins, 900)
		for range 3 {
			send(other, 900)
		}
		eventually(t, "a full picture came and is over", func() bool {
			camera.mu.Lock()
			defer camera.mu.Unlock()
			return camera.full.After(camera.last) && camera.since == nil
		})
	}
	asked := func(want int64) time.Time {
		t.Helper()
		eventually(t, "the node asks for a full picture", func() bool { return alice.wishes.Load() == want })
		camera.mu.Lock()
		defer camera.mu.Unlock()
		return camera.last
	}

	alice.peer.Unpublish("camera")
	if err := alice.peer.Publish("camera", false); err != nil {
		t.Fatal(err)
	}
	asked(1)
	came()
	camera.mu.Lock()
	if wait := camera.until.Sub(camera.last); wait < 300*time.Millisecond || wait >= keyframeInterval {
		t.Errorf("whoever watches now gets another one %v after the last", wait)
	}
	camera.mu.Unlock()

	bob.peer.Watch([]string{"camera"})
	last := asked(2)
	came()
	camera.requestKeyframe()
	if after := asked(3).Sub(last); after < keyframeInterval {
		t.Errorf("a viewer made the node ask again after %v", after)
	}
}

func TestToggleManyTimes(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob := join(t, call), join(t, call)
	alice.keep(alice.share("a1", webrtc.MimeTypeVP9, false))
	alice.keep(alice.share("a2", webrtc.MimeTypeVP8, false))
	for i := range 40 {
		bob.peer.Watch([][]string{{"a1"}, {"a2"}, {"a1", "a2"}, nil}[i%4])
		time.Sleep(time.Duration(i%5) * time.Millisecond)
	}
	bob.peer.Watch([]string{"a1", "a2"})
	eventually(t, "streams settle on the last choice", func() bool { return bob.flows("a1") && bob.flows("a2") })
}

// TestTenPeopleThreeScreens is the case this app is for: a full call in which
// several people share their screen and everyone watches all of them.
func TestTenPeopleThreeScreens(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	const people, screens, mbps, seconds = 10, 3, 5, 5
	call := newSFU(t).NewCall()

	var clients []*client
	var ids []string
	for range people {
		clients = append(clients, join(t, call))
	}
	for i := range screens {
		ids = append(ids, fmt.Sprintf("screen-%d", i))
	}
	stop := make(chan struct{})
	var sending sync.WaitGroup
	for i, c := range clients {
		mic := c.share(fmt.Sprintf("mic-%d", i), webrtc.MimeTypeOpus, true)
		c.keep(mic)
		if i < screens {
			send := c.share(ids[i], webrtc.MimeTypeVP9, false)
			sending.Go(func() {
				// 60 bursts a second, like the frames of a screen share.
				const perFrame = mbps * 1_000_000 / 8 / 60 / 1100
				tick := time.NewTicker(time.Second / 60)
				defer tick.Stop()
				payload := make([]byte, 1100)
				for {
					select {
					case <-tick.C:
						for range perFrame + 1 {
							send(payload, 300)
						}
					case <-stop:
						return
					}
				}
			})
		}
	}
	for i, c := range clients {
		c.peer.Watch(slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return i < screens && id == ids[i] }))
	}
	expected := func(i int) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return i < screens && id == ids[i] })
	}
	eventually(t, "every screen reaches every viewer", func() bool {
		for i, c := range clients {
			for _, id := range expected(i) {
				if c.stream(id).packets.Load() == 0 {
					return false
				}
			}
		}
		return true
	})

	type count struct{ packets, bytes, lost int64 }
	total := func() (n count, slowest int64) {
		slowest = 1 << 62
		for i, c := range clients {
			for _, id := range expected(i) {
				s := c.stream(id)
				n.packets += s.packets.Load()
				n.bytes += s.bytes.Load()
				n.lost += s.lost.Load()
				slowest = min(slowest, s.bytes.Load())
			}
		}
		return n, slowest
	}
	before, _ := total()
	start := time.Now()
	time.Sleep(seconds * time.Second)
	after, _ := total()
	took := time.Since(start).Seconds()
	close(stop)
	sending.Wait()

	rate := float64(after.bytes-before.bytes) * 8 / took / 1e6
	loss := float64(after.lost-before.lost) / float64(after.packets-before.packets+after.lost-before.lost) * 100
	t.Logf("forwarded %.0f Mbit/s of screens to %d viewers, %.3f%% lost", rate, people, loss)
	if want := float64(screens * (people - 1) * mbps); rate < want*0.9 {
		t.Errorf("forwarded %.0f Mbit/s, want about %.0f", rate, want)
	}
	if loss > 1 {
		t.Errorf("lost %.2f%% of packets", loss)
	}
}
