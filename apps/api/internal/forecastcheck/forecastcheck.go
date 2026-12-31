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
	// MaxAnswerAge is the oldest saved answer a run records. It is also when a saved answer expires;
	// Firestore deletes it a while later.
	MaxAnswerAge = 24 * time.Hour
	// MaxAreas bounds the saved areas one run reads: 25 for each of 100 people.
	MaxAreas = 2500
)

// Areas gives every user's saved areas. unreadable counts the ones with no usable point.
type Areas interface {
	ListPoints(ctx context.Context, maxAreas int) (points []areas.Point, unreadable int, err error)
}

// Answers gives the saved Open-Meteo answers.
type Answers interface {
	// LatestForecast returns the newest forecast answer saved for a point since a time, or nil when there is none.
	LatestForecast(ctx context.Context, point openmeteo.RoundedPoint, since time.Time) (*openmeteo.StoredAnswer, error)
	// Get returns the answer saved under a request key, or nil when there is none (openmeteo.Store).
	Get(ctx context.Context, key string) (*openmeteo.StoredAnswer, error)
}

// Store keeps the records, one per point and issue date.
type Store interface {
	// Put stores the record, replacing the one for the same point and issue date.
	Put(ctx context.Context, record Record) error
	// Create stores the record only when there is none for the same point and issue date. It returns
	// false when there is one, and leaves that one alone.
	Create(ctx context.Context, record Record) (bool, error)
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
	// Models is keyed by Medi's model ID (weather.AllModels). A model with neither a whole day of water or
	// snow nor any Today value is not in it.
	Models map[string]ModelDays

	zone *time.Location
}

// localDate is t's date in the record's time zone.
func (r Record) localDate(t time.Time) string { return t.In(r.zone).Format(time.DateOnly) }

// ModelDays holds one model's daily totals in inches, keyed by days ahead (0 is the issue date). A day
// the model does not fully cover is absent, never 0.
type ModelDays struct {
	Water map[int]float64
	Snow  map[int]float64
	// Today is the model's wind, temperature, rain and freezing level on the issue date (ADR-0247). Records
	// from before it have none.
	Today weather.DayWeather
}

// DayZero is what one model forecast for the issue date itself. A value the model did not have is nil.
type DayZero struct {
	WaterIn *float64
	SnowIn  *float64
	weather.DayWeather
}

// Report says what one run did.
type Report struct {
	// Points is how many distinct rounded points the saved areas have.
	Points int
	// Written is how many records were stored.
	Written int
	// Kept is how many points had no forecast from today and already had a record for the older one's date.
	Kept int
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
		result, err := s.record(ctx, p, since)
		switch {
		case err != nil:
			report.Failed++
			log.Error("no forecast record for the point", "error", err)
		case result == noAnswer:
			report.NoAnswer++
			log.Warn("no saved forecast for the point; skipped")
		case result == kept:
			report.Kept++
			log.Warn("no forecast from today for the point; its earlier record was kept")
		default:
			report.Written++
		}
	}
	return report, nil
}

// outcome is what record did for one point.
type outcome int

const (
	written outcome = iota
	kept
	noAnswer
)

// record stores p's record. A forecast fetched today replaces today's record, so a rerun is harmless. One
// fetched on an earlier date, such as by someone who opened the page last evening, is stored only when
// that date has no record: the one from that date's own run holds the morning's forecast.
func (s *Service) record(ctx context.Context, p openmeteo.RoundedPoint, since time.Time) (outcome, error) {
	answer, err := s.answers.LatestForecast(ctx, p, since)
	if err != nil {
		return 0, fmt.Errorf("read the saved forecast: %w", err)
	}
	if answer == nil {
		return noAnswer, nil
	}
	resp, err := openmeteo.DecodeForecast(*answer)
	if err != nil {
		return 0, err
	}
	resp.UpperAir, err = s.upperAir(ctx, p, resp, since)
	if err != nil {
		return 0, err
	}
	r, err := newRecord(p, resp)
	if err != nil {
		return 0, err
	}
	if r.IssueDate == r.localDate(s.now()) {
		if err := s.store.Put(ctx, r); err != nil {
			return 0, fmt.Errorf("store the record: %w", err)
		}
		return written, nil
	}
	created, err := s.store.Create(ctx, r)
	if err != nil {
		return 0, fmt.Errorf("store the record: %w", err)
	}
	if !created {
		return kept, nil
	}
	return written, nil
}

// upperAir is the upper air saved beside the forecast since the given time, so the record's snow is the depth
// the forecast page showed (ADR-0278); nil when there is none, as on the page when that request failed.
func (s *Service) upperAir(ctx context.Context, p openmeteo.RoundedPoint, forecast *openmeteo.ForecastAPIResponse, since time.Time) (*openmeteo.UpperAirAPIResponse, error) {
	answer, err := s.answers.Get(ctx, p.UpperAirKey(forecast))
	if err != nil {
		return nil, fmt.Errorf("read the saved upper air: %w", err)
	}
	if answer == nil || !answer.FetchedAt.After(since) {
		return nil, nil
	}
	return openmeteo.DecodeUpperAir(*answer)
}

// newRecord sorts an answer's daily totals by days ahead of its issue date, and adds that date's weather.
func newRecord(p openmeteo.RoundedPoint, resp *openmeteo.ForecastAPIResponse) (Record, error) {
	zone, err := time.LoadLocation(resp.Timezone)
	if err != nil {
		return Record{}, fmt.Errorf("the saved forecast's time zone: %w", err)
	}
	r := Record{Point: p, TimeZone: resp.Timezone, FetchedAt: resp.FetchedAt,
		ElevationMeters: resp.Elevation, Models: map[string]ModelDays{}, zone: zone}
	r.IssueDate = r.localDate(resp.FetchedAt)
	model := func(name string) ModelDays {
		if _, ok := r.Models[name]; !ok {
			r.Models[name] = ModelDays{Water: map[int]float64{}, Snow: map[int]float64{}}
		}
		return r.Models[name]
	}
	for _, day := range weather.DailyWaterAndSnow(resp) {
		ahead, err := daysBetween(r.IssueDate, day.Date)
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
		return Record{}, errors.New("the saved forecast has no whole day of water or snow from any model")
	}
	// After the check, so that weather alone never makes a record: scoring needs water.
	for name, today := range weather.WeatherOn(resp, r.IssueDate) {
		days := model(name)
		days.Today = today
		r.Models[name] = days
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
