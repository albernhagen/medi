package main

import (
	"errors"
	"net/http"

	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// SnowStationsMapResponse is the body of GET /snow/stations/map: every SNOTEL station, and near British
// Columbia every station of the province's, around a point.
type SnowStationsMapResponse struct {
	// Stations has at most 60 entries, nearest first, all within 50 miles. Empty, not an error, when none is.
	Stations []MapSnowStation     `json:"stations"`
	Units    SnowStationsMapUnits `json:"units"`
	// Sources are the sources asked, SNOTEL first, each with its credit and whether it failed this time.
	// British Columbia's is listed only for a point near the province; its attribution must be shown with
	// its stations.
	Sources []SnowStationsSource `json:"sources"`
}

// MapSnowStation is one station on the map and its latest readings. A value the station did not send is
// null, never 0.
type MapSnowStation struct {
	ID string `json:"id" example:"713"`
	// Network is "SNOTEL" or "BC snow station".
	Network   string  `json:"network" example:"SNOTEL"`
	Name      string  `json:"name" example:"Red Mountain Pass"`
	Latitude  float64 `json:"latitude" example:"37.89168"`
	Longitude float64 `json:"longitude" example:"-107.71389"`
	// ElevationFeet is null when the source gave none.
	ElevationFeet *float64 `json:"elevationFeet" example:"11060"`
	// DistanceMiles is from the asked point, in a straight line, to one decimal.
	DistanceMiles float64 `json:"distanceMiles" example:"0.5"`
	// DepthInches is the snow depth.
	DepthInches *float64 `json:"depthInches" example:"48"`
	// NewSnow24hInches is the rise in depth over the 24 hours before the reading, never below 0.
	NewSnow24hInches *float64 `json:"newSnow24hInches" example:"4"`
	// WaterInches is the snow water equivalent.
	WaterInches *float64 `json:"waterInches" example:"12.4"`
	// Date is the station's day the readings are from, as on GET /snow/stations.
	Date string `json:"date" example:"2026-12-26"`
	URL  string `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
}

// SnowStationsMapUnits names the units of the response.
type SnowStationsMapUnits struct {
	Snow      string `json:"snow" example:"in"`
	Elevation string `json:"elevation" example:"ft"`
	Distance  string `json:"distance" example:"mi"`
}

// handleGetSnowStationsMap godoc
// @Summary Get every snow station within 50 miles of a point, with its latest readings, for a map
// @Description Up to 60 active stations that report snow, within 50 miles in a straight line, nearest first: SNOTEL stations and, near British Columbia, the province's Automated Snow Weather Stations (network "BC snow station"). Each has its snow depth, the rise in depth over 24 hours (never below 0), snow water equivalent and the reading's date. A value the station did not send is null, never 0. A SNOTEL station with no reading in the last 3 days, or a British Columbia station with none in the last 48 hours, is left out. sources lists each source asked with its credit, and marks it failed when its list or readings could not be fetched; the other source's stations still come back. When no station comes back and SNOTEL's station list or the readings of every station in range failed, the answer is 502. No station in range, as in the eastern US, is an empty list. All SNOTEL readings come from one outside request, kept for 1 hour; one API process makes at most 1,000 of these requests in a UTC day, after which SNOTEL is marked failed. Station lists are cached for 24 hours.
// @Tags snow
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Success 200 {object} SnowStationsMapResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 502 {object} ErrorResponse "the station sources failed (code source_failed)"
// @Router /snow/stations/map [get]
func (app *App) handleGetSnowStationsMap(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	got, err := app.snowDepthService.GetMapStations(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, snowpack.ErrInvalidLatitude), errors.Is(err, snowpack.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		default:
			app.logger.Error("failed to get snow stations for the map", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the snow station source failed", Code: "source_failed"})
		}
		return
	}
	c.JSON(http.StatusOK, newSnowStationsMapResponse(got))
}

func newSnowStationsMapResponse(got snowpack.MapStations) SnowStationsMapResponse {
	resp := SnowStationsMapResponse{
		Stations: make([]MapSnowStation, len(got.Stations)),
		Units:    SnowStationsMapUnits{Snow: "in", Elevation: "ft", Distance: "mi"},
		Sources:  newSnowStationsSources(got.Sources),
	}
	for i, r := range got.Stations {
		st := r.Station
		// Both networks' adapters leave the elevation 0 when the source gives none.
		var elevation *float64
		if st.ElevationFt != 0 {
			elevation = &st.ElevationFt
		}
		resp.Stations[i] = MapSnowStation{
			ID: st.ID, Network: st.Network, Name: st.Name, Latitude: st.Latitude, Longitude: st.Longitude,
			ElevationFeet: elevation, DistanceMiles: st.DistanceMiles, DepthInches: r.DepthIn,
			NewSnow24hInches: r.NewSnow24hIn, WaterInches: r.WaterIn, Date: r.Date, URL: st.URL,
		}
	}
	return resp
}
