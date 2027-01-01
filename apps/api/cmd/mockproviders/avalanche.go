package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/providers/avcan"
)

// warningZone is the one avalanche.org zone with an avalanche warning and High danger: Snoqualmie Pass. Every
// other zone is Considerable with no warning.
const warningZone = 1653

// zoneDanger is a zone's made-up danger, from its ID alone.
func zoneDanger(id int) (level int, name, color string, warning any) {
	if id == warningZone {
		return 4, "high", "#e32321", "warning"
	}
	return 3, "considerable", "#ff9933", nil
}

const travelAdvice = "Made up for testing: careful snowpack evaluation and conservative decisions are essential."

// zoneMap is avalanche.org's map layer: the recorded outlines, names and links, with made-up danger. Nothing
// recorded about a zone's danger is read, so none of it can show as if it were current.
func (p *proxy) zoneMap(w http.ResponseWriter, _ *http.Request) {
	features := make([]map[string]any, 0, len(p.recorded.zones))
	for _, z := range p.recorded.zones {
		at := issued(p.now(), zoneOf(z.Properties.Timezone))
		level, danger, color, warning := zoneDanger(z.ID)
		features = append(features, map[string]any{
			"type": "Feature", "id": z.ID, "geometry": z.Geometry,
			"properties": map[string]any{
				"name": z.Properties.Name, "center": z.Properties.Center, "center_link": z.Properties.CenterLink,
				"center_id": z.Properties.CenterID, "timezone": z.Properties.Timezone, "state": z.Properties.State,
				"link": z.Properties.Link, "travel_advice": travelAdvice,
				"danger_level": level, "danger": danger, "color": color, "off_season": false,
				"warning": map[string]any{"product": warning},
				"stroke":  "#484848", "font_color": "#ffffff", "fillOpacity": 0.5, "fillIncrement": 0.1,
				// Local times with no offset, as avalanche.org sends them.
				"start_date": at.Format("2006-01-02T15:04:05"),
				"end_date":   at.Add(forecastLife).Format("2006-01-02T15:04:05"),
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
}

func (p *proxy) zoneByID(id int) (zone, bool) {
	for _, z := range p.recorded.zones {
		if z.ID == id {
			return z, true
		}
	}
	return zone{}, false
}

// centerProduct is a zone's forecast or warning, as /v2/public/product gives it.
func (p *proxy) centerProduct(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, err := strconv.Atoi(q.Get("zone_id"))
	if err != nil {
		badRequest(w, err)
		return
	}
	z, ok := p.zoneByID(id)
	if !ok || z.Properties.CenterID != q.Get("center_id") {
		http.NotFound(w, r)
		return
	}
	switch kind := q.Get("type"); kind {
	case "forecast":
		writeJSON(w, p.centerForecast(z))
	case "warning", "watch", "special":
		at := issued(p.now(), zoneOf(z.Properties.Timezone))
		if _, _, _, product := zoneDanger(z.ID); product != kind {
			// No such product for the zone.
			writeJSON(w, map[string]any{"id": nil})
			return
		}
		writeJSON(w, map[string]any{
			"id": productID(z, at) + 1, "product_type": kind, "status": "published",
			"published_time": at.UTC(), "expires_time": at.Add(forecastLife).UTC(),
			"bottom_line":       "<p>Made-up avalanche warning for testing: heavy snow and wind make very dangerous conditions.</p>",
			"hazard_discussion": "<p>Made up for testing. Stay off slopes steeper than 30 degrees and out from under them.</p>",
		})
	default:
		p.unknown(w, r, "type "+kind)
	}
}

// productIDs is how many product IDs each day has.
const productIDs = 1_000_000

// productID is the ID of a zone's forecast issued at a time: the day, then the zone. The recorded zone IDs are
// far below 100,000. Forecasts come out at 04:00 local time, which is the same date in UTC in every US zone.
func productID(z zone, at time.Time) int { return int(at.Unix()/86400)*productIDs + 2*z.ID }

// centerForecast is the zone's forecast that is in force now.
func (p *proxy) centerForecast(z zone) map[string]any {
	return centerForecastAt(z, issued(p.now(), zoneOf(z.Properties.Timezone)))
}

func centerForecastAt(z zone, at time.Time) map[string]any {
	expires := at.Add(forecastLife)
	level, _, _, _ := zoneDanger(z.ID)
	problem := func(rank, id int, name, likelihood, discussion string, location, size []string) map[string]any {
		return map[string]any{
			"id": 10*productID(z, at) + rank, "forecast_id": productID(z, at), "avalanche_problem_id": id, "rank": rank,
			"name": name, "likelihood": likelihood, "location": location, "size": size,
			"discussion": "<p>" + discussion + "</p>", "problem_description": "", "icon": "", "media": nil,
		}
	}
	return map[string]any{
		"id": productID(z, at), "product_type": "forecast", "status": "published", "author": "Made-up forecaster",
		"published_time": at.UTC(), "expires_time": expires.UTC(), "created_at": at.UTC(), "updated_at": at.UTC(),
		"start_date": at.UTC(), "end_date": expires.UTC(), "danger_rating": level,
		"bottom_line": "<p>Made-up forecast for testing. Fresh wind slabs sit on a weak layer on shaded slopes. " +
			"Choose sheltered, lower-angle terrain.</p>",
		"hazard_discussion": "<p>Made up for testing. The next storm adds weight to the weak layer, so expect danger to rise.</p>",
		"avalanche_center": map[string]any{
			"id": z.Properties.CenterID, "name": z.Properties.Center, "url": z.Properties.CenterLink, "state": z.Properties.State,
		},
		"danger": []map[string]any{
			{"valid_day": "current", "lower": level - 1, "middle": level, "upper": level},
			{"valid_day": "tomorrow", "lower": level - 1, "middle": level, "upper": 4},
		},
		"forecast_zone": []map[string]any{{
			"id": z.ID, "name": z.Properties.Name, "url": z.Properties.Link, "state": z.Properties.State, "zone_id": strconv.Itoa(z.ID),
		}},
		"forecast_avalanche_problems": []map[string]any{
			problem(1, 3, "Wind Slab", "likely", "Made up for testing: wind built slabs below ridges.",
				[]string{"north upper", "northeast upper", "east upper", "north middle", "northeast middle"}, []string{"1.0", "2.0"}),
			problem(2, 4, "Persistent Slab", "possible", "Made up for testing: a weak layer from early season is still there.",
				[]string{"northwest upper", "north upper", "northeast upper", "northwest middle", "north middle", "northeast middle"}, []string{"1.5", "2.5"}),
		},
	}
}

// maxProductDays is the longest range of days one product list covers here.
const maxProductDays = 31

// centerProducts is a center's list of products: a made-up forecast of each of its zones for each day asked for
// that has one by now.
func (p *proxy) centerProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	first, err1 := time.Parse(time.DateOnly, q.Get("date_start"))
	last, err2 := time.Parse(time.DateOnly, q.Get("date_end"))
	if err1 != nil || err2 != nil || last.After(first.AddDate(0, 0, maxProductDays)) {
		p.unknown(w, r, "products without days as YYYY-MM-DD, or for more than 31 days")
		return
	}
	out := []map[string]any{}
	for _, z := range p.recorded.zones {
		if z.Properties.CenterID != q.Get("avalanche_center_id") {
			continue
		}
		loc := zoneOf(z.Properties.Timezone)
		for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
			at := issuedOn(day, loc)
			if at.After(p.now()) {
				break
			}
			product := centerForecastAt(z, at)
			delete(product, "forecast_avalanche_problems") // only the answer by ID has them
			out = append(out, product)
		}
	}
	writeJSON(w, out)
}

func (p *proxy) centerProductByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		badRequest(w, err)
		return
	}
	for _, z := range p.recorded.zones {
		at := issuedOn(time.Unix(int64(id/productIDs)*86400, 0).UTC(), zoneOf(z.Properties.Timezone))
		if productID(z, at) == id && !at.After(p.now()) {
			writeJSON(w, centerForecastAt(z, at))
			return
		}
	}
	http.NotFound(w, r)
}

// issuedOn is when a day's forecast comes out in a zone's time.
func issuedOn(day time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), issueHour, 0, 0, 0, loc)
}

func (p *proxy) canadaAreas(w http.ResponseWriter, _ *http.Request) { writeJSON(w, p.recorded.areas) }

func (p *proxy) canadaProducts(w http.ResponseWriter, _ *http.Request) {
	out := make([]map[string]any, 0, len(p.recorded.products))
	for _, product := range p.recorded.products {
		out = append(out, p.canadaForecast(product))
	}
	writeJSON(w, out)
}

// canadaPoint is the forecast that covers a point, or the blank answer Avalanche Canada gives outside its areas.
func (p *proxy) canadaPoint(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := point(r, "lat", "long")
	if err != nil {
		badRequest(w, err)
		return
	}
	for _, product := range p.recorded.products {
		if p.recorded.outlines[product.Area.ID].Contains(lat, lon) {
			writeJSON(w, p.canadaForecast(product))
			return
		}
	}
	writeJSON(w, map[string]any{
		"id": "", "url": "", "area": map[string]any{"id": ""}, "owner": map[string]any{"value": "", "display": ""},
		"notifications": nil, "report": map[string]any{"title": "", "dateIssued": "", "validUntil": nil},
	})
}

// canadaForecast keeps a recorded forecast's IDs, title and owner, and makes up the rest.
func (p *proxy) canadaForecast(from avcan.PointForecastResponse) map[string]any {
	loc := zoneOf(from.Report.Timezone)
	at := issued(p.now(), loc)
	value := func(v, display string) map[string]any { return map[string]any{"value": v, "display": display} }
	band := func(name, v, display string) map[string]any {
		return map[string]any{"display": name, "rating": value(v, display)}
	}
	var ratings []map[string]any
	for day := range 3 {
		date := at.AddDate(0, 0, day)
		ratings = append(ratings, map[string]any{
			"date": value(date.UTC().Format(time.RFC3339), date.Weekday().String()),
			"ratings": map[string]any{
				"alp": band("Alpine", "considerable", "3 - Considerable"),
				"tln": band("Treeline", "considerable", "3 - Considerable"),
				"btl": band("Below Treeline", "moderate", "2 - Moderate"),
			},
		})
	}
	return map[string]any{
		"id": from.ID, "slug": from.ID, "url": from.URL, "type": "avalancheforecast",
		"area":  map[string]any{"id": from.Area.ID, "name": from.Area.ID},
		"owner": from.Owner, "notifications": nil, "media": map[string]any{"images": []any{}},
		"report": map[string]any{
			"id": from.ID, "title": from.Report.Title, "timezone": from.Report.Timezone, "forecaster": "Made-up forecaster",
			"dateIssued": at.UTC().Format(time.RFC3339), "validUntil": at.Add(forecastLife).UTC().Format(time.RFC3339),
			"highlights":    "<p>Made-up forecast for testing. Storm slabs are building at treeline and above.</p>",
			"confidence":    map[string]any{"rating": value("moderate", "Moderate")},
			"dangerRatings": ratings,
			"summaries": []map[string]any{
				{"type": value("avalanche-summary", "Avalanche Summary"), "content": "<p>Made up for testing: a few small natural avalanches.</p>"},
				{"type": value("snowpack-summary", "Snowpack Summary"), "content": "<p>Made up for testing: 20 cm of snow over a crust.</p>"},
			},
			"problems": []map[string]any{{
				"type":    value("stormslab", "Storm Slab"),
				"comment": "<p>Made up for testing: new snow and wind form slabs in lee terrain.</p>",
				"data": map[string]any{
					"elevations":       []map[string]any{value("tln", "Treeline"), value("alp", "Alpine")},
					"aspects":          []map[string]any{value("n", "North"), value("ne", "Northeast"), value("e", "East")},
					"aspectElevations": []string{"n_tln", "n_alp", "ne_tln", "ne_alp", "e_alp"},
					"likelihood":       value("likely", "Likely"),
					"expectedSize":     map[string]any{"min": "1", "max": "2"},
				},
			}},
			"terrainAndTravelAdvice": []string{"Made up for testing: keep to sheltered, supported slopes."},
			"message":                "",
		},
	}
}

// canadaReports is the made-up public reports near Rogers Pass and Whistler, in both of Avalanche Canada's
// shapes, dated inside the days asked for. More than 31 days get its real refusal.
func (p *proxy) canadaReports(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("fromdate"), r.URL.Query().Get("todate")
	first, err := time.Parse(time.DateOnly, from)
	last := first
	if err == nil && to != "" {
		last, err = time.Parse(time.DateOnly, to)
	}
	if err != nil {
		p.unknown(w, r, "public reports without days as YYYY-MM-DD")
		return
	}
	if last.Sub(first) > 30*24*time.Hour { // both days count
		http.Error(w, `{"error":"the date range can't exceed 31 days"}`, http.StatusBadRequest)
		return
	}
	body, err := avcanlogtest.Answer(p.now(), from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, json.RawMessage(body))
}

// coloradoRegion is the one region of the made-up Regional Discussion: a box round Colorado's mountains.
const coloradoRegion = "mock-region"

func (p *proxy) coloradoRobots(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
}

// coloradoFeed is one page of made-up avalanches or field reports near Berthoud Pass, and nothing after it. The
// alerts command asks for them only with MEDI_CAIC_COLLECT on.
func (p *proxy) coloradoFeed(first func(now time.Time) ([]byte, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			writeJSON(w, json.RawMessage(`[]`))
			return
		}
		body, err := first(p.now())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, json.RawMessage(body))
	}
}

func (p *proxy) coloradoAreas(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, json.RawMessage(`{"type":"FeatureCollection","features":[{"type":"Feature",`+
		`"properties":{"id":"`+coloradoRegion+`"},"geometry":{"type":"Polygon","coordinates":[`+
		`[[-109,37],[-105,37],[-105,41],[-109,41],[-109,37]]]}}]}`))
}

func (p *proxy) coloradoDiscussions(w http.ResponseWriter, _ *http.Request) {
	at := issued(p.now(), zoneOf("America/Denver"))
	writeJSON(w, []map[string]any{{
		"id": "mock-discussion", "type": "regionaldiscussion", "areaId": coloradoRegion,
		"issueDateTime": at.UTC(), "expiryDateTime": at.Add(forecastLife).UTC(),
		"publicTitle": "Made-Up Mountains Regional Discussion", "title": "", "headline": "",
		"message": "<p>Made-up regional discussion for testing.</p><p>The next storm loads a weak layer on shaded slopes across the region.</p>",
	}})
}
