package history

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/forecastcheck"
	"medi/internal/snowpack"
	"medi/internal/summary"
	"medi/internal/weather"
)

func ptr[T any](v T) *T { return &v }

const lat, lon = 37.8989, -107.7128

// fake is every port. Each map is what is stored; the counts are the reads made.
type fake struct {
	mu        sync.Mutex
	tiles     []avalanchehistory.MapTile
	records   []avalanchehistory.Record
	weather   map[string]map[string]forecastcheck.DayZero
	summaries map[string][]string // by point key
	station   *snowpack.StationHistory
	zone      string
	now       time.Time

	tileErr, recordErr, weatherErr, summaryErr, stationErr error
	stationWaits                                           chan struct{}
	reads, billed                                          int
	point                                                  [2]int64
}

// count adds one query and the document reads Firestore bills for it: at least one.
func (f *fake) count(documents int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.billed += max(1, documents)
}

func (f *fake) Tiles(_ context.Context, country string, latitude, longitude float64, from, to string) ([]avalanchehistory.MapTile, error) {
	var out []avalanchehistory.MapTile
	for _, t := range f.tiles {
		if t.ID() == avalanchehistory.TileID(country, latitude, longitude, t.Day) && t.Day >= from && t.Day <= to {
			out = append(out, t)
		}
	}
	f.count(len(out))
	return out, f.tileErr
}

func (f *fake) ZoneDays(_ context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error) {
	var out []avalanchehistory.Record
	for _, r := range f.records {
		if r.Country == country && r.CenterID == centerID && r.ZoneID == zoneID && r.ValidDay >= from && r.ValidDay <= to {
			out = append(out, r)
		}
	}
	f.count(len(out))
	return out, f.recordErr
}

func (f *fake) DaysZero(_ context.Context, latE2, lonE2 int64, from, to string) (map[string]map[string]forecastcheck.DayZero, error) {
	out := map[string]map[string]forecastcheck.DayZero{}
	for day, models := range f.weather {
		if day >= from && day <= to {
			out[day] = models
		}
	}
	f.count(len(out))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.point = [2]int64{latE2, lonE2}
	return out, f.weatherErr
}

func (f *fake) DatedDays(_ context.Context, at summary.Point, from, to string) ([]string, error) {
	out := slices.DeleteFunc(slices.Clone(f.summaries[summary.PointKey(at)]), func(d string) bool { return d < from || d > to })
	f.count(len(out))
	return out, f.summaryErr
}

func (f *fake) GetStationHistory(float64, float64, string, string) (*snowpack.StationHistory, error) {
	if f.stationWaits != nil {
		<-f.stationWaits
	}
	return f.station, f.stationErr
}

func (f *fake) GetTimezone(float64, float64) (string, error) {
	if f.zone == "" {
		return "America/Denver", nil
	}
	return f.zone, nil
}

func (f *fake) service() *Service {
	return NewService(f, f, f, f, f, slog.New(slog.DiscardHandler), func() time.Time { return f.now })
}

func (f *fake) get(t *testing.T, from, to string) *History {
	t.Helper()
	h, err := f.service().Get(context.Background(), lat, lon, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// tile is the test point's zone map of one day: the whole tile is one zone.
func tile(country, center, zone, day string) avalanchehistory.MapTile {
	return avalanchehistory.MapTile{Country: country, South: 37, West: -108, Day: day, Zones: []avalanchehistory.MapZone{{CenterID: center, ZoneID: zone,
		Outline: avalanchehistory.Outline{{{{-108, 37}, {-107, 37}, {-107, 38}, {-108, 38}, {-108, 37}}}}}}}
}

func record(country, center, zone, day string, level, hour int) avalanchehistory.Record {
	band := avalanchehistory.Band{Level: level, Given: fmt.Sprint(level)}
	valid, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return avalanchehistory.Record{Country: country, CenterID: center, ZoneID: zone, ValidDay: day, IssuedAt: valid.Add(time.Duration(hour) * time.Hour),
		Danger: []avalanchehistory.DangerDay{{Date: "", Upper: avalanchehistory.Band{Level: 5}}, {Date: day, Upper: band, Middle: band, Lower: band}}}
}

func TestGet_GivenStoredParts_ThenOneEntryPerDayWithEach(t *testing.T) {
	f := &fake{
		tiles: []avalanchehistory.MapTile{tile("US", "CAIC", "2720", "2026-12-07"), tile("US", "CAIC", "2720", "2026-12-08")},
		// Issued twice for the 7th: the later one counts, in whatever order they come.
		records:   []avalanchehistory.Record{record("US", "CAIC", "2720", "2026-12-07", 3, 12), record("US", "CAIC", "2720", "2026-12-07", 2, -1)},
		weather:   map[string]map[string]forecastcheck.DayZero{"2026-12-08": {weather.ModelGfsSeamless: {SnowIn: ptr(4.0)}}},
		summaries: map[string][]string{"3790_-10771": {"2026-12-06", "2026-12-07"}, "3790_-10772": {"2026-12-08"}},
		station: &snowpack.StationHistory{Station: snowpack.Station{Name: "Red Mountain Pass"},
			Days: []snowpack.HistoryDay{{Date: "2026-12-06"}, {Date: "2026-12-07", DepthIn: ptr(0.0)}, {Date: "2026-12-08"}}},
	}
	h := f.get(t, "2026-12-06", "2026-12-08")
	if len(h.Days) != 3 || h.TimeZone != "America/Denver" || h.StationStatus != StationOK || h.Station.Station.Name != "Red Mountain Pass" {
		t.Fatalf("history = %+v", h)
	}
	if f.point != [2]int64{3790, -10771} {
		t.Errorf("asked the weather of %v, want the rounded point", f.point)
	}
	before, first, second := h.Days[0], h.Days[1], h.Days[2]
	if before.Date != "2026-12-06" || before.Avalanche != nil || before.Weather != nil || before.Station != nil || !before.HasSummary {
		t.Errorf("a day with only a summary = %+v", before)
	}
	if first.Avalanche == nil || first.Avalanche.Highest() != 3 || first.Weather != nil || first.Station == nil || *first.Station.DepthIn != 0 || !first.HasSummary {
		t.Errorf("the 7th = %+v", first)
	}
	// Its zone is known but no forecast is stored: that is not Low.
	if second.Avalanche != nil || second.Weather == nil || second.Weather.SnowIn.Mean != 4 || second.Station != nil || second.HasSummary {
		t.Errorf("the 8th = %+v", second)
	}
	if h.Season.DangerDays != [5]int{0, 0, 1, 0, 0} {
		t.Errorf("season = %+v", h.Season)
	}
}

func TestGet_GivenZonesRegroupedFromDayToDay_ThenEachDaysDangerIsItsOwnZones(t *testing.T) {
	f := &fake{
		// No map on the 9th: the zone that day is not known, so its record is not used.
		tiles: []avalanchehistory.MapTile{tile("US", "CAIC", "1", "2026-12-07"), tile("US", "CAIC", "1", "2026-12-08"), tile("US", "CAIC", "1", "2026-12-10"),
			tile("US", "CAIC", "2", "2026-12-11")},
	}
	for i, day := range []string{"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11"} {
		f.records = append(f.records, record("US", "CAIC", "1", day, 1, i), record("US", "CAIC", "2", day, 4, i))
	}
	var got []int
	for _, d := range f.get(t, "2026-12-07", "2026-12-11").Days {
		got = append(got, d.Avalanche.Highest())
	}
	if want := []int{1, 1, 0, 1, 4}; !slices.Equal(got, want) {
		t.Errorf("levels = %v, want %v", got, want)
	}
}

func TestGet_LooksThePointUpAsTheLiveForecastDoes(t *testing.T) {
	both := []avalanchehistory.MapTile{tile("US", "NWAC", "1", "2026-12-07"), tile("CA", "avalanche-canada", "a", "2026-12-07"), tile("US", "NWAC", "1", "2026-12-08")}
	records := []avalanchehistory.Record{record("US", "NWAC", "1", "2026-12-07", 2, 1), record("CA", "avalanche-canada", "a", "2026-12-07", 4, 1),
		record("US", "NWAC", "1", "2026-12-08", 2, 1)}
	for zone, want := range map[string][]int{"America/Vancouver": {4, 2}, "America/Los_Angeles": {2, 2}} {
		h := (&fake{tiles: both, records: records, zone: zone}).get(t, "2026-12-07", "2026-12-08")
		if got := []int{h.Days[0].Avalanche.Highest(), h.Days[1].Avalanche.Highest()}; !slices.Equal(got, want) {
			t.Errorf("%s: levels = %v, want %v", zone, got, want)
		}
	}
}

func TestGet_GivenASeason_ThenFewReads(t *testing.T) {
	f := &fake{}
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i := range MaxDays {
		day := start.AddDate(0, 0, i).Format(time.DateOnly)
		f.tiles = append(f.tiles, tile("US", "CAIC", "1", day))
		f.records = append(f.records, record("US", "CAIC", "1", day, 1+i%5, 1))
	}
	h := f.get(t, "2026-10-01", "2027-06-07")
	if len(h.Days) != MaxDays || h.Season.DangerDays != [5]int{50, 50, 50, 50, 50} {
		t.Errorf("%d days, season %+v", len(h.Days), h.Season)
	}
	// 13 spans each for the maps, the forecasts and the weather, and one for the summaries.
	if f.reads != 40 {
		t.Errorf("%d queries, want 40", f.reads)
	}
}

func TestGet_GivenTheZoneChangesDaily_ThenAtMostFiveReadsADay(t *testing.T) {
	f := &fake{zone: "America/Vancouver", weather: map[string]map[string]forecastcheck.DayZero{}, summaries: map[string][]string{}}
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for i := range MaxDays {
		day, zone := start.AddDate(0, 0, i).Format(time.DateOnly), fmt.Sprint("zone-", i)
		f.tiles = append(f.tiles, tile("CA", "avalanche-canada", zone, day), tile("US", "NWAC", "1", day))
		f.records = append(f.records, record("CA", "avalanche-canada", zone, day, 3, 1))
		f.weather[day] = map[string]forecastcheck.DayZero{weather.ModelGfsSeamless: {SnowIn: ptr(1.0)}}
		f.summaries["3790_-10771"] = append(f.summaries["3790_-10771"], day)
	}
	h := f.get(t, "2026-10-01", "2027-06-07")
	if h.Season.DangerDays[2] != MaxDays || slices.ContainsFunc(h.Days, func(d Day) bool { return !d.HasSummary }) {
		t.Errorf("season %+v, want every day's danger and summary", h.Season)
	}
	// 13 spans for each country's maps and for the weather, one query a day for the forecasts, one for the summaries.
	if f.reads != 290 || f.billed > 5*MaxDays {
		t.Errorf("%d queries and %d document reads, want 290 and at most %d", f.reads, f.billed, 5*MaxDays)
	}
	// One day alone, with nothing stored, costs no more a day.
	if empty := (&fake{zone: "America/Vancouver"}); empty.get(t, "2026-12-07", "2026-12-07") == nil || empty.billed > 5 {
		t.Errorf("one empty day costs %d document reads, want at most 5", empty.billed)
	}
}

// A summary kept on a day with no zone map is found, whatever range is asked and whichever zones it reaches.
func TestGet_GivenASummaryOnADayWithNoZoneMap_ThenItIsFoundInEveryRange(t *testing.T) {
	f := &fake{tiles: []avalanchehistory.MapTile{tile("US", "CAIC", "2747", "2026-12-12")}, summaries: map[string][]string{"3790_-10771": {"2026-12-10"}}}
	for _, to := range []string{"2026-12-10", "2026-12-12"} {
		h := f.get(t, "2026-12-10", to)
		for i, d := range h.Days {
			if d.HasSummary != (i == 0) {
				t.Errorf("to %s: hasSummary on %s = %v", to, d.Date, d.HasSummary)
			}
		}
	}
}

func TestGet_GivenBadInput_ThenAnErrorWithoutARead(t *testing.T) {
	f := &fake{}
	for name, tc := range map[string]struct {
		lat, lon float64
		from, to string
		want     error
	}{
		"latitude":     {91, 0, "2026-12-01", "2026-12-02", ErrInvalidPoint},
		"longitude":    {0, math.NaN(), "2026-12-01", "2026-12-02", ErrInvalidPoint},
		"not a date":   {lat, lon, "2026-12-01", "2026-12-32", ErrInvalidRange},
		"out of order": {lat, lon, "2026-12-02", "2026-12-01", ErrInvalidRange},
		"251 days":     {lat, lon, "2026-10-01", "2027-06-08", ErrInvalidRange},
	} {
		if _, err := f.service().Get(context.Background(), tc.lat, tc.lon, tc.from, tc.to); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if f.reads != 0 {
		t.Errorf("%d reads, want none", f.reads)
	}
}

func TestGet_GivenTheDaysReadsAreUsedUp_ThenNoReadUntilTheNextDay(t *testing.T) {
	f := &fake{now: time.Date(2026, 12, 7, 23, 0, 0, 0, time.UTC)}
	s := f.service()
	season := func() error {
		_, err := s.Get(context.Background(), lat, lon, "2026-10-01", "2027-06-07")
		return err
	}
	for range DailyDayCap / MaxDays {
		if err := season(); err != nil {
			t.Fatal(err)
		}
	}
	before := f.reads
	if err := season(); !errors.Is(err, ErrDailyCap) || f.reads != before {
		t.Errorf("over the cap: err = %v after %d more reads", err, f.reads-before)
	}
	f.now = f.now.Add(time.Hour)
	if err := season(); err != nil {
		t.Errorf("the next UTC day: %v", err)
	}
}

func TestGet_GivenAStoredPartCantBeRead_ThenAnError(t *testing.T) {
	broken := errors.New("firestore answered 503")
	for name, f := range map[string]*fake{"tiles": {tileErr: broken}, "weather": {weatherErr: broken}, "summaries": {summaryErr: broken},
		"records": {recordErr: broken, tiles: []avalanchehistory.MapTile{tile("US", "CAIC", "1", "2026-12-07")}}} {
		// An answer without them would read as a day with nothing stored.
		if h, err := f.service().Get(context.Background(), lat, lon, "2026-12-07", "2026-12-07"); !errors.Is(err, broken) {
			t.Errorf("%s: %+v, %v", name, h, err)
		}
	}
}

func TestGet_GivenNoStationDays_ThenTheRestAndTheReason(t *testing.T) {
	slow := make(chan struct{})
	defer close(slow)
	for want, f := range map[StationStatus]*fake{StationNone: {stationErr: snowpack.ErrNoHistoryStation}, StationFailed: {stationErr: errors.New("503")},
		StationFailed + " when slow": {stationWaits: slow}} {
		s := f.service()
		s.stationWait = 10 * time.Millisecond
		h, err := s.Get(context.Background(), lat, lon, "2026-12-07", "2026-12-07")
		if err != nil || h.Station != nil || len(h.Days) != 1 {
			t.Fatalf("%s: %+v, %v", want, h, err)
		}
		if f.stationWaits != nil {
			want = StationFailed
		}
		if h.StationStatus != want {
			t.Errorf("status = %s, want %s", h.StationStatus, want)
		}
	}
}

func TestAcrossModels(t *testing.T) {
	day := func(gust *float64, from *int) forecastcheck.DayZero {
		return forecastcheck.DayZero{WaterIn: ptr(0.0), DayWeather: weather.DayWeather{GustMph: gust, WindFromDeg: from}}
	}
	got := acrossModels(map[string]forecastcheck.DayZero{
		weather.ModelGfsSeamless: day(ptr(40.0), ptr(350)), weather.ModelIconSeamless: day(ptr(20.0), ptr(20)),
		weather.ModelEcmwIfs:      day(nil, nil),
		weather.ModelNcepAigfs025: day(ptr(900.0), ptr(180)), // left out of every mean on the site
		"NoSuchModel":             day(ptr(900.0), ptr(180)),
	})
	want := &DayWeather{GustMph: &Spread{Mean: 30, Min: 20, Max: 40, Models: 2}, WaterIn: &Spread{Models: 3}, WindFrom: &Direction{Mean: ptr(5), Within: 15, Models: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v %+v, want %+v", got, got.WindFrom, want)
	}
	if got := acrossModels(map[string]forecastcheck.DayZero{weather.ModelGfsSeamless: {}}); got != nil {
		t.Errorf("no values = %+v, want nil", got)
	}
	opposite := acrossModels(map[string]forecastcheck.DayZero{weather.ModelGfsSeamless: day(nil, ptr(0)), weather.ModelIconSeamless: day(nil, ptr(180))})
	if d := opposite.WindFrom; d == nil || d.Mean != nil || d.Within != 180 || d.Models != 2 {
		t.Errorf("opposite winds = %+v", d)
	}
}
