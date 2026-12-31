package main

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// answers makes every stand-in's made-up data. Only the video scenario and the pushes change.
type answers struct {
	now    func() time.Time
	denver *time.Location
	zones  *zoneFiles

	mu     sync.Mutex
	video  string    // one of videoScenarios
	setAt  time.Time // when the scenario was last set; zero until then
	sets   int       // how often it was set, so each setting is a new video
	pushes []push
}

func newAnswers(recorded string, now func() time.Time) (*answers, error) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		return nil, err
	}
	zones, err := readZoneFiles(recorded)
	if err != nil {
		return nil, fmt.Errorf("read the recorded answers (-recorded is apps/api/internal): %w", err)
	}
	return &answers{now: now, denver: denver, zones: zones, video: videoNew}, nil
}

// standIns is every host with a stand-in. A new provider's host goes here: TestEveryProviderHost_... fails
// until it does.
func (a *answers) standIns() map[string]standIn {
	return map[string]standIn{
		"api.open-meteo.com":                    a.openMeteo,
		"ensemble-api.open-meteo.com":           a.openMeteo,
		"previous-runs-api.open-meteo.com":      a.openMeteo,
		"api.avalanche.org":                     a.avalancheOrg,
		"api.avalanche.ca":                      a.avalancheCanada,
		"avalanche.state.co.us":                 a.caic,
		"api.weather.gov":                       a.nws,
		"api.weather.gc.ca":                     a.environmentCanada,
		"wcc.sc.egov.usda.gov":                  a.snotel,
		"openmaps.gov.bc.ca":                    a.bcStations,
		"www.env.gov.bc.ca":                     a.bcReadings,
		"rivers.alberta.ca":                     a.albertaReadings,
		"epqs.nationalmap.gov":                  a.usgs,
		"nominatim.openstreetmap.org":           a.nominatim,
		"photon.komoot.io":                      a.photon,
		"www.googleapis.com":                    a.youtube,
		"generativelanguage.googleapis.com":     a.gemini,
		"api.anthropic.com":                     a.claude,
		"fcm.googleapis.com":                    a.webPush,
		"tiles.openfreemap.org":                 a.mapStyle,
		"elevation-tiles-prod.s3.amazonaws.com": a.terrainTile,
	}
}

// issued is when today's made-up forecasts came out: 04:00 in loc, or midnight before then. It is early because
// the digest takes a forecast published after noon as the next day's. An avalanche forecast is dated in its own
// zone's time, since its first day is the day it came out.
func (a *answers) issued(loc *time.Location) time.Time {
	now := a.now().In(loc)
	at := time.Date(now.Year(), now.Month(), now.Day(), 4, 0, 0, 0, loc)
	if at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	}
	return at.UTC()
}

// expires is when they end: 18:00 the next day in loc, so a stack left running overnight still has one.
func (a *answers) expires(loc *time.Location) time.Time {
	now := a.now().In(loc)
	return time.Date(now.Year(), now.Month(), now.Day()+1, 18, 0, 0, 0, loc).UTC()
}

// queryPoint reads a latitude and longitude from the query.
func queryPoint(r *http.Request, latKey, lonKey string) (lat, lon float64, ok bool) {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get(latKey), 64)
	lon, err2 := strconv.ParseFloat(r.URL.Query().Get(lonKey), 64)
	return lat, lon, err1 == nil && err2 == nil && math.Abs(lat) <= 90 && math.Abs(lon) <= 180
}

func badRequest(w http.ResponseWriter, why string) bool {
	http.Error(w, "mockproviders: "+why, http.StatusBadRequest)
	return true
}

// round keeps n decimals.
func round(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// place is one of the known places. Points near none of them are made up from the nearest.
type place struct {
	name, osmKey, osmValue string
	county, state, country string // country is us or ca
	lat, lon, feet         float64
}

// places are real passes, towns and ski areas in the five states and provinces the tests use.
var places = []place{
	{"Red Mountain Pass", "mountain_pass", "yes", "San Juan County", "Colorado", "us", 37.8986, -107.7123, 11018},
	{"Red Mountain No. 3", "natural", "peak", "San Juan County", "Colorado", "us", 37.9086, -107.6945, 12890},
	{"Silverton", "place", "town", "San Juan County", "Colorado", "us", 37.8119, -107.6645, 9318},
	{"Telluride Ski Resort", "landuse", "winter_sports", "San Miguel County", "Colorado", "us", 37.9166, -107.8375, 10540},
	{"Berthoud Pass", "mountain_pass", "yes", "Clear Creek County", "Colorado", "us", 39.7983, -105.7769, 11307},
	{"Winter Park", "place", "town", "Grand County", "Colorado", "us", 39.8917, -105.7631, 8750},
	{"Loveland Pass", "mountain_pass", "yes", "Summit County", "Colorado", "us", 39.6636, -105.8792, 11990},
	{"Snoqualmie Pass", "mountain_pass", "yes", "King County", "Washington", "us", 47.4245, -121.4116, 3022},
	{"Stevens Pass", "mountain_pass", "yes", "Chelan County", "Washington", "us", 47.7465, -121.0890, 4061},
	{"Mount Baker Ski Area", "landuse", "winter_sports", "Whatcom County", "Washington", "us", 48.8570, -121.6650, 4300},
	{"Teton Pass", "mountain_pass", "yes", "Teton County", "Wyoming", "us", 43.4977, -110.9550, 8431},
	{"Jackson Hole Mountain Resort", "landuse", "winter_sports", "Teton County", "Wyoming", "us", 43.5875, -110.8279, 6311},
	{"Togwotee Pass", "mountain_pass", "yes", "Teton County", "Wyoming", "us", 43.7527, -110.0714, 9658},
	{"Rogers Pass", "mountain_pass", "yes", "Columbia-Shuswap Regional District", "British Columbia", "ca", 51.3009, -117.5195, 4364},
	{"Mount Cheops", "natural", "peak", "Columbia-Shuswap Regional District", "British Columbia", "ca", 51.2858, -117.5567, 8517},
	{"Revelstoke", "place", "town", "Columbia-Shuswap Regional District", "British Columbia", "ca", 50.9981, -118.1957, 1560},
	{"Golden", "place", "town", "Columbia-Shuswap Regional District", "British Columbia", "ca", 51.2961, -116.9631, 2600},
	{"Kootenay Pass", "mountain_pass", "yes", "Regional District of Central Kootenay", "British Columbia", "ca", 49.0572, -117.0386, 5820},
	{"Banff", "place", "town", "Improvement District No. 9", "Alberta", "ca", 51.1784, -115.5708, 4537},
	{"Sunshine Village", "landuse", "winter_sports", "Improvement District No. 9", "Alberta", "ca", 51.0785, -115.7806, 7080},
	{"Lake Louise", "place", "town", "Improvement District No. 9", "Alberta", "ca", 51.4254, -116.1773, 5050},
}

const (
	// atPlaceMiles is how close a point is called by the place's own name.
	atPlaceMiles = 1.5
	// coveredMiles is how far from every known place a point still has an address.
	coveredMiles = 400
)

func miles(lat1, lon1, lat2, lon2 float64) float64 {
	const rad = math.Pi / 180
	h := math.Pow(math.Sin((lat2-lat1)*rad/2), 2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin((lon2-lon1)*rad/2), 2)
	return 2 * 3958.8 * math.Asin(min(1, math.Sqrt(h)))
}

// nearestPlace returns the closest known place and how far it is.
func nearestPlace(lat, lon float64) (place, float64) {
	best, distance := places[0], math.Inf(1)
	for _, p := range places {
		if d := miles(lat, lon, p.lat, p.lon); d < distance {
			best, distance = p, d
		}
	}
	return best, distance
}

// elevationFeet is the ground: a known place's own elevation, and hills around it.
func elevationFeet(lat, lon float64) float64 {
	p, d := nearestPlace(lat, lon)
	hills := 1200 * math.Sin(lat*97) * math.Cos(lon*89) * min(1, d/3)
	return math.Round(max(50, p.feet+hills))
}

// usgs is the Elevation Point Query Service.
func (a *answers) usgs(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/v1/json" {
		return false
	}
	lat, lon, ok := queryPoint(r, "y", "x")
	if !ok {
		return badRequest(w, "x and y are a longitude and latitude")
	}
	value := elevationFeet(lat, lon)
	if r.URL.Query().Get("units") != "Feet" {
		value = round(value/feetPerMeter, 2)
	}
	writeJSON(w, map[string]any{
		"location": map[string]any{"x": lon, "y": lat, "spatialReference": map[string]int{"wkid": 4326, "latestWkid": 4326}},
		"value":    value, "rasterId": 1, "resolution": 1, "locationId": 0,
	})
	return true
}

var countryNames = map[string]string{"us": "United States", "ca": "Canada"}

// nominatim is OpenStreetMap's reverse lookup.
func (a *answers) nominatim(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/reverse" {
		return false
	}
	lat, lon, ok := queryPoint(r, "lat", "lon")
	if !ok {
		return badRequest(w, "lat and lon are a latitude and longitude")
	}
	p, d := nearestPlace(lat, lon)
	if d > coveredMiles {
		// What Nominatim says for open water.
		writeJSON(w, map[string]string{"error": "Unable to geocode"})
		return true
	}
	name := p.county
	if d <= atPlaceMiles {
		name = p.name
	}
	writeJSON(w, map[string]any{
		"place_id": 1, "licence": "Made-up answer for local tests", "osm_type": "node", "osm_id": 1,
		"lat": strconv.FormatFloat(lat, 'f', -1, 64), "lon": strconv.FormatFloat(lon, 'f', -1, 64),
		"name": name, "display_name": name + ", " + p.state + ", " + countryNames[p.country],
		"address": map[string]string{"county": p.county, "state": p.state, "country": countryNames[p.country], "country_code": p.country},
	})
	return true
}
