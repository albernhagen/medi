// Package placeregistry holds the rules every kind of place shares: its name, its kind, its point, and the
// distance between two points. Until MEDI-842 it also kept a list of the places users saved, which every user
// could see (ADR-0135). Now the only shared places are the official ones (internal/officialplaces), and a
// place a user makes is part of that user's saved area (ADR-0355). It imports no framework, network or other
// Medi package.
package placeregistry

import (
	"errors"
	"math"
	"strings"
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
	// earthRadiusMiles is the mean radius of the Earth.
	earthRadiusMiles = 3958.8
)

var (
	// ErrInvalidName means the name is empty or longer than MaxNameRunes once control characters
	// are stripped and the ends trimmed.
	ErrInvalidName = errors.New("place name must be 1 to 60 characters")
	// ErrInvalidKind means the kind is not one of the kinds above.
	ErrInvalidKind = errors.New("kind must be one of: peak, pass, ski area, town, trailhead, lake, other")
	// ErrInvalidPoint means the latitude or longitude is out of range or not a number.
	ErrInvalidPoint = errors.New("latitude must be between -90 and 90 and longitude between -180 and 180")
)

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

// DistanceMiles is the great-circle distance between two points.
func DistanceMiles(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusMiles * math.Asin(math.Min(1, math.Sqrt(a)))
}
