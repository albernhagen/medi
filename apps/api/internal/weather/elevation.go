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
// itself, then changes the snow at the place's own elevation for it (MEDI-815, ADR-0317): the same hour never
// has less snow higher up.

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
		notes = append(notes, "NBM and RRFS snowfall here is the snowfall they send for the place's own elevation, changed for the temperature at this one.")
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

// snowShareChange is what changes in a model's own rain or snow split between the elevation where the
// temperature is from and the one where it is to: gained is the share of its rain that turns to snow, and kept
// the share of its snow that stays snow. Going colder only adds snow and going warmer only takes it away, in
// step with snowShare, so at the same temperature the model's own split is kept: a model that says rain at 25°F
// (freezing rain) still says rain higher up, and a 33°F rain hour becomes snow once the moved temperature is
// 32°F or colder.
func snowShareChange(from, to float64) (gained, kept float64) {
	f0, f1 := snowShare(from), snowShare(to)
	switch {
	case f1 > f0:
		return (f1 - f0) / (1 - f0), 1
	case f1 < f0:
		return 0, f1 / f0
	}
	return 0, 1
}

// movedOpenMeteoSnowfall is one hour's Open-Meteo 7:1 snowfall after a snowShareChange, for the hour's water.
// Its rain is the water its snow water (snowfall over 7) leaves. Snow water over the water is kept: Open-Meteo
// rounds the two apart.
func movedOpenMeteoSnowfall(snowfall, water, gained, kept float64) float64 {
	rain := max(0, water-snowfall/OpenMeteoSnowRatio)
	return (snowfall + gained*rain*OpenMeteoSnowRatio) * kept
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

// derivedSnowColumns is snowColumns at an elevation where the temperature is shift °F from the answer's. It
// changes snowColumns' answer rather than starting over, so a shift of 0 gives the same snow, colder never less
// and warmer never more. A value missing there is missing here, so the same models count in every total.
//
//   - Every model's temperature moves by shift. Precipitation, wind, gusts, cloud, freezing level and snow depth
//     are the answer's.
//   - Each hour's snow ratio is the one at the place's own elevation, NBM's where it was used, changed by
//     movedSnowRatio. Its source says where it started.
//   - A model's rain and snow turn into each other by snowShareChange at the model's own temperature; without
//     one its split stays.
//   - NBM's and RRFS's snowfall is their own, moved by movedOwnSnowfall. Every other model's is its moved snow
//     water times the hour's ratio.
func derivedSnowColumns(r *openmeteo.ForecastAPIResponse, shift float64) ([]modelColumns, []float64, []SnowRatioSource) {
	base := columnsByModel(r)
	aloft := newAirAloft(r)
	ownRatios, sources := snowRatios(base, aloft, len(r.Hourly.Time))
	ratios := make([]float64, len(ownRatios))
	for i, own := range ownRatios {
		ratios[i] = movedSnowRatio(own, base, aloft, i, shift)
	}
	out := make([]modelColumns, len(base))
	for m, c := range base {
		h := c.hourly
		d := h
		d.temperature = shiftColumn(h.temperature, shift)
		if modelInfo(c.model).OwnSnowfall {
			d.rain, d.snowfall = movedOwnSnowfall(h, ownRatios, ratios, shift)
		} else {
			// The rain column stays the answer's: splitWater reads it for NBM and RRFS only.
			d.openMeteoSnowfall = make([]*float64, len(h.openMeteoSnowfall))
			for j, v := range h.openMeteoSnowfall {
				if v == nil {
					continue
				}
				water, _ := valueAt(h.precipitation, j)
				gained, kept := hourShareChange(h, j, shift)
				moved := movedOpenMeteoSnowfall(*v, water, gained, kept)
				d.openMeteoSnowfall[j] = &moved
			}
			d.snowfall = convertSnowfall(d.openMeteoSnowfall, ratios)
		}
		out[m] = modelColumns{model: c.model, hourly: d}
	}
	return out, ratios, sources
}

// movedSnowRatio is hour i's ratio where the temperature is shift °F from the answer's: own, the ratio at the
// place's own elevation, plus what the fallback rule changes by, limited to 5 to 25. columns are the answer's.
// The air aloft is the one read for the place's own elevation: as the temperature moves at the standard lapse
// rate, it is as much warmer than the surface as before, so it takes the same off the ratio. With no temperature
// the ratio stays.
func movedSnowRatio(own float64, columns []modelColumns, aloft airAloft, i int, shift float64) float64 {
	surface, ok := medianTemperature(columns, i)
	if !ok {
		return own
	}
	loss := aloft.ratioLoss(i, surface)
	change := fallbackSnowRatio(surface+shift, loss) - fallbackSnowRatio(surface, loss)
	return limitedSnowRatio(own + change)
}

// movedOwnSnowfall is the rain and snowfall of a model that sends its own snowfall (NBM, RRFS) where the
// temperature is shift °F from h's, in new columns. The snowfall it sends changes as the hour's ratio does, and
// only the share that stays snow is kept; rain that turns to snow (ownSnowfallRain) is added at the new ratio.
// The sent snowfall can be far drier than the hour's ratio, so the result is limited to maxSnowRatio times the
// water, or to the sent snowfall when that is more: the limit never takes away snow the model sent.
// Snowfall sent with no water has no ratio, so it only shrinks where snow turns to rain.
func movedOwnSnowfall(h hourlyColumns, ownRatios, ratios []float64, shift float64) (rain, snowfall []*float64) {
	rain = make([]*float64, len(h.rain))
	for j, v := range h.rain {
		if v == nil {
			continue
		}
		gained, kept := hourShareChange(h, j, shift)
		snowWater, _, _ := splitWater(true, h, j)
		moved := *v - gained*max(0, *v) + (1-kept)*snowWater
		rain[j] = &moved
	}
	snowfall = make([]*float64, len(h.snowfall))
	for j, v := range h.snowfall {
		if v == nil {
			continue
		}
		gained, kept := hourShareChange(h, j, shift)
		moved := *v * kept
		if water, _ := valueAt(h.precipitation, j); water > 0 {
			own, there := ratioAt(ownRatios, j), ratioAt(ratios, j)
			sentRain, _ := valueAt(h.rain, j)
			moved = moved*(there/own) + gained*ownSnowfallRain(*v, water, sentRain, own)*there
			moved = min(moved, max(*v, water*maxSnowRatio))
		}
		snowfall[j] = &moved
	}
	return rain, snowfall
}

// ownSnowfallRain is the rain in an hour's water, above 0, for a model that sends its own snowfall: the water
// that snowfall leaves at the hour's ratio, or the rain the model sends when that is more. The rain alone is
// not enough, because Open-Meteo sends 0 for NBM and RRFS even in warm hours with water and no snowfall.
func ownSnowfallRain(snowfall, water, sentRain, ratio float64) float64 {
	left := water - max(0, snowfall)/ratio
	return min(water, max(0, left, sentRain))
}

// hourShareChange is snowShareChange for hour j of h, shift °F from its temperature: no change without one.
func hourShareChange(h hourlyColumns, j int, shift float64) (gained, kept float64) {
	from, ok := valueAt(h.temperature, j)
	if !ok {
		return 0, 1
	}
	return snowShareChange(from, from+shift)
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
