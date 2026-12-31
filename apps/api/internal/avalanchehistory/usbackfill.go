package avalanchehistory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

const (
	// USBackfillCalls is the most calls one US backfill run makes.
	USBackfillCalls = 40
	// USBackfillPause is the wait between two of them.
	USBackfillPause = 500 * time.Millisecond
	// weekDays is how many valid days one list settles. The list covers listDays days, as the nightly run's
	// does, from the day before the first of them: a center can issue a day's forecast the evening before.
	weekDays = listDays - 1
	// problemsWait is how long a forecast whose problems can't be read holds up the center's later weeks, counted
	// from the first such failure in its week. After that it is stored without them.
	problemsWait = 14 * 24 * time.Hour
)

// Point is a saved area's point.
type Point struct{ Latitude, Longitude float64 }

// USBackfillStore is BackfillStore plus the records of a zone. A US center's Progress is named US_ and the
// center's ID, such as US_CAIC.
type USBackfillStore interface {
	BackfillStore
	// ZoneDays returns every record of a zone with a valid day from one day to another, both included.
	ZoneDays(ctx context.Context, country, centerID, zoneID, from, to string) ([]Record, error)
}

// USBackfillReport says what one US backfill run did.
type USBackfillReport struct {
	// Centers counts the centers the run was given, and Finished those with no week left.
	Centers  int
	Finished int
	// CentersFailed counts the centers that stopped at a week that failed; the next run asks for it again.
	CentersFailed int
	// Weeks counts the weeks this run finished.
	Weeks int
	// Stored, AlreadyStored and NotStored count records, as in Report. WithoutProblems counts those of Stored
	// whose problems were not read.
	Stored          int
	AlreadyStored   int
	NotStored       int
	WithoutProblems int
	// ProductsFailed counts forecasts whose problems could not be read.
	ProductsFailed int
	Calls          int
	CapReached     bool
}

// USBackfill saves the US forecasts for the season's days before the nightly run began, center by center and
// week by week. avalanche.org lists forecasts without their problems, and each forecast's problems cost a call,
// so it reads them only for the forecasts that cover a zone with a saved area (MEDI-679, ADR-0320).
type USBackfill struct {
	store   USBackfillStore
	service *Service
}

// NewUSBackfill returns the US backfill. A zero MaxCalls or Pause means USBackfillCalls or USBackfillPause.
func NewUSBackfill(us US, store USBackfillStore, logger *slog.Logger, opts Options) *USBackfill {
	opts.MaxCalls = cmp.Or(opts.MaxCalls, USBackfillCalls)
	opts.Pause = cmp.Or(opts.Pause, USBackfillPause)
	return &USBackfill{store: store, service: NewService(nil, us, store, logger, opts)}
}

// usBackfillRun is one run's state.
type usBackfillRun struct {
	*run
	store USBackfillStore
	out   USBackfillReport
}

// Run goes on from each center's first week not saved yet, for the centers in seen. It asks for the saved
// areas only when a center has a week left, and stores nothing when they can't be read: a record is never
// changed, so its problems could not be added later. A center that fails doesn't hold up the others. The error
// is non-nil when the run ended early: the source refused a call, the areas could not be read or ctx ended.
func (b *USBackfill) Run(ctx context.Context, seen []SeenCenter, areas func(context.Context) ([]Point, error)) (USBackfillReport, error) {
	r := &usBackfillRun{run: &run{Service: b.service}, store: b.store, out: USBackfillReport{Centers: len(seen)}}
	err := r.centers(ctx, seen, areas)
	r.out.Stored, r.out.AlreadyStored, r.out.NotStored = r.report.Stored, r.report.AlreadyStored, r.report.NotStored
	r.out.Calls, r.out.CapReached = r.report.Calls, r.report.CapReached
	return r.out, err
}

func (r *usBackfillRun) centers(ctx context.Context, seen []SeenCenter, areas func(context.Context) ([]Point, error)) error {
	var points []Point
	pointsRead := false
	for _, center := range seen {
		progress, err := r.progress(ctx, center.ID)
		if err == nil && progress.NextDay.After(progress.LastDay) {
			r.out.Finished++
			continue
		}
		if err == nil && !pointsRead {
			if points, err = areas(ctx); err != nil {
				return fmt.Errorf("read the saved areas: %w", err)
			}
			pointsRead = true
		}
		if err == nil {
			err = r.weeks(ctx, center, center.zonesAt(points), progress)
		}
		switch {
		case err == nil:
			r.out.Finished++
		case errors.Is(err, errCap):
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrBlocked):
			return fmt.Errorf("center %s: %w", center.ID, err)
		default:
			r.out.CentersFailed++
			r.logger.Error("avalanche backfill: a US center stopped early; the next run starts at the same week", "center", center.ID, "error", err)
		}
	}
	return nil
}

func progressName(centerID string) string { return "US_" + centerID }

// progress returns how far a center is. The first time it fixes the last day, the day before, because the
// nightly run saves its own days.
func (r *usBackfillRun) progress(ctx context.Context, centerID string) (Progress, error) {
	p, err := r.store.Progress(ctx, progressName(centerID))
	if err != nil {
		return p, fmt.Errorf("read how far the backfill is: %w", err)
	}
	if p.NextDay.IsZero() {
		p = Progress{NextDay: backfillFrom, LastDay: r.today().AddDate(0, 0, -1)}
		err = r.saveProgress(ctx, centerID, p)
	}
	return p, err
}

func (r *usBackfillRun) saveProgress(ctx context.Context, centerID string, p Progress) error {
	if err := r.store.SaveProgress(ctx, progressName(centerID), p); err != nil {
		return fmt.Errorf("save how far the backfill is: %w", err)
	}
	return nil
}

func (r *usBackfillRun) today() time.Time {
	now := r.opts.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// weeks saves a center's weeks until none is left or one fails.
func (r *usBackfillRun) weeks(ctx context.Context, center SeenCenter, withAreas map[string]bool, p Progress) error {
	for !p.NextDay.After(p.LastDay) {
		if err := r.saveWeek(ctx, center, withAreas, &p); err != nil {
			return fmt.Errorf("the week from %s: %w", p.NextDay.Format(time.DateOnly), err)
		}
		p.NextDay, p.UnreadSince = p.NextDay.AddDate(0, 0, weekDays), time.Time{}
		if err := r.saveProgress(ctx, center.ID, p); err != nil {
			return err
		}
		r.out.Weeks++
	}
	return nil
}

// saveWeek stores a center's forecasts for the weekDays days from p.NextDay. A run that stops inside a week
// keeps what it stored, and the next one reads the problems of the other forecasts only. The first forecast
// whose problems can't be read sets p.UnreadSince, saved at once because the run can end anywhere after it.
func (r *usBackfillRun) saveWeek(ctx context.Context, center SeenCenter, withAreas map[string]bool, p *Progress) error {
	if err := r.call(ctx); err != nil {
		return err
	}
	// Near today the list reaches further back instead of past today.
	listTo := p.NextDay.AddDate(0, 0, weekDays)
	if today := r.today(); listTo.After(today) {
		listTo = today
	}
	listed, err := r.us.Forecasts(ctx, center.Center, listTo.AddDate(0, 0, -listDays).Format(time.DateOnly), listTo.Format(time.DateOnly))
	if err != nil {
		return err
	}
	lastDay := p.NextDay.AddDate(0, 0, weekDays-1)
	if lastDay.After(p.LastDay) {
		lastDay = p.LastDay
	}
	first, last := p.NextDay.Format(time.DateOnly), lastDay.Format(time.DateOnly)
	records := r.usable(slices.DeleteFunc(newestPerDay(listed), func(record Record) bool {
		return record.ValidDay < first || record.ValidDay > last
	}))
	// Worked out before the stored zones are left out: when an earlier run stored only some of a forecast's zones,
	// the others still get its problems.
	covered := map[string]bool{}
	for _, record := range records {
		if withAreas[record.ZoneID] {
			covered[record.ProductID] = true
		}
	}
	if records, err = r.withoutRecord(ctx, records, first, last); err != nil {
		return err
	}
	refusedBefore, unread := r.report.NotStored, 0
	for _, product := range byProduct(records) {
		skipped := !covered[product[0].ProductID]
		if !skipped {
			if err := r.call(ctx); err != nil {
				return err
			}
			problems, err := r.us.Problems(ctx, product[0].ProductID)
			if err != nil {
				if errors.Is(err, ErrBlocked) || ctx.Err() != nil {
					return err
				}
				r.out.ProductsFailed++
				if p.UnreadSince.IsZero() {
					p.UnreadSince = r.today()
					if err := r.saveProgress(ctx, center.ID, *p); err != nil {
						return err
					}
				}
				skipped = !r.today().Before(p.UnreadSince.Add(problemsWait))
				r.logger.Error("avalanche backfill: could not read a forecast's problems", "center", center.ID,
					"product", product[0].ProductID, "stored_without_them", skipped, "error", err)
				if !skipped {
					unread++
					continue
				}
			}
			for i := range product {
				product[i].Problems = problems
			}
		}
		for i := range product {
			product[i].ProblemsSkipped = skipped
		}
		before := r.report.Stored
		r.create(ctx, product)
		if skipped {
			r.out.WithoutProblems += r.report.Stored - before
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if refused := r.report.NotStored - refusedBefore; refused > 0 || unread > 0 {
		return fmt.Errorf("%d records could not be stored, and the problems of %d forecasts not read", refused, unread)
	}
	return nil
}

// withoutRecord returns the records whose zone has none for the valid day, and counts the others as stored. A
// record of the nightly run may be an earlier issue than the one listed now; the day keeps it, with its problems.
func (r *usBackfillRun) withoutRecord(ctx context.Context, records []Record, from, to string) ([]Record, error) {
	type zoneDay struct{ zone, day string }
	stored := map[zoneDay]bool{}
	asked := map[string]bool{}
	for _, record := range records {
		if asked[record.ZoneID] {
			continue
		}
		asked[record.ZoneID] = true
		days, err := r.store.ZoneDays(ctx, "US", record.CenterID, record.ZoneID, from, to)
		if err != nil {
			return nil, fmt.Errorf("read what is stored: %w", err)
		}
		for _, day := range days {
			stored[zoneDay{day.ZoneID, day.ValidDay}] = true
		}
	}
	all := len(records)
	records = slices.DeleteFunc(records, func(record Record) bool { return stored[zoneDay{record.ZoneID, record.ValidDay}] })
	r.report.AlreadyStored += all - len(records)
	return records, nil
}

// SeenCenter is a US center as the nightly run read it: its zones and its forecasts of the last days.
type SeenCenter struct {
	Center
	Records []Record
}

// zonesAt returns the IDs of the zones that hold one of the points. The map layer merges Colorado's small areas
// under the ID of one of them, so every zone on that ID's newest forecast counts too: the point is in one of them.
func (c SeenCenter) zonesAt(points []Point) map[string]bool {
	out := map[string]bool{}
	for _, zone := range c.Zones {
		if slices.ContainsFunc(points, func(p Point) bool { return holds(zone.Outline, p.Latitude, p.Longitude) }) {
			out[zone.ID] = true
		}
	}
	newest := map[string]Record{}
	for _, record := range c.Records {
		if out[record.ZoneID] && !record.IssuedAt.Before(newest[record.ZoneID].IssuedAt) {
			newest[record.ZoneID] = record
		}
	}
	shared := map[string]bool{}
	for _, record := range newest {
		shared[record.ProductID] = true
	}
	for _, record := range c.Records {
		if shared[record.ProductID] {
			out[record.ZoneID] = true
		}
	}
	return out
}
