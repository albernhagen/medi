package avcan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

const (
	// maxAreasBytes bounds the forecast areas answer (about 175 KB when recorded on 2026-12-29).
	maxAreasBytes = 4 << 20
	// maxProductsBytes bounds the forecast products answer (about 215 KB when recorded on 2026-12-29).
	maxProductsBytes = 8 << 20
)

// AreasResponse is every forecast area's outline (GET /forecasts/en/areas): a GeoJSON
// FeatureCollection. Recorded on 2026-12-29 it had 25 areas, all MultiPolygons.
type AreasResponse struct {
	Features []AreaFeature `json:"features"`
}

// AreaFeature is one forecast area. ID matches a forecast product's area.id.
type AreaFeature struct {
	ID       string       `json:"id"`
	Geometry AreaGeometry `json:"geometry"`
}

// AreaGeometry is an area's outline: a GeoJSON Polygon or MultiPolygon of [longitude, latitude]
// points. Any other type has no polygons.
type AreaGeometry struct {
	polygons [][][][2]float64
}

// Polygons returns each polygon's rings, as a GeoJSON MultiPolygon holds them: one Polygon is one
// entry. In each polygon the first ring is the outline and any others are holes.
func (g *AreaGeometry) Polygons() [][][][2]float64 {
	return g.polygons
}

func (g *AreaGeometry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	g.polygons = nil
	// A point may carry a third number, its height: only longitude and latitude are kept.
	var multi [][][][]float64
	switch raw.Type {
	case "MultiPolygon":
		if err := json.Unmarshal(raw.Coordinates, &multi); err != nil {
			return fmt.Errorf("avalanche canada area outline: %w", err)
		}
	case "Polygon":
		var one [][][]float64
		if err := json.Unmarshal(raw.Coordinates, &one); err != nil {
			return fmt.Errorf("avalanche canada area outline: %w", err)
		}
		multi = [][][][]float64{one}
	default:
		return nil
	}
	for _, polygon := range multi {
		rings := make([][][2]float64, 0, len(polygon))
		for _, ring := range polygon {
			points := make([][2]float64, 0, len(ring))
			for _, p := range ring {
				if len(p) < 2 {
					return fmt.Errorf("avalanche canada area outline: a point has %d numbers", len(p))
				}
				points = append(points, [2]float64{p[0], p[1]})
			}
			rings = append(rings, points)
		}
		g.polygons = append(g.polygons, rings)
	}
	return nil
}

// GetForecastAreas fetches the outline of every forecast area. Any status but 200 is an error.
func (c *Client) GetForecastAreas() (*AreasResponse, error) {
	body, err := c.get(context.Background(), c.baseURL+"/forecasts/en/areas", maxAreasBytes, "forecast areas")
	if err != nil {
		return nil, err
	}
	var out AreasResponse
	if err := json.Unmarshal(body, &out); err != nil {
		c.logger.Error("failed to decode avalanche canada forecast areas", "error", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &out, nil
}

// GetForecastProducts fetches today's forecast for every area (GET /forecasts/en/products). Each
// entry has the same layout as the point forecast, and its area.id names its outline. Any status
// but 200 is an error.
func (c *Client) GetForecastProducts() ([]PointForecastResponse, error) {
	return c.products(context.Background(), "", "forecast products")
}

// GetForecastProductsAt fetches every forecast that was valid at a past time, in the same layout. The date
// option is not in Avalanche Canada's documentation; it answered back to December 2022 when checked on
// 2026-12-30 (MEDI-680). A time with no forecast gives none. Any status but 200 is an error.
func (c *Client) GetForecastProductsAt(ctx context.Context, at time.Time) ([]PointForecastResponse, error) {
	return c.products(ctx, "?"+url.Values{"date": {at.UTC().Format(time.RFC3339)}}.Encode(), "past forecast products")
}

// products fetches the forecast products with a query, which is empty or starts with "?".
func (c *Client) products(ctx context.Context, query, what string) ([]PointForecastResponse, error) {
	body, err := c.get(ctx, c.baseURL+"/forecasts/en/products"+query, maxProductsBytes, what)
	if err != nil {
		return nil, err
	}
	var out []PointForecastResponse
	if err := json.Unmarshal(body, &out); err != nil {
		c.logger.Error("failed to decode avalanche canada forecast products", "error", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return out, nil
}
