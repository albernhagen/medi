package main

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"time"

	"medi/internal/areas"
	"medi/internal/location"
	"medi/internal/providers/openstreetmap"
	"medi/internal/videosummary"
)

const (
	// maxAreas is the most saved areas read; more is an error, not a cut list.
	maxAreas = 1000
	// maxLookups caps the place lookups of one run. Areas past it get their summary when opened.
	maxLookups = 60
	// lookupPause keeps to Nominatim's one request a second.
	lookupPause = time.Second
)

// savedPlaces lists the county and state of every user's saved areas, without the user or the name.
type savedPlaces struct {
	areas interface {
		ListPoints(ctx context.Context, maxAreas int) (points []areas.Point, unreadable int, err error)
	}
	lookup func(latitude, longitude float64) (*openstreetmap.LookupAPIResponse, error)
	pause  time.Duration
	logger *slog.Logger
}

// list looks up each distinct point. A point that can't be looked up is left out and logged without its
// coordinates; when none can be, it is an error.
func (s savedPlaces) list(ctx context.Context) ([]videosummary.Place, error) {
	points, _, err := s.areas.ListPoints(ctx, maxAreas)
	if err != nil {
		return nil, fmt.Errorf("list the saved areas: %w", err)
	}
	var places []videosummary.Place
	seen := map[areas.Point]bool{}
	failed := 0
	var last error
	for _, p := range points {
		// 5 decimals, about 1 m, as the location service rounds.
		p = areas.Point{Latitude: math.Round(p.Latitude*1e5) / 1e5, Longitude: math.Round(p.Longitude*1e5) / 1e5}
		if seen[p] {
			continue
		}
		if len(seen) == maxLookups {
			s.logger.Warn("video summaries: too many saved points for one run; the rest are written when opened", "limit", maxLookups)
			break
		}
		if len(seen) > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(s.pause):
			}
		}
		seen[p] = true
		answer, err := s.lookup(p.Latitude, p.Longitude)
		if err != nil || answer == nil {
			failed, last = failed+1, err
			continue
		}
		if place, ok := videosummary.PlaceOf(location.InfoFrom(answer)); ok {
			places = append(places, place)
		}
	}
	if failed > 0 {
		s.logger.Warn("video summaries: some saved points could not be looked up", "failed", failed, "looked_up", len(seen))
	}
	if failed > 0 && failed == len(seen) {
		return nil, fmt.Errorf("look up the saved areas' places: %w", last)
	}
	return places, nil
}
