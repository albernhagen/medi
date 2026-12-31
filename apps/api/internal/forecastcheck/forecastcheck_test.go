package forecastcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

const gfs, nbm = weather.ModelGfsSeamless, weather.ModelNcepNbmConus

// answer is a saved forecast of days whole days from start, with 0.01 in of water an hour from GFS. NBM's
// water stops after nbmHours.
func answer(t *testing.T, zone, start string, days, nbmHours int, fetchedAt time.Time) *openmeteo.StoredAnswer {
	t.Helper()
	first, err := time.Parse(time.DateOnly, start)
	if err != nil {
		t.Fatal(err)
	}
	var times []string
	var water, nbmWater, temperature []any
	for i := range days * 24 {
		times = append(times, first.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
		water, temperature = append(water, 0.01), append(temperature, 20)
		if i < nbmHours {
			nbmWater = append(nbmWater, 0.0)
		} else {
			nbmWater = append(nbmWater, nil)
		}
	}
	body, err := json.Marshal(map[string]any{"timezone": zone, "elevation": 3400, "hourly": map[string]any{
		"time":                         times,
		"precipitation_gfs_seamless":   water,
		"snowfall_gfs_seamless":        water,
		"temperature_2m_gfs_seamless":  temperature,
		"precipitation_ncep_nbm_conus": nbmWater,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return &openmeteo.StoredAnswer{Body: body, FetchedAt: fetchedAt}
}

type fakes struct {
	points     []areas.Point
	unreadable int
	listErr    error
	answers    map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer
	answerErr  map[openmeteo.RoundedPoint]error
	byKey      map[string]*openmeteo.StoredAnswer
	byKeyErr   error
	putErr     map[openmeteo.RoundedPoint]error
	since      time.Time
	records    []Record
}

func (f *fakes) ListPoints(context.Context, int) ([]areas.Point, int, error) {
	return f.points, f.unreadable, f.listErr
}

func (f *fakes) LatestForecast(_ context.Context, p openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error) {
	f.since = since
	return f.answers[p], f.answerErr[p]
}

func (f *fakes) Get(_ context.Context, key string) (*openmeteo.StoredAnswer, error) {
	return f.byKey[key], f.byKeyErr
}

func (f *fakes) Put(_ context.Context, r Record) error {
	if err := f.putErr[r.Point]; err != nil {
		return err
	}
	f.records = append(f.records, r)
	return nil
}

func (f *fakes) Create(ctx context.Context, r Record) (bool, error) {
	for _, have := range f.records {
		if have.Point == r.Point && have.IssueDate == r.IssueDate {
			return false, nil
		}
	}
	return true, f.Put(ctx, r)
}

var now = time.Date(2026, 12, 30, 14, 50, 0, 0, time.UTC)

func runWith(t *testing.T, f *fakes) (Report, string, error) {
	t.Helper()
	var logs bytes.Buffer
	report, err := NewService(f, f, f, slog.New(slog.NewTextHandler(&logs, nil)), func() time.Time { return now }).Run(context.Background())
	return report, logs.String(), err
}

func TestDaysAheadCountFromTheLocalDateOfTheFetch(t *testing.T) {
	cases := map[string]struct {
		zone, start, fetched string
		issued               string
		first, last          int // days ahead GFS has
	}{
		"just before midnight in Denver": {"America/Denver", "2026-12-30", "2026-12-31T06:59:59Z", "2026-12-30", 0, 13},
		"just after midnight in Denver":  {"America/Denver", "2026-12-31", "2026-12-31T07:00:00Z", "2026-12-31", 0, 13},
		// Open-Meteo answered after midnight a request sent before it: its first day is tomorrow.
		"an answer that starts tomorrow": {"America/Denver", "2026-12-31", "2026-12-31T06:59:59Z", "2026-12-30", 1, 14},
		// 06:30 UTC is still the 29th in Vancouver, and already the 30th in New York.
		"Vancouver, late evening": {"America/Vancouver", "2026-12-29", "2026-12-30T06:30:00Z", "2026-12-29", 0, 13},
		"New York, early morning": {"America/New_York", "2026-12-30", "2026-12-30T06:30:00Z", "2026-12-30", 0, 13},
		// The clocks go forward on 2026-03-08: that date must still count as one day.
		"across a clock change": {"America/Denver", "2026-03-07", "2026-03-07T13:00:00Z", "2026-03-07", 0, 13},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fetched, err := time.Parse(time.RFC3339, tc.fetched)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := openmeteo.DecodeForecast(*answer(t, tc.zone, tc.start, 14, 0, fetched))
			if err != nil {
				t.Fatal(err)
			}
			r, err := newRecord(openmeteo.RoundPoint(37.9, -107.7), resp)
			if err != nil {
				t.Fatal(err)
			}
			if r.IssueDate != tc.issued || r.TimeZone != tc.zone {
				t.Errorf("issued %s in %s, want %s in %s", r.IssueDate, r.TimeZone, tc.issued, tc.zone)
			}
			water := r.Models[gfs].Water
			if len(water) != tc.last-tc.first+1 {
				t.Errorf("GFS has %d days, want %d to %d: %v", len(water), tc.first, tc.last, water)
			}
			for day := tc.first; day <= tc.last; day++ {
				if v, ok := water[day]; !ok || math.Abs(v-0.24) > 1e-9 {
					t.Errorf("day %d = %v, %v; want 0.24", day, v, ok)
				}
			}
		})
	}
}

func TestRecordStopsAtDay14AndLeavesOutWhatAModelDoesNotCover(t *testing.T) {
	resp, err := openmeteo.DecodeForecast(*answer(t, "America/Denver", "2026-12-30", 16, 30, now))
	if err != nil {
		t.Fatal(err)
	}
	r, err := newRecord(openmeteo.RoundPoint(37.9, -107.7), resp)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Models[gfs].Water); n != 15 {
		t.Errorf("GFS has %d days, want 15 (0 to 14)", n)
	}
	// NBM's 30 hours are one whole day of real zeros and a part of the next.
	if got := r.Models[nbm].Water; len(got) != 1 || got[0] != 0 {
		t.Errorf("NBM water = %v, want only day 0, at 0", got)
	}
	if got := r.Models[nbm].Snow; len(got) != 0 {
		t.Errorf("NBM snow = %v, want none: it sent no snowfall", got)
	}
	if _, ok := r.Models[weather.ModelEcmwIfs]; ok {
		t.Error("a model with no values must not be in the record")
	}
	if r.ElevationMeters != 3400 {
		t.Errorf("elevation = %v", r.ElevationMeters)
	}
}

func TestRecordHoldsTheIssueDatesWeather(t *testing.T) {
	body, err := os.ReadFile("../weather/testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, issued := range []string{"2026-02-19", "2026-02-20"} {
		fetched, err := time.Parse(time.RFC3339, issued+"T14:30:00Z")
		if err != nil {
			t.Fatal(err)
		}
		resp, err := openmeteo.DecodeForecast(openmeteo.StoredAnswer{Body: body, FetchedAt: fetched})
		if err != nil {
			t.Fatal(err)
		}
		r, err := newRecord(openmeteo.RoundPoint(37.9, -107.7), resp)
		if err != nil {
			t.Fatal(err)
		}
		want := weather.WeatherOn(resp, issued)
		gusts := 0
		for _, m := range weather.AllModels {
			got := r.Models[m.ID].Today
			if !reflect.DeepEqual(got, want[m.ID]) || got.WindMph == nil || got.LowF == nil {
				t.Errorf("%s: %s = %+v, want that date's weather", issued, m.ID, got)
			}
			if got.GustMph != nil {
				gusts++
			}
		}
		// AIFS and AIGFS send no gusts.
		if gusts != 6 {
			t.Errorf("%s: %d models have a gust, want 6", issued, gusts)
		}
	}
}

// Weather alone makes no record, but beside another model's water it is kept.
func TestRecordNeedsWaterOrSnow(t *testing.T) {
	saved := answer(t, "America/Denver", "2026-12-30", 1, 0, now)
	resp, err := openmeteo.DecodeForecast(*saved)
	if err != nil {
		t.Fatal(err)
	}
	resp.Hourly.Temperature2MIconSeamless = resp.Hourly.Temperature2MGfsSeamless
	r, err := newRecord(openmeteo.RoundPoint(37.9, -107.7), resp)
	if err != nil {
		t.Fatal(err)
	}
	icon := r.Models[weather.ModelIconSeamless]
	if len(icon.Water) != 0 || icon.Today.LowF == nil || *icon.Today.LowF != 20 {
		t.Errorf("ICON = %+v, want only its temperature", icon)
	}
	resp.Hourly.PrecipitationGfsSeamless, resp.Hourly.SnowfallGfsSeamless = nil, nil
	if r, err := newRecord(openmeteo.RoundPoint(37.9, -107.7), resp); err == nil {
		t.Errorf("record = %+v, want an error: no model has water or snow", r)
	}
}

func TestRunWritesOneRecordPerRoundedPoint(t *testing.T) {
	a, b := openmeteo.RoundPoint(37.90, -107.71), openmeteo.RoundPoint(51.30, -117.52)
	f := &fakes{
		points: []areas.Point{{Latitude: 37.8986, Longitude: -107.7123}, {Latitude: 51.3, Longitude: -117.52}, {Latitude: 37.9012, Longitude: -107.7088}},
		answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{
			a: answer(t, "America/Denver", "2026-12-30", 14, 0, now),
			b: answer(t, "America/Vancouver", "2026-12-30", 14, 0, now),
		},
	}
	report, _, err := runWith(t, f)
	if err != nil || report != (Report{Points: 2, Written: 2}) {
		t.Fatalf("report = %+v, err = %v", report, err)
	}
	if len(f.records) != 2 || f.records[0].Point != a || f.records[1].Point != b {
		t.Errorf("records = %+v", f.records)
	}
	if want := now.Add(-24 * time.Hour); !f.since.Equal(want) {
		t.Errorf("asked for answers since %v, want %v", f.since, want)
	}
}

// The record's snow is the depth the forecast page showed, which counts the air aloft.
func TestRunWorksSnowOutWithTheUpperAirSavedBesideTheForecast(t *testing.T) {
	p := openmeteo.RoundPoint(37.9, -107.7)
	saved := answer(t, "America/Denver", "2026-12-30", 14, 0, now)
	forecast, err := openmeteo.DecodeForecast(*saved)
	if err != nil {
		t.Fatal(err)
	}
	// 40 mph of 60°F wind over 20°F takes the most, 6, off the ratio of 15.
	upperAir := map[string]any{"time": forecast.Hourly.Time}
	for _, name := range []string{"temperature_650hPa", "wind_speed_650hPa"} {
		column := make([]float64, len(forecast.Hourly.Time))
		for i := range column {
			column[i] = map[string]float64{"temperature_650hPa": 60, "wind_speed_650hPa": 40}[name]
		}
		upperAir[name] = column
	}
	body, err := json.Marshal(map[string]any{"hourly": upperAir})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		saved *openmeteo.StoredAnswer
		ratio float64
	}{
		"saved":              {&openmeteo.StoredAnswer{Body: body, FetchedAt: now}, 9},
		"none":               {nil, 15},
		"over a day too old": {&openmeteo.StoredAnswer{Body: body, FetchedAt: now.Add(-25 * time.Hour)}, 15},
	} {
		f := &fakes{
			points:  []areas.Point{{Latitude: 37.9, Longitude: -107.7}},
			answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{p: saved},
			byKey:   map[string]*openmeteo.StoredAnswer{p.UpperAirKey(forecast): tc.saved},
		}
		if report, _, err := runWith(t, f); err != nil || report.Written != 1 {
			t.Fatalf("%s: report = %+v, err = %v", name, report, err)
		}
		// 0.01 in an hour of Open-Meteo's 7:1 snow.
		if got, want := f.records[0].Models[gfs].Snow[0], 0.24/7*tc.ratio; math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: day 0 snow = %v, want %v", name, got, want)
		}
	}
	f := &fakes{points: []areas.Point{{Latitude: 37.9, Longitude: -107.7}},
		answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{p: saved}, byKeyErr: errors.New("read failed")}
	if report, _, err := runWith(t, f); err != nil || report.Failed != 1 || len(f.records) != 0 {
		t.Errorf("read failed: report = %+v, err = %v, want no record", report, err)
	}
}

func TestRunGoesOnPastPointsThatFailOrHaveNoAnswer(t *testing.T) {
	point := func(i int) openmeteo.RoundedPoint {
		return openmeteo.RoundedPoint{LatE2: 3700 + int64(i), LonE2: -10700}
	}
	good := answer(t, "America/Denver", "2026-12-30", 14, 0, now)
	f := &fakes{
		answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{
			point(1): {Body: []byte("not json"), FetchedAt: now},
			point(2): answer(t, "Not/AZone", "2026-12-30", 14, 0, now),
			point(3): answer(t, "America/Denver", "2026-12-30", 0, 0, now),
			point(4): good, point(6): good,
		},
		answerErr: map[openmeteo.RoundedPoint]error{point(5): errors.New("read failed")},
		putErr:    map[openmeteo.RoundedPoint]error{point(4): errors.New("write failed")},
	}
	for i := range 7 {
		f.points = append(f.points, areas.Point{Latitude: point(i).Latitude(), Longitude: point(i).Longitude()})
	}
	report, logs, err := runWith(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Report{Points: 7, Written: 1, NoAnswer: 1, Failed: 5}); report != want {
		t.Errorf("report = %+v, want %+v", report, want)
	}
	if len(f.records) != 1 || f.records[0].Point != point(6) {
		t.Errorf("records = %+v, want only the last point's", f.records)
	}
	for _, want := range []string{
		"no saved forecast for the point; skipped\" latitude=37 longitude=-107",
		"latitude=37.01", "latitude=37.02", "latitude=37.03", "write failed", "read failed",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}
}

// Someone opens the page last evening, after that day's run, and nobody does today.
func TestRunNeverReplacesAnEarlierDaysRecord(t *testing.T) {
	p := openmeteo.RoundPoint(37.9, -107.7)
	evening := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC) // 18:00 on the 29th in Denver
	f := &fakes{
		points:  []areas.Point{{Latitude: 37.9, Longitude: -107.7}},
		answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{p: answer(t, "America/Denver", "2026-12-29", 14, 0, evening)},
	}
	report, _, err := runWith(t, f)
	if err != nil || report != (Report{Points: 1, Written: 1}) || len(f.records) != 1 || f.records[0].IssueDate != "2026-12-29" {
		t.Fatalf("with no record for the 29th: report = %+v, err = %v, records = %+v", report, err, f.records)
	}
	morning := evening.Add(-10 * time.Hour)
	f.records[0].FetchedAt = morning
	report, _, err = runWith(t, f)
	if err != nil || report != (Report{Points: 1, Kept: 1}) || len(f.records) != 1 || !f.records[0].FetchedAt.Equal(morning) {
		t.Errorf("with the morning's record: report = %+v, err = %v, records = %+v", report, err, f.records)
	}
}

func TestRunNeverStoresARecordWithNoModel(t *testing.T) {
	p := openmeteo.RoundPoint(37.9, -107.7)
	empty := &openmeteo.StoredAnswer{Body: []byte(`{"timezone":"America/Denver","hourly":{"time":["2026-12-30T00:00"]}}`), FetchedAt: now}
	f := &fakes{points: []areas.Point{{Latitude: 37.9, Longitude: -107.7}}, answers: map[openmeteo.RoundedPoint]*openmeteo.StoredAnswer{p: empty}}
	report, _, err := runWith(t, f)
	if err != nil || report.Failed != 1 || len(f.records) != 0 {
		t.Errorf("report = %+v, err = %v, records = %v", report, err, f.records)
	}
}

func TestRunReportsAreasItCouldNotRead(t *testing.T) {
	if report, _, err := runWith(t, &fakes{unreadable: 2}); err != nil || report.Failed != 2 {
		t.Errorf("report = %+v, err = %v", report, err)
	}
	if _, _, err := runWith(t, &fakes{listErr: errors.New("down")}); err == nil {
		t.Error("want an error when the areas can't be read")
	}
}
