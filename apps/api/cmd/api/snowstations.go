package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// SnowStationsResponse is the body of GET /snow/stations: the SNOTEL stations near a point with their latest
// readings.
type SnowStationsResponse struct {
	// Stations has at most 3 entries, nearest first, all within 15 miles. Empty, not an error, when none is.
	Stations []SnowStation `json:"stations"`
	// Unavailable has the stations in range whose readings could not be fetched this time, nearest first.
	// Empty when every station answered. A station with no reading in the last 3 days is not listed here.
	Unavailable []UnavailableSnowStation `json:"unavailable"`
	Units       SnowStationsUnits        `json:"units"`
	Source      SnowDepthSource          `json:"source"`
}

// UnavailableSnowStation is a nearby station whose source call failed, so it has no readings in this answer.
type UnavailableSnowStation struct {
	ID            string  `json:"id" example:"538"`
	Name          string  `json:"name" example:"Idarado"`
	ElevationFeet float64 `json:"elevationFeet" example:"9800"`
	DistanceMiles float64 `json:"distanceMiles" example:"2.6"`
	URL           string  `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=538"`
}

// SnowStation is one SNOTEL station and its latest daily readings. A value the station did not send is
// null, never 0.
type SnowStation struct {
	ID            string  `json:"id" example:"713"`
	Name          string  `json:"name" example:"Red Mountain Pass"`
	ElevationFeet float64 `json:"elevationFeet" example:"11060"`
	// DistanceMiles is from the asked point, in a straight line, to one decimal.
	DistanceMiles float64 `json:"distanceMiles" example:"0.5"`
	Latitude      float64 `json:"latitude" example:"37.89168"`
	Longitude     float64 `json:"longitude" example:"-107.71389"`
	URL           string  `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
	// Date is the station's day the readings are from, at most 3 days before its today.
	Date string `json:"date" example:"2026-12-26"`
	// DepthInches is the snow depth.
	DepthInches *float64 `json:"depthInches" example:"48"`
	// NewSnow24hInches is the rise in depth from the day before Date, never below 0.
	NewSnow24hInches *float64 `json:"newSnow24hInches" example:"4"`
	// NewSnow3dInches is the rise in depth from 3 days before Date, never below 0.
	NewSnow3dInches *float64 `json:"newSnow3dInches" example:"5"`
	// NewSnow7dInches is the rise in depth from 7 days before Date, never below 0.
	NewSnow7dInches *float64 `json:"newSnow7dInches" example:"5"`
	// WaterInches is the snow water equivalent.
	WaterInches *float64 `json:"waterInches" example:"12.4"`
	// AirTempF is the observed air temperature.
	AirTempF  *float64  `json:"airTempF" example:"14"`
	FetchedAt time.Time `json:"fetchedAt" example:"2026-12-27T15:00:00Z"`
}

// SnowStationsUnits names the units of the response.
type SnowStationsUnits struct {
	Snow        string `json:"snow" example:"in"`
	Temperature string `json:"temperature" example:"F"`
	Elevation   string `json:"elevation" example:"ft"`
	Distance    string `json:"distance" example:"mi"`
}

// handleGetSnowStations godoc
// @Summary Get the SNOTEL stations near a point with their latest readings
// @Description Up to 3 active SNOTEL stations that report snow depth, within 15 miles in a straight line, nearest first. Each has its newest day's snow depth, the rise in depth over 24 hours, 3 days and 7 days (never below 0), snow water equivalent and observed air temperature. A value the station did not send is null, never 0. A station with no reading in the last 3 days is left out. A station whose source call failed is left out of stations and named in unavailable; when every station in range fails the answer is 502. The stations are asked at the same time. No station in range, as in Canada or the eastern US, is an empty list. The station list is cached for 24 hours and each station's readings for 1 hour.
// @Tags snow
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Success 200 {object} SnowStationsResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 502 {object} ErrorResponse "the SNOTEL source failed (code source_failed)"
// @Router /snow/stations [get]
func (app *App) handleGetSnowStations(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	got, err := app.snowDepthService.GetNearbyStations(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, snowpack.ErrInvalidLatitude), errors.Is(err, snowpack.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		default:
			app.logger.Error("failed to get snow stations", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the SNOTEL source failed", Code: "source_failed"})
		}
		return
	}
	c.JSON(http.StatusOK, newSnowStationsResponse(got))
}

func newSnowStationsResponse(nearby snowpack.NearbyStations) SnowStationsResponse {
	got := nearby.Stations
	resp := SnowStationsResponse{
		Stations:    make([]SnowStation, len(got)),
		Unavailable: make([]UnavailableSnowStation, len(nearby.Unavailable)),
		Units:       SnowStationsUnits{Snow: "in", Temperature: "F", Elevation: "ft", Distance: "mi"},
		Source:      SnowDepthSource{Name: snowpack.SourceName, URL: snowpack.SourceURL},
	}
	for i, r := range got {
		st := r.Station
		resp.Stations[i] = SnowStation{
			ID: st.ID, Name: st.Name, ElevationFeet: st.ElevationFt, DistanceMiles: st.DistanceMiles,
			Latitude: st.Latitude, Longitude: st.Longitude, URL: st.URL,
			Date: r.Date, DepthInches: r.DepthIn,
			NewSnow24hInches: r.NewSnow24hIn, NewSnow3dInches: r.NewSnow3dIn, NewSnow7dInches: r.NewSnow7dIn,
			WaterInches: r.WaterIn, AirTempF: r.AirTempF, FetchedAt: r.FetchedAt.UTC(),
		}
	}
	for i, st := range nearby.Unavailable {
		resp.Unavailable[i] = UnavailableSnowStation{
			ID: st.ID, Name: st.Name, ElevationFeet: st.ElevationFt, DistanceMiles: st.DistanceMiles, URL: st.URL,
		}
	}
	return resp
}
