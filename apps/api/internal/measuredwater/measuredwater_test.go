package measuredwater

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// now is 2026-12-30 18:00 UTC: 2026-12-30 10:00 at a station dated in UTC-8, so its last whole day is
// 2026-12-29.
var now = time.Date(2026, 12, 30, 18, 0, 0, 0, time.UTC)

func ptr(v float64) *float64 { return &v }

type fakeProvider struct {
	stations    []snotel.Station
	stationsErr error
	// answer gives each batch's answer; nil answers every station with data.
	answer  func(triplets []string) ([]snotel.StationData, error)
	batches [][]string
	begin   string
	end     string
}

func (f *fakeProvider) GetWaterStations() ([]snotel.Station, error) { return f.stations, f.stationsErr }

func (f *fakeProvider) GetDailyDataBatch(triplets, elements []string, begin, end string) ([]snotel.StationData, error) {
	f.batches = append(f.batches, append([]string(nil), triplets...))
	f.begin, f.end = begin, end
	if f.answer != nil {
		return f.answer(triplets)
	}
	out := make([]snotel.StationData, len(triplets))
	for i, t := range triplets {
		out[i] = snotel.StationData{StationTriplet: t, Data: []snotel.ElementData{
			{StationElement: snotel.StationElement{ElementCode: "PREC"}, Values: precValues()},
		}}
	}
	return out, nil
}

// precValues is a gauge reading for each of the 8 dates a run asks for, rising 0.5 in a day.
func precValues() []snotel.Value {
	out := make([]snotel.Value, 0, Days+1)
	for i := 0; i <= Days; i++ {
		out = append(out, snotel.Value{Date: time.Date(2026, 12, 22+i, 0, 0, 0, 0, time.UTC).Format(dateLayout), Value: ptr(7 + 0.5*float64(i))})
	}
	return out
}

type fakeElevations map[[2]float64]float64

func (f fakeElevations) ElevationFeet(_ context.Context, lat, lon float64) (float64, error) {
	if v, ok := f[[2]float64{lat, lon}]; ok {
		return v, nil
	}
	return 0, errors.New("USGS and Open-Meteo both failed")
}

type fakeStore struct {
	days []Day
	err  error
}

func (f *fakeStore) Put(_ context.Context, days []Day) error {
	if f.err != nil {
		return f.err
	}
	f.days = append(f.days, days...)
	return nil
}

func rawStation(triplet string, lat, lon, elev float64) snotel.Station {
	return snotel.Station{StationTriplet: triplet, NetworkCode: "SNTL", Latitude: lat, Longitude: lon, Elevation: elev, DataTimeZone: -8}
}

func newTestService(p Provider, e Elevations, s Store, opts Options) *Service {
	opts.Now = func() time.Time { return now }
	return NewService(p, e, s, slog.New(slog.DiscardHandler), opts)
}

func TestGains(t *testing.T) {
	cases := []struct {
		name                         string
		precBefore, prec, wBefore, w *float64
		wantPrec, wantWteq, want     *float64
	}{
		{"both known, gauge larger", ptr(10), ptr(10.6), ptr(5), ptr(5.2), ptr(0.6), ptr(0.2), ptr(0.6)},
		{"both known, pillow larger", ptr(10), ptr(10.1), ptr(5), ptr(5.4), ptr(0.1), ptr(0.4), ptr(0.4)},
		{"both below 0 floors at 0", ptr(10), ptr(9.9), ptr(5), ptr(4.8), ptr(-0.1), ptr(-0.2), ptr(0)},
		{"gauge only", ptr(10), ptr(10.3), nil, ptr(5), ptr(0.3), nil, ptr(0.3)},
		{"pillow only, melting", nil, nil, ptr(5), ptr(4.5), nil, ptr(-0.5), ptr(0)},
		{"neither is missing, not 0", ptr(10), nil, nil, ptr(5), nil, nil, nil},
	}
	same := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prec, wteq, water := Gains(tc.precBefore, tc.prec, tc.wBefore, tc.w)
			if !same(prec, tc.wantPrec) || !same(wteq, tc.wantWteq) || !same(water, tc.want) {
				t.Errorf("got prec %v wteq %v water %v", show(prec), show(wteq), show(water))
			}
		})
	}
}

func show(v *float64) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprint(*v)
}

func TestMapDays_ComputesEachDateFromThePreviousOne(t *testing.T) {
	data := []snotel.StationData{{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
		{StationElement: snotel.StationElement{ElementCode: "PREC"}, Values: []snotel.Value{
			{Date: "2026-12-27", Value: ptr(10)}, {Date: "2026-12-28", Value: ptr(10.4)}, {Date: "2026-12-29", Value: nil},
		}},
		{StationElement: snotel.StationElement{ElementCode: "WTEQ"}, Values: []snotel.Value{
			{Date: "2026-12-27", Value: ptr(5)}, {Date: "2026-12-28", Value: ptr(5.7)}, {Date: "2026-12-29", Value: ptr(-1)},
		}},
	}}}
	days, ok := mapDays("713:CO:SNTL", data, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	if !ok || len(days) != Days {
		t.Fatalf("ok = %v, %d days", ok, len(days))
	}
	if days[0].Date != "2026-12-23" || days[Days-1].Date != "2026-12-29" {
		t.Errorf("dates %s to %s", days[0].Date, days[Days-1].Date)
	}
	d28 := days[Days-2]
	if d28.Date != "2026-12-28" || *d28.PRECGainIn != 0.4 || *d28.WTEQGainIn != 0.7 || *d28.WaterIn != 0.7 {
		t.Errorf("2026-12-28 = %+v", d28)
	}
	// A null and a negative reading are missing, so the day is missing, not 0.
	if d29 := days[Days-1]; d29.WaterIn != nil || d29.PRECGainIn != nil || d29.WTEQGainIn != nil {
		t.Errorf("2026-12-29 = %+v", d29)
	}
	if _, ok := mapDays("1:CO:SNTL", data, now); ok {
		t.Error("a station missing from the answer gave days")
	}
}

func TestMapStations_DropsATripletTheClientWouldRefuse(t *testing.T) {
	got := mapStations([]snotel.Station{rawStation("713:CO:SNTL", 37.9, -107.7, 11000), rawStation("7 13:co:SNTL", 37.9, -107.7, 11000)})
	if len(got) != 1 || got[0].triplet != "713:CO:SNTL" {
		t.Errorf("got %+v", got)
	}
}

func TestNearest_KeepsToDistanceAndElevation(t *testing.T) {
	stations := mapStations([]snotel.Station{
		rawStation("1:CO:SNTL", 37.90, -107.71, 11000),  // about 0.6 miles away, in range
		rawStation("2:CO:SNTL", 37.895, -107.715, 8000), // closer but 3,000 ft lower
		rawStation("3:CO:SNTL", 38.20, -107.71, 10500),  // about 21 miles away
	})
	st, ok := nearest(37.891, -107.714, 10200, stations)
	if !ok || st.triplet != "1:CO:SNTL" {
		t.Errorf("got %+v, %v", st, ok)
	}
	if _, ok := nearest(37.891, -107.714, 13000, stations); ok {
		t.Error("matched a station more than 1,500 ft below the area")
	}
}

func TestRun_StoresDaysForMatchedStationsAndSkipsUnmatchedAreas(t *testing.T) {
	p := &fakeProvider{stations: []snotel.Station{rawStation("713:CO:SNTL", 37.89, -107.71, 11000)}}
	store := &fakeStore{}
	elev := fakeElevations{{37.9, -107.7}: 10500, {40.0, -105.0}: 5400, {37.9, -107.71}: 11100}
	s := newTestService(p, elev, store, Options{})
	areas := []Area{{37.9, -107.7, 0}, {40.0, -105.0, 0}, {37.9, -107.71, 0}, {37.9, -107.7, 0}, {45, -100, 0}}
	r, err := s.Run(context.Background(), areas)
	if err != nil {
		t.Fatal(err)
	}
	if r.Areas != 4 || r.Stations != 1 || r.Unmatched != 1 || r.NoElevation != 1 || r.Calls != 2 || r.Written != Days {
		t.Errorf("report = %+v", r)
	}
	if r.Complete() {
		t.Error("a run with an area whose elevation failed counted as complete")
	}
	if p.begin != "2026-12-22" || p.end != "2026-12-29" {
		t.Errorf("window = %s to %s", p.begin, p.end)
	}
	last := store.days[len(store.days)-1]
	if last.Triplet != "713:CO:SNTL" || last.Date != "2026-12-29" || *last.WaterIn != 0.5 || last.WTEQGainIn != nil {
		t.Errorf("last day = %+v", last)
	}
}

func manyStations(n int) ([]snotel.Station, fakeElevations, []Area) {
	var stations []snotel.Station
	elev := fakeElevations{}
	var areas []Area
	for i := range n {
		lat, lon := 40+float64(i), -110.0
		stations = append(stations, rawStation(fmt.Sprintf("%d:UT:SNTL", 100+i), lat, lon, 9000))
		elev[[2]float64{lat, lon}] = 9000
		areas = append(areas, Area{Latitude: lat, Longitude: lon})
	}
	return stations, elev, areas
}

func TestRun_StopsAtTheCallCapWithoutAnError(t *testing.T) {
	stations, elev, areas := manyStations(5)
	p := &fakeProvider{stations: stations}
	s := newTestService(p, elev, &fakeStore{}, Options{MaxCalls: 3, BatchSize: 2})
	r, err := s.Run(context.Background(), areas)
	if err != nil {
		t.Fatal(err)
	}
	// The station list plus two batches of 2: the fifth station is skipped.
	if r.Calls != 3 || len(p.batches) != 2 || !r.CapReached || r.Skipped != 1 || r.Written != 4*Days {
		t.Errorf("report = %+v, batches %v", r, p.batches)
	}
}

func TestRun_DefaultsToTenCalls(t *testing.T) {
	stations, elev, areas := manyStations(12)
	p := &fakeProvider{stations: stations}
	r, _ := newTestService(p, elev, &fakeStore{}, Options{BatchSize: 1}).Run(context.Background(), areas)
	if DefaultMaxCalls != 10 {
		t.Errorf("DefaultMaxCalls = %d, want 10", DefaultMaxCalls)
	}
	if r.Calls != 10 || !r.CapReached || r.Skipped != 3 {
		t.Errorf("report = %+v", r)
	}
}

func TestRun_SkipsAFailedBatchAndKeepsGoing(t *testing.T) {
	stations, elev, areas := manyStations(3)
	p := &fakeProvider{stations: stations}
	p.answer = func(triplets []string) ([]snotel.StationData, error) {
		if triplets[0] == "100:UT:SNTL" {
			return nil, errors.New("/data answered more than 2097152 bytes")
		}
		return []snotel.StationData{{StationTriplet: triplets[0]}}, nil
	}
	store := &fakeStore{}
	r, err := newTestService(p, elev, store, Options{BatchSize: 1}).Run(context.Background(), areas)
	if err != nil {
		t.Fatal(err)
	}
	// A station that answered with no readings gets nothing stored: a missing day is never written, so it
	// can't replace a reading stored on an earlier run, and it is never 0.
	if r.Skipped != 1 || r.Written != 0 || len(store.days) != 0 || len(p.batches) != 3 {
		t.Errorf("report = %+v, stored %d days", r, len(store.days))
	}
}

func TestRun_AnOutageDoesNotReplaceStoredReadingsWithMissingOnes(t *testing.T) {
	stations, elev, areas := manyStations(1)
	p := &fakeProvider{stations: stations}
	// The station answers, but only its two newest dates have a reading: one day has a gain.
	p.answer = func(triplets []string) ([]snotel.StationData, error) {
		return []snotel.StationData{{StationTriplet: triplets[0], Data: []snotel.ElementData{
			{StationElement: snotel.StationElement{ElementCode: "PREC"}, Values: []snotel.Value{{Date: "2026-12-28", Value: ptr(10)}, {Date: "2026-12-29", Value: ptr(10.5)}}},
		}}}, nil
	}
	store := &fakeStore{}
	r, err := newTestService(p, elev, store, Options{}).Run(context.Background(), areas)
	if err != nil {
		t.Fatal(err)
	}
	if r.Written != 1 || len(store.days) != 1 || store.days[0].Date != "2026-12-29" || *store.days[0].WaterIn != 0.5 {
		t.Errorf("report = %+v, stored %+v", r, store.days)
	}
	if !r.Complete() {
		t.Error("a station with late readings made the run incomplete")
	}
}

// slowElevations answers the first lookup after a wait and counts the calls.
type slowElevations struct {
	fakeElevations
	wait  time.Duration
	calls int
}

func (s *slowElevations) ElevationFeet(ctx context.Context, lat, lon float64) (float64, error) {
	s.calls++
	if s.calls == 2 {
		time.Sleep(s.wait)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return s.fakeElevations.ElevationFeet(ctx, lat, lon)
}

func TestRun_WhenLookupsUseUpTheirTime_ThenStoresTheStationsFoundSoFar(t *testing.T) {
	stations, elev, areas := manyStations(4)
	p := &fakeProvider{stations: stations}
	store := &fakeStore{}
	slow := &slowElevations{fakeElevations: elev, wait: 60 * time.Millisecond}
	r, err := newTestService(p, slow, store, Options{LookupBudget: 20 * time.Millisecond}).Run(context.Background(), areas)
	if err != nil {
		t.Fatalf("the run stopped instead of going on with what it had: %v", err)
	}
	// The first area was looked up; the second ran out of time, so it and the two after it wait.
	if r.Stations != 1 || r.NotLookedUp != 3 || r.Written != Days || slow.calls != 2 {
		t.Errorf("report = %+v, %d lookups", r, slow.calls)
	}
	if r.Complete() {
		t.Error("a run that left areas for later counted as complete")
	}
}

func TestRun_WhenTheWholeRunIsCancelled_ThenItStopsWithTheError(t *testing.T) {
	stations, elev, areas := manyStations(2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newTestService(&fakeProvider{stations: stations}, elev, &fakeStore{}, Options{}).Run(ctx, areas)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestRun_StoreFailureSkipsThoseStations(t *testing.T) {
	stations, elev, areas := manyStations(2)
	r, err := newTestService(&fakeProvider{stations: stations}, elev, &fakeStore{err: errors.New("firestore answered 503")}, Options{}).
		Run(context.Background(), areas)
	if err != nil || r.Skipped != 2 || r.Written != 0 {
		t.Errorf("report = %+v, err = %v", r, err)
	}
}

func TestRun_StationListFailureIsAnError(t *testing.T) {
	p := &fakeProvider{stationsErr: errors.New("/stations returned status 500")}
	_, err := newTestService(p, fakeElevations{}, &fakeStore{}, Options{}).Run(context.Background(), []Area{{Latitude: 40, Longitude: -105}})
	if !errors.Is(err, ErrNoStations) || len(p.batches) != 0 {
		t.Errorf("err = %v", err)
	}
}

func TestRun_NoAreasMakesNoCall(t *testing.T) {
	p := &fakeProvider{stationsErr: errors.New("called")}
	r, err := newTestService(p, fakeElevations{}, &fakeStore{}, Options{}).Run(context.Background(), nil)
	if err != nil || r.Calls != 0 {
		t.Errorf("report = %+v, err = %v", r, err)
	}
}

type fakeRuns struct {
	done    map[string]bool
	readErr error
}

func (f *fakeRuns) Done(_ context.Context, day string) (bool, error) { return f.done[day], f.readErr }
func (f *fakeRuns) MarkDone(_ context.Context, day string) error {
	f.done[day] = true
	return nil
}

func TestNightly_RunsOnceADayAfterACompleteRun(t *testing.T) {
	stations, elev, areas := manyStations(1)
	p := &fakeProvider{stations: stations}
	s := newTestService(p, elev, &fakeStore{}, Options{})
	runs := &fakeRuns{done: map[string]bool{}}
	list := func(context.Context) ([]Area, int, error) { return areas, 0, nil }
	if _, skipped, err := s.Nightly(context.Background(), "2026-12-30", runs, list); err != nil || skipped {
		t.Fatalf("first run: skipped %v, err %v", skipped, err)
	}
	if !runs.done["2026-12-30"] {
		t.Fatal("a complete run was not marked done")
	}
	if _, skipped, _ := s.Nightly(context.Background(), "2026-12-30", runs, list); !skipped || len(p.batches) != 1 {
		t.Errorf("second run: skipped %v, %d batches", skipped, len(p.batches))
	}
}

func TestNightly_DoesNotMarkAnIncompleteRun(t *testing.T) {
	stations, elev, areas := manyStations(3)
	s := newTestService(&fakeProvider{stations: stations}, elev, &fakeStore{}, Options{MaxCalls: 2, BatchSize: 1})
	runs := &fakeRuns{done: map[string]bool{}}
	r, _, err := s.Nightly(context.Background(), "2026-12-30", runs, func(context.Context) ([]Area, int, error) { return areas, 0, nil })
	if err != nil || !r.CapReached || runs.done["2026-12-30"] {
		t.Errorf("report %+v, err %v, done %v", r, err, runs.done)
	}
}

func TestNightly_DoesNotMarkADayWhenSomeonesAreasCouldNotBeRead(t *testing.T) {
	stations, elev, areas := manyStations(1)
	p := &fakeProvider{stations: stations}
	s := newTestService(p, elev, &fakeStore{}, Options{})
	runs := &fakeRuns{done: map[string]bool{}}
	leftOut := 1
	list := func(context.Context) ([]Area, int, error) { return areas, leftOut, nil }
	r, _, err := s.Nightly(context.Background(), "2026-12-30", runs, list)
	if err != nil || r.PeopleLeftOut != 1 || r.Complete() || runs.done["2026-12-30"] {
		t.Fatalf("report %+v, err %v, done %v", r, err, runs.done)
	}
	// The next run reads everyone, records again and marks the day.
	leftOut = 0
	if _, skipped, _ := s.Nightly(context.Background(), "2026-12-30", runs, list); skipped || !runs.done["2026-12-30"] || len(p.batches) != 2 {
		t.Errorf("second run: skipped %v, done %v, %d batches", skipped, runs.done, len(p.batches))
	}
}
