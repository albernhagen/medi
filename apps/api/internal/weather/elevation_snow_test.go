package weather

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// Snow at another elevation starts from the snow at the place's own (MEDI-815, ADR-0317): going up never gives
// less of it, going down never more, and the place's own height gives the stored forecast.

// ownFeet and highFeet are Red Mountain Pass and the elevation Andy compared it with.
const (
	ownFeet  = 11087.0
	highFeet = 12000.0
)

func readForecastAnswer(t *testing.T, path string) *openmeteo.ForecastAPIResponse {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

// recordedPass is Open-Meteo's answer for Red Mountain Pass on 2026-12-29, trimmed to 2027-01-01T23:00 to
// 2027-01-04T04:00. NBM's snowfall has hours with no water.
func recordedPass(t *testing.T) *openmeteo.ForecastAPIResponse {
	return readForecastAnswer(t, "testdata/openmeteo_red_mountain_pass_2026-12-29_response.json")
}

// archivedPass is 60 days of NBM and GFS at Red Mountain Pass from the snow ratio fit data, with GFS's air
// aloft. The file has no rain and no GFS water: rain is NBM's water at Medi's own rain share, and GFS gets
// NBM's water split at its own temperature.
func archivedPass(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	data := readFitData(t)
	for _, p := range data.Points {
		if p.ID != "red-mountain-pass" {
			continue
		}
		r := &openmeteo.ForecastAPIResponse{Timezone: "UTC", Elevation: p.Elevation}
		h := &r.Hourly
		h.Time = data.Time
		h.Temperature2MNcepNbmConus, h.PrecipitationNcepNbmConus, h.SnowfallNcepNbmConus = p.NBM["temperature_2m"], p.NBM["precipitation"], p.NBM["snowfall"]
		h.Temperature2MGfsSeamless, h.PrecipitationGfsSeamless = p.GFS["temperature_2m"], p.NBM["precipitation"]
		for i := range data.Time {
			water := *h.PrecipitationNcepNbmConus[i]
			h.RainNcepNbmConus = append(h.RainNcepNbmConus, ptr(water*(1-snowShare(*h.Temperature2MNcepNbmConus[i]))))
			share := snowShare(*h.Temperature2MGfsSeamless[i])
			h.RainGfsSeamless = append(h.RainGfsSeamless, ptr(water*(1-share)))
			h.SnowfallGfsSeamless = append(h.SnowfallGfsSeamless, ptr(water*share*OpenMeteoSnowRatio))
		}
		columns := map[string][]*float64{}
		for name, column := range p.GFS {
			columns[name] = column
		}
		r.UpperAir = &openmeteo.UpperAirAPIResponse{Hourly: openmeteo.EnsembleHourly{Time: data.Time, Columns: columns}}
		return r
	}
	t.Fatal("no red-mountain-pass in the fit data")
	return nil
}

// oddAnswer has every mix of odd water, rain and snowfall at each of a few temperatures, for NBM, RRFS and GFS,
// under warm wind: missing values, snow with no water, snow water a little or far over the water, rain over the
// water, values below 0, freezing rain and snow at 45°F.
func oddAnswer() *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "UTC", Elevation: 3392}
	h := &r.Hourly
	start := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for _, f := range []*float64{ptr(-20), ptr(17), ptr(25), ptr(31), ptr(33.3), ptr(36), ptr(45), nil} {
		for _, water := range []*float64{nil, ptr(-0.01), ptr(0), ptr(0.001), ptr(0.1)} {
			for _, rain := range []*float64{nil, ptr(-0.001), ptr(0), ptr(0.04), ptr(0.1), ptr(0.104)} {
				for _, snow := range []*float64{nil, ptr(-0.01), ptr(0), ptr(0.047), ptr(0.42), ptr(0.704), ptr(3)} {
					i := len(h.Time)
					h.Time = append(h.Time, start.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
					h.Temperature2MNcepNbmConus = append(h.Temperature2MNcepNbmConus, f)
					h.Temperature2MNcepRrfsConus = append(h.Temperature2MNcepRrfsConus, f)
					h.Temperature2MGfsSeamless = append(h.Temperature2MGfsSeamless, f)
					h.PrecipitationNcepNbmConus = append(h.PrecipitationNcepNbmConus, water)
					h.PrecipitationNcepRrfsConus = append(h.PrecipitationNcepRrfsConus, water)
					h.PrecipitationGfsSeamless = append(h.PrecipitationGfsSeamless, water)
					h.RainNcepNbmConus = append(h.RainNcepNbmConus, rain)
					h.RainNcepRrfsConus = append(h.RainNcepRrfsConus, rain)
					h.RainGfsSeamless = append(h.RainGfsSeamless, rain)
					h.SnowfallNcepNbmConus = append(h.SnowfallNcepNbmConus, snow)
					h.SnowfallNcepRrfsConus = append(h.SnowfallNcepRrfsConus, snow)
					h.SnowfallGfsSeamless = append(h.SnowfallGfsSeamless, snow)
				}
			}
		}
	}
	// RRFS's columns stop early, as a model past its forecast length does.
	h.SnowfallNcepRrfsConus = h.SnowfallNcepRrfsConus[:len(h.Time)-5]
	n := len(h.Time)
	r.UpperAir = &openmeteo.UpperAirAPIResponse{Hourly: openmeteo.EnsembleHourly{Time: h.Time,
		Columns: map[string][]*float64{"temperature_650hPa": filled(n, 30), "wind_speed_650hPa": filled(n, 45)}}}
	return r
}

// oddNbmBlocks is four 6-hour blocks whose ratio is NBM's own: above the 25 limit, below the 5 one, 16 and 24,
// at temperatures where the ratio changes with height.
func oddNbmBlocks() *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "UTC", Elevation: 3392}
	h := &r.Hourly
	for i := range 24 {
		block := i / 6
		h.Time = append(h.Time, fmt.Sprintf("2026-12-26T%02d:00", i))
		h.Temperature2MNcepNbmConus = append(h.Temperature2MNcepNbmConus, ptr([]float64{27, 26, 22, 28}[block]))
		h.PrecipitationNcepNbmConus = append(h.PrecipitationNcepNbmConus, ptr(0.05))
		h.RainNcepNbmConus = append(h.RainNcepNbmConus, ptr([]float64{0, 0.03, 0, 0.001}[block]))
		h.SnowfallNcepNbmConus = append(h.SnowfallNcepNbmConus, ptr(0.05*[]float64{30, 3, 16, 24}[block]))
	}
	h.Temperature2MGemSeamless = h.Temperature2MNcepNbmConus
	h.PrecipitationGemSeamless, h.SnowfallGemSeamless = filled(24, 0.05), filled(24, 0.352)
	return r
}

func elevationAnswers(t *testing.T) map[string]*openmeteo.ForecastAPIResponse {
	return map[string]*openmeteo.ForecastAPIResponse{
		"recorded pass":        recordedPass(t),
		"archived pass":        archivedPass(t),
		"recorded eight":       readForecastAnswer(t, "testdata/openmeteo_forecast_response.json"),
		"odd values":           oddAnswer(),
		"odd NBM ratio blocks": oddNbmBlocks(),
	}
}

func TestDerivedSnowColumns_GivenNoShift_ThenEveryModelHourIsTheStoredForecasts(t *testing.T) {
	for name, r := range elevationAnswers(t) {
		own, ownRatios, ownSources := snowColumns(r)
		got, ratios, sources := derivedSnowColumns(r, 0)
		for i := range ownRatios {
			if ratios[i] != ownRatios[i] || sources[i] != ownSources[i] {
				t.Fatalf("%s hour %d: ratio %v (%s), want the stored %v (%s)", name, i, ratios[i], sources[i], ownRatios[i], ownSources[i])
			}
			for m := range own {
				model := modelInfo(own[m].model)
				want, wantOK := valueAt(own[m].hourly.snowfall, i)
				if s, ok := valueAt(got[m].hourly.snowfall, i); s != want || ok != wantOK {
					t.Fatalf("%s %s hour %d: snowfall %v (%v), want the stored %v (%v)", name, model.Name, i, s, ok, want, wantOK)
				}
				wantSnow, wantRain, wantOK := splitWater(model.OwnSnowfall, own[m].hourly, i)
				if s, rain, ok := splitWater(model.OwnSnowfall, got[m].hourly, i); s != wantSnow || rain != wantRain || ok != wantOK {
					t.Fatalf("%s %s hour %d: snow and rain water %v, %v (%v), want %v, %v (%v)", name, model.Name, i, s, rain, ok, wantSnow, wantRain, wantOK)
				}
			}
		}
	}
}

func TestDerivedSnowColumns_GivenEach500FeetUp_ThenNoModelHourHasLessSnowAndTheSameOnesHaveAValue(t *testing.T) {
	for name, r := range elevationAnswers(t) {
		own, _, _ := snowColumns(r)
		below, belowRatios, _ := derivedSnowColumns(r, TemperatureShiftF(ownFeet, ownFeet-MaxElevationOffsetFeet))
		for offset := 500 - MaxElevationOffsetFeet; offset <= MaxElevationOffsetFeet; offset += 500 {
			at, ratios, _ := derivedSnowColumns(r, TemperatureShiftF(ownFeet, ownFeet+offset))
			for m := range own {
				model := modelInfo(own[m].model)
				for i := range ratios {
					_, wantOK := valueAt(own[m].hourly.snowfall, i)
					lower, lowerOK := valueAt(below[m].hourly.snowfall, i)
					higher, higherOK := valueAt(at[m].hourly.snowfall, i)
					if lowerOK != wantOK || higherOK != wantOK {
						t.Fatalf("%s %s hour %d at %+.0f ft: has snowfall %v, 500 ft lower %v; want %v as at the place's own", name, model.Name, i, offset, higherOK, lowerOK, wantOK)
					}
					if higher < lower {
						t.Fatalf("%s %s hour %d at %+.0f ft: snowfall %v, less than %v 500 ft lower", name, model.Name, i, offset, higher, lower)
					}
					// The snow a station fit makes is the snow water times the ratio.
					lowerWater, _, lowerOK := splitWater(model.OwnSnowfall, below[m].hourly, i)
					higherWater, _, higherOK := splitWater(model.OwnSnowfall, at[m].hourly, i)
					if higherOK != lowerOK || higherWater*ratios[i] < lowerWater*belowRatios[i] {
						t.Fatalf("%s %s hour %d at %+.0f ft: snow water %v at ratio %v, less snow than %v at %v 500 ft lower", name, model.Name, i, offset, higherWater, ratios[i], lowerWater, belowRatios[i])
					}
					if ratios[i] < minSnowRatio || ratios[i] > maxSnowRatio {
						t.Fatalf("%s hour %d at %+.0f ft: ratio %v, want 5 to 25", name, i, offset, ratios[i])
					}
				}
				hours := make([]int, len(ratios))
				for i := range hours {
					hours[i] = i
				}
				if got, want := isPartialDay(at[m].hourly, hours), isPartialDay(own[m].hourly, hours); got != want {
					t.Errorf("%s %s at %+.0f ft: partial = %v, want %v as at the place's own", name, model.Name, offset, got, want)
				}
			}
			below, belowRatios = at, ratios
		}
	}
}

// The day of Andy's report: at 12,000 ft the forecast showed 8.5 in on January 2 and 3.2 on January 3, less than
// the 9.2 and 3.9 at the pass.
func TestMapDerivedForecast_GivenTheRecordedPass_ThenJanuary2And3HaveNoLessSnowAt12000Feet(t *testing.T) {
	point := types.ForecastPoint{Elevation: types.NewElevationFromFeet(ownFeet)}
	now := time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)
	own, err := mapForecastAPIResponseToForecast(point, ModelGfsSeamless, recordedPass(t), now)
	if err != nil {
		t.Fatal(err)
	}
	up, err := mapDerivedForecast(point, ModelGfsSeamless, recordedPass(t), now, highFeet)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		day      int
		date     string
		own, atU float64
	}{{1, "2027-01-02", 9.29, 9.715}, {2, "2027-01-03", 3.87, 3.87}} {
		ownDay, upDay := own.DailyForecasts[want.day], up.DailyForecasts[want.day]
		if got := upDay.Timestamp.Format(time.DateOnly); got != want.date {
			t.Fatalf("day %d = %s, want %s", want.day, got, want.date)
		}
		if len(ownDay.TotalSnowfall) != 7 || len(upDay.TotalSnowfall) != 7 {
			t.Fatalf("%s: %d and %d models with snow, want the same 7", want.date, len(ownDay.TotalSnowfall), len(upDay.TotalSnowfall))
		}
		var ownTotals, upTotals []float64
		for model, ownTotal := range ownDay.TotalSnowfall {
			upTotal := upDay.TotalSnowfall[model]
			if upTotal.Inches < ownTotal.Inches {
				t.Errorf("%s %s: %.2f in at 12,000 ft, less than %.2f at the pass", want.date, model, upTotal.Inches, ownTotal.Inches)
			}
			ownTotals, upTotals = append(ownTotals, ownTotal.Inches), append(upTotals, upTotal.Inches)
		}
		if got := mean(ownTotals); !nearly(got, want.own, 0.005) {
			t.Errorf("%s: average %.3f in at the pass, want %.2f", want.date, got, want.own)
		}
		if got := mean(upTotals); !nearly(got, want.atU, 0.005) {
			t.Errorf("%s: average %.3f in at 12,000 ft, want %.2f", want.date, got, want.atU)
		}
	}
}

// The Areas table reads the glance: the average and likely range of each window, at each elevation of a place.
func TestTodayAt_GivenElevationsOfOnePlace_ThenAHigherOneHasNoLessLikelySnowThatDay(t *testing.T) {
	for _, date := range []string{"2027-01-02T07:00:00Z", "2027-01-03T07:00:00Z"} {
		now, err := time.Parse(time.RFC3339, date)
		if err != nil {
			t.Fatal(err)
		}
		today, err := todayAt(recordedPass(t), now, ownFeet, []float64{8000, 10000, highFeet, 13500})
		if err != nil {
			t.Fatal(err)
		}
		inOrder := []*Today{today.AtElevation(8000), today.AtElevation(10000), today, today.AtElevation(highFeet), today.AtElevation(13500)}
		for k, at := range inOrder[1:] {
			for window, r := range map[string][2]*SnowRange{"day": {inOrder[k].Snow, at.Snow}, "24 h": {inOrder[k].Next24h, at.Next24h}} {
				lower, higher := r[0], r[1]
				if lower == nil || higher == nil || higher.Models != lower.Models {
					t.Fatalf("%s %s, elevation %d: %+v over %+v, want both from the same models", date, window, k+1, higher, lower)
				}
				// The percentiles mix two models, so allow for floating point.
				const tolerance = 1e-9
				if higher.Average < lower.Average-tolerance || higher.LikelyLow < lower.LikelyLow-tolerance || higher.LikelyHigh < lower.LikelyHigh-tolerance {
					t.Errorf("%s %s, elevation %d: %+v, less than %+v lower down", date, window, k+1, *higher, *lower)
				}
			}
		}
	}
}

func TestDerivedSnowColumns_GivenAnHourAtNbmsOwnRatio_ThenItStartsFromThatRatio(t *testing.T) {
	r := oddNbmBlocks()
	const shift = -3
	columns, ratios, sources := derivedSnowColumns(r, shift)
	// The third block is NBM's 16 at 22°F, where the fallback rule says 14.2, and 15 at 19°F.
	const i = 12
	if want := 16 + 15 - 14.2; !nearly(ratios[i], want, 1e-9) || sources[i] != SnowRatioFromNbm {
		t.Errorf("ratio = %v (%s), want NBM's 16 plus the fallback rule's change, %v (nbm)", ratios[i], sources[i], want)
	}
	for _, c := range columns {
		switch c.model {
		case ModelNcepNbmConus: // its own 0.8 in times the change in ratio
			if got, want := *c.hourly.snowfall[i], 0.8*16.8/16; !nearly(got, want, 1e-9) {
				t.Errorf("NBM snowfall = %v, want %v", got, want)
			}
		case ModelGemSeamless: // all its 0.05 in of water, not the 0.352 / 7 Open-Meteo rounded
			if got, want := *c.hourly.snowfall[i], 0.05*16.8; !nearly(got, want, 1e-9) {
				t.Errorf("GEM snowfall = %v, want %v", got, want)
			}
		}
	}
	// The first block's 30 counts as 25, and stays at most that.
	if ratios[0] != maxSnowRatio {
		t.Errorf("ratio from NBM's 30 = %v, want 25", ratios[0])
	}
}

func TestDerivedSnowColumns_GivenNbmAndRrfsSnowfallWithNoWater_ThenItStaysHigherUpAndShrinksWithTheSnowShareLowerDown(t *testing.T) {
	r := &openmeteo.ForecastAPIResponse{Timezone: "UTC"}
	h := &r.Hourly
	h.Time = []string{"2026-12-26T00:00"}
	h.Temperature2MNcepNbmConus, h.Temperature2MNcepRrfsConus = filled(1, 28), filled(1, 28)
	h.PrecipitationNcepNbmConus, h.PrecipitationNcepRrfsConus = filled(1, 0), filled(1, 0)
	h.RainNcepNbmConus, h.RainNcepRrfsConus = filled(1, 0), filled(1, 0)
	h.SnowfallNcepNbmConus, h.SnowfallNcepRrfsConus = filled(1, 0.047), filled(1, 0.047)
	for _, tc := range []struct{ shift, want float64 }{{-10, 0.047}, {4, 0.047}, {7, 0.0235}, {10, 0}} {
		columns, _, _ := derivedSnowColumns(r, tc.shift)
		for _, c := range columns {
			if !modelInfo(c.model).OwnSnowfall {
				continue
			}
			if got, ok := valueAt(c.hourly.snowfall, 0); !ok || !nearly(got, tc.want, 1e-9) {
				t.Errorf("%s at %v°F: snowfall = %v, want %v", c.model, 28+tc.shift, got, tc.want)
			}
		}
	}
}

// Open-Meteo's rain for NBM and RRFS is 0 even in warm, wet hours, so their rain is the water their own snowfall
// doesn't account for (MEDI-815).
func TestDerivedSnowColumns_GivenNbmAndRrfsWaterWithNoRainSent_ThenTheWaterNotInTheirSnowfallTurnsToSnowHigherUp(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		temperature, water, snow float64
		rain                     *float64
		shift, want              float64
	}{
		{"no snowfall at 36.7°F, moved to 20°F", 36.7, 0.012, 0, ptr(0), -16.7, 0.012 * 15},
		{"a little snowfall at 35°F, moved to 20°F", 35, 0.1, 0.12, ptr(0), -15, 0.1 * 15}, // 0.02 in of water at 6 to 1, and 0.08 of rain
		{"no snowfall at 38°F, moved half way to snow", 38, 0.1, 0, ptr(0), -3, 0.05 * 6},
		{"rain missing", 36, 0.1, 0, nil, -16, 0.1 * 15},
		{"rain sent, with snow drier than the hour's ratio", 34, 0.1, 0.6, ptr(0.05), -14, 0.6*15/6 + 0.05*15},
		{"snowfall that takes all the water", 35, 0.1, 0.9, ptr(0), -15, 0.9 * 15 / 6},
		{"freezing rain at 30°F stays rain", 30, 0.1, 0, ptr(0), -10, 0},
		{"warmer adds nothing", 34, 0.1, 0, ptr(0), 2, 0},
		{"no shift adds nothing", 36.7, 0.012, 0, ptr(0), 0, 0},
	} {
		r := &openmeteo.ForecastAPIResponse{Timezone: "UTC"}
		h := &r.Hourly
		h.Time = []string{"2026-12-26T00:00"}
		h.Temperature2MNcepNbmConus, h.Temperature2MNcepRrfsConus = filled(1, tc.temperature), filled(1, tc.temperature)
		h.PrecipitationNcepNbmConus, h.PrecipitationNcepRrfsConus = filled(1, tc.water), filled(1, tc.water)
		h.RainNcepNbmConus, h.RainNcepRrfsConus = []*float64{tc.rain}, []*float64{tc.rain}
		h.SnowfallNcepNbmConus, h.SnowfallNcepRrfsConus = filled(1, tc.snow), filled(1, tc.snow)
		columns, _, _ := derivedSnowColumns(r, tc.shift)
		checked := 0
		for _, c := range columns {
			if !modelInfo(c.model).OwnSnowfall {
				continue
			}
			checked++
			if got, ok := valueAt(c.hourly.snowfall, 0); !ok || !nearly(got, tc.want, 1e-9) {
				t.Errorf("%s, %s: snowfall = %v, want %v", tc.name, c.model, got, tc.want)
			}
		}
		if checked != 2 {
			t.Fatalf("%s: checked %d models, want NBM and RRFS", tc.name, checked)
		}
	}
}

func TestDerivedSnowColumns_GivenTheRecordedWarmHours_ThenNbmAndRrfsWaterIsSnow4000FeetUp(t *testing.T) {
	r := readForecastAnswer(t, "testdata/openmeteo_forecast_response.json")
	own, _, _ := snowColumns(r)
	up, ratios, _ := derivedSnowColumns(r, TemperatureShiftF(ownFeet, ownFeet+4000))
	checked := map[string]int{}
	for m, c := range own {
		if !modelInfo(c.model).OwnSnowfall {
			continue
		}
		for i := range ratios {
			temperature, _ := valueAt(c.hourly.temperature, i)
			water, _ := valueAt(c.hourly.precipitation, i)
			snow, ok := valueAt(c.hourly.snowfall, i)
			moved, _ := valueAt(up[m].hourly.temperature, i)
			if !ok || water <= 0 || snow != 0 || temperature <= allSnowF || moved > allSnowF {
				continue
			}
			checked[c.model]++
			if got, _ := valueAt(up[m].hourly.snowfall, i); !nearly(got, water*ratios[i], 1e-9) {
				t.Errorf("%s hour %d: %v in of water at %v°F, moved to %v°F: snowfall = %v, want %v", c.model, i, water, temperature, moved, got, water*ratios[i])
			}
		}
	}
	if checked[ModelNcepNbmConus] == 0 || checked[ModelNcepRrfsConus] == 0 {
		t.Fatalf("warm, wet hours with no snowfall = %v, want some for NBM and RRFS", checked)
	}
}

// NBM and RRFS can send warm snowfall far drier than Medi's ratio for the hour, so the change in ratio alone would
// make it deeper than any ratio Medi uses (MEDI-815).
func TestDerivedSnowColumns_GivenNbmAndRrfsSnowfallDrierThanTheHoursRatio_ThenHigherUpItIsAtMost25To1(t *testing.T) {
	r := readForecastAnswer(t, "testdata/openmeteo_forecast_response.json")
	const hour = 30 // 35.1°F, 0.059 in of water, 0.906 in of snow (15 to 1) and no rain
	own, _, _ := snowColumns(r)
	up, _, _ := derivedSnowColumns(r, TemperatureShiftF(ownFeet, ownFeet+4000))
	checked := 0
	for m, c := range own {
		if !modelInfo(c.model).OwnSnowfall {
			continue
		}
		checked++
		water, _ := valueAt(c.hourly.precipitation, hour)
		snow, _ := valueAt(c.hourly.snowfall, hour)
		if water != 0.059 || snow != 0.906 {
			t.Fatalf("%s: recorded %v in of water and %v in of snow, want 0.059 and 0.906", c.model, water, snow)
		}
		if got, ok := valueAt(up[m].hourly.snowfall, hour); !ok || !nearly(got, 0.059*25, 1e-9) {
			t.Errorf("%s: snowfall 4,000 ft up = %v, want 25 times the water, %v", c.model, got, 0.059*25)
		}
	}
	if checked != 2 {
		t.Fatalf("checked %d models, want NBM and RRFS", checked)
	}

	// Snowfall sent over 25 to 1 stays as sent higher up. Lower down the limit changes nothing.
	for _, tc := range []struct{ temperature, shift, want float64 }{{30, -15, 3}, {30, 5, 3 * 0.5 * 6 / 9}} {
		h := hourlyColumns{temperature: filled(1, tc.temperature), precipitation: filled(1, 0.1), rain: filled(1, 0), snowfall: filled(1, 3)}
		there := 15.0
		if tc.shift > 0 {
			there = 6
		}
		if _, snowfall := movedOwnSnowfall(h, []float64{9}, []float64{there}, tc.shift); !nearly(*snowfall[0], tc.want, 1e-9) {
			t.Errorf("3 in from 0.1 in of water at %v°F, moved %v°F: snowfall = %v, want %v", tc.temperature, tc.shift, *snowfall[0], tc.want)
		}
	}
}
