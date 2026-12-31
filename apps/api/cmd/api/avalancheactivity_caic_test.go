package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/caiclog/caiclogtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/config"
	"medi/internal/providers/caic"

	"github.com/gin-gonic/gin"
)

const coloradoQuery = "?latitude=37.8986&longitude=-107.7123&days=30"

type caicApp struct {
	*App
	store *memorylog.Store
	asked *[]string
}

// newCAICApp is the whole router over an avalanche log that collects invented records from a stand-in for
// CAIC's API with the real client. owner is the readers list.
func newCAICApp(t *testing.T, owner string, collect bool) caicApp {
	t.Helper()
	asked := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.RequestURI())
		if r.URL.Path == caic.RobotsPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		body, err := caiclogtest.Answer(activityNow(), page, 100)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	quiet := slog.New(slog.DiscardHandler)
	source, err := caiclog.New(caic.NewClientWithBaseURL(quiet, "medi-test", server.URL), "medi-test", activityNow, quiet)
	if err != nil {
		t.Fatal(err)
	}
	store := memorylog.New()
	app := newMeTestAppWithInvites(t, authtest.Keys{}, authtest.NewInvites(testOwner, "friend@example.com"))
	app.router = gin.New()
	app.caicReaders = config.CAICConfig{OwnerEmail: owner}.Readers()
	if len(app.caicReaders) > 0 {
		app.regionalDiscussionService = shownRegional()
	}
	log := avalanchelog.NewService(store, []avalanchelog.Source{avcanlog.New(avcanlogtest.Samples{Now: activityNow}, activityNow)},
		avalanchelog.Options{Now: activityNow, Logger: quiet, CAIC: source, CollectCAIC: collect,
			Pause: func(context.Context, time.Duration) error { return nil }})
	app.avalancheLog = log
	// A point is taken to be in Canada, so that the public reports are asked for as well.
	app.reportsService = avalanche.NewReportsService(quiet, log, canadaEverywhere{}, activityNow)
	app.registerRoutes()
	return caicApp{app, store, asked}
}

type canadaEverywhere struct{}

func (canadaEverywhere) GetTimezone(float64, float64) (string, error) {
	return "America/Vancouver", nil
}

func (a caicApp) get(path, email string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+authtest.Signed(claims(email, nil)))
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	return w
}

func TestCAICAvalanches_GivenAReader_ThenRecordsLinksCountsAndCredit(t *testing.T) {
	w := newCAICApp(t, testOwner, true).get("/avalanche/activity"+coloradoQuery, testOwner)
	body := activityBody(t, w)
	if body.Total != 3 || body.Summary.Avalanches != 3 || *body.Summary.LargestSize != 3 || body.Summary.PersonTriggered != 1 {
		t.Fatalf("body = %+v", body)
	}
	if r := body.Reports[0]; r.Source != "caic" || r.URL != "https://avalanche.state.co.us/invented/2" || r.Date != "2026-12-25" || r.Incident || !body.Reports[1].Incident {
		t.Errorf("reports = %+v", body.Reports)
	}
	// Stale, because the stand-in's second page is empty: that counts as the end only when it still is a day later.
	if s := body.Sources; len(s) != 2 || s[1].ID != "caic" || s[1].Name != "Colorado Avalanche Information Center" || s[1].URL == "" || s[1].Status != "stale" {
		t.Errorf("sources = %+v", s)
	}
	if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestCAICAvalanches_GivenAnyOtherAccountOrNoReaders_ThenNoSignOfThem(t *testing.T) {
	for name, tc := range map[string]struct{ owner, email string }{
		"another account":        {testOwner, "friend@example.com"},
		"no readers":             {"", "friend@example.com"},
		"no readers, the owner":  {"", testOwner},
		"only a comma, as empty": {",", testOwner},
	} {
		app := newCAICApp(t, tc.owner, true)
		w := app.get("/avalanche/activity"+coloradoQuery, tc.email)
		body := activityBody(t, w)
		if body.Total != 0 || len(body.Reports) != 0 || body.Summary.Avalanches != 0 || body.Summary.LargestSize != nil ||
			len(body.Summary.Rose) != 0 || len(body.Sources) != 1 {
			t.Errorf("%s: %s", name, w.Body)
		}
		for _, path := range []string{"/avalanche/activity" + coloradoQuery, "/avalanche/reports?latitude=37.8986&longitude=-107.7123"} {
			w := app.get(path, tc.email)
			if lower := strings.ToLower(w.Body.String()); w.Code != http.StatusOK || strings.Contains(lower, "caic") || strings.Contains(lower, "colorado") || strings.Contains(lower, "invented") {
				t.Errorf("%s: %s answered %d %s", name, path, w.Code, w.Body)
			}
		}
		if got, _ := app.store.Marks(context.Background(), avalanchelog.Colorado, "2026-12-01", "2026-12-31"); len(got) != 3 {
			t.Errorf("%s: %d records stored, want 3 all the same", name, len(got))
		}
	}
}

// The AI summary and the email read the public reports, so those never hold a CAIC record, not even for a reader.
func TestCAICAvalanches_AreNeverInThePublicReports(t *testing.T) {
	app := newCAICApp(t, testOwner, true)
	if body := activityBody(t, app.get("/avalanche/activity"+coloradoQuery, testOwner)); body.Total != 3 {
		t.Fatalf("body = %+v", body)
	}
	if w := app.get("/avalanche/reports?latitude=37.8986&longitude=-107.7123", testOwner); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "nvented") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestCAICAvalanches_AreCollectedTheSameWithAndWithoutReaders(t *testing.T) {
	var with, without []string
	for owner, asked := range map[string]*[]string{testOwner: &with, "": &without} {
		app := newCAICApp(t, owner, true)
		app.get("/avalanche/activity"+coloradoQuery, "friend@example.com")
		*asked = *app.asked
	}
	if len(with) == 0 || strings.Join(with, " ") != strings.Join(without, " ") {
		t.Errorf("with readers %v, without %v", with, without)
	}
}

func TestCAICAvalanches_GivenCollectingOff_ThenNoRequestToCAIC(t *testing.T) {
	app := newCAICApp(t, testOwner, false)
	body := activityBody(t, app.get("/avalanche/activity"+coloradoQuery, testOwner))
	if len(*app.asked) != 0 || body.Total != 0 || body.Sources[1].Status != "failed" {
		t.Errorf("asked %v, body %+v", *app.asked, body)
	}
}
