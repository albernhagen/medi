// Package waterfactor works out a water factor per saved location and weather model from the nightly
// forecast scores (MEDI-355, ADR-0181): how much more, or less, water the station paired with the
// location measured than the model forecast a day ahead. Mountain forecasts give too little water, so a
// later change can multiply a forecast by its factor. Nothing applies the factor yet.
//
// It holds the rules only. The scores come through the Scores port and the factors are kept through the
// Store port (service.go).
package waterfactor

import (
	"math"

	"medi/internal/forecastscore"
)

const (
	// LeadDays is the days-ahead value the factor is worked out from: the forecast made the day before.
	LeadDays = 1
	// MinWindowDays and MaxWindowDays bound the scores' period. Scores over a shorter or longer period
	// give no factor.
	MinWindowDays = 60
	MaxWindowDays = 90
	// MinDays is the fewest days with both a measured reading and a forecast value a factor needs. It is
	// the same as the scores' own minimum. A model that does not cover the point has no forecast days, so
	// it never gets a factor.
	MinDays = forecastscore.MinDays
	// ShrinkInches is the measured water, over the period, at which the raw factor counts for half: with
	// less water the factor is pulled further toward 1, with more it moves closer to the raw factor.
	ShrinkInches = 4.0
	// MinFactor and MaxFactor bound every stored factor.
	MinFactor = 0.8
	MaxFactor = 2.0
	// minForecastInches is the least forecast water a factor needs: below it the ratio is noise.
	minForecastInches = 0.01
)

// ModelFactor is one model's factor and the sums behind it.
type ModelFactor struct {
	Model string
	// Factor is measured water divided by forecast water, pulled toward 1 when little water was measured,
	// then limited to MinFactor to MaxFactor.
	Factor float64
	// Days, MeasuredInches and ForecastInches are from the model's LeadDays score.
	Days           int
	MeasuredInches float64
	ForecastInches float64
}

// FactorFor works out a model's factor from its score. ok is false when the score gives no factor: too
// few days, no forecast water, or a sum that is not a usable number.
func FactorFor(s forecastscore.ModelScore) (ModelFactor, bool) {
	m, f := s.MeasuredInches, s.ForecastInches
	if s.Days < MinDays || !usable(m) || !usable(f) || f < minForecastInches {
		return ModelFactor{}, false
	}
	return ModelFactor{
		Model:          s.Model,
		Factor:         Shrink(m/f, m),
		Days:           s.Days,
		MeasuredInches: m,
		ForecastInches: f,
	}, true
}

// Shrink pulls raw toward 1 by how much water was measured, then limits it to MinFactor to MaxFactor. The
// weight given to raw is measured / (measured + ShrinkInches): 0 with no water, a half at ShrinkInches.
func Shrink(raw, measuredInches float64) float64 {
	weight := measuredInches / (measuredInches + ShrinkInches)
	return Clamp(1 + weight*(raw-1))
}

// Clamp limits a factor to MinFactor to MaxFactor.
func Clamp(factor float64) float64 {
	return math.Max(MinFactor, math.Min(MaxFactor, factor))
}

func usable(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}
