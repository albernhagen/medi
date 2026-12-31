// Package areastest has an in-memory areas.Store and areas.Places for tests.
package areastest

import (
	"context"
	"fmt"
	"maps"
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

// Create saves the area under the next ID, unless the user has max areas.
func (s *Store) Create(_ context.Context, userID string, a areas.Area, max int) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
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

// LinkPlace sets the place ID and elevation of the user's area.
func (s *Store) LinkPlace(_ context.Context, userID, areaID, placeID string, elevationFeet float64) (areas.Area, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return areas.Area{}, s.Err
	}
	a, ok := s.Users[userID][areaID]
	if !ok {
		return areas.Area{}, areas.ErrNotFound
	}
	a.PlaceID, a.ElevationFeet = placeID, elevationFeet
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

// Places is an in-memory areas.Places keyed by place ID. AtPoint matches a place at exactly the
// same latitude and longitude. Set Err to make every call fail. It is safe for concurrent use.
type Places struct {
	mu     sync.Mutex
	Places map[string]areas.Place
	// Kinds keeps the kind each place was made with.
	Kinds map[string]string
	Err   error
	next  int
}

// NewPlaces returns an empty Places.
func NewPlaces() *Places {
	return &Places{Places: map[string]areas.Place{}, Kinds: map[string]string{}}
}

// Add saves a place under the next ID and returns it.
func (p *Places) Add(place areas.Place) areas.Place {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.add(place, "other")
}

func (p *Places) add(place areas.Place, kind string) areas.Place {
	p.next++
	place.ID = fmt.Sprintf("P%0*d", areas.AreaIDLength-1, p.next)
	p.Places[place.ID] = place
	p.Kinds[place.ID] = kind
	return place
}

// Get returns the place, or areas.ErrPlaceNotFound.
func (p *Places) Get(_ context.Context, placeID string) (areas.Place, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return areas.Place{}, p.Err
	}
	place, ok := p.Places[placeID]
	if !ok {
		return areas.Place{}, areas.ErrPlaceNotFound
	}
	return place, nil
}

// AtPoint returns a place at the same point, or creates one.
func (p *Places) AtPoint(_ context.Context, name, kind string, latitude, longitude, elevationFeet float64) (areas.Place, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return areas.Place{}, p.Err
	}
	for _, place := range p.Places {
		if place.Latitude == latitude && place.Longitude == longitude {
			return place, nil
		}
	}
	if kind == "" {
		kind = "other"
	}
	return p.add(areas.Place{Name: name, Latitude: latitude, Longitude: longitude, ElevationFeet: elevationFeet}, kind), nil
}
