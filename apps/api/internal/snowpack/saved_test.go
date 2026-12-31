package snowpack

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

// memorySaved is a StationWaterStore in memory, keyed by network, station and date.
type memorySaved struct {
	mu      sync.Mutex
	days    map[string]DailyReading
	err     error
	queries []string
	writes  int
}

func newMemorySaved() *memorySaved { return &memorySaved{days: map[string]DailyReading{}} }

func (m *memorySaved) Range(_ context.Context, network, stationID, from, to string) ([]DailyReading, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queries = append(m.queries, stationID+" "+from+" "+to)
	if m.err != nil {
		return nil, m.err
	}
	var out []DailyReading
	for key, d := range m.days {
		if key == network+"_"+stationID+"_"+d.Date && d.Date >= from && d.Date <= to {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (m *memorySaved) Put(_ context.Context, network, stationID string, readings []DailyReading) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range readings {
		m.days[network+"_"+stationID+"_"+r.Date] = r
		m.writes++
	}
	return nil
}

// fill saves mm for every day from one date to another.
func (m *memorySaved) fill(stationID, from, to string, mm float64) {
	end, _ := time.Parse(dateLayout, to)
	for d, _ := time.Parse(dateLayout, from); !d.After(end); d = d.AddDate(0, 0, 1) {
		_ = m.Put(context.Background(), SavedNetworkAB, stationID, []DailyReading{{Date: d.Format(dateLayout), WaterMM: mm}})
	}
}

// fakeRecent is a network that publishes only its last days.
type fakeRecent struct {
	mu       sync.Mutex
	stations []NetworkStation
	listErr  error
	readings map[string][]DailyReading
	errs     map[string]error
	calls    []string
}

func (f *fakeRecent) Stations() ([]NetworkStation, error) { return f.stations, f.listErr }

func (f *fakeRecent) RecentReadings(ctx context.Context, id string) ([]DailyReading, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("no time limit")
	}
	return f.readings[id], f.errs[id]
}

// saveNow is 05:30 on 2026-12-30, Mountain Standard Time.
var saveNow = time.Date(2026, 12, 30, 12, 30, 0, 0, time.UTC)

func readAt(date, clock string, mm float64) DailyReading {
	at, err := time.ParseInLocation(dateLayout+" 15:04", date+" "+clock, abDayZone)
	if err != nil {
		panic(err)
	}
	return DailyReading{Date: date, WaterMM: mm, ReadAt: at}
}

func save(t *testing.T, source *fakeRecent, store *memorySaved) SaveReport {
	t.Helper()
	r, err := SaveRecentWater(context.Background(), source, store, saveNow, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSaveRecentWater_SavesEachDayWithAReadingAndSkipsTheRest(t *testing.T) {
	// December 27 has no reading. December 24 is before the last days and December 31 is not here yet.
	days := []DailyReading{
		readAt("2026-12-26", "23:45", 172), readAt("2026-12-28", "23:45", 176),
		readAt("2026-12-29", "23:45", 179), readAt("2026-12-30", "05:15", 0),
	}
	source := &fakeRecent{stations: []NetworkStation{sunshine, skoki}, readings: map[string][]DailyReading{
		"05BB803": append([]DailyReading{readAt("2026-12-24", "23:45", 160), readAt("2026-12-31", "00:15", 180)}, days...),
		"05CA805": {readAt("2026-12-29", "23:45", 114)},
	}}
	store := newMemorySaved()
	if r := save(t, source, store); r != (SaveReport{Stations: 2, DaysSaved: 5}) {
		t.Errorf("report = %+v", r)
	}
	got, _ := store.Range(context.Background(), "AB", "05BB803", "2026-01-01", "2027-12-31")
	if !reflect.DeepEqual(got, days) {
		t.Errorf("saved %v, want %v: nothing for December 27, and a measured 0 kept", got, days)
	}
	if len(store.days) != 5 || store.days["AB_05CA805_2026-12-29"].WaterMM != 114 {
		t.Errorf("saved = %v", store.days)
	}
}

func TestSaveRecentWater_ReplacesADayOnlyWithANewerOrCorrectedReading(t *testing.T) {
	saved := readAt("2026-12-29", "21:45", 179)
	for name, tt := range map[string]struct {
		now  []DailyReading
		want DailyReading
	}{
		"a newer reading":              {[]DailyReading{readAt("2026-12-29", "23:45", 181)}, readAt("2026-12-29", "23:45", 181)},
		"a corrected reading":          {[]DailyReading{readAt("2026-12-29", "21:45", 178)}, readAt("2026-12-29", "21:45", 178)},
		"an older reading":             {[]DailyReading{readAt("2026-12-29", "12:00", 170)}, saved},
		"the same reading":             {[]DailyReading{saved}, saved},
		"no reading that day any more": {[]DailyReading{readAt("2026-12-28", "23:45", 176)}, saved},
		"no reading at all":            {nil, saved},
	} {
		t.Run(name, func(t *testing.T) {
			store := newMemorySaved()
			_ = store.Put(context.Background(), "AB", "05BB803", []DailyReading{saved})
			save(t, &fakeRecent{stations: []NetworkStation{sunshine}, readings: map[string][]DailyReading{"05BB803": tt.now}}, store)
			if got := store.days["AB_05BB803_2026-12-29"]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("saved = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSaveRecentWater_ARerunWithNothingNewWritesNothing(t *testing.T) {
	source := &fakeRecent{stations: []NetworkStation{sunshine}, readings: map[string][]DailyReading{"05BB803": {readAt("2026-12-29", "23:45", 179)}}}
	store := newMemorySaved()
	save(t, source, store)
	save(t, source, store)
	if store.writes != 1 {
		t.Errorf("writes = %d, want 1", store.writes)
	}
}

func TestSaveRecentWater_OneStationsFailureLeavesTheOthers(t *testing.T) {
	source := &fakeRecent{stations: []NetworkStation{sunshine, skoki},
		readings: map[string][]DailyReading{"05CA805": {readAt("2026-12-29", "23:45", 114)}},
		errs:     map[string]error{"05BB803": errors.New("status 503")}}
	store := newMemorySaved()
	if r := save(t, source, store); r != (SaveReport{Stations: 2, DaysSaved: 1, Failed: 1}) {
		t.Errorf("report = %+v", r)
	}
	// Saved days that can't be read could be newer than the file's, so nothing is written over them.
	store = newMemorySaved()
	store.err = errors.New("firestore answered 503")
	if r := save(t, source, store); r.Failed != 2 || store.writes != 0 {
		t.Errorf("report = %+v, writes %d; want both stations failed and nothing written", r, store.writes)
	}
	source.listErr = errors.New("bad data file")
	if _, err := SaveRecentWater(context.Background(), source, store, saveNow, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("want an error with no station list")
	}
}

func TestSaveRecentWater_AsksAtMost20StationsOnceEach(t *testing.T) {
	source := &fakeRecent{}
	for i := range 23 {
		source.stations = append(source.stations, NetworkStation{ID: fmt.Sprintf("05BB%03d", i)})
	}
	if r := save(t, source, newMemorySaved()); r.Stations != 20 || r.Left != 3 {
		t.Errorf("report = %+v, want 20 asked and 3 left", r)
	}
	if len(source.calls) != 20 {
		t.Errorf("calls = %d, want 20", len(source.calls))
	}
}

// savedService is the season service near Banff over Alberta's Sunshine Village, with past seasons to
// 2024-25 as in the data file, the given last days and the saved days. now is a pointer so a test can move it.
func savedService(now *time.Time, live []WaterValue, saved StationWaterStore) SeasonService {
	var record []WaterValue
	for _, v := range sunshineRecord() {
		if v.Date < "2025-10-01" {
			record = append(record, v)
		}
	}
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, history: map[string][]WaterValue{"05BB803": append(record, live...)}}
	return NewSeasonServiceWithNetworks(fakeLister{}, NewSNOTELNormals(&fakeNormalsProvider{}), nil, ab, saved,
		slog.New(slog.DiscardHandler), func() time.Time { return *now })
}

func seasonWater(s *SnowSeason, date string) *float64 {
	for _, d := range s.Days {
		if d.Date == date {
			return d.WaterIn
		}
	}
	return nil
}

func TestGetSnowSeason_FillsThisSeasonFromTheSavedDaysWithTheLiveDaysOnTop(t *testing.T) {
	now := time.Date(2027, 1, 20, 18, 0, 0, 0, time.UTC)
	saved := newMemorySaved()
	saved.fill("05BB803", "2026-12-30", "2027-01-16", 254)
	delete(saved.days, "AB_05BB803_2027-01-05")
	saved.fill("05CA805", "2027-01-05", "2027-01-05", 900) // another station's day
	live := []WaterValue{{Date: "2027-01-16", WaterIn: 11}, {Date: "2027-01-20", WaterIn: 12}}
	got, err := savedService(&now, live, saved).GetSnowSeason(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	for date, want := range map[string]float64{"2026-12-30": 10, "2027-01-15": 10, "2027-01-16": 11, "2027-01-20": 12} {
		if w := seasonWater(got, date); w == nil || *w != want {
			t.Errorf("%s = %v, want %v", date, w, want)
		}
	}
	for _, date := range []string{"2026-12-29", "2027-01-05", "2027-01-17"} {
		if w := seasonWater(got, date); w != nil {
			t.Errorf("%s = %v, want missing", date, *w)
		}
	}
	if want := []string{"05BB803 2026-10-01 2027-09-30"}; !reflect.DeepEqual(saved.queries, want) {
		t.Errorf("queries = %v, want one for the season", saved.queries)
	}
}

func TestGetSnowpackSummary_ReadsNoSavedDaysInTheFirstSeason(t *testing.T) {
	now := time.Date(2027, 1, 20, 18, 0, 0, 0, time.UTC)
	saved := newMemorySaved()
	if _, err := savedService(&now, []WaterValue{{Date: "2027-01-20", WaterIn: 12}}, saved).GetSnowpackSummary(banffLat, banffLon); err != nil {
		t.Fatal(err)
	}
	if len(saved.queries) != 0 {
		t.Errorf("queries = %v, want none", saved.queries)
	}
}

func TestGetSnowSeason_WhenTheSavedDaysCantBeRead_ThenAnswersWithTheLiveDaysAndTriesAgainSoon(t *testing.T) {
	now := time.Date(2027, 1, 20, 18, 0, 0, 0, time.UTC)
	saved := newMemorySaved()
	saved.fill("05BB803", "2026-12-30", "2027-01-16", 254)
	saved.err = errors.New("firestore answered 503")
	svc := savedService(&now, []WaterValue{{Date: "2027-01-20", WaterIn: 12}}, saved)
	got, err := svc.GetSnowSeason(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	if w := seasonWater(got, "2027-01-20"); w == nil || *w != 12 {
		t.Errorf("the live day = %v, want 12", w)
	}
	if w := seasonWater(got, "2027-01-10"); w != nil {
		t.Errorf("January 10 = %v, want missing", *w)
	}
	// The short answer is not kept for the usual 6 hours.
	saved.err = nil
	now = now.Add(retryTTL)
	if got, err = svc.GetSnowSeason(banffLat, banffLon); err != nil {
		t.Fatal(err)
	}
	if w := seasonWater(got, "2027-01-10"); w == nil || *w != 10 {
		t.Errorf("January 10 after a minute = %v, want 10", w)
	}
}

func TestGetSnowSeason_ACompleteSavedSeasonCountsAsAPastSeason(t *testing.T) {
	now := time.Date(2027, 12, 29, 18, 0, 0, 0, time.UTC)
	live := []WaterValue{{Date: "2027-12-29", WaterIn: 8}}
	for name, tt := range map[string]struct {
		from   string
		listed bool
		years  int
	}{
		// From March 16 to September 30 is 199 days, one short.
		"complete": {"2026-12-29", true, 38},
		"short":    {"2027-03-16", false, 37},
	} {
		t.Run(name, func(t *testing.T) {
			saved := newMemorySaved()
			saved.fill("05BB803", tt.from, "2027-09-30", 254)
			got, err := savedService(&now, live, saved).GetSnowSeason(banffLat, banffLon)
			if err != nil {
				t.Fatal(err)
			}
			newest := got.PastSeasons[0]
			if (newest.Season == 2027) != tt.listed {
				t.Errorf("newest past season = %d, want 2026-27 listed: %v", newest.Season, tt.listed)
			}
			if tt.listed && newest.PeakIn != 10 {
				t.Errorf("2026-27 peak = %v, want 10", newest.PeakIn)
			}
			if y := got.Summary.Normal.Years; y == nil || *y != tt.years {
				t.Errorf("the normal covers %v years, want %d", *y, tt.years)
			}
		})
	}
}
