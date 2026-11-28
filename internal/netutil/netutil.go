// Package netutil provides IP address helpers ported from
// IXP\Utils\IpAddress and the various CIDR validation rules.
package netutil

import (
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// ToArpa mirrors IpAddress::toArpa(): returns the reverse DNS name for an
// address (d.c.b.a.in-addr.arpa. / nibble-reversed .ip6.arpa.), with a
// trailing dot. protocol is 4 or 6.
func ToArpa(ip string, protocol int) (string, error) {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return "", fmt.Errorf("invalid IP address: %s", ip)
	}
	switch protocol {
	case 4:
		v4 := parsed.To4()
		if v4 == nil {
			return "", fmt.Errorf("%s is not an IPv4 address", ip)
		}
		return fmt.Sprintf("%d.%d.%d.%d.in-addr.arpa.", v4[3], v4[2], v4[1], v4[0]), nil
	case 6:
		v6 := parsed.To16()
		if v6 == nil || parsed.To4() != nil {
			return "", fmt.Errorf("%s is not an IPv6 address", ip)
		}
		var sb strings.Builder
		for i := 15; i >= 0; i-- {
			sb.WriteByte(hexDigit(v6[i] & 0x0f))
			sb.WriteByte('.')
			sb.WriteByte(hexDigit(v6[i] >> 4))
			sb.WriteByte('.')
		}
		sb.WriteString("ip6.arpa.")
		return sb.String(), nil
	}
	return "", fmt.Errorf("invalid protocol: %d", protocol)
}

func hexDigit(n byte) byte {
	if n < 10 {
		return '0' + n
	}
	return 'a' + n - 10
}

// IsIPv4 reports whether s is a valid IPv4 address.
func IsIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

// IsIPv6 reports whether s is a valid IPv6 address.
func IsIPv6(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() == nil
}

// IsIP reports whether s is a valid IPv4 or IPv6 address.
func IsIP(s string) bool { return net.ParseIP(strings.TrimSpace(s)) != nil }

// IsHostname reports whether s looks like a valid DNS hostname.
func IsHostname(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	labels := strings.Split(strings.TrimSuffix(s, "."), ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 {
			return false
		}
		for i, c := range l {
			ok := c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
			if !ok {
				return false
			}
			if (i == 0 || i == len(l)-1) && c == '-' {
				return false
			}
		}
	}
	return true
}

// IsIPv4OrHostname mirrors the IpOrHostname validation rule.
func IsIPv4OrHostname(s string) bool { return IsIPv4(s) || IsHostname(s) }

// ParseCIDR parses "a.b.c.d/n" or "x::/n" and validates that the mask is an
// integer within range. Returns the network IP, mask bits and protocol.
func ParseCIDR(s string) (net.IP, int, int, error) {
	s = strings.TrimSpace(s)
	slash := strings.Index(s, "/")
	if slash < 0 {
		return nil, 0, 0, fmt.Errorf("missing /mask")
	}
	ipStr := s[:slash]
	maskStr := s[slash+1:]
	mask, err := strconv.Atoi(maskStr)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("mask must be an integer")
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return nil, 0, 0, fmt.Errorf("invalid address")
	}
	proto := 4
	if ip.To4() == nil {
		proto = 6
	}
	if proto == 4 && (mask < 0 || mask > 32) {
		return nil, 0, 0, fmt.Errorf("IPv4 mask must be 0-32")
	}
	if proto == 6 && (mask < 0 || mask > 128) {
		return nil, 0, 0, fmt.Errorf("IPv6 mask must be 0-128")
	}
	return ip, mask, proto, nil
}

// IsCIDR reports whether s is a valid IPv4 or IPv6 CIDR.
func IsCIDR(s string) bool {
	_, _, _, err := ParseCIDR(s)
	return err == nil
}

// IsIPv4CIDR / IsIPv6CIDR restrict the protocol.
func IsIPv4CIDR(s string) bool {
	_, _, p, err := ParseCIDR(s)
	return err == nil && p == 4
}

func IsIPv6CIDR(s string) bool {
	_, _, p, err := ParseCIDR(s)
	return err == nil && p == 6
}

// IsNetworkAddress reports whether the IP part of a CIDR is the network
// address (no host bits set). ::0 suffix is always accepted as the PHP
// IpAddress\Store rule does.
func IsNetworkAddress(s string) bool {
	ip, mask, proto, err := ParseCIDR(s)
	if err != nil {
		return false
	}
	if proto == 4 {
		v4 := ip.To4()
		var m uint32
		if mask == 0 {
			m = 0
		} else {
			m = ^uint32(0) << (32 - mask)
		}
		n := binary.BigEndian.Uint32(v4)
		return n&m == n
	}
	v6 := ip.To16()
	for i := 0; i < 16; i++ {
		bitStart := i * 8
		if mask >= bitStart+8 {
			continue
		}
		if mask <= bitStart {
			if v6[i] != 0 {
				return false
			}
			continue
		}
		keep := mask - bitStart
		maskByte := byte(0xff) << (8 - keep)
		if v6[i]&^maskByte != 0 {
			return false
		}
	}
	return true
}

// parseIPv4CIDR is a helper returning the address as a uint32 and mask.
func parseIPv4CIDR(s string) (string, int, error) {
	_, mask, _, err := ParseCIDR(s)
	if err != nil {
		return "", 0, err
	}
	ipStr := s[:strings.Index(s, "/")]
	ip := net.ParseIP(ipStr).To4()
	if ip == nil {
		return "", 0, fmt.Errorf("not IPv4")
	}
	return ipStr, mask, nil
}

// LinkAddr mirrors SwitcherAggregator::linkAddr(): for a subnet and a side
// ("a"/"b") it returns the first usable address of side A (first host) or
// side B (second host). For /31s the network address itself is used. When
// maskneeded is true the result carries "/mask".
func LinkAddr(subnet, side string, maskneeded bool) (string, error) {
	ipStr, mask, err := parseIPv4CIDR(subnet)
	if err != nil {
		return "", err
	}
	ip := net.ParseIP(ipStr).To4()
	if ip == nil {
		return "", fmt.Errorf("not IPv4")
	}
	n := binary.BigEndian.Uint32(ip)
	var networkMask uint32
	if mask == 0 {
		networkMask = 0
	} else {
		networkMask = ^uint32(0) << (32 - mask)
	}
	network := n & networkMask
	first := network
	if mask < 31 {
		first = network + 1
	}
	var addr uint32
	if side == "a" {
		addr = first
	} else {
		addr = first + 1
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], addr)
	out := net.IP(b[:]).String()
	if maskneeded {
		out = fmt.Sprintf("%s/%d", out, mask)
	}
	return out, nil
}

// MACRegexes match a MAC in aa:bb:cc:dd:ee:ff, aa-bb-cc-dd-ee-ff,
// aabb.ccdd.eeff or bare 12 hex digit form (Go's RE2 has no backreferences).
var MACRegexes = []*regexp.Regexp{
	regexp.MustCompile(`^[a-fA-F0-9]{2}(:[a-fA-F0-9]{2}){5}$`),
	regexp.MustCompile(`^[a-fA-F0-9]{2}(-[a-fA-F0-9]{2}){5}$`),
	regexp.MustCompile(`^[a-fA-F0-9]{4}(\.[a-fA-F0-9]{4}){2}$`),
	regexp.MustCompile(`^[a-fA-F0-9]{12}$`),
}

// IsMAC reports whether s is a MAC address in a common notation.
func IsMAC(s string) bool {
	s = strings.TrimSpace(s)
	for _, re := range MACRegexes {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// AsnRegex matches an AS-SET / AS number macro (Customer\Store rule).
var AsnRegex = regexp.MustCompile(`^(AS-[A-Z0-9]+(?:-[A-Z0-9]+)*|AS[1-9]\d*(?::AS-[A-Z0-9]+(?:-[A-Z0-9]+)*)?)$`)

// IsASMacro validates a peering macro (case-insensitive).
func IsASMacro(s string) bool { return AsnRegex.MatchString(strings.ToUpper(strings.TrimSpace(s))) }

// InBogonASNRanges reports whether the ASN is in the RFC5398 or RFC6996
// documentation/private ranges (IXF export exclusions).
func InBogonASNRanges(asn int64) (rfc5398, rfc6996 bool) {
	rfc5398 = (asn >= 64496 && asn <= 64511) || (asn >= 65536 && asn <= 65551)
	rfc6996 = (asn >= 64512 && asn <= 65534) || (asn >= 4200000000 && asn <= 4294967295)
	return
}

// FilteredASNs checks an ASN against the IXF exclude lists.
func FilteredASN(asn int64, excludeRFC5398, excludeRFC6996 bool, excludeASNums map[int64]bool) bool {
	if excludeASNums[asn] {
		return true
	}
	r5398, r6996 := InBogonASNRanges(asn)
	if excludeRFC5398 && r5398 {
		return true
	}
	if excludeRFC6996 && r6996 {
		return true
	}
	return false
}
