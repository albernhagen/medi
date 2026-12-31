package weather

import (
	"math"
	"medi/internal/providers/openmeteo"
	"medi/internal/types"
	"testing"
	"time"
)

func ptr(v float64) *float64 { return &v }

// filled returns n hours of v.
func filled(n int, v float64) []*float64 {
	out := make([]*float64, n)
	for i := range out {
		out[i] = ptr(v)
	}
	return out
}

// spreadOver returns n hours that add up to total.
func spreadOver(n int, total float64) []*float64 {
	return filled(n, total/float64(n))
}

func nearly(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// redMountainBlock is one cold 6-hour block at Red Mountain Pass on 2027-01-02 (checked live 2026-12-29):
// NBM 0.543 in of water and 9.071 in of snow, ECMWF 4.051 in of Open-Meteo's 7:1 snow, all at 18°F.
func redMountainBlock() []modelColumns {
	return []modelColumns{
		{model: ModelNcepNbmConus, hourly: hourlyColumns{
			precipitation: spreadOver(6, 0.543), snowfall: spreadOver(6, 9.071), temperature: filled(6, 18),
		}},
		{model: ModelEcmwIfs, hourly: hourlyColumns{
			precipitation: spreadOver(6, 0.579), snowfall: spreadOver(6, 4.051), temperature: filled(6, 18),
		}},
	}
}

func TestSnowRatios_GivenAColdNbmBlock_ThenNbmsRatioTurnsOtherModelsWaterIntoSnow(t *testing.T) {
	columns := redMountainBlock()
	ratios, _ := snowRatios(columns, nil, 6)
	for i, r := range ratios {
		if !nearly(r, 9.071/0.543, 0.01) {
			t.Fatalf("ratio[%d] = %v, want about 16.7", i, r)
		}
	}

	converted := withSnowRatios(columns, ratios)
	if got := sum(presentAt(converted[1].hourly.snowfall, []int{0, 1, 2, 3, 4, 5})); !nearly(got, 9.67, 0.01) {
		t.Errorf("ECMWF snow = %v, want about 9.7", got)
	}
	if got := sum(presentAt(converted[0].hourly.snowfall, []int{0, 1, 2, 3, 4, 5})); !nearly(got, 9.071, 1e-9) {
		t.Errorf("NBM snow = %v, want its own 9.071 unchanged", got)
	}
}

func TestSnowRatios_GivenNoUsableNbmBlock_ThenTheTemperatureRatioIsUsed(t *testing.T) {
	cases := []struct {
		name string
		nbm  hourlyColumns
	}{
		{"no NBM", hourlyColumns{}},
		{"under 0.05 in of water", hourlyColumns{precipitation: spreadOver(6, 0.04), snowfall: spreadOver(6, 0.8), temperature: filled(6, 18)}},
		{"warmer than 28°F", hourlyColumns{precipitation: spreadOver(6, 0.5), snowfall: spreadOver(6, 8), temperature: filled(6, 29)}},
		{"an hour missing", hourlyColumns{precipitation: append(spreadOver(5, 0.5), nil), snowfall: spreadOver(6, 8), temperature: filled(6, 18)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The other models are at 25°F, so the median stays 25°F however NBM's temperature counts.
			columns := []modelColumns{
				{model: ModelNcepNbmConus, hourly: tc.nbm},
				{model: ModelGemSeamless, hourly: hourlyColumns{temperature: filled(6, 25)}},
				{model: ModelGfsSeamless, hourly: hourlyColumns{temperature: filled(6, 25)}},
				{model: ModelEcmwIfs, hourly: hourlyColumns{temperature: filled(6, 25)}},
			}
			ratios, _ := snowRatios(columns, nil, 6)
			for i, r := range ratios {
				if !nearly(r, 13, 1e-9) {
					t.Errorf("ratio[%d] = %v, want 13 from 25°F", i, r)
				}
			}
		})
	}
}

func TestSnowRatiosWithSources_NamesWhereEachHoursRatioCameFrom(t *testing.T) {
	// Hours 0 to 5: a cold NBM block. Hours 6 to 11: dry, so the models' temperature. Hour 12: no temperature.
	nbm := hourlyColumns{
		precipitation: append(spreadOver(6, 0.543), filled(6, 0)...),
		snowfall:      append(spreadOver(6, 9.071), filled(6, 0)...),
		temperature:   append(append(filled(6, 18), filled(6, 30)...), nil),
	}
	ratios, sources := snowRatios([]modelColumns{{model: ModelNcepNbmConus, hourly: nbm}}, nil, 13)
	if len(sources) != 13 {
		t.Fatalf("sources = %d, want one per hour (13)", len(sources))
	}
	for i, want := range map[int]SnowRatioSource{0: SnowRatioFromNbm, 5: SnowRatioFromNbm, 6: SnowRatioFromTemperature, 11: SnowRatioFromTemperature, 12: SnowRatioDefault} {
		if sources[i] != want {
			t.Errorf("source[%d] = %q, want %q", i, sources[i], want)
		}
	}
	if ratios[12] != DefaultSnowRatio {
		t.Errorf("ratio[12] = %v, want the default %v", ratios[12], DefaultSnowRatio)
	}
}

func TestTemperatureSnowRatio_FollowsStraightLinesBetweenThePoints(t *testing.T) {
	cases := []struct{ fahrenheit, want float64 }{
		{10, 15}, {20, 15}, {25, 13}, {27.5, 11}, {30, 9}, {32, 7.5}, {34, 6}, {40, 6},
	}
	for _, tc := range cases {
		if got := temperatureSnowRatio(tc.fahrenheit); !nearly(got, tc.want, 1e-9) {
			t.Errorf("temperatureSnowRatio(%v) = %v, want %v", tc.fahrenheit, got, tc.want)
		}
	}
}

func TestSnowRatios_GivenTheMedianTemperatureOfTheModels_ThenItsRatioIsUsed(t *testing.T) {
	columns := []modelColumns{
		{model: ModelGemSeamless, hourly: hourlyColumns{temperature: filled(1, 20)}},
		{model: ModelGfsSeamless, hourly: hourlyColumns{temperature: filled(1, 35)}},
		{model: ModelEcmwIfs, hourly: hourlyColumns{temperature: []*float64{nil}}},
	}
	// Median of 20 and 35 is 27.5; the model with no value is left out.
	if got := firstRatio(columns, 1); !nearly(got, 11, 1e-9) {
		t.Errorf("ratio = %v, want 11", got)
	}
}

func TestSnowRatios_GivenNoTemperature_ThenTwelveAndMissingStaysMissing(t *testing.T) {
	columns := []modelColumns{{model: ModelGemSeamless, hourly: hourlyColumns{snowfall: []*float64{ptr(0.7), nil, ptr(0)}}}}
	ratios, _ := snowRatios(columns, nil, 3)
	for i, r := range ratios {
		if r != DefaultSnowRatio {
			t.Errorf("ratio[%d] = %v, want %v", i, r, DefaultSnowRatio)
		}
	}
	snow := withSnowRatios(columns, ratios)[0].hourly.snowfall
	if snow[0] == nil || !nearly(*snow[0], 1.2, 1e-9) {
		t.Errorf("snow[0] = %v, want 1.2", snow[0])
	}
	if snow[1] != nil {
		t.Errorf("snow[1] = %v, want missing", *snow[1])
	}
	if snow[2] == nil || *snow[2] != 0 {
		t.Errorf("snow[2] = %v, want 0", snow[2])
	}
}

func TestSnowRatios_GivenAnExtremeNbmRatio_ThenItIsLimitedTo5To25(t *testing.T) {
	high := []modelColumns{{model: ModelNcepNbmConus, hourly: hourlyColumns{
		precipitation: spreadOver(6, 0.1), snowfall: spreadOver(6, 4), temperature: filled(6, 10),
	}}}
	if got := firstRatio(high, 6); got != 25 {
		t.Errorf("ratio = %v, want 25", got)
	}
	low := []modelColumns{{model: ModelNcepNbmConus, hourly: hourlyColumns{
		precipitation: spreadOver(6, 0.5), snowfall: spreadOver(6, 1), temperature: filled(6, 10),
	}}}
	if got := firstRatio(low, 6); got != 5 {
		t.Errorf("ratio = %v, want 5", got)
	}
}

func TestSnowRatios_SplitsHoursIntoBlocksOfSixFromTheFirstHour(t *testing.T) {
	// A cold NBM block from hour 0 to 5, then a dry block from 6 to 11 at 30°F.
	nbm := hourlyColumns{
		precipitation: append(spreadOver(6, 0.543), filled(6, 0)...),
		snowfall:      append(spreadOver(6, 9.071), filled(6, 0)...),
		temperature:   append(filled(6, 18), filled(6, 30)...),
	}
	ratios, _ := snowRatios([]modelColumns{{model: ModelNcepNbmConus, hourly: nbm}}, nil, 12)
	if !nearly(ratios[5], 16.7, 0.01) || ratios[6] != 9 {
		t.Errorf("ratios = %v, want about 16.7 to hour 5 and 9 from hour 6", ratios)
	}
}

func TestMapForecast_GivenACachedAnswer_ThenItIsNotChangedAndSnowRatioIsSet(t *testing.T) {
	resp := &openmeteo.ForecastAPIResponse{Timezone: "UTC"}
	for i := 0; i < 24; i++ {
		resp.Hourly.Time = append(resp.Hourly.Time, time.Date(2027, 1, 2, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	resp.Hourly.PrecipitationNcepNbmConus = spreadOver(24, 0.543*4)
	resp.Hourly.SnowfallNcepNbmConus = spreadOver(24, 9.071*4)
	resp.Hourly.Temperature2MNcepNbmConus = filled(24, 18)
	resp.Hourly.SnowfallEcmwfIfs = spreadOver(24, 4.051*4)
	before := *resp.Hourly.SnowfallEcmwfIfs[0]

	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, resp, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got := forecast.DailyForecasts[0].HourlyForecasts[0].SnowRatioSource; got != SnowRatioFromNbm {
		t.Errorf("hour 0's ratio source = %q, want nbm", got)
	}
	if *resp.Hourly.SnowfallEcmwfIfs[0] != before {
		t.Errorf("the cached answer's snowfall changed: %v, was %v", *resp.Hourly.SnowfallEcmwfIfs[0], before)
	}
	day := forecast.DailyForecasts[0]
	if got := day.TotalSnowfall[ModelEcmwIfs].Inches; !nearly(got, 9.67*4, 0.05) {
		t.Errorf("ECMWF day snow = %v, want about %v", got, 9.67*4)
	}
	if got := day.TotalSnowfall[ModelNcepNbmConus].Inches; !nearly(got, 9.071*4, 1e-9) {
		t.Errorf("NBM day snow = %v, want %v", got, 9.071*4)
	}
	if got := day.HourlyForecasts[0].SnowRatio; !nearly(got, 16.7, 0.01) {
		t.Errorf("hour 0 snow ratio = %v, want about 16.7", got)
	}
}

// firstRatio is the first hour's snow ratio.
func firstRatio(columns []modelColumns, n int) float64 {
	ratios, _ := snowRatios(columns, nil, n)
	return ratios[0]
}

func TestMapForecast_GivenSmallNegativeModelSnowfall_ThenItCountsAsZero(t *testing.T) {
	resp := &openmeteo.ForecastAPIResponse{Timezone: "UTC"}
	for i := 0; i < 24; i++ {
		resp.Hourly.Time = append(resp.Hourly.Time, time.Date(2027, 1, 2, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	resp.Hourly.PrecipitationGfsSeamless = filled(24, 0.01)
	resp.Hourly.SnowfallGfsSeamless = filled(24, -0.01)
	resp.Hourly.PrecipitationNcepNbmConus = filled(24, 0)
	resp.Hourly.RainNcepNbmConus = filled(24, 0)
	resp.Hourly.SnowfallNcepNbmConus = filled(24, -0.01)

	forecast, err := mapForecastAPIResponseToForecast(types.ForecastPoint{}, ModelGfsSeamless, resp, time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	day := forecast.DailyForecasts[0]
	hour := day.HourlyForecasts[0]
	for _, model := range []string{ModelGfsSeamless, ModelNcepNbmConus} {
		if got := hour.Snowfall[model].Inches; got != 0 {
			t.Errorf("%s hour snowfall = %v, want 0", model, got)
		}
		if got := day.TotalSnowfall[model].Inches; got != 0 {
			t.Errorf("%s day snowfall = %v, want 0", model, got)
		}
	}
	if got := hour.SnowWater[ModelGfsSeamless].Inches; got != 0 {
		t.Errorf("GFS snow water = %v, want 0", got)
	}
	if got := hour.RainWater[ModelGfsSeamless].Inches; !nearly(got, 0.01, 1e-9) {
		t.Errorf("GFS rain water = %v, want the hour's 0.01 of water", got)
	}
	if got := *resp.Hourly.SnowfallGfsSeamless[0]; got != -0.01 {
		t.Errorf("the cached answer's snowfall changed to %v", got)
	}
}
