package prodlogs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Severity is how serious a line is, in Cloud Logging's order.
type Severity int

// Unknown is a line with no severity in Cloud Logging and no level of its own.
const (
	Unknown Severity = iota
	Debug
	Info
	Notice
	Warning
	Error
	Critical
	Alert
	Emergency
)

var severityNames = []string{"unknown", "debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"}

func (s Severity) String() string { return severityNames[s] }

// atLeast reports whether a line passes the filter lowest. A line of unknown severity always does: it may be serious.
func (s Severity) atLeast(lowest Severity) bool { return s == Unknown || s >= lowest }

// ParseSeverity reads Cloud Logging's names and the levels programs write, in any case. Anything else is Unknown,
// Cloud Logging's DEFAULT included.
func ParseSeverity(name string) Severity {
	name = strings.ToLower(strings.TrimSpace(name))
	// Go's logger writes a level between two names as ERROR+2.
	name, _, _ = strings.Cut(name, "+")
	switch name {
	case "warn":
		return Warning
	case "fatal", "panic":
		return Critical
	}
	return Severity(max(0, slices.Index(severityNames, name)))
}

// writtenLevel finds the level at the start of a text line: Go's "time=… level=WARN msg=…", or "ERROR: …" and
// "[ERROR] …". Further on, the words could be anyone's.
var writtenLevel = regexp.MustCompile(`^(?:time=\S+ )?(?:level=([A-Za-z]+)|\[?(DEBUG|INFO|NOTICE|WARNING|WARN|ERROR|CRITICAL|FATAL)\b)`)

// shownElsewhere are the fields of a structured line that Line has a place for.
var shownElsewhere = map[string]bool{"msg": true, "message": true, "level": true, "severity": true, "time": true, "timestamp": true}

// line turns an entry into one that is safe to show.
func (e Entry) line() Line {
	out := Line{Time: e.Time, Severity: e.Severity}
	if e.Request != nil {
		// The status and duration are numbers, so only the first two can hold anything private.
		out.Text = fmt.Sprintf("%s %s %d %d ms", Redact(e.Request.Method), requestPath(e.Request.URL), e.Request.Status, e.Request.Duration.Milliseconds())
		return out
	}
	text, level := e.Text, ""
	if e.Fields != nil {
		text = fieldsText(e.Fields)
		for _, key := range []string{"severity", "level"} {
			if s, ok := e.Fields[key].(string); ok {
				level = s
			}
		}
	} else if m := writtenLevel.FindStringSubmatch(text); m != nil {
		level = m[1] + m[2]
	}
	if out.Severity == Unknown {
		out.Severity = ParseSeverity(level)
	}
	out.Text = Redact(text)
	return out
}

// requestPath is the path of a request's address, without the host, the query and anything after it.
func requestPath(address string) string {
	if _, rest, ok := strings.Cut(address, "://"); ok {
		_, path, _ := strings.Cut(rest, "/")
		address = "/" + path
	}
	if end := strings.IndexAny(address, "?#"); end >= 0 {
		address = address[:end]
	}
	return Redact(address)
}

// fieldsText writes a structured line as its message and then key=value, sorted by key.
func fieldsText(fields map[string]any) string {
	var parts []string
	for _, key := range []string{"msg", "message"} {
		if fields[key] != nil {
			parts = append(parts, valueText(withoutSecrets(key, fields[key])))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if !shownElsewhere[key] {
			parts = append(parts, key+"="+valueText(withoutSecrets(key, fields[key])))
		}
	}
	return strings.Join(parts, " ")
}

// withoutSecrets replaces each value, at any depth, whose field name says it is private. A number stays: a field
// such as input_tokens counts something.
func withoutSecrets(key string, value any) any {
	switch value := value.(type) {
	case map[string]any:
		if privateField.MatchString(key) {
			return removed
		}
		out := make(map[string]any, len(value))
		for k, v := range value {
			out[k] = withoutSecrets(k, v)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, v := range value {
			out[i] = withoutSecrets(key, v)
		}
		return out
	case string:
		if privateField.MatchString(key) {
			return removed
		}
	}
	return value
}

func valueText(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	// Not json.Marshal: it writes & and < as codes, which would hide a query from Redact.
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "[unreadable]"
	}
	return strings.TrimSpace(out.String())
}
