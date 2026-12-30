package places

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"medi/internal/placeregistry"
)

const (
	// NearbyMiles is how far a nearby place may be, in a straight line.
	NearbyMiles = 10
	// MaxNearby is the most nearby places one answer holds.
	MaxNearby = 5
	// MaxNearbyCallsPerDay caps Nearby's provider calls of one API process in a UTC day, across every
	// user. It is counted apart from Search's MaxProviderCallsPerDay, so neither can use up the other's.
	MaxNearbyCallsPerDay = 1000
	// MaxElevationCallsPerDay caps the elevation lookups of one API process in a UTC day. It is under
	// MaxNearby for each of MaxNearbyCallsPerDay: past it, places still come back, without elevations.
	MaxElevationCallsPerDay = 2500
	// samePlaceMiles is how close a place is to the asked point when it is that point: it is left out.
	samePlaceMiles = 0.1
	// elevationRetryTTL is how long an answer with an unknown elevation is kept before it is asked again.
	elevationRetryTTL = time.Hour
	// pointScale rounds the asked point to 4 decimals, about 11 m, so one place shares one cache entry.
	pointScale = 1e4
	// The heights a real place in the US or Canada can have, in feet. The elevation source answers a large
	// negative number where it has no data.
	minElevationFeet = -500
	maxElevationFeet = 21000
)

// ErrInvalidPoint means the point is missing or out of range. No outside call is made.
var ErrInvalidPoint = errors.New("latitude must be -90 to 90 and longitude -180 to 180")

// ElevationProvider gives the height of a point in feet.
type ElevationProvider interface {
	ElevationFeet(latitude, longitude float64) (float64, error)
}

// NearbyPlace is a named peak, pass or ski area near a point.
type NearbyPlace struct {
	Name string
	// Kind is KindPeak, KindPass or KindSkiArea.
	Kind      string
	Latitude  float64
	Longitude float64
	// ElevationFeet is nil when it is not known.
	ElevationFeet *float64
	DistanceMiles float64
	// BearingDegrees is the direction from the asked point to the place, 0 to 359 clockwise from north.
	BearingDegrees int
}

// Nearby returns the peaks, passes and ski areas within NearbyMiles of the point, nearest first, at most
// MaxNearby. The place at the point itself is left out. It returns ErrInvalidPoint for a point out of
// range and ErrUnavailable when the provider failed or MaxNearbyCallsPerDay is spent. A place whose
// elevation could not be read, or came after MaxElevationCallsPerDay, is kept, with none. Each point's answer is kept for
// CacheTTL, so opening the same forecast again makes no outside call.
func (s *Service) Nearby(latitude, longitude float64) ([]NearbyPlace, error) {
	if !validCoordinates(latitude, longitude) {
		return nil, ErrInvalidPoint
	}
	lat, lon := roundPoint(latitude), roundPoint(longitude)
	found, err := s.nearby.Load(fmt.Sprintf("%.4f,%.4f", lat, lon), s.now(), func() ([]NearbyPlace, error) {
		if !s.nearbyCalls.spend(s.now()) {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, errDailyCap)
		}
		candidates, err := s.provider.Near(lat, lon, NearbyMiles, ProviderLimit)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		near := nearest(candidates, lat, lon)
		s.addElevations(near)
		return near, nil
	}, nearbyTTL)
	if err != nil {
		return nil, err
	}
	// A copy, so a caller can't change the cached answer.
	return append([]NearbyPlace(nil), found...), nil
}

func nearbyTTL(found []NearbyPlace, err error) time.Duration {
	if err != nil {
		return failureTTL
	}
	for _, p := range found {
		if p.ElevationFeet == nil {
			return elevationRetryTTL
		}
	}
	return CacheTTL
}

// roundPoint rounds to 4 decimals. Adding 0 turns -0 into 0, so keys match.
func roundPoint(v float64) float64 { return math.Round(v*pointScale)/pointScale + 0 }

// nearest keeps the named peaks, passes and ski areas in the US and Canada within NearbyMiles, nearest
// first. OpenStreetMap can hold one place twice (a pass as a saddle and as a road's summit), so a name
// is kept once, at its nearest point.
func nearest(candidates []Candidate, lat, lon float64) []NearbyPlace {
	near := []NearbyPlace{}
	for _, c := range candidates {
		name := strings.TrimSpace(c.Name)
		kind := KindOf(c.OSMKey, c.OSMValue)
		if name == "" || !isCovered(c.CountryCode) || !validCoordinates(c.Latitude, c.Longitude) {
			continue
		}
		if kind != KindPeak && kind != KindPass && kind != KindSkiArea {
			continue
		}
		miles := placeregistry.DistanceMiles(lat, lon, c.Latitude, c.Longitude)
		if miles > NearbyMiles || miles < samePlaceMiles {
			continue
		}
		near = append(near, NearbyPlace{
			Name: name, Kind: kind, Latitude: c.Latitude, Longitude: c.Longitude,
			DistanceMiles:  miles,
			BearingDegrees: bearing(lat, lon, c.Latitude, c.Longitude),
		})
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].DistanceMiles < near[j].DistanceMiles })
	seen := map[string]bool{}
	kept := near[:0]
	for _, p := range near {
		key := strings.ToLower(p.Name)
		if seen[key] || len(kept) == MaxNearby {
			continue
		}
		seen[key] = true
		p.DistanceMiles = math.Round(p.DistanceMiles*10) / 10
		kept = append(kept, p)
	}
	return kept
}

// bearing is the compass direction from the first point to the second, in whole degrees from north.
func bearing(lat1, lon1, lat2, lon2 float64) int {
	rad := math.Pi / 180
	dLon := (lon2 - lon1) * rad
	y := math.Sin(dLon) * math.Cos(lat2*rad)
	x := math.Cos(lat1*rad)*math.Sin(lat2*rad) - math.Sin(lat1*rad)*math.Cos(lat2*rad)*math.Cos(dLon)
	return (int(math.Round(math.Atan2(y, x)/rad)) + 360) % 360
}

// addElevations asks for every place's elevation at once, so one slow answer costs one wait. A failure,
// a height no real place has, or a spent MaxElevationCallsPerDay leaves the elevation unknown.
func (s *Service) addElevations(near []NearbyPlace) {
	if s.elevations == nil {
		return
	}
	var wg sync.WaitGroup
	for i := range near {
		if !s.elevationCalls.spend(s.now()) {
			break
		}
		wg.Go(func() {
			feet, err := s.elevations.ElevationFeet(near[i].Latitude, near[i].Longitude)
			if err == nil && feet >= minElevationFeet && feet <= maxElevationFeet {
				near[i].ElevationFeet = &feet
			}
		})
	}
	wg.Wait()
}
