package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"medi/internal/benchmark"
	"medi/internal/benchmark/sources"
	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
)

// fakeFirestore keeps documents in memory by "collection/id". refuse makes calls that touch a collection
// fail with 503.
type fakeFirestore struct {
	docs   map[string]map[string]any
	refuse string
}

const root = "projects/demo-medi/databases/(default)/documents"

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/v1/"+root)
	if f.refuse != "" && (strings.Contains(path, f.refuse) || bytes.Contains(raw, []byte(f.refuse))) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Documents []string       `json:"documents"`
		Fields    map[string]any `json:"fields"`
		Writes    []struct {
			Update struct {
				Name   string         `json:"name"`
				Fields map[string]any `json:"fields"`
			} `json:"update"`
		} `json:"writes"`
	}
	_ = json.Unmarshal(raw, &body)
	key := func(name string) string { return strings.TrimPrefix(name, root+"/") }
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case path == ":beginTransaction":
		reply(map[string]any{"transaction": "tx"})
	case path == ":batchGet":
		var out []any
		for _, name := range body.Documents {
			if fields, ok := f.docs[key(name)]; ok {
				out = append(out, map[string]any{"found": map[string]any{"name": name, "fields": fields}})
			} else {
				out = append(out, map[string]any{"missing": name})
			}
		}
		reply(out)
	case path == ":commit":
		for _, write := range body.Writes {
			f.docs[key(write.Update.Name)] = write.Update.Fields
		}
		reply(map[string]any{})
	case path == ":rollback":
		reply(map[string]any{})
	case r.Method == http.MethodPatch:
		f.docs[strings.TrimPrefix(path, "/")] = body.Fields
		reply(map[string]any{})
	case r.Method == http.MethodGet:
		fields, ok := f.docs[strings.TrimPrefix(path, "/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		reply(map[string]any{"fields": fields})
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (f *fakeFirestore) records() map[string]map[string]any {
	out := map[string]map[string]any{}
	for name, fields := range f.docs {
		if id, ok := strings.CutPrefix(name, "forecastRecords/"); ok {
			out[id] = fields
		}
	}
	return out
}

// fakeOpenMeteo answers with 0.1 inches of water and 0.7 of Open-Meteo snowfall every hour, from GFS and all
// five ensembles but those in noEnsemble, and counts its calls.
type fakeOpenMeteo struct {
	now                 *time.Time
	forecasts, ensemble int
	upperAirs           int
	ensembleErr         error
	upperAirErr         error
	noEnsemble          []string
}

func (f *fakeOpenMeteo) answer(days int, timezone string, columns map[string]float64) []byte {
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		panic(err)
	}
	local := f.now.In(zone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	times := make([]string, days*24)
	hourly := map[string]any{"time": times}
	for i := range times {
		times[i] = start.Add(time.Duration(i) * time.Hour).Format("2006-01-02T15:04")
	}
	for name, v := range columns {
		column := make([]float64, len(times))
		for i := range column {
			column[i] = v
		}
		hourly[name] = column
	}
	raw, _ := json.Marshal(map[string]any{"timezone": timezone, "elevation": 3000, "hourly": hourly})
	return raw
}

func (f *fakeOpenMeteo) GetForecastRaw(_, _, _ float64, days int, timezone string) ([]byte, error) {
	f.forecasts++
	return f.answer(days, timezone, map[string]float64{"precipitation_gfs_seamless": 0.1, "snowfall_gfs_seamless": 0.7,
		"temperature_2m_gfs_seamless": 20}), nil
}

// GetUpperAirRaw answers with 40 mph of 40°F wind at every level, warm enough to take the most, 6, off the
// ratio of 15 the forecast's 20°F gives.
func (f *fakeOpenMeteo) GetUpperAirRaw(_, _, _ float64, days int, timezone string) ([]byte, error) {
	f.upperAirs++
	if f.upperAirErr != nil {
		return nil, f.upperAirErr
	}
	columns := map[string]float64{}
	for _, level := range openmeteo.UpperAirLevels {
		columns[fmt.Sprintf("temperature_%dhPa", level)], columns[fmt.Sprintf("wind_speed_%dhPa", level)] = 40, 40
	}
	return f.answer(days, timezone, columns), nil
}

func (f *fakeOpenMeteo) GetConditionsRaw(_, _, _ float64, _ int, _ string) ([]byte, error) {
	panic("the benchmark needs no conditions call")
}

func (f *fakeOpenMeteo) GetEnsembleRaw(_ openmeteo.EnsembleRequest, _, _, _ float64, days int, timezone string) ([]byte, error) {
	f.ensemble++
	if f.ensembleErr != nil {
		return nil, f.ensembleErr
	}
	columns := map[string]float64{"wind_gusts_10m_ncep_gefs_seamless": 35, "wind_gusts_10m_member01_ncep_gefs_seamless": 10}
	for _, key := range []string{openmeteo.EnsembleKeyGFS, openmeteo.EnsembleKeyECMWF, openmeteo.EnsembleKeyGEM, openmeteo.EnsembleKeyECMWFAI, openmeteo.EnsembleKeyGFSAI} {
		if !slices.Contains(f.noEnsemble, key) {
			columns["precipitation_"+key], columns["precipitation_member01_"+key] = 0.1, 0.01
			columns["snowfall_"+key], columns["snowfall_member01_"+key] = 0.7, 0.07
		}
	}
	return f.answer(days, timezone, columns), nil
}

// bench runs the command against the two fakes.
type bench struct {
	t      *testing.T
	store  *fakeFirestore
	meteo  *fakeOpenMeteo
	now    time.Time
	host   string
	config config.Config
}

func newBench(t *testing.T) *bench {
	site := func(id, zone string, lat float64) benchmark.Site {
		return benchmark.Site{ID: id, Name: id, Latitude: lat, Longitude: -110, ElevationMeters: 2000, TimeZone: zone,
			Stations: []benchmark.Station{{Network: benchmark.NetworkSNOTEL, ID: "713:CO:SNTL"}}}
	}
	b := &bench{t: t, store: &fakeFirestore{docs: map[string]map[string]any{}}, now: time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)}
	b.meteo = &fakeOpenMeteo{now: &b.now}
	b.config.App.UserAgent = "medi-test"
	b.config.OpenMeteo = config.OpenMeteoConfig{DailyCap: 8000, CacheTTL: 3 * time.Hour, EnsembleCacheTTL: 6 * time.Hour, StaleTTL: 12 * time.Hour}
	b.config.Benchmark.Sites = []benchmark.Site{site("one", "America/Denver", 37), site("two", "America/Denver", 38), site("three", "America/Vancouver", 39)}
	server := httptest.NewServer(b.store)
	t.Cleanup(server.Close)
	b.host = strings.TrimPrefix(server.URL, "http://")
	return b
}

func (b *bench) run() (int, string) {
	b.t.Helper()
	var stdout, stderr bytes.Buffer
	getenv := func(k string) string { return map[string]string{"FIRESTORE_EMULATOR_HOST": b.host}[k] }
	code := run([]string{"-project", "demo-medi"}, getenv, &stdout, &stderr, parts{
		loadConfig: func() (*config.Config, error) { return &b.config, nil },
		connect:    firestorerest.New,
		openMeteo:  func(*slog.Logger, string) openMeteo { return b.meteo },
		now:        func() time.Time { return b.now },
	})
	b.t.Log(stderr.String())
	return code, stdout.String()
}

// calls is the forecast, upper-air and ensemble calls made.
func (b *bench) calls() string {
	return fmt.Sprintf("%d+%d+%d", b.meteo.forecasts, b.meteo.upperAirs, b.meteo.ensemble)
}

const total = "benchmarkOpenMeteoCalls/2026-12-30"

func (b *bench) setTotal(n int) {
	b.store.docs[total] = map[string]any{"count": map[string]any{"integerValue": strconv.Itoa(n)}}
}

func (b *bench) total() string {
	v, _ := at(b.store.docs[total], "count")["integerValue"].(string)
	return v
}

// at walks a Firestore map value: at(fields, "models", "GfsSeamless", "waterIn", "14").
func at(fields map[string]any, path ...string) map[string]any {
	for i, name := range path {
		v, _ := fields[name].(map[string]any)
		if i == len(path)-1 {
			return v
		}
		m, _ := v["mapValue"].(map[string]any)
		fields, _ = m["fields"].(map[string]any)
	}
	return fields
}

func TestRunStoresEverySitesForecastAndEnsembleWithOneFetchOfEach(t *testing.T) {
	b := newBench(t)
	code, out := b.run()
	if code != 0 || !strings.Contains(out, "3 sites, 3 written, 0 already recorded, 0 incomplete, 0 failed") {
		t.Fatalf("exit %d, %q", code, out)
	}
	if got := b.calls(); got != "3+3+3" {
		t.Errorf("calls = %s, want one forecast, one upper air and one ensemble for each of 3 sites", got)
	}
	if b.total() != "213" { // 9 + 2 + 60 a site
		t.Errorf("daily total = %q, want 213", b.total())
	}
	records := b.store.records()
	if len(records) != 3 {
		t.Fatalf("%d records", len(records))
	}
	for _, site := range []string{"one", "two", "three"} {
		r := records["benchmark_"+site+"_2026-12-30"]
		if r == nil {
			t.Fatalf("no record for %s", site)
		}
		if _, expires := r["expiresAt"]; expires {
			t.Errorf("%s: the record expires", site)
		}
		for ahead := range 15 {
			day := strconv.Itoa(ahead)
			for field, want := range map[string]float64{"waterIn": 2.4, "snowIn": 21.6, "snowRatio": 9} {
				if got, _ := at(r, "models", "GfsSeamless", field, day)["doubleValue"].(float64); math.Abs(got-want) > 1e-9 {
					t.Errorf("%s day %s %s = %v, want %v", site, day, field, got, want)
				}
			}
			water, _ := at(r, "models", "GfsEnsemble", "waterPercentilesIn", day)["arrayValue"].(map[string]any)
			if values, _ := water["values"].([]any); len(values) != 5 {
				t.Errorf("%s day %s: ensemble water %v, want 5 percentiles", site, day, water)
			}
			for path, want := range map[[2]string]float64{{"snowChance", "12"}: 0.5, {"gustChance", "30"}: 0.5, {"gustChance", "50"}: 0} {
				if got, ok := at(r, "models", "GfsEnsemble", path[0], day, path[1])["doubleValue"].(float64); !ok || got != want {
					t.Errorf("%s day %s %v = %v, want %v", site, day, path, got, want)
				}
			}
		}
		if extra := at(r, "models", "GfsSeamless", "waterIn", "15"); extra != nil {
			t.Errorf("%s: day 15 = %v, want none", site, extra)
		}
	}
}

func TestASecondRunTheSameDayFetchesAndWritesNothing(t *testing.T) {
	b := newBench(t)
	b.run()
	first, _ := json.Marshal(b.store.records())
	b.now = b.now.Add(7 * time.Hour) // past both cache times
	code, out := b.run()
	second, _ := json.Marshal(b.store.records())
	if code != 0 || !strings.Contains(out, "0 written, 3 already recorded") || b.calls() != "3+3+3" || !bytes.Equal(first, second) {
		t.Errorf("exit %d, %q, calls %s, records unchanged: %v", code, out, b.calls(), bytes.Equal(first, second))
	}
}

func TestAFreshSavedAnswerIsReusedAtNoCost(t *testing.T) {
	b := newBench(t)
	b.run()
	for id := range b.store.records() { // as if storing them had failed
		delete(b.store.docs, "forecastRecords/"+id)
	}
	b.now = b.now.Add(time.Hour)
	if code, out := b.run(); code != 0 || !strings.Contains(out, "3 written") {
		t.Errorf("exit %d, %q", code, out)
	}
	if b.calls() != "3+3+3" || b.total() != "213" {
		t.Errorf("calls %s, total %s: the second run called Open-Meteo", b.calls(), b.total())
	}
}

func TestNoCallWhenTheDailyTotalCannotBeReadOrWritten(t *testing.T) {
	for name, refuse := range map[string]string{"read": "benchmarkOpenMeteoCalls", "write": "updateMask"} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.store.refuse = refuse
			code, out := b.run()
			if code != 1 || !strings.Contains(out, "3 failed") || b.calls() != "0+0+0" || len(b.store.records()) != 0 {
				t.Errorf("exit %d, %q, calls %s", code, out, b.calls())
			}
		})
	}
}

func TestAtTheDailyCapNoMoreCallsAreMadeThatDay(t *testing.T) {
	b := newBench(t)
	b.setTotal(openMeteoCap - 71 - 30) // room for one site, then the second's forecast and upper air but not its ensemble
	code, out := b.run()
	if code != 1 || !strings.Contains(out, "1 written, 0 already recorded, 1 incomplete, 1 failed") {
		t.Errorf("exit %d, %q", code, out)
	}
	if b.calls() != "2+2+1" {
		t.Errorf("calls = %s, want none after the refused one", b.calls())
	}
	// 19 calls were left, enough for a forecast: the refusal still ends the day for later runs.
	b.now = b.now.Add(7 * time.Hour)
	if code, _ := b.run(); code != 1 || b.calls() != "2+2+1" || b.total() != strconv.Itoa(openMeteoCap) {
		t.Errorf("a later run: exit %d, calls %s, total %s", code, b.calls(), b.total())
	}
}

func TestAFailedEnsembleIsTriedAgainByTheNextRun(t *testing.T) {
	b := newBench(t)
	b.meteo.ensembleErr = fmt.Errorf("fetch returned status 502")
	if code, out := b.run(); code != 1 || !strings.Contains(out, "0 written, 0 already recorded, 3 incomplete, 0 failed") {
		t.Errorf("exit %d, %q", code, out)
	}
	b.meteo.ensembleErr = nil
	b.now = b.now.Add(time.Hour)
	if code, out := b.run(); code != 0 || !strings.Contains(out, "3 written") || len(b.store.records()) != 3 {
		t.Errorf("exit %d, %q, %d records", code, out, len(b.store.records()))
	}
	if b.calls() != "3+3+6" {
		t.Errorf("calls = %s, want the forecasts reused and the ensembles asked again", b.calls())
	}
}

// Without the air aloft the snow ratio is the surface temperature's 15, not 9: a record kept for good may not
// mix the two.
func TestARecordThatLacksTheUpperAirIsStoredAndTriedAgain(t *testing.T) {
	b := newBench(t)
	b.meteo.upperAirErr = fmt.Errorf("fetch returned status 500")
	ratio := func() float64 {
		r := b.store.records()["benchmark_one_2026-12-30"]
		v, _ := at(r, "models", "GfsSeamless", "snowRatio", "0")["doubleValue"].(float64)
		return v
	}
	if code, out := b.run(); code != 1 || !strings.Contains(out, "0 written, 0 already recorded, 3 incomplete, 0 failed") {
		t.Errorf("exit %d, %q", code, out)
	}
	r := b.store.records()["benchmark_one_2026-12-30"]
	if complete, ok := at(r, "complete")["booleanValue"].(bool); !ok || complete || at(r, "models", "All") == nil || math.Abs(ratio()-15) > 1e-9 {
		t.Errorf("complete = %v, ratio = %v; want an incomplete record with its ensembles and a ratio of 15", at(r, "complete"), ratio())
	}
	b.meteo.upperAirErr = nil
	b.now = b.now.Add(time.Hour)
	if code, out := b.run(); code != 0 || !strings.Contains(out, "3 written") {
		t.Errorf("exit %d, %q", code, out)
	}
	r = b.store.records()["benchmark_one_2026-12-30"]
	if complete, _ := at(r, "complete")["booleanValue"].(bool); !complete || math.Abs(ratio()-9) > 1e-9 {
		t.Errorf("complete = %v, ratio = %v; want the record replaced by a complete one with a ratio of 9", at(r, "complete"), ratio())
	}
	if b.calls() != "3+6+3" {
		t.Errorf("calls = %s, want only the upper air asked again", b.calls())
	}
}

func TestARecordThatLacksAnEnsembleIsStoredAndTriedAgain(t *testing.T) {
	b := newBench(t)
	b.meteo.noEnsemble = []string{openmeteo.EnsembleKeyGEM}
	if code, out := b.run(); code != 1 || !strings.Contains(out, "0 written, 0 already recorded, 3 incomplete, 0 failed") {
		t.Errorf("exit %d, %q", code, out)
	}
	r := b.store.records()["benchmark_one_2026-12-30"]
	if complete, ok := at(r, "complete")["booleanValue"].(bool); !ok || complete || at(r, "ensembleFetchedAt") == nil {
		t.Errorf("complete = %v, ensembleFetchedAt = %v", at(r, "complete"), at(r, "ensembleFetchedAt"))
	}
	if at(r, "models", "GfsEnsemble") == nil || at(r, "models", "GemEnsemble") != nil || at(r, "models", "All") != nil {
		t.Error("want the ensembles that arrived, and no All")
	}
	b.meteo.noEnsemble = nil
	b.now = b.now.Add(7 * time.Hour) // past the saved ensemble answer's 6 hours
	if code, out := b.run(); code != 0 || !strings.Contains(out, "3 written") {
		t.Errorf("exit %d, %q", code, out)
	}
	r = b.store.records()["benchmark_one_2026-12-30"]
	if at(r, "models", "GemEnsemble") == nil || at(r, "models", "All") == nil {
		t.Error("the second run did not fill in the record")
	}
}

func TestTheMostSitesFitTheDailyCap(t *testing.T) {
	site := math.Ceil(openmeteo.ForecastRequestCost(sources.ForecastDays)) + math.Ceil(openmeteo.UpperAirRequestCost(sources.ForecastDays)) +
		math.Ceil(sources.EnsembleRequest.Cost(sources.ForecastDays))
	if site*benchmark.MaxSites > openMeteoCap {
		t.Errorf("%d sites count %v calls, over the cap of %d", benchmark.MaxSites, site*benchmark.MaxSites, openMeteoCap)
	}
}

func TestBadSettingsExit2BeforeAnything(t *testing.T) {
	const emulator = "127.0.0.1:8081"
	good := newBench(t).config
	noSites := good
	noSites.Benchmark = config.BenchmarkConfig{}
	for name, tc := range map[string]struct {
		args     []string
		emulator string
		config   config.Config
	}{
		"no project":                 {nil, emulator, good},
		"demo without the emulator":  {[]string{"-project", "demo-medi"}, "", good},
		"real project with emulator": {[]string{"-project", "medi-prod-1"}, emulator, good},
		"not a project ID":           {[]string{"-project", "Not/A/Project"}, "", good},
		"extra argument":             {[]string{"-project", "demo-medi", "x"}, emulator, good},
		"no sites":                   {[]string{"-project", "demo-medi"}, emulator, noSites},
	} {
		var stdout, stderr bytes.Buffer
		code := run(tc.args, func(string) string { return tc.emulator }, &stdout, &stderr, parts{
			loadConfig: func() (*config.Config, error) { return &tc.config, nil },
			connect: func(firestorerest.Options) (*firestorerest.Client, error) {
				t.Errorf("%s: connected", name)
				return nil, nil
			},
		})
		if code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}

func TestARealProjectUsesTheServiceAccount(t *testing.T) {
	opts, problem := options("medi-prod-1", "")
	if problem != "" || opts.Tokens == nil || opts.EmulatorHost != "" || opts.ProjectID != "medi-prod-1" {
		t.Errorf("opts = %+v, problem = %q", opts, problem)
	}
}
