// Package places finds places in the US and Canada by name, for the search box that replaces the latitude
// and longitude fields (MEDI-283, ADR-0114), and the named peaks, passes and ski areas round a point, for
// the forecast page (MEDI-306, ADR-0206). It owns the Provider port; the Photon adapter in
// internal/providers/photon implements it. Search puts the official places that match, from
// internal/officialplaces, before the provider's (MEDI-844, ADR-0940).
package places

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"medi/internal/officialplaces"
	"medi/internal/ttlcache"
)

const (
	// MinQueryLength and MaxQueryLength bound the query, in characters, after spaces are collapsed.
	MinQueryLength = 2
	MaxQueryLength = 80
	// MaxResults is the most places one answer holds.
	MaxResults = 8
	// ProviderLimit is how many candidates the provider is asked for. More than MaxResults, because
	// places outside the US and Canada and doubles of official places are dropped, and streets and shops
	// are ranked last.
	ProviderLimit = 20

	// CacheTTL is how long an answer for one normalised query is reused.
	CacheTTL = 24 * time.Hour
	// failureTTL is how long a provider failure is remembered, so a provider that is down is not asked on
	// every keystroke.
	failureTTL = 30 * time.Second
	// MaxCachedQueries bounds the cache. Each entry is at most ProviderLimit places.
	MaxCachedQueries = 1000
	// MaxProviderCallsPerDay caps Search's outside calls of one API process in a UTC day, across every
	// user. Nearby has its own cap, MaxNearbyCallsPerDay, so opening forecasts can't stop Search. The provider is a free public service with a fair-use rule, so many users, or one user varying the
	// text, must not be able to get Medi blocked. About ten users searching as they type stay far below it.
	MaxProviderCallsPerDay = 2000
)

// Kinds, in plain words.
const (
	KindPeak      = "peak"
	KindPass      = "pass"
	KindTown      = "town"
	KindSkiArea   = "ski area"
	KindTrailhead = "trailhead"
	KindLake      = "lake"
	KindOther     = "other"
)

var (
	// ErrInvalidQuery means the query is too short, too long or not text. No outside call is made.
	ErrInvalidQuery = fmt.Errorf("q must be %d to %d characters", MinQueryLength, MaxQueryLength)
	// ErrUnavailable means the search provider failed or timed out, or the day's outside calls are spent.
	ErrUnavailable = errors.New("place search is unavailable")
	errDailyCap    = errors.New("the day's place search calls are spent")
)

// Candidate is one place as the provider found it, before Medi filters and ranks it. The adapter fills
// it from the provider's answer; every field is untrusted text or a number.
type Candidate struct {
	Name string
	// OSMKey and OSMValue are the OpenStreetMap tag that describes the place, such as natural and peak.
	OSMKey   string
	OSMValue string
	County   string
	State    string
	Country  string
	// CountryCode is the two-letter ISO code, such as US.
	CountryCode string
	Latitude    float64
	Longitude   float64
}

// Provider searches places by name. photon.Client implements it.
type Provider interface {
	// Search returns up to limit candidates for query, most relevant first.
	Search(query string, limit int) ([]Candidate, error)
	// Near returns up to limit named peaks, passes and ski areas within miles of a point, nearest first.
	Near(latitude, longitude, miles float64, limit int) ([]Candidate, error)
}

// Place is one search answer.
type Place struct {
	Name string
	// Kind is one of the Kind constants.
	Kind string
	// Region is the county or district, state or province, and country, comma separated; empty for a
	// point typed as coordinates. An official place has its mountain region in place of the county.
	Region    string
	Latitude  float64
	Longitude float64
	// Official is true for a place on Medi's checked list, and PlaceID is then its ID there.
	Official bool
	PlaceID  string
}

// Service finds places by name.
type Service struct {
	provider Provider
	now      func() time.Time
	cache    *ttlcache.Cache[[]Place]
	// elevations may be nil: every nearby place then has an unknown elevation.
	elevations ElevationProvider
	nearby     *ttlcache.Cache[[]NearbyPlace]
	// official may be nil: Search then answers the provider's places only.
	official *officialplaces.List

	searchCalls    dailyCap
	nearbyCalls    dailyCap
	elevationCalls dailyCap
}

// dailyCap allows at most limit calls in a UTC day. It is safe for concurrent use.
type dailyCap struct {
	limit int

	mu    sync.Mutex
	day   string
	calls int
}

// spend counts one outside call against the UTC day's cap and reports whether it may be made.
func (d *dailyCap) spend(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != d.day {
		d.day, d.calls = day, 0
	}
	if d.calls >= d.limit {
		return false
	}
	d.calls++
	return true
}

// NewService returns a service that asks provider and caches each normalised query for CacheTTL.
// elevations gives the nearby places their heights, and official is the list Search puts first; each may be nil.
func NewService(provider Provider, elevations ElevationProvider, official *officialplaces.List, now func() time.Time) *Service {
	return &Service{
		provider: provider, elevations: elevations, official: official, now: now,
		cache:  ttlcache.New[[]Place](MaxCachedQueries),
		nearby: ttlcache.New[[]NearbyPlace](MaxCachedQueries),

		searchCalls:    dailyCap{limit: MaxProviderCallsPerDay},
		nearbyCalls:    dailyCap{limit: MaxNearbyCallsPerDay},
		elevationCalls: dailyCap{limit: MaxElevationCallsPerDay},
	}
}

// Search returns at most limit places, and never more than MaxResults, for query: the official places that
// match, at most MaxOfficialResults, then the provider's without doubles of those. A limit below 1 means
// MaxResults. It returns ErrInvalidQuery for a query out of bounds. When the provider failed or
// MaxProviderCallsPerDay is spent it returns ErrUnavailable together with the official places, maybe none. A
// query that reads as a latitude and longitude answers that one point without an outside call; that point is
// not checked against the US and Canada, because the forecast routes decide what they cover.
func (s *Service) Search(query string, limit int) ([]Place, error) {
	return s.search(query, limit, s.official)
}

// SearchMap is Search without the official places: at most MaxResults of the provider's, and none left out as a
// double. Claude's save_area reads it to see every place that has the exact name it was given.
func (s *Service) SearchMap(query string) ([]Place, error) {
	return s.search(query, MaxResults, nil)
}

func (s *Service) search(query string, limit int, official *officialplaces.List) ([]Place, error) {
	if limit < 1 || limit > MaxResults {
		limit = MaxResults
	}
	q, err := Normalise(query)
	if err != nil {
		return nil, err
	}
	if p, ok := parsePoint(q); ok {
		return []Place{p}, nil
	}
	found, err := s.cache.Load(q, s.now(), func() ([]Place, error) {
		if !s.searchCalls.spend(s.now()) {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, errDailyCap)
		}
		candidates, err := s.provider.Search(q, ProviderLimit)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return rank(candidates), nil
	}, func(_ []Place, err error) time.Duration {
		if err != nil {
			return failureTTL
		}
		return CacheTTL
	})
	var listed []officialplaces.Place
	if official != nil {
		listed = official.Search(q, min(limit, MaxOfficialResults))
	}
	// On an error found is empty. merge makes a new slice, so a caller can't change the cached answer.
	return merge(listed, found, limit), err
}

// Normalise lowercases query and collapses its spaces, so "Red  Mountain" and "red mountain" share one
// cache entry and one outside call. It returns ErrInvalidQuery when the result is out of bounds.
func Normalise(query string) (string, error) {
	if !utf8.ValidString(query) {
		return "", ErrInvalidQuery
	}
	q := strings.Join(strings.Fields(strings.ToLower(query)), " ")
	if n := utf8.RuneCountInString(q); n < MinQueryLength || n > MaxQueryLength {
		return "", ErrInvalidQuery
	}
	return q, nil
}

// pointPattern is two decimal numbers separated by a comma, spaces or both, such as "39.1, -107.6".
var pointPattern = regexp.MustCompile(`^([-+]?\d{1,3}(?:\.\d+)?)\s*[,\s]\s*([-+]?\d{1,3}(?:\.\d+)?)$`)

// parsePoint reads q as latitude then longitude. Numbers out of range are not a point; they are searched
// as text.
func parsePoint(q string) (Place, bool) {
	m := pointPattern.FindStringSubmatch(q)
	if m == nil {
		return Place{}, false
	}
	lat, err1 := strconv.ParseFloat(m[1], 64)
	lon, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return Place{}, false
	}
	return Place{
		Name:      strconv.FormatFloat(lat, 'f', -1, 64) + ", " + strconv.FormatFloat(lon, 'f', -1, 64),
		Kind:      KindOther,
		Latitude:  lat,
		Longitude: lon,
	}, true
}

// rank keeps the named candidates in the US and Canada with usable coordinates, and orders them by tier:
// peaks, passes, ski areas, towns, trailheads and lakes first, then other places, then streets and shops.
// Within a tier the provider's order is kept. At most ProviderLimit come back.
func rank(candidates []Candidate) []Place {
	type ranked struct {
		place Place
		tier  int
	}
	var kept []ranked
	for _, c := range candidates {
		name := strings.TrimSpace(c.Name)
		if name == "" || !isCovered(c.CountryCode) || !validCoordinates(c.Latitude, c.Longitude) {
			continue
		}
		kind := KindOf(c.OSMKey, c.OSMValue)
		tier := 0
		switch {
		case kind != KindOther:
		case isStreetOrShop(c.OSMKey):
			tier = 2
		default:
			tier = 1
		}
		kept = append(kept, ranked{tier: tier, place: Place{
			Name:      name,
			Kind:      kind,
			Region:    region(c),
			Latitude:  c.Latitude,
			Longitude: c.Longitude,
		}})
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].tier < kept[j].tier })
	kept = kept[:min(len(kept), ProviderLimit)]
	places := make([]Place, 0, len(kept))
	for _, r := range kept {
		places = append(places, r.place)
	}
	return places
}

// KindOf names an OpenStreetMap tag in plain words.
func KindOf(key, value string) string {
	switch key {
	case "natural":
		switch value {
		case "peak", "volcano", "hill":
			return KindPeak
		case "saddle":
			return KindPass
		case "water":
			return KindLake
		}
	case "mountain_pass":
		return KindPass
	case "highway":
		if value == "trailhead" {
			return KindTrailhead
		}
	case "water":
		if value == "lake" || value == "reservoir" || value == "pond" {
			return KindLake
		}
	case "landuse":
		if value == "winter_sports" {
			return KindSkiArea
		}
		if value == "reservoir" {
			return KindLake
		}
	case "leisure":
		if value == "ski_resort" {
			return KindSkiArea
		}
	case "place":
		switch value {
		case "city", "town", "village", "hamlet", "municipality":
			return KindTown
		}
	}
	return KindOther
}

// isStreetOrShop is true for the tags ranked last: roads (a trailhead is named before this is asked),
// shops and other businesses and buildings.
func isStreetOrShop(key string) bool {
	switch key {
	case "highway", "shop", "amenity", "building", "office", "craft":
		return true
	}
	return false
}

// region joins the county or district, state or province, and country, leaving out empty parts.
func region(c Candidate) string {
	var parts []string
	for _, p := range []string{c.County, c.State, c.Country} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// isCovered is true for the US and Canada, the only countries Medi covers.
func isCovered(countryCode string) bool {
	return strings.EqualFold(countryCode, "us") || strings.EqualFold(countryCode, "ca")
}

func validCoordinates(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}
