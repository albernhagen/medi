package nac

import (
	"encoding/json"
	"fmt"
	"time"
)

// MapLayerResponse is a GeoJSON FeatureCollection from the NAC map-layer endpoint.
type MapLayerResponse struct {
	Type     string            `json:"type"`
	Features []MapLayerFeature `json:"features"`
}

type MapLayerFeature struct {
	Id         int                `json:"id"`
	Type       string             `json:"type"`
	Properties MapLayerProperties `json:"properties"`
	Geometry   MapLayerGeometry   `json:"geometry"`
}

type MapLayerProperties struct {
	Name string `json:"name"`
	// Center is the avalanche center's name, such as "Bridgeport Avalanche Center".
	Center   string `json:"center"`
	CenterId string `json:"center_id"`
	// State is the zone's two-letter US state, such as "CO".
	State string `json:"state"`
	// Timezone is the zone's IANA time zone. StartDate and EndDate are local times in it, with no offset.
	Timezone     string `json:"timezone"`
	DangerLevel  int    `json:"danger_level"`
	Danger       string `json:"danger"`
	TravelAdvice string `json:"travel_advice"`
	Link         string `json:"link"`
	StartDate    string `json:"start_date"`
	EndDate      string `json:"end_date"`
	OffSeason    bool   `json:"off_season"`
	// Warning says which avalanche warning product is in effect for the zone. It has no text or times.
	Warning struct {
		// Product is "warning" for an avalanche warning (13 zones on 2026-02-20, in the recorded map
		// layer) and null for none. A watch or special bulletin has not been recorded.
		Product string `json:"product"`
	} `json:"warning"`
}

// MapLayerGeometry handles both Polygon and MultiPolygon GeoJSON types.
type MapLayerGeometry struct {
	Type string `json:"type"`
	// rawCoordinates holds the raw JSON for custom unmarshaling.
	rawCoordinates json.RawMessage
	// polygon stores coordinates as [][][2]float64 regardless of type.
	polygon [][][2]float64
	// polygons keeps each polygon's rings apart: the first ring is the outline, the rest are holes.
	polygons [][][][2]float64
}

func (g *MapLayerGeometry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	g.Type = raw.Type
	g.rawCoordinates = raw.Coordinates

	switch raw.Type {
	case "Polygon":
		var coords [][][2]float64
		if err := json.Unmarshal(raw.Coordinates, &coords); err != nil {
			return fmt.Errorf("failed to unmarshal Polygon coordinates: %w", err)
		}
		g.polygon = coords
		g.polygons = [][][][2]float64{coords}
	case "MultiPolygon":
		var multi [][][][2]float64
		if err := json.Unmarshal(raw.Coordinates, &multi); err != nil {
			return fmt.Errorf("failed to unmarshal MultiPolygon coordinates: %w", err)
		}
		g.polygons = multi
		for _, poly := range multi {
			g.polygon = append(g.polygon, poly...)
		}
	default:
		return fmt.Errorf("unsupported geometry type: %s", raw.Type)
	}
	return nil
}

// Coordinates returns all polygon rings as [][][2]float64.
// For Polygon types this is the rings directly.
// For MultiPolygon types all polygons' rings are flattened into a single slice.
func (g *MapLayerGeometry) Coordinates() [][][2]float64 {
	return g.polygon
}

// Polygons returns each polygon's rings, as a GeoJSON MultiPolygon holds them: one Polygon is one
// entry. In each polygon the first ring is the outline and any others are holes.
func (g *MapLayerGeometry) Polygons() [][][][2]float64 {
	return g.polygons
}

// WarningResponse is the NAC product endpoint's answer for an avalanche warning, watch or special
// bulletin. It holds only the fields a forecast from the same endpoint has too: a live warning's answer
// has not been recorded (MEDI-165), so the domain checks Id and ProductType before it uses the text.
type WarningResponse struct {
	Id               int       `json:"id"`
	ProductType      string    `json:"product_type"`
	ExpiresTime      time.Time `json:"expires_time"`
	BottomLine       string    `json:"bottom_line"`
	HazardDiscussion string    `json:"hazard_discussion"`
}

// ForecastResponse is the response from the NAC forecast endpoint.
type ForecastResponse struct {
	Id                int         `json:"id"`
	PublishedTime     time.Time   `json:"published_time"`
	ExpiresTime       time.Time   `json:"expires_time"`
	CreatedAt         time.Time   `json:"created_at"`
	UpdatedAt         time.Time   `json:"updated_at"`
	Author            string      `json:"author"`
	ProductType       string      `json:"product_type"`
	BottomLine        string      `json:"bottom_line"`
	HazardDiscussion  string      `json:"hazard_discussion"`
	WeatherDiscussion interface{} `json:"weather_discussion"`
	Announcement      interface{} `json:"announcement"`
	Status            string      `json:"status"`
	Media             []struct {
		Id  int `json:"id"`
		Url struct {
			Large     string `json:"large"`
			Medium    string `json:"medium"`
			Original  string `json:"original"`
			Thumbnail string `json:"thumbnail"`
		} `json:"url"`
		Type     string  `json:"type"`
		Title    *string `json:"title"`
		Caption  string  `json:"caption"`
		Favorite bool    `json:"favorite"`
	} `json:"media"`
	WeatherData     interface{} `json:"weather_data"`
	JsonData        interface{} `json:"json_data"`
	AvalancheCenter struct {
		Id    string `json:"id"`
		Name  string `json:"name"`
		Url   string `json:"url"`
		City  string `json:"city"`
		State string `json:"state"`
	} `json:"avalanche_center"`
	ForecastAvalancheProblems []struct {
		Id                 int    `json:"id"`
		ForecastId         int    `json:"forecast_id"`
		AvalancheProblemId int    `json:"avalanche_problem_id"`
		Rank               int    `json:"rank"`
		Likelihood         string `json:"likelihood"`
		Discussion         string `json:"discussion"`
		Media              struct {
			Url     json.RawMessage `json:"url"`
			Type    string          `json:"type"`
			Title   interface{}     `json:"title"`
			Caption string          `json:"caption"`
		} `json:"media"`
		Location           []string `json:"location"`
		Size               []string `json:"size"`
		Name               string   `json:"name"`
		ProblemDescription string   `json:"problem_description"`
		Icon               string   `json:"icon"`
	} `json:"forecast_avalanche_problems"`
	Danger []struct {
		Lower    int    `json:"lower"`
		Upper    int    `json:"upper"`
		Middle   int    `json:"middle"`
		ValidDay string `json:"valid_day"`
	} `json:"danger"`
	ForecastZone []struct {
		Id     int         `json:"id"`
		Name   string      `json:"name"`
		Url    string      `json:"url"`
		State  string      `json:"state"`
		ZoneId string      `json:"zone_id"`
		Config interface{} `json:"config"`
	} `json:"forecast_zone"`
}

// Product is one published product as the product list (/v2/public/products) and the product by its ID
// (/v2/public/product/{id}) give it. It holds only the fields the avalanche history saves. Only the
// answer by ID has ForecastAvalancheProblems.
type Product struct {
	Id              int       `json:"id"`
	ProductType     string    `json:"product_type"`
	Status          string    `json:"status"`
	PublishedTime   time.Time `json:"published_time"`
	StartDate       time.Time `json:"start_date"`
	EndDate         time.Time `json:"end_date"`
	ExpiresTime     time.Time `json:"expires_time"`
	BottomLine      string    `json:"bottom_line"`
	DangerRating    int       `json:"danger_rating"`
	AvalancheCenter struct {
		Name string `json:"name"`
	} `json:"avalanche_center"`
	Danger []struct {
		Lower    int    `json:"lower"`
		Upper    int    `json:"upper"`
		Middle   int    `json:"middle"`
		ValidDay string `json:"valid_day"`
	} `json:"danger"`
	ForecastZone []struct {
		Id   int    `json:"id"`
		Name string `json:"name"`
		Url  string `json:"url"`
	} `json:"forecast_zone"`
	ForecastAvalancheProblems []struct {
		AvalancheProblemId int      `json:"avalanche_problem_id"`
		Rank               int      `json:"rank"`
		Likelihood         string   `json:"likelihood"`
		Location           []string `json:"location"`
		Size               []string `json:"size"`
		Name               string   `json:"name"`
	} `json:"forecast_avalanche_problems"`
}
