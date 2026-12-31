package avalanchelog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// recentPages is how many pages one collection reads at most to catch up with the newest reports, and
	// olderPages how many more, of a gap and the backfill together.
	recentPages = 5
	olderPages  = 5
	// pagePause is the least time between two requests to a PagedSource.
	pagePause = 2 * time.Second
	// emptyFor is how long a page must stay empty to count as the end of the history or of a gap.
	emptyFor = 24 * time.Hour
)

// ErrBlocked means a source refused Medi, or its robots.txt disallows the request. Collecting from it then
// stops until a person clears State.BlockedAt.
var ErrBlocked = errors.New("the source asked not to be read")

// PagedSource reads one publisher's reports page by page, newest first (MEDI-691, ADR-0327). The pages
// shift as reports arrive, so a report is known by its ID only.
type PagedSource interface {
	Info() Info
	// Covers reports whether any point of a box is so near the source's area that its reports may be within
	// RadiusKm of it.
	Covers(box Box) bool
	// Allowed returns ErrBlocked when the source's robots.txt disallows Page, and another error when that
	// can't be told. Every collection asks it first.
	Allowed(ctx context.Context) error
	// Page returns a page, counted from 1. A refusal is ErrBlocked.
	Page(ctx context.Context, page int) (Page, error)
}

// Page is one page of a PagedSource. Its Batch's IDs include the reports that can't be stored.
type Page struct {
	Batch
	// Oldest is the oldest day of any report on the page, YYYY-MM-DD, or empty when none has a usable one.
	Oldest string
	// BeforeHistory is true when every report on the page is older than the history Medi wants.
	BeforeHistory bool
}

func (p Page) empty() bool { return len(p.IDs) == 0 && p.Unreadable == 0 }

// errNoPlace ends a collection that could not write down its place: the store failed, or another collection
// has taken the lease.
var errNoPlace = errors.New("the collection's place could not be saved")

// collectPages reads the first page again, further ones until it meets a report that was stored before, and
// then some older pages. Each page is stored and its place written down before the next is asked for.
//
// When recentPages are not enough to meet a stored report, or a request fails before that, the pages from
// there on are a gap. The first collection has no gap: the backfill goes on from where it stopped. An empty
// page proves nothing about the reports after it, so it ends this collection and leaves the place before it.
func (s *Service) collectPages(ctx context.Context, source PagedSource, lease string, before State, started time.Time) error {
	if err := source.Allowed(ctx); err != nil {
		return err
	}
	id := source.Info().ID
	state, last := before, 0
	for met := false; !met && last < recentPages; {
		page, stored, err := s.askPage(ctx, source, last+1)
		if err != nil {
			return err
		}
		if last++; last == 1 && len(page.Reports) == 0 {
			// Most likely the source changed its answer. Calling that fresh would show a quiet week.
			return fmt.Errorf("none of the %d newest reports could be used", len(page.IDs))
		}
		if page.empty() {
			s.opts.Logger.Warn("an avalanche page is empty; the next collection asks for it again", "source", id, "page", last)
			if !s.update(id, lease, func(st *State) { st.CollectedAt, st.FailedAt = started, time.Time{} }) {
				return errNoPlace
			}
			return nil
		}
		met = len(stored) > 0 || page.BeforeHistory
		// Before the page is stored: a collection that ends in between would leave stored reports on it, and
		// the next one would take them for the ones from before the gap.
		if !met && !s.update(id, lease, func(st *State) {
			if before.BackfillPage == 0 {
				st.BackfillPage, st.BackfilledTo = last, cmp.Or(page.Oldest, st.BackfilledTo)
				return
			}
			st.GapPage, st.GapEmptyAt, st.GapTo = last, time.Time{}, cmp.Or(page.Oldest, st.GapTo)
			if st.GapSince.IsZero() {
				st.GapSince = started
			}
		}) {
			return errNoPlace
		}
		if err := s.storePage(ctx, id, lease, page, stored, started); err != nil {
			return err
		}
		if (met || last == recentPages) && !s.update(id, lease, func(st *State) {
			if met {
				st.GapPage, st.GapSince, st.GapEmptyAt, st.GapTo = before.GapPage, before.GapSince, before.GapEmptyAt, before.GapTo
				st.BackfillPage = max(st.BackfillPage, 1)
			}
			st.CollectedAt, st.FailedAt = started, time.Time{}
			state = *st
		}) {
			return errNoPlace
		}
	}
	if s.opts.RecentOnly {
		return nil
	}
	err := s.readOlderPages(ctx, source, lease, state, last, started)
	if err != nil && !errors.Is(err, ErrBlocked) {
		s.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", id, "error", err)
		return nil
	}
	return err
}

// readOlderPages reads at most olderPages pages: the rest of a gap first, then the backfill. Each goes on
// from the page it stopped at, which it reads again, because a report removed since then moves the ones
// after it back a page. Every page up to last was read by this collection, so it skips those.
func (s *Service) readOlderPages(ctx context.Context, source PagedSource, lease string, state State, last int, started time.Time) error {
	id := source.Info().ID
	for range olderPages {
		gap, place := state.GapPage > 0, state.GapPage
		if !gap {
			place = state.BackfillPage
			if !state.BackfillDoneAt.IsZero() || (!state.BackfillEmptyAt.IsZero() && started.Sub(state.BackfillEmptyAt) < emptyFor) {
				return nil
			}
		}
		last = max(place, last+1)
		page, stored, err := s.askPage(ctx, source, last)
		if err == nil {
			err = s.storePage(ctx, id, lease, page, stored, started)
		}
		if err != nil {
			return fmt.Errorf("page %d: %w", last, err)
		}
		if !s.update(id, lease, func(st *State) {
			switch {
			case gap && page.empty() && st.GapEmptyAt.IsZero():
				st.GapEmptyAt = started
			case gap && page.empty() && started.Sub(st.GapEmptyAt) < emptyFor:
				// Not known yet. GapPage stays at the page before, for the reason above.
			case gap && (page.empty() || page.BeforeHistory || storedBefore(stored, st.GapSince)):
				st.GapPage, st.GapSince, st.GapEmptyAt, st.GapTo = 0, time.Time{}, time.Time{}, ""
			case gap:
				if last > st.GapPage {
					st.GapEmptyAt = time.Time{}
				}
				st.GapPage, st.GapTo = last, cmp.Or(page.Oldest, st.GapTo)
			case page.empty() && st.BackfillEmptyAt.IsZero():
				st.BackfillPage, st.BackfillEmptyAt = last, started
			case page.empty() || page.BeforeHistory:
				st.BackfillPage, st.BackfillDoneAt = last, started
			default:
				st.BackfillPage, st.BackfillEmptyAt = last, time.Time{}
				if st.BackfilledTo == "" || (page.Oldest != "" && page.Oldest < st.BackfilledTo) {
					st.BackfilledTo = page.Oldest
				}
			}
			state = *st
		}) {
			return errNoPlace
		}
		s.opts.Logger.Info("avalanche backfill", "source", id, "page", last, "gap", gap, "oldest", page.Oldest, "reports", len(page.Reports), "left_out", len(page.IDs)-len(page.Reports)+page.Unreadable)
		if page.empty() {
			return nil
		}
	}
	return nil
}

func storedBefore(stored map[string]Mark, at time.Time) bool {
	for _, mark := range stored {
		if mark.CollectedAt.Before(at) {
			return true
		}
	}
	return false
}

// askPage asks for one page, and returns with it the marks of its reports that are stored already.
func (s *Service) askPage(ctx context.Context, source PagedSource, number int) (Page, map[string]Mark, error) {
	if err := s.opts.Sleep(ctx, pagePause); err != nil {
		return Page{}, nil, err
	}
	page, err := source.Page(ctx, number)
	if err != nil {
		return Page{}, nil, err
	}
	if page.Unreadable > 0 && len(page.IDs) == 0 {
		return Page{}, nil, fmt.Errorf("none of the %d reports could be read", page.Unreadable)
	}
	stored, err := s.store.MarksOf(ctx, source.Info().ID, page.IDs)
	return page, stored, err
}

// storePage stores what is new or changed on a page. A stored report that the source now gives in a form
// Medi leaves out, such as one no longer approved, is hidden.
func (s *Service) storePage(ctx context.Context, id, lease string, page Page, stored map[string]Mark, now time.Time) error {
	if err := s.save(ctx, id, lease, changed(page.Reports, stored, now)); err != nil {
		return err
	}
	usable := make(map[string]bool, len(page.Reports))
	for _, r := range page.Reports {
		usable[r.SourceID] = true
	}
	var gone []string
	for sourceID, mark := range stored {
		if !usable[sourceID] && !mark.Removed {
			gone = append(gone, sourceID)
		}
	}
	return s.markRemoved(ctx, id, lease, gone, now)
}

// block writes down that the source refused Medi, whoever has the lease by now.
func (s *Service) block(id string, reason error) {
	s.opts.Logger.Error("the avalanche source refused Medi; nothing is collected from it until blockedAt is cleared", "source", id, "reason", reason)
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	err := s.store.UpdateState(ctx, id, func(state State) (State, bool) {
		state.BlockedAt, state.LeaseUntil = s.opts.Now(), time.Time{}
		return state, true
	})
	if err != nil {
		s.opts.Logger.Error("the avalanche source's block could not be saved", "source", id, "error", err)
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
