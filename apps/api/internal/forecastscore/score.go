// Package forecastscore scores each weather model's water forecast for an area against the water measured
// at the nearest SNOTEL station, over a trailing window of days (MEDI-345, ADR-0160). It holds the rules
// only: the station, the measured water and the past forecasts come through the ports in service.go.
package forecastscore

import "math"

const (
	// WindowDays is how many days are scored, ending on the station's yesterday.
	WindowDays = 60
	// MinDays is the fewest counted days a score needs.
	MinDays = 20
	// MinMeasuredInches is the least measured water, summed over the counted days, a score needs.
	MinMeasuredInches = 1.0
)

// Score is one model's score for one days-ahead value.
type Score struct {
	// Days is how many days had both a measured reading and a forecast value.
	Days int
	// MeasuredInches and ForecastInches are the water summed over the counted days.
	MeasuredInches float64
	ForecastInches float64
	// Ratio is forecast water divided by measured water. Nil when the score is withheld.
	Ratio *float64
	// Correlation is the Pearson correlation of the daily forecast and measured water. Nil when the score
	// is withheld, or when either series does not vary across the counted days.
	Correlation *float64
}

// Withheld reports whether the score has too few days or too little measured water to be shown.
func (s Score) Withheld() bool {
	return s.Days < MinDays || s.MeasuredInches < MinMeasuredInches
}

// ScoreDays scores forecast against measured over dates. A date missing from either map, or with a value
// that is negative, NaN or infinite, is left out of the count: never treated as 0.
func ScoreDays(dates []string, measured, forecast map[string]float64) Score {
	var xs, ys []float64
	for _, d := range dates {
		m, okM := measured[d]
		f, okF := forecast[d]
		if !okM || !okF || !usable(m) || !usable(f) {
			continue
		}
		ys = append(ys, m)
		xs = append(xs, f)
	}
	s := Score{Days: len(xs), MeasuredInches: sum(ys), ForecastInches: sum(xs)}
	if s.Withheld() {
		return s
	}
	ratio := s.ForecastInches / s.MeasuredInches
	s.Ratio = &ratio
	s.Correlation = correlation(xs, ys)
	return s
}

func usable(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func sum(vs []float64) float64 {
	total := 0.0
	for _, v := range vs {
		total += v
	}
	return total
}

// correlation is the Pearson correlation of xs and ys, the same length. It is nil when there are fewer
// than 2 values or either series has no variance, so it never divides by zero.
func correlation(xs, ys []float64) *float64 {
	n := float64(len(xs))
	if len(xs) < 2 {
		return nil
	}
	meanX, meanY := sum(xs)/n, sum(ys)/n
	var cov, varX, varY float64
	for i := range xs {
		dx, dy := xs[i]-meanX, ys[i]-meanY
		cov += dx * dy
		varX += dx * dx
		varY += dy * dy
	}
	// A spread this small is rounding error, not variation.
	const tiny = 1e-12
	if varX < tiny || varY < tiny {
		return nil
	}
	r := cov / math.Sqrt(varX*varY)
	r = math.Max(-1, math.Min(1, r))
	return &r
}
