package benchmark

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// MaxDaysAhead is the last day of a record; the issue date is day 0.
const MaxDaysAhead = 14

// ErrDailyLimit means the day's Open-Meteo calls are used up. Run makes no further fetch after it.
var ErrDailyLimit = errors.New("the day's open-meteo calls are used up")

// Forecasts fetches a site's forecasts.
type Forecasts interface {
	// Fetch makes at most one forecast call, one call for the air above the point and one ensemble call. When
	// one of the last two failed, or its answer lacks something, it returns the error with what did arrive. An
	// error for the daily cap wraps ErrDailyLimit.
	Fetch(site Site) (Fetched, error)
}

// Store keeps the records for good, one per site and issue date.
type Store interface {
	// State says whether the site has a record for the issue date (YYYY-MM-DD).
	State(ctx context.Context, siteID, issueDate string) (State, error)
	// Put stores the record, replacing the one for the same site and issue date.
	Put(ctx context.Context, record Record) error
}

// State is what the store holds for one site and issue date.
type State int

// A forecast-only record has no ensemble, and a partial one lacks some of them or the
// air above the point its snow ratios use.
const (
	StateNone State = iota
	StateForecastOnly
	StatePartial
	StateComplete
)

// Fetched is one site's forecasts. Days are keyed by date, YYYY-MM-DD in the site's time zone; a value a
// model or an ensemble does not have for a whole day is absent, never 0.
type Fetched struct {
	// FetchedAt is when the forecast came from Open-Meteo, and EnsembleFetchedAt when the ensemble did.
	FetchedAt         time.Time
	EnsembleFetchedAt time.Time
	// ElevationMeters is the elevation the answer was for.
	ElevationMeters float64
	// Models is keyed by Medi's model ID. Ensembles, by its ensemble ID, holds the ones that arrived.
	Models    map[string]map[string]ModelDay
	Ensembles map[string]map[string]EnsembleDay
	// Percentiles are what every percentile list below holds, in order.
	Percentiles []float64
}

// ModelDay is one model's day. SnowRatio is inches of snow per inch of the water that fell as snow.
type ModelDay struct {
	WaterIn, SnowIn, SnowRatio *float64
}

// EnsembleDay is one ensemble's day across its members.
type EnsembleDay struct {
	// WaterIn and SnowIn hold one value per Fetched.Percentiles entry, or none.
	WaterIn, SnowIn []float64
	// SnowChance and GustChance are the share of members, 0 to 1, that reach each threshold: inches of snow in
	// the day, and the day's highest gust in mph.
	SnowChance, GustChance map[float64]float64
}

// Record is what every model and ensemble forecast for one site on one issue date, by days ahead.
type Record struct {
	Site Site
	// IssueDate is the date the forecast was fetched, in the site's time zone. It is day 0.
	IssueDate         string
	FetchedAt         time.Time
	EnsembleFetchedAt time.Time
	ElevationMeters   float64
	// Complete is false when any ensemble or the air above the point is missing; a later run that day tries again.
	Complete    bool
	Percentiles []float64
	Models      map[string]map[int]ModelDay
	Ensembles   map[string]map[int]EnsembleDay
}

// Report counts what one run did with the sites.
type Report struct {
	Sites int
	// Written is how many complete records were stored, and Partial how many incomplete ones: some
	// or all ensembles or the air above the point are missing.
	Written, Partial int
	// Kept is how many sites already had today's complete record.
	Kept int
	// Failed is how many sites have no new record.
	Failed int
}

// Recorder stores each site's forecasts once a day.
type Recorder struct {
	forecasts Forecasts
	store     Store
	logger    *slog.Logger
	now       func() time.Time
}

// NewRecorder returns a Recorder over its ports.
func NewRecorder(forecasts Forecasts, store Store, logger *slog.Logger, now func() time.Time) *Recorder {
	return &Recorder{forecasts: forecasts, store: store, logger: logger, now: now}
}

// Run stores one record per site for today, the site's local date. A site that already has today's complete
// record is left alone, with no fetch. One whose record is incomplete is fetched again. A site that
// fails is logged and the run goes on, but after ErrDailyLimit nothing more is fetched. The error is non-nil
// only when ctx ended.
func (r *Recorder) Run(ctx context.Context, sites []Site) (Report, error) {
	report := Report{Sites: len(sites)}
	capped := false
	for _, site := range sites {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		log := r.logger.With("site", site.ID)
		zone, err := time.LoadLocation(site.TimeZone)
		if err != nil {
			report.Failed++
			log.Error("benchmark site has no usable time zone", "error", err)
			continue
		}
		today := r.now().In(zone).Format(time.DateOnly)
		state, err := r.store.State(ctx, site.ID, today)
		if err != nil {
			// Without knowing what is stored, a fetch could be a wasted call.
			report.Failed++
			log.Error("the site's record could not be read; nothing fetched", "error", err)
			continue
		}
		if state == StateComplete {
			report.Kept++
			continue
		}
		if capped {
			report.Failed++
			log.Warn("the daily open-meteo cap is used up; nothing fetched")
			continue
		}
		fetched, fetchErr := r.forecasts.Fetch(site)
		capped = errors.Is(fetchErr, ErrDailyLimit)
		if fetchErr != nil {
			log.Error("the site's forecasts are not all there", "error", fetchErr)
		}
		if len(fetched.Models) == 0 {
			report.Failed++
			continue
		}
		record, err := newRecord(site, zone, today, fetched, fetchErr == nil)
		switch {
		case err != nil:
		case !record.Complete && (state == StatePartial || state == StateForecastOnly && len(record.Ensembles) == 0):
			err = errors.New("part of the forecasts is still missing, so the stored record was kept")
		default:
			err = r.store.Put(ctx, record)
		}
		switch {
		case err != nil:
			report.Failed++
			log.Error("no new record for the site", "error", err)
		case record.Complete:
			report.Written++
		default:
			report.Partial++
		}
	}
	return report, nil
}

// newRecord sorts the fetched days by days ahead of today. A forecast from another date is refused: its days
// ahead would be wrong for today's record. An ensemble from another date counts as missing. whole says the fetch
// got everything it asked for.
func newRecord(site Site, zone *time.Location, today string, f Fetched, whole bool) (Record, error) {
	if issued := f.FetchedAt.In(zone).Format(time.DateOnly); issued != today {
		return Record{}, fmt.Errorf("the forecast is from %s, not %s", issued, today)
	}
	r := Record{Site: site, IssueDate: today, FetchedAt: f.FetchedAt, ElevationMeters: f.ElevationMeters, Percentiles: f.Percentiles}
	var err error
	if r.Models, err = byDaysAhead(today, f.Models); err != nil {
		return Record{}, err
	}
	if len(r.Models) == 0 {
		return Record{}, errors.New("the forecast has no whole day from any model")
	}
	if f.EnsembleFetchedAt.In(zone).Format(time.DateOnly) != today {
		return r, nil
	}
	if r.Ensembles, err = byDaysAhead(today, f.Ensembles); err != nil {
		return Record{}, err
	}
	if len(r.Ensembles) > 0 {
		r.EnsembleFetchedAt, r.Complete = f.EnsembleFetchedAt, whole
	}
	return r, nil
}

// byDaysAhead turns each model's dates into days ahead of today and drops days outside 0 to MaxDaysAhead.
// Both dates are read as UTC, so a day the clocks change still counts as one.
func byDaysAhead[T any](today string, models map[string]map[string]T) (map[string]map[int]T, error) {
	from, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return nil, err
	}
	out := map[string]map[int]T{}
	for model, days := range models {
		for date, day := range days {
			to, err := time.Parse(time.DateOnly, date)
			if err != nil {
				return nil, err
			}
			ahead := int(to.Sub(from) / (24 * time.Hour))
			if ahead < 0 || ahead > MaxDaysAhead {
				continue
			}
			if out[model] == nil {
				out[model] = map[int]T{}
			}
			out[model][ahead] = day
		}
	}
	return out, nil
}
