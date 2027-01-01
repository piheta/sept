package sfu

import (
	"sync"
	"time"

	"github.com/pion/rtp"
)

const (
	// maxLate is how late pictures may come. After that, someone gets none until the next full one.
	maxLate = 2 * time.Second

	// lateAgain is how soon that has to happen again, or it was only a moment. On a line that is only a
	// little too slow, it takes more than ten seconds each time.
	lateAgain = 30 * time.Second

	// maxHeld is how many packets may wait for someone, or an app that says wrong things about its line
	// could fill our memory. That is 5 MB.
	maxHeld = 4000
)

// way is how pictures go to someone. If we send more than their line takes, voices wait in there
// behind pictures, and get lost with them once it's full. So pictures wait here instead.
type way struct {
	line  *line
	turns *turns
	slow  func(share string, turn bool) // see Join

	mu      sync.Mutex
	waiting []held
	timer   *time.Timer
	whole   time.Time // when the last full picture went out
	late    time.Time // when pictures were last too late
}

// held is a packet of a picture that waits here.
type held struct {
	to     *viewer
	packet *rtp.Packet
	at     time.Time
	full   bool // part of a full picture
}

func newWay(turns *turns, slow func(string, bool)) *way {
	w := &way{line: newLine(), turns: turns, slow: slow}
	w.timer = time.AfterFunc(time.Hour, w.flush)
	return w
}

// pass sends a packet of a picture, or has it wait. It's false if they need the next full picture to
// go on.
func (w *way) pass(v *viewer, packet *rtp.Packet) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if startsFullPicture(v.track.codec.MimeType, packet.Payload) {
		v.full, v.cut = packet.Timestamp, false
	}
	if v.cut {
		return false
	}
	if w.line.losing() {
		w.tell(v.share, time.Now().Add(-badFor*time.Second))
	}
	wait := w.line.wait()
	if len(w.waiting) == 0 && wait == 0 {
		v.write(packet)
		return true
	}
	w.waiting = append(w.waiting, held{v, packet.Clone(), time.Now(), packet.Timestamp == v.full})
	// A full picture is large. How long that takes doesn't count.
	next := w.waiting[0]
	late := !next.full && min(time.Since(next.at), time.Since(w.whole)) > maxLate
	if late || len(w.waiting) > maxHeld {
		w.giveUp()
		return false
	}
	if len(w.waiting) == 1 {
		w.timer.Reset(0)
	}
	return true
}

// flush sends what can go by now. That is five packets in a millisecond, or 44 Mbit/s, as some would
// get lost if a lot came at once.
func (w *way) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for range 5 {
		if len(w.waiting) == 0 {
			return
		}
		if wait := w.line.wait(); wait > 0 {
			// Until then we may hear how the line really is.
			w.timer.Reset(min(wait, 10*time.Millisecond))
			return
		}
		next := w.waiting[0]
		w.waiting = w.waiting[1:]
		next.to.write(next.packet)
		if next.full {
			w.whole = time.Now()
			if w.whole.Sub(next.at) > maxLate {
				w.late = w.whole
			}
		}
	}
	w.timer.Reset(time.Millisecond)
}

// giveUp forgets what waits. If it comes to that twice in a short time, they hear what takes the most
// room.
func (w *way) giveUp() {
	last := w.late
	w.late = time.Now()
	if time.Since(last) < lateAgain {
		w.tell("", last)
	}
	for _, h := range w.waiting {
		h.to.cut = true
	}
	w.waiting = nil
}

// tell says what takes the most room of all that waits, as there is too much since then. If nothing
// does, it's the one that we have.
func (w *way) tell(most string, since time.Time) {
	size := map[string]int{}
	for _, h := range w.waiting {
		size[h.to.share] += len(h.packet.Payload)
		if size[h.to.share] > size[most] {
			most = h.to.share
		}
	}
	turn := w.turns.next(w, since)
	if turn {
		w.late = time.Time{} // it takes a moment until they get less
	}
	go w.slow(most, turn)
}

// turns is whose turn it is in a call to give something up. If several people have the same line, mostly
// that of the node, it can be enough for all of them if one does.
type turns struct {
	mu    sync.Mutex
	last  time.Time
	who   *way      // had it,
	waits time.Time // and when someone else didn't get one since
}

// next is false if it was someone's turn since then. Nobody has two in a row while another waits for
// theirs, or an app that never gives anything up could keep it.
func (t *turns) next(w *way, since time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last.After(since) {
		if w != t.who {
			t.waits = time.Now()
		}
		return false
	}
	if w == t.who && time.Since(t.waits) < lateAgain {
		return false
	}
	t.last, t.who, t.waits = time.Now(), w, time.Time{}
	return true
}

func (w *way) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waiting = nil
	w.timer.Stop()
}
