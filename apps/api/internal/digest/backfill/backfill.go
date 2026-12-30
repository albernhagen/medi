// Package backfill fills each saved point's water forecast history once, from past forecasts, so the
// water factors (MEDI-336) have about 60 days to learn from before Medi's own records reach that far
// (MEDI-356, ADR-0182).
//
// It is domain code: no Open-Meteo, Firestore or clock imports. Its ports are Runs (the past forecasts),
// Elevations (the point's elevation) and Store (the stored histories). The digest command runs it after
// the emails; no page or API route does.
package backfill

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"
)

// SpanDays is how many UTC days one backfill asks for, ending yesterday: 60 days plus one at each end, so
// 60 whole local days are covered in any North American time zone.
const SpanDays = 62

// ErrBudgetUsedUp is what Runs returns when the day's share of Open-Meteo calls is used up. The run stops
// there; the points left wait for a later day.
var ErrBudgetUsedUp = errors.New("backfill: the day's Open-Meteo share is used up")

// Location is one saved area's point.
type Location struct {
	Latitude, Longitude float64
}

// Hourly is a Runs answer: hourly precipitation in inches, by model and days ahead, one value per time.
// A nil value is an hour with no forecast.
type Hourly struct {
	// Times are the hours, in UTC.
	Times  []time.Time
	Values map[string]map[int][]*float64
}

// Runs fetches the past forecasts for a point, for UTC dates start to end (YYYY-MM-DD, both included).
type Runs interface {
	Fetch(ctx context.Context, latitude, longitude, elevationMeters float64, start, end string) (*Hourly, error)
}

// Elevations gives a point's elevation in meters, the one its forecast uses.
type Elevations interface {
	ElevationMeters(ctx context.Context, latitude, longitude float64) (float64, error)
}

// Store keeps one History per point key.
type Store interface {
	// Has reports whether key's history is stored.
	Has(ctx context.Context, key string) (bool, error)
	// Save stores h, replacing one with the same key.
	Save(ctx context.Context, h History) error
}

// History is one point's backfilled water forecasts.
type History struct {
	// Key is the rounded point, such as 3790_-10771 (Key).
	Key                 string
	Latitude, Longitude float64
	ElevationMeters     float64
	// Dates are the UTC dates, oldest first, From to To.
	Dates []string
	// WaterIn[model][daysAhead] has one entry per date: the day's forecast water in inches, or nil when any
	// hour of the day had no value. A missing day is never 0.
	WaterIn map[string]map[int][]*float64
	// FetchedAt is when the past forecasts were fetched.
	FetchedAt time.Time
}

// Key is a point's key: latitude and longitude × 100, rounded, as the forecast cache and the forecast
// records round them, so areas within about 1 km share one history.
func Key(latitude, longitude float64) string {
	return fmt.Sprintf("%d_%d", int(math.Round(latitude*100)), int(math.Round(longitude*100)))
}

// Report says what one run did.
type Report struct {
	// Points is how many distinct points the saved areas have.
	Points int
	// AlreadyDone have a stored history; they are never fetched again.
	AlreadyDone int
	// Filled were fetched and stored this run.
	Filled int
	// Failed could not be looked up, fetched or stored; the next run tries them again.
	Failed int
	// Left were not tried: the share ran out or the run's time was up. The next run tries them.
	Left int
	// BudgetUsedUp is true when the day's share stopped the run.
	BudgetUsedUp bool
}

// Service runs the backfill.
type Service struct {
	runs       Runs
	elevations Elevations
	store      Store
	logger     *slog.Logger
}

// NewService returns a Service over its ports.
func NewService(runs Runs, elevations Elevations, store Store, logger *slog.Logger) *Service {
	return &Service{runs: runs, elevations: elevations, store: store, logger: logger.With("component", "backfill")}
}

// Run backfills every point in locations that has no stored history, oldest key first, for the SpanDays
// UTC dates ending the day before now. It stops at the first ErrBudgetUsedUp or when ctx is done, and
// leaves the rest for a later run. A point that fails is logged and the run goes on.
func (s *Service) Run(ctx context.Context, now time.Time, locations []Location) Report {
	points := distinct(locations)
	report := Report{Points: len(points)}
	end := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	start := end.AddDate(0, 0, -(SpanDays - 1))
	for i, p := range points {
		if ctx.Err() != nil {
			report.Left = len(points) - i
			break
		}
		key := Key(p.Latitude, p.Longitude)
		done, err := s.store.Has(ctx, key)
		if err != nil {
			report.Failed++
			s.logger.Warn("could not read whether the point has a history; trying it next run", "point", key, "error", err)
			continue
		}
		if done {
			report.AlreadyDone++
			continue
		}
		elevation, err := s.elevations.ElevationMeters(ctx, p.Latitude, p.Longitude)
		if err != nil {
			report.Failed++
			s.logger.Warn("could not look up the point's elevation; trying it next run", "point", key, "error", err)
			continue
		}
		hourly, err := s.runs.Fetch(ctx, p.Latitude, p.Longitude, elevation, start.Format(time.DateOnly), end.Format(time.DateOnly))
		if errors.Is(err, ErrBudgetUsedUp) {
			report.BudgetUsedUp = true
			report.Left = len(points) - i
			s.logger.Info("the day's Open-Meteo share is used up; the rest wait for a later day", "left", report.Left)
			break
		}
		if err != nil {
			report.Failed++
			s.logger.Warn("could not fetch the point's past forecasts; trying it next run", "point", key, "error", err)
			continue
		}
		water := Daily(hourly, start, SpanDays)
		if len(water) == 0 {
			// Storing it would mark the point done with no history; leave it for a later run.
			report.Failed++
			s.logger.Warn("the point's past forecasts had no whole day for any model; trying it next run", "point", key)
			continue
		}
		h := History{Key: key, Latitude: p.Latitude, Longitude: p.Longitude, ElevationMeters: elevation,
			Dates: dates(start, SpanDays), WaterIn: water, FetchedAt: now}
		if err := s.store.Save(ctx, h); err != nil {
			report.Failed++
			s.logger.Warn("could not store the point's history; trying it next run", "point", key, "error", err)
			continue
		}
		report.Filled++
	}
	return report
}

// distinct keeps the first location for each key, sorted by key so every run tries points in the same
// order.
func distinct(locations []Location) []Location {
	seen := map[string]bool{}
	var out []Location
	for _, l := range locations {
		if math.IsNaN(l.Latitude) || math.IsNaN(l.Longitude) {
			continue
		}
		k := Key(l.Latitude, l.Longitude)
		if seen[k] {
			continue
		}
		seen[k] = true
		// The rounded point, the one the key names.
		out = append(out, Location{Latitude: math.Round(l.Latitude*100) / 100, Longitude: math.Round(l.Longitude*100) / 100})
	}
	sort.Slice(out, func(i, j int) bool {
		return Key(out[i].Latitude, out[i].Longitude) < Key(out[j].Latitude, out[j].Longitude)
	})
	return out
}

func dates(start time.Time, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = start.AddDate(0, 0, i).Format(time.DateOnly)
	}
	return out
}

// Daily sums each model's hourly water into n UTC dates from start. A date needs all 24 of its hours with
// a value; with any missing it is nil, because a total over part of a day is too low. A model and days
// ahead with no date at all is left out.
func Daily(h *Hourly, start time.Time, n int) map[string]map[int][]*float64 {
	out := map[string]map[int][]*float64{}
	if h == nil {
		return out
	}
	for model, byAhead := range h.Values {
		for ahead, values := range byAhead {
			if len(values) != len(h.Times) {
				continue
			}
			sums := make([]float64, n)
			hours := make([]int, n)
			missing := make([]bool, n)
			for i, t := range h.Times {
				d := int(t.UTC().Sub(start).Hours() / 24)
				if t.UTC().Before(start) || d >= n {
					continue
				}
				if values[i] == nil {
					missing[d] = true
					continue
				}
				sums[d] += *values[i]
				hours[d]++
			}
			days := make([]*float64, n)
			found := false
			for d := range days {
				if !missing[d] && hours[d] == 24 {
					v := math.Round(sums[d]*1000) / 1000
					days[d] = &v
					found = true
				}
			}
			if !found {
				continue
			}
			if out[model] == nil {
				out[model] = map[int][]*float64{}
			}
			out[model][ahead] = days
		}
	}
	return out
}
