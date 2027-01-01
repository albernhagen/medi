package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// logEvery is how far apart the made-up log lines are: 48 hours hold more than one answer of read_logs.
const logEvery = 10 * time.Minute

var (
	logService = regexp.MustCompile(`resource\.labels\.(?:service_name|job_name)="([a-z-]+)"`)
	logFrom    = regexp.MustCompile(`timestamp>="([^"]+)"`)
	logTo      = regexp.MustCompile(`timestamp<="([^"]+)"`)
)

// logEntries is Cloud Logging's entries.list: made-up lines of the service the filter names, newest first. It
// reads the service and the time range from the filter and leaves the text and the severity to Medi, which
// checks each line again.
func (p *proxy) logEntries(w http.ResponseWriter, r *http.Request) {
	var ask struct {
		ResourceNames []string `json:"resourceNames"`
		Filter        string   `json:"filter"`
		OrderBy       string   `json:"orderBy"`
		PageSize      int      `json:"pageSize"`
		PageToken     string   `json:"pageToken"`
	}
	if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
		badRequest(w, err)
		return
	}
	service, first, last := logService.FindStringSubmatch(ask.Filter), logFrom.FindStringSubmatch(ask.Filter), logTo.FindStringSubmatch(ask.Filter)
	if service == nil || first == nil || last == nil || len(ask.ResourceNames) != 1 || ask.OrderBy != "timestamp desc" || ask.PageSize < 1 {
		p.unknown(w, r, "a search for logs it doesn't know")
		return
	}
	from, fromErr := time.Parse(time.RFC3339Nano, first[1])
	to, toErr := time.Parse(time.RFC3339Nano, last[1])
	if err := errors.Join(fromErr, toErr); err != nil {
		badRequest(w, err)
		return
	}
	// The page token is how many lines came before.
	skip, _ := strconv.Atoi(ask.PageToken)
	entries := []map[string]any{}
	next := ""
	newest := to
	if now := p.now(); newest.After(now) {
		newest = now
	}
	at := newest.Truncate(logEvery).Add(-time.Duration(skip) * logEvery)
	for ; !at.Before(from); at = at.Add(-logEvery) {
		if len(entries) == ask.PageSize {
			next = strconv.Itoa(skip + len(entries))
			break
		}
		entries = append(entries, madeUpLogLine(ask.ResourceNames[0], service[1], at))
	}
	writeJSON(w, map[string]any{"entries": entries, "nextPageToken": next})
}

// madeUpLogLine is one line of each kind in turn. What it has of an email, an address and a query is for
// Medi to hide.
func madeUpLogLine(project, service string, at time.Time) map[string]any {
	entry := map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano)}
	log := "stdout"
	switch at.Unix() / int64(logEvery/time.Second) % 4 {
	case 0:
		log, entry["severity"] = "requests", "INFO"
		entry["httpRequest"] = map[string]any{
			"requestMethod": "GET", "requestUrl": "https://medi.example.com/made-up?code=made-up", "status": 200, "latency": "0.120s",
			"remoteIp": "203.0.113.7", "userAgent": "made up",
		}
	case 1:
		entry["jsonPayload"] = map[string]any{"level": "INFO", "msg": "Made up for testing: " + service + " ran", "lines": 12}
	case 2:
		entry["jsonPayload"] = map[string]any{"level": "ERROR", "msg": "Made up for testing: no account for stranger@example.com"}
	default:
		log, entry["textPayload"] = "stderr", "Made up for testing: a line with no level"
	}
	entry["logName"] = project + "/logs/run.googleapis.com%2F" + log
	return entry
}
