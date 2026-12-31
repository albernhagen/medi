package weather

import (
	"fmt"
	"math"
	"slices"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

// A forecast at another elevation of the same place (MEDI-348, ADR-0161) is worked out from the stored
// forecast at the place's own elevation, never fetched. Open-Meteo's elevation parameter only moves the
// temperature, by a fixed 0.65°C per 100 m; water, snowfall, rain, wind and humidity come back the same,
// and a fetch at another elevation would cost a whole new set of calls. So Medi moves the temperature
// itself, then changes the place's own rain or snow split, snow ratio and snowfall by as much as the moved
// temperature changes them (MEDI-815, ADR-0312), so more height never means less snow.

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
		notes = append(notes, "NBM and RRFS snowfall here starts from the snowfall they send at the place's own elevation, changed for the rain or snow line and the snow ratio at this one.")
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

// movedSnow is the snow left of snow and rain, in any one unit, at the elevation where the temperature is to
// instead of from. Going colder only turns rain into snow and going warmer only snow into rain, in step with
// snowShare, so at the same temperature the model's own split is kept: a model that says rain at 25°F
// (freezing rain) still says rain higher up, and a 33°F rain hour becomes snow once the moved temperature is
// 32°F or colder.
func movedSnow(snow, rain, from, to float64) float64 {
	f0, f1 := snowShare(from), snowShare(to)
	switch {
	case f1 > f0:
		return snow + rain*((f1-f0)/(1-f0))
	case f1 < f0:
		return snow * (f1 / f0)
	}
	return snow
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

// derivedSnowColumns is snowColumns at an elevation where the temperature is shift °F from the answer's, worked
// out as a change from the place's own (ADR-0312): a shift of 0 gives snowColumns' snow, colder never less and
// warmer never more. Each hour's ratio keeps its source. Wind, gusts, cloud, freezing level, water and snow
// depth are the answer's, and a value is missing only where the answer's is, so the same models count.
func derivedSnowColumns(r *openmeteo.ForecastAPIResponse, shift float64) ([]modelColumns, []float64, []SnowRatioSource) {
	base := columnsByModel(r)
	aloft := newAirAloft(r)
	ownRatios, sources := snowRatios(base, aloft, len(r.Hourly.Time))
	ratios := make([]float64, len(ownRatios))
	for i, own := range ownRatios {
		ratios[i] = own
		if surfaceF, ok := hourTemperature(base, i); ok {
			ratios[i] = movedSnowRatio(own, surfaceF, shift, aloft.ratioLoss(i, surfaceF))
		}
	}
	out := make([]modelColumns, len(base))
	for m, c := range base {
		out[m] = modelColumns{model: c.model, hourly: movedColumns(c, shift, ownRatios, ratios)}
	}
	return out, ratios, sources
}

// movedSnowRatio is an hour's ratio at the place, whichever rule gave it, plus what the fallback rule gains or
// loses as the temperature goes from surfaceF to shift °F from it, limited to 5 to 25. loss is what warm wind
// aloft takes off, the same at both: the air there is as much warmer than the surface as before, since the
// temperature moves at the standard lapse rate.
func movedSnowRatio(own, surfaceF, shift, loss float64) float64 {
	return limitSnowRatio(own + (fallbackSnowRatio(surfaceF+shift, loss) - fallbackSnowRatio(surfaceF, loss)))
}

// movedColumns is one model's columns with its temperature moved by shift °F and its snow with it, in new
// slices. The snow water is the model's own, moved (movedSnow), and the rest of its water is rain. An hour with
// no temperature keeps its split. Snowfall is the snow water times the hour's new ratio. For NBM and RRFS it is
// the snowfall they send, scaled by the change in ratio and in the snow that stays snow, plus the rain that
// turns to snow times the new ratio.
func movedColumns(c modelColumns, shift float64, ownRatios, ratios []float64) hourlyColumns {
	h, ownSnowfall := c.hourly, modelInfo(c.model).OwnSnowfall
	d := h
	d.temperature = shiftColumn(h.temperature, shift)
	d.snowfall = make([]*float64, len(h.snowfall))
	move := func(j int, snow, rain float64) float64 {
		if from, ok := valueAt(h.temperature, j); ok {
			return movedSnow(snow, rain, from, from+shift)
		}
		return snow
	}
	if !ownSnowfall {
		d.openMeteoSnowfall = make([]*float64, len(h.snowfall))
		for j, v := range h.snowfall {
			if v == nil {
				continue
			}
			// Without a water value no rain is known, and splitWater's rain is 0.
			_, rain, _ := splitWater(false, h, j)
			water := move(j, *v/OpenMeteoSnowRatio, rain)
			d.openMeteoSnowfall[j] = pointer(water * OpenMeteoSnowRatio)
			d.snowfall[j] = pointer(water * ratioAt(ratios, j))
		}
		return d
	}
	d.rain = slices.Clone(h.rain)
	for j := range h.rain {
		if snow, _, ok := splitWater(true, h, j); ok {
			water := *h.precipitation[j]
			d.rain[j] = pointer(water - move(j, snow, water-snow))
		}
	}
	for j, v := range h.snowfall {
		if v == nil {
			continue
		}
		water, _ := valueAt(h.precipitation, j)
		snow, _, ok := splitWater(true, h, j)
		rain := 0.0
		if ok {
			rain = water - snow
		}
		ratio := ratioAt(ratios, j)
		change := ratio / ratioAt(ownRatios, j)
		if water <= 0 {
			// Snowfall sent with no water has no ratio to raise.
			change = min(1, change)
		}
		d.snowfall[j] = pointer(move(j, *v*change, rain*ratio))
	}
	return d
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
