package officialplaces

import (
	"cmp"
	"slices"
	"strings"

	"medi/internal/placeregistry"
)

// How well a typed text matches a name, best first.
const (
	matchWhole = iota
	matchStart
	matchWords
	matchWordStarts
	matchNone
)

// Search returns at most limit places with a name, official or other, that matches what a user typed (MEDI-844,
// ADR-0940). The whole name comes first, then names that start with the text, then names that hold its words
// together, then names where each typed word starts a word. The official name goes before another name that
// matches as well, and after that the file's order holds. Case and punctuation don't count, and "Mt." is "Mount".
func (l *List) Search(query string, limit int) []Place {
	query = withoutApostrophes(query)
	// "st" is "Saint" to one reader and the start of "Stevens" to another, so both are tried.
	queries := []string{strings.Join(plainWords(query), " "), words(query)}
	if queries[0] == "" {
		return nil
	}
	type match struct {
		place Place
		rank  int
	}
	var found []match
	for _, p := range l.places {
		best := 2 * matchNone
		for i, name := range append([]string{p.Name}, p.AlsoCalled...) {
			name = words(withoutApostrophes(name))
			for _, q := range queries {
				best = min(best, 2*nameMatch(name, q)+min(i, 1))
			}
		}
		if best < 2*matchNone {
			found = append(found, match{p, best})
		}
	}
	slices.SortStableFunc(found, func(a, b match) int { return cmp.Compare(a.rank, b.rank) })
	places := []Place{}
	for _, m := range found[:min(len(found), limit)] {
		places = append(places, m.place)
	}
	return places
}

// nameMatch compares two texts that words or plainWords has made plain.
func nameMatch(name, query string) int {
	switch {
	case name == query:
		return matchWhole
	case strings.HasPrefix(name, query):
		return matchStart
	case strings.Contains(" "+name+" ", " "+query+" "):
		return matchWords
	}
	for _, typed := range strings.Fields(query) {
		if !strings.Contains(" "+name, " "+typed) {
			return matchNone
		}
	}
	return matchWordStarts
}

// withoutApostrophes makes "King's Peak" "Kings Peak", as the list writes it.
func withoutApostrophes(name string) string {
	return strings.NewReplacer("'", "", "’", "").Replace(name)
}

// Is reports whether a place found on the map is this one: within MatchMiles, and by one of this place's names.
// It must be the whole name, because "Red Mountain Pass Trailhead" is somewhere else. Only a ski area may have
// more words, as in "Alta Ski Area" for Alta, when the map calls it a ski area too.
func (p Place) Is(name, kind string, latitude, longitude float64) bool {
	if placeregistry.DistanceMiles(p.Latitude, p.Longitude, latitude, longitude) > MatchMiles {
		return false
	}
	skiArea := p.Kind == placeregistry.KindSkiArea && kind == placeregistry.KindSkiArea
	name = withoutApostrophes(name)
	return slices.ContainsFunc(append([]string{p.Name}, p.AlsoCalled...), func(own string) bool {
		own = withoutApostrophes(own)
		return SameWholeName(own, name) || (skiArea && sameName(own, name))
	})
}
