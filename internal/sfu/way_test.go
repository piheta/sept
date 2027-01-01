package sfu

import (
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// router is a line in which packets wait if it's too slow for all of them.
type router struct {
	kbps   int
	room   time.Duration // for how long they can wait. What comes after that gets lost
	wobble time.Duration // how much longer something takes by chance, as over Wi-Fi
	loss   float64       // how much gets lost by chance, from 0 to 1

	mu     sync.Mutex
	free   time.Time // when it has nothing to do any more
	inside []passing
}

type passing struct {
	there time.Time
	came  func()
}

func (r *router) pass(size int, came func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := time.Now(); r.free.Before(now) {
		r.free = now
	}
	free := r.free.Add(time.Duration(size) * time.Second / time.Duration(r.kbps*125))
	if time.Until(free) > r.room || rand.Float64() < r.loss {
		return
	}
	r.free = free
	if n := len(r.inside); r.wobble > 0 {
		free = free.Add(time.Duration(rand.ExpFloat64() * float64(r.wobble)))
		if n > 0 && free.Before(r.inside[n-1].there) {
			free = r.inside[n-1].there
		}
	}
	r.inside = append(r.inside, passing{free, came})
}

func (r *router) arrive() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ; len(r.inside) > 0 && !r.inside[0].there.After(time.Now()); r.inside = r.inside[1:] {
		r.inside[0].came()
	}
}

// watcher is someone in a call of four, who hears the others and watches what they share. Their app says
// when pictures came.
type watcher struct {
	*way
	shares  []*picture
	begin   time.Time
	clock   time.Duration // how far theirs is from ours
	mute    float64       // how many of their reports get lost, from 0 to 1
	came    *twcc.Recorder
	reports interceptor.RTCPReader
	said    []byte
	voice   interceptor.RTPWriter
	words   chan word

	voices   time.Duration   // how late they came at worst
	pictures []time.Duration // how late each packet of them came
	got      int             // bytes of them
}

// word is what the node says is too much, and whether they are the one to give it up.
type word struct {
	share string
	turn  bool
}

// picture is a screen or camera with 25 pictures a second.
type picture struct {
	viewer
	packets    int // in each
	full       bool
	sent, last uint16
}

func watch(t *testing.T, turns *turns, r *router, shares ...*picture) *watcher {
	w := &watcher{shares: shares, begin: time.Now(), clock: time.Hour, came: twcc.NewRecorder(1), words: make(chan word, 32)}
	w.way = newWay(turns, func(share string, turn bool) { w.words <- word{share, turn} })
	bind := func(mime string, there func(h *rtp.Header, size int, late time.Duration)) interceptor.RTPWriter {
		info := &interceptor.StreamInfo{MimeType: mime, RTPHeaderExtensions: []interceptor.RTPHeaderExtension{{URI: sdp.TransportCCURI, ID: 5}}}
		return w.line.BindLocalStream(info, interceptor.RTPWriterFunc(func(h *rtp.Header, data []byte, _ interceptor.Attributes) (int, error) {
			size, header, sent := h.MarshalSize()+len(data)+38, h.Clone(), time.Now()
			r.pass(size, func() { there(&header, size, time.Since(sent)) })
			return size, nil
		}))
	}
	w.voice = bind(webrtc.MimeTypeOpus, func(h *rtp.Header, _ int, late time.Duration) {
		w.voices = max(w.voices, late)
		if h.Extension {
			t.Error("a packet of a voice has a number")
		}
	})
	film := bind(webrtc.MimeTypeVP9, func(h *rtp.Header, size int, _ time.Duration) {
		var number rtp.TransportCCExtension
		if err := number.Unmarshal(h.GetExtension(5)); err != nil {
			t.Error(err)
		}
		w.came.Record(1, number.TransportSequence, (time.Since(w.begin) + w.clock).Microseconds())
		w.got += size
		w.pictures = append(w.pictures, time.Since(w.begin)-time.Duration(h.Timestamp)*time.Millisecond)
	})
	w.reports = w.line.BindRTCPReader(interceptor.RTCPReaderFunc(func(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
		return copy(b, w.said), a, nil
	}))
	for _, s := range shares {
		s.track, s.way, s.out = &track{codec: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP9}}, w.way, func(p *rtp.Packet) error {
			if p.SequenceNumber != s.last+1 && !p.Marker {
				t.Error("pictures went on after a gap, without a full one")
			}
			s.last = p.SequenceNumber
			_, err := film.Write(&p.Header, p.Payload, nil)
			return err
		}
	}
	return w
}

// play has everyone talk and share for some seconds.
func play(t *testing.T, seconds int, r *router, all ...*watcher) {
	for ms := range seconds * 1000 {
		for i, w := range all {
			w.play(t, ms+i*7)
		}
		time.Sleep(time.Millisecond)
		r.arrive()
	}
}

func (w *watcher) play(t *testing.T, ms int) {
	if ms%20 == 0 {
		for range 3 {
			_, _ = w.voice.Write(&rtp.Header{Version: 2}, make([]byte, 290), nil)
		}
	}
	if ms%40 == 0 {
		for _, s := range w.shares {
			full, ok := s.full, true
			for i := range s.packets {
				s.sent++
				begins := full && i == 0
				p := &rtp.Packet{Header: rtp.Header{Version: 2, Marker: begins, SequenceNumber: s.sent, Timestamp: uint32(time.Since(w.begin).Milliseconds())}, Payload: make([]byte, 1000)}
				if begins {
					p.Payload[0] = 0x08
				}
				ok = w.pass(&s.viewer, p) && ok
			}
			s.full = !ok
		}
	}
	if ms%60 == 0 {
		for _, p := range w.came.BuildFeedbackPacket() {
			if rand.Float64() < w.mute {
				continue
			}
			w.said, _ = p.Marshal()
			if _, _, err := w.reports.Read(make([]byte, 1500), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func check(t *testing.T, what string, late, most time.Duration) {
	t.Helper()
	if late > most {
		t.Errorf("%s came up to %v late", what, late)
	}
}

// If someone's line is too slow for all pictures, these wait here. Voices don't, and pictures get all
// the rest of the line.
func TestSlowLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &router{room: time.Minute}
		screen, camera := &picture{viewer: viewer{share: "screen"}, packets: 15}, &picture{viewer: viewer{share: "camera"}, packets: 5}
		w := watch(t, &turns{}, r, screen, camera) // 3 and 1 Mbit/s
		defer w.close()
		on := func(kbps, seconds int) {
			r.kbps, w.voices, w.pictures, w.got = kbps, 0, nil, 0
			play(t, seconds, r, w)
		}

		on(50_000, 4)
		check(t, "on a good line, voices", w.voices, 20*time.Millisecond)
		check(t, "on a good line, pictures", slices.Max(w.pictures), 20*time.Millisecond)

		on(1000, 1)
		on(1000, 20)
		check(t, "on a slow line, voices", w.voices, 120*time.Millisecond)
		if rest := 20 * (1000 - 3*136) * 125; w.got < rest*8/10 {
			t.Errorf("pictures got %d %% of what voices left", 100*w.got/rest)
		}
		if len(w.words) == 0 || <-w.words != (word{"screen", true}) {
			t.Error("the node didn't say that the screen is too much")
		}

		on(50_000, 3)
		on(50_000, 3)
		check(t, "on a good line again, voices", w.voices, 20*time.Millisecond)
		check(t, "on a good line again, pictures", slices.Max(w.pictures), 20*time.Millisecond)

		w.clock += 3 * time.Second
		on(50_000, 10)
		check(t, "after a clock jumped, pictures", slices.Max(w.pictures), 20*time.Millisecond)

		r.wobble = 15 * time.Millisecond
		on(50_000, 30)
		slices.Sort(w.pictures)
		check(t, "on a line that wobbles, nine of ten pictures", w.pictures[len(w.pictures)*9/10], 200*time.Millisecond)

		for len(w.words) > 0 {
			<-w.words // from the slow line
		}
		r.wobble, r.loss = 0, 0.1
		on(50_000, 30)
		r.loss = 0.27 // by chance, so less to send wouldn't help. With more, single seconds come close to a third
		on(50_000, 10)
		r.loss = 1 // for a moment
		on(50_000, 1)
		r.loss, w.mute = 0, 0.5
		on(50_000, 30)
		w.mute = 0
		if len(w.words) > 0 {
			t.Errorf("%v is too much for a fast line that loses some", <-w.words)
		}
		r.loss = 0.5
		on(50_000, 10)
		if len(w.words) == 0 {
			t.Error("half of all pictures get lost, and the node didn't say that it's too much")
		}

		// A full picture can be large. It takes as long as it needs, and what comes after it waits.
		r.loss, screen.packets = 0, 1
		on(2000, 3)
		screen.packets, screen.full, camera.packets = 600, true, 0
		w.play(t, 0)
		screen.packets = 1
		on(2000, 6)
		if n := len(w.pictures); n < 700 {
			t.Errorf("only %d packets came of a full picture and what came after it", n)
		}

		// However slow it is, not everything can wait.
		screen.packets, screen.full = 500, true
		on(500, 3)
		if n := len(w.waiting); n > maxHeld {
			t.Errorf("%d packets wait", n)
		}
	})
}

// One bad moment isn't a slow line. Pictures start over after it, and nobody has to give anything up.
func TestBadMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &router{kbps: 50_000, room: time.Minute}
		w := watch(t, &turns{}, r, &picture{viewer: viewer{share: "screen"}, packets: 15}) // 3 Mbit/s
		defer w.close()
		play(t, 4, r, w)
		r.kbps = 500
		play(t, 3, r, w)
		r.kbps = 50_000
		play(t, 20, r, w)
		if len(w.words) > 0 {
			t.Errorf("after one bad moment, the node said that %v is too much", <-w.words)
		}
		w.pictures = nil
		play(t, 3, r, w)
		check(t, "after a bad moment, pictures", slices.Max(w.pictures), 20*time.Millisecond)
	})
}

// Pictures wait on a fast line, too, until we know better. What waited by then would be too much for it
// at once.
func TestFastLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &router{kbps: 100_000, room: 10 * time.Millisecond}
		screen := &picture{packets: 50} // 10 Mbit/s
		w := watch(t, &turns{}, r, screen)
		defer w.close()
		w.mute = 1 // so we never do
		play(t, 3, r, w)
		if n := int(screen.sent); len(w.pictures) < n {
			t.Errorf("only %d of %d packets came", len(w.pictures), n)
		}
	})
}

// A line that is always full doesn't tell how long a packet takes when it's empty. Still, no more may
// wait in there after some minutes than at first.
func TestFullForLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &router{kbps: 1000, room: time.Minute}
		w := watch(t, &turns{}, r, &picture{packets: 5}) // 1 Mbit/s, and voices take 0.4
		defer w.close()
		play(t, 120, r, w)
		w.voices = 0
		play(t, 20, r, w)
		check(t, "after two minutes, voices", w.voices, 120*time.Millisecond)
	})
}

// Everyone hears when there is too much, as smaller cameras help. But if others were in trouble since
// then, only one of them gives something up, and not the same one again while another waits.
func TestTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns turns
		ann, bob := watch(t, &turns, &router{}, &picture{}), watch(t, &turns, &router{}, &picture{})
		defer ann.close()
		defer bob.close()
		began := time.Now()
		for i, c := range []struct {
			who   *watcher
			since time.Duration
			turn  bool
		}{
			{ann, 0, true}, {bob, 0, false}, {ann, 500 * time.Millisecond, false}, {ann, 3500 * time.Millisecond, false},
			{bob, 2500 * time.Millisecond, true}, {bob, 5500 * time.Millisecond, true},
		} {
			time.Sleep(time.Second)
			c.who.tell("screen", began.Add(c.since))
			if got := <-c.who.words; got != (word{"screen", c.turn}) {
				t.Errorf("%d: they hear %+v, instead of whether it's their turn: %v", i, got, c.turn)
			}
		}
	})
}

// The line of the node can be too slow for everyone together, though each of them has a good one. Then
// one after the other gives something up, until the rest fits.
func TestSharedLine(t *testing.T) {
	for _, c := range []struct{ people, kbps, gone int }{{3, 11_000, 1}, {5, 15_000, 2}} {
		synctest.Test(t, func(t *testing.T) {
			r := &router{kbps: c.kbps, room: 300 * time.Millisecond}
			var turns turns
			var all []*watcher
			for range c.people {
				w := watch(t, &turns, r, &picture{packets: 20}) // 4 Mbit/s
				defer w.close()
				all = append(all, w)
			}
			gone, last := 0, -2
			for second := range 60 { // the last one can take half of that
				play(t, 1, r, all...)
				for _, w := range all {
					w.voices = 0
					if len(w.words) == 0 || !(<-w.words).turn {
						continue
					}
					w.shares = nil
					if gone++; second-last < 2 {
						t.Errorf("two lost the screen within %d s, before anyone can tell whether one is enough", second-last)
					}
					last = second
				}
			}
			if gone != c.gone {
				t.Errorf("with %d kbit/s, %d of %d lost the screen instead of %d", c.kbps, gone, c.people, c.gone)
			}
			play(t, 5, r, all...)
			for _, w := range all {
				check(t, "then voices", w.voices, 200*time.Millisecond)
			}
		})
	}
}
