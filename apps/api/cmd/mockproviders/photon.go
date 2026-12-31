package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// photon is the place search, by name (/api/) and round a point (/reverse).
func (a *answers) photon(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	var found []place
	switch r.URL.Path {
	case "/api/", "/api":
		words := strings.Fields(strings.ToLower(q.Get("q")))
		if len(words) == 0 {
			return badRequest(w, "q is empty")
		}
		for _, p := range places {
			text := strings.ToLower(p.name + " " + p.state)
			if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
				found = append(found, p)
			}
		}
	case "/reverse":
		lat, lon, ok := queryPoint(r, "lat", "lon")
		kilometres, err := strconv.ParseFloat(q.Get("radius"), 64)
		if !ok || err != nil {
			return badRequest(w, "lat, lon and radius are numbers")
		}
		away := func(p place) float64 { return miles(lat, lon, p.lat, p.lon) }
		for _, p := range places {
			if away(p) <= kilometres/1.609344 && hasTag(p, q) {
				found = append(found, p)
			}
		}
		slices.SortStableFunc(found, func(x, y place) int { return int((away(x) - away(y)) * 1000) })
	default:
		return false
	}
	if limit, err := strconv.Atoi(q.Get("limit")); err == nil && limit >= 0 {
		found = found[:min(limit, len(found))]
	}
	features := []any{}
	for _, p := range found {
		features = append(features, map[string]any{
			"type":     "Feature",
			"geometry": map[string]any{"type": "Point", "coordinates": []float64{p.lon, p.lat}},
			"properties": map[string]any{
				"name": p.name, "osm_key": p.osmKey, "osm_value": p.osmValue, "county": p.county, "state": p.state,
				"country": countryNames[p.country], "countrycode": strings.ToUpper(p.country),
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
	return true
}

// hasTag reports whether p has one of the osm_tag values, "key" or "key:value". No osm_tag means any place.
func hasTag(p place, q url.Values) bool {
	tags := q["osm_tag"]
	return len(tags) == 0 || slices.Contains(tags, p.osmKey) || slices.Contains(tags, p.osmKey+":"+p.osmValue)
}
