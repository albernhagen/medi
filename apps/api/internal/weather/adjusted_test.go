package weather

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"medi/internal/types"
)

type fakeStationFits struct {
	fit   StationFit
	found bool
	err   error
	calls int
	lat   float64
	lon   float64
}

func (f *fakeStationFits) StationFit(lat, lon float64) (StationFit, bool, error) {
	f.calls++
	f.lat, f.lon = lat, lon
	return f.fit, f.found, f.err
}

func inches(v float64) types.Precipitation { return types.NewPrecipitationFromInches(v) }

// adjustForecast is two days of one hour each at (39.1, -107.6). GFS has water in both hours, snow water
// in the first only; ECMWF has water in the second hour only; NBM has none.
func adjustForecast() *Forecast {
	hour := func(ratio float64, water, snowWater ModelValues[types.Precipitation]) HourlyForecast {
		return HourlyForecast{SnowRatio: ratio, Precipitation: water, SnowWater: snowWater}
	}
	return &Forecast{
		ForecastPoint: types.ForecastPoint{Coordinates: types.Coords{Latitude: 39.1, Longitude: -107.6}},
		DailyForecasts: []DailyForecast{
			{HourlyForecasts: []HourlyForecast{hour(12,
				ModelValues[types.Precipitation]{ModelGfsSeamless: inches(0.2)},
				ModelValues[types.Precipitation]{ModelGfsSeamless: inches(0.2)},
			)}},
			{HourlyForecasts: []HourlyForecast{hour(15,
				ModelValues[types.Precipitation]{ModelGfsSeamless: inches(0.1), ModelEcmwIfs: inches(0.4)},
				ModelValues[types.Precipitation]{ModelGfsSeamless: inches(0), ModelEcmwIfs: inches(0.3)},
			)}},
		},
	}
}

func goodFit(factors map[string]float64) StationFit {
	return StationFit{StationName: "Red Mountain Pass", From: "2026-10-31", To: "2026-12-29", Factors: factors}
}

func nearPtr(t *testing.T, name string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %v", name, want)
	}
	if math.Abs(*got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", name, *got, want)
	}
}

func TestAdjustWater_RawTimesFactorAndSnowAtTheHoursRatio(t *testing.T) {
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 0.8, ModelEcmwIfs: 1.5})}
	got, err := AdjustWater(adjustForecast(), fits)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != AdjustmentApplied || got.Reason != "" {
		t.Fatalf("status %q reason %q, want adjusted with no reason", got.Status, got.Reason)
	}
	if got.StationName != "Red Mountain Pass" || got.From != "2026-10-31" || got.To != "2026-12-29" {
		t.Fatalf("fit = %q %q %q", got.StationName, got.From, got.To)
	}
	gfs := got.Models[ModelGfsSeamless]
	if gfs.Factor != 0.8 || len(gfs.Precipitation) != 2 || len(gfs.Snowfall) != 2 {
		t.Fatalf("gfs = %+v", gfs)
	}
	nearPtr(t, "gfs water 0", gfs.Precipitation[0], 0.16)
	nearPtr(t, "gfs water 1", gfs.Precipitation[1], 0.08)
	nearPtr(t, "gfs snow 0", gfs.Snowfall[0], 0.2*0.8*12)
	nearPtr(t, "gfs snow 1 (rain only)", gfs.Snowfall[1], 0)

	ecmwf := got.Models[ModelEcmwIfs]
	if ecmwf.Precipitation[0] != nil || ecmwf.Snowfall[0] != nil {
		t.Fatalf("ecmwf hour 0 has no raw value, got %v %v", ecmwf.Precipitation[0], ecmwf.Snowfall[0])
	}
	nearPtr(t, "ecmwf water 1", ecmwf.Precipitation[1], 0.6)
	nearPtr(t, "ecmwf snow 1", ecmwf.Snowfall[1], 0.3*1.5*15)

	if _, ok := got.Models[ModelNcepNbmConus]; ok {
		t.Fatal("NBM has no water, so it should have no adjustment")
	}
	if len(got.ModelsWithoutFactor) != 0 {
		t.Fatalf("models without factor = %v, want none", got.ModelsWithoutFactor)
	}
	if fits.calls != 1 || fits.lat != 39.1 || fits.lon != -107.6 {
		t.Fatalf("fits read %d times at %v,%v, want once at the point", fits.calls, fits.lat, fits.lon)
	}
}

func TestAdjustWater_ModelWithoutFactorIsListedWithAReason(t *testing.T) {
	fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: 0.8})}
	got, err := AdjustWater(adjustForecast(), fits)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != AdjustmentApplied || got.Reason != ReasonModelNoFactor {
		t.Fatalf("status %q reason %q", got.Status, got.Reason)
	}
	if !reflect.DeepEqual(got.ModelsWithoutFactor, []string{ModelEcmwIfs}) {
		t.Fatalf("models without factor = %v", got.ModelsWithoutFactor)
	}
	if _, ok := got.Models[ModelEcmwIfs]; ok {
		t.Fatal("ECMWF has no factor but was adjusted")
	}
}

func TestAdjustWater_UnusableFactorsCountAsNone(t *testing.T) {
	for name, factor := range map[string]float64{
		"zero": 0, "negative": -1, "nan": math.NaN(), "infinite": math.Inf(1), "too large": MaxWaterFactor + 0.1,
	} {
		t.Run(name, func(t *testing.T) {
			fits := &fakeStationFits{found: true, fit: goodFit(map[string]float64{ModelGfsSeamless: factor, ModelEcmwIfs: factor})}
			got, err := AdjustWater(adjustForecast(), fits)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != AdjustmentNoFactor || got.Reason != ReasonNoFactor || len(got.Models) != 0 {
				t.Fatalf("got %+v, want no_factor with no models", got)
			}
			if got.StationName != "Red Mountain Pass" {
				t.Fatalf("station = %q, want the fit's station", got.StationName)
			}
		})
	}
}

func TestAdjustWater_NoFitSaysWhy(t *testing.T) {
	for name, fits := range map[string]StationFits{
		"not stored": &fakeStationFits{},
		"no store":   NoStationFits{},
		"nil port":   nil,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := AdjustWater(adjustForecast(), fits)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != AdjustmentNoFit || got.Reason != ReasonNoFit || len(got.Models) != 0 || got.StationName != "" {
				t.Fatalf("got %+v, want no_fit and nothing else", got)
			}
		})
	}
}

func TestAdjustWater_ReadFailureOrBadFitIsUnavailable(t *testing.T) {
	cases := map[string]*fakeStationFits{
		"read failed":     {err: errors.New("store down")},
		"no station name": {found: true, fit: StationFit{From: "2026-10-31", To: "2026-12-29", Factors: map[string]float64{ModelGfsSeamless: 1}}},
		"bad date":        {found: true, fit: StationFit{StationName: "X", From: "yesterday", To: "2026-12-29"}},
		"window reversed": {found: true, fit: StationFit{StationName: "X", From: "2026-12-29", To: "2026-10-31"}},
	}
	for name, fits := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := AdjustWater(adjustForecast(), fits)
			if err == nil {
				t.Fatal("want an error to log")
			}
			if got.Status != AdjustmentUnavailable || got.Reason != ReasonUnavailable || len(got.Models) != 0 {
				t.Fatalf("got %+v, want unavailable with no models", got)
			}
		})
	}
}
