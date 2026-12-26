// Package areas holds each user's saved areas (MEDI-96, ADR-0067): a named point in the US or
// Canada that the dashboard, and later the summary and the email, are built from. It owns the
// rules (name, point, at most MaxAreas per user) and the Store port; internal/areas/firestoreareas
// keeps the areas in Firestore at users/{uid}/areas/{areaId}. It imports no framework, network or
// other Medi package: the location lookup comes through the Locator port.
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
)

// Area is one saved area.
type Area struct {
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	// PlaceName is the name the location service gave the point.
	PlaceName string
	CreatedAt time.Time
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
	// Delete removes an area, or returns ErrNotFound.
	Delete(ctx context.Context, userID, areaID string) error
}

// Locator looks a point up and returns its place name. It answers ErrInvalidPoint for coordinates
// out of range and ErrNotCovered outside the US and Canada; any other error is a failed lookup.
// cmd/api adapts the cached location service to it.
type Locator interface {
	PlaceName(latitude, longitude float64) (string, error)
}

// Service applies the rules for saved areas.
type Service struct {
	store   Store
	locator Locator
	now     func() time.Time
}

// NewService returns a Service. A nil now means time.Now.
func NewService(store Store, locator Locator, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, locator: locator, now: now}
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
	return list, nil
}

// Get returns the user's area. Another user's area is ErrNotFound, like a missing one.
func (s *Service) Get(ctx context.Context, userID, areaID string) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	return s.store.Get(ctx, userID, areaID)
}

// Create checks the name, refuses a user at the limit, looks the point up (it must be in the US
// or Canada) and saves the area. The limit is checked before the lookup, so a full user spends no
// lookups, and again in the store's transaction.
func (s *Service) Create(ctx context.Context, userID, name string, latitude, longitude float64) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	name, err := NormaliseName(name)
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
	place, err := s.locator.PlaceName(latitude, longitude)
	switch {
	case errors.Is(err, ErrInvalidPoint), errors.Is(err, ErrNotCovered):
		return Area{}, err
	case err != nil:
		return Area{}, fmt.Errorf("%w: %v", ErrLookupFailed, err)
	}
	return s.store.Create(ctx, userID, Area{
		Name:      name,
		Latitude:  latitude,
		Longitude: longitude,
		PlaceName: place,
		// Firestore keeps microseconds, so the answer to a create matches later lists.
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}, MaxAreas)
}

// Rename checks the new name and renames the user's area.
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

// Delete removes the user's area.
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
