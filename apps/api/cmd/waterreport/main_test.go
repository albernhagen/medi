package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/digest/backfill"
	"medi/internal/digest/firestorebackfill"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/measuredwater"
	"medi/internal/measuredwater/firestorewater"
	"medi/internal/providers/openmeteo"
	"medi/internal/waterfactor"
	"medi/internal/waterfactor/firestorefactors"
	"medi/internal/weather"
)

const documents = "/v1/projects/demo-medi/databases/(default)/documents"

// fixed is the run's clock: the fit is 2026-10-17 to 2026-12-15, the held-out days 2026-12-16 to 12-29.
var fixed = time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC)

func clock() time.Time { return fixed }

// fakeFirestore keeps the documents the real adapters write, and answers the report's reads. Once sealed it
// counts every write as a mistake.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]json.RawMessage // path under documents: fields
	fail   string                     // a collection whose reads answer 503
	sealed bool
	writes int
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, documents), "/")
	name := "projects/demo-medi/databases/(default)/documents/"
	refused := func(p string) bool { return f.fail != "" && strings.HasPrefix(p, f.fail) }
	type fields struct {
		Name   string          `json:"name"`
		Fields json.RawMessage `json:"fields"`
	}
	switch {
	case path == ":batchGet":
		var ask struct{ Documents []string }
		_ = json.NewDecoder(r.Body).Decode(&ask)
		var out []map[string]any
		for _, full := range ask.Documents {
			p := strings.TrimPrefix(full, name)
			if refused(p) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if doc, ok := f.docs[p]; ok {
				out = append(out, map[string]any{"found": fields{full, doc}})
			} else {
				out = append(out, map[string]any{"missing": full})
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodGet && refused(path):
		w.WriteHeader(http.StatusServiceUnavailable)
	case r.Method == http.MethodGet && path == firestorefactors.Collection:
		var list []fields
		for p, doc := range f.docs {
			if strings.HasPrefix(p, path+"/") {
				list = append(list, fields{name + p, doc})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"documents": list})
	case r.Method == http.MethodGet:
		doc, ok := f.docs[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(fields{name + path, doc})
	case path == ":commit" && !f.sealed:
		var body struct{ Writes []struct{ Update fields } }
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, wr := range body.Writes {
			f.docs[strings.TrimPrefix(wr.Update.Name, name)] = wr.Update.Fields
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodPatch && !f.sealed:
		var doc fields
		_ = json.NewDecoder(r.Body).Decode(&doc)
		f.docs[path] = doc.Fields
		_, _ = w.Write([]byte(`{}`))
	default:
		f.writes++
		w.WriteHeader(http.StatusForbidden)
	}
}

func day(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// seed stores, through the adapters that write them in production, factors at two locations and the water
// for the first: 0.2 in a day measured; gfs 0.1 in from the backfill to 28 November and from the daily
// records after it. Rogers Pass gets factors only.
func seed(t *testing.T) (*fakeFirestore, string) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]json.RawMessage{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	factors := func(p waterfactor.Point, station string) waterfactor.Factors {
		return waterfactor.Factors{Point: p, Station: station, Network: "SNOTEL", From: "2026-10-31", To: "2026-12-29", ComputedAt: fixed}
	}
	must(firestorefactors.New(client).Apply(ctx, []waterfactor.Factors{
		factors(waterfactor.Point{LatE2: 3790, LonE2: -10771}, "713:CO:SNTL"),
		factors(waterfactor.Point{LatE2: 5130, LonE2: -11752}, "BC:2A06P"),
	}, nil))

	water := 0.2
	var measured []measuredwater.Day
	for d := day(t, "2026-10-17"); !d.After(day(t, "2026-12-29")); d = d.AddDate(0, 0, 1) {
		measured = append(measured, measuredwater.Day{Triplet: "713:CO:SNTL", Network: "SNOTEL", Date: d.Format(time.DateOnly), WaterIn: &water})
	}
	measured[0].WaterIn = nil // stored as missing
	must(firestorewater.New(client, clock).Put(ctx, measured))

	history := backfill.History{Key: "3790_-10771", WaterIn: map[string]map[int][]*float64{"gfs_seamless": {1: nil, 2: nil}}}
	right, wrong := 0.1, 9.0
	for d := day(t, "2026-10-17"); !d.After(day(t, "2026-11-28")); d = d.AddDate(0, 0, 1) {
		history.Dates = append(history.Dates, d.Format(time.DateOnly))
		history.WaterIn["gfs_seamless"][1] = append(history.WaterIn["gfs_seamless"][1], &right)
		history.WaterIn["gfs_seamless"][2] = append(history.WaterIn["gfs_seamless"][2], &wrong) // another lead
	}
	must(firestorebackfill.New(client, clock).Save(ctx, history))

	records := firestorerecords.New(client, clock)
	for d := day(t, "2026-11-28"); !d.After(day(t, "2026-12-28")); d = d.AddDate(0, 0, 1) {
		must(records.Put(ctx, forecastcheck.Record{Point: openmeteo.RoundedPoint{LatE2: 3790, LonE2: -10771}, IssueDate: d.Format(time.DateOnly),
			Models: map[string]forecastcheck.ModelDays{"GfsSeamless": {Water: map[int]float64{0: 9, 1: 0.1, 2: 9}}}}))
	}
	f.sealed = true
	return f, host
}

func runWith(host string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	getenv := func(k string) string { return map[string]string{"FIRESTORE_EMULATOR_HOST": host}[k] }
	code := run(args, getenv, &stdout, &stderr, clock)
	return code, stdout.String(), stderr.String()
}

// row is the cells of the report's first line that starts with these cells.
func row(t *testing.T, out string, start ...string) []string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		cells := strings.Fields(line)
		if len(cells) > len(start) && reflect.DeepEqual(cells[:len(start)], start) {
			return cells[len(start):]
		}
	}
	t.Fatalf("no line starts with %v in:\n%s", start, out)
	return nil
}

func TestTheReportComparesStoredWaterAndOnlyReadsFirestore(t *testing.T) {
	f, host := seed(t)
	hosts := map[string]bool{}
	old := http.DefaultTransport
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		hosts[r.URL.Host] = true
		if r.URL.Host != host {
			return nil, errors.New("no outside calls")
		}
		return old.RoundTrip(r)
	})
	defer func() { http.DefaultTransport = old }()

	code, out, logs := runWith(host, "-project", "demo-medi")
	if code != 0 || logs != "" {
		t.Fatalf("exit %d, stderr %q", code, logs)
	}
	if !strings.Contains(out, "fitted on 2026-10-17 to 2026-12-15, compared on 2026-12-16 to 2026-12-29") {
		t.Errorf("the days are missing in:\n%s", out)
	}
	// 59 fit days: 11.8 in measured, 5.9 forecast; 1 + 11.8/15.8 = 1.75. Held out: 2.8 against 1.4 and 2.45.
	if got, want := strings.Join(row(t, out, "713:CO:SNTL", "gfs_seamless"), " "),
		"37.90, -107.71 14 2.80 1.40 2.45 1.75 1.40 0.35 adjusted better"; got != want {
		t.Errorf("pair = %q, want %q", got, want)
	}
	if got, want := strings.Join(row(t, out, "BC:2A06P", "gfs_seamless"), " "), "51.30, -117.52 - - - - - - - no data"; got != want {
		t.Errorf("pair = %q, want %q", got, want)
	}
	if got, want := strings.Join(row(t, out, "gfs_seamless"), " "), "1 1.40 0.35 1 0 0 1 0"; got != want {
		t.Errorf("gfs = %q, want %q", got, want)
	}
	if got, want := strings.Join(row(t, out, "gem_seamless"), " "), "0 - - 0 0 0 2 0"; got != want {
		t.Errorf("gem = %q, want %q", got, want)
	}
	if got, want := strings.Join(row(t, out, "all", "models"), " "), "1 1.40 0.35 1 0 0 1 0"; got != want {
		t.Errorf("all = %q, want %q", got, want)
	}
	if f.writes != 0 {
		t.Errorf("%d writes", f.writes)
	}
	if len(hosts) != 1 || !hosts[host] {
		t.Errorf("called %v, want Firestore only", hosts)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTheCommandHasNoForecastOrStationClient(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range parsed.Imports {
			for _, banned := range []string{"medi/internal/providers", "medi/internal/weather", "medi/internal/location", "medi/internal/snowpack"} {
				if strings.HasPrefix(strings.Trim(i.Path.Value, `"`), banned) {
					t.Errorf("%s imports %s; the report reads only what is stored", name, i.Path.Value)
				}
			}
		}
	}
}

func TestAnUnreadableStoreExits1AndPrintsNoComparison(t *testing.T) {
	for collection, names := range map[string]string{
		firestorefactors.Collection:  "stored water factors",
		firestorewater.Collection:    "stored measured water of station",
		firestorerecords.Collection:  "daily forecast records",
		firestorebackfill.Collection: "backfilled history",
	} {
		f, host := seed(t)
		f.fail = collection
		code, out, logs := runWith(host, "-project", "demo-medi")
		if code != 1 || out != "" || !strings.Contains(logs, names) || !strings.Contains(logs, "503") {
			t.Errorf("%s: exit %d, out %q, stderr %q", collection, code, out, logs)
		}
	}
}

func TestNoStoredFactorsSaysSo(t *testing.T) {
	f, host := seed(t)
	f.docs = map[string]json.RawMessage{}
	code, out, _ := runWith(host, "-project", "demo-medi")
	if code != 0 || !strings.Contains(out, "nothing to compare") || strings.Contains(out, "By model") {
		t.Errorf("exit %d, out %q", code, out)
	}
}

func TestBadSettingsExit2(t *testing.T) {
	const emulator = "127.0.0.1:1"
	for name, tc := range map[string]struct {
		host string
		args []string
	}{
		"no project":                 {emulator, nil},
		"demo without the emulator":  {"", []string{"-project", "demo-medi"}},
		"real project with emulator": {emulator, []string{"-project", "medi-prod-1"}},
		"real project, no token":     {"", []string{"-project", "medi-prod-1"}},
		"extra argument":             {emulator, []string{"-project", "demo-medi", "x"}},
		"unknown flag":               {emulator, []string{"-nope"}},
	} {
		if code, out, logs := runWith(tc.host, tc.args...); code != 2 || out != "" || logs == "" {
			t.Errorf("%s: exit %d, out %q, stderr %q", name, code, out, logs)
		}
	}
	opts, err := options("medi-prod-1", "", "secret")
	if err != nil || opts.EmulatorHost != "" || opts.UserProject != "medi-prod-1" || opts.Tokens != firestorerest.StaticToken("secret") {
		t.Errorf("a real project with a token: %+v, %v", opts, err)
	}
}

func TestTheModelsMatchTheForecasts(t *testing.T) {
	if got, want := modelNames(), openmeteo.PreviousRunsModels(); !reflect.DeepEqual(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	for i, m := range weather.AllModels {
		if i >= len(models) || models[i].recordID != m.ID {
			t.Errorf("record ID %d is not %s", i, m.ID)
		}
	}
}
