package main

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// place is one place the search and the lookups know.
type place struct {
	name          string
	lat, lon      float64
	feet          float64
	county, state string
	// iso is the state or province code, such as CO.
	iso, country, code string
	zone               string
	// office is the NWS forecast office, empty in Canada.
	office string
	// osmKey and osmValue are the OpenStreetMap tag that says what the place is.
	osmKey, osmValue string
}

// knownPlaces are real places with their public positions. Every point is taken as near the closest one.
var knownPlaces = []place{
	{"Red Mountain Pass", 37.8986, -107.7123, 11018, "San Juan County", "Colorado", "CO", "United States", "us", "America/Denver", "GJT", "mountain_pass", "yes"},
	{"Berthoud Pass", 39.7982, -105.7770, 11307, "Clear Creek County", "Colorado", "CO", "United States", "us", "America/Denver", "BOU", "mountain_pass", "yes"},
	{"Loveland Pass", 39.6637, -105.8790, 11990, "Summit County", "Colorado", "CO", "United States", "us", "America/Denver", "BOU", "mountain_pass", "yes"},
	{"Vail Pass", 39.5300, -106.2170, 10662, "Eagle County", "Colorado", "CO", "United States", "us", "America/Denver", "GJT", "mountain_pass", "yes"},
	{"Wolf Creek Ski Area", 37.4722, -106.7930, 10300, "Mineral County", "Colorado", "CO", "United States", "us", "America/Denver", "GJT", "landuse", "winter_sports"},
	{"Grand Mesa", 39.0500, -108.0700, 10000, "Mesa County", "Colorado", "CO", "United States", "us", "America/Denver", "GJT", "natural", "peak"},
	{"Snoqualmie Pass", 47.4240, -121.4130, 3022, "King County", "Washington", "WA", "United States", "us", "America/Los_Angeles", "SEW", "mountain_pass", "yes"},
	{"Stevens Pass", 47.7462, -121.0859, 4061, "Chelan County", "Washington", "WA", "United States", "us", "America/Los_Angeles", "SEW", "mountain_pass", "yes"},
	{"Mount Baker Ski Area", 48.8570, -121.6650, 4300, "Whatcom County", "Washington", "WA", "United States", "us", "America/Los_Angeles", "SEW", "landuse", "winter_sports"},
	{"Teton Pass", 43.4975, -110.9550, 8431, "Teton County", "Wyoming", "WY", "United States", "us", "America/Denver", "RIW", "mountain_pass", "yes"},
	{"Jackson Hole Mountain Resort", 43.5920, -110.8490, 8366, "Teton County", "Wyoming", "WY", "United States", "us", "America/Denver", "RIW", "landuse", "winter_sports"},
	{"Alta", 40.5880, -111.6380, 8530, "Salt Lake County", "Utah", "UT", "United States", "us", "America/Denver", "SLC", "landuse", "winter_sports"},
	{"Rogers Pass", 51.3009, -117.5195, 4364, "Columbia-Shuswap Regional District", "British Columbia", "BC", "Canada", "ca", "America/Vancouver", "", "mountain_pass", "yes"},
	{"Kootenay Pass", 49.0580, -117.0410, 5823, "Regional District of Central Kootenay", "British Columbia", "BC", "Canada", "ca", "America/Vancouver", "", "mountain_pass", "yes"},
	{"Whistler Blackcomb", 50.0870, -122.8990, 5900, "Squamish-Lillooet Regional District", "British Columbia", "BC", "Canada", "ca", "America/Vancouver", "", "landuse", "winter_sports"},
	{"Bow Summit", 51.7160, -116.4980, 6787, "Improvement District No. 9", "Alberta", "AB", "Canada", "ca", "America/Edmonton", "", "mountain_pass", "yes"},
	{"Sunshine Village", 51.0775, -115.7816, 7082, "Improvement District No. 9", "Alberta", "AB", "Canada", "ca", "America/Edmonton", "", "landuse", "winter_sports"},
}

// nearbyMiles is how far a point may be from every known place and still have a name. Past it the lookup
// answers as OpenStreetMap does in the middle of the sea.
const nearbyMiles = 400

// nearestPlace returns the known place closest to a point, and how far it is in miles.
func nearestPlace(lat, lon float64) (place, float64) {
	best, miles := knownPlaces[0], math.Inf(1)
	for _, p := range knownPlaces {
		if d := milesBetween(lat, lon, p.lat, p.lon); d < miles {
			best, miles = p, d
		}
	}
	return best, miles
}

func milesBetween(lat1, lon1, lat2, lon2 float64) float64 {
	const radius, rad = 3958.8, math.Pi / 180
	dLat, dLon := (lat2-lat1)*rad, (lon2-lon1)*rad
	a := math.Pow(math.Sin(dLat/2), 2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin(dLon/2), 2)
	return 2 * radius * math.Asin(math.Min(1, math.Sqrt(a)))
}

// feetAt makes up a point's elevation: the closest known place's own beside it, with hills further away.
func feetAt(lat, lon float64) float64 {
	p, miles := nearestPlace(lat, lon)
	if miles < 0.5 {
		return p.feet
	}
	return math.Round(math.Max(500, p.feet+900*math.Sin(lat*97)*math.Cos(lon*89)))
}

const feetPerMetre = 3.28084

// point reads a point from a request's query.
func point(r *http.Request, latName, lonName string) (lat, lon float64, err error) {
	lat, errLat := strconv.ParseFloat(r.URL.Query().Get(latName), 64)
	lon, errLon := strconv.ParseFloat(r.URL.Query().Get(lonName), 64)
	if err := errors.Join(errLat, errLon); err != nil {
		return 0, 0, err
	}
	if math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return 0, 0, fmt.Errorf("%v, %v is not a point", lat, lon)
	}
	return lat, lon, nil
}

func badRequest(w http.ResponseWriter, err error) {
	http.Error(w, "mockproviders: "+err.Error(), http.StatusBadRequest)
}

func (p *proxy) usgsElevation(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := point(r, "y", "x")
	if err != nil {
		badRequest(w, err)
		return
	}
	if units := r.URL.Query().Get("units"); units != "Feet" {
		p.unknown(w, r, "units "+units)
		return
	}
	reference := map[string]any{"wkid": 4326, "latestWkid": 4326}
	writeJSON(w, map[string]any{
		"location":   map[string]any{"x": lon, "y": lat, "spatialReference": reference},
		"locationId": 0, "value": feetAt(lat, lon), "rasterId": 1, "resolution": 0.0001,
	})
}

func (p *proxy) gridElevation(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := point(r, "latitude", "longitude")
	if err != nil {
		badRequest(w, err)
		return
	}
	writeJSON(w, map[string]any{"elevation": []float64{math.Round(feetAt(lat, lon) / feetPerMetre)}})
}

func (p *proxy) reverseGeocode(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := point(r, "lat", "lon")
	if err != nil {
		badRequest(w, err)
		return
	}
	near, miles := nearestPlace(lat, lon)
	if miles > nearbyMiles {
		writeJSON(w, map[string]string{"error": "Unable to geocode"})
		return
	}
	writeJSON(w, map[string]any{
		"place_id": 1, "licence": "Made up for testing", "osm_type": "relation", "osm_id": 1,
		"lat": fmt.Sprint(lat), "lon": fmt.Sprint(lon), "class": "boundary", "type": "administrative",
		"place_rank": 12, "importance": 0.5, "addresstype": "county", "name": near.county,
		"display_name": near.county + ", " + near.state + ", " + near.country,
		"address": map[string]string{
			"county": near.county, "state": near.state, "country": near.country, "country_code": near.code,
			"ISO3166-2-lvl4": strings.ToUpper(near.code) + "-" + near.iso,
		},
		"boundingbox": []string{},
	})
}

// placeSearch answers with the known places whose name, state or county holds every word asked for.
func (p *proxy) placeSearch(w http.ResponseWriter, r *http.Request) {
	words := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
	var found []place
	for _, known := range knownPlaces {
		text := strings.ToLower(known.name + " " + known.county + " " + known.state)
		all := len(words) > 0
		for _, word := range words {
			all = all && strings.Contains(text, word)
		}
		if all {
			found = append(found, known)
		}
	}
	writePlaces(w, r, found)
}

// placesNear answers with the known places within the radius, in kilometres, nearest first.
func (p *proxy) placesNear(w http.ResponseWriter, r *http.Request) {
	lat, lon, err := point(r, "lat", "lon")
	if err != nil {
		badRequest(w, err)
		return
	}
	radius, err := strconv.ParseFloat(r.URL.Query().Get("radius"), 64)
	if err != nil {
		badRequest(w, err)
		return
	}
	distance := func(k place) float64 { return milesBetween(lat, lon, k.lat, k.lon) * 1.609344 }
	var found []place
	for _, known := range knownPlaces {
		if distance(known) <= radius {
			found = append(found, known)
		}
	}
	sort.Slice(found, func(i, j int) bool { return distance(found[i]) < distance(found[j]) })
	writePlaces(w, r, found)
}

func writePlaces(w http.ResponseWriter, r *http.Request, found []place) {
	if limit, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && limit >= 0 && limit < len(found) {
		found = found[:limit]
	}
	features := make([]map[string]any, 0, len(found))
	for i, f := range found {
		features = append(features, map[string]any{
			"type":     "Feature",
			"geometry": map[string]any{"type": "Point", "coordinates": []float64{f.lon, f.lat}},
			"properties": map[string]any{
				"osm_type": "N", "osm_id": i + 1, "osm_key": f.osmKey, "osm_value": f.osmValue, "type": "other",
				"name": f.name, "county": f.county, "state": f.state, "country": f.country, "countrycode": strings.ToUpper(f.code),
			},
		})
	}
	writeJSON(w, map[string]any{"type": "FeatureCollection", "features": features})
}
