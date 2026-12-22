package main

import (
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"
)

// shared lets apps and calls use the same TCP port. Calls only come this way from
// networks that block UDP.
type shared struct {
	net.Listener
	apps, calls *half
	closed      chan struct{}
	close       func() error
}

// half is the listener for one of the two. Closing it closes the port.
type half struct {
	*shared
	conns chan net.Conn
}

// share takes over a listener and splits what arrives there.
func share(l net.Listener) *shared {
	s := &shared{Listener: l, closed: make(chan struct{})}
	s.close = sync.OnceValue(func() error {
		close(s.closed)
		return l.Close()
	})
	s.apps = &half{s, make(chan net.Conn)}
	s.calls = &half{s, make(chan net.Conn)}
	go s.accept()
	return s
}

func (s *shared) accept() {
	for {
		conn, err := s.Listener.Accept()
		switch {
		case err == nil:
			go s.sort(conn)
		case errors.Is(err, net.ErrClosed):
			s.close()
			return
		default: // such as too many open files, which passes
			slog.Warn("accept a connection", "error", err)
			select {
			case <-s.closed:
			case <-time.After(time.Second):
			}
		}
	}
}

// sort finds out what a connection is for. The client always speaks first.
func (s *shared) sort(conn net.Conn) {
	first := make([]byte, 1)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Read(first); err != nil {
		conn.Close()
		return
	}
	conn.SetReadDeadline(time.Time{})
	to := s.apps
	// Calls start with the length of a packet of at most 512 bytes, in two bytes.
	// TLS starts with 22, and HTTP with a letter.
	if first[0] <= 2 {
		to = s.calls
		// What waits here makes voices late, and by itself the system lets megabytes wait.
		if c, ok := conn.(interface{ SetWriteBuffer(int) error }); ok {
			c.SetWriteBuffer(128 << 10)
		}
	}
	select {
	case to.conns <- &begun{Conn: conn, first: first}:
	case <-s.closed:
		conn.Close()
	}
}

func (h *half) Accept() (net.Conn, error) {
	select {
	case conn := <-h.conns:
		return conn, nil
	case <-h.closed:
		return nil, net.ErrClosed
	}
}

func (h *half) Close() error { return h.close() }

// begun is a connection of which the first byte was read already.
type begun struct {
	net.Conn
	first []byte
}

func (c *begun) Read(p []byte) (int, error) {
	if len(c.first) > 0 && len(p) > 0 {
		n := copy(p, c.first)
		c.first = c.first[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}
