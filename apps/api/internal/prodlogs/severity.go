package prodlogs

import (
	"regexp"
	"strings"
)

// Severity is how serious a line is, in Cloud Logging's order and numbers.
type Severity int

// The severities. Unknown is a line with no level anywhere.
const (
	Unknown   Severity = 0
	Debug     Severity = 100
	Info      Severity = 200
	Notice    Severity = 300
	Warning   Severity = 400
	Error     Severity = 500
	Critical  Severity = 600
	Alert     Severity = 700
	Emergency Severity = 800
)

// severityNames are the names programs write, with Cloud Logging's own name of each severity first.
var severityNames = []struct {
	severity Severity
	names    []string
}{
	{Debug, []string{"DEBUG", "TRACE"}},
	{Info, []string{"INFO"}},
	{Notice, []string{"NOTICE"}},
	{Warning, []string{"WARNING", "WARN"}},
	{Error, []string{"ERROR"}},
	{Critical, []string{"CRITICAL", "FATAL", "PANIC"}},
	{Alert, []string{"ALERT"}},
	{Emergency, []string{"EMERGENCY"}},
}

func (s Severity) String() string {
	for _, known := range severityNames {
		if known.severity == s {
			return known.names[0]
		}
	}
	return "UNKNOWN"
}

// LevelsBelow are the names a program writes for a severity under s.
func (s Severity) LevelsBelow() []string {
	var out []string
	for _, known := range severityNames {
		if known.severity < s {
			out = append(out, known.names...)
		}
	}
	return out
}

func parseSeverity(name string) (Severity, bool) {
	for _, known := range severityNames {
		for _, n := range known.names {
			if strings.EqualFold(n, name) {
				return known.severity, true
			}
		}
	}
	return Unknown, false
}

// ParseSeverity reads Cloud Logging's severity. None, DEFAULT and a name it doesn't know are Unknown.
func ParseSeverity(name string) Severity {
	severity, _ := parseSeverity(name)
	return severity
}

const levelWords = `TRACE|DEBUG|INFO|NOTICE|WARNING|WARN|ERROR|CRITICAL|FATAL|PANIC|ALERT|EMERGENCY`

var (
	// levelField is the level in Go's plain log lines: time=... level=INFO msg=...
	levelField = regexp.MustCompile(`(?i)(?:^|\s)level="?(` + levelWords + `)\b`)
	// levelAtStart is a line that starts with its level, perhaps after a date: "ERROR no answer", "[warn] late"
	// or "Error: no answer", but not "Alert check finished".
	levelAtStart = regexp.MustCompile(`^(?:\d{4}[-/]\d\d[-/]\d\d[T ]\d\d:\d\d:\d\d\S*)?[^\pL\pN]*(?:(` + levelWords + `)\b|((?i:` + levelWords + `))[\]:])`)
)

// levelWritten finds the level a program wrote in the line itself. Medi's API writes JSON with a "level",
// which Cloud Logging doesn't read.
func levelWritten(entry Entry) Severity {
	for _, key := range []string{"level", "severity"} {
		if text, ok := entry.Fields[key].(string); ok {
			// Go writes a level between two named ones as INFO+2.
			name, _, _ := strings.Cut(strings.ReplaceAll(text, "-", "+"), "+")
			if severity, ok := parseSeverity(name); ok {
				return severity
			}
		}
	}
	text := plain(entry.Text)
	if entry.Fields != nil {
		text = plain(message(entry.Fields))
	}
	for _, pattern := range []*regexp.Regexp{levelField, levelAtStart} {
		if found := pattern.FindStringSubmatch(text); found != nil {
			severity, _ := parseSeverity(strings.Join(found[1:], ""))
			return severity
		}
	}
	return Unknown
}
