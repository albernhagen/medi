package weather

import (
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// upperAirAnswer is an upper-air answer for the times: 3°F colder and 10 mph windier at each level up, from
// 30°F and 5 mph at the lowest.
func upperAirAnswer(times []string) *openmeteo.UpperAirAPIResponse {
	r := &openmeteo.UpperAirAPIResponse{}
	r.Hourly.Time = times
	n := len(times)
	h := &r.Hourly
	for i, c := range []struct{ temperature, wind *[]*float64 }{
		{&h.Temperature925hPa, &h.WindSpeed925hPa}, {&h.Temperature850hPa, &h.WindSpeed850hPa},
		{&h.Temperature800hPa, &h.WindSpeed800hPa}, {&h.Temperature750hPa, &h.WindSpeed750hPa},
		{&h.Temperature700hPa, &h.WindSpeed700hPa}, {&h.Temperature650hPa, &h.WindSpeed650hPa},
	} {
		*c.temperature, *c.wind = filled(n, 30-3*float64(i)), filled(n, 5+10*float64(i))
	}
	return r
}

func TestAloftHours_GivenAnElevation_ThenItIsReadFourHundredMetersAboveIt(t *testing.T) {
	r := &openmeteo.ForecastAPIResponse{}
	r.Hourly.Time = []string{"2026-12-31T00:00"}
	r.UpperAir = upperAirAnswer(r.Hourly.Time)
	for _, tc := range []struct {
		name                         string
		elevation, wantTemp, wantMph float64
	}{
		{"at a level", 1057, 27, 15},
		{"halfway between 750 and 700 hPa", 2339, 19.5, 40},
		{"below the lowest level", 0, 30, 5},
		{"above the highest level", 4000, 15, 55},
	} {
		got := aloftHours(r, tc.elevation)[0]
		if got == nil || !nearly(got.temperatureF, tc.wantTemp, 1e-9) || !nearly(got.windMph, tc.wantMph, 1e-9) {
			t.Errorf("%s: %+v, want %v°F and %v mph", tc.name, got, tc.wantTemp, tc.wantMph)
		}
	}
}

func TestAloftHours_MatchesHoursByTimeAndLeavesMissingOnesOut(t *testing.T) {
	r := &openmeteo.ForecastAPIResponse{}
	r.Hourly.Time = []string{"2026-12-31T00:00", "2026-12-31T01:00", "2026-12-31T02:00", "2026-12-31T03:00"}
	r.UpperAir = upperAirAnswer([]string{"2026-12-31T01:00", "2026-12-31T02:00", "2026-12-31T03:00"})
	r.UpperAir.Hourly.Temperature850hPa[0] = ptr(20)
	r.UpperAir.Hourly.WindSpeed850hPa[1] = nil
	r.UpperAir.Hourly.Temperature850hPa = r.UpperAir.Hourly.Temperature850hPa[:2] // a short column

	got := aloftHours(r, 1057)
	if got[0] != nil || got[2] != nil || got[3] != nil {
		t.Errorf("hours with no answer or a missing value = %v, %v, %v; want nil", got[0], got[2], got[3])
	}
	if got[1] == nil || !nearly(got[1].temperatureF, 20, 1e-9) {
		t.Errorf("01:00 = %+v, want the upper air's own 01:00", got[1])
	}

	r.UpperAir = nil
	if got := aloftHours(r, 1057); len(got) != 4 || got[1] != nil {
		t.Errorf("with no upper air = %v, want four nil hours", got)
	}
}

// stormWithUpperAir is a day at 1,057 m: a cold, wet NBM block, then hours with no usable NBM ratio.
func stormWithUpperAir() *openmeteo.ForecastAPIResponse {
	r := &openmeteo.ForecastAPIResponse{Timezone: "UTC", Elevation: 1057}
	for i := range 24 {
		r.Hourly.Time = append(r.Hourly.Time, time.Date(2027, 1, 2, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	r.Hourly.PrecipitationNcepNbmConus = append(spreadOver(6, 0.543), filled(18, 0)...)
	r.Hourly.SnowfallNcepNbmConus = append(spreadOver(6, 9.071), filled(18, 0)...)
	r.Hourly.Temperature2MNcepNbmConus = filled(24, 24)
	r.Hourly.Temperature2MGfsSeamless = filled(24, 24)
	r.Hourly.PrecipitationGfsSeamless = filled(24, 0.1)
	r.Hourly.SnowfallGfsSeamless = filled(24, 0.7)
	r.UpperAir = upperAirAnswer(r.Hourly.Time)
	return r
}

func TestSnowColumns_GivenUpperAir_ThenNbmsRatioComesFirstAndTheFittedRuleFillsTheRest(t *testing.T) {
	r := stormWithUpperAir()
	columns, ratios, sources := snowColumns(r)
	if !nearly(ratios[0], 9.071/0.543, 0.01) || sources[0] != SnowRatioFromNbm {
		t.Errorf("hour 0 = %v (%s), want NBM's own 16.7", ratios[0], sources[0])
	}
	want := fittedSnowRatio(24, aloftHour{27, 15})
	if !nearly(ratios[6], want, 1e-9) || sources[6] != SnowRatioFromTemperature || nearly(want, temperatureSnowRatio(24), 0.5) {
		t.Errorf("hour 6 = %v (%s), want the fitted %v and not the surface curve's %v", ratios[6], sources[6], want, temperatureSnowRatio(24))
	}
	for _, c := range columns {
		if c.model == ModelGfsSeamless && !nearly(*c.hourly.snowfall[6], 0.1*want, 1e-9) {
			t.Errorf("GFS snow = %v, want 0.1 in of water at %v", *c.hourly.snowfall[6], want)
		}
	}

	r.UpperAir = nil
	if _, ratios, sources = snowColumns(r); !nearly(ratios[6], temperatureSnowRatio(24), 1e-9) || sources[6] != SnowRatioFromTemperature {
		t.Errorf("with no upper air hour 6 = %v (%s), want the surface curve's", ratios[6], sources[6])
	}
}

func TestDerivedSnowColumns_GivenUpperAir_ThenTheAirAboveTheNewElevationIsUsed(t *testing.T) {
	r := stormWithUpperAir()
	from, to := 1057/types.FeetToMeters, 2066/types.FeetToMeters // 400 m under 850 hPa, then under 750 hPa
	_, ratios, _ := derivedSnowColumns(r, from, to)
	want := fittedSnowRatio(24+TemperatureShiftF(from, to), aloftHour{21, 35})
	if !nearly(ratios[0], want, 1e-3) {
		t.Errorf("ratio = %v, want %v from the moved temperature and 750 hPa", ratios[0], want)
	}
}

func TestHasUpperAir(t *testing.T) {
	r := stormWithUpperAir()
	if !HasUpperAir(r) {
		t.Error("the upper air is there, want true")
	}
	r.UpperAir = &openmeteo.UpperAirAPIResponse{}
	if HasUpperAir(r) {
		t.Error("an answer with no values: want false")
	}
	r.UpperAir = nil
	if HasUpperAir(r) {
		t.Error("no answer: want false")
	}
}
