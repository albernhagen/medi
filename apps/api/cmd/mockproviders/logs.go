package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"medi/internal/providers/cloudlogging"
)

// logEvery is the time between two made-up log entries.
const logEvery = 5 * time.Minute

// logFilter is the only shape of filter the stand-in reads: the one internal/providers/cloudlogging writes.
var logFilter = regexp.MustCompile(`^resource\.type="(cloud_run_revision|cloud_run_job)" AND resource\.labels\.(service_name|job_name)="([a-z-]+)" AND ` +
	`logName=\("[^()]+"\) AND timestamp>="([^"]+)" AND timestamp<="([^"]+)"(?: AND \(severity>=([A-Z]+) OR severity=DEFAULT\))?$`)

// logSeverities are Cloud Logging's, from the lowest. An entry without one has DEFAULT.
var logSeverities = []string{"DEFAULT", "DEBUG", "INFO", "NOTICE", "WARNING", "ERROR", "CRITICAL", "ALERT", "EMERGENCY"}

// logEntries answers for Cloud Logging's entries.list: an entry every 5 minutes, newest first, up to now.
func (p *proxy) logEntries(w http.ResponseWriter, r *http.Request) {
	// A real token can't go unnoticed.
	if r.Header.Get("Authorization") != "Bearer "+cloudlogging.MadeUpToken {
		http.Error(w, "mockproviders: only the made-up token is taken here", http.StatusUnauthorized)
		return
	}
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
	m := logFilter.FindStringSubmatch(ask.Filter)
	if m == nil || ask.OrderBy != "timestamp desc" || len(ask.ResourceNames) != 1 || !strings.HasPrefix(ask.ResourceNames[0], "projects/demo-") {
		p.unknown(w, r, "a search it doesn't know")
		return
	}
	start, startErr := time.Parse(time.RFC3339, m[4])
	end, endErr := time.Parse(time.RFC3339, m[5])
	// The page token is how many entries came before.
	before, tokenErr := 0, error(nil)
	if ask.PageToken != "" {
		before, tokenErr = strconv.Atoi(ask.PageToken)
	}
	if err := errors.Join(startErr, endErr, tokenErr); err != nil || ask.PageSize < 1 || before < 0 {
		badRequest(w, fmt.Errorf("a bad time, page size or page token: %v", err))
		return
	}
	if now := p.now(); end.After(now) {
		end = now
	}

	entries, next, skip := []map[string]any{}, "", before
	for at := end.Truncate(logEvery); !at.Before(start); at = at.Add(-logEvery) {
		entry := madeUpLogEntry(m[3], m[1] == "cloud_run_job", at)
		if !logSeverityPasses(entry["severity"], m[6]) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(entries) == ask.PageSize {
			next = strconv.Itoa(before + ask.PageSize)
			break
		}
		entries = append(entries, entry)
	}
	writeJSON(w, map[string]any{"entries": entries, "nextPageToken": next})
}

// logSeverityPasses is the filter (severity>=lowest OR severity=DEFAULT).
func logSeverityPasses(severity any, lowest string) bool {
	if severity == nil || lowest == "" {
		return true
	}
	for _, s := range logSeverities {
		switch s {
		case lowest:
			return true
		case severity:
			return false
		}
	}
	return false
}

// madeUpLogEntry is the entry at a time: a service's request or line, or a job's line. Some hold an address, a
// token or a query, all made up, to show that Medi takes them out. Like the real ones, a program's lines have no
// severity of their own.
func madeUpLogEntry(name string, job bool, at time.Time) map[string]any {
	entry := map[string]any{"timestamp": at.UTC().Format(time.RFC3339Nano)}
	n := at.Unix() / int64(logEvery/time.Second)
	if job {
		level, message := "INFO", "made-up run finished"
		if n%6 == 0 {
			level, message = "WARN", "made-up email to friend1@example.com was late"
		}
		entry["textPayload"] = fmt.Sprintf("time=%s level=%s msg=%q job=%s", at.UTC().Format(time.RFC3339), level, message, name)
		return entry
	}
	switch n % 4 {
	case 0:
		entry["jsonPayload"] = map[string]any{"time": at.UTC().Format(time.RFC3339), "level": "ERROR", "msg": "made-up source failed",
			"error": `Get "https://api.example.com/v1/forecast?latitude=39.8&key=made-up": connection reset by 203.0.113.7`}
	case 1:
		entry["textPayload"] = "[sign-in] made-up line for friend1@example.com, with no level"
	default:
		status, severity := 200, "INFO"
		if n%8 == 2 {
			status, severity = 503, "ERROR"
		}
		entry["severity"] = severity
		entry["httpRequest"] = map[string]any{"requestMethod": "GET", "requestUrl": "https://medi.example.com/forecast?latitude=39.8&code=made-up",
			"status": status, "latency": "0.035s", "remoteIp": "203.0.113.7", "userAgent": "made-up browser"}
	}
	return entry
}
