package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/config"
	"medi/internal/firestorerest"
)

// statusFirestore answers batchGet from documents keyed "collection/id", where "DAY" stands for any day, and
// 500 for a collection in down. It notes every request.
type statusFirestore struct {
	mu    sync.Mutex
	docs  map[string]string
	down  string
	asked []string
}

func (f *statusFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var body struct{ Documents []string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/documents:batchGet") || len(body.Documents) != 1 {
		f.asked = append(f.asked, r.Method+" "+r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	name := body.Documents[0]
	collection, id, _ := strings.Cut(name[strings.Index(name, "/documents/")+len("/documents/"):], "/")
	f.asked = append(f.asked, collection)
	if _, err := time.Parse(time.DateOnly, id); err == nil {
		id = "DAY"
	}
	fields, ok := f.docs[collection+"/"+id]
	switch {
	case collection == f.down:
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"secret-detail someone@example.com"}}`)
	case !ok:
		_, _ = io.WriteString(w, `[{"missing":"`+name+`"}]`)
	default:
		_, _ = io.WriteString(w, `[{"found":{"name":"`+name+`","fields":`+fields+`}}]`)
	}
}

func newStatusTestApp(t *testing.T, f *statusFirestore) (*App, *bytes.Buffer) {
	t.Helper()
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites("owner@example.com", "friend@example.com"))
	app.logger = slog.New(slog.NewTextHandler(logs, nil))
	app.ownerEmail = "owner@example.com"
	app.adminStatus = newAdminStatus(&config.Config{App: config.AppConfig{ForecastDays: 14},
		OpenMeteo: config.OpenMeteoConfig{DailyCap: 8000}, Anthropic: config.AnthropicConfig{DailyCap: 40}}, client, app.logger)
	return app, logs
}

func jobDoc(finished time.Time, worked string) string {
	return `{"finishedAt":{"timestampValue":"` + finished.Format(time.RFC3339) + `"},"worked":{"booleanValue":` + worked + `}}`
}

func countDoc(n string) string { return `{"count":{"integerValue":"` + n + `"}}` }

func TestAdminStatus_GivenAnyoneButTheOwner_Then403AndNothingIsRead(t *testing.T) {
	f := &statusFirestore{}
	app, _ := newStatusTestApp(t, f)
	w := callAs(app, "friend@example.com", http.MethodGet, "/admin/status", "")
	if w.Code != http.StatusForbidden || errorCodeOf(w) != "not_owner" || len(f.asked) != 0 {
		t.Errorf("status %d, body %s, read %v", w.Code, w.Body, f.asked)
	}
}

func TestAdminStatus_GivenTheOwner_ThenShowsEveryJobAndCapFromReadsAlone(t *testing.T) {
	recent, old := time.Now().UTC().Add(-time.Hour).Truncate(time.Second), time.Now().UTC().Add(-48*time.Hour).Truncate(time.Second)
	f := &statusFirestore{docs: map[string]string{
		"jobRuns/morning_email":    jobDoc(recent, "true"),
		"jobRuns/forecast_check":   jobDoc(old, "false"),
		"apiOpenMeteoCalls/DAY":    countDoc("1234"),
		"digestOpenMeteoCalls/DAY": countDoc("1495"),
		"claudeCalls/DAY":          countDoc("40"),
	}}
	app, _ := newStatusTestApp(t, f)
	w := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "")
	var body AdminStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, body %s, %v", w.Code, w.Body, err)
	}
	jobs, _ := json.Marshal(body.Jobs)
	if want := `[{"job":"morning_email","state":"worked","finishedAt":"` + recent.Format(time.RFC3339) + `","late":false},` +
		`{"job":"forecast_check","state":"failed","finishedAt":"` + old.Format(time.RFC3339) + `","late":true},` +
		`{"job":"tomer_video","state":"no_record","late":false}]`; string(jobs) != want {
		t.Errorf("jobs = %s\nwant   %s", jobs, want)
	}
	// 5 calls left don't fit the 8 one forecast takes, so the email job's cap is reached.
	caps, _ := json.Marshal(body.Caps)
	if want := `[{"name":"open_meteo_site","limit":8000,"used":1234,"reached":false},` +
		`{"name":"open_meteo_email","limit":1500,"used":1495,"reached":true},` +
		`{"name":"claude","limit":40,"used":40,"reached":true},` +
		`{"name":"welcome_emails","limit":20,"used":0,"reached":false}]`; string(caps) != want {
		t.Errorf("caps = %s\nwant   %s", caps, want)
	}
	if body.DayEndsAt.Before(time.Now()) || !body.DayEndsAt.Equal(body.DayEndsAt.Truncate(24*time.Hour)) {
		t.Errorf("day ends at %v, want the next midnight UTC", body.DayEndsAt)
	}
	slices.Sort(f.asked)
	if want := []string{"apiOpenMeteoCalls", "claudeCalls", "digestOpenMeteoCalls", "jobRuns", "jobRuns", "jobRuns", "welcomeSends"}; !slices.Equal(f.asked, want) {
		t.Errorf("Firestore was asked %v, want one plain read each of %v", f.asked, want)
	}
}

func TestAdminStatus_GivenOneReadFails_ThenOnlyThatLineIsUnknownWithNoErrorText(t *testing.T) {
	for down, want := range map[string]string{
		"claudeCalls": `{"name":"claude","limit":40,"reached":false}`,
		"jobRuns":     `{"job":"morning_email","state":"unknown","late":false}`,
	} {
		t.Run(down, func(t *testing.T) {
			f := &statusFirestore{down: down, docs: map[string]string{"apiOpenMeteoCalls/DAY": countDoc("12")}}
			app, logs := newStatusTestApp(t, f)
			w := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "")
			body := w.Body.String()
			if w.Code != http.StatusOK || !strings.Contains(body, want) || !strings.Contains(body, `"used":12`) {
				t.Errorf("status %d, body %s", w.Code, body)
			}
			if strings.Contains(body+logs.String(), "secret-detail") || strings.Contains(body, "firestore") || strings.Contains(body+logs.String(), "@") {
				t.Errorf("an error's text got out: %s, logs %s", body, logs)
			}
		})
	}
}
