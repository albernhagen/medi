package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/invites"

	"github.com/gin-gonic/gin"
)

const testOwner = "owner@example.com"

type stubRegionalService struct {
	discussion *avalanche.RegionalDiscussion
	err        error
	calls      int
}

func (s *stubRegionalService) GetRegionalDiscussion(_, _ float64) (*avalanche.RegionalDiscussion, error) {
	s.calls++
	return s.discussion, s.err
}

func caicForecast() *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Id: "CAIC", Name: "Colorado Avalanche Information Center"}}
}

func newDiscussionTestApp(owner string, forecasts avalanche.Service, regional *stubRegionalService, logs *bytes.Buffer) *App {
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(logs, nil))
	readers := config.CAICConfig{OwnerEmail: owner}.Readers()
	return &App{router: gin.New(), logger: logger, avalancheService: forecasts, regionalDiscussionService: regional,
		invitesService: invites.NewService(invites.Options{Store: &memoryInvites{}, CAICReaders: readers, Logger: logger})}
}

// getCAICDiscussion calls the route as the signed-in email, as requireSignIn would leave it.
func getCAICDiscussion(app *App, email string) *httptest.ResponseRecorder {
	app.router.GET("/avalanche/discussion", func(c *gin.Context) {
		c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), auth.User{UID: "u", Email: email}))
	}, app.handleGetAvalancheDiscussion)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/discussion?latitude=39.5&longitude=-106", nil))
	return w
}

func decodeDiscussion(t *testing.T, w *httptest.ResponseRecorder) AvalancheDiscussionResponse {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	var body AvalancheDiscussionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Source.URL != "https://avalanche.state.co.us/" {
		t.Errorf("source = %+v, want CAIC's link", body.Source)
	}
	return body
}

func shownRegional() *stubRegionalService {
	return &stubRegionalService{discussion: &avalanche.RegionalDiscussion{
		Title: "Central Mountains", IssuedAt: time.Date(2026, 12, 25, 23, 30, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 12, 26, 23, 30, 0, 0, time.UTC), Content: "<p>Invented text.</p>",
	}}
}

func TestDiscussion_GivenTheOwner_ThenTheFullText(t *testing.T) {
	var logs bytes.Buffer
	regional := shownRegional()
	// The email is compared normalised.
	w := getCAICDiscussion(newDiscussionTestApp(testOwner, &stubAvalancheService{forecast: caicForecast()}, regional, &logs), " Owner@Example.com ")
	body := decodeDiscussion(t, w)
	if body.Status != "shown" || body.Discussion == nil || body.Discussion.Content != "<p>Invented text.</p>" ||
		body.Discussion.Title != "Central Mountains" || body.Discussion.IssuedAt.IsZero() {
		t.Fatalf("body = %s", w.Body)
	}
	if got := w.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("Cache-Control = %q", got)
	}
	if strings.Contains(strings.ToLower(logs.String()), "owner@example.com") {
		t.Error("logs hold the owner's email")
	}
}

func TestDiscussion_GivenTwoNamedAccounts_ThenBothGetTheTextAndNobodyElse(t *testing.T) {
	var logs bytes.Buffer
	for email, want := range map[string]string{testOwner: "shown", "Friend@example.com": "shown", "other@example.com": "link_only", "": "link_only"} {
		app := newDiscussionTestApp(testOwner+", friend@example.com", &stubAvalancheService{forecast: caicForecast()}, shownRegional(), &logs)
		if body := decodeDiscussion(t, getCAICDiscussion(app, email)); body.Status != want {
			t.Errorf("email %q: status = %q, want %q", email, body.Status, want)
		}
	}
}

func TestDiscussion_GivenAnotherAccount_ThenTheLinkOnlyAndNoRequestToCAIC(t *testing.T) {
	var logs bytes.Buffer
	regional := shownRegional()
	forecasts := &stubAvalancheService{forecast: caicForecast()}
	w := getCAICDiscussion(newDiscussionTestApp(testOwner, forecasts, regional, &logs), "friend@example.com")
	body := decodeDiscussion(t, w)
	if body.Status != "link_only" || body.Discussion != nil || strings.Contains(w.Body.String(), "Invented") {
		t.Fatalf("body = %s", w.Body)
	}
	if regional.calls != 0 {
		t.Errorf("CAIC was asked %d times for another account", regional.calls)
	}
}

func TestDiscussion_GivenNoOwnerSetting_ThenNobodyGetsTheTextAndCAICIsNeverAsked(t *testing.T) {
	var logs bytes.Buffer
	regional := shownRegional()
	for _, email := range []string{"", testOwner} {
		w := getCAICDiscussion(newDiscussionTestApp("", &stubAvalancheService{forecast: caicForecast()}, regional, &logs), email)
		if body := decodeDiscussion(t, w); body.Status != "link_only" || body.Discussion != nil {
			t.Fatalf("email %q: body = %s", email, w.Body)
		}
	}
	if regional.calls != 0 {
		t.Errorf("CAIC was asked %d times", regional.calls)
	}
}

func TestDiscussion_GivenTheOwnerAtAPointOutsideCAIC_Then404AndNoRequest(t *testing.T) {
	var logs bytes.Buffer
	regional := shownRegional()
	other := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Id: "UAC"}}
	for _, svc := range []*stubAvalancheService{{forecast: other}, {err: avalanche.ErrNoZone}, {err: avalanche.ErrNoForecast}} {
		w := getCAICDiscussion(newDiscussionTestApp(testOwner, svc, regional, &logs), testOwner)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "not_caic") {
			t.Fatalf("status = %d: %s", w.Code, w.Body)
		}
	}
	if regional.calls != 0 {
		t.Errorf("CAIC was asked %d times", regional.calls)
	}
}

func TestDiscussion_GivenCAICPausedOrFailed_ThenTheLinkWithTheStatus(t *testing.T) {
	for want, err := range map[string]error{
		"paused": avalanche.ErrDiscussionPaused,
		"none":   avalanche.ErrNoDiscussion,
		"failed": errors.Join(avalanche.ErrSourceFailed, errors.New("reset")),
	} {
		t.Run(want, func(t *testing.T) {
			var logs bytes.Buffer
			w := getCAICDiscussion(newDiscussionTestApp(testOwner, &stubAvalancheService{forecast: caicForecast()}, &stubRegionalService{err: err}, &logs), testOwner)
			if body := decodeDiscussion(t, w); body.Status != want || body.Discussion != nil {
				t.Fatalf("body = %s", w.Body)
			}
		})
	}
}

func TestDiscussion_GivenTheAvalancheForecastFailed_ThenFailedWithTheLink(t *testing.T) {
	regional := shownRegional()
	for name, svc := range map[string]*stubAvalancheService{
		"source failed":    {err: avalanche.ErrSourceFailed},
		"unexpected error": {err: errors.New("boom")},
		"no forecast":      {},
	} {
		var logs bytes.Buffer
		w := getCAICDiscussion(newDiscussionTestApp(testOwner, svc, regional, &logs), testOwner)
		if body := decodeDiscussion(t, w); body.Status != "failed" || body.Source.URL != caicURL {
			t.Errorf("%s: body = %s", name, w.Body)
		}
		if !strings.Contains(logs.String(), "failed to check the point's avalanche center") {
			t.Errorf("%s: nothing logged", name)
		}
	}
	if regional.calls != 0 {
		t.Errorf("CAIC was asked %d times", regional.calls)
	}
}

func TestDiscussion_GivenNoLatitude_Then400(t *testing.T) {
	var logs bytes.Buffer
	app := newDiscussionTestApp(testOwner, &stubAvalancheService{forecast: caicForecast()}, shownRegional(), &logs)
	app.router.GET("/avalanche/discussion", app.handleGetAvalancheDiscussion)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/avalanche/discussion?longitude=-106", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
}

type stubDiscussionHistory struct {
	saved avalanche.SavedDiscussion
	reads []string
}

func (s *stubDiscussionHistory) Save(context.Context, []avalanche.SavedDiscussion) error { return nil }

func (s *stubDiscussionHistory) Get(_ context.Context, regionID, date string) (avalanche.SavedDiscussion, bool, error) {
	s.reads = append(s.reads, regionID+" "+date)
	if regionID != s.saved.RegionID || date != s.saved.Date {
		return avalanche.SavedDiscussion{}, false, nil
	}
	return s.saved, true, nil
}

// readSavedDiscussion asks for a saved copy as the signed-in email, or with no sign-in when it is empty.
func readSavedDiscussion(owner, email, date string, history *stubDiscussionHistory) (avalanche.SavedDiscussion, bool, error) {
	var logs bytes.Buffer
	app := newDiscussionTestApp(owner, &stubAvalancheService{}, shownRegional(), &logs)
	app.discussionHistory = history
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	if email != "" {
		c.Request = c.Request.WithContext(auth.WithUser(c.Request.Context(), auth.User{UID: "u", Email: email}))
	}
	return app.savedDiscussion(c, "area-central", date)
}

func TestSavedDiscussion_GivenANamedAccount_ThenTheCopyOrNotFound(t *testing.T) {
	history := &stubDiscussionHistory{saved: avalanche.SavedDiscussion{RegionID: "area-central", Date: "2026-12-25", Content: "<p>Invented.</p>"}}
	got, found, err := readSavedDiscussion(testOwner, " Owner@Example.com ", "2026-12-25", history)
	if err != nil || !found || got != history.saved {
		t.Errorf("got %+v, %v, %v; want the copy", got, found, err)
	}
	if got, found, err := readSavedDiscussion(testOwner, testOwner, "2026-12-24", history); err != nil || found || got.Content != "" {
		t.Errorf("got %+v, %v, %v; want not found", got, found, err)
	}
}

func TestSavedDiscussion_GivenAnAccountNotNamed_ThenRefusedBeforeTheStoreIsRead(t *testing.T) {
	history := &stubDiscussionHistory{saved: avalanche.SavedDiscussion{RegionID: "area-central", Date: "2026-12-25", Content: "<p>Invented.</p>"}}
	for name, account := range map[string]struct{ owner, email string }{
		"another account": {testOwner, "friend@example.com"},
		"not signed in":   {testOwner, ""},
		"no setting":      {"", testOwner},
	} {
		got, found, err := readSavedDiscussion(account.owner, account.email, "2026-12-25", history)
		if !errors.Is(err, errNotCAICReader) || found || got != (avalanche.SavedDiscussion{}) {
			t.Errorf("%s: got %+v, %v, %v; want refused", name, got, found, err)
		}
	}
	if len(history.reads) != 0 {
		t.Errorf("the store was read: %v", history.reads)
	}
}
