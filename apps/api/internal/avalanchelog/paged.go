package avalanchelog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	// pagePause is the least time between two requests to a PagedSource.
	pagePause = 2 * time.Second
	// emptyFor is how long a page must stay empty to count as the end of the history or of a gap.
	emptyFor = 24 * time.Hour
	// pagedVersion is raised to read every feed's whole history again. 2: the avalanches stored before it don't
	// name their field report (MEDI-763).
	pagedVersion = "2"
)

// ErrBlocked means a source refused Medi, or its robots.txt disallows the request. Collecting from it then
// stops until a person clears State.BlockedAt.
var ErrBlocked = errors.New("the source asked not to be read")

// PagedSource reads one publisher's reports page by page, newest first (MEDI-691, ADR-0327).
type PagedSource interface {
	Info() Info
	// Covers reports whether any point of a box is so near the source's area that its reports may be within
	// RadiusKm of it.
	Covers(box Box) bool
	// Allowed returns ErrBlocked when the source's robots.txt disallows a feed, and another error when that
	// can't be told. Every collection asks it first.
	Allowed(ctx context.Context) error
	// Feeds are the lists the source is read from, one or more. One collection reads them all, so they share
	// its lease, its pace and State.BlockedAt, which are in the first one's state (ADR-0339).
	Feeds() []Feed
}

// Feed is one list of a PagedSource. Its pages shift as reports arrive, so a report is known by its ID only.
type Feed struct {
	// ID names the feed's state. The first feed's is the source's own ID.
	ID string
	// RecentPages is how many pages one collection reads at most to catch up with the newest reports, and
	// OlderPages how many more, of a gap and the backfill together.
	RecentPages, OlderPages int
	// Page returns a page, counted from 1. A refusal is ErrBlocked.
	Page func(ctx context.Context, page int) (Page, error)
}

// Page is one page of a PagedSource. Its Batch's IDs include the reports that can't be stored.
type Page struct {
	Batch
	// Oldest is the oldest day of any report on the page, YYYY-MM-DD, or empty when none has a usable one.
	Oldest string
	// BeforeHistory is true when every report on the page is older than the history Medi wants. IDs may then be
	// empty.
	BeforeHistory bool
	// UsableBeforeHistory is true when the page holds a report older than that history which could otherwise be
	// stored. A first page without a usable report is then no sign that the source changed its answer.
	UsableBeforeHistory bool
}

func (p Page) empty() bool { return len(p.IDs) == 0 && p.Unreadable == 0 && !p.BeforeHistory }

// errNoPlace ends a collection that could not write down its place: the store failed, or another collection
// has taken the lease.
var errNoPlace = errors.New("the collection's place could not be saved")

// collectFeeds reads the newest reports of every feed, and then some older pages of each, one request at a
// time. The last feed's older pages come first: the first feed's history is the longest. A feed that fails
// doesn't stop the others. The error is the first feed's, or one that ended the collection.
func (s *Service) collectFeeds(ctx context.Context, source PagedSource, lease string, started time.Time) error {
	if err := source.Allowed(ctx); err != nil {
		return err
	}
	var failed error
	var older []func() error
	for i, feed := range source.Feeds() {
		c := &feedCollection{Service: s, feed: feed, source: source.Info().ID, lease: lease, started: started}
		more, err := c.catchUp(ctx)
		switch {
		case errors.Is(err, ErrBlocked), errors.Is(err, errNoPlace):
			return err
		case err != nil && i == 0:
			failed = err
		case err != nil:
			s.opts.Logger.Error("avalanche feed failed; serving what is stored", "source", feed.ID, "error", err)
			s.update(feed.ID, lease, func(st *State) { st.FailedAt = s.opts.Now() })
		case more && !s.opts.RecentOnly:
			older = append(older, func() error { return c.readOlder(ctx) })
		}
	}
	for _, read := range slices.Backward(older) {
		if err := read(); err != nil {
			return err
		}
	}
	return failed
}

// feedCollection is one collection's work on one feed. last is the last page it read.
type feedCollection struct {
	*Service
	feed          Feed
	source, lease string
	started       time.Time
	state         State
	last          int
}

// open puts the collection's lease on the feed's state, so that save works, and starts the history again when
// it was read by an older version.
func (c *feedCollection) open(ctx context.Context) error {
	return c.store.UpdateState(ctx, c.feed.ID, func(st State) (State, bool) {
		changed := st.Lease != c.lease || st.BackfillVersion != pagedVersion
		st.Lease = c.lease
		if st.BackfillVersion != pagedVersion {
			st = State{CollectedAt: st.CollectedAt, FailedAt: st.FailedAt, BlockedAt: st.BlockedAt,
				BackfillVersion: pagedVersion, IndexedTo: st.IndexedTo, IndexVersion: st.IndexVersion, Writing: st.Writing,
				Lease: st.Lease, LeaseUntil: st.LeaseUntil}
		}
		c.state = st
		return st, changed
	})
}

// save changes the feed's state and keeps the result in state.
func (c *feedCollection) save(change func(*State)) error {
	if !c.update(c.feed.ID, c.lease, func(st *State) {
		change(st)
		c.state = *st
	}) {
		return errNoPlace
	}
	return nil
}

// catchUp reads the first page again, and further ones until it meets a report that was stored before. Each
// page is stored and its place written down before the next is asked for. It returns false when the older
// pages must wait for the next collection.
//
// When RecentPages are not enough to meet a stored report, or a request fails before that, the pages from
// there on are a gap. The first collection has no gap: the backfill goes on from where it stopped. An empty
// page proves nothing about the reports after it, so it ends this collection and leaves the place before it.
func (c *feedCollection) catchUp(ctx context.Context) (bool, error) {
	if err := c.open(ctx); err != nil {
		return false, err
	}
	before := c.state
	for met := false; !met && c.last < c.feed.RecentPages; {
		page, stored, err := c.askPage(ctx, c.last+1)
		if err != nil {
			return false, err
		}
		// At the start of a season every report can be older than it.
		beforeAll := page.BeforeHistory && len(page.IDs) == 0
		if c.last++; c.last == 1 && len(page.Reports) == 0 && !beforeAll && !page.UsableBeforeHistory {
			// Most likely the source changed its answer. Calling that fresh would show a quiet week.
			return false, fmt.Errorf("none of the %d newest reports could be used", len(page.IDs))
		}
		if page.empty() {
			c.opts.Logger.Warn("an avalanche page is empty; the next collection asks for it again", "source", c.feed.ID, "page", c.last)
			return false, c.save(func(st *State) { st.CollectedAt, st.FailedAt = c.started, time.Time{} })
		}
		met = len(stored) > 0 || page.BeforeHistory
		// Before the page is stored: a collection that ends in between would leave stored reports on it, and
		// the next one would take them for the ones from before the gap.
		if !met {
			if err := c.save(func(st *State) {
				if before.BackfillPage == 0 {
					st.BackfillPage, st.BackfilledTo = c.last, cmp.Or(page.Oldest, st.BackfilledTo)
					return
				}
				st.GapPage, st.GapEmptyAt, st.GapTo = c.last, time.Time{}, cmp.Or(page.Oldest, st.GapTo)
				if st.GapSince.IsZero() {
					st.GapSince = c.started
				}
			}); err != nil {
				return false, err
			}
		}
		if err := c.storePage(ctx, page, stored); err != nil {
			return false, err
		}
		if met || c.last == c.feed.RecentPages {
			if err := c.save(func(st *State) {
				if met {
					st.GapPage, st.GapSince, st.GapEmptyAt, st.GapTo = before.GapPage, before.GapSince, before.GapEmptyAt, before.GapTo
					st.BackfillPage = max(st.BackfillPage, 1)
				}
				st.CollectedAt, st.FailedAt = c.started, time.Time{}
			}); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// readOlder is readOlderPages, whose failure is only logged: the newest reports are in.
func (c *feedCollection) readOlder(ctx context.Context) error {
	err := c.readOlderPages(ctx)
	if err != nil && !errors.Is(err, ErrBlocked) {
		c.opts.Logger.Error("avalanche backfill failed; the next collection tries again", "source", c.feed.ID, "error", err)
		return nil
	}
	return err
}

// readOlderPages reads at most OlderPages pages: the rest of a gap first, then the backfill. Each goes on
// from the page it stopped at, which it reads again, because a report removed since then moves the ones
// after it back a page. Every page up to last was read by this collection, so it skips those.
func (c *feedCollection) readOlderPages(ctx context.Context) error {
	for range c.feed.OlderPages {
		gap, place := c.state.GapPage > 0, c.state.GapPage
		if !gap {
			place = c.state.BackfillPage
			if !c.state.BackfillDoneAt.IsZero() || (!c.state.BackfillEmptyAt.IsZero() && c.started.Sub(c.state.BackfillEmptyAt) < emptyFor) {
				return nil
			}
		}
		c.last = max(place, c.last+1)
		page, stored, err := c.askPage(ctx, c.last)
		if err == nil {
			err = c.storePage(ctx, page, stored)
		}
		if err != nil {
			return fmt.Errorf("page %d: %w", c.last, err)
		}
		if err := c.save(func(st *State) {
			switch {
			case gap && page.empty() && st.GapEmptyAt.IsZero():
				st.GapEmptyAt = c.started
			case gap && page.empty() && c.started.Sub(st.GapEmptyAt) < emptyFor:
				// Not known yet. GapPage stays at the page before, for the reason above.
			case gap && (page.empty() || page.BeforeHistory || storedBefore(stored, st.GapSince)):
				st.GapPage, st.GapSince, st.GapEmptyAt, st.GapTo = 0, time.Time{}, time.Time{}, ""
			case gap:
				if c.last > st.GapPage {
					st.GapEmptyAt = time.Time{}
				}
				st.GapPage, st.GapTo = c.last, cmp.Or(page.Oldest, st.GapTo)
			case page.empty() && st.BackfillEmptyAt.IsZero():
				st.BackfillPage, st.BackfillEmptyAt = c.last, c.started
			case page.empty() || page.BeforeHistory:
				st.BackfillPage, st.BackfillDoneAt = c.last, c.started
			default:
				st.BackfillPage, st.BackfillEmptyAt = c.last, time.Time{}
				if st.BackfilledTo == "" || (page.Oldest != "" && page.Oldest < st.BackfilledTo) {
					st.BackfilledTo = page.Oldest
				}
			}
		}); err != nil {
			return err
		}
		c.opts.Logger.Info("avalanche backfill", "source", c.feed.ID, "page", c.last, "gap", gap, "oldest", page.Oldest, "reports", len(page.Reports), "left_out", len(page.IDs)-len(page.Reports)+page.Unreadable)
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
func (c *feedCollection) askPage(ctx context.Context, number int) (Page, map[string]Mark, error) {
	if err := c.opts.Sleep(ctx, pagePause); err != nil {
		return Page{}, nil, err
	}
	page, err := c.feed.Page(ctx, number)
	if err != nil {
		return Page{}, nil, err
	}
	if page.Unreadable > 0 && len(page.IDs) == 0 && !page.BeforeHistory {
		return Page{}, nil, fmt.Errorf("none of the %d reports could be read", page.Unreadable)
	}
	stored, err := c.store.MarksOf(ctx, c.source, page.IDs)
	return page, stored, err
}

// storePage stores what is new or changed on a page. A stored report that the source now gives in a form
// Medi leaves out, such as one no longer approved, is hidden.
func (c *feedCollection) storePage(ctx context.Context, page Page, stored map[string]Mark) error {
	// State.Writing and the seasons' lists belong to the source, whichever feed this is.
	if err := c.Service.save(ctx, c.source, c.lease, changed(page.Reports, stored, c.started)); err != nil {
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
	return c.markRemoved(ctx, c.source, c.lease, gone, c.started)
}

// block writes down that the source refused Medi, whichever feed it was and whoever has the lease by now.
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
