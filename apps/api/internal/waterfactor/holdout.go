package waterfactor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"medi/internal/forecastscore"
)

// The holdout comparison (MEDI-359, ADR-0207) checks whether the factors help. It works the factors out
// again without the newest days, then compares each model's raw and adjusted water with what the station
// measured on those days. It only reads.

const (
	// HoldoutDays is how many days, ending yesterday (UTC), are kept out of the fit. The fit uses the
	// forecastscore.WindowDays days before them, as many as the nightly scores cover.
	HoldoutDays = 14
	// MaxLocations bounds the locations one comparison reads, the most one night's run can store.
	MaxLocations = MaxWrites
	// tieInches is the difference between two errors that counts as none: it is rounding, not skill.
	tieInches = 1e-9
)

// ErrTooManyLocations means more than MaxLocations have stored factors. Nothing more is read.
var ErrTooManyLocations = errors.New("more locations have stored water factors than one report reads")

// Location is a location with stored factors and the full id of the station paired with it.
type Location struct {
	Point   Point
	Station string
}

// Locations lists the locations that have stored factors.
type Locations interface {
	Locations(ctx context.Context) ([]Location, error)
}

// History gives the stored daily water the comparison works from. It must read only what is stored: no
// Open-Meteo or station call. A day with no value has no key; it is never 0.
type History interface {
	// MeasuredWater is the inches a station measured, by date.
	MeasuredWater(ctx context.Context, station string, dates []string) (map[string]float64, error)
	// ForecastWater is the inches each model forecast for a point LeadDays ahead, by model and then date.
	ForecastWater(ctx context.Context, p Point, dates []string) (map[string]map[string]float64, error)
}

// Outcome says how a location and model compared.
type Outcome string

const (
	// AdjustedBetter, RawBetter and Tied say which total was nearer the measured one.
	AdjustedBetter Outcome = "adjusted better"
	RawBetter      Outcome = "raw better"
	Tied           Outcome = "tied"
	// NoData means no held-out day has both a stored forecast and measured water.
	NoData Outcome = "no data"
	// NoFactor means the days left for the fit give no factor, so there is no adjusted total to compare.
	NoFactor Outcome = "no factor"
)

// Compared reports whether both totals exist.
func (o Outcome) Compared() bool { return o != NoData && o != NoFactor }

// Pair is one model compared at one location and its station. Outcome says which other fields hold:
// NoData has none of them, and NoFactor has no Factor, AdjustedInches or AdjustedError.
type Pair struct {
	Location
	Model   string
	Outcome Outcome
	// Factor is worked out from the fit days only.
	Factor float64
	// Days is how many held-out days have both values. The totals are over those days.
	Days                                      int
	MeasuredInches, RawInches, AdjustedInches float64
	// RawError and AdjustedError are the size of each total's difference from the measured one, in inches.
	RawError, AdjustedError float64
}

// Tally sums pairs up by location.
type Tally struct {
	// Compared, NoData and NoFactor count locations. AdjustedBetter, RawBetter and Tied split Compared.
	Compared, NoData, NoFactor      int
	AdjustedBetter, RawBetter, Tied int
	// MeanRawError and MeanAdjustedError are over the compared pairs, in inches; 0 when Compared is 0.
	MeanRawError, MeanAdjustedError float64
}

// ModelTally is one model's Tally.
type ModelTally struct {
	Model string
	Tally
}

// Comparison is the whole result.
type Comparison struct {
	// The first and last day of the fit and of the held-out days, YYYY-MM-DD.
	FitFrom, FitTo, HeldOutFrom, HeldOutTo string
	// Pairs has every location and model, by station, then model in the order asked for, then location.
	Pairs []Pair
	// Models is in the order asked for. All puts every model together: a location goes to the side with the
	// smaller error summed over its models.
	Models []ModelTally
	All    Tally
}

// CompareHeldOut fits every location's factors on the days before the held-out ones and compares raw and
// adjusted totals with the measured water on the held-out days, for each model named. Any failed read
// returns the error and no comparison.
func CompareHeldOut(ctx context.Context, locations Locations, history History, models []string, now time.Time) (Comparison, error) {
	found, err := locations.Locations(ctx)
	if err != nil {
		return Comparison{}, fmt.Errorf("failed to read the stored water factors: %w", err)
	}
	if len(found) > MaxLocations {
		return Comparison{}, fmt.Errorf("%w: %d, at most %d", ErrTooManyLocations, len(found), MaxLocations)
	}
	fit := forecastscore.Window(now.AddDate(0, 0, -HoldoutDays), time.UTC)
	all := forecastscore.Window(now, time.UTC)
	heldOut := all[len(all)-HoldoutDays:]
	dates := append(append([]string{}, fit...), heldOut...)

	measured := map[string]map[string]float64{}
	var pairs []Pair
	for _, l := range found {
		water, read := measured[l.Station]
		if !read {
			if water, err = history.MeasuredWater(ctx, l.Station, dates); err != nil {
				return Comparison{}, fmt.Errorf("failed to read the stored measured water of station %s: %w", l.Station, err)
			}
			measured[l.Station] = water
		}
		forecast, err := history.ForecastWater(ctx, l.Point, dates)
		if err != nil {
			return Comparison{}, fmt.Errorf("failed to read the stored forecasts for %.2f, %.2f: %w", l.Point.Latitude(), l.Point.Longitude(), err)
		}
		for _, m := range models {
			pairs = append(pairs, comparePair(l, m, fit, heldOut, water, forecast[m]))
		}
	}

	out := Comparison{FitFrom: fit[0], FitTo: fit[len(fit)-1], HeldOutFrom: heldOut[0], HeldOutTo: heldOut[len(heldOut)-1]}
	// pairs still holds one location after another, each with every model in order.
	order := make(map[string]int, len(models))
	for i, m := range models {
		order[m] = i
		var one [][]Pair
		for l := range found {
			at := l*len(models) + i
			one = append(one, pairs[at:at+1])
		}
		out.Models = append(out.Models, ModelTally{Model: m, Tally: tally(one)})
	}
	var whole [][]Pair
	for l := range found {
		whole = append(whole, pairs[l*len(models):(l+1)*len(models)])
	}
	out.All = tally(whole)
	sort.SliceStable(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		switch {
		case a.Station != b.Station:
			return a.Station < b.Station
		case a.Model != b.Model:
			return order[a.Model] < order[b.Model]
		case a.Point.LatE2 != b.Point.LatE2:
			return a.Point.LatE2 < b.Point.LatE2
		}
		return a.Point.LonE2 < b.Point.LonE2
	})
	out.Pairs = pairs
	return out, nil
}

func comparePair(l Location, model string, fit, heldOut []string, measured, forecast map[string]float64) Pair {
	p := Pair{Location: l, Model: model, Outcome: NoData}
	held := forecastscore.ScoreDays(heldOut, measured, forecast)
	if held.Days == 0 {
		return p
	}
	p.Days, p.MeasuredInches, p.RawInches = held.Days, held.MeasuredInches, held.ForecastInches
	p.RawError = math.Abs(p.RawInches - p.MeasuredInches)
	factor, ok := FactorFor(forecastscore.ModelScore{Model: model, DaysAhead: LeadDays,
		Score: forecastscore.ScoreDays(fit, measured, forecast)})
	if !ok {
		p.Outcome = NoFactor
		return p
	}
	p.Factor = factor.Factor
	p.AdjustedInches = p.RawInches * p.Factor
	p.AdjustedError = math.Abs(p.AdjustedInches - p.MeasuredInches)
	p.Outcome = winner(p.RawError, p.AdjustedError)
	return p
}

func winner(rawError, adjustedError float64) Outcome {
	switch {
	case math.Abs(rawError-adjustedError) <= tieInches:
		return Tied
	case adjustedError < rawError:
		return AdjustedBetter
	}
	return RawBetter
}

// tally counts locations, given each one's pairs.
func tally(locations [][]Pair) Tally {
	var t Tally
	var sumRaw, sumAdjusted float64
	comparedPairs := 0
	for _, pairs := range locations {
		var raw, adjusted float64
		compared, noFactor := 0, false
		for _, p := range pairs {
			if p.Outcome.Compared() {
				compared++
				raw += p.RawError
				adjusted += p.AdjustedError
			}
			noFactor = noFactor || p.Outcome == NoFactor
		}
		if compared == 0 {
			if noFactor {
				t.NoFactor++
			} else {
				t.NoData++
			}
			continue
		}
		t.Compared++
		comparedPairs += compared
		sumRaw += raw
		sumAdjusted += adjusted
		switch winner(raw, adjusted) {
		case AdjustedBetter:
			t.AdjustedBetter++
		case RawBetter:
			t.RawBetter++
		default:
			t.Tied++
		}
	}
	if comparedPairs > 0 {
		t.MeanRawError, t.MeanAdjustedError = sumRaw/float64(comparedPairs), sumAdjusted/float64(comparedPairs)
	}
	return t
}
