package prodlogs

import (
	"net/netip"
	"regexp"
	"strings"
	"unicode"
)

const (
	removed      = "[removed]"
	emailRemoved = "[email]"
	ipRemoved    = "[ip]"
)

// privateField matches the names of structured fields that hold a header, an address or a secret.
var privateField = regexp.MustCompile(`(?i)token|secret|passw|session|cookie|authori[sz]ation|header|api[-_]?key|private[-_]?key|credential|user[-_]?agent|referr?er|forwarded|^query|^(remote|client|caller)[-_]?(ip|addr)|^(code[-_]?verifier|assertion)$`)

// Each pattern works on any text: a log line can hold an address, a header or a piece of JSON anywhere.
var (
	// queryAfterPath is a URL or path with its query or fragment, also when the ? itself is percent-encoded. The
	// query ends at a space, or at a quote, which JSON in a line writes as \".
	queryAfterPath = regexp.MustCompile(`((?:[a-zA-Z][a-zA-Z0-9+.-]*://|/)[^\s?#"<>\\]*?)(?:[?#]|%(?:25)*(?:3[Ff]|23))(?:[^\s"\\]|\\[^\s"])+`)
	// bareQuery is a query on its own, such as ?code=abc.
	bareQuery = regexp.MustCompile(`\?[\w.%\[\]-]+=(?:[^\s"\\]|\\[^\s"])*`)
	// header is a request header's name with its value, which goes on to the end of the line.
	header = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization|(?:set-)?cookie|user[-_]?agent|referer|forwarded|accept(?:-[a-z]+)?|x-[a-z0-9-]+|(?:request[-_]?)?headers)\b(["'\\]*\s*[:=])[^\n]*`)
	bearer = regexp.MustCompile(`(?i)\bbearer\s+[^\s"',;\\]+`)
	// email leaves out =, : and / before the @, so that in email=a@example.com only the address goes.
	email = regexp.MustCompile("[\\p{L}\\p{N}.!#$%&'*+^_`{|}~-]+(?:@|%(?:25)*40)[\\p{L}\\p{N}-]+(?:\\.[\\p{L}\\p{N}-]+)*\\.(?:xn--[a-zA-Z0-9-]+|\\p{L}{2,})")
	// secretValue is a value with a name that says it is secret, in key=value, "key":"value" or key: value.
	secretValue = regexp.MustCompile(`(?i)\b([\w-]*(?:token|session|secret|password|passwd|api[-_]?key|private[-_]?key|assertion|code[-_]?verifier|code))(["'\\]*\s*[:=]\s*["'\\]*)(\[(?:removed|email)\]|[^\s"',;&}\]\\]+)`)
	// knownSecret is the start of a signed token, and of the keys of the services Medi uses.
	knownSecret = regexp.MustCompile(`\beyJ[\w-]+(?:\.[\w-]*)*|\bya29\.[\w.-]+|\bAIza[\w-]{10,}|\bsk-[\w-]{10,}|\bre_\w{10,}|\bGOCSPX-[\w-]+|\b[14]/{1,2}0[\w-]{10,}`)
	// opaque is long enough to be one of Medi's own codes or tokens, which are 43 characters.
	opaque = regexp.MustCompile(`[\w+-]{32,}`)
	ipv4   = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
	ipv6   = regexp.MustCompile(`[0-9A-Fa-f]*:[0-9A-Fa-f.]*:[0-9A-Fa-f:.]*`)
	// coordinate is half of a point that someone looked up or saved, with its name, as Medi's own lines write it.
	coordinate = regexp.MustCompile(`(?i)\b([\w-]*(?:latitude|longitude)|lat|lon|lng)(["'\\]*\s*[:=]\s*["'\\]*)-?\d+(?:\.\d+)?(?:e[+-]?\d+)?`)
	// point is both halves without a name, such as 39.64,-105.87 in the path of a request, or 3964_-10587 in the key
	// of a stored forecast.
	point = regexp.MustCompile(`-?\d{1,3}\.\d{2,}(?:,\s?|_|%2[Cc])-?\d{1,3}\.\d{2,}|\d{4}_-\d{4,5}`)
)

// Redact takes out of a log line what must not leave Medi: email and IP addresses, request headers, the query of a
// URL, tokens, keys, sign-in codes and the coordinates of a place someone looked up or saved. It would rather
// take out too much, such as a long ID.
func Redact(text string) string {
	// Characters that can't be seen could split an address in two.
	text = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "\uFFFD"))

	text = queryAfterPath.ReplaceAllString(text, "${1}?"+removed)
	text = bareQuery.ReplaceAllString(text, "?"+removed)
	text = header.ReplaceAllString(text, "${1}${2} "+removed)
	text = bearer.ReplaceAllString(text, "Bearer "+removed)
	text = knownSecret.ReplaceAllString(text, removed)
	text = email.ReplaceAllString(text, emailRemoved)
	text = secretValue.ReplaceAllStringFunc(text, withoutSecretValue)
	text = opaque.ReplaceAllStringFunc(text, func(match string) string {
		if mixed(match) {
			return removed
		}
		return match
	})
	text = ipv6.ReplaceAllStringFunc(text, withoutIPv6)
	text = ipv4.ReplaceAllString(text, ipRemoved)
	text = coordinate.ReplaceAllString(text, "${1}${2}"+removed)
	// After the IP addresses: two of them with a comma between look like a point.
	return point.ReplaceAllString(text, removed)
}

// withoutSecretValue replaces the value of a secretValue match. "access token: metadata server answered 403" and
// "code=404" stay, because they are what the logs are read for.
func withoutSecretValue(match string) string {
	m := secretValue.FindStringSubmatch(match)
	name, between, value := strings.ToLower(m[1]), m[2], m[3]
	sentence := (strings.HasSuffix(name, "token") || strings.HasSuffix(name, "session")) && strings.Contains(between, ":") && !strings.ContainsAny(between, `"'`)
	if (sentence || strings.HasSuffix(name, "code")) && (len(value) < 12 || !mixed(value)) {
		return match
	}
	return m[1] + between + removed
}

// mixed reports whether text has both a letter and a digit, as a random code has and a word doesn't.
func mixed(text string) bool {
	return strings.ContainsFunc(text, unicode.IsDigit) && strings.ContainsFunc(text, unicode.IsLetter)
}

// withoutIPv6 replaces an IPv6 address, with or without a port after it. A time such as 12:30:45 is not one.
func withoutIPv6(match string) string {
	before := ""
	if strings.HasPrefix(match, ":") && !strings.HasPrefix(match, "::") {
		// In "addr:2001:db8::1" the match starts at the first colon.
		before, match = ":", match[1:]
	}
	address := strings.TrimRight(match, ".")
	for range 2 {
		if _, err := netip.ParseAddr(address); err == nil {
			return before + ipRemoved + match[len(address):]
		}
		end := strings.LastIndex(address, ":")
		if end < 0 {
			break
		}
		address = address[:end]
	}
	return before + match
}
