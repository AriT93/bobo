package fetch

import (
	"net/netip"
	"strings"
)

// AddressSpace describes the peer of a direct HTTP connection. A larger
// value may reach more, so the zero value is the strictest.
type AddressSpace uint8

const (
	AddressUnknown AddressSpace = iota
	AddressPublic
	// AddressLocal is the local network.
	AddressLocal
	// AddressLoopback is this computer.
	AddressLoopback
)

// AddressSpaceOf classifies a connected peer by its address only, never by the name
// that led to it.
func AddressSpaceOf(ip netip.Addr) AddressSpace {
	if !ip.IsValid() {
		return AddressUnknown
	}
	switch {
	case ip.WithZone("").Unmap().IsLoopback():
		return AddressLoopback
	case local("", ip):
		return AddressLocal
	}
	return AddressPublic
}

// loopbackTarget reports whether a connection to host at ip may end on this
// computer. It errs towards yes.
func loopbackTarget(host string, ip netip.Addr) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip = ip.WithZone("").Unmap()
	if ip.IsLoopback() || ip.IsUnspecified() || ip.Is4() && reservedIPv4[0].Contains(ip) {
		return true
	}
	if ip.Is4() {
		return false
	}
	b := ip.As16()
	switch {
	case compatible.Contains(ip), nat64.Contains(ip):
		return loopbackTarget("", netip.AddrFrom4([4]byte(b[12:])))
	case sixToFour.Contains(ip):
		return loopbackTarget("", netip.AddrFrom4([4]byte(b[2:6])))
	}
	return false
}

// proxyName reports whether host is a well formed DNS name that may be
// left to a proxy. IP addresses in any spelling and localhost names are not.
func proxyName(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if len(host) > 253 || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return false
		}
	}
	// A name that ends in a number is read as an IPv4 address.
	last := labels[len(labels)-1]
	if hex, ok := strings.CutPrefix(last, "0x"); ok {
		return strings.Trim(hex, "0123456789abcdef") != ""
	}
	return strings.Trim(last, "0123456789") != ""
}

// localSuffixes end names that are used inside one network.
var localSuffixes = []string{
	".local", ".internal", ".home.arpa", ".localdomain", ".lan", ".home", ".corp", ".intranet", ".private",
}

// localName reports whether a name looks like it belongs to one network:
// a single label, or a suffix kept for private use.
func localName(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range localSuffixes {
		if strings.HasSuffix(host, suffix) || host == suffix[1:] {
			return true
		}
	}
	return false
}

var reservedIPv4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

var (
	globalIPv6     = netip.MustParsePrefix("2000::/3")
	compatible     = netip.MustParsePrefix("::/96")
	nat64          = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local     = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour      = netip.MustParsePrefix("2002::/16")
	teredo         = netip.MustParsePrefix("2001::/32")
	documentation  = netip.MustParsePrefix("2001:db8::/32")
	documentation2 = netip.MustParsePrefix("3fff::/20")
)

func local(host string, ip netip.Addr) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip = ip.WithZone("").Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return true
	}
	if ip.Is4() {
		for _, prefix := range reservedIPv4 {
			if prefix.Contains(ip) {
				return true
			}
		}
		return false
	}
	b := ip.As16()
	switch {
	case compatible.Contains(ip), nat64.Contains(ip):
		return local("", netip.AddrFrom4([4]byte(b[12:])))
	case nat64Local.Contains(ip):
		// RFC 8215 lets a network choose any prefix length in here, so the
		// position of the embedded address is unknown.
		return true
	case sixToFour.Contains(ip):
		return local("", netip.AddrFrom4([4]byte(b[2:6])))
	case teredo.Contains(ip):
		// The server is cleartext and the client address is complemented.
		client := netip.AddrFrom4([4]byte{^b[12], ^b[13], ^b[14], ^b[15]})
		return local("", netip.AddrFrom4([4]byte(b[4:8]))) || local("", client)
	}
	return !globalIPv6.Contains(ip) || documentation.Contains(ip) || documentation2.Contains(ip)
}
