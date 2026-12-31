package weather

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// countingForecastProvider answers with one fixed Open-Meteo answer and counts every call and the
// elevations asked for.
type countingForecastProvider struct {
	response   *openmeteo.ForecastAPIResponse
	err        error
	calls      int
	elevations []float64
}

func (p *countingForecastProvider) GetForecast(_, _, elevationMeters float64, _ int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	p.calls++
	p.elevations = append(p.elevations, elevationMeters)
	return p.response, p.err
}

func intPtr(v int) *int { return &v }

// passPoint is Red Mountain Pass at 11,018 ft.
func passPoint() types.ForecastPoint {
	return types.ForecastPoint{
		Coordinates: types.NewCoords(37.8986, -107.7131),
		Elevation:   types.NewElevationFromFeet(11018),
		TimeZone:    "America/Denver",
	}
}

// passAnswer has three hours at the pass, in the shapes Open-Meteo sends:
//   - hour 0, 33°F, 0.10 in of water and no snow: GFS calls it rain, NBM too (rain 0.10).
//   - hour 1, 25°F, 0.10 in of water, all snow: GFS snowfall 0.70 (7:1), NBM snowfall 1.3, rain 0.
//   - hour 2, 45°F, no water.
//
// Wind, gusts, cloud and freezing level are set so the test can see they do not move.
func passAnswer() *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	h := &r.Hourly
	h.Time = []string{"2026-12-29T00:00", "2026-12-29T01:00", "2026-12-29T02:00"}
	h.Temperature2MGfsSeamless = []*float64{ptr(33), ptr(25), ptr(45)}
	h.PrecipitationGfsSeamless = []*float64{ptr(0.1), ptr(0.1), ptr(0)}
	h.RainGfsSeamless = []*float64{ptr(0.1), ptr(0), ptr(0)}
	h.SnowfallGfsSeamless = []*float64{ptr(0), ptr(0.7), ptr(0)}
	h.WindSpeed10MGfsSeamless = []*float64{ptr(20), ptr(25), ptr(30)}
	h.WindDirection10MGfsSeamless = []*int{intPtr(270), intPtr(270), intPtr(270)}
	h.WindGusts10MGfsSeamless = []*float64{ptr(35), ptr(40), ptr(45)}
	h.CloudCoverGfsSeamless = []*int{intPtr(100), intPtr(90), intPtr(10)}
	h.FreezingLevelHeightGfsSeamless = []*float64{ptr(11200), ptr(10500), ptr(12000)}

	h.Temperature2MNcepNbmConus = []*float64{ptr(33), ptr(25), ptr(45)}
	h.PrecipitationNcepNbmConus = []*float64{ptr(0.1), ptr(0.1), ptr(0)}
	h.RainNcepNbmConus = []*float64{ptr(0.1), ptr(0), ptr(0)}
	h.SnowfallNcepNbmConus = []*float64{ptr(0), ptr(1.3), ptr(0)}
	return r
}

func derivedService(p ForecastProvider) *weatherService {
	svc := newTestService(p, &fakeDiscussionProvider{}, fakeTimezoneService{tz: "America/Denver"})
	svc.now = func() time.Time { return time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC) }
	return svc
}

func hoursOf(f *Forecast) []HourlyForecast {
	var hours []HourlyForecast
	for _, d := range f.DailyForecasts {
		hours = append(hours, d.HourlyForecasts...)
	}
	return hours
}

func TestTemperatureShiftF_GivenOneThousandFeetUp_ThenAbout3Point57DegreesColder(t *testing.T) {
	if got := TemperatureShiftF(11018, 12018); math.Abs(got-(-3.566)) > 0.001 {
		t.Errorf("shift = %.4f°F, want -3.566 (0.65°C per 100 m)", got)
	}
	if got := TemperatureShiftF(11018, 11018); got != 0 {
		t.Errorf("shift at the same elevation = %v, want 0", got)
	}
}

func TestGetForecastAtElevation_GivenA33DegreeRainHourAtThePass_When1500FeetUp_ThenItIsSnow(t *testing.T) {
	provider := &countingForecastProvider{response: passAnswer()}
	svc := derivedService(provider)

	f, err := svc.GetForecastAtElevation(passPoint(), 12518)
	if err != nil {
		t.Fatal(err)
	}
	hours := hoursOf(f)
	if len(hours) != 3 {
		t.Fatalf("%d hours, want 3", len(hours))
	}
	h := hours[0]
	wantT := 33 + TemperatureShiftF(11018, 12518) // about 27.65°F
	if got := h.Temperature[ModelGfsSeamless].Fahrenheit; !near(got, wantT) {
		t.Errorf("GFS temperature = %.2f, want %.2f", got, wantT)
	}
	for _, m := range []string{ModelGfsSeamless, ModelNcepNbmConus} {
		if got := h.SnowWater[m].Inches; !near(got, 0.1) {
			t.Errorf("%s snow water = %v, want all 0.1 in: 27.65°F is snow", m, got)
		}
		if got := h.RainWater[m].Inches; !near(got, 0) {
			t.Errorf("%s rain water = %v, want 0", m, got)
		}
		wantSnow := 0.1 * h.SnowRatio
		if got := h.Snowfall[m].Inches; !near(got, wantSnow) {
			t.Errorf("%s snowfall = %v, want water times the hour's ratio, %v", m, got, wantSnow)
		}
		if got := h.Precipitation[m].Inches; !near(got, 0.1) {
			t.Errorf("%s water = %v, want 0.1 unchanged", m, got)
		}
	}
	if want := temperatureSnowRatio(wantT); !near(h.SnowRatio, want) || h.SnowRatioSource != SnowRatioFromTemperature {
		t.Errorf("ratio = %v (%s), want %v from the moved temperature", h.SnowRatio, h.SnowRatioSource, want)
	}
}

func TestGetForecastAtElevation_GivenAColdSnowHour_When1500FeetUp_ThenStaysSnowWithAHigherRatio(t *testing.T) {
	provider := &countingForecastProvider{response: passAnswer()}
	svc := derivedService(provider)

	own, err := svc.GetForecast(passPoint())
	if err != nil {
		t.Fatal(err)
	}
	up, err := svc.GetForecastAtElevation(passPoint(), 12518)
	if err != nil {
		t.Fatal(err)
	}
	ownHour, upHour := hoursOf(own)[1], hoursOf(up)[1]
	if upHour.SnowRatio <= ownHour.SnowRatio {
		t.Errorf("ratio up high = %v, want more than %v at the pass", upHour.SnowRatio, ownHour.SnowRatio)
	}
	if got := upHour.SnowWater[ModelGfsSeamless].Inches; !near(got, 0.1) {
		t.Errorf("snow water = %v, want 0.1: a cold hour stays snow", got)
	}
	if upHour.Snowfall[ModelGfsSeamless].Inches <= ownHour.Snowfall[ModelGfsSeamless].Inches {
		t.Errorf("GFS snowfall up high = %v, want more than %v at the pass",
			upHour.Snowfall[ModelGfsSeamless].Inches, ownHour.Snowfall[ModelGfsSeamless].Inches)
	}
}

func TestGetForecastAtElevation_WhenDerived_ThenWaterWindGustsCloudAndFreezingLevelStay(t *testing.T) {
	provider := &countingForecastProvider{response: passAnswer()}
	svc := derivedService(provider)
	own, err := svc.GetForecast(passPoint())
	if err != nil {
		t.Fatal(err)
	}
	up, err := svc.GetForecastAtElevation(passPoint(), 12518)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range hoursOf(own) {
		u := hoursOf(up)[i]
		m := ModelGfsSeamless
		if o.Precipitation[m] != u.Precipitation[m] || o.Wind[m] != u.Wind[m] ||
			o.CloudCover[m] != u.CloudCover[m] || o.FreezingLevelHeight[m] != u.FreezingLevelHeight[m] {
			t.Errorf("hour %d: water, wind, gusts, cloud or freezing level moved: %+v vs %+v", i, o, u)
		}
	}
	if up.Derived == nil || up.Derived.FromFeet != 11018 || up.Derived.ToFeet != 12518 {
		t.Fatalf("derived = %+v, want from 11018 to 12518", up.Derived)
	}
	if up.ForecastPoint.Elevation.Feet != 12518 {
		t.Errorf("point elevation = %v, want 12518", up.ForecastPoint.Elevation.Feet)
	}
	if !strings.HasPrefix(up.Derived.Notes[0], "Worked out from the forecast at 11,018 ft.") {
		t.Errorf("note = %q", up.Derived.Notes[0])
	}
	if len(up.Derived.Notes) < 2 || !strings.Contains(up.Derived.Notes[1], "NBM and RRFS") {
		t.Errorf("notes = %q, want one on NBM and RRFS snowfall", up.Derived.Notes)
	}
	if own.Derived != nil {
		t.Errorf("own forecast derived = %+v, want nil", own.Derived)
	}
}

func TestGetForecastAtElevation_WhenDerived_ThenAsksOpenMeteoOnlyForThePlacesOwnElevation(t *testing.T) {
	provider := &countingForecastProvider{response: passAnswer()}
	svc := derivedService(provider)

	if _, err := svc.GetForecastAtElevation(passPoint(), 12518); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 1 {
		t.Fatalf("%d provider calls, want 1 (the place's own elevation)", provider.calls)
	}
	if want := passPoint().Elevation.Meters; provider.elevations[0] != want {
		t.Errorf("asked for %v m, want the place's own %v m", provider.elevations[0], want)
	}
}

func TestGetForecastAtElevation_GivenOutOfRange_ThenErrElevationOutOfRangeAndNoCall(t *testing.T) {
	provider := &countingForecastProvider{response: passAnswer()}
	svc := derivedService(provider)
	for _, feet := range []float64{17019, 5017, -1, 20501, math.NaN()} {
		if _, err := svc.GetForecastAtElevation(passPoint(), feet); !errors.Is(err, ErrElevationOutOfRange) {
			t.Errorf("%v ft: err = %v, want ErrElevationOutOfRange", feet, err)
		}
	}
	if provider.calls != 0 {
		t.Errorf("%d provider calls, want 0", provider.calls)
	}
}

func TestGetForecastAtElevation_WhenDerived_ThenTheStoredAnswerIsNotChanged(t *testing.T) {
	answer := passAnswer()
	svc := derivedService(&countingForecastProvider{response: answer})
	if _, err := svc.GetForecastAtElevation(passPoint(), 12518); err != nil {
		t.Fatal(err)
	}
	if *answer.Hourly.Temperature2MGfsSeamless[0] != 33 || *answer.Hourly.RainGfsSeamless[0] != 0.1 || *answer.Hourly.SnowfallNcepNbmConus[1] != 1.3 {
		t.Error("the cached answer was changed")
	}
}

func TestGetForecastAtElevation_GivenConditions_ThenFeelsLikeMovesAndHumidityStays(t *testing.T) {
	answer := passAnswer()
	answer.Conditions = &openmeteo.ConditionsAPIResponse{Timezone: "America/Denver"}
	answer.Conditions.Hourly.Time = answer.Hourly.Time
	answer.Conditions.Hourly.ApparentTemperature = []*float64{ptr(25), ptr(15), ptr(40)}
	answer.Conditions.Hourly.RelativeHumidity2M = []*int{intPtr(90), intPtr(80), intPtr(40)}
	svc := derivedService(&countingForecastProvider{response: answer})

	f, err := svc.GetForecastAtElevation(passPoint(), 9518)
	if err != nil {
		t.Fatal(err)
	}
	c := hoursOf(f)[0].Conditions
	if want := 25 + TemperatureShiftF(11018, 9518); c == nil || !near(*c.ApparentTemperatureF, want) {
		t.Fatalf("feels-like = %+v, want %.2f", c, want)
	}
	if *c.RelativeHumidity != 0.9 {
		t.Errorf("humidity = %v, want 0.9 unchanged", *c.RelativeHumidity)
	}
	if *answer.Conditions.Hourly.ApparentTemperature[0] != 25 {
		t.Error("the cached conditions were changed")
	}
}

// oneHour is one hour of GFS at temperature °F with 1 in of water, share of it snow.
func oneHour(share, temperature float64) *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	r.Hourly.Time = []string{"2026-12-29T00:00"}
	r.Hourly.Temperature2MGfsSeamless = filled(1, temperature)
	r.Hourly.PrecipitationGfsSeamless = filled(1, 1)
	r.Hourly.SnowfallGfsSeamless = filled(1, share*OpenMeteoSnowRatio)
	return r
}

func TestDerivedSnowColumns_GivenEachSplit_ThenOnlyAddsSnowGoingColderAndOnlyTakesItGoingWarmer(t *testing.T) {
	cases := []struct {
		name            string
		share, from, to float64
		want            float64
	}{
		{"rain at 33°F becomes snow at 27.6°F", 0, 33, 27.6, 1},
		{"snow at 25°F stays snow colder", 1, 25, 20, 1},
		{"freezing rain at 25°F stays rain colder", 0, 25, 20, 0},
		{"snow at 34°F turns to rain at 40°F", 1, 34, 40, 0},
		{"half way down the ramp halves", 1, 32, 35, 0.5},
		{"same temperature keeps the model's split", 0.4, 34, 34, 0.4},
		{"more snow water than water stays when colder", 1.2, 25, 20, 1.2},
	}
	for _, c := range cases {
		columns, _, _ := derivedSnowColumns(oneHour(c.share, c.from), c.to-c.from)
		for _, m := range columns {
			if m.model != ModelGfsSeamless {
				continue
			}
			if snow, _, ok := splitWater(false, m.hourly, 0); !ok || !near(snow, c.want) {
				t.Errorf("%s: snow water %v, want %v", c.name, snow, c.want)
			}
		}
	}
}

// recordedAnswer is the recorded eight-model answer.
func recordedAnswer(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	raw, err := os.ReadFile("testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var r openmeteo.ForecastAPIResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

// redMountainArchive is Open-Meteo's archive of NBM and GFS at Red Mountain Pass, 2026-10-31 to 2026-12-29, with
// GFS's air aloft (docs/features/snow-ratio-fit-data.md). The archive has no rain column for NBM: its water
// counts as snow when it sends snowfall and as rain when it does not.
func redMountainArchive(t *testing.T) *openmeteo.ForecastAPIResponse {
	t.Helper()
	data := loadFitData(t)
	i := slices.IndexFunc(data.Points, func(p fitPoint) bool { return p.ID == "red-mountain-pass" })
	if i < 0 {
		t.Fatal("no Red Mountain Pass in the fit data")
	}
	p := data.Points[i]
	r := &openmeteo.ForecastAPIResponse{Timezone: "UTC", Elevation: p.Elevation, UpperAir: &openmeteo.UpperAirAPIResponse{}}
	h := &r.Hourly
	h.Time = data.Time
	h.Temperature2MNcepNbmConus, h.PrecipitationNcepNbmConus, h.SnowfallNcepNbmConus = p.NBM["temperature_2m"], p.NBM["precipitation"], p.NBM["snowfall"]
	h.RainNcepNbmConus = make([]*float64, len(h.Time))
	for i := range h.Time {
		snow, snowOK := valueAt(h.SnowfallNcepNbmConus, i)
		water, waterOK := valueAt(h.PrecipitationNcepNbmConus, i)
		if !snowOK || !waterOK {
			continue
		}
		if snow > 0 {
			water = 0
		}
		h.RainNcepNbmConus[i] = &water
	}
	// GFS at the point: NBM's water, all of it snow, so there is a model without its own snowfall too.
	h.Temperature2MGfsSeamless, h.PrecipitationGfsSeamless = p.GFS["temperature_2m"], h.PrecipitationNcepNbmConus
	h.SnowfallGfsSeamless = scaled(h.PrecipitationNcepNbmConus, OpenMeteoSnowRatio)
	r.UpperAir.Hourly = openmeteo.EnsembleHourly{Time: data.Time, Columns: map[string][]*float64{}}
	for name, column := range p.GFS {
		r.UpperAir.Hourly.Columns[name] = column
	}
	return r
}

// oddAnswer is one day of the shapes the recorded answers lack, under warm wind: NBM snowfall with no water, with
// little water and in an hour it calls rain, a rain or water value missing, water rounded below the snow
// water, and a model with no temperature.
func oddAnswer() *openmeteo.ForecastAPIResponse {
	r := warmWindAnswer(1)
	h := &r.Hourly
	for i := range h.Time {
		h.Temperature2MGfsSeamless[i] = ptr(22 + float64(i)) // 22°F to 45°F
	}
	h.PrecipitationGfsSeamless[2], h.PrecipitationGfsSeamless[3] = nil, ptr(0)
	h.PrecipitationGfsSeamless[4] = ptr(0.09)
	h.SnowfallGfsSeamless[12], h.SnowfallGfsSeamless[13] = ptr(0.3), ptr(0)

	h.Temperature2MNcepNbmConus = h.Temperature2MGfsSeamless
	h.PrecipitationNcepNbmConus, h.RainNcepNbmConus, h.SnowfallNcepNbmConus = filled(24, 0.1), filled(24, 0), filled(24, 1.4)
	h.PrecipitationNcepNbmConus[7], h.PrecipitationNcepNbmConus[8] = ptr(0), ptr(0.001)
	h.RainNcepNbmConus[9], h.RainNcepNbmConus[10], h.RainNcepNbmConus[11] = ptr(0.1), nil, ptr(0.06)
	h.RainNcepNbmConus[14], h.SnowfallNcepNbmConus[14] = ptr(0.1), ptr(0)
	h.PrecipitationNcepNbmConus[15] = nil

	h.PrecipitationGemSeamless, h.SnowfallGemSeamless = filled(24, 0.1), filled(24, 0.4)
	return r
}

func answersToMove(t *testing.T) map[string]*openmeteo.ForecastAPIResponse {
	return map[string]*openmeteo.ForecastAPIResponse{
		"recorded, eight models":     recordedAnswer(t),
		"Red Mountain Pass, archive": redMountainArchive(t),
		"odd values":                 oddAnswer(),
	}
}

func TestDerivedSnowColumns_GivenAShiftOfZero_ThenTheSnowfallRatiosAndSourcesAreTheStoredForecasts(t *testing.T) {
	for name, r := range answersToMove(t) {
		own, ownRatios, ownSources := snowColumns(r)
		got, ratios, sources := derivedSnowColumns(r, 0)
		if !slices.Equal(ratios, ownRatios) || !slices.Equal(sources, ownSources) {
			t.Errorf("%s: the ratios or their sources are not the stored forecast's", name)
		}
		for m := range own {
			for i := range r.Hourly.Time {
				want, wantOK := valueAt(own[m].hourly.snowfall, i)
				snow, ok := valueAt(got[m].hourly.snowfall, i)
				if ok != wantOK || !near(snow, want) {
					t.Fatalf("%s: %s hour %d snowfall = %v (%v), want the stored %v (%v)", name, own[m].model, i, snow, ok, want, wantOK)
				}
			}
		}
	}
}

// Going up through every 500 ft from 6,000 ft below the place to 6,000 ft above it, no model's snowfall drops in
// any hour, and a value is missing only where the place's own is.
func TestDerivedSnowColumns_GivenEachHigherElevation_ThenNoModelHasLessSnowInAnyHour(t *testing.T) {
	const feet = 11018.0
	for name, r := range answersToMove(t) {
		own, _, _ := snowColumns(r)
		lower, lowerRatios, _ := derivedSnowColumns(r, TemperatureShiftF(feet, feet-MaxElevationOffsetFeet))
		for up := 500 - MaxElevationOffsetFeet; up <= MaxElevationOffsetFeet; up += 500 {
			higher, ratios, _ := derivedSnowColumns(r, TemperatureShiftF(feet, feet+up))
			if up == 0 {
				// The place's own elevation is the stored forecast, as the page and the table show it.
				higher, ratios, _ = snowColumns(r)
			}
			for m := range higher {
				for i := range r.Hourly.Time {
					before, beforeOK := valueAt(lower[m].hourly.snowfall, i)
					snow, ok := valueAt(higher[m].hourly.snowfall, i)
					if _, ownOK := valueAt(own[m].hourly.snowfall, i); ok != ownOK || beforeOK != ownOK {
						t.Fatalf("%s: %s hour %d at %+.0f ft: has snowfall %v, the place's own %v", name, higher[m].model, i, up, ok, ownOK)
					}
					if snow < before-1e-9 {
						t.Fatalf("%s: %s hour %d has %v in at %+.0f ft, less than the %v in 500 ft lower", name, higher[m].model, i, snow, up, before)
					}
				}
			}
			for i := range ratios {
				if ratios[i] < lowerRatios[i]-1e-9 || ratios[i] < minSnowRatio || ratios[i] > maxSnowRatio {
					t.Fatalf("%s: hour %d ratio %v at %+.0f ft, %v 500 ft lower", name, i, ratios[i], up, lowerRatios[i])
				}
			}
			lower, lowerRatios = higher, ratios
		}
	}
}

func TestMapDerivedForecast_GivenRedMountainPass_When12000Feet_ThenNoDayHasLessSnowForAnyModelOrTheAverage(t *testing.T) {
	point := passPoint()
	point.Elevation = types.NewElevationFromFeet(11087)
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	r := redMountainArchive(t)
	own, err := mapForecastAPIResponseToForecast(point, ModelGfsSeamless, r, now)
	if err != nil {
		t.Fatal(err)
	}
	up, err := mapDerivedForecast(point, ModelGfsSeamless, r, now, 12000)
	if err != nil {
		t.Fatal(err)
	}
	snowy := 0
	for d, day := range own.DailyForecasts {
		var ownAll, upAll []float64
		for model, snow := range day.TotalSnowfall {
			got := up.DailyForecasts[d].TotalSnowfall[model]
			if got.Inches < snow.Inches-1e-9 {
				t.Errorf("%s %s: %.2f in at 12,000 ft, %.2f at 11,087", day.Timestamp.Format(time.DateOnly), model, got.Inches, snow.Inches)
			}
			ownAll, upAll = append(ownAll, snow.Inches), append(upAll, got.Inches)
		}
		if mean(upAll) < mean(ownAll)-1e-9 {
			t.Errorf("%s: average %.2f in at 12,000 ft, %.2f at 11,087", day.Timestamp.Format(time.DateOnly), mean(upAll), mean(ownAll))
		}
		if mean(ownAll) >= 1 {
			snowy++
		}
	}
	if snowy < 5 {
		t.Errorf("%d days with an inch or more, want at least 5 to check", snowy)
	}
}

// nbmBlockAnswer is redMountainBlock, the cold block of 2027-01-02 at Red Mountain Pass, as an answer, at
// temperature °F.
func nbmBlockAnswer(temperature float64) *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	h := &r.Hourly
	for i := range 6 {
		h.Time = append(h.Time, time.Date(2027, 1, 2, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	block := redMountainBlock()
	nbm, ecmwf := block[0].hourly, block[1].hourly
	h.PrecipitationNcepNbmConus, h.SnowfallNcepNbmConus, h.RainNcepNbmConus = nbm.precipitation, nbm.snowfall, filled(6, 0)
	h.PrecipitationEcmwfIfs, h.SnowfallEcmwfIfs = ecmwf.precipitation, ecmwf.snowfall
	h.Temperature2MNcepNbmConus, h.Temperature2MEcmwfIfs = filled(6, temperature), filled(6, temperature)
	return r
}

func TestDerivedSnowColumns_GivenAnHourOnNbmsRatio_ThenItStartsFromThatRatio(t *testing.T) {
	const nbmRatio = 9.071 / 0.543 // about 16.7, over the fallback rule's most, 15
	for _, tc := range []struct {
		name              string
		temperature, want float64
	}{
		{"18°F: the fallback rule gives 15 at both", 18, nbmRatio},
		{"25°F: the fallback rule gains 2 by 20°F", 25, nbmRatio + 2},
	} {
		_, ratios, sources := derivedSnowColumns(nbmBlockAnswer(tc.temperature), -5)
		for i, got := range ratios {
			if !near(got, tc.want) || sources[i] != SnowRatioFromNbm {
				t.Fatalf("%s: ratio[%d] = %v (%s), want %v from NBM's", tc.name, i, got, sources[i], tc.want)
			}
		}
	}
	_, ratios, _ := derivedSnowColumns(nbmBlockAnswer(20), 5)
	if !near(ratios[0], nbmRatio-2) {
		t.Errorf("5°F warmer than 20°F: ratio = %v, want %v, 2 under NBM's", ratios[0], nbmRatio-2)
	}
}

// ownSnowHour is one 25°F hour where NBM and RRFS send water, rain and snowfall, with GFS at the same
// temperature so the fallback ratio is 13 there and 15 at 20°F.
func ownSnowHour(water, rain, snowfall float64) *openmeteo.ForecastAPIResponse {
	r := oneHour(1, 25)
	h := &r.Hourly
	h.Temperature2MNcepNbmConus, h.Temperature2MNcepRrfsConus = filled(1, 25), filled(1, 25)
	h.PrecipitationNcepNbmConus, h.PrecipitationNcepRrfsConus = filled(1, water), filled(1, water)
	h.RainNcepNbmConus, h.RainNcepRrfsConus = filled(1, rain), filled(1, rain)
	h.SnowfallNcepNbmConus, h.SnowfallNcepRrfsConus = filled(1, snowfall), filled(1, snowfall)
	return r
}

func TestDerivedSnowColumns_GivenNbmAndRrfsSnowfall_ThenItIsTheirOwnMovedNotTheirWaterTimesTheRatio(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		water, rain, snowfall float64
		shift, want           float64
	}{
		{"colder: their own times the change in ratio", 0.1, 0, 0.9, -5, 0.9 * 15 / 13},
		{"no water, colder: kept", 0, 0, 0.4, -5, 0.4},
		{"no water, 35°F: half turns to rain, at a ratio of 6", 0, 0, 0.4, 10, 0.4 / 2 * 6 / 13},
		{"no water, 45°F: gone", 0, 0, 0.4, 20, 0},
		{"35°F: half turns to rain, at a ratio of 6", 0.1, 0, 0.9, 10, 0.9 / 2 * 6 / 13},
	} {
		columns, _, _ := derivedSnowColumns(ownSnowHour(tc.water, tc.rain, tc.snowfall), tc.shift)
		for _, c := range columns {
			if !modelInfo(c.model).OwnSnowfall {
				continue
			}
			if got, ok := valueAt(c.hourly.snowfall, 0); !ok || !near(got, tc.want) {
				t.Errorf("%s: %s = %v, want %v", tc.name, c.model, got, tc.want)
			}
		}
	}
}

// Rain that turns to snow falls at the hour's ratio, on top of the model's own snowfall. Scaling the snowfall by
// the snow share instead would make 100 times the snow here: only 1/100 of the water was snow.
func TestDerivedSnowColumns_GivenNbmMostlyRain_WhenItAllTurnsToSnow_ThenTheRainFallsAtTheHoursRatio(t *testing.T) {
	r := ownSnowHour(0.1, 0.099, 0.05)
	for _, column := range [][]*float64{r.Hourly.Temperature2MGfsSeamless, r.Hourly.Temperature2MNcepNbmConus, r.Hourly.Temperature2MNcepRrfsConus} {
		*column[0] = 34 // a ratio of 6
	}
	columns, ratios, _ := derivedSnowColumns(r, -14)
	want := 0.05*15/6 + 0.099*15
	if got := *columns[0].hourly.snowfall[0]; !near(ratios[0], 15) || !near(got, want) {
		t.Errorf("NBM = %v at a ratio of %v, want %v at 15", got, ratios[0], want)
	}
	if snow, rain, ok := splitWater(true, columns[0].hourly, 0); !ok || !near(snow, 0.1) || !near(rain, 0) {
		t.Errorf("NBM's water = %v snow and %v rain, want all 0.1 snow", snow, rain)
	}
}
