package weather

import (
	"errors"
	"math"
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

func TestSnowShareChange_GivenEachCase_ThenOnlyAddsSnowGoingColderAndOnlyTakesItGoingWarmer(t *testing.T) {
	cases := []struct {
		name                 string
		from, to             float64
		wantGained, wantKept float64
	}{
		{"rain at 33°F becomes snow at 27.6°F", 33, 27.6, 1, 1},
		{"half the rain at 38°F becomes snow at 35°F", 38, 35, 0.5, 1},
		{"25°F keeps its split colder: freezing rain stays rain", 25, 20, 0, 1},
		{"snow at 34°F turns to rain at 40°F", 34, 40, 0, 0},
		{"half way down the ramp halves", 32, 35, 0, 0.5},
		{"same temperature keeps the model's split", 34, 34, 0, 1},
	}
	for _, c := range cases {
		if gained, kept := snowShareChange(c.from, c.to); !near(gained, c.wantGained) || !near(kept, c.wantKept) {
			t.Errorf("%s: got %v and %v, want %v and %v", c.name, gained, kept, c.wantGained, c.wantKept)
		}
	}
}
