package avalanchehistory

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"time"
)

const (
	// BackfillCalls is the most days one backfill run asks for, one call each.
	BackfillCalls = 10
	// BackfillPause is the wait between two of them.
	BackfillPause = time.Second
)

// backfillFrom is the first day of the season a backfill asks for.
var backfillFrom = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

// Past gives one country's forecasts for a day gone by.
type Past interface {
	// ForecastsOn returns the forecasts that were valid on day, with their problems, in one call. A day with
	// no forecast gives none and no error. An error that is ErrBlocked means no more calls may be made.
	ForecastsOn(ctx context.Context, day time.Time) ([]Record, error)
}

// Progress is how far a backfill has come: Canada's, or one US center's. It is finished when NextDay is after
// LastDay.
type Progress struct {
	// NextDay is the first day not saved yet, and LastDay the last one to ask for. Both are midnight UTC.
	NextDay, LastDay time.Time
	// UnreadSince is the day a forecast's problems first could not be read in the days being saved now, midnight
	// UTC. It is zero when none failed yet. Only the US backfill sets it.
	UnreadSince time.Time
}

// BackfillStore is Store plus each backfill's Progress, by name: "CA", or a US center's such as "US_CAIC".
type BackfillStore interface {
	Store
	// Progress returns a zero Progress for a backfill that has not begun.
	Progress(ctx context.Context, name string) (Progress, error)
	SaveProgress(ctx context.Context, name string, p Progress) error
}

// BackfillReport says what one backfill run did.
type BackfillReport struct {
	// Stored, AlreadyStored and NotStored count records, as in Report.
	Stored        int
	AlreadyStored int
	NotStored     int
	// Calls counts calls to the source.
	Calls int
	// Days counts the days this run finished; EmptyDays those of them with no forecast.
	Days      int
	EmptyDays int
	// NextDay and LastDay are the Progress after the run, YYYY-MM-DD, or empty when it could not be read.
	NextDay  string
	LastDay  string
	Finished bool
}

// Backfill saves one country's forecasts for the season's days before the nightly run began, a few days a
// run, oldest first. Like Service it only creates records.
type Backfill struct {
	country string
	past    Past
	store   BackfillStore
	service *Service
}

// NewBackfill returns the backfill of one country, such as "CA"; the US has USBackfill. A zero MaxCalls or
// Pause means BackfillCalls or BackfillPause.
func NewBackfill(country string, past Past, store BackfillStore, logger *slog.Logger, opts Options) *Backfill {
	opts.MaxCalls = cmp.Or(opts.MaxCalls, BackfillCalls)
	opts.Pause = cmp.Or(opts.Pause, BackfillPause)
	return &Backfill{country: country, past: past, store: store, service: NewService(nil, nil, store, logger, opts)}
}

// Run goes on from the first day not saved yet. The last day is fixed when the first day is saved: the day
// before that run, because the nightly run saves its own days. A day counts as saved only when each of its
// records is stored; the error says why the run stopped at a day, and the next run asks for that day again.
func (b *Backfill) Run(ctx context.Context) (BackfillReport, error) {
	r := &run{Service: b.service}
	var out BackfillReport
	p, err := b.store.Progress(ctx, b.country)
	if err != nil {
		return out, fmt.Errorf("read how far the backfill is: %w", err)
	}
	if p.NextDay.IsZero() {
		now := b.service.opts.Now().UTC()
		p = Progress{NextDay: backfillFrom, LastDay: time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)}
	}
	for !p.NextDay.After(p.LastDay) && r.report.Calls < r.opts.MaxCalls {
		var records int
		if records, err = b.saveDay(ctx, r, p.NextDay); err != nil {
			err = fmt.Errorf("%s: %w", p.NextDay.Format(time.DateOnly), err)
			break
		}
		next := Progress{NextDay: p.NextDay.AddDate(0, 0, 1), LastDay: p.LastDay}
		if err = b.store.SaveProgress(ctx, b.country, next); err != nil {
			err = fmt.Errorf("save how far the backfill is: %w", err)
			break
		}
		p = next
		out.Days++
		if records == 0 {
			out.EmptyDays++
		}
	}
	out.Stored, out.AlreadyStored, out.NotStored, out.Calls = r.report.Stored, r.report.AlreadyStored, r.report.NotStored, r.report.Calls
	out.NextDay, out.LastDay = p.NextDay.Format(time.DateOnly), p.LastDay.Format(time.DateOnly)
	out.Finished = p.NextDay.After(p.LastDay)
	return out, err
}

// saveDay stores one day's forecasts and returns how many the source gave. A forecast that can never be
// stored, because it names no zone or time, is logged and left out, so it doesn't hold up the days after it.
func (b *Backfill) saveDay(ctx context.Context, r *run, day time.Time) (int, error) {
	if err := r.call(ctx); err != nil {
		return 0, err
	}
	records, err := b.past.ForecastsOn(ctx, day)
	if err != nil {
		return 0, err
	}
	usable := r.usable(records)
	refused := r.report.NotStored
	r.create(ctx, r.missing(ctx, usable))
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if n := r.report.NotStored - refused; n > 0 {
		return 0, fmt.Errorf("%d records could not be stored", n)
	}
	return len(records), nil
}
