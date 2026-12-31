// Package region says which mountain region a county is in, such as the San Juans in southwest Colorado for
// Ouray County (MEDI-775, ADR-0321). Forecasters name ranges, corners of a state, passes and ski areas, never
// counties, so text about them needs this to be matched to an area.
//
// The table is checked in (table.go) and nothing here makes a network call. It covers the mountain counties of
// Colorado, Utah, Wyoming, Idaho, Montana, New Mexico and Washington, and the divisions of British Columbia and
// Alberta that the location lookup names as a county. Its sources, and what is not checked against one, are in
// docs/features/mountain-regions.md. The package knows nothing of who uses it: keep video and email code out.
package region

import (
	"slices"
	"strings"
	"unicode"
)

// Region is one mountain region of a state or province.
type Region struct {
	// Name is what to call it in a sentence, after "the" where it takes one: "San Juans".
	Name string `json:"name"`
	// Corner is its part of the state, such as "southwest Colorado".
	Corner string `json:"corner"`
	// AlsoCalled is other words forecasters use for it. A wide one may stand for several regions: "northern
	// mountains".
	AlsoCalled []string `json:"alsoCalled,omitempty"`
	// Places are well-known passes, ski areas, peaks and towns in its counties or on their border.
	Places []string `json:"places"`
}

// entry is a Region with its counties, as the location lookup writes them but for the word "County".
type entry struct {
	Region
	counties []string
}

// state is one state's or province's regions.
type state struct {
	name    string // as the location lookup writes it
	country string // "US" or "CA"
	regions []entry
}

// Of returns the region a county is in, and the state's other regions in the table's order. ok is false for a
// county that is not in the table. Case and the form of the name don't count: "Ouray" is "Ouray County", and
// "Central Kootenay Regional District" is "Regional District of Central Kootenay".
func Of(county, stateName, country string) (in Region, others []Region, ok bool) {
	want := key(county)
	if want == "" {
		return Region{}, nil, false
	}
	for _, s := range table {
		if !strings.EqualFold(s.name, strings.TrimSpace(stateName)) || !strings.EqualFold(s.country, strings.TrimSpace(country)) {
			continue
		}
		for _, e := range s.regions {
			if slices.ContainsFunc(e.counties, func(c string) bool { return key(c) == want }) {
				in, ok = e.Region, true
			} else {
				others = append(others, e.Region)
			}
		}
	}
	if !ok {
		return Region{}, nil, false
	}
	return in, others, true
}

// Has reports whether the state or province has a region of exactly this name.
func Has(name, stateName, country string) bool {
	return slices.ContainsFunc(table, func(s state) bool {
		return s.name == stateName && s.country == country &&
			slices.ContainsFunc(s.regions, func(e entry) bool { return e.Name == name })
	})
}

// kindWords say what kind of division a county is, not which one.
var kindWords = []string{"county", "regional", "district", "municipal", "municipality", "improvement", "of", "the", "no"}

// key is a county's name in lower case with no punctuation and no kindWords: "Improvement District No. 9" is
// "9", which is one division of Alberta.
func key(county string) string {
	words := strings.FieldsFunc(strings.ToLower(county), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	return strings.Join(slices.DeleteFunc(words, func(w string) bool { return slices.Contains(kindWords, w) }), " ")
}
