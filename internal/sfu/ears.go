package sfu

import (
	"strings"
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// copies is how many packets later a copy of each sound travels, see LATER in e2ee.worker.ts. It's
// sealed together with newer sound, so we can't take it out.
const copies = 3

// ears is how sound goes to someone. While they are closed none does, and what was said meanwhile
// doesn't come later either.
type ears struct {
	interceptor.NoOp
	out    sync.RWMutex // whoever gives a packet its new number holds it for reading until that went out
	mu     sync.RWMutex // whoever sends sound holds it for reading, and takes it after the other one
	closed bool
	opened int // how many times they were opened again
}

// close waits for packets that are on their way out. One with a number that never went out would look lost.
func (e *ears) close(closed bool) {
	e.out.Lock()
	defer e.out.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed && !closed {
		e.opened++
	}
	e.closed = closed
}

func (e *ears) state() (closed bool, opened int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.closed, e.opened
}

// hear returns what passes the packets of one sound on. They get new numbers, without a gap for what
// was left out. Browsers would take it for a loss, and wait longer for each voice from then on. And
// after eleven minutes the numbers would have gone on so far that nothing could be decrypted any more.
func (e *ears) hear(out func(*rtp.Packet) error) func(*rtp.Packet) error {
	_, before := e.state()
	// These go on after 65535: the newest packet that came, the first one that may go out since the ears
	// were opened, the last number that went out, and by how much those are lower than the real ones.
	newest, first, last, less := int64(-1), int64(0), int64(0), int64(0)
	var said, skipped uint32 // the time of the last one that went out, and how much of the time before it we left out
	return func(packet *rtp.Packet) error {
		e.out.RLock()
		defer e.out.RUnlock()
		closed, opened := e.state()
		if newest < 0 {
			newest = int64(packet.SequenceNumber) - 1
		}
		n := newest + int64(int16(packet.SequenceNumber-uint16(newest)))
		if !closed && opened != before && n > newest {
			before, first = opened, n+copies // those before it have a copy of what was said earlier
			less = first - last - 1
			// After twelve hours, browsers would take what is new for something older, and play it all wrong.
			if pause := packet.Timestamp - skipped - said; pause > 1<<30 {
				skipped += pause - 48_000
			}
		}
		newest = max(newest, n)
		if closed || opened != before || n < first {
			return nil
		}
		last = max(last, n-less)
		theirs := *packet
		theirs.SequenceNumber = uint16(n - less)
		theirs.Timestamp -= skipped
		said = theirs.Timestamp
		return out(&theirs)
	}
}

// NewInterceptor makes them part of a connection.
func (e *ears) NewInterceptor(string) (interceptor.Interceptor, error) { return e, nil }

// BindLocalStream holds back what would go out now. That includes what is sent again after a loss.
func (e *ears) BindLocalStream(info *interceptor.StreamInfo, out interceptor.RTPWriter) interceptor.RTPWriter {
	if !strings.HasPrefix(info.MimeType, "audio/") {
		return out
	}
	return interceptor.RTPWriterFunc(func(header *rtp.Header, data []byte, a interceptor.Attributes) (int, error) {
		e.mu.RLock()
		defer e.mu.RUnlock()
		if e.closed {
			return len(data), nil
		}
		return out.Write(header, data, a)
	})
}
