// Package placeregistry is the shared list of places (MEDI-347, ADR-0135): one record per named
// point, shared by every user, so two people who save "Red Mountain Pass" share one place. A saved
// area points at a place. A place holds no user ID, and nothing here says who saved it.
//
// The package owns the rules (name, kind, point, the 1-mile nearby search) and the Store port;
// internal/placeregistry/firestoreplaces keeps the places in Firestore at places/{placeId}. It
// imports no framework, network or other Medi package.
package placeregistry

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kinds of place, the same set the place search answers (internal/places).
const (
	KindPeak      = "peak"
	KindPass      = "pass"
	KindSkiArea   = "ski area"
	KindTown      = "town"
	KindTrailhead = "trailhead"
	KindLake      = "lake"
	KindOther     = "other"
)

const (
	// MaxNameRunes is the longest place name, in characters, the same cap as an area's name.
	MaxNameRunes = 60
	// NearbyMiles is how far from a point GET /places/nearby looks.
	NearbyMiles = 1.0
	// MaxNearby is the most places a nearby search answers.
	MaxNearby = 5
	// SamePointMiles is how close a place must be to count as the same point as an area: about a
	// metre, the precision the portal matches saved areas to.
	SamePointMiles = 0.000621
	// IDLength is the length of the IDs the store gives places.
	IDLength = 20
	// earthRadiusMiles is the mean radius of the Earth.
	earthRadiusMiles = 3958.8
	// milesPerDegreeLatitude is close enough for the latitude band the store reads.
	milesPerDegreeLatitude = 69.0
)

var (
	// ErrInvalidName means the name is empty or longer than MaxNameRunes once control characters
	// are stripped and the ends trimmed.
	ErrInvalidName = errors.New("place name must be 1 to 60 characters")
	// ErrInvalidKind means the kind is not one of the kinds above.
	ErrInvalidKind = errors.New("kind must be one of: peak, pass, ski area, town, trailhead, lake, other")
	// ErrInvalidPoint means the latitude or longitude is out of range or not a number.
	ErrInvalidPoint = errors.New("latitude must be between -90 and 90 and longitude between -180 and 180")
	// ErrNotFound means no place has that ID.
	ErrNotFound = errors.New("place not found")
)

// Place is one shared place.
type Place struct {
	ID            string
	Name          string
	Kind          string
	Latitude      float64
	Longitude     float64
	ElevationFeet float64
	CreatedAt     time.Time
}

// Nearby is a place and its distance from the point asked about.
type Nearby struct {
	Place
	DistanceMiles float64
}

// Store is the port for the shared places. Errors other than the ones named mean the store could
// not be read or changed.
type Store interface {
	// Get returns one place, or ErrNotFound.
	Get(ctx context.Context, id string) (Place, error)
	// InLatitudeBand returns the places whose latitude is from minLatitude to maxLatitude, at most
	// limit, in any order.
	InLatitudeBand(ctx context.Context, minLatitude, maxLatitude float64, limit int) ([]Place, error)
	// Create saves a new place, giving it an ID.
	Create(ctx context.Context, place Place) (Place, error)
}

// bandLimit caps the places one nearby search reads. Medi is invite-only, with about 10 users of
// at most 25 areas each, so a 2-mile band of latitude holds far fewer.
const bandLimit = 200

// Service applies the rules for the shared places.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService returns a Service. A nil now means time.Now.
func NewService(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}
}

// NormaliseName strips control characters and the bidirectional marks that can make text read in
// another order, trims the ends and checks the length: 1 to MaxNameRunes characters of valid
// UTF-8. Place names are shown to every signed-in user.
func NormaliseName(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", ErrInvalidName
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || bidiMark(r) {
			return -1
		}
		return r
	}, name))
	if name == "" || utf8.RuneCountInString(name) > MaxNameRunes {
		return "", ErrInvalidName
	}
	return name, nil
}

// bidiMark reports the marks, embeddings, overrides and isolates that change text direction.
func bidiMark(r rune) bool {
	return r == '\u200e' || r == '\u200f' || r == '\u061c' || (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// NormaliseKind checks the kind; an empty kind is KindOther.
func NormaliseKind(kind string) (string, error) {
	switch kind {
	case "":
		return KindOther, nil
	case KindPeak, KindPass, KindSkiArea, KindTown, KindTrailhead, KindLake, KindOther:
		return kind, nil
	}
	return "", ErrInvalidKind
}

// ValidPoint reports whether the latitude and longitude are numbers in range.
func ValidPoint(latitude, longitude float64) bool {
	return latitude >= -90 && latitude <= 90 && longitude >= -180 && longitude <= 180
}

// ValidID reports whether id has the shape of a place ID: IDLength letters and digits. Any other
// ID can't name a place, so it is not found without asking the store.
func ValidID(id string) bool {
	if len(id) != IDLength {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// DistanceMiles is the great-circle distance between two points.
func DistanceMiles(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusMiles * math.Asin(math.Min(1, math.Sqrt(a)))
}

// Get returns one place.
func (s *Service) Get(ctx context.Context, id string) (Place, error) {
	if !ValidID(id) {
		return Place{}, ErrNotFound
	}
	return s.store.Get(ctx, id)
}

// NearbyPlaces returns the places within NearbyMiles of the point, nearest first, at most
// MaxNearby. It reads only the store.
func (s *Service) NearbyPlaces(ctx context.Context, latitude, longitude float64) ([]Nearby, error) {
	return s.within(ctx, latitude, longitude, NearbyMiles, MaxNearby)
}

func (s *Service) within(ctx context.Context, latitude, longitude, miles float64, limit int) ([]Nearby, error) {
	if !ValidPoint(latitude, longitude) {
		return nil, ErrInvalidPoint
	}
	// A little wider than the radius, so rounding never drops a place at the edge.
	band := miles/milesPerDegreeLatitude + 0.0001
	candidates, err := s.store.InLatitudeBand(ctx, latitude-band, latitude+band, bandLimit)
	if err != nil {
		return nil, err
	}
	var near []Nearby
	for _, p := range candidates {
		d := DistanceMiles(latitude, longitude, p.Latitude, p.Longitude)
		if d <= miles {
			near = append(near, Nearby{Place: p, DistanceMiles: d})
		}
	}
	sort.SliceStable(near, func(i, j int) bool {
		if near[i].DistanceMiles != near[j].DistanceMiles {
			return near[i].DistanceMiles < near[j].DistanceMiles
		}
		return near[i].ID < near[j].ID
	})
	if len(near) > limit {
		near = near[:limit]
	}
	return near, nil
}

// Create checks the name, kind and point and saves a new place.
func (s *Service) Create(ctx context.Context, name, kind string, latitude, longitude, elevationFeet float64) (Place, error) {
	name, err := NormaliseName(name)
	if err != nil {
		return Place{}, err
	}
	kind, err = NormaliseKind(kind)
	if err != nil {
		return Place{}, err
	}
	if !ValidPoint(latitude, longitude) {
		return Place{}, ErrInvalidPoint
	}
	return s.store.Create(ctx, Place{
		Name:          name,
		Kind:          kind,
		Latitude:      latitude,
		Longitude:     longitude,
		ElevationFeet: elevationFeet,
		// Firestore keeps microseconds, so the answer to a create matches later reads.
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	})
}

// AtPoint returns the nearest place within SamePointMiles of the point, or creates one with the
// name and elevation given and kind other. Two calls at once for a new point can both create one;
// both places stay valid.
func (s *Service) AtPoint(ctx context.Context, name string, latitude, longitude, elevationFeet float64) (Place, error) {
	same, err := s.within(ctx, latitude, longitude, SamePointMiles, 1)
	if err != nil {
		return Place{}, err
	}
	if len(same) > 0 {
		return same[0].Place, nil
	}
	return s.Create(ctx, name, KindOther, latitude, longitude, elevationFeet)
}
