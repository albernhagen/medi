package officialplaces

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"medi/internal/placeregistry"
)

const (
	// MaxElevationDifferenceFeet is how far an entry's elevation may be from the looked-up one.
	MaxElevationDifferenceFeet = 300.0
	// MatchMiles is how close to an entry's point a feature with its name must be.
	MatchMiles = 1.0
	// maxReasonRunes caps the outside text in a reason: a provider's error can hold a whole page.
	maxReasonRunes = 400
)

// Spot is what the location and elevation lookups say about a point.
type Spot struct {
	// Name is what the map calls the point: at a pass often the road.
	Name          string
	ElevationFeet float64
	// ElevationSource is where the elevation came from, such as "usgs".
	ElevationSource string
}

// Feature is a named thing on the map.
type Feature struct {
	Name                string
	Latitude, Longitude float64
}

// Lookups is the port for the live lookups an entry is checked against. cmd/officialplaces adapts Medi's
// location lookup and place search to it.
type Lookups interface {
	// Spot looks up the elevation and the map's name of a point.
	Spot(latitude, longitude float64) (Spot, error)
	// Near returns the named peaks, passes and ski areas within miles of a point.
	Near(latitude, longitude, miles float64) ([]Feature, error)
	// Search returns the features, of any kind, that best match a name.
	Search(query string) ([]Feature, error)
}

// Check compares one place with the live lookups and returns a reason for each thing that doesn't match or
// could not be looked up; none means it passed. It makes at most one call of each lookup.
func Check(p Place, lookups Lookups) []string {
	var reasons []string
	spot, err := lookups.Spot(p.Latitude, p.Longitude)
	switch {
	case err != nil:
		reasons = append(reasons, "the location and elevation lookup failed: "+oneLine(err.Error()))
	case !validElevation(spot.ElevationFeet):
		reasons = append(reasons, fmt.Sprintf("the elevation lookup (%s) has no usable elevation here: %.0f ft", spot.ElevationSource, spot.ElevationFeet))
	case math.Abs(spot.ElevationFeet-p.ElevationFeet) > MaxElevationDifferenceFeet:
		reasons = append(reasons, fmt.Sprintf("the file says %.0f ft, the elevation lookup (%s) says %.0f ft", p.ElevationFeet, spot.ElevationSource, spot.ElevationFeet))
	}

	found, err := lookups.Near(p.Latitude, p.Longitude, MatchMiles)
	if err == nil && !matches(p, found) {
		// Near knows only peaks, passes and ski areas, and OpenStreetMap may file the place as something else.
		found, err = lookups.Search(p.Name + ", " + p.State)
	}
	if err != nil {
		return append(reasons, "the name lookup failed: "+oneLine(err.Error()))
	}
	if !matches(p, found) {
		reason := fmt.Sprintf("no feature called %q is within %g mile of the point", append([]string{p.Name}, p.AlsoCalled...), MatchMiles)
		if spot.Name != "" {
			reason += fmt.Sprintf("; the map calls the point %q", oneLine(spot.Name))
		}
		reasons = append(reasons, reason)
	}
	return reasons
}

// matches reports whether a feature within MatchMiles of the place has one of its names.
func matches(p Place, found []Feature) bool {
	return slices.ContainsFunc(found, func(f Feature) bool {
		return placeregistry.DistanceMiles(p.Latitude, p.Longitude, f.Latitude, f.Longitude) <= MatchMiles &&
			(sameName(p.Name, f.Name) || slices.ContainsFunc(p.AlsoCalled, func(n string) bool { return sameName(n, f.Name) }))
	})
}

// sameName reports whether a feature's name holds the wanted name's words, together and in order: "Alta Ski
// Area" is "Alta", and "Red Mountain No 3" is not "Red Mountain Pass". Case and punctuation don't count, and
// "Mt." is "Mount".
func sameName(want, feature string) bool {
	want, feature = words(want), words(feature)
	return want != "" && strings.Contains(" "+feature+" ", " "+want+" ")
}

// plainWords are a name's words in small letters, without punctuation.
func plainWords(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// words is a name as names are compared: its plain words, with "Mt." as "mount" and "St." as "saint".
func words(name string) string {
	fields := plainWords(name)
	for i, w := range fields {
		switch w {
		case "mt":
			fields[i] = "mount"
		case "st":
			fields[i] = "saint"
		}
	}
	return strings.Join(fields, " ")
}

// oneLine makes outside text safe for one line of a report: no control characters, and at most maxReasonRunes.
func oneLine(text string) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if runes := []rune(text); len(runes) > maxReasonRunes {
		return string(runes[:maxReasonRunes]) + "..."
	}
	return text
}
