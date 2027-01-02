// Package officialplaces is the checked-in list of well-known ski areas, passes, peaks and touring and
// sledding zones, with their official names and points (MEDI-840, ADR-0336). places.yaml is the list, built
// into the binary, and changes only by pull request.
//
// They are the only places Medi offers to every user: a place a user makes is theirs alone (ADR-0355). Nothing in this file makes a network call; check.go holds the rules for comparing an entry with live lookups, behind a
// port.
package officialplaces

import (
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"medi/internal/placeregistry"
	"medi/internal/region"

	"go.yaml.in/yaml/v3"
)

const (
	// DefaultRadiusMiles is how far GET /places/official looks round a point when it isn't told.
	DefaultRadiusMiles = 25.0
	// MaxRadiusMiles is the furthest it may be told to look.
	MaxRadiusMiles = 100.0
	// NearbyMiles is how far GET /places/nearby looks round a point, and MaxNearby the most places it answers.
	NearbyMiles = 1.0
	MaxNearby   = 5
	// MaxPlaces caps the list: every answer without a point holds all of it, and one run of the checking
	// command asks free public services about each entry.
	MaxPlaces = 500
	// maxElevationFeet is just above Denali, the highest place in the US and Canada.
	maxElevationFeet = 20400
)

var (
	// ErrInvalidPoint means the latitude or longitude is out of range or not a number.
	ErrInvalidPoint = placeregistry.ErrInvalidPoint
	// ErrInvalidRadius means the radius is not above 0 and at most MaxRadiusMiles.
	ErrInvalidRadius = fmt.Errorf("radiusMiles must be a number above 0 and at most %g", MaxRadiusMiles)
)

// Place is one official place, as places.yaml holds it.
type Place struct {
	// ID is a slug that ends in the state's code, such as "red-mountain-pass-co". It never changes and is
	// never used again for another place.
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	// AlsoCalled is other names people search by. Empty, never nil, when there are none.
	AlsoCalled []string `yaml:"alsoCalled"`
	// Kind is one of placeregistry's kinds.
	Kind          string  `yaml:"kind"`
	Latitude      float64 `yaml:"latitude"`
	Longitude     float64 `yaml:"longitude"`
	ElevationFeet float64 `yaml:"elevationFeet"`
	// Region is the name of one of the state's regions in internal/region.
	Region string `yaml:"region"`
	// State is the state's or province's full name.
	State string `yaml:"state"`
	// Country is "US" or "CA".
	Country string `yaml:"country"`
}

// Nearby is a place and its distance from the point asked about.
type Nearby struct {
	Place
	DistanceMiles float64
}

// List is a checked list of official places.
type List struct{ places []Place }

//go:embed places.yaml
var file []byte

// Load reads the list built into the binary. It fails when an entry is wrong, which this package's tests stop
// from being merged.
func Load() (*List, error) { return Parse(file) }

// Parse reads and checks a list. Its error has one line for each thing that is wrong, naming the entry.
func Parse(data []byte) (*List, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var places []Place
	if err := dec.Decode(&places); err != nil {
		return nil, fmt.Errorf("the official places file can't be read: %w", err)
	}
	// Decode reads one document, so entries after a "---" would be left out without a word.
	switch err := dec.Decode(new(yaml.Node)); {
	case err == nil:
		return nil, errors.New("the official places file has more than one YAML document: remove the \"---\" line")
	case !errors.Is(err, io.EOF):
		return nil, fmt.Errorf("the official places file can't be read: %w", err)
	}
	if err := validate(places); err != nil {
		return nil, err
	}
	return &List{places: places}, nil
}

// states are the nine states and provinces the list covers, with the code an ID ends in and a box round each,
// a little wide. The box catches a wrong digit or a lost minus sign.
var states = map[string]struct {
	code, country            string
	south, north, west, east float64
}{
	"Colorado":         {"co", "US", 36.9, 41.1, -109.1, -102},
	"Utah":             {"ut", "US", 36.9, 42.1, -114.1, -109},
	"Wyoming":          {"wy", "US", 40.9, 45.1, -111.1, -104},
	"Idaho":            {"id", "US", 41.9, 49.1, -117.3, -111},
	"Montana":          {"mt", "US", 44.3, 49.1, -116.1, -104},
	"New Mexico":       {"nm", "US", 31.3, 37.1, -109.1, -103},
	"Washington":       {"wa", "US", 45.5, 49.1, -124.9, -116.9},
	"British Columbia": {"bc", "CA", 48.2, 60.1, -139.1, -114},
	"Alberta":          {"ab", "CA", 48.9, 60.1, -120.1, -109.9},
}

// ErrUnknownState means the list doesn't cover the state or province.
var ErrUnknownState = fmt.Errorf("the list of well-known places covers only %s", strings.Join(slices.Sorted(maps.Keys(states)), ", "))

var slug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// validate checks every entry and returns all that is wrong with them.
func validate(places []Place) error {
	var errs []error
	if len(places) == 0 || len(places) > MaxPlaces {
		errs = append(errs, fmt.Errorf("the list has %d places, it must have 1 to %d", len(places), MaxPlaces))
	}
	seen := map[string]bool{}
	for i, p := range places {
		entry := p.ID
		if entry == "" {
			entry = fmt.Sprintf("entry %d (%q)", i+1, p.Name)
		}
		wrong := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("%s: %w", entry, fmt.Errorf(format, args...)))
		}
		if !slug.MatchString(p.ID) {
			wrong("the id %q is not lower-case letters, digits and single hyphens", p.ID)
		}
		if seen[p.ID] {
			wrong("the id is there twice")
		}
		seen[p.ID] = true
		if !validName(p.Name) {
			wrong("the name %q is not 1 to %d plain characters", p.Name, placeregistry.MaxNameRunes)
		}
		if p.AlsoCalled == nil {
			wrong("alsoCalled is missing: write [] for none")
		}
		for _, name := range p.AlsoCalled {
			if !validName(name) {
				wrong("the other name %q is not 1 to %d plain characters", name, placeregistry.MaxNameRunes)
			}
		}
		// NormaliseKind turns an empty kind into another: here it must be written out.
		if kind, err := placeregistry.NormaliseKind(p.Kind); err != nil || kind != p.Kind {
			wrong("the kind %q is unknown", p.Kind)
		}
		if !validElevation(p.ElevationFeet) {
			wrong("the elevation %v ft is not above 0 and at most %d", p.ElevationFeet, maxElevationFeet)
		}
		state, ok := states[p.State]
		if !ok {
			wrong("the state %q is not one the list covers", p.State)
			continue
		}
		if p.Country != state.country {
			wrong("the country is %q, for %s it must be %q", p.Country, p.State, state.country)
		}
		if !strings.HasSuffix(p.ID, "-"+state.code) {
			wrong("the id must end in -%s for %s", state.code, p.State)
		}
		if !region.Has(p.Region, p.State, state.country) {
			wrong("the region %q is not one of %s's in internal/region", p.Region, p.State)
		}
		// Written so that a point that is not a number fails too.
		if !(p.Latitude >= state.south && p.Latitude <= state.north && p.Longitude >= state.west && p.Longitude <= state.east) {
			wrong("the point %v, %v is not in %s", p.Latitude, p.Longitude, p.State)
		}
	}
	return errors.Join(errs...)
}

// validName reports a name that placeregistry.NormaliseName keeps as it is.
func validName(name string) bool {
	kept, err := placeregistry.NormaliseName(name)
	return err == nil && kept == name
}

func validElevation(feet float64) bool { return feet > 0 && feet <= maxElevationFeet }

// All returns every place, in the file's order.
func (l *List) All() []Place { return slices.Clone(l.places) }

// ValidRadius reports whether miles is a number above 0 and at most MaxRadiusMiles.
func ValidRadius(miles float64) bool { return miles > 0 && miles <= MaxRadiusMiles }

// InState returns the places in a state or province, by its full name or its two letters, in the file's order.
// Case doesn't count. It returns ErrUnknownState for one the list doesn't cover.
func (l *List) InState(state string) ([]Place, error) {
	state = strings.TrimSpace(state)
	for name, s := range states {
		if strings.EqualFold(state, name) || strings.EqualFold(state, s.code) {
			return slices.DeleteFunc(l.All(), func(p Place) bool { return p.State != name }), nil
		}
	}
	return nil, ErrUnknownState
}

// Near returns the places within miles of a point in a straight line, nearest first. It returns
// ErrInvalidPoint or ErrInvalidRadius for a point or a radius out of range.
func (l *List) Near(latitude, longitude, miles float64) ([]Nearby, error) {
	if !placeregistry.ValidPoint(latitude, longitude) {
		return nil, ErrInvalidPoint
	}
	if !ValidRadius(miles) {
		return nil, ErrInvalidRadius
	}
	var near []Nearby
	for _, p := range l.places {
		if d := placeregistry.DistanceMiles(latitude, longitude, p.Latitude, p.Longitude); d <= miles {
			near = append(near, Nearby{Place: p, DistanceMiles: d})
		}
	}
	slices.SortStableFunc(near, func(a, b Nearby) int { return cmp.Compare(a.DistanceMiles, b.DistanceMiles) })
	return near, nil
}

// Nearby returns the MaxNearby nearest places within NearbyMiles of a point, nearest first, or
// ErrInvalidPoint.
func (l *List) Nearby(latitude, longitude float64) ([]Nearby, error) {
	near, err := l.Near(latitude, longitude, NearbyMiles)
	return near[:min(len(near), MaxNearby)], err
}

// Get returns the place with the ID, or false for none.
func (l *List) Get(id string) (Place, bool) {
	i := slices.IndexFunc(l.places, func(p Place) bool { return p.ID == id })
	if i < 0 {
		return Place{}, false
	}
	return l.places[i], true
}

// samePlaceMiles is how close a point must be to a place to count as it, whatever its name.
const samePlaceMiles = 0.1

// SameWholeName reports whether two names are the same, word for word. Case and punctuation don't count, and
// "Mt." is "Mount".
func SameWholeName(a, b string) bool { return words(a) != "" && words(a) == words(b) }

// ForArea returns the place to save an area on when the user gave its name and point: Named's, else the nearest
// one closer than samePlaceMiles. False means the area is a place of the user's own. The web asks the user
// instead (placeToSave in apps/web/app/areas/add-place.ts, ADR-0387).
func (l *List) ForArea(name string, latitude, longitude float64) (Place, bool) {
	if p, ok := l.Named(name, latitude, longitude); ok {
		return p, true
	}
	// A point out of range is near no place.
	near, _ := l.Near(latitude, longitude, samePlaceMiles)
	if len(near) == 0 || near[0].DistanceMiles >= samePlaceMiles {
		return Place{}, false
	}
	return near[0].Place, true
}

// Named returns the nearest place within MatchMiles of a point whose name, or one of its other names, is the
// name, or false for none. Case and punctuation don't count, and "Mt." is "Mount". Unlike sameName it must be
// the whole name: "Wolf Creek Pass parking" is somewhere of the user's own.
func (l *List) Named(name string, latitude, longitude float64) (Place, bool) {
	// A point out of range is near no place.
	near, _ := l.Near(latitude, longitude, MatchMiles)
	for _, p := range near {
		if SameWholeName(p.Name, name) || slices.ContainsFunc(p.AlsoCalled, func(n string) bool { return SameWholeName(n, name) }) {
			return p.Place, true
		}
	}
	return Place{}, false
}
