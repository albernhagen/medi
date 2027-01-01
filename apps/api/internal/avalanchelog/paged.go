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
	// recentReportPages and olderReportPages are the same for the field reports.
	recentReportPages = 3
	olderReportPages  = 3
	// pagePause is the least time between two requests to a PagedSource.
	pagePause = 2 * time.Second
	// emptyFor is how long a page must stay empty to count as the end of the history or of a gap: until the next
	// day's collection, which may start a little less than 24 hours later.
	emptyFor = 20 * time.Hour
)

// ErrBlocked means a source refused Medi, or its robots.txt disallows the request. Collecting from it then
// stops until a person clears State.BlockedAt.
var ErrBlocked = errors.New("the source asked not to be read")

// PagedSource reads one publisher's reports page by page, newest first (MEDI-691, ADR-0327). The pages
// shift as reports arrive, so a report is known by its ID only. The publisher has two lists: the avalanches,
// and the field reports they came from (MEDI-763, ADR-0357). Report.ReportID ties the two together.
type PagedSource interface {
	Info() Info
	// Allowed returns ErrBlocked when the source's robots.txt disallows Page or FieldReports, and another error
	// when that can't be told. Every collection asks it first.
	Allowed(ctx context.Context) error
	// Page returns a page of avalanches, counted from 1. A refusal is ErrBlocked.
	Page(ctx context.Context, page int) (Page, error)
	// FieldReports is the same for the field reports, also those without an avalanche. Their IDs are never the
	// ID of an avalanche.
	FieldReports(ctx context.Context, page int) (Page, error)
}

// Page is one page of a PagedSource. Its Batch's IDs include the reports that can't be stored.
type Page struct {
	Batch
	// Oldest is the oldest day of any report on the page, YYYY-MM-DD, or empty when none has a usable one.
	Oldest string
	// BeforeHistory is true when every report on the page is older than the history Medi wants. Such a page
	// may leave them out of IDs.
	BeforeHistory bool
}

func (p Page) empty() bool { return len(p.IDs) == 0 && p.Unreadable == 0 && !p.BeforeHistory }

// errNoPlace ends a collection that could not write down its place: the store failed, or another collection
// has taken the lease.
var errNoPlace = errors.New("the collection's place could not be saved")

// pagedList is one of a PagedSource's two lists.
type pagedList struct {
	// source is the ID the reports are stored under, and state that of the State with the place in this list.
	source, state string
	// recent and older are how many pages one collection reads of it at most.
	recent, older int
	page          func(ctx context.Context, page int) (Page, error)
}

// reportsState is the ID of the State that keeps the place in a PagedSource's field reports. Whether and when to
// collect, the lease and a refusal are in the source's own State only, for both lists.
func reportsState(source string) string { return source + "_reports" }

// place is where one list's collection is after its newest pages.
type place struct {
	state State
	// last is the last page read, or 0 when older pages have to wait for the next collection.
	last int
}

// collectPaged reads the newest pages of both lists, one list after the other, and then some older pages of
// each. So what is new comes first from both, and two requests are never closer than pagePause. A failure of one
// list leaves the other, and fails the collection, so that a later run that day tries both again.
func (c *Collector) collectPaged(ctx context.Context, source PagedSource, lease string, before State, started time.Time) error {
	if err := source.Allowed(ctx); err != nil {
		return err
	}
	id := source.Info().ID
	avalanches := pagedList{source: id, state: id, recent: recentPages, older: olderPages, page: source.Page}
	reports := pagedList{source: id, state: reportsState(id), recent: recentReportPages, older: olderReportPages, page: source.FieldReports}

	newest, err := c.readNewestPages(ctx, avalanches, lease, before, started)
	if errors.Is(err, ErrBlocked) || errors.Is(err, errNoPlace) {
		return err
	}
	// The source's own lease keeps this state to one collection too.
	beforeReports, claimed := c.claim(ctx, reports.state, lease, func(*State) bool { return true })
	if !claimed {
		return errNoPlace
	}
	newestReports, reportsErr := c.readNewestPages(ctx, reports, lease, beforeReports, started)
	if errors.Is(reportsErr, ErrBlocked) || errors.Is(reportsErr, errNoPlace) {
		return reportsErr
	}
	if reportsErr != nil {
		c.opts.Logger.Error("field report collection failed; serving what is stored", "source", id, "error", reportsErr)
		c.update(reports.state, lease, func(st *State) { st.FailedAt = c.opts.Now() })
	}
	// Both are in. What fails from here on is history, which waits for the next day.
	if err == nil && reportsErr == nil {
		c.update(id, lease, func(st *State) { st.FailedAt = time.Time{} })
	}
	// The field reports first: they go back months, and the avalanches many years.
	for _, next := range []struct {
		pagedList
		place
	}{{reports, newestReports}, {avalanches, newest}} {
		olderErr := c.readOlderPages(ctx, next.pagedList, lease, next.place, started)
		if errors.Is(olderErr, ErrBlocked) {
			return olderErr
		}
		if olderErr != nil {
			c.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", next.source, "list", next.pagedList.state, "error", olderErr)
		}
		if errors.Is(olderErr, errNoPlace) {
			break // another collection may have the lease
		}
	}
	return errors.Join(err, reportsErr)
}

// read notes that the newest pages of a list were read by a collection that started then. The source's own
// FailedAt stays until both lists are in (collectPaged), so a collection that ends in between is tried again.
func (l pagedList) read(st *State, started time.Time) {
	st.CollectedAt = started
	if l.state != l.source {
		st.FailedAt = time.Time{}
	}
}

// readNewestPages reads the first page again, and further ones until it meets a report that was stored before.
// Each page is stored and its place written down before the next is asked for.
//
// When list.recent pages are not enough to meet a stored report, or a request fails before that, the pages from
// there on are a gap. The first collection has no gap: the backfill goes on from where it stopped. An empty
// page proves nothing about the reports after it, so it ends this collection and leaves the place before it.
func (c *Collector) readNewestPages(ctx context.Context, list pagedList, lease string, before State, started time.Time) (place, error) {
	state, last := before, 0
	for met := false; !met && last < list.recent; {
		page, stored, err := c.askPage(ctx, list, last+1)
		if err != nil {
			return place{}, err
		}
		if last++; last == 1 && len(page.Reports) == 0 && !page.BeforeHistory {
			// Most likely the source changed its answer. Calling that fresh would show a quiet week.
			return place{}, fmt.Errorf("none of the %d newest reports could be used", len(page.IDs))
		}
		if page.empty() {
			c.opts.Logger.Warn("an avalanche page is empty; the next collection asks for it again", "source", list.state, "page", last)
			if !c.update(list.state, lease, func(st *State) { list.read(st, started) }) {
				return place{}, errNoPlace
			}
			return place{}, nil
		}
		met = len(stored) > 0 || page.BeforeHistory
		// Before the page is stored: a collection that ends in between would leave stored reports on it, and
		// the next one would take them for the ones from before the gap.
		if !met && !c.update(list.state, lease, func(st *State) {
			if before.BackfillPage == 0 {
				st.BackfillPage, st.BackfilledTo = last, cmp.Or(page.Oldest, st.BackfilledTo)
				return
			}
			st.GapPage, st.GapEmptyAt, st.GapTo = last, time.Time{}, cmp.Or(page.Oldest, st.GapTo)
			if st.GapSince.IsZero() {
				st.GapSince = started
			}
		}) {
			return place{}, errNoPlace
		}
		if err := c.storePage(ctx, list, lease, page, stored, started); err != nil {
			return place{}, err
		}
		if (met || last == list.recent) && !c.update(list.state, lease, func(st *State) {
			if met {
				st.GapPage, st.GapSince, st.GapEmptyAt, st.GapTo = before.GapPage, before.GapSince, before.GapEmptyAt, before.GapTo
				st.BackfillPage = max(st.BackfillPage, 1)
			}
			list.read(st, started)
			state = *st
		}) {
			return place{}, errNoPlace
		}
	}
	return place{state: state, last: last}, nil
}

// readOlderPages reads at most list.older pages: the rest of a gap first, then the backfill. Each goes on
// from the page it stopped at, which it reads again, because a report removed since then moves the ones
// after it back a page. Every page up to from.last was read by this collection, so it skips those.
func (c *Collector) readOlderPages(ctx context.Context, list pagedList, lease string, from place, started time.Time) error {
	state, last := from.state, from.last
	if last == 0 {
		return nil
	}
	for range list.older {
		gap, at := state.GapPage > 0, state.GapPage
		if !gap {
			at = state.BackfillPage
			if !state.BackfillDoneAt.IsZero() || (!state.BackfillEmptyAt.IsZero() && started.Sub(state.BackfillEmptyAt) < emptyFor) {
				return nil
			}
		}
		last = max(at, last+1)
		page, stored, err := c.askPage(ctx, list, last)
		if err == nil {
			err = c.storePage(ctx, list, lease, page, stored, started)
		}
		if err != nil {
			return fmt.Errorf("page %d: %w", last, err)
		}
		if !c.update(list.state, lease, func(st *State) {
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
		c.opts.Logger.Info("avalanche backfill", "source", list.state, "page", last, "gap", gap, "oldest", page.Oldest, "reports", len(page.Reports), "left_out", len(page.IDs)-len(page.Reports)+page.Unreadable)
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
func (c *Collector) askPage(ctx context.Context, list pagedList, number int) (Page, map[string]Mark, error) {
	if err := c.opts.Sleep(ctx, pagePause); err != nil {
		return Page{}, nil, err
	}
	page, err := list.page(ctx, number)
	if err != nil {
		return Page{}, nil, err
	}
	if page.Unreadable > 0 && len(page.IDs) == 0 && !page.BeforeHistory {
		return Page{}, nil, fmt.Errorf("none of the %d reports could be read", page.Unreadable)
	}
	stored, err := c.store.MarksOf(ctx, list.source, page.IDs)
	return page, stored, err
}

// storePage stores what is new or changed on a page. A stored report that the source now gives in a form
// Medi leaves out, such as one no longer approved, is hidden.
func (c *Collector) storePage(ctx context.Context, list pagedList, lease string, page Page, stored map[string]Mark, now time.Time) error {
	if err := c.save(ctx, list.state, lease, changed(page.Reports, stored, now)); err != nil {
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
	return c.markRemoved(ctx, list.source, list.state, lease, gone, now)
}

// block writes down that the source refused Medi, whoever has the lease by now.
func (c *Collector) block(id string, reason error) {
	c.opts.Logger.Error("the avalanche source refused Medi; nothing is collected from it until blockedAt is cleared", "source", id, "reason", reason)
	ctx, cancel := context.WithTimeout(context.Background(), stateTimeout)
	defer cancel()
	err := c.store.UpdateState(ctx, id, func(state State) (State, bool) {
		state.BlockedAt, state.LeaseUntil = c.opts.Now(), time.Time{}
		return state, true
	})
	if err != nil {
		c.opts.Logger.Error("the avalanche source's block could not be saved", "source", id, "error", err)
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
