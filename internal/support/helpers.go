// Package support ports the global helpers from app/Support/helpers.php and
// assorted small utilities shared across the application.
package support

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const base62Chars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// Base62Encode encodes num as a zero-padded 6 character base62 string,
// mirroring base62_encode() in helpers.php.
func Base62Encode(num int64) string {
	r := make([]byte, 0, 6)
	for num > 0 {
		r = append([]byte{base62Chars[num%62]}, r...)
		num /= 62
	}
	for len(r) < 6 {
		r = append([]byte{'0'}, r...)
	}
	return string(r)
}

// Base62Decode decodes a base62 string back to a number. It returns -1 for
// any character outside the alphabet (PHP would emit a notice and treat it
// as 0; callers in IXP Manager only ever pass valid strings, so treating it
// as an error is safer).
func Base62Decode(s string) int64 {
	var num int64
	for i := 0; i < len(s); i++ {
		idx := strings.IndexByte(base62Chars, s[i])
		if idx < 0 {
			return -1
		}
		num = num*62 + int64(idx)
	}
	return num
}

// ClientIP mirrors ixp_get_client_ip(): it walks the forwarded-for style
// headers and returns the first public (non-private, non-reserved) IP; if
// none is found it returns the first valid IP; finally it falls back to the
// connection's remote address.
func ClientIP(r *http.Request) string {
	headers := []string{"Client-Ip", "X-Forwarded-For", "X-Forwarded", "X-Cluster-Client-Ip", "Forwarded-For", "Forwarded"}
	if r != nil {
		for _, h := range headers {
			val := r.Header.Get(h)
			if val == "" {
				continue
			}
			for _, ip := range strings.Split(val, ",") {
				ip = strings.TrimSpace(ip)
				if IsPublicIP(ip) {
					return ip
				}
			}
		}
		for _, h := range headers {
			val := r.Header.Get(h)
			if val == "" {
				continue
			}
			for _, ip := range strings.Split(val, ",") {
				ip = strings.TrimSpace(ip)
				if net.ParseIP(ip) != nil {
					return ip
				}
			}
		}
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			return host
		}
		if r.RemoteAddr != "" {
			return r.RemoteAddr
		}
	}
	return ""
}

// IsPublicIP reports whether ip parses and is neither private nor reserved
// (PHP: FILTER_VALIDATE_IP with FILTER_FLAG_NO_PRIV_RANGE|NO_RES_RANGE).
func IsPublicIP(ip string) bool {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return false
	}
	if parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsLinkLocalUnicast() ||
		parsed.IsLinkLocalMulticast() || parsed.IsMulticast() || parsed.IsUnspecified() ||
		parsed.IsInterfaceLocalMulticast() {
		return false
	}
	// Carrier-grade NAT 100.64.0.0/10 and documentation ranges are
	// considered reserved by PHP's filter.
	if v4 := parsed.To4(); v4 != nil {
		if v4[0] == 100 && v4[1]&0xc0 == 64 {
			return false
		}
		if v4[0] == 192 && v4[1] == 0 && v4[2] == 2 {
			return false
		}
		if v4[0] == 198 && v4[1] == 51 && v4[2] == 100 {
			return false
		}
		if v4[0] == 203 && v4[1] == 0 && v4[2] == 113 {
			return false
		}
	}
	return true
}

// ResolveDNSA mirrors resolve_dns_a().
func ResolveDNSA(hostname string) (string, bool) {
	ip, err := resolveFirst(hostname, "ip4")
	return ip, err == nil && ip != ""
}

// ResolveDNSAAAA mirrors resolve_dns_aaaa().
func ResolveDNSAAAA(hostname string) (string, bool) {
	ip, err := resolveFirst(hostname, "ip6")
	return ip, err == nil && ip != ""
}

func resolveFirst(hostname, network string) (string, error) {
	ips, err := net.LookupIP(hostname)
	if err != nil {
		return "", err
	}
	for _, ip := range ips {
		if (network == "ip4" && ip.To4() != nil) || (network == "ip6" && ip.To4() == nil) {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no %s record for %s", network, hostname)
}

var (
	illegalCharsRe  = regexp.MustCompile(`[^\p{L}\p{N}\s\-_.,:;()\[\]/'"]`)
	multipleSpaceRe = regexp.MustCompile(`\s{2,}`)
)

// StripIllegalChars removes characters that IXP\Rules\NoIllegalChars
// rejects. Used when sanitising user supplied names.
func StripIllegalChars(s string) string {
	s = illegalCharsRe.ReplaceAllString(s, "")
	s = multipleSpaceRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// HasIllegalChars reports whether s contains characters NoIllegalChars
// would reject.
func HasIllegalChars(s string) bool {
	return illegalCharsRe.MatchString(s)
}

// FormatCustomerName renders the customer name using the configured
// format: %a = abbreviated name, %s = shortname, %n = full name, %i = ASN,
// %% = literal percent. Mirrors Customer::getFormattedName().
func FormatCustomerName(format, abbreviatedName, shortname, name string, asn int64) string {
	if format == "" {
		format = "%a (AS%i)"
	}
	var sb strings.Builder
	for i := 0; i < len(format); i++ {
		c := format[i]
		if c == '%' && i+1 < len(format) {
			switch format[i+1] {
			case 'a':
				sb.WriteString(abbreviatedName)
				i++
				continue
			case 's':
				sb.WriteString(shortname)
				i++
				continue
			case 'n':
				sb.WriteString(name)
				i++
				continue
			case 'i':
				sb.WriteString(fmt.Sprintf("%d", asn))
				i++
				continue
			case '%':
				sb.WriteByte('%')
				i++
				continue
			}
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

// PascalCase converts a snake_case or kebab-case string to PascalCase the
// way Laravel's Str::studly does.
func PascalCase(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	var sb strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		sb.WriteString(strings.ToUpper(p[:1]))
		sb.WriteString(p[1:])
	}
	return sb.String()
}

// KebabCase converts CamelCase or snake_case to kebab-case (Str::kebab).
func KebabCase(s string) string {
	var sb strings.Builder
	for i, r := range s {
		if r == '_' || r == ' ' {
			sb.WriteByte('-')
			continue
		}
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				sb.WriteByte('-')
			}
			sb.WriteRune(r + 32)
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// SnakeCase converts CamelCase to snake_case (Str::snake).
func SnakeCase(s string) string {
	var sb strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				sb.WriteByte('_')
			}
			sb.WriteRune(r + 32)
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// Contains reports whether needle exists in hay.
func Contains[T comparable](hay []T, needle T) bool {
	for _, h := range hay {
		if h == needle {
			return true
		}
	}
	return false
}

// Map applies fn to every element of in.
func Map[T, U any](in []T, fn func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = fn(v)
	}
	return out
}

// Uniq returns the distinct elements of in preserving order.
func Uniq[T comparable](in []T) []T {
	seen := make(map[T]struct{}, len(in))
	out := make([]T, 0, len(in))
	for _, v := range in {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// IsAjax reports whether the request looks like an AJAX (XMLHttpRequest)
// request, mirroring Laravel's $request->ajax().
func IsAjax(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("X-Requested-With"), "XMLHttpRequest") ||
		strings.Contains(r.Header.Get("Accept"), "application/json") ||
		r.Header.Get("X-Pjax") != ""
}

// ExpectsJSON reports whether the client explicitly asked for JSON.
func ExpectsJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json") || strings.Contains(accept, "+json")
}

var cleanActiveTags = []string{"script", "style", "iframe", "object", "embed", "applet", "form", "link", "meta"}

var (
	cleanBlockRe  = regexp.MustCompile(`(?is)<\s*(script|style|iframe|object|embed|applet|form)\b[^>]*>.*?<\s*/\s*(script|style|iframe|object|embed|applet|form)\s*>`)
	cleanOnAttrRe = regexp.MustCompile(`(?i)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	cleanJSURLRe  = regexp.MustCompile(`(?i)(href|src|action)\s*=\s*(["']?)\s*(javascript|vbscript|data)\s*:[^"'>\s]*`)
	cleanTagLoose = regexp.MustCompile(`(?is)<\s*/?\s*(script|style|iframe|object|embed|applet|form|link|meta)\b[^>]*>?`)
)

// Clean is a conservative stand-in for the upstream clean() HTMLPurifier
// helper: it strips active content (script/style/iframe/embed bodies, inline
// event handlers and javascript:/data: URLs) while keeping benign markup.
func Clean(s string) string {
	s = cleanBlockRe.ReplaceAllString(s, "")
	s = cleanTagLoose.ReplaceAllString(s, "")
	s = cleanOnAttrRe.ReplaceAllString(s, "")
	s = cleanJSURLRe.ReplaceAllString(s, "$1=$2#")
	return s
}

// DiffForHumans renders the elapsed time since t like Carbon's
// diffForHumans() (one part, "ago" suffix, PHP date_diff() semantics):
// "30 seconds ago", "1 minute ago", "2 hours ago", "1 day ago",
// "3 weeks ago", "1 month ago", "11 months ago", "2 years ago".
func DiffForHumans(t time.Time) string {
	return diffForHumansAt(t, time.Now())
}

// diffForHumansAt is DiffForHumans with an explicit reference time (testing).
func diffForHumansAt(t, now time.Time) string {
	if now.Before(t) {
		t, now = now, t
	}
	y, mo, d, h, mi, s := dateDiff(t, now)
	unit, n := "", 0
	switch {
	case y > 0:
		unit, n = "year", y
	case mo > 0:
		unit, n = "month", mo
	case d >= 7:
		unit, n = "week", d/7
	case d > 0:
		unit, n = "day", d
	case h > 0:
		unit, n = "hour", h
	case mi > 0:
		unit, n = "minute", mi
	default:
		unit, n = "second", s
	}
	return fmt.Sprintf("%d %s ago", n, plural(n, unit))
}

// dateDiff mirrors PHP date_diff() for two times (a <= b): the calendar
// years / months / days / hours / minutes / seconds from a to b.
func dateDiff(a, b time.Time) (y, mo, d, h, mi, s int) {
	a = a.In(b.Location())
	y = b.Year() - a.Year()
	mo = int(b.Month()) - int(a.Month())
	d = b.Day() - a.Day()
	h = b.Hour() - a.Hour()
	mi = b.Minute() - a.Minute()
	s = b.Second() - a.Second()
	if s < 0 {
		s += 60
		mi--
	}
	if mi < 0 {
		mi += 60
		h--
	}
	if h < 0 {
		h += 24
		d--
	}
	if d < 0 {
		// Borrow the length of the month preceding b.
		firstOfB := time.Date(b.Year(), b.Month(), 1, 0, 0, 0, 0, b.Location())
		d += firstOfB.AddDate(0, -1, 0).AddDate(0, 1, -1).Day()
		mo--
	}
	if mo < 0 {
		mo += 12
		y--
	}
	return
}

func plural(n int, unit string) string {
	if n == 1 {
		return unit
	}
	return unit + "s"
}
