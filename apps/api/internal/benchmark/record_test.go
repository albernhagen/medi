package benchmark

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeForecasts struct {
	asked  []string
	answer func(site Site) (Fetched, error)
}

func (f *fakeForecasts) Fetch(site Site) (Fetched, error) {
	f.asked = append(f.asked, site.ID)
	return f.answer(site)
}

type fakeStore struct {
	states  map[string]State
	err     error
	records []Record
}

func (f *fakeStore) State(_ context.Context, siteID, issueDate string) (State, error) {
	return f.states[siteID+" "+issueDate], f.err
}

func (f *fakeStore) Put(_ context.Context, r Record) error {
	f.records = append(f.records, r)
	return nil
}

func validSite(id string) Site {
	return Site{ID: id, Name: id, Latitude: 40, Longitude: -110, ElevationMeters: 2000, TimeZone: "America/Denver",
		Stations: []Station{{Network: NetworkSNOTEL, ID: "713:CO:SNTL"}}}
}

// now is 23:30 on March 6, 2027 in Denver and March 7 in UTC. The clocks change on March 14.
var now = time.Date(2027, 3, 7, 6, 30, 0, 0, time.UTC)

func whole() Fetched {
	v := 1.0
	day := ModelDay{WaterIn: &v}
	return Fetched{FetchedAt: now, EnsembleFetchedAt: now,
		Models: map[string]map[string]ModelDay{"Gfs": {"2027-03-05": day, "2027-03-06": day, "2027-03-15": day,
			"2027-03-20": day, "2027-03-21": day}},
		Ensembles: map[string]map[string]EnsembleDay{"GfsEnsemble": {"2027-03-07": {WaterIn: []float64{1}}}}}
}

func record(t *testing.T, store *fakeStore, answer func(Site) (Fetched, error), ids ...string) (Report, *fakeForecasts) {
	t.Helper()
	forecasts := &fakeForecasts{answer: answer}
	var sites []Site
	for _, id := range ids {
		sites = append(sites, validSite(id))
	}
	report, err := NewRecorder(forecasts, store, slog.New(slog.DiscardHandler), func() time.Time { return now }).Run(context.Background(), sites)
	if err != nil {
		t.Fatal(err)
	}
	return report, forecasts
}

func TestRun_StoresDaysByDaysAheadOfTheSitesLocalDate(t *testing.T) {
	store := &fakeStore{}
	report, _ := record(t, store, func(Site) (Fetched, error) { return whole(), nil }, "alta")
	if report != (Report{Sites: 1, Written: 1}) || len(store.records) != 1 {
		t.Fatalf("report %+v, %d records", report, len(store.records))
	}
	r := store.records[0]
	if r.IssueDate != "2027-03-06" || !r.Complete {
		t.Errorf("issue date %s, complete %v", r.IssueDate, r.Complete)
	}
	var days []int
	for ahead := range 20 {
		if _, ok := r.Models["Gfs"][ahead]; ok {
			days = append(days, ahead)
		}
	}
	// Yesterday and day 15 are left out; day 9 is past the clock change.
	if !reflect.DeepEqual(days, []int{0, 9, 14}) || len(r.Models["Gfs"]) != 3 {
		t.Errorf("days = %v, want 0, 9 and 14", days)
	}
	if _, ok := r.Ensembles["GfsEnsemble"][1]; !ok {
		t.Errorf("ensembles = %+v, want day 1", r.Ensembles)
	}
}

func TestRun_ASiteIsFetchedOnlyWithoutACompleteRecord(t *testing.T) {
	store := &fakeStore{states: map[string]State{"done 2027-03-06": StateComplete, "part 2027-03-06": StatePartial, "forecast 2027-03-06": StateForecastOnly, "old 2027-03-05": StateComplete}}
	report, forecasts := record(t, store, func(Site) (Fetched, error) { return whole(), nil }, "done", "part", "forecast", "old")
	if !reflect.DeepEqual(forecasts.asked, []string{"part", "forecast", "old"}) || report != (Report{Sites: 4, Written: 3, Kept: 1}) {
		t.Errorf("asked %v, report %+v", forecasts.asked, report)
	}
}

func TestRun_AMissingEnsemble(t *testing.T) {
	noEnsemble := func(Site) (Fetched, error) {
		f := whole()
		f.Ensembles, f.EnsembleFetchedAt = nil, time.Time{}
		return f, errors.New("ensemble: 502")
	}
	yesterdays := func(Site) (Fetched, error) {
		f := whole()
		f.EnsembleFetchedAt = now.Add(-24 * time.Hour)
		return f, nil
	}
	for name, answer := range map[string]func(Site) (Fetched, error){"failed": noEnsemble, "from yesterday": yesterdays} {
		store := &fakeStore{states: map[string]State{"part 2027-03-06": StateForecastOnly}}
		report, _ := record(t, store, answer, "new", "part")
		// The new site keeps its forecast; the partial record is not replaced by a later partial one.
		if report != (Report{Sites: 2, Partial: 1, Failed: 1}) || len(store.records) != 1 {
			t.Fatalf("%s: report %+v, %d records", name, report, len(store.records))
		}
		if r := store.records[0]; r.Site.ID != "new" || r.Complete || len(r.Models) != 1 || len(r.Ensembles) != 0 {
			t.Errorf("%s: record %+v", name, r)
		}
	}
}

func TestRun_SomeEnsemblesMissing(t *testing.T) {
	some := func(Site) (Fetched, error) { return whole(), errors.New("ensemble: no GemEnsemble") }
	store := &fakeStore{states: map[string]State{"forecast 2027-03-06": StateForecastOnly, "part 2027-03-06": StatePartial}}
	report, forecasts := record(t, store, some, "new", "forecast", "part")
	// What arrived is stored, also over a record with no ensemble, but not over one that has some.
	if report != (Report{Sites: 3, Partial: 2, Failed: 1}) || len(forecasts.asked) != 3 || len(store.records) != 2 {
		t.Fatalf("report %+v, asked %v, %d records", report, forecasts.asked, len(store.records))
	}
	for i, id := range []string{"new", "forecast"} {
		if r := store.records[i]; r.Site.ID != id || r.Complete || len(r.Ensembles) != 1 || !r.EnsembleFetchedAt.Equal(now) {
			t.Errorf("record %d = %+v, want %s incomplete with its one ensemble", i, r, id)
		}
	}
}

func TestRun_NothingIsStoredWithoutTodaysForecast(t *testing.T) {
	for name, answer := range map[string]func(Site) (Fetched, error){
		"fetch failed": func(Site) (Fetched, error) { return Fetched{}, errors.New("forecast: 502") },
		"yesterday's":  func(Site) (Fetched, error) { f := whole(); f.FetchedAt = now.Add(-24 * time.Hour); return f, nil },
		"no usable days": func(Site) (Fetched, error) {
			f := whole()
			f.Models = map[string]map[string]ModelDay{"Gfs": {}}
			return f, nil
		},
	} {
		store := &fakeStore{}
		report, forecasts := record(t, store, answer, "a", "b")
		if report != (Report{Sites: 2, Failed: 2}) || len(store.records) != 0 || len(forecasts.asked) != 2 {
			t.Errorf("%s: report %+v, %d records, asked %v", name, report, len(store.records), forecasts.asked)
		}
	}
}

func TestRun_AfterTheDailyLimitNothingIsFetched(t *testing.T) {
	store := &fakeStore{states: map[string]State{"done 2027-03-06": StateComplete}}
	report, forecasts := record(t, store, func(Site) (Fetched, error) { return Fetched{}, ErrDailyLimit }, "a", "done", "b")
	if len(forecasts.asked) != 1 || report != (Report{Sites: 3, Kept: 1, Failed: 2}) {
		t.Errorf("asked %v, report %+v", forecasts.asked, report)
	}
}

func TestRun_AStoreThatCannotBeReadMeansNoFetch(t *testing.T) {
	report, forecasts := record(t, &fakeStore{err: errors.New("firestore answered 503")}, nil, "a")
	if len(forecasts.asked) != 0 || report != (Report{Sites: 1, Failed: 1}) {
		t.Errorf("asked %v, report %+v", forecasts.asked, report)
	}
}

func TestCheckSites(t *testing.T) {
	if err := CheckSites([]Site{validSite("a"), validSite("b")}); err != nil {
		t.Errorf("two valid sites: %v", err)
	}
	for want, change := range map[string]func(*Site){
		"id":        func(s *Site) { s.ID = "Red/Mountain" },
		"no name":   func(s *Site) { s.Name = "" },
		"latitude":  func(s *Site) { s.Latitude = 0 },
		"longitude": func(s *Site) { s.Longitude = -200 },
		"elevation": func(s *Site) { s.ElevationMeters = 0 },
		"no time":   func(s *Site) { s.TimeZone = "" },
		"time zone": func(s *Site) { s.TimeZone = "Denver" },
		"station":   func(s *Site) { s.Stations = nil },
		"triplet":   func(s *Site) { s.Stations = []Station{{Network: NetworkSNOTEL, ID: "713"}} },
		"network":   func(s *Site) { s.Stations = []Station{{Network: "NOAA", ID: "2A34P"}} },
	} {
		s := validSite("a")
		change(&s)
		if err := CheckSites([]Site{s}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", want, err)
		}
	}
	var many []Site
	for _, id := range strings.Split("a b c d e f g", " ") {
		many = append(many, validSite(id))
	}
	for name, sites := range map[string][]Site{"none": nil, "twice": {validSite("a"), validSite("a")}, "too many": many} {
		if CheckSites(sites) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
