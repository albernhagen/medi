package places

import (
	"slices"
	"strings"

	"medi/internal/officialplaces"
)

// MaxOfficialResults is the most official places one answer holds, so the map always has room for some.
const MaxOfficialResults = 5

// merge puts the official places first, then the map's results that aren't one of them, at most limit in all.
func merge(official []officialplaces.Place, found []Place, limit int) []Place {
	merged := make([]Place, 0, limit)
	for _, p := range official {
		merged = append(merged, Place{
			Name: p.Name, Kind: p.Kind, Region: officialRegion(p), Latitude: p.Latitude, Longitude: p.Longitude,
			Official: true, PlaceID: p.ID,
		})
	}
	for _, f := range found {
		if len(merged) == limit {
			break
		}
		if !slices.ContainsFunc(official, func(p officialplaces.Place) bool { return p.Is(f.Name, f.Kind, f.Latitude, f.Longitude) }) {
			merged = append(merged, f)
		}
	}
	return merged
}

// officialRegion is the mountain region, the state or province and the country, such as "San Juans, Colorado,
// United States".
func officialRegion(p officialplaces.Place) string {
	country := map[string]string{"US": "United States", "CA": "Canada"}[p.Country]
	return strings.Join([]string{p.Region, p.State, country}, ", ")
}
