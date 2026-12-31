package avalanche

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the America/Denver zone, also where the system has no zone files

	"medi/internal/providers/caic"

	"golang.org/x/net/html"
)

// SavedDiscussion is the copy Medi keeps of one region's Regional Discussion for one issue date
// (MEDI-677, ADR-0257).
type SavedDiscussion struct {
	// RegionID is CAIC's id of the region, the areaId of its answer.
	RegionID string
	// Date is the day CAIC issued it in America/Denver, as YYYY-MM-DD.
	Date     string
	Title    string
	IssuedAt time.Time
	// ExpiresAt is when CAIC says the text runs out, or zero when CAIC gave no time. The copy itself
	// never expires.
	ExpiresAt time.Time
	// Content is HTML cut down by SanitizeHTML.
	Content string
	SavedAt time.Time
}

// DiscussionStore keeps one copy per region and issue date. internal/avalanche/firestorediscussions
// implements it. Callers of Get check first that the account may read the live discussion.
type DiscussionStore interface {
	// Save stores each copy under its region and date, replacing the one there unless that one was issued
	// later. A copy whose region or date can't be stored is left out: the others are stored and the error
	// says so. An error never holds the text.
	Save(ctx context.Context, copies []SavedDiscussion) error
	// Get returns the copy for a region and date; found is false when none was stored.
	Get(ctx context.Context, regionID, date string) (saved SavedDiscussion, found bool, err error)
}

const (
	// saveTimeout bounds the whole save, however many calls the store makes.
	saveTimeout = 5 * time.Second
	// maxSavedDiscussions caps the copies one answer can store. CAIC has 3 regions.
	maxSavedDiscussions = 50
)

// denver is the time zone that dates a discussion.
var denver = mustLoad("America/Denver")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // time/tzdata is embedded, so this can't happen
	}
	return loc
}

// saveDiscussions stores the copies of a fresh answer from CAIC. It waits, because Cloud Run gives the API
// no CPU once the request is answered, but never longer than saveTimeout. A failure is only logged.
func (s *regionalService) saveDiscussions(products []caic.Product) {
	copies := savedDiscussions(products, s.now())
	if len(copies) > maxSavedDiscussions {
		s.logger.Warn("CAIC sent more regional discussions than Medi keeps", "count", len(copies), "kept", maxSavedDiscussions)
		copies = copies[:maxSavedDiscussions]
	}
	if len(copies) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), saveTimeout)
	defer cancel()
	// In its own goroutine, so a store that is slow to notice the timeout can't hold up the answer.
	done := make(chan error, 1)
	go func() { done <- s.history.Save(ctx, copies) }()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		s.logger.Error("failed to keep a copy of the CAIC regional discussions", "count", len(copies), "error", err)
	}
}

// savedDiscussions maps CAIC's answer to the copies to keep, newest first: the one issued last for each
// region and date. A discussion with no issue time or no words is left out.
func savedDiscussions(products []caic.Product, now time.Time) []SavedDiscussion {
	type key struct{ regionID, date string }
	latest := make(map[key]SavedDiscussion, len(products))
	for i := range products {
		p := &products[i]
		if p.IssueDateTime.IsZero() {
			continue
		}
		d := mapRegionalDiscussion(p, now)
		k := key{p.AreaID, p.IssueDateTime.In(denver).Format(time.DateOnly)}
		if have, ok := latest[k]; !hasWords(d.Content) || ok && !d.IssuedAt.After(have.IssuedAt) {
			continue
		}
		latest[k] = SavedDiscussion{
			RegionID: k.regionID, Date: k.date, Title: d.Title, IssuedAt: d.IssuedAt, ExpiresAt: d.ExpiresAt,
			Content: d.Content, SavedAt: now,
		}
	}
	copies := make([]SavedDiscussion, 0, len(latest))
	for _, c := range latest {
		copies = append(copies, c)
	}
	slices.SortFunc(copies, func(a, b SavedDiscussion) int {
		return cmp.Or(b.IssuedAt.Compare(a.IssuedAt), cmp.Compare(a.RegionID, b.RegionID))
	})
	return copies
}

// hasWords reports whether HTML holds any text besides tags and spaces.
func hasWords(content string) bool {
	z := html.NewTokenizer(strings.NewReader(content))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.TextToken:
			if strings.TrimSpace(z.Token().Data) != "" {
				return true
			}
		}
	}
}
