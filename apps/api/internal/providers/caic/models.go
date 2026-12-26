package caic

import (
	"encoding/json"
	"fmt"
	"time"
)

// Product is one item of CAIC's products list. Only the fields Medi reads are kept: the
// polygons and media are left out.
type Product struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// AreaID is the id of the area feature the product covers.
	AreaID         string    `json:"areaId"`
	IssueDateTime  time.Time `json:"issueDateTime"`
	ExpiryDateTime time.Time `json:"expiryDateTime"`
	PublicTitle    string    `json:"publicTitle"`
	Title          string    `json:"title"`
	Headline       string    `json:"headline"`
	// Message is HTML.
	Message string `json:"message"`
}

// AreaCollection is CAIC's GeoJSON FeatureCollection of the areas its products cover.
type AreaCollection struct {
	Features []AreaFeature `json:"features"`
}

// AreaFeature is one area. Properties.ID matches a Product's AreaID.
type AreaFeature struct {
	Properties AreaProperties `json:"properties"`
	Geometry   AreaGeometry   `json:"geometry"`
}

// AreaProperties holds the area's id.
type AreaProperties struct {
	ID string `json:"id"`
}

// AreaGeometry is a Polygon or MultiPolygon in longitude, latitude order. Each polygon is its
// outer ring followed by its holes.
type AreaGeometry struct {
	Type     string
	Polygons [][][][2]float64
}

// UnmarshalJSON reads a Polygon or a MultiPolygon. Any other type is an error.
func (g *AreaGeometry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	g.Type = raw.Type
	switch raw.Type {
	case "Polygon":
		var p [][][2]float64
		if err := json.Unmarshal(raw.Coordinates, &p); err != nil {
			return err
		}
		g.Polygons = [][][][2]float64{p}
	case "MultiPolygon":
		if err := json.Unmarshal(raw.Coordinates, &g.Polygons); err != nil {
			return err
		}
	}
	// Any other type holds no area: it contains no point, and the other features still count.
	return nil
}

// Contains reports whether the point is inside one of the polygons and outside its holes.
func (g AreaGeometry) Contains(latitude, longitude float64) bool {
	for _, polygon := range g.Polygons {
		if len(polygon) == 0 || !inRing(latitude, longitude, polygon[0]) {
			continue
		}
		inHole := false
		for _, hole := range polygon[1:] {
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

// inRing casts a ray from the point. Rings are [longitude, latitude] pairs.
func inRing(lat, lon float64, ring [][2]float64) bool {
	inside := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		yi, xi := ring[i][1], ring[i][0]
		yj, xj := ring[j][1], ring[j][0]
		if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
			inside = !inside
		}
	}
	return inside
}

// RobotsResponse is what the site answered for /robots.txt: its status and, for a 200, its body.
type RobotsResponse struct {
	StatusCode int
	Body       string
}

// StatusError is a non-200 answer from CAIC's products API.
type StatusError struct {
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("CAIC answered HTTP %d", e.StatusCode)
}
