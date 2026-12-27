package node

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// source is where apps connect from. What one person may use is counted for
// their address on the internet, as making another key or room costs nothing.
type source struct {
	// How much they added to what the node stores.
	messages, files, boxes allowance
	// turns are for the pieces of files on their way.
	turns chan struct{}
	// queued is how many bytes wait to be sent there, in all sessions.
	queued atomic.Int64
}

// Origin returns what stands for whoever connects from an address: the address,
// or for IPv6 the network of 64 bits it is in, as each device there can have many.
// It isn't ok for this machine and the local network. A reverse proxy or Docker
// can have such an address, and then it stands for everyone.
func Origin(addr netip.Addr) (from netip.Addr, ok bool) {
	addr = addr.Unmap()
	ok = !addr.IsLoopback() && !addr.IsPrivate() && !addr.IsLinkLocalUnicast()
	if addr.Is6() {
		addr = netip.PrefixFrom(addr, 64).Masked().Addr()
	}
	return addr, ok
}

// sourceOf returns the source of a connection from remote, which logged in with
// key. Where the address says nothing, the key has to do. Expects n.mu.
func (n *Node) sourceOf(remote, key string) *source {
	name := key
	if addr, err := netip.ParseAddrPort(remote); err == nil {
		if from, ok := Origin(addr.Addr()); ok {
			name = from.String()
		}
	}
	s := n.sources[name]
	if s == nil {
		s = &source{turns: make(chan struct{}, piecesPerSource)}
		n.sources[name] = s
	}
	return s
}

// forgetSources drops those that aren't connected, once nothing counts for them
// any more.
func (n *Node) forgetSources(now time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	connected := map[*source]bool{}
	for _, s := range n.sessions {
		connected[s.source] = true
	}
	for name, s := range n.sources {
		if !connected[s] && s.messages.unused(now) && s.files.unused(now) && s.boxes.unused(now) {
			delete(n.sources, name)
		}
	}
}

// allowance is how much a source may add to a shelf: a quarter of it at once, and
// as much again over keepFor. As nothing stays longer than that, one source never
// has more than half of the shelf, however many rooms it uses. It is only kept in
// memory, so it starts again when the node does.
type allowance struct {
	mu   sync.Mutex
	used float64
	at   time.Time // when used was right. It goes down from there.
	rate float64   // by how much a second
}

// take uses n bytes, or gives them back if n is negative. It reports false, and
// uses nothing, if that would be more than limit.
func (a *allowance) take(n, limit int64, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	used := max(a.left(now)+float64(n), 0)
	if n > 0 && used > float64(limit) {
		return false
	}
	a.used, a.at, a.rate = used, now, float64(limit)/keepFor.Seconds()
	return true
}

func (a *allowance) unused(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.left(now) == 0
}

// left is how much of what was used still counts.
func (a *allowance) left(now time.Time) float64 {
	return max(a.used-a.rate*now.Sub(a.at).Seconds(), 0)
}
