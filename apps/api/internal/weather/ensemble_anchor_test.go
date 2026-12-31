package weather

import (
	"log/slog"
	"math"
	"reflect"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// Members split and anchored like their parent model (MEDI-853, ADR-0330).

// christmasHours are the 24 hours of 2026-12-25 in Denver, the first day of ensembleResponse.
func christmasHours() []time.Time {
	denver := mustLoadLocation("America/Denver")
	hours := make([]time.Time, 24)
	for i := range hours {
		hours[i] = time.Date(2026, 12, 25, i, 0, 0, 0, denver)
	}
	return hours
}

// parentForecast is a forecast for christmasHours at one temperature, with each model's water an hour.
func parentForecast(fahrenheit float64, water map[string]float64) *Forecast {
	f := forecastAt(christmasHours(), fahrenheit)
	for i := range f.DailyForecasts[0].HourlyForecasts {
		precipitation := ModelValues[types.Precipitation]{}
		for model, inches := range water {
			precipitation[model] = types.NewPrecipitationFromInches(inches)
		}
		f.DailyForecasts[0].HourlyForecasts[i].Precipitation = precipitation
	}
	return f
}

// gfsMembers is one day of GFS members, each with its water an hour and Open-Meteo snowfall for part of it.
func gfsMembers(snowPart float64, water ...float64) *openmeteo.EnsembleAPIResponse {
	columns := map[string][]*float64{}
	for k, w := range water {
		columns[memberKey("precipitation", k, openmeteo.EnsembleKeyGFS)] = constant(24, w)
		columns[memberKey("snowfall", k, openmeteo.EnsembleKeyGFS)] = constant(24, w*snowPart*OpenMeteoSnowRatio)
	}
	return ensembleResponse(24, columns)
}

func probabilitiesFor(t *testing.T, resp *openmeteo.EnsembleAPIResponse, forecast *Forecast, fits StationFits) *Probabilities {
	t.Helper()
	provider, forecasts := &stubEnsembleProvider{resp: resp}, &stubForecastSource{forecast: forecast}
	p, err := NewProbabilityServiceWithProvider(provider, forecasts, fits, slog.New(slog.DiscardHandler)).
		GetProbabilities(types.ForecastPoint{TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	// The two ensemble requests cost 32.8 and 30.9 weighted calls (openmeteo's own test); nothing is added.
	if len(provider.requests) != 2 || forecasts.calls != 1 {
		t.Errorf("ensemble requests = %v, forecast reads = %d; want two and one", provider.requests, forecasts.calls)
	}
	return p
}

// stormEnsembles is the five ensembles at Red Mountain Pass for the recorded forecast's hours. No live ensemble
// answer is recorded for that storm, so it is built from the mean water measured for each on 2026-12-31: NBM's
// hours scaled to it, with Open-Meteo's snowfall holding 83% of the GFS members' water. spreadOver gives
// each of n members its water over the ensemble's mean.
func stormEnsembles(forecast *openmeteo.ForecastAPIResponse, spreadOver func(n int) []float64) *openmeteo.EnsembleAPIResponse {
	shape, stormWater := forecast.Hourly.PrecipitationNcepNbmConus, 0.0
	for _, v := range shape {
		stormWater += *v
	}
	columns := map[string][]*float64{}
	for key, e := range map[string]struct {
		water, snowPart float64
		members         int
	}{
		openmeteo.EnsembleKeyECMWF:   {0.62, 1, 51},
		openmeteo.EnsembleKeyECMWFAI: {0.62, 1, 51},
		openmeteo.EnsembleKeyGFS:     {0.59, 0.83, 31},
		openmeteo.EnsembleKeyGFSAI:   {0.56, 1, 31},
		openmeteo.EnsembleKeyGEM:     {0.21, 1, 21},
	} {
		for k, overMean := range spreadOver(e.members) {
			times := e.water / stormWater * overMean
			water, snowfall := scaledColumn(shape, times), scaledColumn(shape, times*e.snowPart*OpenMeteoSnowRatio)
			columns[memberKey("precipitation", k, key)], columns[memberKey("snowfall", k, key)] = water, snowfall
		}
	}
	return &openmeteo.EnsembleAPIResponse{Timezone: forecast.Timezone,
		Hourly: openmeteo.EnsembleHourly{Time: forecast.Hourly.Time, Columns: columns}}
}

// evenSpread is members from 0.4 to 1.6 times the mean, so their median is the mean.
func evenSpread(n int) []float64 {
	out := make([]float64, n)
	for k := range out {
		out[k] = 0.4 + 1.2*float64(k)/float64(n-1)
	}
	return out
}

// skewedSpread is members with a few wet ones that pull the mean up, as real water is: a lognormal spread.
func skewedSpread(sigma float64) func(n int) []float64 {
	return func(n int) []float64 {
		out := make([]float64, n)
		for k := range out {
			out[k] = math.Exp(sigma * math.Sqrt2 * math.Erfinv(2*(float64(k)+0.5)/float64(n)-1))
		}
		average := mean(out)
		for k := range out {
			out[k] /= average
		}
		return out
	}
}

func scaledColumn(column []*float64, factor float64) []*float64 {
	out := make([]*float64, len(column))
	for i, v := range column {
		out[i] = ptr(*v * factor)
	}
	return out
}

func TestProbabilityService_GivenTheRedMountainStorm_ThenTheMiddleOfAllIsWithin15PercentOfTheSingleModels(t *testing.T) {
	answer := recordedPass(t)
	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, answer, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	// The storm is January 2 and 3, the second and third days of the recording.
	totals := map[string]float64{}
	for _, day := range forecast.DailyForecasts[1:3] {
		for model, snow := range day.TotalSnowfall {
			if modelInfo(model).InConsensus {
				totals[model] += snow.Inches
			}
		}
	}
	var each []float64
	for _, total := range totals {
		each = append(each, total)
	}
	want := mean(each)
	if len(each) != 6 || want < 10 {
		t.Fatalf("single models = %v, want six with a storm", totals)
	}

	for name, spreadOver := range map[string]func(int) []float64{
		"members spread evenly": evenSpread,
		// The median is 6% under the mean, as in the ECMWF ensemble's recorded answer for December 25 and 26.
		"members skewed as recorded": skewedSpread(0.36),
	} {
		t.Run(name, func(t *testing.T) {
			p := probabilitiesFor(t, stormEnsembles(answer, spreadOver), forecast, nil)

			// The recording starts an hour before January 2, so hour 48 is the last of January 3.
			const lastHour = 48
			if got := p.Hours[lastHour].Format("2006-01-02T15"); got != "2027-01-03T23" {
				t.Fatalf("hour %d = %s", lastHour, got)
			}
			got, raw := p.Combined.SnowTotal[lastHour].Values[2], p.Combined.RawSnowTotal[lastHour].Values[2]
			t.Logf("single models' mean %.1f in, anchored median %.1f in, raw median %.1f in", want, got, raw)
			if math.Abs(got-want) > 0.15*want {
				t.Errorf("All's median storm total = %.2f in, want within 15%% of the single models' mean, %.2f", got, want)
			}
			if raw > 0.75*want {
				t.Errorf("raw members' median = %.2f in, want it well under %.2f, as Andy saw: else the test shows nothing", raw, want)
			}
			// GEM's ensemble has a third of its parent's water, so its factor stops at the ceiling.
			if f := modelByID(t, p, EnsembleGEM).Days[1].AnchorFactor; f != MaxAnchorFactor {
				t.Errorf("GEM's anchor factor = %v, want the ceiling %v", f, MaxAnchorFactor)
			}
		})
	}
}

func TestProbabilityService_GivenAColdMemberOpenMeteoCallsPartRain_ThenAllItsWaterIsSnowAsForTheSingleModel(t *testing.T) {
	// Open-Meteo's snowfall holds 83% of the member's water, as it does for the GFS ensemble's warm, coarse grid.
	const water = 0.05
	ensemble := gfsMembers(0.83, water)
	answer := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	answer.Hourly.Time = ensemble.Hourly.Time
	answer.Hourly.Temperature2MGfsSeamless = constant(24, 27.9)
	answer.Hourly.PrecipitationGfsSeamless = constant(24, water)
	answer.Hourly.SnowfallGfsSeamless = constant(24, water*0.83*OpenMeteoSnowRatio)
	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, answer, time.Time{})
	if err != nil {
		t.Fatal(err)
	}

	p := probabilitiesFor(t, ensemble, forecast, nil)

	want := 24 * water * temperatureSnowRatio(27.9)
	if got := modelByID(t, p, EnsembleGFS).RawSnowTotal[23].Values[2]; !near(got, want) {
		t.Errorf("member's snow = %v in, want %v: all its water, at the hour's ratio", got, want)
	}
	if got := forecast.DailyForecasts[0].TotalSnowfall[ModelGfsSeamless].Inches; !near(got, want) {
		t.Errorf("single GFS's snow = %v in, want the same %v", got, want)
	}
}

func TestSplitSnowfall_GivenEachTemperature_ThenTheWaterFallsAsSnowRainOrBoth(t *testing.T) {
	for _, tc := range []struct {
		name        string
		sent, water *float64
		temperature float64
		want        *float64
	}{
		{"cold, sent as rain", ptr(0), ptr(0.1), 25, ptr(0.7)},
		{"cold, sent with a little more snow than water", ptr(0.704), ptr(0.1), 25, ptr(0.7)},
		{"half way to rain, sent as snow", ptr(0.7), ptr(0.1), 35, ptr(0.35)},
		{"warm, sent as snow", ptr(0.7), ptr(0.1), 38, ptr(0)},
		{"water below 0", ptr(0.1), ptr(-0.01), 25, ptr(0)},
		{"no water value, half way to rain", ptr(0.7), nil, 35, ptr(0.35)},
		{"no temperature", ptr(0.35), ptr(0.1), math.NaN(), ptr(0.35)},
		{"no snowfall value", nil, ptr(0.1), 25, nil},
	} {
		got := splitSnowfall([]*float64{tc.sent}, []*float64{tc.water}, []float64{tc.temperature})[0]
		if (got == nil) != (tc.want == nil) || got != nil && !near(*got, *tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, shownValue(got), shownValue(tc.want))
		}
	}
	if got := splitSnowfall(values(0.35), values(0.1), nil); !near(*got[0], 0.35) {
		t.Errorf("an hour past the temperatures = %v, want the 0.35 sent", *got[0])
	}
}

func shownValue(v *float64) any {
	if v == nil {
		return "no value"
	}
	return *v
}

func TestProbabilityService_GivenAParentModel_ThenItsMembersWaterIsAnchoredWithinTheLimits(t *testing.T) {
	// Two members of 0.01 and 0.03 in an hour: 0.48 in a day on average, at 20°F and so 15 to 1.
	for _, tc := range []struct {
		name          string
		parent        map[string]float64
		members       []float64
		factor, times float64
	}{
		{"half as much again", map[string]float64{ModelGfsSeamless: 0.03}, []float64{0.01, 0.03}, 1.5, 1.5},
		{"over the ceiling", map[string]float64{ModelGfsSeamless: 0.1}, []float64{0.01, 0.03}, 2.5, 2.5},
		{"under the floor", map[string]float64{ModelGfsSeamless: 0.005}, []float64{0.01, 0.03}, 0.5, 0.5},
		{"parent under 0.05 in a day", map[string]float64{ModelGfsSeamless: 0.002}, []float64{0.01, 0.03}, 1, 1},
		{"ensemble under 0.05 in a day", map[string]float64{ModelGfsSeamless: 0.03}, []float64{0.001, 0.003}, 1, 1},
		{"only another model has water", map[string]float64{ModelEcmwIfs: 0.1}, []float64{0.01, 0.03}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := gfsMembers(1, tc.members...)
			resp.Hourly.Columns[memberKey("wind_gusts_10m", 0, openmeteo.EnsembleKeyGFS)] = constant(24, 40)
			p := probabilitiesFor(t, resp, parentForecast(20, tc.parent), nil)

			m := modelByID(t, p, EnsembleGFS)
			day := m.Days[0]
			if !near(day.AnchorFactor, tc.factor) {
				t.Errorf("anchor factor = %v, want %v", day.AnchorFactor, tc.factor)
			}
			low, high := 24*tc.members[0], 24*tc.members[1]
			for name, got := range map[string]struct {
				spread    Spread
				low, high float64
			}{
				"water":     {m.PrecipitationTotal[23], low * tc.times, high * tc.times},
				"raw water": {m.RawPrecipitationTotal[23], low, high},
				"snow":      {m.SnowTotal[23], low * tc.times * 15, high * tc.times * 15},
				"raw snow":  {m.RawSnowTotal[23], low * 15, high * 15},
				"day":       {day.Snowfall, low * tc.times * 15, high * tc.times * 15},
				"raw day":   {day.RawSnowfall, low * 15, high * 15},
				"all":       {p.Combined.SnowTotal[23], low * tc.times * 15, high * tc.times * 15},
				"all raw":   {p.Combined.RawSnowTotal[23], low * 15, high * 15},
			} {
				if v := got.spread.Values; got.spread.Members != 2 || !near(v[0], got.low) || !near(v[4], got.high) {
					t.Errorf("%s = %+v, want %v to %v", name, got.spread, got.low, got.high)
				}
			}
			for k, th := range SnowThresholdsInches {
				if got, want := day.SnowAtLeast[k].Probability, shareOver(th, low*tc.times*15, high*tc.times*15); got != want {
					t.Errorf("chance of %v in = %v, want %v", th, got, want)
				}
				if got, want := day.RawSnowAtLeast[k].Probability, shareOver(th, low*15, high*15); got != want {
					t.Errorf("raw chance of %v in = %v, want %v", th, got, want)
				}
			}
			if !near(m.Gust[0].Values[2], 40) || p.Combined.Days[0].AnchorFactor != 0 {
				t.Errorf("gust %v, All's factor %v; want 40 mph as sent, and none", m.Gust[0].Values, p.Combined.Days[0].AnchorFactor)
			}
			if got := *resp.Hourly.Columns[memberKey("precipitation", 0, openmeteo.EnsembleKeyGFS)][0]; got != tc.members[0] {
				t.Errorf("the cached ensemble answer changed: %v, was %v", got, tc.members[0])
			}
		})
	}
}

// shareOver is the share of values at or over th.
func shareOver(th float64, values ...float64) float64 {
	n := 0.0
	for _, v := range values {
		if v >= th-thresholdTolerance {
			n++
		}
	}
	return n / float64(len(values))
}

func TestAnchorFactors_GivenAParentThatEndsPartWayThroughADay_ThenOnlyTheHoursBothHaveAreCompared(t *testing.T) {
	members := []memberHours{{water: constant(4, 0.1)}, {water: values(0.3, 0.3, 0.3)}}
	members[1].water = padded(members[1].water, 4)
	parent := []*float64{ptr(0.3), ptr(0.3), nil, nil}

	// Day 0 is hours 0 to 2: 0.6 in over a mean of 0.4 in for the two hours the parent has. Day 1 has none.
	got := anchorFactors(members, parent, [][]int{{0, 1, 2}, {3}})
	if len(got) != 2 || !near(got[0], 1.5) || got[1] != 0 {
		t.Errorf("factors = %v, want 1.5, then none", got)
	}
}

func TestProbabilityService_GivenAParentThatEndsPartWayThroughADay_ThenTheHoursAfterItStayRaw(t *testing.T) {
	// The parent's run ends after 05:00 with 0.25 in for those hours; the members' mean is 0.1 in there.
	const parentHours = 5
	forecast := parentForecast(20, map[string]float64{ModelGfsSeamless: 0.05})
	for i := parentHours; i < 24; i++ {
		delete(forecast.DailyForecasts[0].HourlyForecasts[i].Precipitation, ModelGfsSeamless)
	}
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 2})}
	p := probabilitiesFor(t, gfsMembers(1, 0.01, 0.03), forecast, fits)

	m := modelByID(t, p, EnsembleGFS)
	if f := m.Days[0].AnchorFactor; !near(f, 2.5) {
		t.Errorf("anchor factor = %v, want 2.5 from the hours both have", f)
	}
	for k, water := range map[int]float64{0: 0.01, 4: 0.03} {
		// At 20°F the ratio is 15 to 1.
		want := water * (parentHours*2.5 + 24 - parentHours)
		if got := m.PrecipitationTotal[23].Values[k]; !near(got, want) {
			t.Errorf("percentile %v: water = %v, want %v, scaled for the parent's hours only", Percentiles[k], got, want)
		}
		if got := m.Days[0].Snowfall.Values[k]; !near(got, 15*want) {
			t.Errorf("percentile %v: day snow = %v, want %v", Percentiles[k], got, 15*want)
		}
		// The station's factor is for every hour.
		if got := m.AdjustedPrecipitationTotal[23].Values[k]; !near(got, 2*want) {
			t.Errorf("percentile %v: adjusted water = %v, want %v", Percentiles[k], got, 2*want)
		}
	}
}

func TestProbabilityService_GivenAnAnchorAndAStationFactor_ThenEachIsAppliedOnce(t *testing.T) {
	// The anchor is 1.5 and the station's factor for GFS is 2, so adjusted water is 3 times the raw.
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 2})}
	p := probabilitiesFor(t, gfsMembers(1, 0.01, 0.03), parentForecast(20, map[string]float64{ModelGfsSeamless: 0.03}), fits)

	m := modelByID(t, p, EnsembleGFS)
	raw, anchored, adjusted := m.RawPrecipitationTotal[23].Values, m.PrecipitationTotal[23].Values, m.AdjustedPrecipitationTotal[23].Values
	for k := range raw {
		if !near(anchored[k], 1.5*raw[k]) || !near(adjusted[k], 2*1.5*raw[k]) {
			t.Errorf("percentile %v: raw %v, anchored %v, adjusted %v; want 1.5 and 3 times the raw", Percentiles[k], raw[k], anchored[k], adjusted[k])
		}
	}
	if day := m.Days[0]; !near(day.AdjustedSnowfall.Values[2], 2*day.Snowfall.Values[2]) || m.Factor != 2 {
		t.Errorf("day %v, adjusted %v, factor %v; want twice the anchored snow", day.Snowfall.Values, day.AdjustedSnowfall.Values, m.Factor)
	}
	// The ensemble's mean water, adjusted, is the parent's water times the same station factor.
	if got, want := (adjusted[0]+adjusted[4])/2, 24*0.03*2; !near(got, want) {
		t.Errorf("mean adjusted water = %v, want the parent's adjusted %v", got, want)
	}
}

func TestDailyEnsembles_KeepsTheRawMembers(t *testing.T) {
	ensemble := gfsMembers(1, 0.01, 0.03)
	forecast := &openmeteo.ForecastAPIResponse{Timezone: ensemble.Timezone}
	forecast.Hourly.Time = ensemble.Hourly.Time
	forecast.Hourly.Temperature2MGfsSeamless = constant(24, 20)
	forecast.Hourly.PrecipitationGfsSeamless = constant(24, 0.03)
	forecast.Hourly.SnowfallGfsSeamless = constant(24, 0.21)

	p, err := DailyEnsembles(ensemble, forecast)
	if err != nil {
		t.Fatal(err)
	}
	day := modelByID(t, p, EnsembleGFS).Days[0]
	if day.AnchorFactor != 0 || !near(day.Water.Values[0], 0.24) || !near(day.Water.Values[4], 0.72) || !reflect.DeepEqual(day.Snowfall, day.RawSnowfall) {
		t.Errorf("day = %+v, want the members' own 0.24 to 0.72 in of water", day)
	}
}
