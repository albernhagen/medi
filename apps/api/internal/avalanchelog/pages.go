package avalanchelog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	// pageGap is the shortest time between two requests of one collection of a PagedSource.
	pageGap = 2 * time.Second
	// recentPages is how many of the newest pages one collection reads at most: the first one, and the next
	// ones only until one holds a report stored by an earlier collection.
	recentPages = 5
	// olderPages is how many pages of the backfill one collection reads at most.
	olderPages = 5
	// pagedRetryAfter keeps a failing PagedSource to one try in the time a working one gets one collection.
	pagedRetryAfter = freshFor
	// emptyFor is how long a page must stay empty before it counts as the end of the feed. CAIC could answer
	// with an empty page by mistake, and history taken as finished is never asked for again.
	emptyFor = 24 * time.Hour
	// PagesUntil is the first day of the history Medi wants from CAIC: the start of water year 2011.
	PagesUntil = "2010-10-01"
	// pagesVersion is raised to read the whole history of pages again, for example when a field was mapped
	// wrongly.
	pagesVersion = "1"
)

// ErrBlocked means the publisher refuses Medi: a 401, 403 or 429, or a robots.txt rule.
var ErrBlocked = errors.New("the source refuses Medi")

// PagedSource is a publisher that answers with numbered pages, newest first, and can't be asked for days. A
// report moves to a later page as new ones arrive.
type PagedSource interface {
	Info() Info
	// Allowed reads the publisher's rules for robots. ErrBlocked means they, or the publisher, refuse Medi.
	Allowed(ctx context.Context) error
	// Page reads one page, counted from 1. The page after the last is empty.
	Page(ctx context.Context, number int) (Page, error)
}

// Page is one page of a PagedSource.
type Page struct {
	// Reports are those that can be stored.
	Reports []Report
	// IDs are the source's IDs of every item, including one that is dropped.
	IDs []string
	// Unreadable is how many items could not be read.
	Unreadable int
	// Oldest and Newest are the days of the oldest and the newest item, dropped ones included; empty when no
	// item has a day.
	Oldest, Newest string
}

func (p Page) empty() bool { return len(p.IDs) == 0 && p.Unreadable == 0 }

// ends reports whether nothing Medi wants comes after the page: it goes back far enough, or it is empty and
// was already empty emptyFor ago. It writes down when an empty page was first found.
func (p Page) ends(at *State, now time.Time) bool {
	if !p.empty() {
		return p.Oldest != "" && p.Oldest < PagesUntil
	}
	if at.EmptySince.IsZero() {
		at.EmptySince = now
	}
	return now.Sub(at.EmptySince) >= emptyFor
}

// readTo is the oldest day the pages so far hold whole: the page's oldest day may go on on the next page.
func (p Page) readTo() string {
	oldest, err := time.Parse(time.DateOnly, p.Oldest)
	if err != nil {
		return ""
	}
	return day(oldest.AddDate(0, 0, 1))
}

// Colorado with a little over 50 km around it.
const (
	coloradoSouth, coloradoNorth = 36.5, 41.5
	coloradoWest, coloradoEast   = -109.7, -101.4
)

func nearColorado(latitude, longitude float64) bool {
	return latitude >= coloradoSouth && latitude <= coloradoNorth && longitude >= coloradoWest && longitude <= coloradoEast
}

// pause waits, or ends early with the context's error.
func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// collectPages is one collection of a PagedSource: robots.txt, the newest page, then older pages. When the
// newest page holds no report from before, there is a gap between it and what is stored; its pages come
// next, and then the backfill. Each page is stored, and the place written down, before the next is asked.
func (s *Service) collectPages(ctx context.Context, source PagedSource, lease string, started time.Time) error {
	id := source.Info().ID
	if err := source.Allowed(ctx); err != nil {
		return s.refused(id, err)
	}
	first, stored, err := s.readPage(ctx, source, 1, started)
	if err != nil {
		return s.refused(id, err)
	}
	var state State
	// The gap is written down before the page is stored: afterwards the page would look like an old one.
	if !s.update(id, lease, func(at *State) {
		if at.CollectedAt.IsZero() || at.BackfillVersion != pagesVersion {
			// The backfill starts from this page, so there is nothing between them.
			at.BackfillPage, at.BackfillVersion, at.BackfilledTo = 1, pagesVersion, first.readTo()
			at.GapPage, at.GapTo, at.GapSince, at.EmptySince = 0, "", time.Time{}, time.Time{}
		} else if len(first.IDs) > 0 && !holdsOlder(first, stored, started) {
			at.GapPage, at.GapTo = 1, first.readTo()
			if at.GapSince.IsZero() {
				at.GapSince, at.EmptySince = started, time.Time{}
			}
		}
		state = *at
	}) {
		return nil
	}
	if err := s.storePage(ctx, id, first, stored, true, started); err != nil {
		return err
	}
	if !s.update(id, lease, func(at *State) { at.CollectedAt, at.FailedAt = started, time.Time{} }) {
		return nil
	}
	if err := s.readOlderPages(ctx, source, lease, state, started); err != nil {
		if err := s.refused(id, err); errors.Is(err, ErrBlocked) {
			return err
		}
		// The newest page is in, so this is no failure of the collection. Running out of time is ordinary: Cloud
		// Run gives no CPU between requests.
		if ctx.Err() != nil {
			s.opts.Logger.Info("avalanche backfill ran out of time; the next collection goes on", "source", id)
			return nil
		}
		s.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", id, "error", err)
	}
	return nil
}

// refused marks the source as blocked when the error says so, whoever holds the lease now, and returns the
// error.
func (s *Service) refused(id string, err error) error {
	if !errors.Is(err, ErrBlocked) {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	if saveErr := s.store.UpdateState(ctx, id, func(state State) (State, bool) {
		state.BlockedAt = s.opts.Now()
		return state, true
	}); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	s.opts.Logger.Error("avalanche source blocked: nothing collects it until someone clears blockedAt", "source", id)
	return err
}

// readOlderPages reads the gap's pages, then the backfill's. Each part starts with the last page it read
// before: that page's reports may have moved since, to a later page or, when some were deleted, to an
// earlier one. An empty page keeps the place and ends the collection's reading.
func (s *Service) readOlderPages(ctx context.Context, source PagedSource, lease string, state State, started time.Time) error {
	id := source.Info().ID
	read := 1 // the last page this collection has read
	next := func(from int, change func(at *State, page Page, stored map[string]Mark)) (bool, error) {
		number := max(from, read+1)
		page, stored, err := s.readPage(ctx, source, number, started)
		if err != nil {
			return false, err
		}
		if err := s.storePage(ctx, id, page, stored, false, started); err != nil {
			return false, err
		}
		read = number
		before := state
		s.opts.Logger.Info("avalanche backfill page", "source", id, "page", number, "to", page.Oldest,
			"gap", !state.GapSince.IsZero(), "reports", len(page.Reports))
		ok := s.update(id, lease, func(at *State) {
			change(at, page, stored)
			state = *at
		})
		if !page.empty() {
			return ok, nil
		}
		logger := s.opts.Logger.With("source", id, "page", number)
		switch {
		case state.BackfilledTo != before.BackfilledTo:
			logger.Warn("avalanche backfill ended at an empty page", "reached", before.BackfilledTo)
		case !state.GapSince.Equal(before.GapSince):
			logger.Warn("avalanche gap ended at an empty page", "reached", before.GapTo)
		default:
			logger.Warn("avalanche page is empty; if it still is in a day, it counts as the end", "since", state.EmptySince)
		}
		return false, nil
	}
	for i := 1; i < recentPages && !state.GapSince.IsZero(); i++ {
		ok, err := next(state.GapPage, func(at *State, page Page, stored map[string]Mark) {
			if page.ends(at, started) || holdsOlder(page, stored, at.GapSince) {
				at.GapPage, at.GapTo, at.GapSince, at.EmptySince = 0, "", time.Time{}, time.Time{}
				return
			}
			if page.empty() {
				return
			}
			if read > at.GapPage {
				at.EmptySince = time.Time{}
			}
			at.GapPage = read
			if to := page.readTo(); to != "" {
				at.GapTo = to
			}
		})
		if !ok || err != nil {
			return err
		}
	}
	for range olderPages {
		if state.BackfilledTo == PagesUntil {
			return nil
		}
		ok, err := next(state.BackfillPage, func(at *State, page Page, _ map[string]Mark) {
			// EmptySince is the gap's while there is one.
			if page.empty() && !at.GapSince.IsZero() {
				return
			}
			ends := page.ends(at, started)
			if !page.empty() {
				if read > at.BackfillPage && at.GapSince.IsZero() {
					at.EmptySince = time.Time{}
				}
				at.BackfillPage = read
			}
			if ends {
				at.BackfilledTo, at.EmptySince = PagesUntil, time.Time{}
			} else if to := page.readTo(); to != "" && (at.BackfilledTo == "" || to < at.BackfilledTo) {
				at.BackfilledTo = to
			}
		})
		if !ok || err != nil {
			return err
		}
	}
	return nil
}

// holdsOlder reports whether any report on the page was stored before a time.
func holdsOlder(page Page, stored map[string]Mark, before time.Time) bool {
	for _, id := range page.IDs {
		if mark, ok := stored[id]; ok && mark.CollectedAt.Before(before) {
			return true
		}
	}
	return false
}

// readPage waits pageGap, reads a page, and returns it with the marks of what is stored from its days.
func (s *Service) readPage(ctx context.Context, source PagedSource, number int, now time.Time) (Page, map[string]Mark, error) {
	if err := s.opts.Pause(ctx, pageGap); err != nil {
		return Page{}, nil, err
	}
	page, err := source.Page(ctx, number)
	if err != nil {
		return Page{}, nil, fmt.Errorf("page %d: %w", number, err)
	}
	// Most likely the source changed its answer. Going on would call that a quiet time.
	if page.Unreadable > 0 && len(page.IDs) == 0 {
		return Page{}, nil, fmt.Errorf("page %d: none of the %d reports could be read", number, page.Unreadable)
	}
	if page.Oldest == "" {
		return page, map[string]Mark{}, nil
	}
	newest := page.Newest
	if number == 1 {
		// A stored report may be dated up to a day ahead, and storePage looks for those that are gone.
		newest = max(newest, day(now.AddDate(0, 0, 2)))
	}
	stored, err := s.store.Marks(ctx, source.Info().ID, page.Oldest, newest)
	return page, stored, err
}

// storePage writes the page's new and changed reports. It marks as removed each stored report the page
// now has in a form that is dropped, such as one no longer approved. The newest page also shows which
// reports are gone from the days it holds whole; a page with an unreadable item can't say that.
func (s *Service) storePage(ctx context.Context, id string, page Page, stored map[string]Mark, newest bool, now time.Time) error {
	var changed []Report
	kept := map[string]bool{}
	for _, r := range page.Reports {
		kept[r.SourceID] = true
		if mark, ok := stored[r.SourceID]; !ok || mark.Removed || mark.Hash != r.Hash() {
			r.CollectedAt = now
			changed = append(changed, r)
		}
	}
	if err := s.store.Save(ctx, changed); err != nil {
		return err
	}
	complete := newest && page.Unreadable == 0
	var gone []string
	for sourceID, mark := range stored {
		if !mark.Removed && !kept[sourceID] && (slices.Contains(page.IDs, sourceID) || complete && mark.ObservedOn > page.Oldest) {
			gone = append(gone, sourceID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	slices.Sort(gone)
	s.opts.Logger.Info("avalanche reports removed by their source are now hidden", "source", id, "count", len(gone))
	return s.store.MarkRemoved(ctx, id, gone, now)
}
