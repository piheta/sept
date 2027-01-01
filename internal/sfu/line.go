package sfu

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/sdp/v3"
)

const (
	// maxWait is how long something may have to wait in someone's line before pictures wait here
	// instead. Voices can make up for that much.
	maxWait = 40 * time.Millisecond

	// startRate is how much a line takes until we know better, in bytes per ns. That is 8 Mbit/s. With
	// less, the first picture would take longer on a fast line, and with more, it would hold up voices
	// on a slow one.
	startRate = 8e6 / 8 / 1e9

	// leastFor is how long the least time that a packet took counts, at least. Clocks drift, and
	// ways through the internet change.
	leastFor = 5 * time.Second

	// badFor is for how many seconds too much has to get lost, or it was only a moment. That is a
	// quarter of all pictures if most of the others have to wait, and a third if nothing does: some
	// lines lose a lot by chance, however little we send.
	badFor = 3
)

// line is what we know about someone's line, on the way from us to them. Each packet of a picture
// gets a number, and browsers say many times a second when which arrived. That tells how fast the
// line is, and when what we sent will be through.
type line struct {
	interceptor.NoOp
	began time.Time // all times are since then

	mu     sync.Mutex
	next   uint16        // the number of the next packet of a picture,
	first  uint16        // and of the first one in flying
	flying []parcel      // all that went out since the last one that arrived
	last   parcel        // that one,
	came   time.Duration // when it was there, by the clock over there,
	heard  time.Duration // and when we last heard of any, or began to wait for that
	pace   float64       // how much the line takes, in bytes per ns
	empty  time.Duration // when all we sent will be through,
	clear  time.Duration // and when all pictures will
	full   bool          // pictures wait for that
	rested time.Duration // when they last waited for longer
	busy   busy          // since we last worked out the pace
	lost   lost          // in the last second
	bad    int           // in how many more seconds than not a lot got lost

	// The least time that a packet took by the two clocks, which is one that didn't have to wait: since
	// then, and in the time before. Next to a download none may come through without that for long.
	least, before, since time.Duration
}

// parcel is a packet that is on its way.
type parcel struct {
	picture bool // or sound
	size    int
	at      time.Duration
}

func newLine() *line {
	return &line{began: time.Now(), pace: startRate, least: math.MaxInt64, before: math.MaxInt64}
}

// wait is how long the next packet of a picture has to wait here. Once too much is in the line, that
// takes until no picture is in there any more. Every few seconds it takes a bit longer, so that the line
// is really empty. Otherwise we would forget how long a packet takes then, and more and more would wait.
func (l *line) wait() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Since(l.began)
	more := 5 * time.Millisecond // we don't know it that well
	rest := l.full && now-l.rested > leastFor
	if rest {
		more = 2 * maxWait
	}
	wait := l.clear + more - now
	silent := now-l.heard > time.Second
	l.full = !silent && wait > 0 && (l.full || l.empty-now > maxWait)
	if l.full {
		return wait
	}
	if rest {
		l.rested = now
	}
	return 0
}

// NewInterceptor makes it part of a connection.
func (l *line) NewInterceptor(string) (interceptor.Interceptor, error) { return l, nil }

func (l *line) BindLocalStream(info *interceptor.StreamInfo, out interceptor.RTPWriter) interceptor.RTPWriter {
	id := uint8(0)
	for _, e := range info.RTPHeaderExtensions {
		if e.URI == sdp.TransportCCURI && strings.HasPrefix(info.MimeType, "video/") {
			id = uint8(e.ID)
		}
	}
	return interceptor.RTPWriterFunc(func(header *rtp.Header, data []byte, a interceptor.Attributes) (int, error) {
		number := l.count(header.MarshalSize()+len(data), id > 0)
		if id > 0 {
			if err := header.SetExtension(id, []byte{byte(number >> 8), byte(number)}); err != nil {
				return 0, err
			}
		}
		return out.Write(header, data, a)
	})
}

// count takes in a packet that goes out now, and returns the number of a picture's.
func (l *line) count(size int, picture bool) uint16 {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := parcel{picture, size + 38, time.Since(l.began)} // with what the network puts around it
	l.add(p)
	if len(l.flying) >= 4000 { // they never say anything
		l.take()
	}
	if picture || len(l.flying) > 0 {
		l.flying = append(l.flying, p)
	}
	if !picture {
		return 0
	}
	if l.first == l.next {
		l.heard = p.at
	}
	l.next++
	return l.next - 1
}

// add counts a packet into what is in the line.
func (l *line) add(p parcel) {
	l.empty = max(l.empty, p.at) + time.Duration(float64(p.size)/l.pace)
	if p.picture {
		l.clear = l.empty
	}
}

func (l *line) BindRTCPReader(reader interceptor.RTCPReader) interceptor.RTCPReader {
	return interceptor.RTCPReaderFunc(func(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
		n, a, err := reader.Read(b, a)
		if err != nil {
			return n, a, err
		}
		if a == nil {
			a = interceptor.Attributes{}
		}
		if packets, err := a.GetRTCPPackets(b[:n]); err == nil {
			for _, p := range packets {
				if said, ok := p.(*rtcp.TransportLayerCC); ok {
					l.hear(said)
				}
			}
		}
		return n, a, nil
	})
}

// busy is what came while the line had something to do all along.
type busy struct {
	bytes      float64
	sent, took time.Duration
}

// hear takes in when packets arrived, by the clock over there.
func (l *line) hear(said *rtcp.TransportLayerCC) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard = time.Since(l.began)
	number, at, deltas := said.BaseSequenceNumber, time.Duration(said.ReferenceTime)*64*time.Millisecond, said.RecvDeltas
	if number != l.first && number-l.first < l.next-l.first {
		// Each report begins where the last one ended. So that one got lost, and not what it was about.
		for l.first != number {
			l.take()
		}
		l.last = parcel{}
	}
	next := func(symbol uint16) {
		if symbol != rtcp.TypeTCCPacketNotReceived && len(deltas) > 0 {
			at += time.Duration(deltas[0].Delta) * time.Microsecond
			deltas = deltas[1:]
			l.arrived(number, at)
		}
		number++
	}
	for _, chunk := range said.PacketChunks {
		switch c := chunk.(type) {
		case *rtcp.RunLengthChunk:
			for range c.RunLength {
				next(c.PacketStatusSymbol)
			}
		case *rtcp.StatusVectorChunk:
			for _, symbol := range c.SymbolList {
				next(symbol)
			}
		}
	}
	if b := l.busy; b.bytes > 5000 { // fewer say too little
		pace := b.bytes / float64(max(b.took, 250*time.Microsecond))
		if b.took > b.sent+b.sent/10 {
			l.pace = pace // it takes less than we sent
		} else {
			l.pace = 1.1 * max(l.pace, pace) // maybe it takes even more
		}
		l.busy = busy{}
	}
	for _, p := range l.flying {
		l.add(p)
	}
	if s := l.lost; l.heard-s.since > time.Second {
		if s.some > s.all/3 || s.some > s.all/4 && s.late > (s.all-s.some)/2 {
			l.bad++
		} else {
			l.bad = max(0, l.bad-1)
		}
		l.lost = lost{since: l.heard}
	}
}

// take returns the first packet that is on its way, as it isn't any more.
func (l *line) take() parcel {
	p := l.flying[0]
	l.flying = l.flying[1:]
	if p.picture {
		l.first++
	}
	return p
}

// arrived takes in when a packet was there, and with that when the line was free again.
func (l *line) arrived(number uint16, at time.Duration) {
	if number-l.first >= l.next-l.first {
		return
	}
	var p parcel
	size, gone := 0, 0 // with the sound before it. Pictures before it got lost
	for l.first != number+1 {
		p = l.take()
		if !p.picture || l.first == number+1 {
			size += p.size
		} else {
			gone++
		}
	}
	took := at - p.at
	if l.heard-l.since > leastFor {
		l.before, l.least, l.since = l.least, took, l.heard
	}
	l.least = min(l.least, took)
	wait := took - min(l.least, l.before)
	l.lost.some += gone
	l.lost.all += 1 + gone
	if wait > maxWait {
		l.lost.late++
	}
	// It was there before the one before it was through, so the line had something to do.
	if gap := at - l.came; l.last.at > 0 && gap <= min(wait+250*time.Microsecond, 100*time.Millisecond) {
		l.busy.bytes += float64(size)
		l.busy.took += max(0, gap)
		l.busy.sent += p.at - l.last.at
	}
	free := min(p.at+wait, l.heard) // it's there by now, even if one of the clocks jumped
	l.last, l.came, l.empty, l.clear = p, at, free, free
}

// lost is how many packets of pictures got lost, how many had to wait, and how many there were.
type lost struct {
	since           time.Duration
	some, late, all int
}

// losing is true if a lot got lost for some seconds. Then there is too much for a line in which nothing
// can wait, or others fill the same one.
func (l *line) losing() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.bad < badFor {
		return false
	}
	l.bad = 0
	return true
}
