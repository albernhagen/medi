package eccc

import (
	"encoding/json"
	"fmt"
)

// Text is a value Environment Canada sends in English and French. Medi reads only the English.
type Text struct {
	En string `json:"en"`
}

// PointGeometry is a GeoJSON Point. Coordinates are [longitude, latitude] and may carry more numbers,
// such as an elevation, after those two.
type PointGeometry struct {
	Type        string    `json:"type"`
	Coordinates []float64 `json:"coordinates"`
}

// pageInfo is the paging count both collections send.
type pageInfo struct {
	// NumberMatched is how many features match the query, on every page together.
	NumberMatched int `json:"numberMatched"`
}

// complete returns an error when the answer holds fewer features than matched: a missing town or alert
// must show as a failure, never as "not there".
func (p pageInfo) complete(got int) error {
	if p.NumberMatched > got {
		return fmt.Errorf("the answer was cut short: %d of %d features", got, p.NumberMatched)
	}
	return nil
}

// CityPageResponse is a page of the citypageweather-realtime collection: one feature per town.
type CityPageResponse struct {
	pageInfo
	Type     string            `json:"type"`
	Features []CityPageFeature `json:"features"`
}

// CityPageFeature is one town's forecast page.
type CityPageFeature struct {
	ID         string             `json:"id"`
	Geometry   PointGeometry      `json:"geometry"`
	Properties CityPageProperties `json:"properties"`
}

// CityPageProperties holds the fields Medi reads from a town's page. The rest is ignored.
type CityPageProperties struct {
	LastUpdated   string        `json:"lastUpdated"`
	Identifier    string        `json:"identifier"`
	Name          Text          `json:"name"`
	Region        Text          `json:"region"`
	URL           Text          `json:"url"`
	ForecastGroup ForecastGroup `json:"forecastGroup"`
}

// ForecastGroup is the town's text forecast: about 13 periods.
type ForecastGroup struct {
	Timestamp Text             `json:"timestamp"`
	Forecasts []ForecastPeriod `json:"forecasts"`
}

// ForecastPeriod is one period's text, such as "Today" or "Tonight".
type ForecastPeriod struct {
	Period struct {
		TextForecastName Text `json:"textForecastName"`
		Value            Text `json:"value"`
	} `json:"period"`
	TextSummary Text `json:"textSummary"`
}

// AlertResponse is a page of the weather-alerts collection.
type AlertResponse struct {
	pageInfo
	Type     string         `json:"type"`
	Features []AlertFeature `json:"features"`
}

// AlertFeature is one alert for one area. The same alert comes back once per area it covers.
type AlertFeature struct {
	ID         string          `json:"id"`
	Geometry   AlertGeometry   `json:"geometry"`
	Properties AlertProperties `json:"properties"`
}

// AlertProperties holds the fields Medi reads from an alert.
type AlertProperties struct {
	AlertType string `json:"alert_type"`
	// AlertCode names the kind of event and RiskColourEn its level (yellow, orange or red). Either can be missing:
	// the name says the same in words.
	AlertCode           string `json:"alert_code"`
	RiskColourEn        string `json:"risk_colour_en"`
	AlertNameEn         string `json:"alert_name_en"`
	AlertTextEn         string `json:"alert_text_en"`
	PublicationDatetime string `json:"publication_datetime"`
	ExpirationDatetime  string `json:"expiration_datetime"`
	EventEndDatetime    string `json:"event_end_datetime"`
	FeatureNameEn       string `json:"feature_name_en"`
	StatusEn            string `json:"status_en"`
}

// Ring is a closed line of [longitude, latitude] points.
type Ring [][2]float64

// AlertGeometry is a GeoJSON Polygon or MultiPolygon. Polygons holds every polygon; in each, the first ring
// is the outer edge and the rest are holes.
type AlertGeometry struct {
	Type     string
	Polygons [][]Ring
}

// position reads a GeoJSON position, which may have more than two numbers.
type position []float64

func toRings(raw [][]position) ([]Ring, error) {
	rings := make([]Ring, 0, len(raw))
	for _, r := range raw {
		ring := make(Ring, 0, len(r))
		for _, p := range r {
			if len(p) < 2 {
				return nil, fmt.Errorf("a position has %d numbers, want at least 2", len(p))
			}
			ring = append(ring, [2]float64{p[0], p[1]})
		}
		rings = append(rings, ring)
	}
	return rings, nil
}

// UnmarshalJSON reads a Polygon or a MultiPolygon. Any other type, or a null geometry, leaves Polygons empty.
func (g *AlertGeometry) UnmarshalJSON(data []byte) error {
	var head struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	g.Type = head.Type
	g.Polygons = nil
	switch head.Type {
	case "Polygon":
		var raw [][]position
		if err := json.Unmarshal(head.Coordinates, &raw); err != nil {
			return fmt.Errorf("polygon coordinates: %w", err)
		}
		rings, err := toRings(raw)
		if err != nil {
			return err
		}
		g.Polygons = [][]Ring{rings}
	case "MultiPolygon":
		var raw [][][]position
		if err := json.Unmarshal(head.Coordinates, &raw); err != nil {
			return fmt.Errorf("multipolygon coordinates: %w", err)
		}
		for _, poly := range raw {
			rings, err := toRings(poly)
			if err != nil {
				return err
			}
			g.Polygons = append(g.Polygons, rings)
		}
	}
	return nil
}

// Contains reports whether the point lies inside any polygon: inside its outer ring and outside its holes.
func (g AlertGeometry) Contains(latitude, longitude float64) bool {
	for _, poly := range g.Polygons {
		if len(poly) == 0 || !inRing(latitude, longitude, poly[0]) {
			continue
		}
		inHole := false
		for _, hole := range poly[1:] {
			if inRing(latitude, longitude, hole) {
				inHole = true
				break
			}
		}
		if !inHole {
			return true
		}
	}
	return false
}

// inRing is the ray-casting test. Ring points are [longitude, latitude].
func inRing(lat, lon float64, ring Ring) bool {
	inside := false
	n := len(ring)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		yi, xi := ring[i][1], ring[i][0]
		yj, xj := ring[j][1], ring[j][0]
		if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}
