package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// officeNames are the weather offices of the known places.
var officeNames = map[string]string{
	"GJT": "Grand Junction CO", "BOU": "Denver/Boulder CO", "SEW": "Seattle WA", "RIW": "Riverton WY", "SLC": "Salt Lake City UT",
}

func readPair(text string) (a, b float64, err error) {
	first, second, _ := strings.Cut(text, ",")
	if a, err = strconv.ParseFloat(first, 64); err != nil {
		return 0, 0, err
	}
	b, err = strconv.ParseFloat(second, 64)
	return a, b, err
}

// nwsPoint names the point's office. In Canada it is a 404, as NWS answers there.
func (p *proxy) nwsPoint(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := readPair(r.PathValue("point"))
	if err != nil {
		badRequest(w, err)
		return
	}
	near, miles := nearestPlace(lat, lon)
	if near.office == "" || miles > nearbyMiles {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]any{
		"id": "https://api.weather.gov/points/" + r.PathValue("point"), "type": "Feature",
		"geometry": map[string]any{"type": "Point", "coordinates": []float64{lon, lat}},
		"properties": map[string]any{
			"@type": "wx:Point", "cwa": near.office, "gridId": near.office, "gridX": 1, "gridY": 1, "timeZone": near.zone,
			"forecastOffice": "https://api.weather.gov/offices/" + near.office,
		},
	})
}

// nwsDiscussion is a made-up Area Forecast Discussion in the layout NWS uses.
func (p *proxy) nwsDiscussion(w http.ResponseWriter, r *http.Request) {
	office := r.PathValue("office")
	name, ok := officeNames[office]
	if !ok {
		http.NotFound(w, r)
		return
	}
	loc := time.UTC
	for _, known := range knownPlaces {
		if known.office == office {
			loc = zoneOf(known.zone)
			break
		}
	}
	at := issued(p.now(), loc)
	day := func(n int) string { return at.AddDate(0, 0, n).Weekday().String() }
	text := fmt.Sprintf(`
000
FXUS65 K%[1]s %[2]s
AFD%[1]s

Area Forecast Discussion
National Weather Service %[3]s
%[4]s

.KEY MESSAGES...

- Made-up discussion for testing. Dry today, then a storm brings
  mountain snow %[5]s through %[6]s.

- Expect 10 to 18 inches on the highest passes, with west winds
  gusting to 45 mph on ridges.

&&

.DISCUSSION...
Made up for testing. A ridge keeps the area dry today. The next
trough arrives %[5]s. Models agree on the timing but differ on the
amount of snow, so confidence is moderate.

&&

$$
`, office, at.UTC().Format("021504"), name, strings.ToUpper(at.Format("304 PM MST Mon Jan 2 2006")), day(1), day(3))
	writeJSON(w, map[string]any{
		"id": "mock-" + office, "wmoCollectiveId": "FXUS65", "issuingOffice": "K" + office, "issuanceTime": at.UTC(),
		"productCode": "AFD", "productName": "Area Forecast Discussion", "productText": text,
	})
}

// nwsAlerts is one Winter Storm Warning for southwest Colorado, where Red Mountain Pass is. Elsewhere there
// is none.
func (p *proxy) nwsAlerts(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := readPair(r.URL.Query().Get("point"))
	if err != nil {
		badRequest(w, err)
		return
	}
	features := []map[string]any{}
	if lat > 37 && lat < 38.5 && lon > -108.5 && lon < -106.5 {
		loc := zoneOf("America/Denver")
		sent := issued(p.now(), loc)
		at := func(days, hours int) string {
			return sent.AddDate(0, 0, days).Add(time.Duration(hours) * time.Hour).Format(time.RFC3339)
		}
		features = append(features, map[string]any{"type": "Feature", "geometry": nil, "properties": map[string]any{
			"id": "urn:oid:mock." + sent.Format("20060102"), "event": "Winter Storm Warning", "status": "Actual", "messageType": "Alert",
			"severity": "Severe", "certainty": "Likely", "urgency": "Expected", "senderName": "NWS Grand Junction CO",
			"areaDesc": "Northwest San Juan Mountains; Southwest San Juan Mountains", "references": []any{},
			"sent": at(0, 0), "effective": at(0, 0), "onset": at(1, 0), "expires": at(2, 0), "ends": at(3, 14),
			"headline":    "Made-up warning for testing",
			"description": "* WHAT...Made up for testing. Heavy snow. Total accumulations 10 to 18 inches.",
			"instruction": "Made up for testing. Check road conditions before you travel.",
		}})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
}

// canadaTown is one town with an Environment Canada forecast.
type canadaTown struct {
	id, name, region, zone string
	lat, lon               float64
}

var canadaTownList = []canadaTown{
	{"bc-34", "Golden", "East Columbia", "America/Vancouver", 51.30, -116.97},
	{"bc-65", "Revelstoke", "West Columbia", "America/Vancouver", 51.00, -118.20},
	{"bc-86", "Whistler", "Sea to Sky", "America/Vancouver", 50.12, -122.95},
	{"bc-61", "Creston", "East Kootenay", "America/Vancouver", 49.10, -116.51},
	{"ab-49", "Banff", "Banff National Park", "America/Edmonton", 51.18, -115.57},
	{"ab-70", "Jasper", "Jasper National Park", "America/Edmonton", 52.87, -118.08},
}

// readBox reads a bbox parameter: west, south, east, north.
func readBox(r *http.Request) (box [4]float64, err error) {
	parts := strings.Split(r.URL.Query().Get("bbox"), ",")
	if len(parts) != 4 {
		return box, fmt.Errorf("bbox needs 4 numbers")
	}
	for i, part := range parts {
		if box[i], err = strconv.ParseFloat(part, 64); err != nil {
			return box, err
		}
	}
	return box, nil
}

// canadaTowns are the towns inside the box, each with a made-up forecast.
func (p *proxy) canadaTowns(w http.ResponseWriter, r *http.Request) {
	box, err := readBox(r)
	if err != nil {
		badRequest(w, err)
		return
	}
	en := func(s string) map[string]string { return map[string]string{"en": s} }
	features := []map[string]any{}
	for _, t := range canadaTownList {
		if t.lon < box[0] || t.lat < box[1] || t.lon > box[2] || t.lat > box[3] {
			continue
		}
		at := issued(p.now(), zoneOf(t.zone))
		var periods []map[string]any
		for day := range 5 {
			weekday := at.AddDate(0, 0, day).Weekday().String()
			names, text := [2]string{weekday, weekday + " night"}, "Made up for testing. Mainly cloudy. High minus 4."
			night := "Made up for testing. Cloudy. Low minus 9."
			if day == 0 {
				names = [2]string{"Today", "Tonight"}
			}
			if day >= 1 && day <= 3 {
				text, night = "Made up for testing. Snow. Amount 10 to 15 cm. High minus 3.", "Made up for testing. Snow at times heavy. Low minus 6."
			}
			periods = append(periods,
				map[string]any{"period": map[string]any{"textForecastName": en(names[0]), "value": en(weekday)}, "textSummary": en(text)},
				map[string]any{"period": map[string]any{"textForecastName": en(names[1]), "value": en(weekday + " night")}, "textSummary": en(night)})
		}
		stamp := at.UTC().Format(time.RFC3339)
		features = append(features, map[string]any{
			"id": t.id, "type": "Feature", "geometry": map[string]any{"type": "Point", "coordinates": []float64{t.lon, t.lat}},
			"properties": map[string]any{
				"lastUpdated": stamp, "identifier": t.id, "name": en(t.name), "region": en(t.region),
				"url":           en(fmt.Sprintf("https://weather.gc.ca/en/location/index.html?coords=%.2f,%.2f", t.lat, t.lon)),
				"forecastGroup": map[string]any{"timestamp": en(stamp), "forecasts": periods},
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "numberMatched": len(features), "features": features})
}

// canadaAlerts is one snowfall warning round Rogers Pass.
func (p *proxy) canadaAlerts(w http.ResponseWriter, r *http.Request) {
	box, err := readBox(r)
	if err != nil {
		badRequest(w, err)
		return
	}
	const west, south, east, north = -118.0, 51.0, -117.0, 51.6
	features := []map[string]any{}
	if box[0] <= east && box[2] >= west && box[1] <= north && box[3] >= south {
		at := issued(p.now(), zoneOf("America/Vancouver")).UTC()
		features = append(features, map[string]any{
			"id": "mock-alert", "type": "Feature",
			"geometry": map[string]any{"type": "Polygon", "coordinates": [][][]float64{{
				{west, south}, {east, south}, {east, north}, {west, north}, {west, south}}}},
			"properties": map[string]any{
				"alert_type": "warning", "alert_name_en": "snowfall warning", "status_en": "issued",
				"alert_text_en":        "Made up for testing. Heavy snowfall is expected. Total snowfall: 25 to 35 cm.",
				"publication_datetime": at.Format(time.RFC3339), "expiration_datetime": at.AddDate(0, 0, 3).Format(time.RFC3339),
				"event_end_datetime": at.AddDate(0, 0, 3).Format(time.RFC3339), "feature_name_en": "Glacier National Park - Rogers Pass",
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "numberMatched": len(features), "features": features})
}
