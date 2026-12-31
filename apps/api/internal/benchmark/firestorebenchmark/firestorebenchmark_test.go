package firestorebenchmark

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/benchmark"
	"medi/internal/firestorerest"
)

func newStore(t *testing.T, handler http.HandlerFunc) *Store {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return New(client, func() time.Time { return time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC) })
}

func TestPutWritesTheWholeRecordWithNoExpiry(t *testing.T) {
	one, ratio := 1.0, 14.0
	at := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	record := benchmark.Record{
		Site: benchmark.Site{ID: "alta", Name: "Alta, UT", Latitude: 40.59, Longitude: -111.64, TimeZone: "America/Denver",
			Stations: []benchmark.Station{{Network: benchmark.NetworkSNOTEL, ID: "1308:UT:SNTL"}}},
		IssueDate: "2026-12-30", FetchedAt: at, EnsembleFetchedAt: at, ElevationMeters: 2600, Complete: true, Percentiles: []float64{10, 50},
		Models:    map[string]map[int]benchmark.ModelDay{"GfsSeamless": {0: {WaterIn: &one, SnowIn: &ratio, SnowRatio: &ratio}, 14: {WaterIn: &one}}},
		Ensembles: map[string]map[int]benchmark.EnsembleDay{"GfsEnsemble": {3: {WaterIn: []float64{0, 1}, SnowChance: map[float64]float64{6: 0.5}}}},
	}
	var got any
	s := newStore(t, func(w http.ResponseWriter, r *http.Request) {
		if want := "/v1/projects/demo-medi/databases/(default)/documents/forecastRecords/benchmark_alta_2026-12-30"; r.Method != http.MethodPatch || r.URL.Path != want || r.URL.RawQuery != "" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Error(err)
		}
	})
	if err := s.Put(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	const want = `{"fields":{
		"complete":{"booleanValue":true},
		"elevationM":{"doubleValue":2600},
		"ensembleFetchedAt":{"timestampValue":"2026-12-30T14:00:00Z"},
		"fetchedAt":{"timestampValue":"2026-12-30T14:00:00Z"},
		"issueDate":{"stringValue":"2026-12-30"},
		"latitude":{"doubleValue":40.59},
		"longitude":{"doubleValue":-111.64},
		"models":{"mapValue":{"fields":{
			"GfsEnsemble":{"mapValue":{"fields":{
				"gustChance":{"mapValue":{"fields":{}}},
				"snowChance":{"mapValue":{"fields":{"3":{"mapValue":{"fields":{"6":{"doubleValue":0.5}}}}}}},
				"snowPercentilesIn":{"mapValue":{"fields":{}}},
				"waterPercentilesIn":{"mapValue":{"fields":{"3":{"arrayValue":{"values":[{"doubleValue":0},{"doubleValue":1}]}}}}}}}},
			"GfsSeamless":{"mapValue":{"fields":{
				"snowIn":{"mapValue":{"fields":{"0":{"doubleValue":14}}}},
				"snowRatio":{"mapValue":{"fields":{"0":{"doubleValue":14}}}},
				"waterIn":{"mapValue":{"fields":{"0":{"doubleValue":1},"14":{"doubleValue":1}}}}}}}}}},
		"percentiles":{"arrayValue":{"values":[{"doubleValue":10},{"doubleValue":50}]}},
		"recordedAt":{"timestampValue":"2026-12-30T15:00:00Z"},
		"site":{"stringValue":"alta"},
		"siteName":{"stringValue":"Alta, UT"},
		"stations":{"arrayValue":{"values":[{"mapValue":{"fields":{"id":{"stringValue":"1308:UT:SNTL"},"network":{"stringValue":"SNOTEL"}}}}]}},
		"timeZone":{"stringValue":"America/Denver"}}}`
	var wanted any
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(wanted)
	if string(a) != string(b) {
		t.Errorf("wrote\n%s\nwant\n%s", a, b)
	}
}

func TestPutFailsWhenFirestoreRefuses(t *testing.T) {
	s := newStore(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if err := s.Put(context.Background(), benchmark.Record{Site: benchmark.Site{ID: "alta"}, IssueDate: "2026-12-30"}); err == nil {
		t.Error("a refused write gave no error")
	}
}

func TestState(t *testing.T) {
	const name = `"projects/demo-medi/databases/(default)/documents/forecastRecords/benchmark_alta_2026-12-30"`
	for label, tc := range map[string]struct {
		status int
		answer string
		want   benchmark.State
		fails  bool
	}{
		"none":     {200, `[{"missing":` + name + `}]`, benchmark.StateNone, false},
		"forecast": {200, `[{"found":{"name":` + name + `,"fields":{"complete":{"booleanValue":false}}}}]`, benchmark.StateForecastOnly, false},
		"partial":  {200, `[{"found":{"name":` + name + `,"fields":{"complete":{"booleanValue":false},"ensembleFetchedAt":{"timestampValue":"2026-12-30T14:00:00Z"}}}}]`, benchmark.StatePartial, false},
		"complete": {200, `[{"found":{"name":` + name + `,"fields":{"complete":{"booleanValue":true}}}}]`, benchmark.StateComplete, false},
		"no field": {200, `[{"found":{"name":` + name + `}}]`, benchmark.StateNone, true},
		"refused":  {503, ``, benchmark.StateNone, true},
	} {
		s := newStore(t, func(w http.ResponseWriter, r *http.Request) {
			if raw, _ := io.ReadAll(r.Body); !strings.Contains(string(raw), `"ensembleFetchedAt"`) {
				t.Errorf("%s: asked %s, want ensembleFetchedAt read too", label, raw)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.answer))
		})
		got, err := s.State(context.Background(), "alta", "2026-12-30")
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: state %v, err %v", label, got, err)
		}
	}
}
