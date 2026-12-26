package url

import (
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

var lookup = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false), idna.CheckHyphens(false), idna.BidiRule())

func domainASCII(s string) string {
	if s == "" || !utf8.ValidString(s) {
		return ""
	}
	// ASCII domains bypass IDNA validation for web compatibility.
	ascii := strings.ToLower(s)
	var err error
	for i := range len(s) {
		if s[i] >= 128 {
			// Punycode can take quadratic time within a label. Bound the
			// work per label before invoking IDNA, including for mixed domains.
			for label := range strings.SplitSeq(s, ".") {
				if len(label) > 4096 {
					return ""
				}
			}
			ascii, err = lookup.ToASCII(s)
			break
		}
	}
	if err != nil || strings.ContainsAny(ascii, "\x00\t\n\r #/:<>?@[\\]^|%\x7f") {
		return ""
	}
	for i := range len(ascii) {
		if ascii[i] < 32 {
			return ""
		}
	}
	return ascii
}

func (p *parser) host(s string, special bool) string {
	if strings.HasPrefix(s, "[") {
		addr, err := netip.ParseAddr(strings.TrimSuffix(s[1:], "]"))
		if err != nil || !strings.HasSuffix(s, "]") || !addr.Is6() || addr.Zone() != "" {
			p.fail("IPv6-invalid")
			return ""
		}
		// netip prints mapped addresses with a dotted suffix.
		if addr.Is4In6() {
			a := addr.As16()
			return fmtMapped(a)
		}
		return "[" + addr.String() + "]"
	}
	if !special {
		if strings.ContainsAny(s, "\x00\t\n\r #/:<>?@[\\]^|") {
			p.fail("host-invalid-code-point")
		}
		return p.encode(s, "")
	}
	ascii := domainASCII(decode(s))
	if ascii == "" {
		p.fail("domain-to-ASCII")
		return ""
	}
	parts := strings.Split(strings.TrimSuffix(ascii, "."), ".")
	last := parts[len(parts)-1]
	if !digits(last) && !hexNumber(last) {
		return ascii
	}
	if len(parts) > 4 {
		p.fail("IPv4-too-many-parts")
		return ""
	}
	if strings.HasSuffix(ascii, ".") {
		p.warn("IPv4-empty-part")
	}
	var address uint64
	for i, part := range parts {
		if part == "" {
			p.fail("IPv4-empty-part")
			return ""
		}
		base := 10
		if hexNumber(part) {
			base = 16
			part = part[2:]
		} else if len(part) > 1 && part[0] == '0' {
			base = 8
			part = part[1:]
		}
		if base != 10 {
			p.warn("IPv4-non-decimal-part")
		}
		var n uint64
		if part != "" {
			var err error
			n, err = strconv.ParseUint(part, base, 32)
			if err != nil {
				p.fail("IPv4-non-numeric-part")
				return ""
			}
		}
		if n > 255 {
			p.warn("IPv4-out-of-range-part")
		}
		if i == len(parts)-1 {
			if n >= 1<<(8*(4-i)) {
				p.fail("IPv4-out-of-range-part")
				return ""
			}
			address += n
		} else {
			if n > 255 {
				p.fail("IPv4-out-of-range-part")
				return ""
			}
			address += n << (8 * (3 - i))
		}
	}
	return netip.AddrFrom4([4]byte{byte(address >> 24), byte(address >> 16), byte(address >> 8), byte(address)}).String()
}

func fmtMapped(a [16]byte) string {
	return "[::ffff:" + strconv.FormatUint(uint64(a[12])*256+uint64(a[13]), 16) + ":" + strconv.FormatUint(uint64(a[14])*256+uint64(a[15]), 16) + "]"
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
func hexNumber(s string) bool {
	if !strings.HasPrefix(s, "0x") {
		return false
	}
	for i := 2; i < len(s); i++ {
		if hex(s[i]) < 0 {
			return false
		}
	}
	return true
}
