// Package areastest has an in-memory areas.Store and areas.Places for tests.
package areastest

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"

	"medi/internal/alerts"
	"medi/internal/areas"
)

// Store is an in-memory areas.Store, keyed by user ID then area ID. Set Err to make every call
// fail. It is safe for concurrent use.
type Store struct {
	mu    sync.Mutex
	Users map[string]map[string]areas.Area
	Err   error
	next  int
}

// NewStore returns an empty Store.
func NewStore() *Store { return &Store{Users: map[string]map[string]areas.Area{}} }

// List returns the user's areas, in map order.
func (s *Store) List(_ context.Context, userID string) ([]areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return nil, s.Err
	}
	var list []areas.Area
	for _, a := range s.Users[userID] {
		list = append(list, a)
	}
	return list, nil
}

// Get returns the user's area.
func (s *Store) Get(_ context.Context, userID, areaID string) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	return a, nil
}

// Create saves the area under the next ID, unless the user has max areas, one on the same official place or,
// with onePerPoint, one at the same point.
func (s *Store) Create(_ context.Context, userID string, a areas.Area, max int, onePerPoint bool) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	for _, saved := range s.Users[userID] {
		if a.PlaceID != "" && saved.PlaceID == a.PlaceID || onePerPoint && saved.At(a.Latitude, a.Longitude) {
			return areas.Area{}, &areas.PlaceSavedError{AreaName: saved.Name}
		}
	}
	if len(s.Users[userID]) >= max {
		return areas.Area{}, areas.ErrLimitReached
	}
	s.next++
	a.ID = fmt.Sprintf("%0*d", areas.AreaIDLength, s.next)
	if s.Users[userID] == nil {
		s.Users[userID] = map[string]areas.Area{}
	}
	s.Users[userID][a.ID] = a
	return a, nil
}

// Rename changes the name of the user's area.
func (s *Store) Rename(_ context.Context, userID, areaID, name string) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.Name = name
	s.Users[userID][areaID] = a
	return a, nil
}

// SetPlace sets the official place, or none, and the elevation of the user's area.
func (s *Store) SetPlace(_ context.Context, userID, areaID, placeID string, elevationFeet float64) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.Link, a.PlaceID = areas.LinkCustom, placeID
	if placeID != "" {
		a.Link = areas.LinkOfficial
	}
	a.ElevationFeet, a.ElevationKnown = elevationFeet, true
	s.Users[userID][areaID] = a
	return a, nil
}

// SetElevations replaces the elevations of the user's area, and clears its default when asked.
func (s *Store) SetElevations(_ context.Context, userID, areaID string, elevations []areas.Elevation, clearDefault bool) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.Elevations = append([]areas.Elevation(nil), elevations...)
	if clearDefault {
		a.DefaultElevationFeet = nil
	}
	s.Users[userID][areaID] = a
	return a, nil
}

// SetDefaultElevation sets or clears the default elevation of the user's area.
func (s *Store) SetDefaultElevation(_ context.Context, userID, areaID string, feet *float64) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.DefaultElevationFeet = nil
	if feet != nil {
		stored := *feet
		a.DefaultElevationFeet = &stored
	}
	s.Users[userID][areaID] = a
	return a, nil
}

// SetAlerts replaces the alert changes of the user's area.
func (s *Store) SetAlerts(_ context.Context, userID, areaID string, changes alerts.Changes) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.Alerts, a.DailyEmailUnread = maps.Clone(changes), false
	s.Users[userID][areaID] = a
	return a, nil
}

// SetAllAlerts replaces the alert changes of every area the user has.
func (s *Store) SetAllAlerts(_ context.Context, userID string, changes alerts.Changes) ([]areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return nil, s.Err
	}
	var list []areas.Area
	for id, a := range s.Users[userID] {
		a.Alerts, a.DailyEmailUnread = maps.Clone(changes), false
		s.Users[userID][id] = a
		list = append(list, a)
	}
	return list, nil
}

// Delete removes the user's area.
func (s *Store) Delete(_ context.Context, userID, areaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	if _, ok := s.Users[userID][areaID]; !ok {
		return areas.ErrNotFound
	}
	delete(s.Users[userID], areaID)
	return nil
}

// Places is a fixed areas.Places. Named matches a place with exactly the name, whatever its case, within 0.01
// degrees; the real rule is officialplaces.List.Named.
type Places []areas.Place

// Get returns the place, or areas.ErrPlaceNotFound.
func (p Places) Get(placeID string) (areas.Place, error) {
	for _, place := range p {
		if place.ID == placeID {
			return place, nil
		}
	}
	return areas.Place{}, areas.ErrPlaceNotFound
}

// Named returns the first place with the name near the point.
func (p Places) Named(name string, latitude, longitude float64) (areas.Place, bool) {
	for _, place := range p {
		if strings.EqualFold(place.Name, name) && math.Abs(place.Latitude-latitude) < 0.01 && math.Abs(place.Longitude-longitude) < 0.01 {
			return place, true
		}
	}
	return areas.Place{}, false
}
