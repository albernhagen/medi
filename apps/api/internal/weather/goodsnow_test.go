package weather

import (
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

func TestGoodSnowReason_GivenEachThreshold_ThenAReasonOnlyWhenAllAreMet(t *testing.T) {
	const met = "9″ of dry snow by Friday, light wind"
	for _, tc := range []struct {
		name   string
		change func(*GoodSnowInputs, *AvalancheDanger)
		want   string
	}{
		{"all met", func(*GoodSnowInputs, *AvalancheDanger) {}, met},
		{"6 inches exactly", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.AverageInches = 6 }, "6″ of dry snow by Friday, light wind"},
		{"under 6 inches", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.AverageInches = 5.9 }, ""},
		{"12:1 exactly", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.SnowRatio = 12 }, met},
		{"wetter than 12:1", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.SnowRatio = 11.9 }, ""},
		{"gusts just under 25 mph", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.PeakGustMph = 24.9 }, met},
		{"25 mph gusts", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.PeakGustMph = 25 }, ""},
		{"freezing level at the area", func(in *GoodSnowInputs, _ *AvalancheDanger) { in.FreezingLevelFt = 10000 }, ""},
		{"Considerable both days", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Today, d.Tomorrow = 3, 3 }, met},
		{"High today", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Today = 4 }, ""},
		{"High tomorrow", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Tomorrow = 4 }, ""},
		{"Extreme today", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Today = 5 }, ""},
		{"Extreme tomorrow", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Tomorrow = 5 }, ""},
		{"an avalanche warning", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Warning = true }, ""},
		{"today's danger not known", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Today = 0 }, ""},
		{"tomorrow's danger not known", func(_ *GoodSnowInputs, d *AvalancheDanger) { d.Tomorrow = 0 }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := GoodSnowInputs{AverageInches: 9.2, SnowRatio: 14, PeakGustMph: 18, FreezingLevelFt: 7000, ElevationFt: 10000, LastDay: time.Friday}
			danger := AvalancheDanger{Today: 2, Tomorrow: 1}
			tc.change(&in, &danger)
			if got := (Today{GoodSnow: &in}).GoodSnowReason(danger); got != tc.want {
				t.Errorf("reason = %q, want %q", got, tc.want)
			}
		})
	}
	if got := (Today{}).GoodSnowReason(AvalancheDanger{Today: 1, Tomorrow: 1}); got != "" {
		t.Errorf("weather not known: %q, want none", got)
	}
}

// dryStormAnswer is 8 days of light, cold snow from GEM and ECMWF at 20°F (15:1), with 15 mph gusts and the
// freezing level at 5,000 ft. Hour 0 is midnight on Saturday 2026-12-26 in Denver; todayNow is hour 11.
func dryStormAnswer() *openmeteo.ForecastAPIResponse {
	const n = 8 * 24
	r := coldStormAnswer(8)
	h := &r.Hourly
	h.SnowfallNcepNbmConus, h.PrecipitationNcepNbmConus, h.Temperature2MNcepNbmConus = nil, nil, nil
	// 0.07 inches of Open-Meteo's 7:1 snow is 0.01 of water, so 0.15 of snow an hour and 10.8 in 3 days.
	h.SnowfallGemSeamless, h.PrecipitationGemSeamless, h.Temperature2MGemSeamless = hours(n, 0.07), hours(n, 0.01), hours(n, 20)
	h.SnowfallEcmwfIfs, h.PrecipitationEcmwfIfs, h.Temperature2MEcmwfIfs = hours(n, 0.07), hours(n, 0.01), hours(n, 20)
	h.WindGusts10MGemSeamless, h.WindGusts10MEcmwfIfs = hours(n, 15), hours(n, 15)
	h.FreezingLevelHeightGemSeamless, h.FreezingLevelHeightEcmwfIfs = hours(n, 5000), hours(n, 5000)
	return r
}

func todayAtTenThousandFeet(t *testing.T, r *openmeteo.ForecastAPIResponse) *Today {
	t.Helper()
	point := todayPoint
	point.Elevation = types.NewElevationFromFeet(10000)
	fetcher := &fakeFetcher{resp: r}
	today, err := newTestToday(&fakeForecastCache{}, fetcher).GetToday(point)
	if err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 {
		t.Errorf("forecast calls = %d, want 1", fetcher.calls)
	}
	return today
}

func TestGetToday_GivenADryStorm_ThenTheNext3DaysGoodSnowNumbers(t *testing.T) {
	r := dryStormAnswer()
	// A gust and a warm hour past the 3 days (from hour 83) don't count; ones inside do.
	*r.Hourly.WindGusts10MGemSeamless[100], *r.Hourly.FreezingLevelHeightGemSeamless[100] = 80, 20000
	*r.Hourly.WindGusts10MGemSeamless[60], *r.Hourly.FreezingLevelHeightGemSeamless[60] = 25, 7000
	in := todayAtTenThousandFeet(t, r).GoodSnow
	if in == nil {
		t.Fatal("no good-snow numbers")
	}
	// Gusts: the middle of 25 and 15. Freezing level: the middle of 7,000 and 5,000 at that hour. The 3 days
	// end at 11:00 on Tuesday the 29th.
	if !near(in.AverageInches, 10.8) || in.SnowRatio != 15 || in.PeakGustMph != 20 || in.FreezingLevelFt != 6000 ||
		!near(in.ElevationFt, 10000) || in.LastDay != time.Tuesday {
		t.Errorf("good-snow numbers = %+v", in)
	}
}

func TestGetToday_GivenANumberTheGoodSnowRuleNeedsIsMissing_ThenNoGoodSnow(t *testing.T) {
	for name, change := range map[string]func(r *openmeteo.ForecastAPIResponse){
		"no snow": func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.SnowfallGemSeamless, r.Hourly.SnowfallEcmwfIfs = nil, nil
		},
		"no water": func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.PrecipitationGemSeamless, r.Hourly.PrecipitationEcmwfIfs = nil, nil
		},
		"no gusts": func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.WindGusts10MGemSeamless, r.Hourly.WindGusts10MEcmwfIfs = nil, nil
		},
		"dry 3 days": func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.SnowfallGemSeamless, r.Hourly.SnowfallEcmwfIfs = hours(192, 0), hours(192, 0)
			r.Hourly.PrecipitationGemSeamless, r.Hourly.PrecipitationEcmwfIfs = hours(192, 0), hours(192, 0)
		},
		"one hour without a freezing level": func(r *openmeteo.ForecastAPIResponse) {
			r.Hourly.FreezingLevelHeightGemSeamless[40], r.Hourly.FreezingLevelHeightEcmwfIfs[40] = nil, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := dryStormAnswer()
			change(r)
			if in := todayAtTenThousandFeet(t, r).GoodSnow; in != nil {
				t.Errorf("good-snow numbers = %+v, want none", in)
			}
		})
	}
}

func TestGetToday_GivenTheFreezingLevelByHour_ThenAThawNoteOnlyWhenItRisesAboveTheArea(t *testing.T) {
	type hour struct {
		at    int
		level float64
		wet   bool
	}
	for _, tc := range []struct {
		name  string
		hours []hour
		date  string
		wet   bool
		text  string
	}{
		{"stays below", nil, "", false, ""},
		{"level with the area", []hour{{40, 10000, true}}, "", false, ""},
		{"above, dry", []hour{{38, 11000, false}}, "2026-12-27", false, "Thaw Sun afternoon"},
		{"above, wet", []hour{{38, 11000, true}}, "2026-12-27", true, "Rain possible Sun afternoon"},
		{"dry first, wet later that day", []hour{{33, 11000, false}, {42, 11000, true}}, "2026-12-27", true, "Rain possible Sun evening"},
		{"wet only on a later day", []hour{{33, 11000, false}, {60, 11000, true}}, "2026-12-27", false, "Thaw Sun morning"},
		{"before dawn", []hour{{50, 11000, false}}, "2026-12-28", false, "Thaw early Mon"},
		{"above now", []hour{{11, 11000, false}}, "2026-12-26", false, "Thaw Sat morning"},
		{"earlier today only", []hour{{10, 11000, true}}, "", false, ""},
		{"the last hour of the 3 days", []hour{{82, 11000, false}}, "2026-12-29", false, "Thaw Tue morning"},
		{"past the 3 days", []hour{{83, 11000, true}}, "", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := dryStormAnswer()
			h := &r.Hourly
			h.PrecipitationGemSeamless, h.PrecipitationEcmwfIfs = hours(192, 0), hours(192, 0)
			for _, x := range tc.hours {
				*h.FreezingLevelHeightGemSeamless[x.at], *h.FreezingLevelHeightEcmwfIfs[x.at] = x.level, x.level
				if x.wet {
					*h.PrecipitationGemSeamless[x.at] = 0.02 // 0.01 on average with ECMWF's 0
				}
			}
			note := todayAtTenThousandFeet(t, r).Thaw
			if tc.date == "" {
				if note != nil {
					t.Fatalf("note = %+v, want none", note)
				}
				return
			}
			if note == nil || note.Date() != tc.date || note.Precipitation != tc.wet || note.Text() != tc.text {
				t.Errorf("note = %+v, want %s %q", note, tc.date, tc.text)
			}
		})
	}
}
