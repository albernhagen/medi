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
	"medi/internal/logtest"
)

// statusFirestore answers batchGet from documents keyed "collection/id", where "DAY" stands for any day, the
// query of every user's areas from areas, the queries of videos and their summaries from videos, and 500 for a collection in down. It notes every request.
type statusFirestore struct {
	mu    sync.Mutex
	docs  map[string]string
	down  string
	areas []string
	// videos holds the entries of videoTranscripts and videoSummaries.
	videos map[string][]string
	asked  []string
}

func (f *statusFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/documents:runQuery") {
		var query struct {
			StructuredQuery struct {
				From []struct{ CollectionID string } `json:"from"`
			} `json:"structuredQuery"`
		}
		_ = json.NewDecoder(r.Body).Decode(&query)
		from, answer := query.StructuredQuery.From[0].CollectionID, f.areas
		if from != "areas" {
			answer = f.videos[from]
		}
		f.asked = append(f.asked, from)
		if f.down == from {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"secret-detail someone@example.com"}}`)
			return
		}
		_, _ = io.WriteString(w, "["+strings.Join(answer, ",")+"]")
		return
	}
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
	app.logger = slog.New(logtest.Handler(logs))
	app.ownerEmail = "owner@example.com"
	app.adminStatus = newAdminStatus(&config.Config{App: config.AppConfig{ForecastDays: 14},
		OpenMeteo: config.OpenMeteoConfig{DailyCap: 8000}, Anthropic: config.AnthropicConfig{DailyCap: 40}}, client, app.officialPlaces, app.logger)
	return app, logs
}

func jobDoc(finished time.Time, worked string) string {
	return `{"finishedAt":{"timestampValue":"` + finished.Format(time.RFC3339) + `"},"worked":{"booleanValue":` + worked + `}}`
}

func countDoc(n string) string { return `{"count":{"integerValue":"` + n + `"}}` }

// areaDoc is one user's custom area as the query answers it.
func areaDoc(user, name, latitude, longitude, feet string) string {
	return `{"document":{"name":"projects/demo-medi/databases/(default)/documents/users/` + user + `/areas/a-` + user + `","fields":{` +
		`"name":{"stringValue":"` + name + `"},"latitude":{"doubleValue":` + latitude + `},"longitude":{"doubleValue":` + longitude + `},` +
		`"elevationFeet":{"doubleValue":` + feet + `},"official":{"booleanValue":false},"createdAt":{"timestampValue":"2026-12-01T00:00:00Z"}}}}`
}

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
	if want := []string{"apiOpenMeteoCalls", "areas", "claudeCalls", "digestOpenMeteoCalls", "jobRuns", "jobRuns", "jobRuns", "videoTranscripts", "welcomeSends"}; !slices.Equal(f.asked, want) {
		t.Errorf("Firestore was asked %v, want one plain read each of %v", f.asked, want)
	}
}

func TestAdminStatus_GivenTwoUsersCustomAreasWithinAMile_ThenOneRowWithNoUserOrExactPoint(t *testing.T) {
	f := &statusFirestore{areas: []string{
		areaDoc("uid-friend", "Secret Bowl", "37.901234", "-107.712345", "11234"),
		areaDoc("uid-other", "Secret Bowl", "37.907654", "-107.708765", "11301"),
		areaDoc("uid-third", "Far away", "39.5", "-106.1", "9000"),
	}}
	app, logs := newStatusTestApp(t, f)
	w := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "")
	body := w.Body.String()
	want := `"candidates":[{"name":"Secret Bowl","latitude":37.9,"longitude":-107.71,"elevationFeet":11300,"users":2}]`
	if w.Code != http.StatusOK || !strings.Contains(body, want) || !strings.Contains(body, `"jobs":[`) {
		t.Fatalf("status %d, body %s, want %s", w.Code, body, want)
	}
	for _, private := range []string{"uid-", "a-uid", "@", "37.901", "37.907", "107.712", "107.708", "11234", "11301"} {
		if strings.Contains(body+logs.String(), private) {
			t.Errorf("%q got out: %s, logs %s", private, body, logs)
		}
	}
}

func TestAdminStatus_GivenNoSharedSpot_ThenAnEmptyList(t *testing.T) {
	app, _ := newStatusTestApp(t, &statusFirestore{})
	if w := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", ""); !strings.Contains(w.Body.String(), `"candidates":[]`) {
		t.Errorf("status %d, body %s", w.Code, w.Body)
	}
}

func TestAdminStatus_GivenTheNewestVideosSummaries_ThenCountsAndRulesWithNoText(t *testing.T) {
	summaryDoc := func(county, text, failures, refusal string) string {
		return `{"document":{"fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"county":{"stringValue":"` + county + `"},"state":{"stringValue":"Colorado"},"country":{"stringValue":"US"},` +
			`"text":{"stringValue":"` + text + `"},"madeAt":{"timestampValue":"2026-12-31T17:10:00Z"},"format":{"integerValue":"4"},` +
			`"failures":{"integerValue":"` + failures + `"},"refusal":{"stringValue":"` + refusal + `"}}}}`
	}
	const rule = "takeaway: an amount that is not in the transcript"
	video := `{"document":{"fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"title":{"stringValue":"Invented title"},"publishedAt":{"timestampValue":"2026-12-31T17:06:00Z"}}}}`
	f := &statusFirestore{videos: map[string][]string{"videoTranscripts": {video}, "videoSummaries": {
		summaryDoc("Ouray County", "Zebra snow.", "0", ""), summaryDoc("Mesa County", "Zebra snow.", "0", ""),
		summaryDoc("Routt County", "", "2", rule), summaryDoc("Park County", "", "1", ""), summaryDoc("Denver County", "", "0", ""),
	}}}
	app, _ := newStatusTestApp(t, f)
	body := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "").Body.String()
	want := `"tomerVideo":{"publishedAt":"2026-12-31T17:06:00Z","written":2,"refused":[{"rule":"` + rule + `","counties":1},{"rule":"the rule was not kept","counties":1}]}`
	if !strings.Contains(body, want) || strings.Contains(body, "Zebra") || strings.Contains(body, "Routt") {
		t.Errorf("body = %s\nwant %s", body, want)
	}
	f.down = "videoSummaries"
	if body := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "").Body.String(); strings.Contains(body, "tomerVideo") || !strings.Contains(body, `"candidates":[]`) {
		t.Errorf("when they can't be read: %s", body)
	}
}

func TestAdminStatus_GivenTheAreasCantBeRead_ThenNoCandidatesAndTheLinesStand(t *testing.T) {
	app, logs := newStatusTestApp(t, &statusFirestore{down: "areas"})
	w := callAs(app, "owner@example.com", http.MethodGet, "/admin/status", "")
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "candidates") || !strings.Contains(body, `"name":"claude","limit":40,"used":0`) {
		t.Errorf("status %d, body %s", w.Code, body)
	}
	if strings.Contains(body+logs.String(), "secret-detail") || strings.Contains(body+logs.String(), "@") {
		t.Errorf("an error's text got out: %s, logs %s", body, logs)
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
