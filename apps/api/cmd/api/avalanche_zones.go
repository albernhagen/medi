package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// AvalancheZonesResponse is a GeoJSON FeatureCollection of avalanche forecast zones, with three
// extra top-level members: stale, fetchedAt and sources.
type AvalancheZonesResponse struct {
	Type string `json:"type" example:"FeatureCollection"`
	// Stale is true when a source failed and its zones here are a copy older than 30 minutes (under 24 hours).
	Stale bool `json:"stale"`
	// FetchedAt is when the oldest copy among the sources that gave zones was fetched.
	FetchedAt time.Time `json:"fetchedAt"`
	// Sources has avalanche.org and Avalanche Canada: each one's credit and link, and whether it answered.
	Sources  []AvalancheZoneSourceResponse  `json:"sources"`
	Features []AvalancheZoneFeatureResponse `json:"features"`
}

// AvalancheZoneSourceResponse is one source of zones. Show its name and link with its zones.
type AvalancheZoneSourceResponse struct {
	ID   string `json:"id" example:"avalanche-canada" enums:"avalanche-org,avalanche-canada"`
	Name string `json:"name" example:"Avalanche Canada"`
	URL  string `json:"url" example:"https://avalanche.ca/"`
	// Status is ok for a copy under 30 minutes old, stale for an older copy served because the source failed, and failed when the source failed with no copy under 24 hours old: the map then has none of its zones.
	Status string `json:"status" example:"ok" enums:"ok,stale,failed"`
	// FetchedAt is when this source's copy was fetched. Null when failed.
	FetchedAt *time.Time `json:"fetchedAt"`
}

// AvalancheZoneFeatureResponse is one zone as a GeoJSON Feature.
type AvalancheZoneFeatureResponse struct {
	Type string `json:"type" example:"Feature"`
	// ID is the source's own zone id, as text: avalanche.org's number or Avalanche Canada's area id. Unique within one source.
	ID         string                          `json:"id" example:"2690"`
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
	// Source is the id of the source the zone came from; see sources.
	Source string `json:"source" example:"avalanche-org" enums:"avalanche-org,avalanche-canada"`
	// Danger is the zone's single rating, 1 (Low) to 5 (Extreme), for today unless ratingDate is there: avalanche.org's map rating, or the highest of Avalanche Canada's alpine, treeline and below-treeline ratings. Null when the center is off-season, gave no rating, or the rating has expired.
	Danger *int `json:"danger" example:"3"`
	// RatingDate is set when the rating is for a later day than today in the zone's time zone, as from a forecast published in the afternoon: YYYY-MM-DD. Name that day beside the rating.
	RatingDate string `json:"ratingDate,omitempty" example:"2027-01-01"`
	// Link is the center's forecast page. Empty when avalanche.org gave none; a Canadian zone always has one.
	Link string `json:"link" example:"https://avalanche.state.co.us/"`
	// ValidUntil is when the rating expires. Null when the source gave no usable time.
	ValidUntil *time.Time `json:"validUntil"`
}

// AvalancheZoneGeometryResponse is a GeoJSON MultiPolygon: polygons of rings of [longitude, latitude] points.
type AvalancheZoneGeometryResponse struct {
	Type        string           `json:"type" example:"MultiPolygon"`
	Coordinates [][][][2]float64 `json:"coordinates"`
}

// handleGetAvalancheZones godoc
// @Summary Get every avalanche forecast zone's outline with today's danger, or a later day's
// @Description Returns a GeoJSON FeatureCollection of every US avalanche forecast zone on avalanche.org's map and every Canadian forecast area from Avalanche Canada, outlines simplified to within about 200 m, each with its center, zone name, today's danger (null when there is no current rating; a later day's, named in ratingDate, once the center has published tomorrow's forecast) and the center's forecast page. A Canadian zone's danger is the highest of its three elevation bands. Each source has one shared copy, refreshed at most every 30 minutes; while it is fresh the source is not asked again. When a source fails, its copy under 24 hours old is returned with stale true and its status stale. With no such copy the other source's zones still come back and the failed one has status failed in sources. Only when neither source has zones is the answer 503 with code source_unavailable. Each source's name and link are in sources: show them with its zones.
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
		Sources:   make([]AvalancheZoneSourceResponse, 0, len(m.Sources)),
		Features:  make([]AvalancheZoneFeatureResponse, 0, len(m.Zones)),
	}
	for _, src := range m.Sources {
		out := AvalancheZoneSourceResponse{ID: src.ID, Name: src.Name, URL: src.URL, Status: "ok"}
		switch {
		case src.Failed:
			out.Status = "failed"
		case src.Stale:
			out.Status = "stale"
		}
		if !src.FetchedAt.IsZero() {
			at := src.FetchedAt
			out.FetchedAt = &at
		}
		resp.Sources = append(resp.Sources, out)
	}
	for _, z := range m.Zones {
		props := AvalancheZonePropertiesResponse{Center: z.Center, CenterID: z.CenterID, Zone: z.Zone, Source: z.Source, Link: z.Link}
		if z.Danger.Rated() {
			level := int(z.Danger)
			props.Danger, props.RatingDate = &level, z.LaterDate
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
