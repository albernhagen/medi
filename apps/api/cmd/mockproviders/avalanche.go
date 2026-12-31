package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// zoneFiles are the recorded zone maps: real outlines, names and centers. Every rating, text and date is
// made up here.
type zoneFiles struct {
	us    []usZone
	areas json.RawMessage // Avalanche Canada's outlines, as recorded
	// canada are Avalanche Canada's forecast areas, each with its outline.
	canada []canadaArea
	// outside is Avalanche Canada's answer for a point in no area.
	outside json.RawMessage
}

type usZone struct {
	Type       string         `json:"type"`
	ID         int            `json:"id"`
	Properties map[string]any `json:"properties"`
	Geometry   geometry       `json:"geometry"`
}

type canadaArea struct {
	ID     string          `json:"id"`
	URL    string          `json:"url"`
	Slug   string          `json:"slug"`
	Area   json.RawMessage `json:"area"`
	Owner  json.RawMessage `json:"owner"`
	Report struct {
		Title    string `json:"title"`
		Timezone string `json:"timezone"`
	} `json:"report"`
	outline geometry
}

// geometry is a recorded GeoJSON outline, kept as it was.
type geometry struct {
	raw      json.RawMessage
	polygons [][][][]float64
}

func (g geometry) MarshalJSON() ([]byte, error) { return g.raw, nil }

func (g *geometry) UnmarshalJSON(body []byte) error {
	g.raw = append(json.RawMessage(nil), body...)
	var shape struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(body, &shape); err != nil {
		return err
	}
	if shape.Type == "Polygon" {
		g.polygons = make([][][][]float64, 1)
		return json.Unmarshal(shape.Coordinates, &g.polygons[0])
	}
	return json.Unmarshal(shape.Coordinates, &g.polygons)
}

// contains reports whether the point is inside: it crosses the rings, holes included, an odd number of times.
func (g geometry) contains(lat, lon float64) bool {
	for _, polygon := range g.polygons {
		inside := false
		for _, ring := range polygon {
			for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
				x1, y1, x2, y2 := ring[i][0], ring[i][1], ring[j][0], ring[j][1]
				if (y1 > lat) != (y2 > lat) && lon < (x2-x1)*(lat-y1)/(y2-y1)+x1 {
					inside = !inside
				}
			}
		}
		if inside {
			return true
		}
	}
	return false
}

func readZoneFiles(recorded string) (*zoneFiles, error) {
	read := func(name string, into any) error {
		body, err := os.ReadFile(filepath.Join(recorded, "avalanche", "testdata", name))
		if err != nil {
			return err
		}
		return json.Unmarshal(body, into)
	}
	z := &zoneFiles{}
	var us struct {
		Features []usZone `json:"features"`
	}
	var outlines struct {
		Features []struct {
			ID       string   `json:"id"`
			Geometry geometry `json:"geometry"`
		} `json:"features"`
	}
	for _, file := range []struct {
		name string
		into any
	}{
		{"nac_map_layer_response.json", &us},
		{"avcan_areas_response.json", &z.areas},
		{"avcan_products_response.json", &z.canada},
		{"avcan_not_covered_response.json", &z.outside},
	} {
		if err := read(file.name, file.into); err != nil {
			return nil, err
		}
	}
	z.us = us.Features
	if err := json.Unmarshal(z.areas, &outlines); err != nil {
		return nil, err
	}
	for i := range z.canada {
		var area struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(z.canada[i].Area, &area); err != nil {
			return nil, err
		}
		for _, f := range outlines.Features {
			if f.ID == area.ID {
				z.canada[i].outline = f.Geometry
			}
		}
	}
	return z, nil
}

const madeUp = "Made-up forecast for local tests."

// avalancheOrg is the US zone map, and a zone's forecast or warning.
func (a *answers) avalancheOrg(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/v2/public/products/map-layer":
		features := make([]usZone, len(a.zones.us))
		for i, z := range a.zones.us {
			properties := map[string]any{}
			for k, v := range z.Properties {
				properties[k] = v
			}
			// The map's dates are local to the zone, with no offset.
			loc := a.zoneTime(z.Properties["timezone"])
			properties["start_date"] = a.issued(loc).In(loc).Format("2006-01-02T15:04:05")
			properties["end_date"] = a.expires(loc).In(loc).Format("2006-01-02T15:04:05")
			properties["travel_advice"] = madeUp
			z.Properties = properties
			features[i] = z
		}
		writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
		return true
	case "/v2/public/product":
	default:
		return false
	}
	q := r.URL.Query()
	id, _ := strconv.Atoi(q.Get("zone_id"))
	for _, z := range a.zones.us {
		if z.ID == id && z.Properties["center_id"] == q.Get("center_id") {
			writeJSON(w, a.usProduct(z, q.Get("type")))
			return true
		}
	}
	http.Error(w, `{"message":"no such zone"}`, http.StatusNotFound)
	return true
}

// zoneTime is the time zone a recorded area names, or Denver's.
func (a *answers) zoneTime(name any) *time.Location {
	if text, ok := name.(string); ok && text != "" {
		if loc, err := time.LoadLocation(text); err == nil {
			return loc
		}
	}
	return a.denver
}

func (a *answers) usProduct(z usZone, kind string) map[string]any {
	name, _ := z.Properties["name"].(string)
	loc := a.zoneTime(z.Properties["timezone"])
	issued, expires := a.issued(loc), a.expires(loc)
	center := map[string]any{"id": z.Properties["center_id"], "name": z.Properties["center"], "url": z.Properties["center_link"], "state": z.Properties["state"]}
	out := map[string]any{
		"id": 900000 + z.ID, "published_time": issued, "expires_time": expires, "created_at": issued, "updated_at": issued,
		"author": "Made-up forecaster", "product_type": kind, "status": "published", "avalanche_center": center,
		"forecast_zone": []any{map[string]any{"id": z.ID, "name": name, "url": z.Properties["link"], "state": z.Properties["state"], "zone_id": strconv.Itoa(z.ID)}},
	}
	if kind != "forecast" {
		out["bottom_line"] = "<p>" + madeUp + " Avalanche " + kind + " for " + name + ": the storm on days 2 to 4 will make large avalanches likely.</p>"
		return out
	}
	level, _ := z.Properties["danger_level"].(float64)
	if level < 1 {
		// A center that rates nothing publishes a summary, with text and no ratings.
		out["product_type"] = "summary"
		out["bottom_line"] = "<p>" + madeUp + " " + name + " has no danger rating.</p>"
		return out
	}
	upper := int(level)
	out["bottom_line"] = "<p>" + madeUp + " " + name + ": wind slabs near ridges, and a weak layer on shaded slopes. Danger rises with the storm on days 2 to 4.</p>"
	out["hazard_discussion"] = "<p>Made-up discussion. Older snow near the ground is weak on north and east slopes. South slopes are quiet until the storm.</p>"
	// Below treeline stays at most Moderate, so the conditions summary has somewhere to suggest.
	lower := min(2, upper)
	out["danger"] = []any{
		map[string]any{"upper": upper, "middle": max(lower, upper-1), "lower": lower, "valid_day": "current"},
		map[string]any{"upper": min(4, upper+1), "middle": upper, "lower": lower, "valid_day": "tomorrow"},
	}
	out["forecast_avalanche_problems"] = []any{
		map[string]any{"id": 1, "rank": 1, "name": "Persistent Slab", "likelihood": "possible", "size": []string{"1.5", "2.5"},
			"location":   []string{"north upper", "northeast upper", "east upper", "north middle", "northeast middle"},
			"discussion": "<p>Made-up problem: a weak layer near the ground on shaded slopes.</p>", "problem_description": "A slab over an old weak layer."},
		map[string]any{"id": 2, "rank": 2, "name": "Wind Slab", "likelihood": "likely", "size": []string{"1.0", "2.0"},
			"location":   []string{"northeast upper", "east upper", "southeast upper"},
			"discussion": "<p>Made-up problem: fresh drifts below ridges.</p>", "problem_description": "A slab formed by wind."},
	}
	return out
}

// avalancheCanada is the areas, the forecasts by area or point, and the public reports.
func (a *answers) avalancheCanada(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/forecasts/en/areas":
		writeJSON(w, a.zones.areas)
	case "/forecasts/en/products":
		products := make([]any, len(a.zones.canada))
		for i, area := range a.zones.canada {
			products[i] = a.canadaProduct(area)
		}
		writeJSON(w, products)
	case "/forecasts/en/products/point":
		lat, lon, ok := queryPoint(r, "lat", "long")
		if !ok {
			return badRequest(w, "lat and long are a latitude and longitude")
		}
		for _, area := range a.zones.canada {
			if area.outline.contains(lat, lon) {
				writeJSON(w, a.canadaProduct(area))
				return true
			}
		}
		writeJSON(w, a.zones.outside)
	case "/min/submissions":
		from, err := time.Parse(time.DateOnly, r.URL.Query().Get("fromdate"))
		if err != nil {
			return badRequest(w, "fromdate is YYYY-MM-DD")
		}
		writeJSON(w, map[string]any{"items": a.publicReports(from)})
	default:
		return false
	}
	return true
}

func coded(value, display string) map[string]string {
	return map[string]string{"value": value, "display": display}
}

func (a *answers) canadaProduct(area canadaArea) map[string]any {
	loc := a.zoneTime(area.Report.Timezone)
	now := a.now().In(loc)
	band := func(name, value, display string) map[string]any {
		return map[string]any{"display": name, "rating": coded(value, display)}
	}
	ratings := []any{}
	for i, alpine := range [][2]string{{"considerable", "3 - Considerable"}, {"high", "4 - High"}, {"high", "4 - High"}} {
		// Noon on the day in the area's own zone.
		day := time.Date(now.Year(), now.Month(), now.Day()+i, 12, 0, 0, 0, loc)
		ratings = append(ratings, map[string]any{
			"date": map[string]any{"value": day.UTC(), "display": day.Weekday().String()},
			"ratings": map[string]any{
				"alp": band("Alpine", alpine[0], alpine[1]),
				"tln": band("Treeline", "considerable", "3 - Considerable"),
				"btl": band("Below Treeline", "moderate", "2 - Moderate"),
			},
		})
	}
	section := func(value, display, text string) map[string]any {
		return map[string]any{"type": coded(value, display), "content": "<p>" + text + "</p>"}
	}
	return map[string]any{
		"id": area.ID, "url": area.URL, "slug": area.Slug, "type": "avalancheforecast", "area": area.Area, "owner": area.Owner,
		"notifications": []any{map[string]string{"type": "info", "content": "<p>" + madeUp + "</p>"}},
		"report": map[string]any{
			"id": area.ID, "title": area.Report.Title, "forecaster": "Made-up forecaster", "timezone": area.Report.Timezone,
			"dateIssued": a.issued(loc), "validUntil": a.expires(loc),
			"highlights":    "<p>" + madeUp + " Fresh wind slabs near ridges. Danger rises with the storm on days 2 to 4.</p>",
			"confidence":    map[string]any{"rating": coded("moderate", "Moderate")},
			"dangerRatings": ratings,
			"summaries": []any{
				section("avalanche-summary", "Avalanche Summary", "Made up: a few small wind slabs ran yesterday."),
				section("snowpack-summary", "Snowpack Summary", "Made up: 20 cm of new snow over a crust."),
				section("weather-summary", "Weather Summary", "Made up: a storm arrives on day 2."),
			},
			"problems": []any{map[string]any{
				"type": coded("windslab", "Wind Slab"), "comment": "<p>Made-up problem: fresh drifts below ridges.</p>",
				"data": map[string]any{
					"elevations":       []any{coded("alp", "Alpine"), coded("tln", "Treeline")},
					"aspects":          []any{coded("n", "N"), coded("ne", "NE"), coded("e", "E")},
					"aspectElevations": []string{"n_alp", "ne_alp", "e_alp", "ne_tln"},
					"likelihood":       coded("likely", "Likely"),
					"expectedSize":     map[string]string{"min": "1.0", "max": "2.5"},
				},
			}},
			"terrainAndTravelAdvice": []string{"Made up: watch for fresh drifts near ridges."},
			"message":                "",
		},
	}
}

// publicReports are made-up reports near Rogers Pass and Banff on the last few days.
func (a *answers) publicReports(from time.Time) []any {
	out := []any{}
	for i, report := range []struct {
		daysAgo  int
		title    string
		lat, lon float64
		saw      string
	}{
		{1, "Made-up report: ski tour near the pass", 51.29, -117.51, "yes"},
		{2, "Made-up report: quiet day in the trees", 51.32, -117.56, "no"},
		{3, "Made-up report: windy ridge", 51.09, -115.79, "no"},
	} {
		day := a.now().UTC().AddDate(0, 0, -report.daysAgo)
		if day.Before(from) {
			continue
		}
		item := map[string]any{
			"submissionID": "mock-" + strconv.Itoa(i+1), "title": report.title, "date": day.Format(time.DateOnly),
			"submissionDatetime": day.Format(time.RFC3339), "activities": []string{"skiing"}, "region": "Made-up region",
			"location": map[string]float64{"latitude": report.lat, "longitude": report.lon}, "sawAvalanche": report.saw,
			"instability": []string{"whumpfing"}, "comments": "Made-up text for local tests.",
		}
		if report.saw == "yes" {
			item["avalanches"] = []any{map[string]any{"startedBy": []string{"natural"}, "aspect": []string{"N", "NE"},
				"elevation": "treeline", "size": "1.5", "problem": "windSlab"}}
		}
		out = append(out, item)
	}
	return out
}

// caicRegions are two made-up boxes over Colorado's mountains.
var caicRegions = []struct {
	id, name                 string
	west, south, east, north float64
}{
	{"mock-south", "Southern Mountains", -109, 36.99, -105, 38.6},
	{"mock-north", "Northern Mountains", -109, 38.6, -104.9, 41},
}

// caic is Colorado's site: robots.txt, which allows the pages, and the Regional Discussions with their areas.
func (a *answers) caic(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/robots.txt":
		_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
		return true
	case "/avid/products/all":
		products := []any{}
		for _, region := range caicRegions {
			products = append(products, map[string]any{
				"id": region.id + "-discussion", "type": "regionaldiscussion", "areaId": region.id,
				"issueDateTime": a.issued(a.denver), "expiryDateTime": a.expires(a.denver), "publicTitle": region.name + " Regional Discussion",
				"message": "<p>Made-up regional discussion for local tests. " + strings.Repeat("A weak layer near the ground is slowly gaining strength. ", 3) + "</p>",
			})
		}
		writeJSON(w, products)
		return true
	case "/avid/products/all/area":
		features := []any{}
		for _, b := range caicRegions {
			features = append(features, map[string]any{"type": "Feature", "id": b.id, "properties": map[string]string{"id": b.id},
				"geometry": box(b.west, b.south, b.east, b.north)})
		}
		writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
		return true
	}
	return false
}

// box is a GeoJSON rectangle.
func box(west, south, east, north float64) map[string]any {
	return map[string]any{"type": "Polygon", "coordinates": [][][2]float64{{{west, south}, {east, south}, {east, north}, {west, north}, {west, south}}}}
}
