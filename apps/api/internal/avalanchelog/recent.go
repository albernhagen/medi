package avalanchelog

import (
	"context"
	"fmt"
	"math"
	"time"
)

// recentMaxAge is how old a source's last collection may be for Recent to count it, as for
// GET /avalanche/reports. A count has no room to say it is stale, and one from an older collection would read as
// the whole week's: 0 as a quiet week, when nobody has looked for days.
const recentMaxAge = 24 * time.Hour

// Recent counts the avalanches stored near a point over the last recentDays.
type Recent struct {
	Avalanches int
	// LargestSize is the largest destructive size; nil when no avalanche has one.
	LargestSize *float64
	// Sources are the ones that were counted, for their credit.
	Sources []Info
}

// Recent counts the avalanches Near finds within RadiusKm of a point over the last 7 days, for the Areas page's
// table and the daily email (MEDI-694). Two things differ from Near (ADR-0694). It reads only the store: no source
// is asked and no collection starts, however old the last one is. And it has no Access: an area's glance and the
// email are the same for every account, so it counts only the sources every account may see. Nil means that none
// of them was read in the last 24 hours, so nobody can say how many there were.
func (s *Service) Recent(ctx context.Context, latitude, longitude float64) (*Recent, error) {
	var recent Recent
	for _, source := range s.sources {
		state, err := s.store.State(ctx, source.Info().ID)
		if err != nil {
			return nil, fmt.Errorf("avalanche log state: %w", err)
		}
		// A source never read has a zero CollectedAt, far older than this.
		if s.opts.Now().Sub(state.CollectedAt) <= recentMaxAge {
			recent.Sources = append(recent.Sources, source.Info())
		}
	}
	if len(recent.Sources) == 0 {
		return nil, nil
	}
	if math.Abs(latitude) > maxLatitude {
		return &recent, nil
	}
	reports, err := s.within(ctx, latitude, longitude, recentFrom(s.opts.Now()), Access{}, nil)
	if err != nil {
		return nil, err
	}
	found := Summarise(reports)
	recent.Avalanches, recent.LargestSize = found.Avalanches, found.LargestSize
	return &recent, nil
}
