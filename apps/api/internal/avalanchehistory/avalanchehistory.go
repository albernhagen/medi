// Package avalanchehistory keeps every zone's avalanche forecast as it was issued (MEDI-674, ADR-0246),
// because Medi's pages hold only the newest ones. Backfill adds the season's days from before the first
// nightly run (MEDI-680, ADR-0286), and USBackfill does the same for the US (MEDI-679, ADR-0320).
//
// A run asks Avalanche Canada once for every Canadian forecast, then avalanche.org for each US center's
// latest forecasts and each new forecast's avalanche problems. It creates records and never changes one: a
// later issue for the same zone and day is a record of its own. Its ports are Canada, US and Store.
package avalanchehistory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"
)

const (
	// MaxCalls is the most calls one run makes, both sources together.
	MaxCalls = 150
	// Pause is the wait between two calls.
	Pause = 300 * time.Millisecond
	// listDays is how many days back a center's list reaches. avalanche.org answered a one-day range with
	// nothing on 2026-12-30.
	listDays = 7
)

// ErrBlocked is a source's answer that asks Medi to stop calling (403 or 429). The run makes no more
// calls to that source.
var ErrBlocked = errors.New("the source refused the call")

// errCap means the run has made MaxCalls calls.
var errCap = errors.New("the run's call cap is reached")

// Record is one zone's forecast for one day, as issued.
type Record struct {
	// Country is "US" or "CA".
	Country    string
	CenterID   string
	CenterName string
	// ZoneID is the ID the forecast names. Colorado's are its fixed small areas, which the map layer
	// merges. Avalanche Canada regroups its zones from day to day, so its IDs and names change too.
	ZoneID   string
	ZoneName string
	// ProductID is the source's ID for the forecast. Several zones can share one.
	ProductID string
	// ValidDay is the first day the forecast is for, YYYY-MM-DD in TimeZone.
	ValidDay  string
	TimeZone  string
	IssuedAt  time.Time
	ValidFrom time.Time
	// ValidUntil is when the forecast expires.
	ValidUntil time.Time
	// SourceURL is the center's page for the forecast.
	SourceURL string
	// Danger is one entry for each day the center rated.
	Danger []DangerDay
	// Problems are the problems the forecast lists. When ProblemsSkipped is true Medi never read them, so none
	// here means not known. Only the US backfill sets it.
	Problems        []Problem
	ProblemsSkipped bool
	// BottomLine is the center's short text, sanitised HTML.
	BottomLine string
}

// DangerDay is one day's danger.
type DangerDay struct {
	// Date is YYYY-MM-DD in the record's time zone, or empty when the source doesn't say which day.
	Date string
	// Overall is the center's own overall level when it gave one for the day, else the highest band's. 0
	// means no rating.
	Overall int
	Upper   Band
	Middle  Band
	Lower   Band
}

// Band is one elevation band's danger.
type Band struct {
	// Level is 1 (low) to 5 (extreme), or 0 for no rating.
	Level int
	// Given is the source's own value, such as "2", "-1", "considerable" or "earlyseason".
	Given string
}

// Problem is one avalanche problem.
type Problem struct {
	// Type is the source's own code, such as "4" or "stormslab"; Name is its words.
	Type string
	Name string
	Rank int
	// Likelihood is the source's own value, such as "possible" or "veryLikely_likely".
	Likelihood string
	// Sizes are the smallest and largest size as given, such as "1.0" and "2.5".
	Sizes []string
	// Locations are aspect and elevation pairs, such as "north upper".
	Locations []string
}

// idPart is what a center or zone ID may hold, so that a record's ID is always a safe document ID.
var idPart = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

// ID names the record: country, center, zone, valid day and issue time, such as
// US_CAIC_2720_2026-12-07_20261206T233000Z. One zone's records sort by day, then by issue.
func (r Record) ID() string {
	return fmt.Sprintf("%s_%s_%s_%s_%s", r.Country, r.CenterID, r.ZoneID, r.ValidDay, r.IssuedAt.UTC().Format("20060102T150405Z"))
}

// usable reports whether the record has everything its ID needs.
func (r Record) usable() bool {
	return idPart.MatchString(r.CenterID) && idPart.MatchString(r.ZoneID) && r.ValidDay != "" && !r.IssuedAt.IsZero()
}

// Center is one US avalanche center.
type Center struct {
	ID    string
	Name  string
	Zones []Zone
}

// Zone is one of a center's zones in avalanche.org's map layer.
type Zone struct {
	ID       string
	TimeZone string
	URL      string
	// Outline is the zone's polygons. avalanche.org's zone lookup treats every ring as an outline of its own,
	// so each is a polygon with one ring here.
	Outline Outline
}

// Canada gives every Canadian zone's current forecast and outline. Each method makes one call.
type Canada interface {
	Forecasts(ctx context.Context) ([]Record, error)
	// Outlines returns the zones' outlines by zone ID.
	Outlines(ctx context.Context) (map[string]Outline, error)
}

// US gives the US centers' forecasts. Each method makes one call. An error that is ErrBlocked means no
// more calls may be made.
type US interface {
	// Centers returns every center in avalanche.org's map layer.
	Centers(ctx context.Context) ([]Center, error)
	// Forecasts returns the forecasts a center issued from one date to another (YYYY-MM-DD, UTC), one
	// record for each zone a forecast covers. The records have no Problems.
	Forecasts(ctx context.Context, center Center, from, to string) ([]Record, error)
	// Problems returns one forecast's avalanche problems.
	Problems(ctx context.Context, productID string) ([]Problem, error)
}

// Store keeps the records.
type Store interface {
	// Stored returns which of the record IDs exist.
	Stored(ctx context.Context, ids []string) (map[string]bool, error)
	// Create stores the record, or returns false and changes nothing when its ID exists.
	Create(ctx context.Context, record Record) (bool, error)
	// StoredTiles returns which of the map tile IDs exist.
	StoredTiles(ctx context.Context, ids []string) (map[string]bool, error)
	// CreateTiles stores the tiles, none of which may exist.
	CreateTiles(ctx context.Context, tiles []MapTile) error
}

// Report says what one run did.
type Report struct {
	// Stored and AlreadyStored count records.
	Stored        int
	AlreadyStored int
	// NotStored counts records that Firestore refused or that had no usable ID.
	NotStored int
	// CentersFailed counts US centers whose forecasts could not be listed.
	CentersFailed int
	// ProductsFailed counts US forecasts whose problems could not be read. Their records are not stored; a
	// later run tries again.
	ProductsFailed int
	// SourcesFailed counts the sources, of 2, that could not be read at all.
	SourcesFailed int
	// TilesStored counts the day's zone map tiles this run stored.
	TilesStored int
	// MapsFailed counts the zone maps, of 2, that could not be read or stored. A later run tries again.
	MapsFailed int
	// Calls counts calls to both sources.
	Calls int
	// CapReached is true when MaxCalls stopped the run; the next run goes on from there.
	CapReached bool
	// Blocked counts the sources that answered 403 or 429.
	Blocked int
	// CanadaFailed is true when Canada's forecasts could not be read, or when Avalanche Canada refused a call
	// (ErrBlocked), the one for its zone map included. The backfill then makes no call in this run.
	CanadaFailed bool
}

// Options changes a Service's limits. A zero field means the default.
type Options struct {
	MaxCalls int
	Pause    time.Duration
	Now      func() time.Time
}

// Service saves the forecasts.
type Service struct {
	canada Canada
	us     US
	store  Store
	logger *slog.Logger
	opts   Options
	// seen is what SeenUS returns.
	seen []SeenCenter
}

// NewService returns a Service over its ports.
func NewService(canada Canada, us US, store Store, logger *slog.Logger, opts Options) *Service {
	opts.MaxCalls = cmp.Or(opts.MaxCalls, MaxCalls)
	opts.Pause = cmp.Or(opts.Pause, Pause)
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{canada: canada, us: us, store: store, logger: logger, opts: opts}
}

// Run saves the forecasts not saved yet. What fails is logged, counted and left for the next run. The
// error is non-nil only when ctx ended first; what was stored by then stays.
func (s *Service) Run(ctx context.Context) (Report, error) {
	s.seen = nil
	r := &run{Service: s}
	r.saveCanada(ctx)
	r.saveUS(ctx)
	return r.report, ctx.Err()
}

// SeenUS returns the US centers whose forecasts the last Run listed, or none when avalanche.org refused a call.
// The US backfill goes on with these, so it needs no zone map call of its own.
func (s *Service) SeenUS() []SeenCenter { return s.seen }

// run is one run's state.
type run struct {
	*Service
	report Report
}

// call counts one call to a source and waits its turn. It returns an error when the call may not be made.
func (r *run) call(ctx context.Context) error {
	if r.report.Calls >= r.opts.MaxCalls {
		if !r.report.CapReached {
			r.logger.Warn("avalanche history: the call cap is reached; the next run goes on", "calls", r.report.Calls)
		}
		r.report.CapReached = true
		return errCap
	}
	if r.report.Calls > 0 {
		timer := time.NewTimer(r.opts.Pause)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.report.Calls++
	return nil
}

// stops reports whether a source's err ends the run's calls to it: a block, or the run's time is up.
func (r *run) stops(ctx context.Context, source string, err error) bool {
	if errors.Is(err, ErrBlocked) {
		r.report.Blocked++
		r.logger.Error("avalanche history: the source refused a call; no more calls to it this run", "source", source)
		return true
	}
	return ctx.Err() != nil
}

func (r *run) saveCanada(ctx context.Context) {
	if r.call(ctx) != nil {
		return
	}
	records, err := r.canada.Forecasts(ctx)
	if err != nil {
		r.report.SourcesFailed++
		r.report.CanadaFailed = true
		r.logger.Error("avalanche history: could not read Canada's forecasts", "error", err)
		r.stops(ctx, "Avalanche Canada", err)
		return
	}
	r.create(ctx, r.missing(ctx, records))
	if len(records) == 0 || r.call(ctx) != nil {
		return
	}
	outlines, err := r.canada.Outlines(ctx)
	if err != nil {
		r.report.MapsFailed++
		r.logger.Error("avalanche history: could not read Canada's zone map", "error", err)
		r.stops(ctx, "Avalanche Canada", err)
		r.report.CanadaFailed = errors.Is(err, ErrBlocked)
		return
	}
	// A zone without a forecast is left out: Avalanche Canada answers for a point only where it has one.
	var zones []MapZone
	for _, record := range records {
		if outline := outlines[record.ZoneID]; len(outline) > 0 && record.usable() {
			zones = append(zones, MapZone{CenterID: record.CenterID, ZoneID: record.ZoneID, Outline: outline})
		}
	}
	r.saveMap(ctx, "CA", zones)
}

// saveMap stores the day's zone map of one country, once: a later run stores only the tiles still missing.
// The run is in the morning in North America, where the UTC date is the local one.
func (r *run) saveMap(ctx context.Context, country string, zones []MapZone) {
	tiles := tilesOf(country, r.opts.Now().UTC().Format(time.DateOnly), zones)
	if len(tiles) == 0 {
		return
	}
	ids := make([]string, len(tiles))
	for i, tile := range tiles {
		ids[i] = tile.ID()
	}
	stored, err := r.store.StoredTiles(ctx, ids)
	if err == nil {
		tiles = slices.DeleteFunc(tiles, func(tile MapTile) bool { return stored[tile.ID()] })
		if len(tiles) == 0 {
			return
		}
		err = r.store.CreateTiles(ctx, tiles)
	}
	if err != nil {
		r.report.MapsFailed++
		r.logger.Error("avalanche history: could not store the day's zone map", "country", country, "error", err)
		return
	}
	r.report.TilesStored += len(tiles)
}

func (r *run) saveUS(ctx context.Context) {
	if r.call(ctx) != nil {
		return
	}
	centers, err := r.us.Centers(ctx)
	if err != nil {
		r.report.SourcesFailed++
		r.logger.Error("avalanche history: could not read the US centers", "error", err)
		r.stops(ctx, "avalanche.org", err)
		return
	}
	var zones []MapZone
	for _, center := range centers {
		for _, zone := range center.Zones {
			if len(zone.Outline) > 0 && idPart.MatchString(center.ID) && idPart.MatchString(zone.ID) {
				zones = append(zones, MapZone{CenterID: center.ID, ZoneID: zone.ID, Outline: zone.Outline})
			}
		}
	}
	r.saveMap(ctx, "US", zones)
	for _, center := range centers {
		blocked := r.report.Blocked
		if !r.saveCenter(ctx, center) {
			if r.report.Blocked > blocked {
				r.seen = nil
			}
			return
		}
	}
}

// saveCenter saves one US center's new forecasts. It returns false when no more calls to avalanche.org may
// be made in this run.
func (r *run) saveCenter(ctx context.Context, center Center) bool {
	if r.call(ctx) != nil {
		return false
	}
	now := r.opts.Now().UTC()
	records, err := r.us.Forecasts(ctx, center, now.AddDate(0, 0, -listDays).Format(time.DateOnly), now.Format(time.DateOnly))
	if err != nil {
		r.report.CentersFailed++
		r.logger.Error("avalanche history: could not read a center's forecasts; skipping it", "center", center.ID, "error", err)
		return !r.stops(ctx, "avalanche.org", err)
	}
	if idPart.MatchString(center.ID) {
		r.seen = append(r.seen, SeenCenter{Center: center, Records: slices.Clone(records)})
	}
	// Yesterday counts too: a center that issues in the morning, after the last run, is stored the next day.
	oldest := now.AddDate(0, 0, -1).Format(time.DateOnly)
	recent := slices.DeleteFunc(newestPerDay(records), func(record Record) bool { return record.ValidDay < oldest })
	for _, product := range byProduct(r.missing(ctx, recent)) {
		if r.call(ctx) != nil {
			return false
		}
		problems, err := r.us.Problems(ctx, product[0].ProductID)
		if err != nil {
			r.report.ProductsFailed++
			r.logger.Error("avalanche history: could not read a forecast's problems; it is not stored",
				"center", center.ID, "product", product[0].ProductID, "error", err)
			if r.stops(ctx, "avalanche.org", err) {
				return false
			}
			continue
		}
		for i := range product {
			product[i].Problems = problems
		}
		r.create(ctx, product)
	}
	return true
}

// byProduct groups the records of the zones that share a forecast, in the order they come.
func byProduct(records []Record) [][]Record {
	var out [][]Record
	index := map[string]int{}
	for _, record := range records {
		i, ok := index[record.ProductID]
		if !ok {
			i = len(out)
			index[record.ProductID] = i
			out = append(out, nil)
		}
		out[i] = append(out[i], record)
	}
	return out
}

// newestPerDay keeps the last issue for each zone and valid day.
func newestPerDay(records []Record) []Record {
	type key struct{ zone, day string }
	index := map[key]int{}
	var out []Record
	for _, record := range records {
		k := key{record.ZoneID, record.ValidDay}
		i, ok := index[k]
		switch {
		case !ok:
			index[k] = len(out)
			out = append(out, record)
		case record.IssuedAt.After(out[i].IssuedAt):
			out[i] = record
		}
	}
	return out
}

// usable returns the records whose ID can be made, and counts the others as not stored.
func (r *run) usable(records []Record) []Record {
	out := make([]Record, 0, len(records))
	for _, record := range records {
		if !record.usable() {
			r.report.NotStored++
			r.logger.Error("avalanche history: a forecast has no usable center, zone or time; it is not stored",
				"center", record.CenterID, "zone", record.ZoneID, "product", record.ProductID)
			continue
		}
		out = append(out, record)
	}
	return out
}

// missing returns the records that are not stored yet, and counts the others. When the store can't say,
// none is returned.
func (r *run) missing(ctx context.Context, records []Record) []Record {
	usable := r.usable(records)
	ids := make([]string, 0, len(usable))
	for _, record := range usable {
		ids = append(ids, record.ID())
	}
	if len(ids) == 0 {
		return nil
	}
	stored, err := r.store.Stored(ctx, ids)
	if err != nil {
		r.report.NotStored += len(usable)
		r.logger.Error("avalanche history: could not read what is stored; these are not stored", "error", err)
		return nil
	}
	out := usable[:0]
	for i, record := range usable {
		if stored[ids[i]] {
			r.report.AlreadyStored++
			continue
		}
		out = append(out, record)
	}
	return out
}

// create stores the records.
func (r *run) create(ctx context.Context, records []Record) {
	for _, record := range records {
		if ctx.Err() != nil {
			return
		}
		created, err := r.store.Create(ctx, record)
		switch {
		case err != nil:
			r.report.NotStored++
			r.logger.Error("avalanche history: could not store a record", "record", record.ID(), "error", err)
		case created:
			r.report.Stored++
		default:
			r.report.AlreadyStored++
		}
	}
}
