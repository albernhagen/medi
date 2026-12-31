package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/types"
	"medi/internal/weather"
)

// Each area's default elevation in the email (MEDI-652).

var elevationNow = time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)

// rainAtThePass is 8 days in Denver of light rain at 35°F from four models, with the freezing level at
// 12,000 ft, saved for a point at 11,018 ft. Higher up the same water falls as snow.
func rainAtThePass() *openmeteo.ForecastAPIResponse {
	const n = 8 * 24
	saved := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	hourly := func(v float64) []*float64 {
		out := make([]*float64, n)
		for i := range out {
			out[i] = pf(v)
		}
		return out
	}
	for i := range n {
		saved.Hourly.Time = append(saved.Hourly.Time, time.Date(2026, 12, 26, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	h := &saved.Hourly
	h.PrecipitationGemSeamless, h.SnowfallGemSeamless, h.Temperature2MGemSeamless = hourly(0.02), hourly(0), hourly(35)
	h.PrecipitationEcmwfIfs, h.SnowfallEcmwfIfs, h.Temperature2MEcmwfIfs = hourly(0.03), hourly(0), hourly(35)
	h.FreezingLevelHeightGemSeamless, h.WindGusts10MGemSeamless = hourly(12000), hourly(15)
	return saved
}

// elevationForecasts reads rainAtThePass for a point at 11,018 ft, as the job does: the bundle and the table
// at the point's own elevation, and heights over the same saved answer. builds counts the bundles.
func elevationForecasts(t *testing.T, cache weather.CachedForecastProvider) (f *forecasts, builds *int) {
	t.Helper()
	cfg := &config.Config{}
	cfg.App.ForecastDays = 16
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := func() time.Time { return elevationNow }
	h := newHeights(cfg, cache, denver{}, now, logger)
	builds = new(int)
	f = newTestForecasts(func(p types.ForecastPoint) (*summary.Bundle, error) {
		*builds++
		forecast, err := h.days.GetForecast(p)
		if err != nil {
			return nil, err
		}
		b := redMountainBundle()
		b.Days = []string{"2026-12-26", "2026-12-27", "2026-12-28"}
		b.Weather = summary.MapWeather(forecast, b.Days)
		return b, nil
	}, nil)
	f.locate = func(lat, lon float64) (*types.ForecastPoint, error) {
		return &types.ForecastPoint{Coordinates: types.Coords{Latitude: lat, Longitude: lon}, Elevation: types.NewElevationFromFeet(11018)}, nil
	}
	f.now = now
	f.glance = func(p types.ForecastPoint) (*weather.Today, error) { return h.today.GetToday(p) }
	f.heights = h.at
	f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) { return goodSnowForecast(2, 3), nil }
	return f, builds
}

func at(feet float64) digest.Area {
	a := redMountainArea
	a.DefaultElevationFeet = &feet
	return a
}

func TestForecastsForGivenTwoDefaultsAtOnePointThenEachAreasWeatherIsAtItsOwn(t *testing.T) {
	f, builds := elevationForecasts(t, savedForecast{rainAtThePass()})
	read := func(a digest.Area) digest.Forecast {
		t.Helper()
		fc, err := f.For(context.Background(), a)
		if err != nil || fc.Outlook == nil || fc.Outlook.Snow3d == nil || len(fc.Weather) != 3 || fc.Weather[0].SnowHighIn == nil {
			t.Fatalf("forecast %+v, %v", fc, err)
		}
		return fc
	}
	high, own, higher := read(at(13018)), read(redMountainArea), read(at(15018))
	if *builds != 1 {
		t.Errorf("%d reads of the point, want one for every default", *builds)
	}
	if own.Outlook.Snow3d.AverageIn != 0 || *own.Weather[0].SnowHighIn != 0 || own.Outlook.ThawNote == "" || own.Outlook.GoodSnow != "" {
		t.Errorf("own elevation: outlook %+v, day %+v; want rain, a thaw and no good snow", own.Outlook, own.Weather[0])
	}
	for name, fc := range map[string]digest.Forecast{"13,018 ft": high, "15,018 ft": higher} {
		if *fc.Weather[0].SnowHighIn == 0 || fc.Weather[0].SnowType == "" || fc.Outlook.ThawNote != "" {
			t.Errorf("%s: outlook %+v, day %+v; want snow and no thaw", name, fc.Outlook, fc.Weather[0])
		}
		if fc.DangerToday != own.DangerToday || !reflect.DeepEqual(fc.Avalanche, own.Avalanche) || *fc.Weather[0].GustHighMph != *own.Weather[0].GustHighMph {
			t.Errorf("%s: danger, avalanche or gusts differ from the point's own", name)
		}
	}
	// It is colder higher up, so the same water makes more and drier snow.
	if high.Outlook.GoodSnow != "" || !strings.Contains(higher.Outlook.GoodSnow, "dry snow") {
		t.Errorf("good snow %q at 13,018 ft and %q at 15,018 ft, want it only at the higher", high.Outlook.GoodSnow, higher.Outlook.GoodSnow)
	}
	if higher.Outlook.Snow3d.AverageIn <= high.Outlook.Snow3d.AverageIn || *higher.Weather[0].SnowHighIn <= *high.Weather[0].SnowHighIn {
		t.Errorf("15,018 ft: %+v; 13,018 ft: %+v; want more snow higher up", higher.Outlook.Snow3d, high.Outlook.Snow3d)
	}
	if again := read(redMountainArea); !reflect.DeepEqual(again, own) {
		t.Errorf("own elevation changed to %+v, was %+v", again, own)
	}

	msg, err := digest.Compose("owner@example.com", []digest.AreaForecast{{Area: at(15018), Forecast: higher}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Body, "of dry snow by Tuesday") || strings.Contains(msg.Body, "Rain possible") {
		t.Errorf("the email isn't at the default elevation:\n%s", msg.Body)
	}
}

func TestForecastsForGivenADefaultThatCantBeWorkedOutThenThePointsOwnElevation(t *testing.T) {
	f, _ := elevationForecasts(t, savedForecast{rainAtThePass()})
	own, err := f.For(context.Background(), redMountainArea)
	if err != nil {
		t.Fatal(err)
	}
	// 18,000 ft is more than 6,000 ft above the point.
	if got, err := f.For(context.Background(), at(18000)); err != nil || !reflect.DeepEqual(got, own) {
		t.Errorf("out of range: %+v, %v; want %+v", got, err, own)
	}
	f.heights = func(types.ForecastPoint, float64) (*weather.Forecast, *weather.Today, error) {
		return nil, nil, errNotSaved
	}
	if got, err := f.For(context.Background(), at(13018)); err != nil || !reflect.DeepEqual(got, own) {
		t.Errorf("nothing saved: %+v, %v; want %+v", got, err, own)
	}
	// With no weather at the point there is nothing to work out, and nothing is asked.
	f = newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) {
		b := redMountainBundle()
		b.Weather = summary.WeatherSection{Missing: summary.MissingSourceFailed}
		return b, nil
	}, nil)
	f.heights = func(types.ForecastPoint, float64) (*weather.Forecast, *weather.Today, error) {
		t.Error("asked for a height with no weather")
		return nil, nil, errNotSaved
	}
	if got, err := f.For(context.Background(), at(13018)); err != nil || got.WeatherNote == "" || len(got.Weather) != 0 {
		t.Errorf("no weather: %+v, %v; want the note", got, err)
	}
}

// oldForecast is a cache whose only answer is past its fresh time.
type oldForecast struct{ savedForecast }

func (oldForecast) Cached(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return nil
}

func TestHeightsReadOnlyWhatTheRunHasSaved(t *testing.T) {
	cfg := &config.Config{}
	cfg.App.ForecastDays = 16
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	point := types.ForecastPoint{Elevation: types.NewElevationFromFeet(11018)}
	now := func() time.Time { return elevationNow }
	forecast, today, err := newHeights(cfg, oldForecast{savedForecast{rainAtThePass()}}, denver{}, now, logger).at(point, 13018)
	if err != nil || forecast.Derived == nil || forecast.Derived.ToFeet != 13018 || today.Next3d == nil {
		t.Errorf("an answer past its fresh time: %+v, %+v, %v; want it used", forecast, today, err)
	}
	if _, _, err := newHeights(cfg, savedForecast{}, denver{}, now, logger).at(point, 13018); !errors.Is(err, errNotSaved) {
		t.Errorf("nothing saved: %v, want errNotSaved and no call", err)
	}
	if _, _, err := newHeights(cfg, savedForecast{rainAtThePass()}, denver{}, now, logger).at(point, 18000); !errors.Is(err, weather.ErrElevationOutOfRange) {
		t.Errorf("18,000 ft: %v, want ErrElevationOutOfRange", err)
	}
}

func TestSavedAreasGivesTheDefaultElevationOnlyWhenItIsNotThePlacesOwn(t *testing.T) {
	store := areastest.NewStore()
	top, gone := 12518.0, 9000.0
	elevations := []areas.Elevation{{Label: "Pass", Feet: 11018}, {Label: "Top", Feet: 12518}}
	for uid, a := range map[string]areas.Area{
		"with":     {PlaceID: "P1", ElevationFeet: 11018, Elevations: elevations, DefaultElevationFeet: &top},
		"without":  {PlaceID: "P1", ElevationFeet: 11018, Elevations: elevations},
		"removed":  {PlaceID: "P1", ElevationFeet: 11018, Elevations: elevations, DefaultElevationFeet: &gone},
		"unlinked": {Elevations: elevations, DefaultElevationFeet: &top},
	} {
		if _, err := store.Create(context.Background(), uid, a, 1); err != nil {
			t.Fatal(err)
		}
		list, err := savedAreas{store: store}.List(context.Background(), uid)
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: %+v, %v", uid, list, err)
		}
		got := list[0].DefaultElevationFeet
		if uid == "with" && (got == nil || *got != top) || uid != "with" && got != nil {
			t.Errorf("%s: default %v", uid, got)
		}
	}
}
