package main

import (
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

// arrivals is a listener for connections that the test makes up.
type arrivals chan net.Conn

func (a arrivals) Accept() (net.Conn, error) {
	conn, ok := <-a
	if !ok {
		return nil, net.ErrClosed
	}
	return conn, nil
}

func (a arrivals) Close() error   { return nil }
func (a arrivals) Addr() net.Addr { return &net.TCPAddr{} }

// from is one end of a connection that seems to come from addr. The other end
// tells whether the node closed it.
type from struct {
	net.Conn
	addr *net.TCPAddr
}

func (c from) RemoteAddr() net.Addr { return c.addr }

// Nobody can take all the connections, but a router with friends behind it, a
// reverse proxy or Docker can have many.
func TestConnectionLimits(t *testing.T) {
	in := make(arrivals)
	l := limit(in, 8, 2)
	accepted := make(chan net.Conn)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- conn
		}
	}()
	defer close(in)
	// arrive returns whether a connection from addr was let in.
	arrive := func(addr string) (net.Conn, bool) {
		t.Helper()
		ours, theirs := net.Pipe()
		in <- from{ours, net.TCPAddrFromAddrPort(netip.MustParseAddrPort(addr))}
		closed := make(chan struct{})
		go func() {
			io.ReadAll(theirs)
			close(closed)
		}()
		select {
		case conn := <-accepted:
			return conn, true
		case <-closed:
			return nil, false
		case <-time.After(5 * time.Second):
			t.Fatalf("nothing happened to the connection from %s", addr)
			return nil, false
		}
	}
	var open []net.Conn
	defer func() {
		for _, conn := range open {
			conn.Close()
		}
	}()
	for _, c := range []struct {
		from string
		ok   bool
	}{
		{"203.0.113.7:1000", true},
		{"203.0.113.7:1001", true},
		{"203.0.113.7:1002", false}, // its third
		{"198.51.100.1:1000", true},
		{"[2001:db8::1]:1000", true},
		{"[2001:db8::2]:1000", true},
		{"[2001:db8::3]:1000", false}, // the third from its network
		{"172.17.0.1:1000", true},     // as many as there is room for
		{"172.17.0.1:1001", true},
		{"172.17.0.1:1002", true},
		{"127.0.0.1:1000", false},
	} {
		conn, ok := arrive(c.from)
		if ok != c.ok {
			t.Fatalf("from %s: let in %v, want %v", c.from, ok, c.ok)
		}
		if ok {
			open = append(open, conn)
		}
	}
	// Closing one makes room for another.
	open[0].Close()
	if _, ok := arrive("203.0.113.7:1003"); !ok {
		t.Error("no room after one closed")
	}
}
