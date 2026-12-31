package weather

import (
	"slices"

	"medi/internal/providers/openmeteo"
)

// aloftMeters is how far above the ground the snow ratio's temperature and wind are taken (ADR-0263).
const aloftMeters = 400.0

// aloftHour is one hour's temperature in °F and wind speed in mph aloftMeters above the ground.
type aloftHour struct {
	temperatureF float64
	windMph      float64
}

// pressureLevel is one level of the upper-air answer, at its height in the standard atmosphere.
type pressureLevel struct {
	meters      float64
	temperature []*float64
	wind        []*float64
}

// HasUpperAir says whether the forecast holds the temperature and wind above its point for any hour. Without
// them every snow ratio NBM does not give comes from surface temperature alone.
func HasUpperAir(r *openmeteo.ForecastAPIResponse) bool {
	return slices.ContainsFunc(aloftHours(r, r.Elevation), func(h *aloftHour) bool { return h != nil })
}

// aloftHours is the temperature and wind aloftMeters above a point at elevationMeters for each of the
// forecast's hours, on a straight line between the two levels around that height. Below the lowest level or
// above the highest it is that level's. Hours are matched by time; one with a value missing is nil, and
// without an upper-air answer every hour is.
func aloftHours(r *openmeteo.ForecastAPIResponse, elevationMeters float64) []*aloftHour {
	out := make([]*aloftHour, len(r.Hourly.Time))
	if r.UpperAir == nil {
		return out
	}
	h := &r.UpperAir.Hourly
	levels := []pressureLevel{
		{762, h.Temperature925hPa, h.WindSpeed925hPa},
		{1457, h.Temperature850hPa, h.WindSpeed850hPa},
		{1949, h.Temperature800hPa, h.WindSpeed800hPa},
		{2466, h.Temperature750hPa, h.WindSpeed750hPa},
		{3012, h.Temperature700hPa, h.WindSpeed700hPa},
		{3591, h.Temperature650hPa, h.WindSpeed650hPa},
	}
	height := max(levels[0].meters, min(levels[len(levels)-1].meters, elevationMeters+aloftMeters))
	k := 1
	for k < len(levels)-1 && height > levels[k].meters {
		k++
	}
	below, above := levels[k-1], levels[k]
	share := (height - below.meters) / (above.meters - below.meters)

	at := make(map[string]int, len(h.Time))
	for i, t := range h.Time {
		at[t] = i
	}
	for i, t := range r.Hourly.Time {
		j, ok := at[t]
		if !ok {
			continue
		}
		t0, ok0 := valueAt(below.temperature, j)
		t1, ok1 := valueAt(above.temperature, j)
		w0, ok2 := valueAt(below.wind, j)
		w1, ok3 := valueAt(above.wind, j)
		if ok0 && ok1 && ok2 && ok3 {
			out[i] = &aloftHour{temperatureF: t0 + share*(t1-t0), windMph: w0 + share*(w1-w0)}
		}
	}
	return out
}
