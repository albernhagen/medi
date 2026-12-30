// Package forecastcheck keeps a daily record of what each weather model forecast for every saved area
// (MEDI-343, ADR-0167), so forecasts can later be scored against what was measured. Saved forecasts
// expire after a day; these records stay.
//
// It reads only the answers the forecast cache already saved, so it never calls Open-Meteo. Its ports
// are Areas (every user's saved points), Answers (the saved forecasts) and Store (the records).
package forecastcheck

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"medi/internal/areas"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

const (
	// MaxDaysAhead is the last day of a record; the issue date is day 0.
	MaxDaysAhead = 14
	// MaxAnswerAge is the oldest saved answer a run records. The job runs once a day, so an older one was
	// there for the run before. It is also when a saved answer expires; Firestore deletes it a while later.
	MaxAnswerAge = 24 * time.Hour
	// MaxAreas bounds the saved areas one run reads: 25 for each of 100 people.
	MaxAreas = 2500
)

// Areas gives every user's saved areas. unreadable counts the ones with no usable point.
type Areas interface {
	ListPoints(ctx context.Context, maxAreas int) (points []areas.Point, unreadable int, err error)
}

// Answers gives the newest forecast answer saved for a point since a time, or nil when there is none.
type Answers interface {
	LatestForecast(ctx context.Context, point openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error)
}

// Store keeps the records. Put replaces the record for the same point and issue date.
type Store interface {
	Put(ctx context.Context, record Record) error
}

// Record is what every model forecast for one rounded point on one issue date.
type Record struct {
	Point openmeteo.RoundedPoint
	// IssueDate is the local date Medi fetched the forecast, YYYY-MM-DD in TimeZone.
	IssueDate string
	TimeZone  string
	FetchedAt time.Time
	// ElevationMeters is the elevation the answer was for. It changes temperature and so snow, not water.
	ElevationMeters float64
	// Models is keyed by Medi's model ID (weather.AllModels). A model with no whole day is not in it.
	Models map[string]ModelDays
}

// ModelDays holds one model's daily totals in inches, keyed by days ahead (0 is the issue date). A day
// the model does not fully cover is absent, never 0.
type ModelDays struct {
	Water map[int]float64
	Snow  map[int]float64
}

// Report says what one run did.
type Report struct {
	// Points is how many distinct rounded points the saved areas have.
	Points int
	// Written is how many records were stored.
	Written int
	// NoAnswer is how many points had no saved forecast.
	NoAnswer int
	// Failed is how many points, or areas with no usable point, went wrong.
	Failed int
}

// Service runs the recording.
type Service struct {
	areas   Areas
	answers Answers
	store   Store
	logger  *slog.Logger
	now     func() time.Time
}

// NewService returns a Service over its ports.
func NewService(areas Areas, answers Answers, store Store, logger *slog.Logger, now func() time.Time) *Service {
	return &Service{areas: areas, answers: answers, store: store, logger: logger, now: now}
}

// Run stores one record per distinct rounded point among all saved areas. A point with no saved forecast
// is logged and skipped. A point that fails is logged and counted in Failed, and the run goes on. The
// error is non-nil only when the run could not go on: the areas could not be read, or ctx ended.
func (s *Service) Run(ctx context.Context) (Report, error) {
	saved, unreadable, err := s.areas.ListPoints(ctx, MaxAreas)
	if err != nil {
		return Report{}, fmt.Errorf("read the saved areas: %w", err)
	}
	points := distinct(saved)
	report := Report{Points: len(points), Failed: unreadable}
	if unreadable > 0 {
		s.logger.Error("saved areas with no usable point were left out", "areas", unreadable)
	}
	since := s.now().Add(-MaxAnswerAge)
	for _, p := range points {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		log := s.logger.With("latitude", p.Latitude(), "longitude", p.Longitude())
		written, err := s.record(ctx, p, since)
		switch {
		case err != nil:
			report.Failed++
			log.Error("no forecast record for the point", "error", err)
		case !written:
			report.NoAnswer++
			log.Warn("no saved forecast for the point; skipped")
		default:
			report.Written++
		}
	}
	return report, nil
}

// record stores p's record, or returns false when no forecast is saved for it.
func (s *Service) record(ctx context.Context, p openmeteo.RoundedPoint, since time.Time) (bool, error) {
	answer, err := s.answers.LatestForecast(ctx, p, since)
	if err != nil {
		return false, fmt.Errorf("read the saved forecast: %w", err)
	}
	if answer == nil {
		return false, nil
	}
	resp, err := openmeteo.DecodeForecast(*answer)
	if err != nil {
		return false, err
	}
	r, err := newRecord(p, resp)
	if err != nil {
		return false, err
	}
	if err := s.store.Put(ctx, r); err != nil {
		return false, fmt.Errorf("store the record: %w", err)
	}
	return true, nil
}

// newRecord sorts an answer's daily totals by days ahead of its issue date.
func newRecord(p openmeteo.RoundedPoint, resp *openmeteo.ForecastAPIResponse) (Record, error) {
	zone, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return Record{}, fmt.Errorf("the saved forecast's time zone: %w", err)
	}
	issued := resp.FetchedAt.In(zone).Format(time.DateOnly)
	r := Record{Point: p, IssueDate: issued, TimeZone: resp.Timezone, FetchedAt: resp.FetchedAt,
		ElevationMeters: resp.Elevation, Models: map[string]ModelDays{}}
	model := func(name string) ModelDays {
		if _, ok := r.Models[name]; !ok {
			r.Models[name] = ModelDays{Water: map[int]float64{}, Snow: map[int]float64{}}
		}
		return r.Models[name]
	}
	for _, day := range weather.DailyWaterAndSnow(resp) {
		ahead, err := daysBetween(issued, day.Date)
		if err != nil {
			return Record{}, err
		}
		if ahead < 0 || ahead > MaxDaysAhead {
			continue
		}
		for name, inches := range day.Water {
			model(name).Water[ahead] = inches
		}
		for name, inches := range day.Snow {
			model(name).Snow[ahead] = inches
		}
	}
	if len(r.Models) == 0 {
		// Storing it could replace a good record of the same date with an empty one.
		return Record{}, errors.New("the saved forecast has no whole day from any model")
	}
	return r, nil
}

// daysBetween counts calendar days between two dates. Both are read as UTC, so a day the clocks change
// still counts as one.
func daysBetween(from, to string) (int, error) {
	a, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return 0, err
	}
	b, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return 0, err
	}
	return int(b.Sub(a) / (24 * time.Hour)), nil
}

// distinct rounds the points as the forecast cache does and drops repeats, in a fixed order.
func distinct(points []areas.Point) []openmeteo.RoundedPoint {
	seen := map[openmeteo.RoundedPoint]bool{}
	var out []openmeteo.RoundedPoint
	for _, a := range points {
		p := openmeteo.RoundPoint(a.Latitude, a.Longitude)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LatE2 != out[j].LatE2 {
			return out[i].LatE2 < out[j].LatE2
		}
		return out[i].LonE2 < out[j].LonE2
	})
	return out
}
