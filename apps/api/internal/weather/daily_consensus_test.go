package weather

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"medi/internal/types"
)

func fixtureForecast(t *testing.T, now string) *Forecast {
	t.Helper()
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	f, err := mapForecastAPIResponseToForecast(todayPoint, ModelGfsSeamless, readForecastAnswer(t, "testdata/openmeteo_forecast_response.json"), at)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Claude's wind and freezing level are the Areas page's: the same models, hours and average.
func TestDailyConsensus_GivenTheAreasPagesDays_ThenTheSameWindAndFreezingLevel(t *testing.T) {
	const now = "2026-02-19T20:00:00Z"
	days := DailyConsensus(fixtureForecast(t, now), WaterAdjustment{})
	for i, glance := range daysAt(t, readForecastAnswer(t, "testdata/openmeteo_forecast_response.json"), now) {
		if days[i].Date != glance.Date {
			t.Fatalf("day %d is %s, want %s", i, days[i].Date, glance.Date)
		}
		if got, want := days[i].WindMph.Average, glance.WindMph.Average; got != want {
			t.Errorf("%s: wind %v, want %v", glance.Date, got, want)
		}
		if got, want := days[i].FreezingFt.Average, glance.FreezingFt.Average; got != want {
			t.Errorf("%s: freezing level %v, want %v", glance.Date, got, want)
		}
	}
}

func TestDailyConsensus_GivenAPartialDayOrAModelOutOfConsensus_ThenItCountsInNoAverage(t *testing.T) {
	inches := types.NewPrecipitationFromInches
	day := DailyForecast{
		TotalSnowfall:      ModelValues[types.Precipitation]{ModelGfsSeamless: inches(4), ModelEcmwIfs: inches(8), ModelNcepRrfsConus: inches(1), ModelNcepAigfs025: inches(40)},
		TotalPrecipitation: ModelValues[types.Precipitation]{ModelGfsSeamless: inches(0.4), ModelIconSeamless: inches(9)},
		MaxWindGusts:       ModelValues[types.WindSpeed]{ModelGfsSeamless: types.NewWindSpeedFromMph(30), ModelEcmwIfs: types.NewWindSpeedFromMph(-1)},
		PartialDay:         ModelValues[bool]{ModelNcepRrfsConus: true},
	}
	days := DailyConsensus(&Forecast{DailyForecasts: []DailyForecast{day, {}}}, WaterAdjustment{})
	got := days[0]
	if s := got.Snow; s.Average != 6 || s.Low != 4 || s.High != 8 || !slices.Equal(s.Models, []string{ModelEcmwIfs, ModelGfsSeamless}) {
		t.Errorf("snow = %+v, want ECMWF and GFS", s)
	}
	// ICON has water but no snow total, so it isn't on the card.
	if w := got.Water; w.Average != 0.4 || !slices.Equal(w.Models, []string{ModelGfsSeamless}) {
		t.Errorf("water = %+v, want GFS alone", w)
	}
	if g := got.GustMph; g.Middle != 30 || len(g.Models) != 1 {
		t.Errorf("gust = %+v: a model without gusts must not count as -1", g)
	}
	if got.HighF != nil || got.WindMph != nil || got.FreezingFt != nil || got.Sky != "" || got.AdjustedSnow != nil {
		t.Errorf("values nothing was sent for: %+v", got)
	}
	total := TotalOf(days)
	if total.Days != 1 || total.Snow != 6 || *total.Water != 0.4 || total.AdjustedSnow != nil {
		t.Errorf("total = %+v, want the first day only", total)
	}
	if TotalOf(days[1:]) != nil {
		t.Error("a total of days no model covers")
	}
}

func TestHourlyConsensus_GivenAModelThatStops_ThenItLeavesTheRunningTotalForGood(t *testing.T) {
	hour := func(gfs, ecmwf float64) HourlyForecast {
		h := HourlyForecast{Snowfall: ModelValues[types.Precipitation]{ModelGfsSeamless: types.NewPrecipitationFromInches(gfs)}}
		if ecmwf >= 0 {
			h.Snowfall[ModelEcmwIfs] = types.NewPrecipitationFromInches(ecmwf)
		}
		return h
	}
	hours := HourlyConsensus(&Forecast{DailyForecasts: []DailyForecast{
		{HourlyForecasts: []HourlyForecast{hour(1, 3)}}, {HourlyForecasts: []HourlyForecast{hour(1, -1), hour(1, 5)}},
	}})
	var got []float64
	for _, h := range hours {
		got = append(got, h.SnowTotal.Average)
	}
	if !slices.Equal(got, []float64{2, 2, 3}) {
		t.Errorf("running averages = %v, want 2, then GFS alone at 2 and 3", got)
	}
}

// The web's day-strip.test.ts reads the same file, so the two rules can't drift apart.
func TestCardSky_GivenTheDaysTheWebsTestHas_ThenTheWordsAreTheSame(t *testing.T) {
	raw, err := os.ReadFile("testdata/day_card_sky.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Days []struct {
			Name  string
			Codes []*int
			Sky   *SkyWord
		}
		Codes map[int]*SkyWord
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	word := func(w *SkyWord) SkyWord {
		if w == nil {
			return ""
		}
		return *w
	}
	for _, day := range file.Days {
		hours := make([]HourlyForecast, len(day.Codes))
		for i, code := range day.Codes {
			hours[i] = HourlyForecast{Start: time.Date(2026, 3, 1, i, 0, 0, 0, time.UTC), Conditions: &PointConditions{WeatherCode: code}}
		}
		if got := cardSky(hours); got != word(day.Sky) {
			t.Errorf("%s: %q, want %q", day.Name, got, word(day.Sky))
		}
	}
	if len(file.Days) == 0 || len(file.Codes) != 100 {
		t.Fatalf("%d days and %d codes", len(file.Days), len(file.Codes))
	}
	for code, want := range file.Codes {
		if got := codeSky(code); got != word(want) {
			t.Errorf("code %d: %q, want %q", code, got, word(want))
		}
	}
}
