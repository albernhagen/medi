package weather

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Adjusted water (MEDI-357, ADR-0183): a station fit stores, per model, the factor that turns a model's
// forecast water into what the nearest measuring station measured over a past window. The forecast answer
// shows each model's hourly water times its factor beside the raw water, and the snow that adjusted water
// makes at the hour's own snow ratio (ADR-0109). Working the factor out and storing it is another job's.

// MaxWaterFactor is the largest factor used. A stored factor above it, at or below 0, or not a number is
// treated as no factor for that model, so a bad record can't turn a dusting into a storm.
const MaxWaterFactor = 10.0

// StationFit is the fit stored for a point: the station it was fitted against, the days it covered and
// each model's factor, keyed by model ID (ModelGfsSeamless and the others).
type StationFit struct {
	StationName string
	// From and To are the fit window's first and last day, YYYY-MM-DD.
	From    string
	To      string
	Factors map[string]float64
}

// StationFits is the port to the stored station fits. It must read only what is stored: no Open-Meteo or
// station call, so the forecast answer costs no more calls than the forecast itself.
type StationFits interface {
	// StationFit returns the fit stored for the point. found is false when none is stored.
	StationFit(latitude, longitude float64) (fit StationFit, found bool, err error)
}

// NoStationFits is the StationFits used until a fit store exists: it never has a fit.
type NoStationFits struct{}

// StationFit always reports no fit.
func (NoStationFits) StationFit(float64, float64) (StationFit, bool, error) {
	return StationFit{}, false, nil
}

// AdjustmentStatus says whether a forecast has adjusted water.
type AdjustmentStatus string

const (
	// AdjustmentApplied: at least one model has a factor and adjusted values.
	AdjustmentApplied AdjustmentStatus = "adjusted"
	// AdjustmentNoFit: no fit is stored for the point.
	AdjustmentNoFit AdjustmentStatus = "no_fit"
	// AdjustmentNoFactor: a fit is stored for the point, but none of the forecast's models has a usable factor.
	AdjustmentNoFactor AdjustmentStatus = "no_factor"
	// AdjustmentUnavailable: the stored fit could not be read or is not valid. The forecast still answers.
	AdjustmentUnavailable AdjustmentStatus = "unavailable"
)

// Reasons given with each status but AdjustmentApplied.
const (
	ReasonNoFit       = "No station fit is stored for this point yet, so there are no adjusted values."
	ReasonNoFactor    = "The station fit for this point has no factor for any of these models, so there are no adjusted values."
	ReasonUnavailable = "The station fit for this point could not be read, so there are no adjusted values."
	// ReasonModelNoFactor is given when some models have a factor and the ones in ModelsWithoutFactor don't.
	ReasonModelNoFactor = "The station fit has no factor for the models listed, so they have no adjusted values."
)

// ModelAdjustment is one model's factor and its adjusted hours, one value per hour of the forecast in order
// (every day's hours, day by day). nil is an hour the model has no raw value for.
type ModelAdjustment struct {
	Factor float64
	// Precipitation is the hour's raw water times Factor, in inches.
	Precipitation []*float64
	// Snowfall is the hour's snow water times Factor, times the hour's snow ratio, in inches. Only the water
	// that fell as snow makes snow, so a rain hour adds none.
	Snowfall []*float64
}

// WaterAdjustment is a forecast's adjusted water.
type WaterAdjustment struct {
	Status AdjustmentStatus
	// Reason says, in a sentence, why some or all models have no adjusted values; empty when every model
	// with water has them.
	Reason string
	// StationName, From and To describe the fit used; empty unless Status is AdjustmentApplied or
	// AdjustmentNoFactor.
	StationName string
	From        string
	To          string
	// Models holds the adjusted models, keyed by model ID.
	Models map[string]ModelAdjustment
	// ModelsWithoutFactor are the forecast's models with water but no usable factor, sorted.
	ModelsWithoutFactor []string
}

// AdjustWater reads the point's stored fit and works out each model's adjusted hours from the forecast. It
// makes no call but the one to fits. A failed read or an invalid fit gives AdjustmentUnavailable and the
// error, for the caller to log; the forecast itself is never affected.
func AdjustWater(f *Forecast, fits StationFits) (WaterAdjustment, error) {
	if fits == nil {
		return WaterAdjustment{Status: AdjustmentNoFit, Reason: ReasonNoFit}, nil
	}
	c := f.ForecastPoint.Coordinates
	fit, found, err := fits.StationFit(c.Latitude, c.Longitude)
	if err != nil {
		return unavailable(), fmt.Errorf("read station fit: %w", err)
	}
	if !found {
		return WaterAdjustment{Status: AdjustmentNoFit, Reason: ReasonNoFit}, nil
	}
	if err := checkFit(fit); err != nil {
		return unavailable(), err
	}
	return applyFit(f, fit), nil
}

func unavailable() WaterAdjustment {
	return WaterAdjustment{Status: AdjustmentUnavailable, Reason: ReasonUnavailable}
}

// checkFit refuses a fit with no station name or a window that is not two dates in order.
func checkFit(fit StationFit) error {
	if strings.TrimSpace(fit.StationName) == "" {
		return errors.New("station fit has no station name")
	}
	from, errFrom := time.Parse(time.DateOnly, fit.From)
	to, errTo := time.Parse(time.DateOnly, fit.To)
	if errFrom != nil || errTo != nil || to.Before(from) {
		return fmt.Errorf("station fit window %q to %q is not two dates in order", fit.From, fit.To)
	}
	return nil
}

// usableFactor reports whether a stored factor is one AdjustWater uses.
func usableFactor(factor float64) bool {
	return !math.IsNaN(factor) && factor > 0 && factor <= MaxWaterFactor
}

func applyFit(f *Forecast, fit StationFit) WaterAdjustment {
	var hours []HourlyForecast
	for _, d := range f.DailyForecasts {
		hours = append(hours, d.HourlyForecasts...)
	}

	out := WaterAdjustment{
		StationName: fit.StationName, From: fit.From, To: fit.To, Models: map[string]ModelAdjustment{},
	}
	for _, m := range AllModels {
		if !hasWater(m.ID, hours) {
			continue
		}
		factor, ok := fit.Factors[m.ID]
		if !ok || !usableFactor(factor) {
			out.ModelsWithoutFactor = append(out.ModelsWithoutFactor, m.ID)
			continue
		}
		out.Models[m.ID] = adjustModel(m.ID, factor, hours)
	}
	sort.Strings(out.ModelsWithoutFactor)

	switch {
	case len(out.Models) == 0:
		out.Status, out.Reason = AdjustmentNoFactor, ReasonNoFactor
	case len(out.ModelsWithoutFactor) > 0:
		out.Status, out.Reason = AdjustmentApplied, ReasonModelNoFactor
	default:
		out.Status = AdjustmentApplied
	}
	return out
}

func hasWater(model string, hours []HourlyForecast) bool {
	for _, h := range hours {
		if h.Precipitation.HasModel(model) {
			return true
		}
	}
	return false
}

func adjustModel(model string, factor float64, hours []HourlyForecast) ModelAdjustment {
	adj := ModelAdjustment{
		Factor:        factor,
		Precipitation: make([]*float64, len(hours)),
		Snowfall:      make([]*float64, len(hours)),
	}
	for i, h := range hours {
		if p, ok := h.Precipitation[model]; ok {
			water := p.Inches * factor
			adj.Precipitation[i] = &water
		}
		if s, ok := h.SnowWater[model]; ok {
			snow := s.Inches * factor * h.SnowRatio
			adj.Snowfall[i] = &snow
		}
	}
	return adj
}
