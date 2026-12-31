package weather

import (
	"fmt"
	"math"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// A forecast at another elevation of the same place (MEDI-348, ADR-0161) is worked out from the stored
// forecast at the place's own elevation, never fetched. Open-Meteo's elevation parameter only moves the
// temperature, by a fixed 0.65°C per 100 m; water, snowfall, rain, wind and humidity come back the same,
// and a fetch at another elevation would cost a whole new set of calls. So Medi moves the temperature
// itself, then reruns its own rain or snow split and snow ratio at the moved temperature.

const (
	// LapseRateCPer100M is the temperature change per 100 m of height, the same rate Open-Meteo uses.
	LapseRateCPer100M = 0.65
	// MinElevationFeet and MaxElevationFeet bound an elevation a forecast can be worked out at.
	MinElevationFeet = 0.0
	MaxElevationFeet = 20500.0
	// MaxElevationOffsetFeet is the furthest, up or down, an elevation can be from the place's own.
	MaxElevationOffsetFeet = 6000.0

	// allSnowF and allRainF bound the temperatures where precipitation turns from snow to rain: at or
	// below allSnowF it is all snow, at or above allRainF all rain, and between them the snow share falls
	// in a straight line.
	allSnowF = 32.0
	allRainF = 38.0
)

// ErrElevationOutOfRange means the elevation asked for is outside 0 to 20,500 ft or more than 6,000 ft
// from the place's own.
var ErrElevationOutOfRange = fmt.Errorf("elevation must be between %.0f and %.0f ft and within %.0f ft of the place's own", MinElevationFeet, MaxElevationFeet, MaxElevationOffsetFeet)

// ValidElevation reports whether toFeet is an elevation a forecast can be worked out at from fromFeet.
func ValidElevation(fromFeet, toFeet float64) bool {
	if math.IsNaN(toFeet) || math.IsInf(toFeet, 0) {
		return false
	}
	return toFeet >= MinElevationFeet && toFeet <= MaxElevationFeet && math.Abs(toFeet-fromFeet) <= MaxElevationOffsetFeet
}

// TemperatureShiftF is the change in °F going from fromFeet to toFeet: about -3.57°F per 1,000 ft up.
func TemperatureShiftF(fromFeet, toFeet float64) float64 {
	meters := (toFeet - fromFeet) * types.FeetToMeters
	return -meters / 100 * LapseRateCPer100M * 9 / 5
}

// DerivedElevation says a forecast was worked out at another elevation, and from which.
type DerivedElevation struct {
	// FromFeet is the place's own elevation, the one the stored forecast is for.
	FromFeet float64
	// ToFeet is the elevation the answer is for.
	ToFeet float64
	// Notes are plain sentences for the reader about what was and was not moved.
	Notes []string
}

// newDerivedElevation describes a forecast worked out at toFeet from the one at fromFeet.
func newDerivedElevation(fromFeet, toFeet float64, ownSnowfallNote bool) *DerivedElevation {
	notes := []string{fmt.Sprintf(
		"Worked out from the forecast at %s ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart.",
		thousands(fromFeet),
	)}
	if ownSnowfallNote {
		notes = append(notes, "NBM and RRFS snowfall here is their water times Medi's snow ratio at this elevation, not the snowfall they send.")
	}
	return &DerivedElevation{FromFeet: fromFeet, ToFeet: toFeet, Notes: notes}
}

// thousands formats whole feet with a comma every three digits: 11018 is "11,018".
func thousands(feet float64) string {
	n := int64(math.Round(feet))
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// snowShare is the share of precipitation, 0 to 1, that falls as snow at a temperature in °F.
func snowShare(fahrenheit float64) float64 {
	switch {
	case fahrenheit <= allSnowF:
		return 1
	case fahrenheit >= allRainF:
		return 0
	}
	return (allRainF - fahrenheit) / (allRainF - allSnowF)
}

// movedSnowShare is the model's snow share at the place's own elevation, share, moved to the elevation
// where the temperature is to instead of from. Going colder only adds snow and going warmer only takes it
// away, in step with snowShare, so at the same temperature the model's own split is kept: a model that
// says rain at 25°F (freezing rain) still says rain higher up, and a 33°F rain hour becomes snow once the
// moved temperature is 32°F or colder.
func movedSnowShare(share, from, to float64) float64 {
	f0, f1 := snowShare(from), snowShare(to)
	switch {
	case f1 > f0:
		// Colder: the rain left over turns to snow in the share snowShare grows by.
		share += (1 - share) * (f1 - f0) / (1 - f0)
	case f1 < f0:
		// Warmer: the snow turns to rain in the share snowShare shrinks by.
		share *= f1 / f0
	}
	return max(0, min(1, share))
}

// GetForecastAtElevation returns the forecast for the point at elevationFeet. It reads the forecast at the
// point's own elevation, from the cache when it is there or else with one fetch, and works the answer out
// from it. It never asks Open-Meteo for another elevation. At the point's own elevation it is GetForecast.
func (s *weatherService) GetForecastAtElevation(point types.ForecastPoint, elevationFeet float64) (*Forecast, error) {
	own := point.Elevation.Feet
	if !ValidElevation(own, elevationFeet) {
		return nil, ErrElevationOutOfRange
	}
	tz, err := s.timezoneService.GetTimezone(point.Coordinates.Latitude, point.Coordinates.Longitude)
	if err != nil {
		return nil, fmt.Errorf("failed to determine timezone: %w", err)
	}
	apiResponse, err := s.forecastProvider.GetForecast(point.Coordinates.Latitude, point.Coordinates.Longitude, point.Elevation.Meters, s.cfg.App.ForecastDays, tz)
	if err != nil {
		return nil, fmt.Errorf("failed to get forecast: %w", err)
	}
	if elevationFeet == own {
		return mapForecastAPIResponseToForecast(point, ModelGfsSeamless, apiResponse, s.now())
	}
	return mapDerivedForecast(point, ModelGfsSeamless, apiResponse, s.now(), elevationFeet)
}

// mapDerivedForecast maps the stored answer at the point's own elevation to the forecast at elevationFeet.
// The answer is never changed: moved columns are new slices. The forecast's point carries the new
// elevation.
func mapDerivedForecast(point types.ForecastPoint, primaryModel string, apiResponse *openmeteo.ForecastAPIResponse, now time.Time, elevationFeet float64) (*Forecast, error) {
	shift := TemperatureShiftF(point.Elevation.Feet, elevationFeet)
	columns, ratios, sources := derivedSnowColumns(apiResponse, shift)
	derivedPoint := point
	derivedPoint.Elevation = types.NewElevationFromFeet(elevationFeet)
	forecast, err := mapForecastColumns(derivedPoint, primaryModel, apiResponse, now, columns, ratios, sources, shiftedConditions(apiResponse.Conditions, shift))
	if err != nil {
		return nil, err
	}
	ownSnowfall := false
	for _, c := range columns {
		if modelInfo(c.model).OwnSnowfall && hasAnyValue(c.hourly.snowfall) {
			ownSnowfall = true
		}
	}
	forecast.Derived = newDerivedElevation(point.Elevation.Feet, elevationFeet, ownSnowfall)
	return forecast, nil
}

// derivedSnowColumns is snowColumns at an elevation where the temperature is shift °F from the answer's.
// Every model's temperature moves by shift. Each hour's snow water is the model's own split moved to the
// new temperature (movedSnowShare), and rain water is the rest; precipitation stays. The snow ratio of
// every hour is the fallback rule's at the models' median moved temperature: NBM's own block ratio is for the
// place's own elevation, so it is not used. The air aloft is the one read for the place's own elevation, now
// higher or lower above the point; as the temperature moves at the standard lapse rate, it is as much warmer
// than the surface as before. Every model's snowfall, NBM's and RRFS's too, is its moved snow water
// times that ratio. Wind, gusts, cloud, freezing level and snow depth are the answer's.
func derivedSnowColumns(r *openmeteo.ForecastAPIResponse, shift float64) ([]modelColumns, []float64, []SnowRatioSource) {
	base := columnsByModel(r)
	n := len(r.Hourly.Time)
	out := make([]modelColumns, len(base))
	snowWater := make([][]*float64, len(base))
	for m, c := range base {
		h := c.hourly
		own := modelInfo(c.model).OwnSnowfall
		d := h
		d.temperature = shiftColumn(h.temperature, shift)
		d.rain = make([]*float64, len(h.precipitation))
		d.openMeteoSnowfall = make([]*float64, len(h.precipitation))
		snowWater[m] = make([]*float64, len(h.precipitation))
		for j := range h.precipitation {
			snow, _, ok := splitWater(own, h, j)
			if !ok {
				continue
			}
			water := *h.precipitation[j]
			if from, okT := valueAt(h.temperature, j); okT && water > 0 {
				snow = movedSnowShare(snow/water, from, from+shift) * water
			}
			rain := max(0, water-snow)
			omSnow := snow * OpenMeteoSnowRatio
			d.rain[j], d.openMeteoSnowfall[j], snowWater[m][j] = &rain, &omSnow, &snow
		}
		out[m] = modelColumns{model: c.model, hourly: d}
	}
	aloft := newAirAloft(r)
	aloft.lapseF -= shift
	ratios := make([]float64, n)
	sources := make([]SnowRatioSource, n)
	for i := range ratios {
		ratios[i], sources[i] = hourFallbackRatio(out, aloft, i)
	}
	for m := range out {
		snowfall := make([]*float64, len(snowWater[m]))
		for j, w := range snowWater[m] {
			if w == nil {
				continue
			}
			ratio := DefaultSnowRatio
			if j < n {
				ratio = ratios[j]
			}
			v := *w * ratio
			snowfall[j] = &v
		}
		out[m].hourly.snowfall = snowfall
	}
	return out, ratios, sources
}

// shiftColumn is column with every value moved by shift, in a new slice; a missing value stays missing.
func shiftColumn(column []*float64, shift float64) []*float64 {
	if column == nil {
		return nil
	}
	out := make([]*float64, len(column))
	for i, v := range column {
		if v != nil {
			moved := *v + shift
			out[i] = &moved
		}
	}
	return out
}

// shiftedConditions is the point's conditions with the feels-like temperature moved by shift, in a copy.
// The rest (humidity, cloud layers, visibility, weather code) is the answer's.
func shiftedConditions(c *openmeteo.ConditionsAPIResponse, shift float64) *openmeteo.ConditionsAPIResponse {
	if c == nil {
		return nil
	}
	moved := *c
	moved.Hourly.ApparentTemperature = shiftColumn(c.Hourly.ApparentTemperature, shift)
	return &moved
}
