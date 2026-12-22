package main

import (
	"log/slog"
	"net"
	"net/netip"
	"sync"

	"github.com/piheta/sept/internal/node"
)

// How many connections the node keeps open at once, in all and from one address.
// Friends behind one router share an address, and each app has a few open.
// Addresses on this machine and the local network only count towards the first,
// as a reverse proxy or Docker can make everyone come from one of those.
const (
	maxConns      = 4096
	maxConnsPerIP = 256
)

// limited turns away connections beyond its limits.
type limited struct {
	net.Listener
	total, perIP int

	mu   sync.Mutex
	open int
	from map[netip.Addr]int
}

func limit(l net.Listener, total, perIP int) *limited {
	return &limited{Listener: l, total: total, perIP: perIP, from: map[netip.Addr]int{}}
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		var from netip.Addr
		alone := false // whether the address is one household's, and not everyone's
		if tcp, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
			from, alone = node.Origin(tcp.AddrPort().Addr())
		}
		l.mu.Lock()
		ok := l.open < l.total && (!alone || l.from[from] < l.perIP)
		if ok {
			l.open++
			l.from[from]++
		}
		l.mu.Unlock()
		if ok {
			return &counted{Conn: conn, release: sync.OnceFunc(func() { l.closed(from) })}, nil
		}
		slog.Debug("turned away a connection, as there are too many")
		conn.Close()
	}
}

func (l *limited) closed(from netip.Addr) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.open--
	if l.from[from]--; l.from[from] <= 0 {
		delete(l.from, from)
	}
}

// counted is a connection that limited counts until it is closed.
type counted struct {
	net.Conn
	release func()
}

// SetWriteBuffer is what a TCP connection has, see sort.
func (c *counted) SetWriteBuffer(bytes int) error {
	if tcp, ok := c.Conn.(*net.TCPConn); ok {
		return tcp.SetWriteBuffer(bytes)
	}
	return nil
}

func (c *counted) Close() error {
	c.release()
	return c.Conn.Close()
}
