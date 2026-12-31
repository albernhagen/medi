package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// The two weather services' text: points, discussions and alerts from the National Weather Service, and town
// forecasts and alerts from Environment Canada.

// storm is when the made-up storm's warnings run: the evening of day 2 to the end of day 4, in Denver.
func (a *answers) storm() (starts, ends time.Time) {
	now := a.now().In(a.denver)
	return time.Date(now.Year(), now.Month(), now.Day()+1, 17, 0, 0, 0, a.denver),
		time.Date(now.Year(), now.Month(), now.Day()+3, 23, 0, 0, 0, a.denver)
}

// office is a point's made-up forecast office; ok is false outside the US.
func office(lat, lon float64) (id string, ok bool) {
	p, distance := nearestPlace(lat, lon)
	switch {
	case p.country != "us" || distance > coveredMiles:
		return "", false
	case p.state == "Washington":
		return "SEW", true
	case p.state == "Wyoming":
		return "RIW", true
	case lon > -106.5:
		return "BOU", true
	}
	return "GJT", true
}

func (a *answers) nws(w http.ResponseWriter, r *http.Request) bool {
	if point, ok := strings.CutPrefix(r.URL.Path, "/points/"); ok {
		lat, lon, valid := splitPoint(point)
		id, covered := office(lat, lon)
		if !valid || !covered {
			http.Error(w, `{"title":"Data Unavailable For Requested Point","status":404}`, http.StatusNotFound)
			return true
		}
		writeJSON(w, map[string]any{"type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{lon, lat}},
			"properties": map[string]any{"cwa": id, "gridId": id, "gridX": 1, "gridY": 1, "forecastOffice": "https://api.weather.gov/offices/" + id}})
		return true
	}
	if rest, ok := strings.CutPrefix(r.URL.Path, "/products/types/AFD/locations/"); ok {
		id, latest := strings.CutSuffix(rest, "/latest")
		if !latest {
			return false
		}
		writeJSON(w, map[string]any{"id": "mock-afd-" + id, "wmoCollectiveId": "FXUS65", "issuingOffice": "K" + id,
			"issuanceTime": a.issued(a.denver), "productCode": "AFD", "productName": "Area Forecast Discussion", "productText": a.discussion(id)})
		return true
	}
	if r.URL.Path != "/alerts/active" {
		return false
	}
	features := []any{}
	if lat, lon, valid := splitPoint(r.URL.Query().Get("point")); !valid {
		return badRequest(w, "point is a latitude,longitude")
	} else if id, covered := office(lat, lon); covered {
		starts, ends := a.storm()
		features = append(features, map[string]any{"type": "Feature", "properties": map[string]any{
			"id": "urn:oid:mock." + id + "." + starts.Format("20060102"), "areaDesc": "Made-up mountain zone", "sent": a.issued(a.denver), "onset": starts,
			"expires": a.expires(a.denver), "ends": ends, "status": "Actual", "messageType": "Alert", "severity": "Severe",
			"event": "Winter Storm Warning", "senderName": "NWS " + id + " (made up)", "references": []any{},
			"description": "* WHAT...Made-up warning for local tests. Heavy snow.\n\n* WHERE...Mountain passes.\n\n* WHEN...Days 2 to 4.",
			"instruction": "This is not a real warning.",
		}})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
	return true
}

// discussion is an office's made-up Area Forecast Discussion, laid out as NWS writes one.
func (a *answers) discussion(id string) string {
	issued := a.issued(a.denver).In(a.denver)
	return "\n000\nFXUS65 K" + id + " " + a.issued(a.denver).Format("021504") + "\nAFD" + id + "\n\nArea Forecast Discussion\nNational Weather Service " + id + "\n" +
		issued.Format("304 PM MST Mon Jan 2 2006") + "\n\n.KEY MESSAGES...\n\n" +
		"- This is made-up text for local tests, not a real discussion.\n\n- Dry today, then heavy mountain snow on days 2 to 4.\n\n&&\n\n" +
		".SHORT TERM...\nDry with light wind today. Clouds thicken tomorrow and snow starts in\nthe evening. Models differ on amounts: from 1 to 2 inches of water.\n\n" +
		".LONG TERM...\nThe storm ends late on day 4. Drier and colder after that.\n\n&&\n\n$$\n"
}

func splitPoint(s string) (lat, lon float64, ok bool) {
	first, second, _ := strings.Cut(s, ",")
	lat, err1 := strconv.ParseFloat(first, 64)
	lon, err2 := strconv.ParseFloat(second, 64)
	return lat, lon, err1 == nil && err2 == nil
}

// canadaWarned is the area of the made-up Canadian warning, round Rogers Pass: west, south, east, north.
var canadaWarned = [4]float64{-118.5, 50.8, -116.5, 51.8}

var canadianTowns = []struct {
	id, name, region string
	lat, lon         float64
}{
	{"bc-65", "Revelstoke", "West Columbia", 51.0, -118.2},
	{"bc-34", "Golden", "East Columbia", 51.3, -116.97},
	{"bc-48", "Nelson", "West Kootenay", 49.5, -117.29},
	{"ab-49", "Banff", "Banff National Park", 51.18, -115.57},
}

// environmentCanada is api.weather.gc.ca's two collections, by box.
func (a *answers) environmentCanada(w http.ResponseWriter, r *http.Request) bool {
	var collection string
	switch r.URL.Path {
	case "/collections/citypageweather-realtime/items":
		collection = "towns"
	case "/collections/weather-alerts/items":
		collection = "alerts"
	default:
		return false
	}
	var bbox [4]float64
	parts := list(r.URL.Query().Get("bbox"))
	for i := range bbox {
		var err error
		if len(parts) != 4 {
			return badRequest(w, "bbox is west,south,east,north")
		}
		if bbox[i], err = strconv.ParseFloat(parts[i], 64); err != nil {
			return badRequest(w, "bbox is west,south,east,north")
		}
	}
	west, south, east, north := bbox[0], bbox[1], bbox[2], bbox[3]
	features := []any{}
	if collection == "towns" {
		for _, t := range canadianTowns {
			if t.lon >= west && t.lon <= east && t.lat >= south && t.lat <= north {
				features = append(features, a.town(t.id, t.name, t.region, t.lat, t.lon))
			}
		}
	} else if warned := canadaWarned; west <= warned[2] && east >= warned[0] && south <= warned[3] && north >= warned[1] {
		starts, ends := a.storm()
		features = append(features, map[string]any{"id": "mock-alert", "type": "Feature", "geometry": box(warned[0], warned[1], warned[2], warned[3]),
			"properties": map[string]any{"alert_type": "warning", "alert_name_en": "snowfall warning", "feature_name_en": "Made-up area - Rogers Pass", "status_en": "issued",
				"alert_text_en":        "Made-up warning for local tests. Heavy snow from " + starts.Weekday().String() + " evening.",
				"publication_datetime": a.issued(a.denver), "expiration_datetime": ends.UTC(), "event_end_datetime": ends.UTC()}})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "numberMatched": len(features), "features": features})
	return true
}

func (a *answers) town(id, name, region string, lat, lon float64) map[string]any {
	en := func(s string) map[string]string { return map[string]string{"en": s} }
	today := a.now().In(a.denver)
	periods := []any{}
	for i, text := range []string{
		"Made-up forecast for local tests. Cloudy. High minus 4.",
		"Snow beginning in the evening. Amount 5 to 10 cm. High minus 3.",
		"Snow at times heavy. Amount 15 to 25 cm. High minus 5.",
		"Snow ending late in the day. Amount 5 cm. High minus 8.",
	} {
		day := today.AddDate(0, 0, i).Weekday().String()
		label := day
		if i == 0 {
			label = "Today"
		}
		periods = append(periods, map[string]any{"period": map[string]any{"textForecastName": en(label), "value": en(day)}, "textSummary": en(text)})
	}
	return map[string]any{"id": id, "type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{lon, lat}},
		"properties": map[string]any{"lastUpdated": a.issued(a.denver), "identifier": id, "name": en(name), "region": en(region),
			"url":           en("https://weather.gc.ca/en/location/index.html?coords=" + strconv.FormatFloat(lat, 'f', 2, 64) + "," + strconv.FormatFloat(lon, 'f', 2, 64)),
			"forecastGroup": map[string]any{"timestamp": en(a.issued(a.denver).Format(time.RFC3339)), "forecasts": periods}}}
}
