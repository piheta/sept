package direct

import (
	"net/netip"
	"slices"
)

var shared = netip.MustParsePrefix("100.64.0.0/10") // also what some VPNs use

// Global tells whether an address means the same everywhere on the internet.
func Global(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip)
}

// choose lists where others may reach us, the most useful first.
func choose(hosts, seen []netip.AddrPort) []string {
	var all []netip.AddrPort
	add := func(list []netip.AddrPort, want func(netip.Addr) bool) {
		for _, a := range list {
			if a.IsValid() && !slices.Contains(all, a) && want(a.Addr()) {
				all = append(all, a)
			}
		}
	}
	add(seen, Global)
	add(hosts, func(ip netip.Addr) bool { return ip.Is4() && ip.IsGlobalUnicast() })
	add(hosts, func(ip netip.Addr) bool { return ip.Is6() && ip.IsGlobalUnicast() })
	if len(all) == 0 { // a machine without any network, as in tests
		add(hosts, netip.Addr.IsLoopback)
	}
	var out []string
	for _, a := range all[:min(len(all), maxAddrs)] {
		out = append(out, a.String())
	}
	return out
}

// worthTrying drops private addresses of someone in another network. Those can
// only be wrong, and asking for one in our own makes some systems warn people.
func worthTrying(theirs, ours []string) []netip.AddrPort {
	outside := func(list []string) (out []netip.Addr) {
		for _, text := range list {
			if a, err := netip.ParseAddrPort(text); err == nil && a.Addr().Is4() && Global(a.Addr()) {
				out = append(out, a.Addr())
			}
		}
		return out
	}
	mine, other := outside(ours), outside(theirs)
	apart := len(mine) > 0 && len(other) > 0 && !slices.ContainsFunc(other, func(a netip.Addr) bool { return slices.Contains(mine, a) })
	var out []netip.AddrPort
	for _, text := range theirs {
		a, err := netip.ParseAddrPort(text)
		if err != nil || a.Port() == 0 || (apart && a.Addr().IsPrivate()) || a.Addr().IsMulticast() || a.Addr().IsUnspecified() {
			continue
		}
		out = append(out, netip.AddrPortFrom(a.Addr().Unmap(), a.Port()))
	}
	return out
}
