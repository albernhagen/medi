package prodlogs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// This file decides what of a log line may be shown: no email address, request header, caller's address, URL
// query, token or sign-in code. Medi tries not to log any of them, so this is the second check. When a rule
// can't tell, it hides.

// What stands in for what is hidden.
const (
	hiddenEmail  = "[email]"
	hiddenIP     = "[ip]"
	hiddenHeader = "[request header]"
	hidden       = "[hidden]"
)

// show returns an entry's text as the answer has it.
func show(entry Entry) string {
	switch {
	case entry.Request != nil:
		return showRequest(*entry.Request)
	case entry.Fields != nil:
		return showFields(entry.Fields)
	}
	return clean(entry.Text)
}

// showRequest shows the method, the path, the status and the duration, and nothing else of a request.
func showRequest(r Request) string {
	address, _, _ := strings.Cut(r.URL, "?")
	address, _, _ = strings.Cut(address, "#")
	path := hidden
	if u, err := url.Parse(address); err == nil {
		path = clean(strings.ReplaceAll(u.Path, "\n", " "))
	}
	parts := []string{clean(r.Method), path, fmt.Sprint(r.Status)}
	if r.Duration > 0 {
		parts = append(parts, fmt.Sprintf("%.3fs", r.Duration.Seconds()))
	}
	return strings.Join(parts, " ")
}

var messageKeys = []string{"msg", "message"}

// message is the main text of a JSON line.
func message(fields map[string]any) string {
	for _, key := range messageKeys {
		if text, ok := fields[key].(string); ok {
			return text
		}
	}
	return ""
}

// showFields shows a JSON line as its message, then its other fields by name.
func showFields(fields map[string]any) string {
	var parts []string
	if text := clean(message(fields)); text != "" {
		parts = append(parts, text)
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		// The line has its own time and severity.
		if _, isText := fields[key].(string); isText && slices.Contains([]string{"msg", "message", "level", "severity", "time", "timestamp"}, key) {
			continue
		}
		cleaned := cleanField(key, fields[key])
		text, ok := cleaned.(string)
		if !ok || strings.ContainsAny(text, " \n\"") {
			text = asJSON(cleaned)
		}
		parts = append(parts, clean(key)+"="+text)
	}
	return strings.Join(parts, " ")
}

// cleanField returns a field's value without what may not be shown.
func cleanField(key string, value any) any {
	number, isNumber := value.(json.Number)
	if secretField.MatchString(key) && (!isNumber || !countsTokens.MatchString(key)) {
		return hidden
	}
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, inner := range v {
			out[clean(k)] = cleanField(k, inner)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, inner := range v {
			out[i] = cleanField(key, inner)
		}
		return out
	case string:
		if codeField.MatchString(key) && !harmlessCode.MatchString(v) {
			return hidden
		}
		return clean(v)
	}
	if isNumber && codeField.MatchString(key) && !harmlessCode.MatchString(number.String()) {
		return hidden
	}
	return value
}

func asJSON(value any) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	// The value came from JSON, so it can be written as JSON.
	_ = encoder.Encode(value)
	return strings.TrimSpace(out.String())
}

var terminalColor = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// plain drops colors and invisible characters, which could hide an address from the rules below or an
// instruction from the reader, and keeps line breaks.
func plain(text string) string {
	text = terminalColor.ReplaceAllString(text, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t' || r == '\r' || unicode.Is(unicode.Z, r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
}

const (
	// headerNames are request headers no other text is likely to name.
	headerNames = `(?:(?:x|sec|cf|if|proxy|accept|content|access-control)-[a-z0-9-]+|user[_-]?agent|(?:set-)?cookie|authorization|referer|traceparent|tracestate|true-client-ip|cache-control|upgrade-insecure-requests|transfer-encoding|keep-alive|last-event-id)`
	// headerWords are request headers that are also everyday words.
	headerWords = `(?:host|accept|connection|origin|pragma|upgrade|via|te|dnt|priority|expect|range|forwarded)`
	// secretNames are parts of the names of values nobody but their holder may have.
	secretNames = `(?:token|secret|passw(?:or)?d|pwd|api[_-]?key|private[_-]?key|credential|session|assertion|signature|code[_-]?verifier|code[_-]?challenge|nonce|jwt)`
	// codeNames are names of sign-in codes, and of harmless codes too.
	codeNames = `(?:(?:(?:auth(?:orization)?|sign-?in|device|user)[_-]?)?code|state|otp|pin)`
	// closingQuote may follow a name, with backslashes when it is JSON that is itself inside quotes.
	closingQuote = `\\*["']?`
	// writtenAs is what stands between a name and its value.
	writtenAs = closingQuote + `\s*[:=]\s*`
	// writtenValue is a value after a name: in quotes, or up to a space or a closing mark.
	writtenValue = `(\\+"[^"\n]*"?|"(?:\\.|[^"\\\n])*"?|'[^'\n]*'?|[^\s"',;)}\]]+)`
)

var (
	secretField  = regexp.MustCompile(`(?i)header|cookie|authorization|query|` + secretNames + `|^` + headerNames + `$`)
	countsTokens = regexp.MustCompile(`(?i)tokens$`)
	codeField    = regexp.MustCompile(`(?i)^` + codeNames + `$`)
	// harmlessCode is a status such as 503, a name such as not_invited or DeadlineExceeded, an error's name such as
	// ECONNREFUSED or PERMISSION_DENIED, or a US state.
	harmlessCode = regexp.MustCompile(`^(?:\d{1,3}|[A-Z]{2}|E[A-Z]{2,}|[A-Z]+(?:_[A-Z]+[0-9]?)+|(?:[A-Z]?[a-z]{2,}[ _-]?)+)$`)
	// lowerWord is a word of a sentence. A token that long in lower-case letters alone is not likely.
	lowerWord = regexp.MustCompile(`^[a-z]{1,15}$`)
	digits    = regexp.MustCompile(`^\d+$`)

	// headerLines are headers in text, hidden to the end of the line: a named one anywhere, a word that is also a
	// header at the start of a line or in Go's map[Host:[...]], and a whole set of them.
	headerLines = regexp.MustCompile(`(?im)(^|[^\w-])(?:["']?` + headerNames + writtenAs + `|\b(?:raw)?headers?` + closingQuote + `\s*[:=]?\s*(?:map\[|http\.header|headers\b|[{\[])|["']?` + headerWords + closingQuote + `:\[)[^\n]*`)
	headerStart = regexp.MustCompile(`(?im)^[\s>*]*` + closingQuote + headerWords + closingQuote + `:\s[^\n]*`)

	// urlQuery is what follows the "?" of an address; queryPairs is name=value&name=value with no address.
	urlQuery   = regexp.MustCompile(`(/[^\s?"]*)\?(?:\\.|[^\s"])+`)
	bareQuery  = regexp.MustCompile(`\?[\w.~%\[\]-]+=(?:\\.|[^\s"])*`)
	queryPairs = regexp.MustCompile(`[\w.~%\[\]-]+=[^\s"&]*(?:&[\w.~%\[\]-]+=[^\s"&]*)+`)

	secretPair = regexp.MustCompile(`(?i)(["']?)([\w.-]*` + secretNames + `[\w.-]*)(` + writtenAs + `)` + writtenValue)
	codePair   = regexp.MustCompile(`(?i)(\b` + codeNames + writtenAs + `)` + writtenValue)
	scheme     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+([\w.~+/=-]+)`)
	knownToken = regexp.MustCompile(`\b(?:eyJ[\w-]+(?:\.[\w-]*)*|ya29\.[\w.-]+)`)
	longWord   = regexp.MustCompile(`[\w~+-]{24,}=*`)

	email = regexp.MustCompile(`(?i)(?:"[^"\n]+"|[^\s"<>()\[\]{},;:&/\\|@]+)(?:@|%40|%2540|\\u0040)[\pL\pN-]+(?:\.[\pL\pN-]+)*\.(?:xn--[a-z0-9-]+|\pL{2,})`)
	// fieldName is the name in to=someone@example.com.
	fieldName = regexp.MustCompile(`^[\w.-]+=`)
	ipv4      = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// withColons is any word with two colons, such as an IPv6 address or a time.
	withColons = regexp.MustCompile(`[\pL\pN.%]*:[\pL\pN.%]*:[\pL\pN.%:]*`)
)

// clean returns outside text without what may not be shown.
func clean(text string) string {
	text = plain(text)
	text = headerLines.ReplaceAllString(text, "${1}"+hiddenHeader)
	text = headerStart.ReplaceAllString(text, hiddenHeader)
	text = urlQuery.ReplaceAllString(text, "${1}?"+hidden)
	text = bareQuery.ReplaceAllString(text, "?"+hidden)
	text = queryPairs.ReplaceAllString(text, hidden)
	text = scheme.ReplaceAllStringFunc(text, func(found string) string {
		if m := scheme.FindStringSubmatch(found); !lowerWord.MatchString(m[2]) {
			return m[1] + " " + hidden
		}
		return found
	})
	text = secretPair.ReplaceAllStringFunc(text, func(found string) string {
		m := secretPair.FindStringSubmatch(found)
		// "read the token: connection refused" and "output_tokens=200" say nothing secret.
		if prose := m[1] == "" && m[3] == ": " && lowerWord.MatchString(m[4]); prose || countsTokens.MatchString(m[2]) && digits.MatchString(m[4]) {
			return found
		}
		return m[1] + m[2] + m[3] + hidden
	})
	text = codePair.ReplaceAllStringFunc(text, func(found string) string {
		m := codePair.FindStringSubmatch(found)
		if harmlessCode.MatchString(strings.Trim(m[2], `\"'.`)) {
			return found
		}
		return m[1] + hidden
	})
	text = email.ReplaceAllStringFunc(text, func(found string) string { return fieldName.FindString(found) + hiddenEmail })
	text = knownToken.ReplaceAllString(text, hidden)
	text = longWord.ReplaceAllStringFunc(text, func(word string) string {
		if looksRandom(word) {
			return hidden
		}
		return word
	})
	text = withColons.ReplaceAllStringFunc(text, hideIPv6)
	return ipv4.ReplaceAllString(text, hiddenIP)
}

// looksRandom reports whether a word of 24 or more characters is more likely a token, a key or an ID than a
// name. Medi's own codes and tokens are 43 characters of base64.
func looksRandom(word string) bool {
	upper := strings.ContainsFunc(word, unicode.IsUpper)
	lower := strings.ContainsFunc(word, unicode.IsLower)
	digit := strings.ContainsFunc(word, unicode.IsDigit)
	return upper && lower && digit || digit && (upper || lower) && len(word) >= 32 || upper && lower && len(word) >= 40
}

// hideIPv6 hides the address in a word such as 2001:db8::1 or ip:2001:db8::1.
func hideIPv6(word string) string {
	trimmed := strings.TrimRight(word, ".")
	if strings.HasSuffix(trimmed, ":") && !strings.HasSuffix(trimmed, "::") {
		trimmed = trimmed[:len(trimmed)-1] // "2001:db8::1: refused"
	}
	for start := 0; ; {
		if addr, err := netip.ParseAddr(trimmed[start:]); err == nil && addr.Is6() {
			return word[:start] + hiddenIP + word[len(trimmed):]
		}
		next := strings.IndexByte(trimmed[start:], ':')
		if next < 0 {
			return word
		}
		start += next + 1
	}
}
