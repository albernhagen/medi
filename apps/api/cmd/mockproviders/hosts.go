package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"medi/internal/avalanchelog/caiclog/caiclogtest"
	"medi/internal/providers/avcan"
	"medi/internal/providers/eccc"
)

// standIns is every outside host with made-up answers. TestEveryProviderHostHasAStandIn fails when a client in
// internal/providers calls a host that is not here: docs/features/mock-data.md says how to add one.
func (p *proxy) standIns() map[string]*http.ServeMux {
	routes := map[string]map[string]http.HandlerFunc{
		"api.open-meteo.com": {
			"GET /v1/forecast":  p.forecast,
			"GET /v1/elevation": p.gridElevation,
		},
		"ensemble-api.open-meteo.com":      {"GET /v1/ensemble": p.ensemble},
		"previous-runs-api.open-meteo.com": {"GET /v1/forecast": p.forecast},
		"api.avalanche.org": {
			"GET /v2/public/products/map-layer": p.zoneMap,
			"GET /v2/public/product":            p.centerProduct,
			"GET /v2/public/products":           p.centerProducts,
			"GET /v2/public/product/{id}":       p.centerProductByID,
		},
		"api.avalanche.ca": {
			"GET /forecasts/en/areas":          p.canadaAreas,
			"GET /forecasts/en/products":       p.canadaProducts,
			"GET /forecasts/en/products/point": p.canadaPoint,
			"GET /min/submissions":             p.canadaReports,
		},
		"avalanche.state.co.us": {
			"GET /robots.txt":             p.coloradoRobots,
			"GET /avid/products/all":      p.coloradoDiscussions,
			"GET /avid/products/all/area": p.coloradoAreas,
		},
		"api.avalanche.state.co.us": {
			"GET /robots.txt":                    p.coloradoRobots,
			"GET /api/v2/avalanche_observations": p.coloradoFeed(caiclogtest.Answer),
			"GET /api/v2/observation_reports":    p.coloradoFeed(caiclogtest.Reports),
		},
		"api.weather.gov": {
			"GET /points/{point}":                               p.nwsPoint,
			"GET /products/types/AFD/locations/{office}/latest": p.nwsDiscussion,
			"GET /alerts/active":                                p.nwsAlerts,
		},
		"api.weather.gc.ca": {
			"GET /collections/citypageweather-realtime/items": p.canadaTowns,
			"GET /collections/weather-alerts/items":           p.canadaAlerts,
		},
		"wcc.sc.egov.usda.gov": {
			"GET /awdbRestApi/services/v1/stations": p.snotelStations,
			"GET /awdbRestApi/services/v1/data":     p.snotelData,
		},
		"mapservices.weather.noaa.gov": {
			"GET " + snowService + "/export":        p.snowPicture,
			"GET " + snowService + "/identify":      p.snowValue,
			"GET " + snowService + "/{layer}/query": p.snowValidTime,
		},
		"openmaps.gov.bc.ca": {
			"GET /geo/pub/WHSE_WATER_MANAGEMENT.SSL_SNOW_ASWS_STNS_SP/ows": p.bcStations,
		},
		"www.env.gov.bc.ca": {"GET /wsd/data_searches/snow/asws/data/{file}": p.bcReadings},
		"rivers.alberta.ca": {
			"GET /apps/Basins/data/figures/river/abrivers/envdata/{file}": p.albertaStation,
		},
		"epqs.nationalmap.gov":        {"GET /v1/json": p.usgsElevation},
		"nominatim.openstreetmap.org": {"GET /reverse": p.reverseGeocode},
		"photon.komoot.io": {
			"GET /api/":    p.placeSearch,
			"GET /reverse": p.placesNear,
		},
		"www.googleapis.com": {
			"GET /youtube/v3/channels":      p.videoChannel,
			"GET /youtube/v3/playlistItems": p.videoUploads,
			"GET /youtube/v3/videos":        p.videoDetails,
		},
		"generativelanguage.googleapis.com": {"POST /v1beta/models/{call}": p.transcript},
		"api.anthropic.com":                 {"POST /v1/messages": p.claude},
		"logging.googleapis.com":            {"POST /v2/entries:list": p.logEntries},
		"fcm.googleapis.com":                {"POST /fcm/send/{device}": p.push, "POST /wp/{device}": p.push},
		"tiles.openfreemap.org":             {"GET /styles/liberty": p.mapStyle},
		"elevation-tiles-prod.s3.amazonaws.com": {
			"GET /terrarium/{z}/{x}/{y}": p.terrainTile,
		},
	}
	out := make(map[string]*http.ServeMux, len(routes))
	for host, paths := range routes {
		mux := http.NewServeMux()
		for pattern, handler := range paths {
			mux.HandleFunc(pattern, handler)
		}
		out[host] = mux
	}
	return out
}

// recorded is what the stand-ins take from the unit tests' recorded answers: outlines, names and IDs only.
// Every rating, text and date is made up.
type recorded struct {
	// zones are avalanche.org's zones, as its map layer sends them.
	zones []zone
	// areas is Avalanche Canada's outlines, sent on as recorded; area looks a point up in them.
	areas    json.RawMessage
	outlines map[string]eccc.AlertGeometry
	// products names the forecast of each area.
	products []avcan.PointForecastResponse
}

// zone is one avalanche.org zone.
type zone struct {
	ID         int             `json:"id"`
	Geometry   json.RawMessage `json:"geometry"`
	Properties struct {
		Name       string `json:"name"`
		Center     string `json:"center"`
		CenterLink string `json:"center_link"`
		CenterID   string `json:"center_id"`
		Timezone   string `json:"timezone"`
		State      string `json:"state"`
		Link       string `json:"link"`
	} `json:"properties"`
}

// loadRecorded reads the recorded answers. files is apps/api/internal.
func loadRecorded(files fs.FS) (*recorded, error) {
	read := func(name string, into any) error {
		body, err := fs.ReadFile(files, "avalanche/testdata/"+name)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(body, into); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	out := &recorded{outlines: map[string]eccc.AlertGeometry{}}
	var layer struct {
		Features []zone `json:"features"`
	}
	if err := read("nac_map_layer_response.json", &layer); err != nil {
		return nil, err
	}
	out.zones = layer.Features
	if err := read("avcan_areas_response.json", &out.areas); err != nil {
		return nil, err
	}
	var areas struct {
		Features []struct {
			ID       string             `json:"id"`
			Geometry eccc.AlertGeometry `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(out.areas, &areas); err != nil {
		return nil, fmt.Errorf("avcan_areas_response.json: %w", err)
	}
	for _, f := range areas.Features {
		out.outlines[f.ID] = f.Geometry
	}
	if err := read("avcan_products_response.json", &out.products); err != nil {
		return nil, err
	}
	if len(out.zones) == 0 || len(out.outlines) == 0 || len(out.products) == 0 {
		return nil, fmt.Errorf("a recorded answer is empty: %d zones, %d areas, %d forecasts", len(out.zones), len(out.outlines), len(out.products))
	}
	return out, nil
}

// issueHour is when every forecast is issued, in the zone's own time: early enough for the daily email, which
// takes one published after noon as the next day's.
const issueHour = 4

// forecastLife is how long a forecast is valid. It is over a day, so that between midnight and issueHour the
// day before's forecast still covers the day, and the email can be tested at any hour.
const forecastLife = 36 * time.Hour

// issued returns when the forecast in force at now came out: the last issueHour in the zone's time.
func issued(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	at := time.Date(local.Year(), local.Month(), local.Day(), issueHour, 0, 0, 0, loc)
	if at.After(now) {
		at = time.Date(local.Year(), local.Month(), local.Day()-1, issueHour, 0, 0, 0, loc)
	}
	return at
}

// zoneOf loads a time zone. UTC stands in for one that doesn't load.
func zoneOf(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}
