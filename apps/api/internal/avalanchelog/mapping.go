package avalanchelog

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What the sources' adapters share: how a stranger's answer becomes a Report's plain values.

// Most bytes kept of a stranger's texts.
const (
	MaxTextBytes  = 20_000
	MaxTitleBytes = 1_000
	// MaxGivenBytes is the most kept of one avalanche's codes of one kind.
	MaxGivenBytes = 100
)

var validSourceID = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

// ValidSourceID reports whether a source's ID may become part of a document ID and an address.
func ValidSourceID(id string) bool { return validSourceID.MatchString(id) }

// Coordinate reads a latitude or longitude; false when it is not a number within limit.
func Coordinate(s string, limit float64) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil && !math.IsNaN(f) && math.Abs(f) <= limit
}

// CutText trims a stranger's text, gives it plain line breaks and cuts it to at most limit bytes.
func CutText(s string, limit int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// PlainCode is a code in lower case with only its letters, so "Below treeline" and "belowTreeline" match.
func PlainCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		}
		return -1
	}, code)
}
