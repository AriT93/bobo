package fetch

import (
	"net/netip"
	"strings"
)

// AddressSpace describes the peer of a direct HTTP connection.
type AddressSpace uint8

const (
	AddressUnknown AddressSpace = iota
	AddressPublic
	AddressLocal
)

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
		// RFC 6052 splits the IPv4 address around the reserved octet at bit 64.
		return local("", netip.AddrFrom4([4]byte{b[6], b[7], b[9], b[10]}))
	case sixToFour.Contains(ip):
		return local("", netip.AddrFrom4([4]byte(b[2:6])))
	case teredo.Contains(ip):
		// The server is cleartext and the client address is complemented.
		client := netip.AddrFrom4([4]byte{^b[12], ^b[13], ^b[14], ^b[15]})
		return local("", netip.AddrFrom4([4]byte(b[4:8]))) || local("", client)
	}
	return !globalIPv6.Contains(ip) || documentation.Contains(ip) || documentation2.Contains(ip)
}
