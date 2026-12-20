package sfu

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/pion/transport/v5"

	"github.com/piheta/sept/internal/direct"
)

// Apps that want to connect to each other directly have to know their own address
// on the internet, and only someone out there can tell them. They ask on the port
// for calls, since that one is open already.

// network opens sockets that answer such questions.
type network struct{ transport.Net }

func (n network) ListenUDP(kind string, at *net.UDPAddr) (transport.UDPConn, error) {
	c, err := n.Net.ListenUDP(kind, at)
	if err != nil {
		return nil, err
	}
	udp, ok := c.(*net.UDPConn)
	if !ok {
		return nil, fmt.Errorf("unexpected socket %T", c)
	}
	return reflector{udp}, nil
}

// reflector passes on everything but the questions.
type reflector struct{ *net.UDPConn }

func (r reflector) ReadFromAddrPort(b []byte) (int, netip.AddrPort, error) {
	for {
		n, from, err := r.ReadFromUDPAddrPort(b)
		if err != nil {
			return n, from, err
		}
		answer := direct.Reflect(b[:n], from)
		if answer == nil {
			return n, from, nil
		}
		_, _ = r.WriteToUDPAddrPort(answer, from) // they ask again if it gets lost
	}
}

func (r reflector) WriteToAddrPort(b []byte, to netip.AddrPort) (int, error) {
	return r.WriteToUDPAddrPort(b, to)
}

// Addrs lists where apps can ask for their address, the public ones first.
func (s *SFU) Addrs() []string {
	var out []string
	add := func(ip string) {
		if at := net.JoinHostPort(ip, strconv.Itoa(s.port)); !slices.Contains(out, at) {
			out = append(out, at)
		}
	}
	for _, ip := range s.public {
		add(ip)
	}
	for _, a := range s.mux.GetListenAddresses() {
		if udp, ok := a.(*net.UDPAddr); ok && !udp.IP.IsLinkLocalUnicast() {
			add(udp.IP.String())
		}
	}
	return out
}
