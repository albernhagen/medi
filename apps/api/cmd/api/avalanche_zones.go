package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// AvalancheZonesResponse is a GeoJSON FeatureCollection of avalanche forecast zones, with two
// extra top-level members: stale and fetchedAt.
type AvalancheZonesResponse struct {
	Type string `json:"type" example:"FeatureCollection"`
	// Stale is true when avalanche.org failed and this copy is older than 30 minutes (under 24 hours).
	Stale bool `json:"stale"`
	// FetchedAt is when avalanche.org gave this copy.
	FetchedAt time.Time                      `json:"fetchedAt"`
	Features  []AvalancheZoneFeatureResponse `json:"features"`
}

// AvalancheZoneFeatureResponse is one zone as a GeoJSON Feature.
type AvalancheZoneFeatureResponse struct {
	Type string `json:"type" example:"Feature"`
	// ID is avalanche.org's zone id.
	ID         int                             `json:"id" example:"2690"`
	Properties AvalancheZonePropertiesResponse `json:"properties"`
	Geometry   AvalancheZoneGeometryResponse   `json:"geometry"`
}

// AvalancheZonePropertiesResponse describes one zone.
type AvalancheZonePropertiesResponse struct {
	// Center is the avalanche center's name.
	Center   string `json:"center" example:"Colorado Avalanche Information Center"`
	CenterID string `json:"centerId" example:"CAIC"`
	// Zone is the forecast zone's name.
	Zone string `json:"zone" example:"Aspen"`
	// Danger is today's single rating for the zone, 1 (Low) to 5 (Extreme). Null when the center is off-season, gave no rating, or the rating has expired.
	Danger *int `json:"danger" example:"3"`
	// Link is the center's forecast page. Empty when avalanche.org gave none.
	Link string `json:"link" example:"https://avalanche.state.co.us/"`
	// ValidUntil is when the rating expires. Null when avalanche.org gave no usable time.
	ValidUntil *time.Time `json:"validUntil"`
}

// AvalancheZoneGeometryResponse is a GeoJSON MultiPolygon: polygons of rings of [longitude, latitude] points.
type AvalancheZoneGeometryResponse struct {
	Type        string           `json:"type" example:"MultiPolygon"`
	Coordinates [][][][2]float64 `json:"coordinates" swaggertype:"array,number"`
}

// handleGetAvalancheZones godoc
// @Summary Get every avalanche forecast zone's outline with today's danger
// @Description Returns a GeoJSON FeatureCollection of every US avalanche forecast zone on avalanche.org's map, outlines simplified to within about 200 m, each with its center, zone name, today's danger (null when there is no current rating) and the center's forecast page. One shared copy is refreshed at most every 30 minutes. When avalanche.org fails, a copy under 24 hours old is returned with stale true; otherwise 503 with code source_unavailable. Canadian zones are not included.
// @Tags avalanche
// @Produce json
// @Success 200 {object} AvalancheZonesResponse
// @Failure 503 {object} map[string]string
// @Router /avalanche/zones [get]
func (app *App) handleGetAvalancheZones(c *gin.Context) {
	zones, err := app.avalancheZonesService.GetZones()
	if err != nil {
		if !errors.Is(err, avalanche.ErrZonesUnavailable) {
			app.logger.Error("failed to get avalanche zones", "error", err)
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "the avalanche zone map is unavailable", "code": "source_unavailable"})
		return
	}
	c.JSON(http.StatusOK, toAvalancheZonesResponse(zones))
}

func toAvalancheZonesResponse(m *avalanche.ZoneMap) AvalancheZonesResponse {
	resp := AvalancheZonesResponse{
		Type:      "FeatureCollection",
		Stale:     m.Stale,
		FetchedAt: m.FetchedAt,
		Features:  make([]AvalancheZoneFeatureResponse, 0, len(m.Zones)),
	}
	for _, z := range m.Zones {
		props := AvalancheZonePropertiesResponse{Center: z.Center, CenterID: z.CenterID, Zone: z.Zone, Link: z.Link}
		if z.Danger.Rated() {
			level := int(z.Danger)
			props.Danger = &level
		}
		if !z.ValidUntil.IsZero() {
			until := z.ValidUntil
			props.ValidUntil = &until
		}
		resp.Features = append(resp.Features, AvalancheZoneFeatureResponse{
			Type:       "Feature",
			ID:         z.ID,
			Properties: props,
			Geometry:   AvalancheZoneGeometryResponse{Type: "MultiPolygon", Coordinates: z.Polygons},
		})
	}
	return resp
}
