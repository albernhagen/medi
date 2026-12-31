package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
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

// savedPlaces is videosummary.Saved: the county and state of every user's saved areas, without the user
// or the name.
type savedPlaces struct {
	areas interface {
		ListPoints(ctx context.Context, maxAreas int) (points []areas.Point, unreadable int, err error)
	}
	lookup func(latitude, longitude float64) (*openstreetmap.LookupAPIResponse, error)
	pause  time.Duration
	logger *slog.Logger

	points []areas.Point // distinct and sorted, once read
}

var _ videosummary.Saved = (*savedPlaces)(nil)

// read lists the distinct points once a run.
func (s *savedPlaces) read(ctx context.Context) error {
	if s.points != nil {
		return nil
	}
	all, _, err := s.areas.ListPoints(ctx, maxAreas)
	if err != nil {
		return fmt.Errorf("list the saved areas: %w", err)
	}
	points := make([]areas.Point, 0, len(all))
	for _, p := range all {
		// 5 decimals, about 1 m, as the location service rounds.
		points = append(points, areas.Point{Latitude: math.Round(p.Latitude*1e5) / 1e5, Longitude: math.Round(p.Longitude*1e5) / 1e5})
	}
	slices.SortFunc(points, func(a, b areas.Point) int {
		return cmp.Or(cmp.Compare(a.Latitude, b.Latitude), cmp.Compare(a.Longitude, b.Longitude))
	})
	s.points = slices.Compact(points)
	return nil
}

// Fingerprint is a hash of the distinct points.
func (s *savedPlaces) Fingerprint(ctx context.Context) (string, error) {
	if err := s.read(ctx); err != nil {
		return "", err
	}
	h := sha256.New()
	for _, p := range s.points {
		_, _ = fmt.Fprintf(h, "%.5f,%.5f\n", p.Latitude, p.Longitude)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Places looks up each distinct point. A point that can't be looked up, or whose answer names no state, is
// left out and logged without its coordinates, and the answer is not complete. When every lookup fails, it is
// an error.
func (s *savedPlaces) Places(ctx context.Context) (places []videosummary.Place, complete bool, err error) {
	if err := s.read(ctx); err != nil {
		return nil, false, err
	}
	points := s.points
	if len(points) > maxLookups {
		s.logger.Warn("video summaries: too many saved points for one run; the rest are written when opened", "limit", maxLookups)
		points = points[:maxLookups]
	}
	failed, unnamed := 0, 0
	var last error
	for i, p := range points {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-time.After(s.pause):
			}
		}
		answer, err := s.lookup(p.Latitude, p.Longitude)
		if err != nil || answer == nil {
			failed, last = failed+1, err
			continue
		}
		if place, ok := videosummary.PlaceOf(location.InfoFrom(answer)); ok {
			places = append(places, place)
		} else {
			unnamed++
		}
	}
	if unnamed > 0 {
		s.logger.Warn("video summaries: some saved points have no state or country in their lookup; asked again next run", "points", unnamed)
	}
	if failed > 0 {
		s.logger.Warn("video summaries: some saved points could not be looked up", "failed", failed, "looked_up", len(points), "last_reason", lookupReason(last))
		if failed == len(points) {
			return nil, false, fmt.Errorf("look up the saved areas' places: %s", lookupReason(last))
		}
	}
	return places, failed+unnamed == 0, nil
}

// lookupStatus is the part of a lookup's error that is fit for the log.
var lookupStatus = regexp.MustCompile(`\bstatus \d{3}\b`)

// lookupReason says why a lookup failed. The error itself may hold the request's address, with the saved
// point in it.
func lookupReason(err error) string {
	if err != nil {
		if status := lookupStatus.FindString(err.Error()); status != "" {
			return status
		}
	}
	return "no usable answer"
}
