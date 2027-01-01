package app

import (
	"cmp"
	"log/slog"
	"slices"
	"time"

	"github.com/piheta/sept/internal/store"
)

// To work out whose devices are whose again, and what counts because of that, takes a moment. Anyone can say something
// that takes it, as often as they like. So everyone has some of our time for that. Whoever used it up shares a small part
// of what is left with others like that, and has to wait for a turn. Then all that came by then is one piece of work.
//
// Nothing goes by an old list meanwhile. What came from them or about them is as if we hadn't heard it yet, and they
// have no say, see person. If it's about everything in a server, that goes for everyone in there, and it waits only
// until we do something there ourselves, see hurry. Nothing of it is lost, as we get it again after a restart, see saveCursor.

var (
	// ample is how much time everyone has in a server, and longest how much one piece of work counts at most. So it's
	// enough for ten changes, however much was written there.
	ample   = 250 * time.Millisecond
	longest = 25 * time.Millisecond
	// breaks is how much longer the break after a turn is than that took.
	breaks time.Duration = 10
)

// aWord stands for whoever left word of what there is in a server, as nobody signs that, see vouched.
const aWord = "word"

// turn is what waits until someone's list is worked out.
type turn struct {
	who   string          // the person, or "" if it's about everything in the server
	names map[string]bool // that person, and the devices that something in here is from
	came  []*store.Arrival
	size  int
	since time.Time
}

// subject tells whose turn it takes to take an entry over, and whether it takes one. For most that is quick.
func (a *App) subject(s *server, v *store.Arrival) (who string, takes bool) {
	if who = v.About; who == "" {
		if v.Kind != store.KindKey && v.Kind != store.KindKeep {
			return "", false
		}
		var err error
		if who, err = a.store.Person(s.ID, v.Device); err != nil {
			slog.Error("read whose a device is", "error", err)
		}
		who = cmp.Or(who, v.Device) // one that is out can't take the time of the others
	}
	if s.Peer != "" || who == s.Owner || who == a.store.Me() {
		who = "" // all others go by these
	}
	return who, true
}

// holds tells whether someone has to wait for a turn, by any of their names. Without one, it's whether everyone has to.
func (s *server) holds(names ...string) bool { return s.turnOf(names...) != nil }

func (s *server) turnOf(names ...string) *turn {
	for _, t := range s.turns {
		if t.who == "" || slices.ContainsFunc(names, func(name string) bool { return t.names[name] }) {
			return t
		}
	}
	return nil
}

// wait keeps an entry for later if it has to wait. Expects a.mu.
func (a *App) wait(s *server, v *store.Arrival) bool {
	who, takes := a.subject(s, v)
	if !takes && len(s.turns) == 0 {
		return false
	}
	from, err := a.store.From(s.ID, v.Device)
	if err != nil {
		slog.Error("read whose a device is", "error", err)
	}
	names := []string{v.Device, from}
	if who != "" {
		names = append(names, who)
	}
	t := s.turnOf(names...)
	if all := takes && who == ""; t == nil || all && t.who != "" {
		// In a call, others hear us until we know of a new key. So that never waits there.
		if !takes || s.spent[who] < ample || all && a.call == s.ID || time.Now().After(a.rest) && a.next() == nil {
			return false
		}
		t = &turn{who: who, names: map[string]bool{}, since: time.Now()}
		if all { // then nobody has a turn of their own
			for _, other := range s.turns {
				t.came, t.size = append(t.came, other.came...), t.size+other.size
			}
			s.turns = nil
		}
		s.turns = append(s.turns, t)
		a.takeTurns()
	}
	for _, name := range names {
		t.names[name] = true
	}
	t.came, t.size = append(t.came, v), t.size+v.Size()
	return true
}

// spend notes how long someone's work took.
func (a *App) spend(s *server, who string, work func()) {
	start := time.Now()
	work()
	took := time.Since(start)
	if s.spent[who] += min(took, longest); s.spent[who] < ample {
		return
	}
	if now := time.Now(); a.rest.Before(now) {
		a.rest = now
	}
	a.rest = a.rest.Add(breaks * took)
}

// next returns the server with the turn that waits for longest. Expects a.mu.
func (a *App) next() (first *server) {
	for _, s := range a.servers {
		if len(s.turns) > 0 && (first == nil || s.turns[0].since.Before(first.turns[0].since)) {
			first = s
		}
	}
	return first
}

// takeTurns lets everyone have a turn who waits for one, with breaks in between. Expects a.mu.
func (a *App) takeTurns() {
	if a.turning {
		return
	}
	a.turning = true
	a.running.Go(func() {
		for {
			a.mu.Lock()
			if s := a.next(); s != nil && time.Now().After(a.rest) {
				a.takeTurn(s)
			}
			a.turning = a.next() != nil
			more, pause := a.turning, time.Until(a.rest)
			a.mu.Unlock()
			if !more {
				return
			}
			select {
			case <-time.After(pause):
			case <-a.ctx.Done():
				return
			}
		}
	})
}

// takeTurn takes over what waited for the first turn in a server. Expects a.mu.
func (a *App) takeTurn(s *server) {
	t := s.turns[0]
	s.turns = s.turns[1:]
	a.takeOver(s, t.came)
	if len(s.turns) > 0 || a.servers[s.ID] != s {
		return
	}
	// The rest is what we couldn't do meanwhile.
	a.saveCursor(s)
	a.flush(s)
	a.renewSoon()
	if t.who == "" && (s.fetch != nil || s.Unsure != 0) { // nobody could answer us
		s.fetch = nil
		a.compare(s)
	}
}

// hurry takes all turns in a server at once. That is for what we do there ourselves, or seldom. It fails if we aren't in
// there any more after that. Expects a.mu.
func (a *App) hurry(s *server) error {
	for len(s.turns) > 0 && a.servers[s.ID] == s {
		a.takeTurn(s)
	}
	if a.servers[s.ID] != s {
		return errGone
	}
	return nil
}

// waiting returns the size of all that waits in a server.
func (s *server) waiting() (size int) {
	for _, t := range s.turns {
		size += t.size
	}
	return size
}

// refill gives everyone some of their time back, all of it within about an hour. Whoever changes something now and then
// never has to wait.
func (s *server) refill() {
	for who := range s.spent {
		if s.spent[who] -= ample / 30; s.spent[who] <= 0 {
			delete(s.spent, who)
		}
	}
}
