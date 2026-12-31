package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/config"
	"medi/internal/summary"
	"medi/internal/types"
)

type stubBundler struct {
	bundle *summary.Bundle
	err    error
	calls  int
}

func (s *stubBundler) Build(types.ForecastPoint) (*summary.Bundle, error) {
	s.calls++
	return s.bundle, s.err
}

type stubSummaryService struct {
	answer summary.Answer
	err    error
	calls  int
	ctxErr error // the context's error when Get ran
}

func (s *stubSummaryService) Get(ctx context.Context, _ *summary.Bundle) (summary.Answer, error) {
	s.calls++
	s.ctxErr = ctx.Err()
	return s.answer, s.err
}

const centerURL = "https://avalanche.state.co.us/forecasts/"

var summaryMadeAt = time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)

func sampleConditions() *summary.Conditions {
	return &summary.Conditions{
		Summary: "Light snow overnight.",
		Ride:    []summary.Suggestion{{Places: []summary.Place{{Aspects: []string{"S"}, Bands: []string{summary.BandBelow}}}, Reason: "Low danger."}},
		Avoid:   []summary.Suggestion{{Title: "Wind Slab", Places: []summary.Place{{Aspects: []string{"N", "NE", "E"}, Bands: []string{summary.BandAbove}}}, Reason: "Size 1."}},
		Watch:   []string{"Wind loading"},
		Gaps:    []string{},
	}
}

func newSummaryTestApp(t *testing.T, svc *stubSummaryService, bundler *stubBundler) (*App, string) {
	t.Helper()
	app, id := newGlanceTestApp(t, &stubLocationService{fp: testPoint()}, &stubTodayService{}, &stubAvalancheService{})
	if svc != nil {
		app.summaryService = svc
		app.summaryBundles = bundler
	}
	return app, id
}

func okBundler() *stubBundler {
	return &stubBundler{bundle: &summary.Bundle{Avalanche: summary.AvalancheSection{URL: centerURL}}}
}

func getSummary(t *testing.T, app *App, id, uid string) (int, AreaSummaryResponse, string) {
	t.Helper()
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/summary", tokenFor(uid), "")
	var body AreaSummaryResponse
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, body, w.Body.String()
}

func TestGetAreaSummary_GivenASummary_ThenItsTextSuggestionsTimeAndForecastLinkWithStatusReady(t *testing.T) {
	for _, status := range []summary.Status{summary.StatusNew, summary.StatusStored} {
		svc := &stubSummaryService{answer: summary.Answer{Status: status, Conditions: sampleConditions(), MadeAt: summaryMadeAt}}
		app, id := newSummaryTestApp(t, svc, okBundler())
		code, body, _ := getSummary(t, app, id, "uid-1")
		if code != http.StatusOK || body.Status != "ready" || body.AreaID != id {
			t.Fatalf("%s: code = %d, body = %+v", status, code, body)
		}
		if body.Summary != "Light snow overnight." || body.Suggestions == nil || len(body.Suggestions.Ride) != 1 ||
			body.Suggestions.Ride[0].Where != "S, below treeline" ||
			body.Suggestions.Avoid[0].Where != "N to E, above treeline" || body.Suggestions.Avoid[0].Title != "Wind Slab" ||
			len(body.Suggestions.Avoid[0].Places[0].Aspects) != 3 || len(body.Watch) != 1 {
			t.Errorf("%s: body = %+v", status, body)
		}
		if body.CreatedAt == nil || !body.CreatedAt.Equal(summaryMadeAt) || body.ForecastURL != centerURL {
			t.Errorf("%s: createdAt = %v, forecastUrl = %q", status, body.CreatedAt, body.ForecastURL)
		}
	}
}

func TestGetAreaSummary_GivenTheCallerLeft_ThenTheSummaryIsStillFinished(t *testing.T) {
	svc := &stubSummaryService{answer: summary.Answer{Status: summary.StatusNew, Conditions: sampleConditions(), MadeAt: summaryMadeAt}}
	app, id := newSummaryTestApp(t, svc, okBundler())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/areas/"+id+"/summary", nil)
	req.Header.Set("Authorization", tokenFor("uid-1"))
	app.router.ServeHTTP(httptest.NewRecorder(), req)
	if svc.calls != 1 || svc.ctxErr != nil {
		t.Fatalf("calls = %d, context error = %v; want one call with a live context", svc.calls, svc.ctxErr)
	}
}

func TestGetAreaSummary_GivenAnotherUsersOrAMissingArea_Then404NotFoundWithoutBuildingAnything(t *testing.T) {
	svc := &stubSummaryService{answer: summary.Answer{Status: summary.StatusNew, Conditions: sampleConditions()}}
	bundler := okBundler()
	app, id := newSummaryTestApp(t, svc, bundler)
	for _, tc := range []struct{ id, uid string }{{id, "uid-2"}, {"AAAAAAAAAAAAAAAAAAAA", "uid-1"}} {
		code, _, raw := getSummary(t, app, tc.id, tc.uid)
		if code != http.StatusNotFound {
			t.Errorf("%s as %s: status = %d, want 404", tc.id, tc.uid, code)
		}
		var e ErrorResponse
		if err := json.Unmarshal([]byte(raw), &e); err != nil || e.Code != "not_found" {
			t.Errorf("body = %s, want code not_found", raw)
		}
	}
	if svc.calls != 0 || bundler.calls != 0 {
		t.Errorf("summary service called %d times, bundler %d", svc.calls, bundler.calls)
	}
}

func TestGetAreaSummary_GivenTheDailyCapIsReached_ThenLimitReachedWithTheLastSummaryOnlyWhenOneIsCurrent(t *testing.T) {
	limit := fmt.Errorf("claude: %w", summary.ErrLimitReached)
	t.Run("a current last summary", func(t *testing.T) {
		svc := &stubSummaryService{answer: summary.Answer{Status: summary.StatusLast, Conditions: sampleConditions(), MadeAt: summaryMadeAt, Cause: limit}}
		app, id := newSummaryTestApp(t, svc, okBundler())
		_, body, _ := getSummary(t, app, id, "uid-1")
		if body.Status != "limit_reached" || body.Summary == "" || body.CreatedAt == nil {
			t.Errorf("body = %+v", body)
		}
	})
	for name, answer := range map[string]summary.Answer{
		"no stored summary":      {Status: summary.StatusNone, Cause: limit},
		"an out of date summary": {Status: summary.StatusOutOfDate, Cause: limit},
	} {
		t.Run(name, func(t *testing.T) {
			app, id := newSummaryTestApp(t, &stubSummaryService{answer: answer}, okBundler())
			code, body, raw := getSummary(t, app, id, "uid-1")
			if code != http.StatusOK || body.Status != "limit_reached" || body.Summary != "" || body.Suggestions != nil || body.CreatedAt != nil {
				t.Errorf("code = %d, body = %s", code, raw)
			}
			if body.ForecastURL != centerURL {
				t.Errorf("forecastUrl = %q", body.ForecastURL)
			}
		})
	}
}

// logRecorder counts the error lines a handler logs.
type logRecorder struct {
	errors int
}

func (l *logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (l *logRecorder) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *logRecorder) WithGroup(string) slog.Handler { return l }

func (l *logRecorder) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		l.errors++
	}
	return nil
}

func TestGetAreaSummary_GivenTheSummaryServiceFails_ThenUnavailableAndTheErrorIsLogged(t *testing.T) {
	for name, svc := range map[string]*stubSummaryService{
		"the service errors":     {err: errors.New("firestore down")},
		"the model call failed":  {answer: summary.Answer{Status: summary.StatusNone, Cause: summary.ErrUnavailable}},
		"the forecast is gone":   {answer: summary.Answer{Status: summary.StatusOutOfDate, Cause: summary.ErrUnavailable}},
		"a failed last fallback": {answer: summary.Answer{Status: summary.StatusLast, Conditions: sampleConditions(), MadeAt: summaryMadeAt, Cause: summary.ErrUnavailable}},
	} {
		t.Run(name, func(t *testing.T) {
			app, id := newSummaryTestApp(t, svc, okBundler())
			rec := &logRecorder{}
			app.logger = slog.New(rec)
			code, body, _ := getSummary(t, app, id, "uid-1")
			if code != http.StatusOK || body.Status != "unavailable" {
				t.Errorf("code = %d, status = %q", code, body.Status)
			}
			if rec.errors == 0 {
				t.Error("no error was logged")
			}
		})
	}
}

func TestGetAreaSummary_GivenAStoreRefusedAWrite_ThenTheNewSummaryIsStillReturnedAndTheFailureIsLogged(t *testing.T) {
	for _, cause := range []error{summary.ErrNotStored, summary.ErrDatedNotStored} {
		t.Run(cause.Error(), func(t *testing.T) {
			svc := &stubSummaryService{
				answer: summary.Answer{Status: summary.StatusNew, Conditions: sampleConditions(), MadeAt: summaryMadeAt},
				err:    fmt.Errorf("%w: firestore answered 503", cause),
			}
			app, id := newSummaryTestApp(t, svc, okBundler())
			rec := &logRecorder{}
			app.logger = slog.New(rec)
			code, body, _ := getSummary(t, app, id, "uid-1")
			if code != http.StatusOK || body.Status != "ready" || body.Summary == "" {
				t.Errorf("code = %d, body = %+v; want the new summary", code, body)
			}
			if rec.errors != 1 {
				t.Errorf("logged %d errors, want 1", rec.errors)
			}
		})
	}
}

func TestGetAreaSummary_GivenTheSourcesCantBeGathered_ThenUnavailable(t *testing.T) {
	svc := &stubSummaryService{}
	app, id := newSummaryTestApp(t, svc, &stubBundler{err: errors.New("bad point")})
	_, body, _ := getSummary(t, app, id, "uid-1")
	if body.Status != "unavailable" || svc.calls != 0 {
		t.Errorf("status = %q, calls = %d", body.Status, svc.calls)
	}
}

func TestGetAreaSummary_GivenNoClaudeKey_ThenNotConfigured(t *testing.T) {
	app, id := newSummaryTestApp(t, nil, nil)
	code, body, _ := getSummary(t, app, id, "uid-1")
	if code != http.StatusOK || body.Status != "not_configured" {
		t.Errorf("code = %d, status = %q", code, body.Status)
	}
	// Another user's area is still 404, key or no key.
	if code, _, _ := getSummary(t, app, id, "uid-2"); code != http.StatusNotFound {
		t.Errorf("another user's area: status = %d, want 404", code)
	}
}

func TestGetAreaSummary_GivenNoToken_Then401(t *testing.T) {
	app, id := newSummaryTestApp(t, &stubSummaryService{}, okBundler())
	w := areasRequest(app, http.MethodGet, "/areas/"+id+"/summary", "", "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", w.Code)
	}
}

func TestNewSummaryClient_GivenAConfiguredCap_ThenTheClientHasIt(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	counter := &countingCounter{}
	cfg := &config.Config{Anthropic: config.AnthropicConfig{APIKey: "key", Model: "claude-haiku-5-5", DailyCap: 12}}
	client := newSummaryClient(cfg, logger, counter)
	if client.DailyCap() != 12 {
		t.Errorf("DailyCap = %d, want 12", client.DailyCap())
	}
	if !client.Configured() {
		t.Error("a key and a counter should make the client configured")
	}
	cfg.Anthropic.APIKey = ""
	if newSummaryClient(cfg, logger, counter).Configured() {
		t.Error("without a key the client should not be configured")
	}
}

type countingCounter struct{}

func (countingCounter) Take(context.Context, string, int) (int, error) { return 1, nil }
