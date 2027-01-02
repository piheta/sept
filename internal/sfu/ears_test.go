package sfu

import (
	"slices"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

// Whoever is deafened gets nothing that was said until the others see that it's over, also not as a copy, which
// comes three packets later. And nothing may look lost to them, however long it took.
func TestEars(t *testing.T) {
	const begin = 65000 // soon the numbers begin again
	type packets struct {
		count  int
		closed bool
	}
	for name, test := range map[string]struct {
		before bool // they were deafened before this sound began, too
		plays  []packets
		order  func(sent []int) // changes the order in which they come
		want   []int            // the packets that come through, as the first one and the one after the last
	}{
		"never":           {plays: []packets{{100, false}}, want: []int{0, 100}},
		"for a moment":    {plays: []packets{{100, false}, {5, true}, {100, false}}, want: []int{0, 100, 108, 205}},
		"from the start":  {plays: []packets{{100, true}, {100, false}}, want: []int{103, 200}},
		"for long":        {plays: []packets{{100, false}, {40_000, true}, {100, false}}, want: []int{0, 100, 40_103, 40_200}},
		"for hours":       {plays: []packets{{100, false}, {200_000, true}, {100, false}}, want: []int{0, 100, 200_103, 200_200}},
		"between two":     {plays: []packets{{100, false}, {0, true}, {100, false}}, want: []int{0, 100, 103, 200}},
		"on and off":      {plays: []packets{{9, false}, {2, true}, {2, false}, {2, true}, {9, false}}, want: []int{0, 9, 18, 24}},
		"before it began": {before: true, plays: []packets{{100, false}}, want: []int{0, 100}},
		"one came late":   {plays: []packets{{9, false}, {9, true}, {20, false}}, want: []int{0, 9, 21, 38}, order: func(sent []int) { sent[6], sent[8] = 8, 6 }},
		"some come late":  {plays: []packets{{9, false}, {9, true}, {20, false}}, want: []int{0, 9, 22, 38}, order: func(sent []int) { copy(sent[15:], []int{18, 17, 15, 16}) }},
	} {
		t.Run(name, func(t *testing.T) {
			e := &ears{}
			if test.before {
				e.close(true)
				e.close(false)
			}
			var came, numbers []int
			hear := e.hear(func(p *rtp.Packet) error {
				came, numbers = append(came, int(p.Timestamp)), append(numbers, int(p.SequenceNumber))
				return nil
			})
			var sent []int
			for _, p := range test.plays {
				for range p.count {
					sent = append(sent, len(sent))
				}
			}
			if test.order != nil {
				test.order(sent)
			}
			for _, p := range test.plays {
				e.close(p.closed)
				for _, n := range sent[:p.count] {
					if err := hear(&rtp.Packet{Header: rtp.Header{SequenceNumber: uint16(begin + n), Timestamp: uint32(n)}}); err != nil {
						t.Fatal(err)
					}
				}
				sent = sent[p.count:]
			}
			var want []int
			for i := 0; i < len(test.want); i += 2 {
				for n := test.want[i]; n < test.want[i+1]; n++ {
					want = append(want, n)
				}
			}
			slices.Sort(came)
			if !slices.Equal(came, want) {
				t.Errorf("these came: %v\nwant %v", came, want)
			}
			for i := 1; i < len(numbers); i++ {
				if test.order == nil && uint16(numbers[i]-numbers[i-1]) != 1 {
					t.Errorf("%d came after %d", numbers[i], numbers[i-1])
				}
			}
			slices.Sort(numbers)
			if len(slices.Compact(numbers)) < len(came) {
				t.Error("two have the same number")
			}
		})
	}
}

// The time in packets begins again after a day. If it goes on by more than half of that, it looks like an
// earlier one.
func TestHoursLater(t *testing.T) {
	for _, hours := range []uint32{1, 7, 13, 24, 40} {
		e, n, at, last, most := &ears{}, uint16(0), uint32(0), uint32(0), uint32(0)
		hear := e.hear(func(p *rtp.Packet) error {
			most, last = max(most, p.Timestamp-last), p.Timestamp
			return nil
		})
		plays := func() {
			for range 50 {
				if err := hear(&rtp.Packet{Header: rtp.Header{SequenceNumber: n, Timestamp: at}}); err != nil {
					t.Fatal(err)
				}
				n, at = n+1, at+960
			}
		}
		for range 3 {
			plays()
			e.close(true)
			at += hours * 3600 * 48_000
			plays()
			e.close(false)
		}
		plays()
		if most >= 1<<31 || last == 0 {
			t.Errorf("after %d hours the time goes on by %d", hours, most)
		}
	}
}

// Someone is deafened just as a packet has its new number and is on its way out.
func TestDeafenedAtOnce(t *testing.T) {
	e, closed := &ears{}, make(chan struct{})
	var numbers []uint16
	line := e.BindLocalStream(&interceptor.StreamInfo{MimeType: red.MimeType}, interceptor.RTPWriterFunc(func(header *rtp.Header, _ []byte, _ interceptor.Attributes) (int, error) {
		numbers = append(numbers, header.SequenceNumber)
		return 0, nil
	}))
	hear := e.hear(func(p *rtp.Packet) error {
		if p.Timestamp == 5 {
			go func() { e.close(true); close(closed) }()
			time.Sleep(50 * time.Millisecond)
		}
		_, err := line.Write(&p.Header, nil, nil)
		return err
	})
	for n := range 20 {
		switch n {
		case 6:
			<-closed
		case 10:
			e.close(false)
		}
		if err := hear(&rtp.Packet{Header: rtp.Header{SequenceNumber: uint16(n), Timestamp: uint32(n)}}); err != nil {
			t.Fatal(err)
		}
	}
	if want := []uint16{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}; !slices.Equal(numbers, want) {
		t.Errorf("these went out: %v, want %v", numbers, want)
	}
}

// What the others see of someone is true at any moment.
func TestNobodyIsToldTooSoon(t *testing.T) {
	p := &Peer{ears: &ears{}}
	for _, deaf := range []bool{true, false} {
		p.Deafen(deaf, func() {
			if closed, _ := p.ears.state(); !closed {
				t.Errorf("deafened: %v, and sound goes out while the others are told", deaf)
			}
		})
		if closed, _ := p.ears.state(); closed != deaf {
			t.Errorf("deafened: %v, but afterwards it's %v", deaf, closed)
		}
	}
}

// What got lost is sent again on another way.
func TestNothingAgainForTheDeafened(t *testing.T) {
	e, sent := &ears{}, 0
	line := interceptor.RTPWriterFunc(func(*rtp.Header, []byte, interceptor.Attributes) (int, error) {
		sent++
		return 0, nil
	})
	sound := e.BindLocalStream(&interceptor.StreamInfo{MimeType: red.MimeType}, line)
	picture := e.BindLocalStream(&interceptor.StreamInfo{MimeType: webrtc.MimeTypeVP9}, line)
	for _, test := range []struct {
		closed bool
		want   int
	}{{false, 2}, {true, 3}, {false, 5}} {
		e.close(test.closed)
		for _, out := range []interceptor.RTPWriter{sound, picture} {
			if _, err := out.Write(&rtp.Header{}, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		if sent != test.want {
			t.Errorf("closed: %v, %d went out so far, want %d", test.closed, sent, test.want)
		}
	}
}

// Sound comes back for a browser that has heard nothing for more than half of all numbers, which is as many
// as it takes until it can't tell any more how often they began again.
func TestDeafened(t *testing.T) {
	call := newSFU(t).NewCall()
	alice, bob, carol := join(t, call), join(t, call), join(t, call)
	voice := alice.share("voice", webrtc.MimeTypeOpus, true)
	alice.keep(alice.share("screen", webrtc.MimeTypeVP9, false))
	sound := alice.share("sound", webrtc.MimeTypeOpus, false)
	for _, c := range []*client{bob, carol} {
		c.peer.Watch([]string{"screen", "sound"})
	}
	// plays sends that many packets of sound, of which most get lost on the way to the node.
	plays := func(packets int) {
		for i := range packets {
			payload := make([]byte, 100)
			if i%500 > 0 && i < packets-50 {
				payload = nil
			}
			voice(payload, 960)
			sound(payload, 960)
		}
	}
	hears := func(c *client) int64 { return c.stream("voice").packets.Load() + c.stream("sound").packets.Load() }
	gets := func(c *client, what string) {
		t.Helper()
		for _, id := range []string{"voice", "sound"} {
			before := c.stream(id).packets.Load()
			eventually(t, what, func() bool { plays(1); return c.stream(id).packets.Load() > before+5 })
		}
	}
	gets(bob, "Bob hears Alice")
	gets(carol, "Carol hears Alice")
	plays(33_000)
	gets(bob, "Bob still hears Alice")

	bob.peer.Deafen(true, func() {})
	// arrives waits until nothing is on its way to someone any more, and returns how much they heard by then.
	arrives := func(c *client) (packets int64) {
		t.Helper()
		eventually(t, "what was on its way is there", func() bool {
			packets = hears(c)
			time.Sleep(200 * time.Millisecond)
			return hears(c) == packets
		})
		return packets
	}
	before, others := arrives(bob), arrives(carol)
	plays(40_000)
	eventually(t, "Carol hears more", func() bool { return hears(carol) > others+100 })
	arrives(carol)
	eventually(t, "the screen goes on", func() bool { return bob.flows("screen") })
	if n := hears(bob) - before; n > 0 {
		t.Errorf("Bob got %d packets of sound", n)
	}

	lost := bob.stream("voice").lost.Load()
	bob.peer.Deafen(false, func() {})
	gets(bob, "Bob hears Alice again")
	if n := bob.stream("voice").lost.Load() - lost; n > 0 {
		t.Errorf("%d packets look lost to Bob", n)
	}
}
