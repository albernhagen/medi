// Package areas holds each user's saved areas (MEDI-96, ADR-0067): a named point in the US or
// Canada that the dashboard, and later the summary and the email, are built from. It owns the
// rules (name, point, at most MaxAreas per user) and the Store port; internal/areas/firestoreareas
// keeps the areas in Firestore at users/{uid}/areas/{areaId}. Each area points at a shared place
// (MEDI-347, ADR-0135) through the Places port. It imports no framework, network or other Medi
// package: the location lookup comes through the Locator port.
package areas

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxAreas is the most areas one user may save. Each area costs Open-Meteo calls for the daily
// summary and email, and the free tier's daily limit must never run out.
const MaxAreas = 25

// MaxNameRunes is the longest name, in characters, after trimming.
const MaxNameRunes = 60

// maxUserIDBytes matches the longest Firebase user ID.
const maxUserIDBytes = 128

var (
	// ErrInvalidName means the name is empty, longer than MaxNameRunes or has a control character.
	ErrInvalidName = errors.New("name must be 1 to 60 characters, with no control characters")
	// ErrInvalidPoint means the latitude or longitude is out of range.
	ErrInvalidPoint = errors.New("latitude must be between -90 and 90 and longitude between -180 and 180")
	// ErrNotCovered means the point is outside the US and Canada.
	ErrNotCovered = errors.New("point is outside the US and Canada, the only places Medi covers")
	// ErrLimitReached means the user already has MaxAreas areas.
	ErrLimitReached = fmt.Errorf("at most %d areas per user", MaxAreas)
	// ErrNotFound means the user has no area with that ID. Another user's area is not found too.
	ErrNotFound = errors.New("area not found")
	// ErrInvalidUser means the signed-in user's ID can't be a Firestore document ID.
	ErrInvalidUser = errors.New("this user ID can't hold saved areas")
	// ErrLookupFailed means the location service could not look the point up.
	ErrLookupFailed = errors.New("could not look up the point")
	// ErrPlaceNotFound means the place ID asked for names no shared place.
	ErrPlaceNotFound = errors.New("no shared place has that ID")
)

// Area is one saved area.
type Area struct {
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	// PlaceName is the name the location service gave the point.
	PlaceName string
	// PlaceID is the shared place the area points at; empty only for an area saved before
	// MEDI-347 that has not been read since.
	PlaceID string
	// ElevationFeet is the shared place's elevation, copied when the area is linked to it.
	ElevationFeet float64
	CreatedAt     time.Time
}

// NewArea is what a user asks to save. With PlaceID set, the area takes that place's name, point
// and elevation, and Name, Kind and the point are ignored. Without it, a new shared place is made
// from Name, Kind and the point.
type NewArea struct {
	Name      string
	Kind      string
	Latitude  float64
	Longitude float64
	PlaceID   string
}

// Place is the part of a shared place an area needs.
type Place struct {
	ID            string
	Name          string
	Latitude      float64
	Longitude     float64
	ElevationFeet float64
}

// Places is the port for the shared places; cmd/api adapts the place registry to it.
type Places interface {
	// Get returns a place, or ErrPlaceNotFound.
	Get(ctx context.Context, placeID string) (Place, error)
	// AtPoint returns a place at the same point, or makes one with the name, kind and elevation.
	AtPoint(ctx context.Context, name, kind string, latitude, longitude, elevationFeet float64) (Place, error)
}

// Lookup is what the location service says about a point.
type Lookup struct {
	PlaceName     string
	ElevationFeet float64
}

// Store is the port for saved areas. Every method is scoped to one user; an area of another user
// is ErrNotFound. Errors other than the ones named mean the store could not be read or changed.
type Store interface {
	// List returns the user's areas, in any order.
	List(ctx context.Context, userID string) ([]Area, error)
	// Get returns one of the user's areas, or ErrNotFound.
	Get(ctx context.Context, userID, areaID string) (Area, error)
	// Create saves a new area, giving it an ID, unless the user already has max areas: then it
	// returns ErrLimitReached. The count and the write are one transaction, so two creates at
	// once can't both pass the limit.
	Create(ctx context.Context, userID string, area Area, max int) (Area, error)
	// Rename changes an area's name and returns the area, or ErrNotFound.
	Rename(ctx context.Context, userID, areaID, name string) (Area, error)
	// LinkPlace sets an area's place ID and elevation and returns the area, or ErrNotFound.
	LinkPlace(ctx context.Context, userID, areaID, placeID string, elevationFeet float64) (Area, error)
	// Delete removes an area, or returns ErrNotFound.
	Delete(ctx context.Context, userID, areaID string) error
}

// Locator looks a point up and returns its place name and elevation. It answers ErrInvalidPoint
// for coordinates out of range and ErrNotCovered outside the US and Canada; any other error is a
// failed lookup. cmd/api adapts the cached location service to it.
type Locator interface {
	Lookup(latitude, longitude float64) (Lookup, error)
}

// Service applies the rules for saved areas.
type Service struct {
	store   Store
	places  Places
	locator Locator
	now     func() time.Time
}

// NewService returns a Service. A nil now means time.Now.
func NewService(store Store, places Places, locator Locator, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, places: places, locator: locator, now: now}
}

// NormaliseName trims the name and checks it: 1 to MaxNameRunes characters, valid UTF-8, no
// control characters.
func NormaliseName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxNameRunes {
		return "", ErrInvalidName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return name, nil
}

// ValidUserID reports whether a user ID can be a Firestore document ID: 1 to 128 bytes of valid
// UTF-8, no slash or control character, not "." or "..", and not of the reserved form __x__.
func ValidUserID(id string) bool {
	if id == "" || len(id) > maxUserIDBytes || !utf8.ValidString(id) {
		return false
	}
	if id == "." || id == ".." || strings.Contains(id, "/") {
		return false
	}
	if len(id) >= 4 && strings.HasPrefix(id, "__") && strings.HasSuffix(id, "__") {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// List returns the user's areas, oldest first; areas created at the same time come in ID order.
func (s *Service) List(ctx context.Context, userID string) ([]Area, error) {
	if !ValidUserID(userID) {
		return nil, ErrInvalidUser
	}
	list, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		return list[i].ID < list[j].ID
	})
	linked := 0
	for i := range list {
		if list[i].PlaceID == "" && linked < MaxLinksPerRead {
			linked++
			list[i] = s.linkPlace(ctx, userID, list[i])
		}
	}
	return list, nil
}

// MaxLinksPerRead is the most areas without a place one List links, so the first read after
// shared places arrive stays quick; the rest are linked on the next reads.
const MaxLinksPerRead = 5

// linkPlace links an area with no place (one saved before shared places existed, or one whose
// place could not be made when it was saved) to a place at its point, making one if none is there,
// so no area needs a hand migration. A place made here is named by the location service, never by
// the area's own name: the user typed that name before names were shared, and every signed-in user
// can read a place's name. It is best effort: when the lookup or a store fails, the area is
// answered as it is and the link is tried again on the next read.
func (s *Service) linkPlace(ctx context.Context, userID string, a Area) Area {
	if a.PlaceID != "" {
		return a
	}
	found, err := s.locator.Lookup(a.Latitude, a.Longitude)
	if err != nil {
		return a
	}
	place, err := s.places.AtPoint(ctx, PublicName(found.PlaceName, a.Latitude, a.Longitude), "", a.Latitude, a.Longitude, found.ElevationFeet)
	if err != nil {
		return a
	}
	linked, err := s.store.LinkPlace(ctx, userID, a.ID, place.ID, place.ElevationFeet)
	if err != nil {
		return a
	}
	return linked
}

// Get returns the user's area. Another user's area is ErrNotFound, like a missing one.
func (s *Service) Get(ctx context.Context, userID, areaID string) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	a, err := s.store.Get(ctx, userID, areaID)
	if err != nil {
		return Area{}, err
	}
	return s.linkPlace(ctx, userID, a), nil
}

// Create saves an area. With a place ID, the place must exist and the area takes its name, point
// and elevation. Without one, the name is checked, the area is saved, and only then is it linked
// to the shared place at its point, made from the area's name and kind when none is there. So a
// save that is refused leaves no shared place behind, and saving the same point again makes no
// second place. When the place can't be made, the area is still saved and the next read links it.
// A user at the limit is refused before the lookup, so a full user spends no lookups, and again
// in the store's transaction. The point is looked up (it must be in the US or Canada) for its
// place name. An unknown place ID saves nothing.
func (s *Service) Create(ctx context.Context, userID string, in NewArea) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	var place Place
	if in.PlaceID != "" {
		p, err := s.places.Get(ctx, in.PlaceID)
		if err != nil {
			return Area{}, err
		}
		place = p
		in.Name, in.Latitude, in.Longitude = p.Name, p.Latitude, p.Longitude
	}
	name, err := NormaliseName(in.Name)
	if err != nil {
		return Area{}, err
	}
	existing, err := s.store.List(ctx, userID)
	if err != nil {
		return Area{}, err
	}
	if len(existing) >= MaxAreas {
		return Area{}, ErrLimitReached
	}
	found, err := s.locator.Lookup(in.Latitude, in.Longitude)
	switch {
	case errors.Is(err, ErrInvalidPoint), errors.Is(err, ErrNotCovered):
		return Area{}, err
	case err != nil:
		return Area{}, fmt.Errorf("%w: %v", ErrLookupFailed, err)
	}
	area, err := s.store.Create(ctx, userID, Area{
		Name:          name,
		Latitude:      in.Latitude,
		Longitude:     in.Longitude,
		PlaceName:     found.PlaceName,
		PlaceID:       place.ID,
		ElevationFeet: place.ElevationFeet,
		// Firestore keeps microseconds, so the answer to a create matches later lists.
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}, MaxAreas)
	if err != nil || area.PlaceID != "" {
		return area, err
	}
	made, err := s.places.AtPoint(ctx, name, in.Kind, in.Latitude, in.Longitude, found.ElevationFeet)
	if err != nil {
		return area, nil
	}
	linked, err := s.store.LinkPlace(ctx, userID, area.ID, made.ID, made.ElevationFeet)
	if err != nil {
		return area, nil
	}
	return linked, nil
}

// PublicName is the name a shared place gets when it is made for an area the user did not name
// for sharing: the location service's name for the point, cut at a comma to fit MaxNameRunes, or
// the point's coordinates when the service gave no name.
func PublicName(placeName string, latitude, longitude float64) string {
	name := ""
	for _, part := range strings.Split(placeName, ",") {
		part = strings.TrimSpace(part)
		next := part
		if name != "" {
			next = name + ", " + part
		}
		if part == "" || utf8.RuneCountInString(next) > MaxNameRunes {
			break
		}
		name = next
	}
	if name == "" {
		return fmt.Sprintf("%.4f, %.4f", latitude, longitude)
	}
	return name
}

// Rename checks the new name and renames the user's area. The shared place keeps its name.
func (s *Service) Rename(ctx context.Context, userID, areaID, name string) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	name, err := NormaliseName(name)
	if err != nil {
		return Area{}, err
	}
	return s.store.Rename(ctx, userID, areaID, name)
}

// Delete removes the user's area. The shared place stays.
func (s *Service) Delete(ctx context.Context, userID, areaID string) error {
	if !ValidUserID(userID) {
		return ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return ErrNotFound
	}
	return s.store.Delete(ctx, userID, areaID)
}

// AreaIDLength is the length of the IDs the store gives areas.
const AreaIDLength = 20

// ValidAreaID reports whether id has the shape of an area ID: AreaIDLength letters and digits. Any
// other ID can't name an area, so it is not found without asking the store.
func ValidAreaID(id string) bool {
	if len(id) != AreaIDLength {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
