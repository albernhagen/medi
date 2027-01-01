package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/prodlogs"
	"medi/internal/providers/cloudlogging"
)

// logSource answers every search with one page of entries.
type logSource struct {
	entries []prodlogs.Entry
	next    string
	err     error
	asked   []prodlogs.Search
}

func (s *logSource) Page(_ context.Context, search prodlogs.Search) (prodlogs.Page, error) {
	s.asked = append(s.asked, search)
	return prodlogs.Page{Entries: s.entries, Next: s.next}, s.err
}

// logTools is /mcp over source, signed in as email.
func logTools(t *testing.T, source prodlogs.Source, email string) *snowTools {
	t.Helper()
	f := newMCPFixture(t, mcpTestIssuer)
	f.app.mcp.logs = prodlogs.NewReader(source, f.clock)
	return &snowTools{mcpFixture: f, token: f.connect(t, email).AccessToken}
}

const ownerEmail = "owner@example.com"

func TestReadLogs_GivenTheOwner_ThenTheLinesWithTimeSeverityAndTextOnly(t *testing.T) {
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	source := &logSource{entries: []prodlogs.Entry{
		{Time: at, Severity: prodlogs.Error, Text: "could not email friend@example.com from 203.0.113.7"},
		{Time: at.Add(-time.Minute), Request: &prodlogs.Request{Method: "GET", URL: "https://medi.example.com/connect?state=abc", Status: 200, Duration: time.Second}},
	}}
	tools := logTools(t, source, ownerEmail)
	got, failure := tools.call(t, "read_logs", `{"service":"medi-digest","start":"2026-12-31T00:00:00-07:00","end":"2026-12-31T13:00:00Z","minSeverity":"warning"}`)
	if failure != "" {
		t.Fatal(failure)
	}
	want := map[string]any{"service": "medi-digest", "start": "2026-12-31T07:00:00Z", "end": "2026-12-31T13:00:00Z", "cut": false, "incomplete": false, "lines": []any{
		map[string]any{"time": "2026-12-31T12:00:00Z", "severity": "error", "text": "could not email [email] from [ip]"},
		map[string]any{"time": "2026-12-31T11:59:00Z", "severity": "unknown", "text": "GET /connect 200 1000 ms"},
	}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if len(source.asked) != 1 || !source.asked[0].Service.Job || source.asked[0].MinSeverity != prodlogs.Warning {
		t.Errorf("asked %+v", source.asked)
	}

	// Without an end it reads up to now, and no lines is an empty list.
	source.entries = nil
	start := tools.clock().Add(-time.Hour)
	got, failure = tools.call(t, "read_logs", fmt.Sprintf(`{"service":"medi-api","start":%q}`, start.Format(time.RFC3339)))
	if lines, ok := got["lines"].([]any); failure != "" || !ok || len(lines) != 0 || !source.asked[1].End.Equal(tools.clock()) {
		t.Errorf("%v %q, asked %+v", got, failure, source.asked[1])
	}
}

func TestReadLogs_GivenAnyoneElse_ThenNotListedNoSuchToolAndNoSearch(t *testing.T) {
	source := &logSource{}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	post := func(tools *snowTools, body string) string {
		return tools.send(http.MethodPost, "/mcp", tools.token, "application/json", body).Body.String()
	}
	if got := post(logTools(t, source, ownerEmail), list); !strings.Contains(got, `"read_logs"`) {
		t.Errorf("the owner's list: %s", got)
	}
	// With no owner set, the owner is nobody.
	noOwner := logTools(t, source, ownerEmail)
	noOwner.app.ownerEmail = ""
	for who, tools := range map[string]*snowTools{"a friend": logTools(t, source, "friend@example.com"), "no owner set": noOwner} {
		if got := post(tools, list); strings.Contains(got, "read_logs") || !strings.Contains(got, `"whoami"`) {
			t.Errorf("%s: the list is %s", who, got)
		}
		for name, arguments := range map[string]string{
			"a good call": aDayOfLogs,
			"a wrong one": `{"service":"nothing","start":"yesterday"}`,
			"no input":    `{}`,
		} {
			got := post(tools, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_logs","arguments":%s}}`, arguments))
			// The protocol's own error, not the refusal "only Medi's owner can do this" (ADR-0386).
			if !strings.Contains(got, `"error"`) || !strings.Contains(got, "unknown tool") || strings.Contains(got, `"result"`) || strings.Contains(got, "owner") {
				t.Errorf("%s, %s: %s", who, name, got)
			}
		}
	}

	// The tool checks the account itself too, whatever server it is on.
	friend := auth.WithUser(t.Context(), auth.User{UID: "friend", Email: "friend@example.com"})
	for _, ctx := range []context.Context{t.Context(), friend} {
		if _, _, err := noOwner.app.mcpReadLogs(ctx, nil, readLogsInput{}); err == nil || err.Error() != notOwnerMessage {
			t.Errorf("the tool itself: %v", err)
		}
	}
	if len(source.asked) != 0 {
		t.Errorf("searched %d times", len(source.asked))
	}
}

func TestReadLogs_GivenAWrongCall_ThenWhatIsAllowedAndNoSearch(t *testing.T) {
	source := &logSource{}
	tools := logTools(t, source, ownerEmail)
	for arguments, want := range map[string]string{
		`{"service":"andy-api","start":"2026-12-31T00:00:00Z","end":"2026-12-31T01:00:00Z"}`: "service must be one of medi-api",
		`{"service":"medi-api","start":"2026-12-29T00:00:00Z","end":"2026-12-31T00:00:01Z"}`: "at most 48 hours apart",
		`{"service":"medi-api","start":"2026-12-31T00:00:00Z","end":"2026-12-30T00:00:00Z"}`: "end must not be before start",
		`{"service":"medi-api","end":"2026-12-30T00:00:00Z"}`:                                "start must be a time such as",
		`{"service":"medi-api","start":"2026-12-31T00:00:00Z","end":"today"}`:                "end must be a time such as",
	} {
		if _, failure := tools.call(t, "read_logs", arguments); !strings.Contains(failure, want) {
			t.Errorf("%s: %q, want %q", arguments, failure, want)
		}
	}
	if len(source.asked) != 0 {
		t.Errorf("searched %d times", len(source.asked))
	}
}

const aDayOfLogs = `{"service":"medi-api","start":"2026-12-30T00:00:00Z","end":"2026-12-31T00:00:00Z"}`

func TestReadLogs_GivenCloudLoggingFails_ThenPlainWordsAndTheReasonOnlyInTheLog(t *testing.T) {
	for want, err := range map[string]error{
		"no access yet":               fmt.Errorf("%w: Cloud Logging answered 403", prodlogs.ErrNoAccess),
		"can't be read right now":     fmt.Errorf("%w: Cloud Logging answered 429", prodlogs.ErrUnavailable),
		"can't be read right now; as": errors.New("something else answered 500"),
	} {
		tools := logTools(t, &logSource{err: err}, ownerEmail)
		_, failure := tools.call(t, "read_logs", aDayOfLogs)
		if !strings.Contains(failure, want) || strings.Contains(failure, "answered") || !strings.Contains(tools.log.String(), err.Error()) {
			t.Errorf("%v: %q", err, failure)
		}
	}
}

func TestReadLogs_GivenMoreThanFits_ThenTheAnswerSaysSoAndHowToGoOn(t *testing.T) {
	at := time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC)
	entries := func(n int, text string) (out []prodlogs.Entry) {
		for i := range n {
			out = append(out, prodlogs.Entry{Time: at.Add(-time.Duration(i) * time.Second), Text: text})
		}
		return out
	}
	got, _ := logTools(t, &logSource{entries: entries(201, "a")}, ownerEmail).call(t, "read_logs", aDayOfLogs)
	if lines := got["lines"].([]any); len(lines) != 200 || got["cut"] != true || !strings.Contains(got["note"].(string), "newest 200. For older ones, ask again with end set to 2026-12-30T22:56:41Z") {
		t.Errorf("%d lines, cut %v, %v", len(lines), got["cut"], got["note"])
	}
	// call fails the test for an answer over snowToolMaxChars.
	got, _ = logTools(t, &logSource{entries: entries(100, strings.Repeat("<", 1900))}, ownerEmail).call(t, "read_logs", aDayOfLogs)
	if lines := got["lines"].([]any); len(lines) == 0 || len(lines) >= 100 || got["cut"] != true || !strings.Contains(got["note"].(string), fmt.Sprintf("newest %d.", len(lines))) {
		t.Errorf("%d long lines, cut %v, %v", len(lines), got["cut"], got["note"])
	}
	got, _ = logTools(t, &logSource{entries: entries(1, "a"), next: "more"}, ownerEmail).call(t, "read_logs", aDayOfLogs)
	if got["incomplete"] != true || got["cut"] != false || !strings.Contains(got["note"].(string), "The search is incomplete: it stopped at 2026-12-30T23:00:00Z") {
		t.Errorf("incomplete: %v", got)
	}
	got, _ = logTools(t, &logSource{next: "more"}, ownerEmail).call(t, "read_logs", aDayOfLogs)
	if got["incomplete"] != true || !strings.Contains(got["note"].(string), "The search is incomplete") {
		t.Errorf("incomplete without a line: %v", got)
	}
}

func TestNewMCPConnection_ThenItCanReadTheLogs(t *testing.T) {
	cfg := &config.Config{Auth: config.AuthConfig{ProjectID: "demo-medi"}, Invites: config.InvitesConfig{PublicURL: mcpTestIssuer}, RateLimit: config.RateLimitConfig{MaxInstances: 1}}
	if mcp := newMCPConnection(cfg, slog.New(slog.DiscardHandler), nil, nil, nil); mcp == nil || mcp.logs == nil {
		t.Errorf("%+v", mcp)
	}
	// On the emulators it must not look for a real account's token.
	if _, real := logTokens(cfg).(*firestorerest.MetadataTokens); !real {
		t.Error("in production the token is not the service account's")
	}
	cfg.Firestore.EmulatorHost = "127.0.0.1:8081"
	if token, err := logTokens(cfg).Token(t.Context()); err != nil || token != cloudlogging.MadeUpToken {
		t.Errorf("on the emulators: %q, %v", token, err)
	}
}
