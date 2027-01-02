package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/invites"
	"medi/internal/providers/avcan"
)

func activityNow() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }

// newTestAvalancheLog is the real avalanche log, in memory, after one collection from a stand-in for Avalanche
// Canada. It never heard of CAIC.
func newTestAvalancheLog(t *testing.T, client avcanlog.Client, logger *slog.Logger) *avalanchelog.Service {
	t.Helper()
	store := memorylog.New()
	collectCanada(t, store, client, logger)
	return avalanchelog.NewService(store, []avalanchelog.Publisher{avcanlog.Publisher()}, avalanchelog.Options{Now: activityNow, Logger: logger})
}

func collectCanada(t *testing.T, store avalanchelog.Store, client avcanlog.Client, logger *slog.Logger) {
	t.Helper()
	avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{Now: activityNow, Logger: logger,
		Sources: []avalanchelog.Source{avcanlog.New(client, activityNow)}}).CollectNow(t.Context())
}

type stubAvalancheLog struct {
	found avalanchelog.Found
	err   error
}

func (s stubAvalancheLog) Map(context.Context, avalanchelog.MapQuery, avalanchelog.Access) (avalanchelog.MapAnswer, error) {
	return avalanchelog.MapAnswer{}, s.err
}

func (s stubAvalancheLog) Near(context.Context, float64, float64, int, avalanchelog.Access) (avalanchelog.Found, error) {
	return s.found, s.err
}

func (s stubAvalancheLog) NearWithin(_ context.Context, _, _ float64, _ int, _ avalanchelog.Access, keep func(avalanchelog.Nearby) bool) (avalanchelog.Found, error) {
	found := s.found
	found.Reports = slices.DeleteFunc(slices.Clone(found.Reports), func(r avalanchelog.Nearby) bool { return !keep(r) })
	return found, s.err
}

// getActivity asks the whole router, signed in as someone who doesn't read CAIC.
func getActivity(t *testing.T, log AvalancheLog, query string) *httptest.ResponseRecorder {
	t.Helper()
	app, _ := newInvitesTestApp(t, "owner@example.com", &memoryInvites{})
	app.avalancheLog = log
	return callAs(app, "friend@example.com", http.MethodGet, "/avalanche/activity"+query, "")
}

func activityBody(t *testing.T, w *httptest.ResponseRecorder) AvalancheActivityResponse {
	t.Helper()
	var body AvalancheActivityResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
		t.Fatalf("status = %d, %v: %s", w.Code, err, w.Body)
	}
	return body
}

func TestHandleGetAvalancheActivity_GivenTheSamples_ThenReportsSummaryAndCredit(t *testing.T) {
	log := newTestAvalancheLog(t, avcanlogtest.Samples{Now: activityNow}, slog.New(slog.DiscardHandler))
	week := activityBody(t, getActivity(t, log, "?latitude=51.3014&longitude=-117.52&days=7"))
	if week.Total != 2 || len(week.Reports) != 2 || week.RadiusKm != 50 || week.Days != 7 {
		t.Fatalf("week = %+v", week)
	}
	// Reports stored with Avalanche Canada's own codes get Medi's signs too.
	first := week.Reports[0]
	if !slices.Equal(first.Instability, []ActivitySignResponse{{Sign: "cracking"}, {Sign: "collapsing"}}) || len(week.Reports[1].Instability) != 0 ||
		week.Summary.Reports != 2 || week.Summary.ReportsWithCracking != 1 || week.Summary.ReportsWithCollapsing != 1 {
		t.Errorf("signs = %+v, summary %+v", first.Instability, week.Summary)
	}
	if first.Source != "avcan" || first.URL != "https://avalanche.ca/min" || first.Date != "2026-12-25" || *first.Caught != 1 || first.Killed != nil {
		t.Errorf("report = %+v", first)
	}
	if a := first.Avalanches[0]; *a.Size != 2.5 || a.RelativeSize != nil || a.Trigger != "person" || a.Type != "slab" || a.Problem != "stormSlab" ||
		strings.Join(a.Aspects, " ") != "N NE" || strings.Join(a.Elevations, " ") != "aboveTreeline" {
		t.Errorf("avalanche = %+v", a)
	}
	if s := week.Summary; s.Avalanches != 2 || *s.LargestSize != 2.5 || s.PersonTriggered != 1 || len(s.Rose) != 3 ||
		s.Rose[2] != (ActivityRoseResponse{Aspect: "E", Elevation: "nearTreeline", Count: 1}) {
		t.Errorf("summary = %+v", s)
	}
	if len(week.Sources) != 1 || week.Sources[0].Status != "ok" || !week.Sources[0].CollectedAt.Equal(activityNow()) || week.Sources[0].Name == "" {
		t.Errorf("sources = %+v", week.Sources)
	}

	month := activityBody(t, getActivity(t, log, "?latitude=51.3014&longitude=-117.52&days=30"))
	if month.Total != 4 || month.Summary.Avalanches != 3 || *month.Summary.LargestSize != 3 {
		t.Errorf("month = %+v", month)
	}
}

func TestHandleGetAvalancheActivity_GivenManyReports_ThenAtMost200AndCountsOfAll(t *testing.T) {
	found := avalanchelog.Found{Credits: []avalanchelog.Credit{{Info: avalanchelog.Info{ID: "avcan"}, Status: avalanchelog.StatusFailed}}}
	for i := range 230 {
		found.Reports = append(found.Reports, avalanchelog.Nearby{Report: avalanchelog.Report{SourceID: fmt.Sprint(i),
			Avalanches: []avalanchelog.Avalanche{{Trigger: avalanchelog.TriggerNatural}}}})
	}
	w := getActivity(t, stubAvalancheLog{found: found}, "?latitude=51.3&longitude=-117.52&days=30")
	body := activityBody(t, w)
	if len(body.Reports) != 200 || body.Total != 230 || body.Summary.Avalanches != 230 || body.Summary.LargestSize != nil {
		t.Errorf("%d reports, total %d, summary %+v", len(body.Reports), body.Total, body.Summary)
	}
	if body.Sources[0].Status != "failed" || body.Sources[0].CollectedAt != nil || !strings.Contains(w.Body.String(), `"aspects":[]`) {
		t.Errorf("sources = %+v", body.Sources)
	}
}

func TestHandleGetAvalancheActivity_NeverAnswersOrLogsThePoster(t *testing.T) {
	var logs bytes.Buffer
	log := newTestAvalancheLog(t, fakeSubmissions{}, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	w := getActivity(t, log, "?latitude=51.3&longitude=-117.52&days=7")
	if body := activityBody(t, w); body.Total != 1 {
		t.Fatalf("body = %+v", body)
	}
	for _, leak := range []string{"secret_name", "secret-user-id", "username", "userID", "images", "p.jpg"} {
		if strings.Contains(w.Body.String(), leak) || strings.Contains(logs.String(), leak) {
			t.Errorf("the answer or the logs hold %q", leak)
		}
	}
}

func TestHandleGetAvalancheActivity_MapsErrors(t *testing.T) {
	for _, tc := range []struct {
		query string
		err   error
		want  int
	}{
		{"?latitude=51.3&longitude=-117.5", nil, http.StatusBadRequest},
		{"?latitude=51.3&longitude=-117.5&days=14", nil, http.StatusBadRequest},
		{"?latitude=91&longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?latitude=NaN&longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?longitude=-117.5&days=7", nil, http.StatusBadRequest},
		{"?latitude=51.3&longitude=-117.5&days=7", errors.New("firestore answered 503"), http.StatusServiceUnavailable},
	} {
		w := getActivity(t, stubAvalancheLog{err: tc.err}, tc.query)
		if w.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.query, w.Code, tc.want)
		}
		if tc.err != nil && (!strings.Contains(w.Body.String(), `"store_unavailable"`) || strings.Contains(w.Body.String(), "firestore")) {
			t.Errorf("body = %s", w.Body)
		}
	}
}

// colorado is near the made-up CAIC avalanches, 7 days back.
const colorado = "?latitude=39.8&longitude=-105.78&days=7"

// noCanada is Avalanche Canada with no report.
type noCanada struct{}

func (noCanada) GetSubmissions(_, _ string) (avcan.SubmissionList, error) {
	return avcan.SubmissionList{}, nil
}

// newCAICTestApp serves the made-up CAIC avalanches and field reports from the real log, seeded as if just collected, so
// nothing is asked of a feed. setting is MEDI_CAIC_OWNEREMAIL's emails.
func newCAICTestApp(t *testing.T, people *memoryInvites, setting ...string) (*App, *bytes.Buffer) {
	t.Helper()
	source := caiclog.New(caicfeedtest.New(t).Client(), caicfeedtest.UserAgent, activityNow)
	page, err := source.Page(t.Context(), 1)
	reports, reportsErr := source.FieldReports(t.Context(), 1)
	if err != nil || reportsErr != nil || len(page.Reports) != 2 || len(reports.Reports) != 3 {
		t.Fatalf("%d made-up avalanches, %v; %d field reports, %v", len(page.Reports), err, len(reports.Reports), reportsErr)
	}
	store := memorylog.New()
	_ = store.Save(t.Context(), append(page.Reports, reports.Reports...))
	for _, list := range []string{"caic", "caic_reports"} {
		_ = store.UpdateState(t.Context(), list, func(avalanchelog.State) (avalanchelog.State, bool) {
			return avalanchelog.State{CollectedAt: activityNow(), BackfillPage: 1, BackfilledTo: "2020-01-01"}, true
		})
	}
	app, logs := newInvitesTestApp(t, "owner@example.com", people)
	app.invitesService = invites.NewService(invites.Options{Store: people, CAICReaders: setting, Logger: app.logger})
	collectCanada(t, store, noCanada{}, app.logger)
	app.avalancheLog = newAvalancheLog(app.logger, store, activityNow)
	return app, logs
}

// private are the made-up values of the fields no answer, log or record may hold.
var private = []string{"Invented Observer", "Observer", "Invented Guides", "Invented Route", "staff comment", "photo"}

func TestHandleGetAvalancheActivity_GivenACAICReader_ThenItsRecordsWithTheLinkAndTheCredit(t *testing.T) {
	people := &memoryInvites{emails: []string{"owner@example.com", "friend@example.com"}, caic: map[string]bool{"friend@example.com": true}}
	app, logs := newCAICTestApp(t, people, "owner@example.com")
	for name, email := range map[string]string{"named by the setting": "owner@example.com", "chosen on the Admin page": "friend@example.com"} {
		w := callAs(app, email, http.MethodGet, "/avalanche/activity"+colorado, "")
		body := activityBody(t, w)
		if body.Total != 4 || body.Summary.Avalanches != 2 || body.Summary.Reports != 3 || body.Summary.ReportsWithCracking != 1 || body.Summary.ReportsWithCollapsing != 1 || body.Summary.PersonTriggered != 1 || *body.Summary.LargestSize != 2 {
			t.Fatalf("%s: %s", name, w.Body)
		}
		first := body.Reports[0]
		if first.Source != "caic" || first.URL != "https://avalanche.state.co.us/invented/skier" || first.Date != "2026-12-25" || !first.Incident ||
			// The avalanche is in its field report, and not listed apart.
			first.Text != "Made up: one of us set off a slab.\n\nMade up: <b>12 inches</b> deep & 40 feet wide.\nNobody was hurt." || len(first.Avalanches) != 1 || body.Reports[1].Incident {
			t.Errorf("%s: reports = %+v", name, body.Reports)
		}
		// The avalanche without a field report stays an entry; summary.reports above leaves it out.
		if bare := body.Reports[2]; bare.ID != "9000001" || bare.Text != "" || len(bare.Instability) != 0 || len(bare.Avalanches) != 1 {
			t.Errorf("%s: the avalanche without a field report = %+v", name, bare)
		}
		cracking := body.Reports[1]
		if cracking.Source != "caic" || cracking.URL != "https://avalanche.state.co.us/invented/cracking" || cracking.Date != "2026-12-24" || cracking.DistanceMiles == 0 ||
			cracking.Region != "Front Range" || cracking.Title != "Invented Basin" || cracking.SawAvalanche || cracking.ApproximateLocation || len(cracking.Avalanches) != 0 ||
			cracking.WeakLayers != "Made up: facets > 2 mm near the ground" ||
			cracking.Text != "Made up: cracks shot out & the snow settled.\n\nWe turned round at treeline.\n\nMade up: 30 inches deep." ||
			!slices.Equal(cracking.Instability, []ActivitySignResponse{{"cracking", "Moderate"}, {"collapsing", "Rumbling"}}) {
			t.Errorf("%s: the report without an avalanche = %+v", name, cracking)
		}
		if quiet := body.Reports[3]; !quiet.ApproximateLocation || !slices.Equal(quiet.Instability, []ActivitySignResponse{{Sign: "none"}}) {
			t.Errorf("%s: the quiet report = %+v", name, quiet)
		}
		credit := body.Sources[len(body.Sources)-1]
		if credit.ID != "caic" || credit.Name != "Colorado Avalanche Information Center" || credit.URL != "https://avalanche.state.co.us/" || credit.Status != "ok" {
			t.Errorf("%s: credit = %+v", name, credit)
		}
		if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Errorf("Cache-Control = %q", got)
		}
		for _, leak := range private {
			if strings.Contains(w.Body.String(), leak) {
				t.Errorf("%s: the answer holds %q", name, leak)
			}
		}
	}
	if strings.Contains(logs.String(), "Made up") || strings.Contains(logs.String(), "@") {
		t.Errorf("logs = %s", logs)
	}
}

func TestHandleGetAvalancheActivity_GivenAnyOtherAccount_ThenNothingShowsThatCAICHasRecords(t *testing.T) {
	invited := []string{"owner@example.com", "friend@example.com"}
	for name, tc := range map[string]struct {
		people  *memoryInvites
		setting []string
		email   string
	}{
		"not a reader":                          {&memoryInvites{emails: invited}, []string{"owner@example.com"}, "friend@example.com"},
		"no reader at all, the owner":           {&memoryInvites{emails: invited}, nil, "owner@example.com"},
		"no reader at all, a friend":            {&memoryInvites{emails: invited}, nil, "friend@example.com"},
		"chosen, but the choices can't be read": {&memoryInvites{emails: invited, caic: map[string]bool{"friend@example.com": true}, err: errors.New("down")}, nil, "friend@example.com"},
	} {
		app, _ := newCAICTestApp(t, tc.people, tc.setting...)
		got := callAs(app, tc.email, http.MethodGet, "/avalanche/activity"+colorado, "")
		if body := activityBody(t, got); body.Total != 0 || len(body.Sources) != 1 || body.Sources[0].ID != "avcan" {
			t.Errorf("%s: %s", name, got.Body)
		}
		// The same answer, byte for byte, as from a log that never heard of CAIC.
		app.avalancheLog = newTestAvalancheLog(t, noCanada{}, app.logger)
		if want := callAs(app, tc.email, http.MethodGet, "/avalanche/activity"+colorado, ""); got.Body.String() != want.Body.String() {
			t.Errorf("%s: got %s, want %s", name, got.Body, want.Body)
		}
		if header := got.Header().Get("Cache-Control"); header != "private, no-store" {
			t.Errorf("%s: Cache-Control = %q", name, header)
		}
	}
}

// Even a point in Colorado that passed as Canadian gets no CAIC record from the other route over the store,
// also for a reader.
func TestHandleGetAvalancheReports_NeverHoldsACAICRecord(t *testing.T) {
	app, logs := newCAICTestApp(t, &memoryInvites{}, "owner@example.com")
	app.reportsService = avalanche.NewReportsService(app.logger, app.avalancheLog, vancouver{}, activityNow)
	w := callAs(app, "owner@example.com", http.MethodGet, "/avalanche/reports?latitude=39.8&longitude=-105.78", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"total":0`) || strings.Contains(w.Body.String(), "invented") {
		t.Errorf("status %d, body %s, logs %s", w.Code, w.Body, logs)
	}
}

// readOnlyStore fails the test when a read changes anything: no collection can start without writing that down.
type readOnlyStore struct {
	*memorylog.Store
	t *testing.T
}

func (s readOnlyStore) UpdateState(_ context.Context, source string, _ func(avalanchelog.State) (avalanchelog.State, bool)) error {
	s.t.Errorf("a read changed the state of %s", source)
	return nil
}

func (s readOnlyStore) Save(context.Context, []avalanchelog.Report) error {
	s.t.Error("a read saved reports")
	return nil
}

// The routes, Claude's tool and the list the email and the AI summary use, over a store nobody has filled for
// two days, answer at once from what it has.
func TestReportedAvalanches_GivenAnOldStore_ThenEveryReadAnswersFromItAndCollectsNothing(t *testing.T) {
	app, _ := newInvitesTestApp(t, "owner@example.com", &memoryInvites{})
	app.invitesService = invites.NewService(invites.Options{Store: &memoryInvites{}, CAICReaders: []string{"owner@example.com"}, Logger: app.logger})
	store := memorylog.New()
	collectCanada(t, store, avcanlogtest.Samples{Now: activityNow}, app.logger)
	later := func() time.Time { return activityNow().Add(48 * time.Hour) }
	app.avalancheLog = newAvalancheLog(app.logger, readOnlyStore{store, t}, later)

	activity := activityBody(t, callAs(app, "owner@example.com", http.MethodGet, "/avalanche/activity?latitude=51.3014&longitude=-117.52&days=7", ""))
	if activity.Total == 0 || activity.Sources[0].Status != "stale" || !activity.Sources[0].CollectedAt.Equal(activityNow()) {
		t.Errorf("activity = %+v", activity)
	}
	if none := activityBody(t, callAs(app, "owner@example.com", http.MethodGet, "/avalanche/activity"+colorado, "")); len(none.Sources) != 2 || none.Sources[1].Status != "failed" {
		t.Errorf("in Colorado, where CAIC was never read: %+v", none.Sources)
	}
	if answer := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap, "")); len(answer.Avalanches) == 0 || len(answer.Sources) != 2 {
		t.Errorf("the map = %+v", answer)
	}
	tools := newAvalancheTools(t, "friend@example.com")
	tools.app.avalancheLog = app.avalancheLog
	answer, failure := tools.call(t, "list_nearby_avalanches", `{"latitude": 51.3014, "longitude": -117.52}`)
	if sources := fmt.Sprint(answer["sources"]); answer["total"] == 0.0 || !strings.Contains(sources, "collectedAt:2026-12-26T12:00:00Z") || !strings.Contains(sources, "status:stale") {
		t.Errorf("Claude's answer = %v %s", answer, failure)
	}
	// It can't say that it is old, so it fails.
	if _, err := avalanche.NewReportsService(app.logger, app.avalancheLog, vancouver{}, later).GetPublicReports(51.3014, -117.52); !errors.Is(err, avalanche.ErrSourceFailed) {
		t.Errorf("the public reports: %v", err)
	}
}

// The whole way with the real client: the collection knows no reader, and only a reader sees what it stored.
func TestAvalancheActivity_GivenNoReaders_ThenCAICIsCollectedTheSameAndServedToNobody(t *testing.T) {
	requests := map[bool][]string{}
	for _, withReader := range []bool{true, false} {
		feed, store := caicfeedtest.New(t), memorylog.New()
		app, _ := newInvitesTestApp(t, "owner@example.com", &memoryInvites{})
		if withReader {
			app.invitesService = invites.NewService(invites.Options{Store: &memoryInvites{}, CAICReaders: []string{"owner@example.com"}, Logger: app.logger})
		}
		var logs bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{Now: activityNow, Logger: logger,
			Paged: caiclog.New(feed.Client(), caicfeedtest.UserAgent, activityNow), Sleep: func(context.Context, time.Duration) error { return nil }}).CollectNow(t.Context())
		app.avalancheLog = avalanchelog.NewService(store, []avalanchelog.Publisher{caiclog.Publisher()}, avalanchelog.Options{Now: activityNow, Logger: logger})
		if body := activityBody(t, callAs(app, "friend@example.com", http.MethodGet, "/avalanche/activity"+colorado, "")); body.Total != 0 || len(body.Sources) != 0 {
			t.Errorf("a non-reader got %+v", body)
		}
		if marks, _ := store.MarksOf(t.Context(), avalanchelog.CAIC, []string{"invented-skier", "9000001", "invented-ahead", "invented-nowhere", "invented-unapproved",
			"report-invented-report-skier", "report-invented-report-cracking", "report-9100001", "report-invented-report-ahead",
			"report-invented-report-nowhere", "report-invented-report-unapproved"}); len(marks) != 5 {
			t.Errorf("stored %+v, want the two usable avalanches and the three usable field reports", marks)
		}
		stored, err := store.Near(t.Context(), avalanchelog.Box{MinLatitude: 39, MaxLatitude: 40, MinLongitude: -106, MaxLongitude: -105}, "2026-12-01", "2026-12-31", avalanchelog.Access{CAIC: true})
		if err != nil || len(stored) != 5 {
			t.Errorf("%d stored, %v", len(stored), err)
		}
		for _, leak := range private {
			if strings.Contains(fmt.Sprintf("%+v", stored), leak) || strings.Contains(logs.String(), leak) {
				t.Errorf("the records or the logs hold %q", leak)
			}
		}
		if strings.Contains(logs.String(), "Made up") {
			t.Error("the logs hold an observer's words")
		}
		body := activityBody(t, callAs(app, "owner@example.com", http.MethodGet, "/avalanche/activity"+colorado, ""))
		if want := map[bool]int{true: 4}[withReader]; body.Total != want {
			t.Errorf("reader %v: the owner got %d reports, want %d", withReader, body.Total, want)
		}
		requests[withReader] = feed.Requests()
	}
	if len(requests[true]) < 2 || strings.Join(requests[true], " ") != strings.Join(requests[false], " ") {
		t.Errorf("requests with a reader %q and without %q", requests[true], requests[false])
	}
}
