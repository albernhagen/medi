package openmeteo

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// recordingHandler keeps every log record so a test can check level and message.
type recordingHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}
func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

func (h *recordingHandler) atLevel(level slog.Level) []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []slog.Record
	for _, r := range h.records {
		if r.Level == level {
			out = append(out, r)
		}
	}
	return out
}

func attr(r slog.Record, key string) string {
	var v string
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == key {
			v = a.Value.String()
			return false
		}
		return true
	})
	return v
}

// A White Pass, BC answer: NBM's fields are absent (outside its area), AIFS has only nulls (as GraphCast did
// once its runs stopped), and the other three have values.
const whitePassBody = `{
	"timezone": "America/Whitehorse",
	"hourly": {
		"time": ["2026-12-26T00:00", "2026-12-26T01:00"],
		"temperature_2m_gem_seamless": [10.1, 10.4],
		"temperature_2m_ecmwf_ifs": [null, 9.8],
		"temperature_2m_gfs_seamless": [11.0, 11.2],
		"temperature_2m_ecmwf_aifs025_single": [null, null],
		"wind_gusts_10m_ecmwf_aifs025_single": []
	},
	"daily": {
		"time": ["2026-12-26"],
		"weather_code_ecmwf_aifs025_single": [null]
	}
}`

func TestModelsWithoutValues_ListsAbsentAndAllNullModels(t *testing.T) {
	got, err := modelsWithoutValues([]byte(whitePassBody))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ncep_nbm_conus", "ecmwf_aifs025_single"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("modelsWithoutValues = %v, want %v", got, want)
	}
}

func TestModelsWithoutValues_CountsADailyValue(t *testing.T) {
	body := `{"hourly":{"temperature_2m_ncep_nbm_conus":[null]},"daily":{"sunrise_ncep_nbm_conus":["2026-12-26T08:00"]}}`
	got, err := modelsWithoutValues([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		if m == "ncep_nbm_conus" {
			t.Errorf("modelsWithoutValues = %v, want NBM counted as present from its daily sunrise", got)
		}
	}
}

func TestGetForecast_LogsOneWarningNamingADeadModelAndNbmAtInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(whitePassBody))
	}))
	defer srv.Close()

	h := &recordingHandler{}
	c := NewClient(slog.New(h), "medi-test")
	c.baseURL = srv.URL

	resp, err := c.GetForecast(59.71, -135.05, 900, 10, "America/Whitehorse")
	if err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	if resp.Hourly.Temperature2MGfsSeamless[0] == nil {
		t.Error("GFS temperature missing, want the other models still returned")
	}

	warnings := h.atLevel(slog.LevelWarn)
	if len(warnings) != 1 {
		t.Fatalf("got %d warnings, want 1", len(warnings))
	}
	if got := attr(warnings[0], "models"); got != "ecmwf_aifs025_single" {
		t.Errorf("warning names %q, want only ecmwf_aifs025_single (NBM is not a warning)", got)
	}

	var nbmInfo bool
	for _, r := range h.atLevel(slog.LevelInfo) {
		if attr(r, "model") == "ncep_nbm_conus" {
			nbmInfo = true
		}
	}
	if !nbmInfo {
		t.Error("no info record for NBM, want one")
	}
}

func TestGetForecast_LogsNothingWhenEveryModelHasValues(t *testing.T) {
	var body bytes.Buffer
	body.WriteString(`{"timezone":"America/Denver","hourly":{"time":["2026-12-26T00:00"]`)
	for _, m := range modelVars {
		body.WriteString(`,"temperature_2m_` + m + `":[20]`)
	}
	body.WriteString(`}}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body.Bytes())
	}))
	defer srv.Close()

	h := &recordingHandler{}
	c := NewClient(slog.New(h), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetForecast(39.11, -107.65, 3000, 10, "America/Denver"); err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	if n := len(h.atLevel(slog.LevelWarn)) + len(h.atLevel(slog.LevelInfo)); n != 0 {
		t.Errorf("got %d warning or info records, want none", n)
	}
}

func TestGetForecast_AsksForTheFiveModelsOnly(t *testing.T) {
	var models string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		models = r.URL.Query().Get("models")
		_, _ = w.Write([]byte(`{"timezone":"GMT"}`))
	}))
	defer srv.Close()

	c := NewClient(slog.New(&recordingHandler{}), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetForecast(39.11, -107.65, 3000, 10, ""); err != nil {
		t.Fatalf("GetForecast: %v", err)
	}
	want := "gem_seamless,ecmwf_ifs,gfs_seamless,ncep_nbm_conus,ecmwf_aifs025_single"
	if models != want {
		t.Errorf("models = %q, want %q", models, want)
	}
	if strings.Contains(models, "graphcast") || strings.Contains(models, "nam") {
		t.Errorf("models = %q, want no GraphCast or NAM", models)
	}
}
