package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/prodlogs"
	"medi/internal/providers/cloudlogging"
)

// logTools is /mcp for the owner and a friend, over a server that answers as Cloud Logging does.
type logTools struct {
	owner, friend *snowTools

	mu     sync.Mutex
	status int
	answer string
	asked  []string
}

func newLogTools(t *testing.T) *logTools {
	t.Helper()
	lt := &logTools{status: http.StatusOK, answer: "{}"}
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lt.mu.Lock()
		defer lt.mu.Unlock()
		var body struct{ Filter string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		lt.asked = append(lt.asked, body.Filter)
		w.WriteHeader(lt.status)
		_, _ = io.WriteString(w, lt.answer)
	}))
	t.Cleanup(google.Close)
	f := newMCPFixture(t, mcpTestIssuer)
	f.app.mcp.logs = prodlogs.NewReader(cloudlogging.NewClient(cloudlogging.Options{
		ProjectID: "demo-medi", Tokens: cloudlogging.FixedToken("made-up"), UserAgent: "medi (test)", BaseURL: google.URL,
	}), f.clock)
	lt.friend = &snowTools{mcpFixture: f, token: f.connect(t, "friend@example.com").AccessToken}
	lt.owner = &snowTools{mcpFixture: f, token: f.connect(t, "owner@example.com").AccessToken}
	return lt
}

// answers sets the next answers: a log line for each of the JSON objects, and the rest of the answer.
func (lt *logTools) answers(status int, rest string, lines ...string) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for i, line := range lines {
		lines[i] = `{"logName":"projects/demo-medi/logs/run.googleapis.com%2Fstdout","timestamp":"2026-12-31T19:39:00Z",` + line[1:]
	}
	lt.status, lt.answer, lt.asked = status, `{"entries":[`+strings.Join(lines, ",")+`]`+rest+`}`, nil
}

const askForLogs = `{"service":"api","from":"2026-12-31T12:00:00-07:00","to":"2026-12-31T13:00:00-07:00"}`

func TestReadLogs_GivenTheOwner_ThenTheLinesWithNothingPrivate(t *testing.T) {
	lt := newLogTools(t)
	lt.answers(http.StatusOK, "",
		`{"severity":"ERROR","httpRequest":{"requestMethod":"GET","requestUrl":"https://medi.example.com/areas?token=abc","status":500,"latency":"1.5s","remoteIp":"203.0.113.7"}}`,
		`{"jsonPayload":{"level":"WARN","msg":"no account for bob@example.com","authorization":"Bearer abc"}}`,
		`{"textPayload":"plain"}`)
	got, failure := lt.owner.call(t, "read_logs", askForLogs)
	if failure != "" {
		t.Fatal(failure)
	}
	wantFields(t, got, map[string]any{"service": "medi-api", "from": "2026-12-31T19:00:00Z", "to": "2026-12-31T20:00:00Z", "cut": false, "incomplete": false})
	lines := got["lines"].([]any)
	if len(lines) != 3 || got["note"] != nil {
		t.Fatalf("got %v", got)
	}
	for i, want := range []map[string]any{
		{"time": "2026-12-31T19:39:00Z", "severity": "ERROR", "text": "GET /areas 500 1.500s"},
		{"severity": "WARNING", "text": "no account for [email] authorization=[hidden]"},
		{"severity": "UNKNOWN", "text": "plain"},
	} {
		wantFields(t, lines[i].(map[string]any), want)
	}
	if len(lt.asked) != 1 || !strings.Contains(lt.asked[0], `service_name="medi-api"`) {
		t.Errorf("asked %q", lt.asked)
	}
	// Only the severity and the text are left to check here: internal/prodlogs tests the rest.
	got, failure = lt.owner.call(t, "read_logs", strings.Replace(askForLogs, "{", `{"text":"bob \" OR x","minSeverity":"error",`, 1))
	if failure != "" || len(got["lines"].([]any)) != 0 || !strings.Contains(lt.asked[1], `("bob") AND ("OR") AND ("x")`) || !strings.Contains(lt.asked[1], "severity>=ERROR") {
		t.Errorf("%v, %s, asked %q", got, failure, lt.asked)
	}
}

func TestReadLogs_GivenEveryServiceOfMedis_ThenTheToolNamesIt(t *testing.T) {
	field, _ := reflect.TypeFor[readLogsInput]().FieldByName("Service")
	for _, service := range prodlogs.Services {
		if !strings.Contains(field.Tag.Get("jsonschema"), service.Name) {
			t.Errorf("the description of service doesn't name %s", service.Name)
		}
	}
}

func TestReadLogs_GivenAnyoneButTheOwner_ThenNoSuchToolAndNoCallToGoogle(t *testing.T) {
	lt := newLogTools(t)
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	call := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_logs","arguments":%s}}`, askForLogs)
	if w := lt.owner.send(http.MethodPost, "/mcp", lt.owner.token, "application/json", list); !strings.Contains(w.Body.String(), `"read_logs"`) {
		t.Errorf("the owner's list: %s", w.Body)
	}
	if w := lt.friend.send(http.MethodPost, "/mcp", lt.friend.token, "application/json", list); strings.Contains(w.Body.String(), "read_logs") || !strings.Contains(w.Body.String(), "whoami") {
		t.Errorf("a friend's list: %s", w.Body)
	}
	// The protocol's own error, as for a tool that doesn't exist.
	if w := lt.friend.send(http.MethodPost, "/mcp", lt.friend.token, "application/json", call); !strings.Contains(w.Body.String(), `"error"`) || strings.Contains(w.Body.String(), "owner") {
		t.Errorf("a friend's call: %s", w.Body)
	}
	// The tool checks the account itself too, whatever server it is on.
	if _, _, err := lt.owner.app.mcpReadLogs(context.Background(), nil, readLogsInput{Service: "api", From: "2026-12-31T12:00:00-07:00"}); err == nil {
		t.Error("the tool answered without an account")
	}
	if len(lt.asked) != 0 {
		t.Errorf("Cloud Logging was asked %q", lt.asked)
	}
}

func TestReadLogs_GivenAnInputItCantUse_ThenWhatIsAllowedAndNoCallToGoogle(t *testing.T) {
	lt := newLogTools(t)
	for arguments, want := range map[string]string{
		`{"service":"cloudsql","from":"2026-12-31T12:00:00Z"}`:                          "medi-api, medi-web",
		`{"service":"api","from":"yesterday"}`:                                          "from must be a time with its zone",
		`{"service":"api","from":"2026-12-31T12:00:00Z","to":"2026-12-31T13:00:00"}`:    "to must be a time with its zone",
		`{"service":"api","from":""}`:                                                   "from is required",
		`{"service":"api","from":"2026-12-29T11:59:59Z","to":"2026-12-31T12:00:00Z"}`:   "at most 48 hours",
		`{"service":"api","from":"2026-12-31T12:00:00Z","to":"2026-12-31T11:00:00Z"}`:   "ends before it starts",
		`{"service":"api","from":"2026-12-31T12:00:00Z","to":"2026-12-31T12:00:00.5Z"}`: "",
	} {
		lt.answers(http.StatusOK, "")
		_, failure := lt.owner.call(t, "read_logs", arguments)
		if !strings.Contains(failure, want) || (failure == "") != (want == "") || (len(lt.asked) == 0) != (want != "") {
			t.Errorf("%s: %q after %d calls, want %q", arguments, failure, len(lt.asked), want)
		}
	}
}

func TestReadLogs_GivenGoogleFails_ThenOurWordsAndNotGoogles(t *testing.T) {
	lt := newLogTools(t)
	for status, want := range map[int]string{
		http.StatusForbidden:           "Medi has no access yet",
		http.StatusTooManyRequests:     "can't be read right now",
		http.StatusGatewayTimeout:      "can't be read right now",
		http.StatusInternalServerError: "can't be read right now",
	} {
		lt.answers(status, `,"error":"Google's text"`)
		if _, failure := lt.owner.call(t, "read_logs", askForLogs); !strings.Contains(failure, want) || strings.Contains(failure, "Google") || strings.Contains(failure, fmt.Sprint(status)) {
			t.Errorf("%d: %q", status, failure)
		}
	}
	if log := lt.owner.log.String(); !strings.Contains(log, "answered 429") || strings.Contains(log, "Google's text") {
		t.Errorf("Medi's own log: %s", log)
	}
}

func TestReadLogs_GivenMoreThanFits_ThenTheAnswerSaysSo(t *testing.T) {
	lt := newLogTools(t)
	lt.answers(http.StatusOK, "", slices.Repeat([]string{`{"textPayload":"short"}`}, 201)...)
	got, _ := lt.owner.call(t, "read_logs", askForLogs)
	if len(got["lines"].([]any)) != 200 || got["cut"] != true || !strings.Contains(got["note"].(string), "the newest 200") {
		t.Errorf("201 lines: %d, %v, %v", len(got["lines"].([]any)), got["cut"], got["note"])
	}
	// The call helper fails on an answer over 60,000 characters.
	lt.answers(http.StatusOK, "", slices.Repeat([]string{`{"textPayload":"` + strings.Repeat("long < line ", 150) + `"}`}, 100)...)
	got, _ = lt.owner.call(t, "read_logs", askForLogs)
	if n := len(got["lines"].([]any)); n < 20 || n == 100 || got["cut"] != true || !strings.Contains(got["note"].(string), fmt.Sprintf("the newest %d.", n)) {
		t.Errorf("long lines: %d, %v, %v", n, got["cut"], got["note"])
	}
	lt.answers(http.StatusOK, `,"nextPageToken":"more"`)
	got, _ = lt.owner.call(t, "read_logs", askForLogs)
	if got["incomplete"] != true || got["cut"] != false || !strings.Contains(got["note"].(string), "search is incomplete") {
		t.Errorf("a search that doesn't end: %v", got)
	}
}

// With the emulator the API must not ask Google's metadata server for a real token, which this machine may have.
func TestNewLogReader_GivenTheEmulator_ThenAMadeUpTokenAndNoCallToTheMetadataServer(t *testing.T) {
	var asked []string
	proxy := http.DefaultTransport
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.Host+" "+r.Header.Get("Authorization"))
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = proxy })
	query := prodlogs.Query{Service: "api", From: time.Now()}
	query.To = query.From
	local := &config.Config{Auth: config.AuthConfig{ProjectID: "demo-medi"}, Firestore: config.FirestoreConfig{EmulatorHost: "127.0.0.1:8081"}}
	if _, err := newLogReader(local).Read(t.Context(), query); err != nil || !slices.Equal(asked, []string{"logging.googleapis.com Bearer made-up"}) {
		t.Errorf("with the emulator: %q, %v", asked, err)
	}
	asked = nil
	prod := &config.Config{Auth: config.AuthConfig{ProjectID: "demo-medi"}}
	if _, err := newLogReader(prod).Read(t.Context(), query); err == nil || !slices.Equal(asked, []string{"metadata.google.internal "}) {
		t.Errorf("in prod: %q, %v", asked, err)
	}
}

// roundTrip is an http.RoundTripper made of one function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
