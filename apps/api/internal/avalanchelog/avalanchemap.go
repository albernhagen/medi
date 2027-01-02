package avalanchelog

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math"
	"slices"
	"sync"
	"time"
)

const (
	// MaxFeatures is how many avalanches a map answer lists one by one, and how many field reports. More are
	// grouped into cells.
	MaxFeatures = 500
	// gridSide is how many cells a grouped answer has along each side of the box, at most.
	gridSide = 16
	// maxSpanLatitude and maxSpanLongitude are the largest box, in degrees. It holds western North America
	// with Alaska.
	maxSpanLatitude, maxSpanLongitude = 60, 120
	// maxMapText cuts an avalanche's text on the map, in bytes. The link has the rest.
	maxMapText = 1_000

	// FirstSeason is the oldest season a map answer reads: CAIC's history starts in October 2010.
	FirstSeason = 2010
	// indexVersion is raised when a season's prepared list must be made again from the stored reports, for
	// example when SeasonEntry gets a field. 2: field reports without an avalanche are in them too (ADR-0970).
	indexVersion = "2"
	// indexReads is how many stored reports one collection reads to make those lists, give or take a season.
	indexReads = 5_000

	// mapFreshFor is how long the same request gets the same answer from memory, and mapAnswers how many
	// answers are kept. An answer is at most about 1 MB, or 2 MB with field reports.
	mapFreshFor = 5 * time.Minute
	mapAnswers  = 50
	// mapReaders is how many map answers are made at once: one over every season holds some 60,000 avalanches
	// in memory for a moment. seasonReaders is how many seasons one of them reads at the same time.
	mapReaders    = 2
	seasonReaders = 8
	// mapTimeout bounds one answer's collection and Firestore calls.
	mapTimeout = 40 * time.Second
)

// SeasonOf is the season a day (YYYY-MM-DD) belongs to, named by the year it starts in: 2026-12-24 and
// 2027-09-30 are in 2026. It is 0 for a text that isn't a day.
func SeasonOf(day string) int {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return 0
	}
	if d.Month() < time.October {
		return d.Year() - 1
	}
	return d.Year()
}

// SeasonDays are the first and the last day of a season.
func SeasonDays(season int) (from, to string) {
	return fmt.Sprintf("%04d-10-01", season), fmt.Sprintf("%04d-09-30", season+1)
}

// SeasonEntry is what a season's prepared list holds of one report: what the map filters and counts by. Its
// avalanches have no Given and no RelativeSize. ReportID, Instability and Signs are the Report's.
type SeasonEntry struct {
	SourceID    string
	ObservedOn  string
	Latitude    float64
	Longitude   float64
	ReportID    string
	Instability []string
	Signs       []Sign
	Avalanches  []Avalanche
}

// Entry is the report's entry in its season's list, and false for one that has no place there: it is hidden,
// or it is neither a field report nor tells of an avalanche.
func (r Report) Entry() (SeasonEntry, bool) {
	e := SeasonEntry{SourceID: r.SourceID, ObservedOn: r.ObservedOn, Latitude: r.Latitude, Longitude: r.Longitude,
		ReportID: r.ReportID, Instability: r.Instability, Signs: r.Signs}
	for _, a := range r.Avalanches {
		a.Given, a.RelativeSize = Given{}, nil
		e.Avalanches = append(e.Avalanches, a)
	}
	return e, r.RemovedAt.IsZero() && (len(e.Avalanches) > 0 || isFieldReport(r.Source, r.SourceID, r.ReportID))
}

// Detail is what a map answer reads of a report only when it lists it.
type Detail struct {
	URL                 string
	Text                string
	ApproximateLocation bool
	SawAvalanche        bool
}

// MapQuery is one map request. The zero value of a filter means it isn't used.
type MapQuery struct {
	Box
	// From and To are days, YYYY-MM-DD, both included.
	From, To string
	// MinSize is the smallest destructive size. An avalanche without a size then never matches.
	MinSize float64
	Trigger string
	// Aspect and Elevation match an avalanche that ran on that aspect or band, among others. Unknown matches
	// one without any.
	Aspect    string
	Elevation string
	// Month is 1 to 12, in any year.
	Month int
	// Include asks for field reports too: IncludeReports beside the avalanches, or OnlyReports in their place.
	// Of the filters, only Month applies to field reports.
	Include string
}

// QueryError is what is wrong with a MapQuery, in words the caller may read.
type QueryError string

func (e QueryError) Error() string { return string(e) }

// check returns a QueryError for a query that can't be answered. The comparisons are written so that a value
// that isn't a number fails them.
func (q MapQuery) check() error {
	from, fromErr := time.Parse(time.DateOnly, q.From)
	to, toErr := time.Parse(time.DateOnly, q.To)
	oneOf := func(value string, allowed ...string) bool { return value == "" || slices.Contains(allowed, value) }
	switch {
	case !(q.MinLatitude >= -90 && q.MaxLatitude <= 90) || !(q.MinLongitude >= -180 && q.MaxLongitude <= 180):
		return QueryError("south and north must be -90 to 90, and west and east -180 to 180")
	case !(q.MinLatitude < q.MaxLatitude) || !(q.MinLongitude < q.MaxLongitude):
		return QueryError("south must be less than north, and west less than east")
	case q.MaxLatitude-q.MinLatitude > maxSpanLatitude || q.MaxLongitude-q.MinLongitude > maxSpanLongitude:
		return QueryError(fmt.Sprintf("the box is too large: at most %d degrees from south to north and %d from west to east", maxSpanLatitude, maxSpanLongitude))
	case fromErr != nil || toErr != nil:
		return QueryError("from and to must be days, such as 2026-12-24")
	case to.Before(from):
		return QueryError("from must not be after to")
	case q.MinSize != 0 && !(q.MinSize >= 1 && q.MinSize <= 5):
		return QueryError("size must be 1 to 5")
	case !oneOf(q.Trigger, TriggerNatural, TriggerPerson, TriggerExplosive, TriggerOther, TriggerUnknown):
		return QueryError("trigger must be natural, person, explosive, other or unknown")
	case !oneOf(q.Aspect, append(slices.Clone(Aspects), Unknown)...):
		return QueryError("aspect must be N, NE, E, SE, S, SW, W, NW or unknown")
	case !oneOf(q.Elevation, BelowTreeline, NearTreeline, AboveTreeline, Unknown):
		return QueryError("elevation must be belowTreeline, nearTreeline, aboveTreeline or unknown")
	case q.Month < 0 || q.Month > 12:
		return QueryError("month must be 1 to 12")
	case !oneOf(q.Include, IncludeReports, OnlyReports):
		return QueryError("include must be reports or onlyReports")
	}
	return nil
}

func (q MapQuery) holds(e SeasonEntry) bool {
	return e.ObservedOn >= q.From && e.ObservedOn <= q.To && (q.Month == 0 || month(e.ObservedOn) == q.Month) &&
		e.Latitude >= q.MinLatitude && e.Latitude <= q.MaxLatitude && e.Longitude >= q.MinLongitude && e.Longitude <= q.MaxLongitude
}

func (q MapQuery) wants(a Avalanche) bool {
	return (q.MinSize == 0 || (a.DestructiveSize != nil && *a.DestructiveSize >= q.MinSize)) &&
		(q.Trigger == "" || a.Trigger == q.Trigger) &&
		(q.Aspect == "" || slices.Contains(orUnknown(a.Aspects), q.Aspect)) &&
		(q.Elevation == "" || slices.Contains(orUnknown(a.Elevations), q.Elevation))
}

// month is a day's month, 1 to 12, or 0 for a text that isn't a day.
func month(day string) int {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return 0
	}
	return int(d.Month())
}

// MapAnswer is what a map shows: every avalanche that matched, or cells when they are more than MaxFeatures.
type MapAnswer struct {
	Grouped bool
	// Features are newest first, and empty when Grouped.
	Features []Feature
	// Cells go from the south-west corner east, then north, without the empty ones. They are empty when not
	// Grouped.
	Cells []Cell
	// Summary and Months count every avalanche that matched, grouped or not. Months go from January and leave
	// out the ones without any.
	Summary Summary
	Months  []MonthCount
	Credits []Credit
	// Reports are the field reports, nil unless the request includes them.
	Reports *MapReports
}

// Feature is one avalanche on the map.
type Feature struct {
	Source string
	// ReportID is the source's ID of the report, and Number the avalanche's place in it, from 1.
	ReportID   string
	Number     int
	ObservedOn string
	Latitude   float64
	Longitude  float64
	Avalanche
	Detail
	// Report is the field report that tells of it, nil when Medi has none or the request doesn't include them.
	Report *MapReport
}

// Cell is the avalanches, or the field reports, of one part of the box. Its point is their average position.
type Cell struct {
	Latitude, Longitude float64
	Count               int
	// LargestSize is the largest destructive size; nil when none has one, and for field reports.
	LargestSize *float64
	// Unstable is how many field reports noted cracking or collapsing.
	Unstable int
}

// MonthCount is how many avalanches ran in a month, 1 to 12, of any year.
type MonthCount struct {
	Month int
	Count int
}

// matched is what a request found in the seasons' lists.
type matched struct {
	avalanches []match
	// reports are the field reports in the box and the days. Their number is 0.
	reports []match
	// linked are the field reports whose source publishes their avalanches apart, wherever they are: an
	// avalanche can be in the box when its field report isn't.
	linked map[reportKey]SeasonEntry
}

// match is one avalanche, or one field report, that matched.
type match struct {
	source string
	entry  SeasonEntry
	number int
	// anew is whether its season's list was made with this indexVersion. An older list may lack a report's ID
	// and signs, and would say that nothing was noted, so no field report comes from one.
	anew bool
}

func (m match) avalanche() Avalanche { return m.entry.Avalanches[m.number-1] }

// Map answers a map request from the seasons' prepared lists, so that its Firestore reads depend on the
// number of seasons and not of avalanches (ADR-0338). Like Near, it first collects each source whose last
// collection is too old, and without access to a source the answer is the same as if that didn't exist. The
// same request gets the same answer for 5 minutes. A QueryError means the request is wrong, and any other
// error that the store failed.
func (s *Service) Map(ctx context.Context, q MapQuery, access Access) (MapAnswer, error) {
	if err := q.check(); err != nil {
		return MapAnswer{}, err
	}
	key := fmt.Sprintf("%t %+v", access.CAIC, q)
	return s.maps.Load(key, s.opts.Now(), func() (MapAnswer, error) {
		// Others may wait for this answer when the one who asked first has moved the map on.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mapTimeout)
		defer cancel()
		return s.readMap(ctx, q, access)
	}, func(_ MapAnswer, err error) time.Duration {
		if err != nil {
			return 0
		}
		return mapFreshFor
	})
}

func (s *Service) readMap(ctx context.Context, q MapQuery, access Access) (MapAnswer, error) {
	first := max(SeasonOf(q.From), FirstSeason)
	states := map[string]State{}
	credits, access, err := s.current(ctx, q.Box, access, func(source string, state State) string {
		states[source] = state
		if status := s.status(state, q.From); status != StatusOK || indexed(state, first) {
			return status
		}
		return StatusStale
	})
	if err != nil {
		return MapAnswer{}, err
	}
	select {
	case s.mapSlots <- struct{}{}:
		defer func() { <-s.mapSlots }()
	case <-ctx.Done():
		return MapAnswer{}, ctx.Err()
	}
	if q.Include != "" {
		if credits, err = s.withFieldReports(ctx, credits, q.From); err != nil {
			return MapAnswer{}, err
		}
	}
	// A report may be dated a day ahead.
	last := min(SeasonOf(q.To), SeasonOf(day(s.opts.Now().AddDate(0, 0, 1))))
	found, err := s.matches(ctx, q, first, last, credits, states, access)
	if err != nil {
		return MapAnswer{}, fmt.Errorf("avalanche map seasons: %w", err)
	}
	answer := MapAnswer{Grouped: len(found.avalanches) > MaxFeatures, Credits: credits, Months: countMonths(found.avalanches),
		Summary: summarise(func(yield func(Avalanche) bool) {
			for _, m := range found.avalanches {
				if !yield(m.avalanche()) {
					return
				}
			}
		})}
	// What is listed one by one. The rest is only counted, so its reports are never read.
	listed := found
	if answer.Grouped {
		answer.Cells = group(q.Box, found.avalanches, func(c *Cell, m match) { c.LargestSize = larger(c.LargestSize, m.avalanche().DestructiveSize) })
		listed.avalanches = nil
	}
	// Only an avalanche listed one by one has a card for its field report. Grouped, every report stands for
	// itself.
	found.reports = notOnAvalanches(found.reports, listed.avalanches)
	listed.reports = found.reports
	if len(found.reports) > MaxFeatures {
		listed.reports = nil
	}
	details, err := s.detailsOf(ctx, listed, access)
	if err != nil {
		return MapAnswer{}, err
	}
	if !answer.Grouped {
		answer.Features = features(listed.avalanches, details)
	}
	if q.Include != "" {
		s.withReports(answer.Features, listed, details)
		answer.Reports = s.mapReports(q.Box, found, answer.Features, credits, details)
	}
	return answer, nil
}

// matches reads every credited source's seasons and returns what matches. A source with a season that is not
// whole becomes stale in credits. states are the sources' states, by ID.
func (s *Service) matches(ctx context.Context, q MapQuery, first, last int, credits []Credit, states map[string]State, access Access) (matched, error) {
	out := matched{linked: map[reportKey]SeasonEntry{}}
	var failed error
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, seasonReaders)
	for i, credit := range credits {
		for season := first; season <= last; season++ {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				entries, whole, err := s.store.Season(ctx, credit.ID, season, access)
				mu.Lock()
				defer mu.Unlock()
				failed = errors.Join(failed, err)
				if err == nil && !whole && credits[i].Status == StatusOK {
					credits[i].Status = StatusStale
				}
				anew := indexed(states[credit.ID], season)
				for _, e := range entries {
					report := match{source: credit.ID, entry: e, anew: anew}
					wanted := q.Include != "" && anew && report.isFieldReport()
					if wanted && e.ReportID == e.SourceID {
						out.linked[report.report()] = e
					}
					if !q.holds(e) {
						continue
					}
					if wanted {
						out.reports = append(out.reports, report)
					}
					if q.Include == OnlyReports {
						continue
					}
					for n, a := range e.Avalanches {
						if q.wants(a) {
							out.avalanches = append(out.avalanches, match{source: credit.ID, entry: e, number: n + 1, anew: anew})
						}
					}
				}
			})
		}
	}
	wg.Wait()
	return out, failed
}

// features adds each avalanche's link and text. One whose report was hidden or is still being stored has none,
// and is left out.
func features(found []match, details map[reportKey]Detail) []Feature {
	slices.SortFunc(found, newestMatch)
	out := []Feature{}
	for _, m := range found {
		detail, ok := details[reportKey{m.source, m.entry.SourceID}]
		if !ok {
			continue
		}
		detail.Text = shorten(detail.Text, maxMapText)
		out = append(out, Feature{Source: m.source, ReportID: m.entry.SourceID, Number: m.number, ObservedOn: m.entry.ObservedOn,
			Latitude: m.entry.Latitude, Longitude: m.entry.Longitude, Avalanche: m.avalanche(), Detail: detail})
	}
	return out
}

// group puts the avalanches or field reports into a grid over the box. add gives a cell what it has of one
// besides its place and count.
func group(box Box, found []match, add func(*Cell, match)) []Cell {
	var grid [gridSide * gridSide]Cell
	place := func(at, low, high float64) int { return min(gridSide-1, int((at-low)/(high-low)*gridSide)) }
	for _, m := range found {
		c := &grid[place(m.entry.Latitude, box.MinLatitude, box.MaxLatitude)*gridSide+place(m.entry.Longitude, box.MinLongitude, box.MaxLongitude)]
		c.Latitude, c.Longitude, c.Count = c.Latitude+m.entry.Latitude, c.Longitude+m.entry.Longitude, c.Count+1
		add(c, m)
	}
	var out []Cell
	for _, c := range grid {
		if c.Count > 0 {
			average := func(sum float64) float64 { return math.Round(sum/float64(c.Count)*1e4) / 1e4 }
			c.Latitude, c.Longitude = average(c.Latitude), average(c.Longitude)
			out = append(out, c)
		}
	}
	return out
}

func countMonths(found []match) []MonthCount {
	var counts [13]int
	for _, m := range found {
		counts[month(m.entry.ObservedOn)]++
	}
	out := []MonthCount{}
	for i := 1; i <= 12; i++ {
		if counts[i] > 0 {
			out = append(out, MonthCount{Month: i, Count: counts[i]})
		}
	}
	return out
}

// indexed reports whether the prepared lists from a season on were made from every stored report.
func indexed(state State, season int) bool {
	return state.IndexVersion == indexVersion && state.IndexedTo <= season
}

// indexSeasons makes the prepared lists of some seasons from the stored reports, from the current season
// back, and writes down how far it got. It is for the reports stored before Medi kept such lists, and for a
// source whose lists are in doubt after a write that failed or stopped midway. The store keeps the lists up to date itself otherwise.
// A failure leaves the rest to the next run.
func (s *Service) indexSeasons(ctx context.Context, id, lease string, state State) {
	// A report may be dated a day ahead.
	next := SeasonOf(day(s.opts.Now().AddDate(0, 0, 1)))
	if state.IndexVersion == indexVersion {
		next = state.IndexedTo - 1
	}
	season := next
	for read := 0; season >= FirstSeason && read < indexReads; season-- {
		n, err := s.store.IndexSeason(ctx, id, season)
		if err != nil {
			s.opts.Logger.Error("an avalanche season's list could not be made; a later run tries again", "source", id, "season", season, "error", err)
			break
		}
		read += n
	}
	if season < next {
		s.update(id, lease, func(st *State) { st.IndexVersion, st.IndexedTo = indexVersion, season+1 })
	}
}

// larger returns the larger of two sizes, either of which may be nil.
func larger(a, b *float64) *float64 {
	if b == nil || (a != nil && *a >= *b) {
		return a
	}
	size := *b
	return &size
}

// summarise counts avalanches.
func summarise(avalanches iter.Seq[Avalanche]) Summary {
	s := Summary{Rose: []RoseCount{}}
	cells := map[[2]string]int{}
	for a := range avalanches {
		s.Avalanches++
		if a.Trigger == TriggerPerson {
			s.PersonTriggered++
		}
		s.LargestSize = larger(s.LargestSize, a.DestructiveSize)
		for _, aspect := range orUnknown(a.Aspects) {
			for _, band := range orUnknown(a.Elevations) {
				cells[[2]string{aspect, band}]++
			}
		}
	}
	for _, aspect := range append(slices.Clone(Aspects), Unknown) {
		for _, band := range []string{BelowTreeline, NearTreeline, AboveTreeline, Unknown} {
			if n := cells[[2]string{aspect, band}]; n > 0 {
				s.Rose = append(s.Rose, RoseCount{Aspect: aspect, Elevation: band, Count: n})
			}
		}
	}
	return s
}
