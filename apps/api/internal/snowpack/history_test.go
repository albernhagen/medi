package snowpack

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// historyNow is 12:00 on 2026-12-29 at UTC-8, the zone SNOTEL's and British Columbia's stations here use.
var historyNow = time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)

// fakeHistory is AWDB serving each station's whole record, cut to the dates asked for. It logs each call as
// "713 2026-12-01 2026-12-29".
type fakeHistory struct {
	mu    sync.Mutex
	data  map[string][]snotel.StationData
	errs  map[string]error
	calls []string
}

func (f *fakeHistory) GetDailyData(triplet string, elements []string, begin, end string) ([]snotel.StationData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _, _ := strings.Cut(triplet, ":")
	f.calls = append(f.calls, id+" "+begin+" "+end)
	if err := f.errs[triplet]; err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(elements, []string{"SNWD", "WTEQ", "TMAX", "TMIN"}) {
		return nil, fmt.Errorf("unexpected elements %v", elements)
	}
	var out []snotel.StationData
	for _, sd := range f.data[triplet] {
		cut := snotel.StationData{StationTriplet: sd.StationTriplet}
		for _, el := range sd.Data {
			kept := snotel.ElementData{StationElement: el.StationElement}
			for _, v := range el.Values {
				if v.Date >= begin && v.Date <= end {
					kept.Values = append(kept.Values, v)
				}
			}
			cut.Data = append(cut.Data, kept)
		}
		out = append(out, cut)
	}
	return out, nil
}

// element is one element's values for every day from one date to another.
func element(code, from, to string, value func(i int) float64) snotel.ElementData {
	el := snotel.ElementData{StationElement: snotel.StationElement{ElementCode: code}}
	i := 0
	eachDate(from, to, func(date string) {
		el.Values = append(el.Values, v(date, value(i)))
		i++
	})
	return el
}

// steady is a station with the same four values every day from one date to another.
func steady(triplet, from, to string, depth float64) []snotel.StationData {
	same := func(x float64) func(int) float64 { return func(int) float64 { return x } }
	return []snotel.StationData{{StationTriplet: triplet, Data: []snotel.ElementData{
		element("SNWD", from, to, same(depth)), element("WTEQ", from, to, same(12)),
		element("TMAX", from, to, same(30)), element("TMIN", from, to, same(10)),
	}}}
}

// fakeBCSeason is British Columbia's network with this season's days too.
type fakeBCSeason struct {
	fakeBCNetwork
	season    map[string]DailySeason
	seasonErr error
	seasons   int
}

func (f *fakeBCSeason) DailySeason(id string) (DailySeason, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seasons++
	return f.season[id], f.seasonErr
}

type historySetup struct {
	stations  []snotel.Station
	listErr   error
	provider  *fakeHistory
	bc        *fakeBCSeason
	ab        *fakeBCNetwork
	saved     *memorySaved
	clockTime time.Time
}

func newHistoryTest(h historySetup) (HistoryService, *clock) {
	c := &clock{t: historyNow}
	if !h.clockTime.IsZero() {
		c.t = h.clockTime
	}
	if h.provider == nil {
		h.provider = &fakeHistory{}
	}
	var bc DailySeasonNetwork
	if h.bc != nil {
		bc = h.bc
	}
	var ab WaterRecordNetwork
	if h.ab != nil {
		ab = h.ab
	}
	var saved StationWaterStore
	if h.saved != nil {
		saved = h.saved
	}
	return NewHistoryServiceWithProviders(fakeLister{stations: mapStations(h.stations), err: h.listErr}, h.provider,
		bc, ab, saved, slog.New(slog.DiscardHandler), c.now), c
}

func redMountain(t *testing.T) *fakeHistory {
	t.Helper()
	return &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": recorded[[]snotel.StationData](t, "data_red_mountain_history.json")}}
}

func history(t *testing.T, s HistoryService, lat, lon float64, from, to string) *StationHistory {
	t.Helper()
	got, err := s.GetStationHistory(lat, lon, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// show writes a day as "date depth new water low high", with "-" for a missing value.
func show(d HistoryDay) string {
	out := d.Date
	for _, p := range []*float64{d.DepthIn, d.NewSnowIn, d.WaterIn, d.LowF, d.HighF} {
		if p == nil {
			out += " -"
		} else {
			out += fmt.Sprintf(" %g", *p)
		}
	}
	return out
}

func wantDays(t *testing.T, got []HistoryDay, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d days, want %d", len(got), len(want))
	}
	for i := range want {
		if show(got[i]) != want[i] {
			t.Errorf("day %d = %q, want %q", i, show(got[i]), want[i])
		}
	}
}

// The depths and waters are recorded from AWDB; the temperatures are made up in its shape.
func TestGetStationHistory_USAreaGivesTheSNOTELStationsDays(t *testing.T) {
	p := redMountain(t)
	s, _ := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	got := history(t, s, redLat, redLon, "2026-12-21", "2026-12-29")
	wantDays(t, got.Days,
		"2026-12-21 43 3 11.2 10.6 24.1",
		"2026-12-22 46 3 11.6 3.4 19.8",
		"2026-12-23 45 0 11.6 -2.2 21.7", // the snow settled: no new snow, never below 0
		"2026-12-24 44 0 11.8 1.9 25",
		"2026-12-25 44 0 11.8 0 27.5", // a measured 0 stays 0
		"2026-12-26 44 0 11.8 8.1 -",  // AWDB sent null
		"2026-12-27 44 0 11.8 6.6 22.1",
		"2026-12-28 43 0 11.9 - 18.3", // AWDB left the low out
		"2026-12-29 - - - - -",        // today is not in yet
	)
	st := got.Station
	if st.Name != "Red Mountain Pass" || st.DistanceMiles != 0.5 || st.ElevationFt != 11060 || st.Network != NetworkSNOTEL {
		t.Errorf("station = %+v", st)
	}
	if got.Source.Name != SourceName || len(got.Unavailable) != 0 {
		t.Errorf("source %+v, unavailable %+v", got.Source, got.Unavailable)
	}
	// One request, from the day before the range.
	if want := []string{"713 2026-12-20 2026-12-29"}; !reflect.DeepEqual(p.calls, want) {
		t.Errorf("calls = %v, want %v", p.calls, want)
	}
}

func TestGetStationHistory_NewSnowIsMissingWhenEitherDayIs(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": {{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{{
		StationElement: snotel.StationElement{ElementCode: "SNWD"},
		Values:         []snotel.Value{v("2026-12-10", 20), v("2026-12-11", -5), v("2026-12-12", 25), v("2026-12-13", 31)},
	}, {
		StationElement: snotel.StationElement{ElementCode: "TMIN"},
		Values:         []snotel.Value{v("2026-12-10", -99.9), v("2026-12-11", 500)},
	}}}}}}
	s, _ := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	wantDays(t, history(t, s, redLat, redLon, "2026-12-10", "2026-12-13").Days,
		"2026-12-10 20 - - - -", "2026-12-11 - - - - -", "2026-12-12 25 - - - -", "2026-12-13 31 6 - - -")
}

func TestGetStationHistory_AWholeSeasonIsOneCall(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": {{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
		element("SNWD", "2023-09-30", "2024-09-30", func(i int) float64 { return float64(i) }),
	}}}}}
	s, _ := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	got := history(t, s, redLat, redLon, "2023-10-01", "2024-09-30")
	if len(got.Days) != 366 || show(got.Days[0]) != "2023-10-01 1 1 - - -" || show(got.Days[365]) != "2024-09-30 366 1 - - -" {
		t.Errorf("%d days, from %q to %q", len(got.Days), show(got.Days[0]), show(got.Days[len(got.Days)-1]))
	}
	if len(p.calls) != 1 {
		t.Errorf("calls = %v, want 1", p.calls)
	}
}

func TestGetStationHistory_PastDaysComeFromTheCache(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2026-10-01", "2027-01-31", 40)}}
	s, c := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	calls := func(want ...string) {
		t.Helper()
		if !reflect.DeepEqual(p.calls, want) {
			t.Errorf("calls = %v, want %v", p.calls, want)
		}
		p.calls = nil
	}
	first := history(t, s, redLat, redLon, "2026-12-01", "2026-12-29")
	calls("713 2026-11-30 2026-12-29")

	// The same range, and a week inside it, make no call.
	again := history(t, s, redLat, redLon, "2026-12-01", "2026-12-29")
	if !reflect.DeepEqual(first, again) {
		t.Error("the cached answer differs")
	}
	history(t, s, redLat, redLon, "2026-12-22", "2026-12-28")
	calls()

	// A few hours later only today is asked for, and past days alone never are.
	c.t = historyNow.Add(HistoryOpenTTL)
	history(t, s, redLat, redLon, "2026-12-01", "2026-12-28")
	calls()
	history(t, s, redLat, redLon, "2026-12-01", "2026-12-29")
	calls("713 2026-12-29 2026-12-29")

	// The next day, the day that was today is read once more, now that it is over; the days before it are not.
	c.t = historyNow.Add(24 * time.Hour)
	history(t, s, redLat, redLon, "2026-12-01", "2026-12-29")
	calls("713 2026-12-29 2026-12-29")
	c.t = historyNow.Add(48 * time.Hour)
	history(t, s, redLat, redLon, "2026-12-01", "2026-12-29")
	calls()

	// A longer range asks only for the days it lacks.
	history(t, s, redLat, redLon, "2026-11-20", "2026-12-29")
	calls("713 2026-11-19 2026-11-29")
}

func TestGetStationHistory_CallersThatAskTogetherShareOneCall(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2026-10-01", "2026-12-29", 40)}}
	s, _ := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := s.GetStationHistory(redLat, redLon, "2026-12-01", "2026-12-29"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(p.calls) != 1 {
		t.Errorf("calls = %v, want 1", p.calls)
	}
}

func TestSettled(t *testing.T) {
	zone := time.FixedZone("UTC-8", -8*3600)
	at := func(s string) time.Time {
		got, err := time.ParseInLocation("2006-01-02 15:04", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	x := 1.0
	whole := sourceDay{DayReadings: DayReadings{DepthIn: &x, WaterIn: &x, LowF: &x, HighF: &x}}
	noLow := sourceDay{DayReadings: DayReadings{DepthIn: &x, WaterIn: &x, HighF: &x}}
	waterOnly := sourceDay{DayReadings: DayReadings{WaterIn: &x}, noDepth: true, noTemps: true}
	tests := []struct {
		name string
		day  sourceDay
		now  string
		want bool
	}{
		{"today", whole, "2026-12-10 23:00", false},
		{"just over", whole, "2026-12-11 05:59", false},
		{"over for 6 hours", whole, "2026-12-11 06:00", true},
		{"only water is published", waterOnly, "2026-12-11 06:00", true},
		{"a reading is missing", noLow, "2026-12-13 23:59", false},
		{"still missing 3 days on", noLow, "2026-12-14 00:00", true},
	}
	for _, tt := range tests {
		if got := settled("2026-12-10", tt.day, zone, at(tt.now)); got != tt.want {
			t.Errorf("%s: settled = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestGetStationHistory_AnEmptyAnswerIsNotKeptForLong(t *testing.T) {
	p := &fakeHistory{}
	s, c := newHistoryTest(historySetup{stations: stationsFixture[:1], provider: p})
	wantDays(t, history(t, s, redLat, redLon, "2026-11-01", "2026-11-01").Days, "2026-11-01 - - - - -")
	p.data = map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2026-10-01", "2026-12-29", 40)}
	c.t = historyNow.Add(HistoryOpenTTL)
	wantDays(t, history(t, s, redLat, redLon, "2026-11-01", "2026-11-01").Days, "2026-11-01 40 0 12 10 30")
}

func TestGetStationHistory_StationChoice(t *testing.T) {
	data := func(ids ...string) map[string][]snotel.StationData {
		out := map[string][]snotel.StationData{}
		for _, id := range ids {
			out[id] = steady(id, "2026-10-01", "2026-12-29", 40)
		}
		return out
	}
	down := errors.New("down")
	tests := []struct {
		name  string
		p     *fakeHistory
		want  string
		calls int
	}{
		{"the nearest has readings", &fakeHistory{data: data("713:CO:SNTL", "1060:CO:SNTL")}, "713", 1},
		{"the nearest has none", &fakeHistory{data: data("586:CO:SNTL")}, "586", 3},
		{"the first three have none", &fakeHistory{data: data("629:CO:SNTL")}, "713", 3},
		{"the nearest has none and the next fails", &fakeHistory{errs: map[string]error{"1060:CO:SNTL": down}}, "713", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := newHistoryTest(historySetup{stations: stationsFixture, provider: tt.p})
			got := history(t, s, redLat, redLon, "2026-12-01", "2026-12-07")
			if got.Station.ID != tt.want || len(tt.p.calls) != tt.calls {
				t.Errorf("station %s after %d calls, want %s after %d", got.Station.ID, len(tt.p.calls), tt.want, tt.calls)
			}
		})
	}
}

func TestGetStationHistory_AFailureIsAnErrorAndIsRememberedForAMinute(t *testing.T) {
	down := errors.New("down")
	p := &fakeHistory{errs: map[string]error{"713:CO:SNTL": down},
		data: map[string][]snotel.StationData{"1060:CO:SNTL": steady("1060:CO:SNTL", "2026-10-01", "2026-12-29", 40)}}
	s, c := newHistoryTest(historySetup{stations: stationsFixture, provider: p})
	for range 2 {
		// The further station has readings, but a passing failure never swaps it in.
		if _, err := s.GetStationHistory(redLat, redLon, "2026-12-01", "2026-12-07"); !errors.Is(err, down) {
			t.Errorf("err = %v, want the source's failure", err)
		}
	}
	if len(p.calls) != 1 {
		t.Errorf("calls = %v, want 1", p.calls)
	}
	p.errs, p.data = nil, map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2026-10-01", "2026-12-29", 40)}
	c.t = historyNow.Add(retryTTL)
	if got := history(t, s, redLat, redLon, "2026-12-01", "2026-12-07"); got.Station.ID != "713" {
		t.Errorf("station = %s, want 713", got.Station.ID)
	}
}

func TestGetStationHistory_StopsAtTheDailyCallCap(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2026-10-01", "2026-12-30", 40)}}
	s, c := newHistoryTest(historySetup{stations: stationsFixture[:1], provider: p})
	s.(*historyService).callDay, s.(*historyService).calls = "2026-12-29", HistoryDailyCallCap
	if _, err := s.GetStationHistory(redLat, redLon, "2026-12-01", "2026-12-07"); !errors.Is(err, ErrHistoryCallCap) || len(p.calls) != 0 {
		t.Errorf("err = %v after %d calls, want the cap and none", err, len(p.calls))
	}
	c.t = historyNow.Add(24 * time.Hour)
	history(t, s, redLat, redLon, "2026-12-01", "2026-12-07")
}

func TestGetStationHistory_BadInputAndNoStation(t *testing.T) {
	s, _ := newHistoryTest(historySetup{stations: stationsFixture})
	tests := []struct {
		lat, lon float64
		from, to string
		want     error
	}{
		{91, 0, "2026-12-01", "2026-12-02", ErrInvalidLatitude},
		{0, 181, "2026-12-01", "2026-12-02", ErrInvalidLongitude},
		{redLat, redLon, "12/01/2026", "2026-12-02", ErrInvalidHistoryRange},
		{redLat, redLon, "2026-12-01", "", ErrInvalidHistoryRange},
		{redLat, redLon, "2026-12-02", "2026-12-01", ErrInvalidHistoryRange},
		{redLat, redLon, "2025-12-01", "2026-12-02", ErrInvalidHistoryRange}, // 367 days
		{mtWashLat, mtWashLon, "2026-12-01", "2026-12-02", ErrNoHistoryStation},
	}
	for _, tt := range tests {
		if _, err := s.GetStationHistory(tt.lat, tt.lon, tt.from, tt.to); !errors.Is(err, tt.want) {
			t.Errorf("%v,%v %s to %s: err = %v, want %v", tt.lat, tt.lon, tt.from, tt.to, err, tt.want)
		}
	}
	down := errors.New("down")
	s, _ = newHistoryTest(historySetup{listErr: down})
	if _, err := s.GetStationHistory(redLat, redLon, "2026-12-01", "2026-12-02"); !errors.Is(err, down) {
		t.Errorf("station list down: err = %v", err)
	}
}

// revelstoke is Mount Revelstoke with this season's days from October 1 and the daily water record before.
func revelstoke() *fakeBCSeason {
	f := func(x float64) *float64 { return &x }
	return &fakeBCSeason{
		fakeBCNetwork: fakeBCNetwork{stations: []NetworkStation{mountRevelstoke}, history: map[string][]WaterValue{"2A06P": {
			{Date: "2026-09-29", WaterIn: 0.44}, {Date: "2026-10-01", WaterIn: 99},
		}}},
		season: map[string]DailySeason{"2A06P": {DepthFrom: "2026-10-01", WaterFrom: "2026-10-01", TempFrom: "2026-10-01",
			Days: map[string]DayReadings{
				// Part of a day: never used.
				"2026-09-30": {DepthIn: f(1), WaterIn: f(1), LowF: f(1), HighF: f(1)},
				"2026-10-01": {DepthIn: f(4), WaterIn: f(0.9), LowF: f(20.1), HighF: f(33.8)},
				"2026-10-02": {DepthIn: f(6.5), WaterIn: f(1.2)},
			}}},
	}
}

func TestGetStationHistory_BritishColumbiaGivesThisSeasonAndSaysWhatEarlierDaysLack(t *testing.T) {
	bc, p := revelstoke(), &fakeHistory{}
	s, _ := newHistoryTest(historySetup{provider: p, bc: bc})
	got := history(t, s, revelstokeLat, revelstokeLon, "2026-09-29", "2026-10-03")
	wantDays(t, got.Days,
		"2026-09-29 - - 0.4 - -",
		"2026-09-30 - - - - -",
		"2026-10-01 4 - 0.9 20.1 33.8",
		"2026-10-02 6.5 2.5 1.2 - -",
		"2026-10-03 - - - - -",
	)
	want := []HistoryGap{
		{HistoryDepth, "2026-09-29", "2026-09-30"},
		{HistoryNewSnow, "2026-09-29", "2026-10-01"},
		{HistoryLow, "2026-09-29", "2026-09-30"},
		{HistoryHigh, "2026-09-29", "2026-09-30"},
	}
	if !reflect.DeepEqual(got.Unavailable, want) {
		t.Errorf("unavailable = %+v, want %+v", got.Unavailable, want)
	}
	if got.Station.Name != "Mount Revelstoke" || got.Station.ElevationFt != 6017 || got.Station.DistanceMiles == 0 || got.Source.Attribution != BCAttribution {
		t.Errorf("station %+v, source %+v", got.Station, got.Source)
	}
	history(t, s, revelstokeLat, revelstokeLon, "2026-09-29", "2026-10-03")
	if bc.seasons != 1 || len(bc.calls) != 1 || len(p.calls) != 0 {
		t.Errorf("season read %d times, record %d, SNOTEL %d; want 1, 1, 0", bc.seasons, len(bc.calls), len(p.calls))
	}
}

func TestGetStationHistory_BritishColumbiaReadsTheArchiveOnlyForEarlierDays(t *testing.T) {
	bc := revelstoke()
	s, _ := newHistoryTest(historySetup{bc: bc})
	history(t, s, revelstokeLat, revelstokeLon, "2026-10-02", "2026-10-03")
	if len(bc.calls) != 0 {
		t.Errorf("the water record was read %d times for this season's days", len(bc.calls))
	}
}

func TestGetStationHistory_ASeasonFromOctober1DoesNotNeedTheArchive(t *testing.T) {
	bc := revelstoke()
	bc.historyErr = errors.New("down")
	s, _ := newHistoryTest(historySetup{bc: bc})
	// The day before the range is only read for its depth, so the archive's water for it is not asked for.
	wantDays(t, history(t, s, revelstokeLat, revelstokeLon, "2026-10-01", "2026-10-02").Days,
		"2026-10-01 4 - 0.9 20.1 33.8", "2026-10-02 6.5 2.5 1.2 - -")
	if len(bc.calls) != 0 {
		t.Errorf("the water record was read %d times", len(bc.calls))
	}
	// Once the day before is itself asked for, it is read: it is not served as a day without water.
	if _, err := s.GetStationHistory(revelstokeLat, revelstokeLon, "2026-09-30", "2026-10-02"); !errors.Is(err, bc.historyErr) {
		t.Errorf("err = %v, want the archive's failure", err)
	}
	bc = revelstoke()
	bc.history["2A06P"] = append(bc.history["2A06P"], WaterValue{Date: "2026-09-30", WaterIn: 0.6})
	s, _ = newHistoryTest(historySetup{bc: bc})
	history(t, s, revelstokeLat, revelstokeLon, "2026-10-01", "2026-10-02")
	for range 2 {
		wantDays(t, history(t, s, revelstokeLat, revelstokeLon, "2026-09-30", "2026-10-01").Days,
			"2026-09-30 - - 0.6 - -", "2026-10-01 4 - 0.9 20.1 33.8")
	}
	if len(bc.calls) != 1 {
		t.Errorf("the water record was read %d times, want 1", len(bc.calls))
	}
}

func TestGetStationHistory_ADayStillGoodKeepsItsReadingWhenItsSpanIsReadAgain(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	bc := revelstoke()
	bc.season["2A06P"] = DailySeason{DepthFrom: "2026-10-01", WaterFrom: "2026-10-01", TempFrom: "2026-10-01",
		Days: map[string]DayReadings{
			"2027-09-19": {DepthIn: f(3), WaterIn: f(0.5), LowF: f(30), HighF: f(40)},
			"2027-09-20": {DepthIn: f(5), WaterIn: f(0.7), LowF: f(31), HighF: f(41)},
		}}
	bc.history["2A06P"] = []WaterValue{{Date: "2027-09-18", WaterIn: 0.4}, {Date: "2027-09-20", WaterIn: 9}, {Date: "2027-09-21", WaterIn: 0.8}}
	s, c := newHistoryTest(historySetup{bc: bc, clockTime: time.Date(2027, 9, 25, 20, 0, 0, 0, time.UTC)})
	wantDays(t, history(t, s, revelstokeLat, revelstokeLon, "2027-09-20", "2027-09-20").Days, "2027-09-20 5 2 0.7 31 41")

	// On October 1 the season files start again, without last season's days.
	c.t = time.Date(2027, 10, 2, 20, 0, 0, 0, time.UTC)
	bc.season["2A06P"] = DailySeason{DepthFrom: "2027-10-01", WaterFrom: "2027-10-01", TempFrom: "2027-10-01"}
	got := history(t, s, revelstokeLat, revelstokeLon, "2027-09-18", "2027-09-21")
	wantDays(t, got.Days, "2027-09-18 - - 0.4 - -", "2027-09-19 3 - 0.5 30 40", "2027-09-20 5 2 0.7 31 41", "2027-09-21 - - 0.8 - -")
	if want := (HistoryGap{HistoryDepth, "2027-09-18", "2027-09-18"}); len(got.Unavailable) == 0 || got.Unavailable[0] != want {
		t.Errorf("unavailable = %+v, want %+v first", got.Unavailable, want)
	}
}

func TestGetStationHistory_ADayKeptWithoutItsWaterKeepsItsDepthWhenTheWaterIsRead(t *testing.T) {
	f := func(x float64) *float64 { return &x }
	bc := revelstoke()
	// The water file starts a month after the depth file, so October 31 has a depth and its water is not asked for.
	bc.season["2A06P"] = DailySeason{DepthFrom: "2026-10-01", WaterFrom: "2026-11-01",
		Days: map[string]DayReadings{"2026-10-31": {DepthIn: f(5)}, "2026-11-01": {DepthIn: f(8), WaterIn: f(1)}}}
	bc.history["2A06P"] = []WaterValue{{Date: "2026-10-31", WaterIn: 0.7}}
	s, _ := newHistoryTest(historySetup{bc: bc})
	wantDays(t, history(t, s, revelstokeLat, revelstokeLon, "2026-11-01", "2026-11-01").Days, "2026-11-01 8 3 1 - -")
	bc.season["2A06P"] = DailySeason{DepthFrom: "2027-10-01", WaterFrom: "2027-10-01"}
	wantDays(t, history(t, s, revelstokeLat, revelstokeLon, "2026-10-31", "2026-11-01").Days, "2026-10-31 5 - 0.7 - -", "2026-11-01 8 3 1 - -")
}

func TestGetStationHistory_AStationWithNoTemperatureColumnSaysSo(t *testing.T) {
	bc := revelstoke()
	season := bc.season["2A06P"]
	season.TempFrom = ""
	bc.season["2A06P"] = season
	s, _ := newHistoryTest(historySetup{bc: bc})
	got := history(t, s, revelstokeLat, revelstokeLon, "2026-10-02", "2026-10-03")
	want := []HistoryGap{{HistoryLow, "2026-10-02", "2026-10-03"}, {HistoryHigh, "2026-10-02", "2026-10-03"}}
	if !reflect.DeepEqual(got.Unavailable, want) {
		t.Errorf("unavailable = %+v, want %+v", got.Unavailable, want)
	}
}

func TestGetStationHistory_AFailedNetworkLeavesTheOtherToAnswer(t *testing.T) {
	// A SNOTEL station further from the point than Mount Revelstoke.
	further := snotel.Station{StationTriplet: "999:WA:SNTL", StationID: "999", NetworkCode: "SNTL", Name: "Further",
		Latitude: 50.9, Longitude: -118.3, DataTimeZone: -8}
	p := &fakeHistory{data: map[string][]snotel.StationData{"999:WA:SNTL": steady("999:WA:SNTL", "2026-10-01", "2026-12-29", 40)}}
	down := errors.New("down")
	for name, breakIt := range map[string]func(*fakeBCSeason){
		"list":         func(b *fakeBCSeason) { b.stationsErr = down },
		"season files": func(b *fakeBCSeason) { b.seasonErr = down },
		"water record": func(b *fakeBCSeason) { b.historyErr = down },
	} {
		bc := revelstoke()
		breakIt(bc)
		s, _ := newHistoryTest(historySetup{stations: []snotel.Station{further}, provider: p, bc: bc})
		if got := history(t, s, revelstokeLat, revelstokeLon, "2026-09-30", "2026-10-03"); got.Station.ID != "999" {
			t.Errorf("%s down: station = %s, want 999", name, got.Station.ID)
		}
		// With no other station, the failure is the answer.
		s, _ = newHistoryTest(historySetup{bc: bc})
		if _, err := s.GetStationHistory(revelstokeLat, revelstokeLon, "2026-09-30", "2026-10-03"); !errors.Is(err, down) {
			t.Errorf("%s down alone: err = %v", name, err)
		}
	}
}

func TestGetStationHistory_AlbertaGivesPublishedAndSavedWaterOnly(t *testing.T) {
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, history: map[string][]WaterValue{"05BB803": {
		{Date: "2025-07-01", WaterIn: 2}, {Date: "2026-12-28", WaterIn: 7},
	}}}
	saved := newMemorySaved()
	saved.fill("05BB803", "2026-12-26", "2026-12-28", 127)
	s, _ := newHistoryTest(historySetup{ab: ab, saved: saved})
	got := history(t, s, banffLat, banffLon, "2026-12-25", "2026-12-28")
	// The published day wins over the saved one.
	wantDays(t, got.Days, "2026-12-25 - - - - -", "2026-12-26 - - 5 - -", "2026-12-27 - - 5 - -", "2026-12-28 - - 7 - -")
	var fields []HistoryField
	for _, g := range got.Unavailable {
		fields = append(fields, g.Field)
		if g.From != "2026-12-25" || g.To != "2026-12-28" {
			t.Errorf("gap = %+v, want the whole range", g)
		}
	}
	if !reflect.DeepEqual(fields, []HistoryField{HistoryDepth, HistoryNewSnow, HistoryLow, HistoryHigh}) {
		t.Errorf("unavailable = %v", fields)
	}
	// One query never spans more than a season, the store's limit.
	saved.queries = nil
	history(t, s, banffLat, banffLon, "2023-10-01", "2024-09-30")
	if want := []string{"05BB803 2023-09-30 2023-09-30", "05BB803 2023-10-01 2024-09-30"}; !reflect.DeepEqual(saved.queries, want) {
		t.Errorf("queries = %v, want %v", saved.queries, want)
	}
	// A failed store is an error, not days that look missing.
	saved.err = errors.New("down")
	if _, err := s.GetStationHistory(banffLat, banffLon, "2026-11-01", "2026-11-02"); !errors.Is(err, saved.err) {
		t.Errorf("err = %v, want the store's", err)
	}
}

func TestGetStationHistory_UnavailableEndsToday(t *testing.T) {
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, history: map[string][]WaterValue{"05BB803": {{Date: "2026-12-28", WaterIn: 7}}}}
	s, _ := newHistoryTest(historySetup{ab: ab})
	got := history(t, s, banffLat, banffLon, "2026-12-28", "2027-01-03")
	if len(got.Days) != 7 {
		t.Errorf("%d days, want 7", len(got.Days))
	}
	var want []HistoryGap
	for _, f := range []HistoryField{HistoryDepth, HistoryNewSnow, HistoryLow, HistoryHigh} {
		want = append(want, HistoryGap{f, "2026-12-28", "2026-12-29"})
	}
	if !reflect.DeepEqual(got.Unavailable, want) {
		t.Errorf("unavailable = %+v, want %+v", got.Unavailable, want)
	}
	// Nothing is listed for a range that starts tomorrow, new snow on its first day included.
	if got := history(t, s, banffLat, banffLon, "2026-12-30", "2027-01-03"); len(got.Days) != 5 || len(got.Unavailable) != 0 {
		t.Errorf("a range after today: %d days, unavailable %+v; want 5 and none", len(got.Days), got.Unavailable)
	}
}

func TestGetStationHistory_KeepsABoundedNumberOfDays(t *testing.T) {
	p := &fakeHistory{data: map[string][]snotel.StationData{"713:CO:SNTL": steady("713:CO:SNTL", "2020-09-30", "2026-12-29", 40)}}
	s, _ := newHistoryTest(historySetup{stations: stationsFixture[:1], provider: p})
	for year := 2020; year < 2026; year++ {
		history(t, s, redLat, redLon, fmt.Sprintf("%d-10-01", year), fmt.Sprintf("%d-09-30", year+1))
	}
	c, _ := s.(*historyService).cache.Load("713:CO:SNTL", historyNow, nil, nil)
	if n := len(c.days); n == 0 || n > maxCachedHistoryDays {
		t.Errorf("%d days kept, want 1 to %d", n, maxCachedHistoryDays)
	}
}
