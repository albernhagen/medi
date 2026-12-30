package snowpack

import (
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"medi/internal/providers/snotel"
)

// fakeBCNetwork is British Columbia's network with every station's whole record, by station id.
type fakeBCNetwork struct {
	mu          sync.Mutex
	stations    []NetworkStation
	stationsErr error
	history     map[string][]WaterValue
	historyErr  error
	calls       []string
}

func (f *fakeBCNetwork) Stations() ([]NetworkStation, error) { return f.stations, f.stationsErr }

func (f *fakeBCNetwork) WaterHistory(id string) ([]WaterValue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return f.history[id], nil
}

// bcNormalsNow is 08:00 on 2026-12-29 Pacific Standard Time. The province's daily row for December 29 is still
// empty, so December 28 is the newest day with water.
var bcNormalsNow = time.Date(2026, 12, 29, 16, 0, 0, 0, time.UTC)

// Near Revelstoke, British Columbia. The positions are close to the real stations; Young Ridge is made up,
// standing in for a station with only 5 years, such as Rogers Pass Lower.
const revelstokeLat, revelstokeLon = 50.998, -118.196

var (
	mountRevelstoke = NetworkStation{ID: "2A06P", Name: "Mount Revelstoke", ElevationFt: 6017, Latitude: 51.04, Longitude: -118.13, URL: BCSourceURL}
	youngRidge      = NetworkStation{ID: "2A99P", Name: "Young Ridge", ElevationFt: 4000, Latitude: 51.0, Longitude: -118.19, URL: BCSourceURL}
)

const mm = 1 / 25.4

// bcRecord is a station's record: past seasons ending first to 2026, each holding past(i) mm every day for
// the i-th season, and this season holding nowMM on December 28, 2026, with December 27 missing.
func bcRecord(first int, past func(i int) float64, nowMM float64) []WaterValue {
	var out []WaterValue
	for season := first; season <= 2026; season++ {
		for d := seasonStart(season); d.Before(seasonStart(season + 1)); d = d.AddDate(0, 0, 1) {
			out = append(out, WaterValue{Date: d.Format(dateLayout), WaterIn: past(season-first) * mm})
		}
	}
	for d := seasonStart(2027); d.Before(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		out = append(out, WaterValue{Date: d.Format(dateLayout), WaterIn: 300 * mm})
	}
	return append(out, WaterValue{Date: "2026-12-28", WaterIn: nowMM * mm})
}

// revelstokeRecord has 32 past seasons whose December 28 values run 534 to 565 mm, so their median is
// 549.5 mm, and 371 mm this December 28: the hand-checked 68% of December 28, 2026.
func revelstokeRecord() []WaterValue {
	return bcRecord(1995, func(i int) float64 { return 534 + float64(i) }, 371)
}

func newBCTestService(snotelStations []Station, p *fakeNormalsProvider, bc *fakeBCNetwork) SeasonService {
	return NewSeasonServiceWithNetworks(fakeLister{stations: snotelStations}, NewSNOTELNormals(p), bc, nil, nil,
		slog.New(slog.DiscardHandler), func() time.Time { return bcNormalsNow })
}

func TestGetSnowSeason_NearRevelstokeAnswersFromTheBCStationWithItsYears(t *testing.T) {
	bc := &fakeBCNetwork{stations: []NetworkStation{mountRevelstoke}, history: map[string][]WaterValue{"2A06P": revelstokeRecord()}}
	got, err := newBCTestService(nil, &fakeNormalsProvider{}, bc).GetSnowSeason(revelstokeLat, revelstokeLon)
	if err != nil {
		t.Fatal(err)
	}
	sum := got.Summary
	if sum.Station.ID != "2A06P" || sum.Station.Network != NetworkBC || sum.Station.DistanceMiles == 0 {
		t.Errorf("station = %+v", sum.Station)
	}
	if sum.Date != "2026-12-28" || sum.WaterIn != 14.6 || sum.NormalIn != 21.6 || *sum.PercentOfNormal != 68 {
		t.Errorf("summary = %s %v in against %v in, %v%%; want 2026-12-28, 14.6 against 21.6, 68%%",
			sum.Date, sum.WaterIn, sum.NormalIn, *sum.PercentOfNormal)
	}
	if n := sum.Normal; n.Kind != "median" || n.Period != "all years on record" || n.Years == nil || *n.Years != 32 {
		t.Errorf("normal = %+v, want the median of all years on record, 32 years", n)
	}
	if sum.Source.Name != BCSourceName || sum.Source.Attribution != BCAttribution {
		t.Errorf("source = %+v, want the Province of British Columbia's credit", sum.Source)
	}
	// Each season holds one value all season, so the usual peak is the median of them on October 1.
	if sum.Peak == nil || sum.Peak.WaterIn != 21.6 || sum.Peak.Month != 10 || sum.Peak.Day != 1 {
		t.Errorf("peak = %+v", sum.Peak)
	}
	// The history's normal is the same median of every past year, not 1991 to 2020.
	if d := got.Days[88]; d.Date != "2026-12-28" || *d.WaterIn != 14.6 || *d.NormalIn != 21.6 {
		t.Errorf("Dec 28 = %+v", d)
	}
	if d := got.Days[87]; d.Date != "2026-12-27" || d.WaterIn != nil {
		t.Errorf("Dec 27 = %+v, want missing, not 0", d)
	}
	if len(got.PastSeasons) != 11 {
		t.Errorf("past seasons = %d, want the 10 newest and the lowest", len(got.PastSeasons))
	}
}

func TestGetSnowpackSummary_HandCheckedBCPercents(t *testing.T) {
	// The province's December 28, 2026 values. Percent is worked out before the inches are rounded:
	// Morrissey Ridge's 202 against 249 mm is 81%, where 8.0 against 9.8 rounded inches would give 82%.
	tests := []struct {
		name          string
		nowMM, normal float64
		years         int
		want          int
	}{
		{"Mount Revelstoke 2A06P", 371, 549.5, 32, 68},
		{"Floe Lake 2C14P", 259, 325, 32, 80},
		{"Morrissey Ridge 2C09Q", 202, 249, 38, 81},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Half the years a little under the normal and half a little over, so the median is the normal.
			record := bcRecord(2027-tt.years, func(i int) float64 {
				if i%2 == 0 {
					return tt.normal - 0.5
				}
				return tt.normal + 0.5
			}, tt.nowMM)
			bc := &fakeBCNetwork{stations: []NetworkStation{mountRevelstoke}, history: map[string][]WaterValue{"2A06P": record}}
			got, err := newBCTestService(nil, &fakeNormalsProvider{}, bc).GetSnowpackSummary(revelstokeLat, revelstokeLon)
			if err != nil {
				t.Fatal(err)
			}
			if *got.PercentOfNormal != tt.want || *got.Normal.Years != tt.years {
				t.Errorf("percent %d with %d years, want %d with %d", *got.PercentOfNormal, *got.Normal.Years, tt.want, tt.years)
			}
		})
	}
}

func TestGetSnowpackSummary_ABCStationUnder10YearsIsSkippedForTheNextWithANormal(t *testing.T) {
	bc := &fakeBCNetwork{
		stations: []NetworkStation{youngRidge, mountRevelstoke},
		history: map[string][]WaterValue{
			"2A99P": bcRecord(2022, func(int) float64 { return 500 }, 400),
			"2A06P": revelstokeRecord(),
		},
	}
	got, err := newBCTestService(nil, &fakeNormalsProvider{}, bc).GetSnowpackSummary(revelstokeLat, revelstokeLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "2A06P" {
		t.Errorf("station = %s, want Mount Revelstoke past the 5-year Young Ridge", got.Station.ID)
	}

	// With only the young station, there is no normal: 404, not an answer.
	bc.stations = []NetworkStation{youngRidge}
	if _, err := newBCTestService(nil, &fakeNormalsProvider{}, bc).GetSnowpackSummary(revelstokeLat, revelstokeLon); !errors.Is(err, ErrNoNormalStation) {
		t.Errorf("err = %v, want ErrNoNormalStation", err)
	}
}

// Near the border at 49.0, -117.0: a SNOTEL station 6.9 miles south.
const borderLat, borderLon = 49.0, -117.0

var borderSNOTEL = Station{ID: "1", Triplet: "1:WA:SNTL", Network: NetworkSNOTEL, Name: "South Ridge", Latitude: 48.9, Longitude: -117.0}

func borderProvider() *fakeNormalsProvider {
	return &fakeNormalsProvider{recent: map[string][]snotel.StationData{"1:WA:SNTL": waterDays("1:WA:SNTL", nil,
		snotel.Value{Date: "2026-12-29", Value: f64(10), Median: f64(8)})}}
}

func bcStationAt(latitude float64) *fakeBCNetwork {
	st := mountRevelstoke
	st.Latitude, st.Longitude = latitude, borderLon
	return &fakeBCNetwork{stations: []NetworkStation{st}, history: map[string][]WaterValue{"2A06P": revelstokeRecord()}}
}

func TestGetSnowpackSummary_NearTheBorderUsesTheNearestOfEitherNetwork(t *testing.T) {
	// The BC station 3.5 miles north is nearer than the SNOTEL one.
	got, err := newBCTestService([]Station{borderSNOTEL}, borderProvider(), bcStationAt(49.05)).GetSnowpackSummary(borderLat, borderLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.Network != NetworkBC {
		t.Errorf("station = %+v, want the nearer BC station", got.Station)
	}

	// The BC station 13.8 miles north is further: SNOTEL, with its own normal and credit.
	p := borderProvider()
	got, err = newBCTestService([]Station{borderSNOTEL}, p, bcStationAt(49.2)).GetSnowpackSummary(borderLat, borderLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.Network != NetworkSNOTEL || *got.PercentOfNormal != 125 || got.Normal.Period != NormalPeriod ||
		got.Normal.Years != nil || got.Source.Name != SourceName || got.Source.Attribution != "" {
		t.Errorf("summary = %+v, want SNOTEL's", got)
	}
}

func TestGetSnowpackSummary_WhenOneSourceFailsTheOtherAnswers(t *testing.T) {
	// The BC files fail while the nearer BC station would be asked: the SNOTEL station answers.
	bc := bcStationAt(49.05)
	bc.historyErr = errors.New("503")
	got, err := newBCTestService([]Station{borderSNOTEL}, borderProvider(), bc).GetSnowpackSummary(borderLat, borderLon)
	if err != nil || got.Station.Network != NetworkSNOTEL {
		t.Errorf("BC files down: %+v, %v; want the SNOTEL station", got, err)
	}

	// The BC station list fails: the same.
	bc = bcStationAt(49.05)
	bc.stationsErr = errors.New("503")
	got, err = newBCTestService([]Station{borderSNOTEL}, borderProvider(), bc).GetSnowpackSummary(borderLat, borderLon)
	if err != nil || got.Station.Network != NetworkSNOTEL {
		t.Errorf("BC list down: %+v, %v; want the SNOTEL station", got, err)
	}

	// The nearer SNOTEL station fails: the BC station answers.
	p := borderProvider()
	p.recentErr = map[string]error{"1:WA:SNTL": errors.New("503")}
	got, err = newBCTestService([]Station{borderSNOTEL}, p, bcStationAt(49.2)).GetSnowpackSummary(borderLat, borderLon)
	if err != nil || got.Station.Network != NetworkBC {
		t.Errorf("SNOTEL down: %+v, %v; want the BC station", got, err)
	}

	// Both fail: the source's failure, not "no station".
	bc = bcStationAt(49.2)
	bc.historyErr = errors.New("503")
	if _, err := newBCTestService([]Station{borderSNOTEL}, p, bc).GetSnowpackSummary(borderLat, borderLon); err == nil || errors.Is(err, ErrNoNormalStation) {
		t.Errorf("both down: err = %v, want the failure", err)
	}
}

func TestGetSnowpackSummary_AUSPointNeverAsksTheBCSource(t *testing.T) {
	bc := &fakeBCNetwork{stationsErr: errors.New("must not be asked")}
	st := borderSNOTEL
	st.Latitude, st.Longitude = redLat, redLon
	p := &fakeNormalsProvider{recent: map[string][]snotel.StationData{"1:WA:SNTL": waterDays("1:WA:SNTL", nil,
		snotel.Value{Date: "2026-12-29", Value: f64(10), Median: f64(8)})}}
	if _, err := newBCTestService([]Station{st}, p, bc).GetSnowpackSummary(redLat, redLon); err != nil {
		t.Fatal(err)
	}
	if len(bc.calls) != 0 {
		t.Errorf("asked the BC source %v for a Colorado point", bc.calls)
	}
}

func TestUsualPeak_MedianOfSeasonPeaksOnTheirMedianDay(t *testing.T) {
	past := map[int]map[string]float64{}
	// 11 full seasons peaking at 10 to 20 inches on April 1 to April 11, and one short season with a huge peak
	// that does not count.
	for i := 0; i <= 10; i++ {
		season := 2010 + i
		peakDay := time.Date(season, time.April, 1+i, 0, 0, 0, 0, time.UTC)
		days := map[string]float64{}
		for d := seasonStart(season); d.Before(seasonStart(season + 1)); d = d.AddDate(0, 0, 1) {
			w := float64(10+i) - 0.01*abs(d.Sub(peakDay).Hours()/24)
			days[d.Format(dateLayout)] = max(w, 0)
		}
		past[season] = days
	}
	past[2025] = map[string]float64{"2025-03-01": 99}
	got := usualPeak(past)
	if got == nil || got.WaterIn != 15 || got.Month != 4 || got.Day != 6 {
		t.Errorf("peak = %+v, want 15 in on April 6", got)
	}

	delete(past, 2010)
	delete(past, 2011)
	if got := usualPeak(past); got != nil {
		t.Errorf("peak with 9 seasons = %+v, want none", got)
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestBCNormals_EmptyRecordHasNoWaterAndNoNormal(t *testing.T) {
	src := NewRecordNormals(&fakeBCNetwork{}, nil, "")
	got, err := src.RecentWater(Station{ID: "X1"}, "2026-12-26", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 4 || got.Peak != nil {
		t.Fatalf("got %+v", got)
	}
	for _, d := range got.Days {
		if d.WaterIn != nil || d.NormalIn != nil || d.NormalYears != nil {
			t.Errorf("day %+v, want all missing", d)
		}
	}
}
