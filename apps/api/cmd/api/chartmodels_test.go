package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/chartmodels"
	"medi/internal/ratelimit"
)

// memoryModels is an in-memory chartmodels.Store. With err set, every call fails with it.
type memoryModels struct {
	users map[string][]string
	err   error
}

func (m *memoryModels) Hidden(_ context.Context, userID string) ([]string, error) {
	return m.users[userID], m.err
}

func (m *memoryModels) SetHidden(_ context.Context, userID string, hidden []string) error {
	if m.err == nil {
		m.users[userID] = hidden
	}
	return m.err
}

func newChartModelsTestApp(t *testing.T) (*App, *memoryModels) {
	t.Helper()
	store := &memoryModels{users: map[string][]string{}}
	app := newMeTestApp(t, authtest.Keys{})
	app.chartModels = chartmodels.NewService(store)
	return app, store
}

func chartModelsCall(app *App, method, uid, body string) *httptest.ResponseRecorder {
	return areasRequest(app, method, "/chart-models", tokenFor(uid), body)
}

// checkHidden reads the person's choice and compares the whole answer with want.
func checkHidden(t *testing.T, app *App, uid, want string) {
	t.Helper()
	w := chartModelsCall(app, http.MethodGet, uid, "")
	if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != want {
		t.Errorf("GET for %s: %d %s, want %s", uid, w.Code, got, want)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
	}
}

func TestChartModels_GivenSaves_ThenTheLastOneIsReadAndNoChoiceIsNotAnEmptyOne(t *testing.T) {
	app, _ := newChartModelsTestApp(t)
	checkHidden(t, app, "uid-1", `{"hidden":null}`)
	for _, body := range []string{`{"hidden":["EcmwIfs","GfsSeamless"]}`, `{"hidden":["NcepNbmConus"]}`, `{"hidden":[]}`} {
		if w := chartModelsCall(app, http.MethodPut, "uid-1", body); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != body {
			t.Errorf("PUT %s: %d %s", body, w.Code, w.Body)
		}
		checkHidden(t, app, "uid-1", body)
	}
}

func TestPutChartModels_GivenAnotherAccountInTheBodyOrAddress_ThenOnlyTheTokensAccountChanges(t *testing.T) {
	app, store := newChartModelsTestApp(t)
	w := areasRequest(app, http.MethodPut, "/chart-models?uid=uid-2", tokenFor("uid-1"), `{"hidden":["EcmwIfs"],"uid":"uid-2","userId":"uid-2"}`)
	if w.Code != http.StatusOK || len(store.users) != 1 {
		t.Fatalf("%d %s, saved %v", w.Code, w.Body, store.users)
	}
	checkHidden(t, app, "uid-1", `{"hidden":["EcmwIfs"]}`)
	checkHidden(t, app, "uid-2", `{"hidden":null}`)
}

func TestPutChartModels_GivenABadBody_Then400AndTheSavedChoiceStays(t *testing.T) {
	app, _ := newChartModelsTestApp(t)
	chartModelsCall(app, http.MethodPut, "uid-1", `{"hidden":["EcmwIfs"]}`)
	tooMany, _ := json.Marshal(map[string][]string{"hidden": strings.Split(strings.Repeat("Gfs,", 20)+"Gfs", ",")})
	for body, code := range map[string]string{
		string(tooMany): "invalid_models",
		`{"hidden":["` + strings.Repeat("a", 65) + `"]}`: "invalid_models",
		`{"hidden":[""]}`:         "invalid_models",
		`{"hidden":["../users"]}`: "invalid_models",
		`{"hidden":[null]}`:       "invalid_models",
		`{"hidden":["` + strings.Repeat("a", 5_000) + `"]}`: errorCodeInvalidRequest,
		`{"hidden":"EcmwIfs"}`:                              errorCodeInvalidRequest,
		`{"hidden":[1]}`:                                    errorCodeInvalidRequest,
		`{"hidden":null}`:                                   errorCodeInvalidRequest,
		`{}`:                                                errorCodeInvalidRequest,
		`{"hidden":["Gfs`:                                   errorCodeInvalidRequest,
		``:                                                  errorCodeInvalidRequest,
	} {
		w := chartModelsCall(app, http.MethodPut, "uid-1", body)
		if w.Code != http.StatusBadRequest || errorCode(t, w) != code {
			t.Errorf("%.60s: %d %s, want 400 %s", body, w.Code, w.Body, code)
		}
	}
	checkHidden(t, app, "uid-1", `{"hidden":["EcmwIfs"]}`)
}

func TestChartModels_GivenNoValidSignIn_Then401AndNothingSaved(t *testing.T) {
	app, store := newChartModelsTestApp(t)
	for _, token := range []string{"", "Bearer not-a-token"} {
		for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"hidden":["EcmwIfs"]}`} {
			if w := areasRequest(app, method, "/chart-models", token, body); w.Code != http.StatusUnauthorized {
				t.Errorf("%s with %q: %d %s", method, token, w.Code, w.Body)
			}
		}
	}
	if len(store.users) != 0 {
		t.Errorf("saved %v", store.users)
	}
}

func TestChartModels_GivenTheStoreFails_Then503(t *testing.T) {
	app, store := newChartModelsTestApp(t)
	for err, want := range map[error]int{errors.New("down"): http.StatusServiceUnavailable, chartmodels.ErrInvalidUser: http.StatusForbidden} {
		store.err = err
		for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"hidden":[]}`} {
			if w := chartModelsCall(app, method, "uid-1", body); w.Code != want {
				t.Errorf("%s with %v: %d %s, want %d", method, err, w.Code, w.Body, want)
			}
		}
	}
}

func TestPutChartModels_GivenTheRateLimit_Then429AndNothingSaved(t *testing.T) {
	app, _ := newChartModelsTestApp(t)
	app.limiter = ratelimit.New(1, func() time.Time { return meNow })
	chartModelsCall(app, http.MethodPut, "uid-1", `{"hidden":["EcmwIfs"]}`)
	if w := chartModelsCall(app, http.MethodPut, "uid-1", `{"hidden":[]}`); w.Code != http.StatusTooManyRequests {
		t.Errorf("%d %s, want 429", w.Code, w.Body)
	}
	app.limiter = nil
	checkHidden(t, app, "uid-1", `{"hidden":["EcmwIfs"]}`)
}
