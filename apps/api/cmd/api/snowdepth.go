package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// errorCodeNoStation is the code of the 404 when no SNOTEL station is within 25 miles.
const errorCodeNoStation = "no_station"

// SnowDepthResponse is the body of GET /snow/depth: the snow depth measured at the nearest SNOTEL station.
type SnowDepthResponse struct {
	Station SnowDepthStation `json:"station"`
	// Days are the last 30 days, oldest first, ending on the station's today. A day with no reading is null.
	Days []SnowDepthDay `json:"days"`
	// Latest is the newest day with a reading; null when none of the 30 days has one.
	Latest    *SnowDepthDay   `json:"latest"`
	Units     SnowDepthUnits  `json:"units"`
	Source    SnowDepthSource `json:"source"`
	FetchedAt time.Time       `json:"fetchedAt" example:"2026-12-27T15:00:00Z"`
}

// SnowDepthStation is the SNOTEL station the depths come from.
type SnowDepthStation struct {
	ID        string  `json:"id" example:"713"`
	Triplet   string  `json:"triplet" example:"713:CO:SNTL"`
	Name      string  `json:"name" example:"Red Mountain Pass"`
	Elevation float64 `json:"elevation" example:"11060"`
	Latitude  float64 `json:"latitude" example:"37.89168"`
	Longitude float64 `json:"longitude" example:"-107.71389"`
	// Distance is from the asked point, in a straight line.
	Distance float64 `json:"distance" example:"0.5"`
	URL      string  `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
}

// SnowDepthDay is one day's measured depth. Depth is null when there is no reading, never 0.
type SnowDepthDay struct {
	Date  string   `json:"date" example:"2026-12-26"`
	Depth *float64 `json:"depth" example:"44"`
}

// SnowDepthUnits names the units of the response.
type SnowDepthUnits struct {
	Depth     string `json:"depth" example:"in"`
	Elevation string `json:"elevation" example:"ft"`
	Distance  string `json:"distance" example:"mi"`
}

// SnowDepthSource credits the data.
type SnowDepthSource struct {
	Name string `json:"name" example:"USDA NRCS SNOTEL"`
	URL  string `json:"url" example:"https://wcc.sc.egov.usda.gov/"`
}

// handleGetSnowDepth godoc
// @Summary Get the last 30 days of measured snow depth at the nearest SNOTEL station
// @Description The nearest active SNOTEL station that reports snow depth, at most 25 miles away in a straight line, and its daily snow depth in inches for the last 30 days, oldest first, ending on the station's today (often not reported yet). A day with no reading is null, never 0; values are not smoothed or corrected. When the nearest station has no reading in the 30 days the next nearest is used, trying at most 3; when none has one, the nearest comes back with every day null. The station list is cached for 24 hours and each station's days for 1 hour.
// @Tags snow
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Success 200 {object} SnowDepthResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 404 {object} ErrorResponse "no SNOTEL station within 25 miles (code no_station), normal outside the western US and Alaska"
// @Failure 502 {object} ErrorResponse "the SNOTEL source failed (code source_failed)"
// @Router /snow/depth [get]
func (app *App) handleGetSnowDepth(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	d, err := app.snowDepthService.GetSnowDepth(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, snowpack.ErrInvalidLatitude), errors.Is(err, snowpack.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		case errors.Is(err, snowpack.ErrNoStation):
			c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: errorCodeNoStation})
		default:
			app.logger.Error("failed to get snow depth", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the SNOTEL source failed", Code: "source_failed"})
		}
		return
	}
	c.JSON(http.StatusOK, newSnowDepthResponse(d))
}

func newSnowDepthResponse(d *snowpack.SnowDepth) SnowDepthResponse {
	st := d.Station
	resp := SnowDepthResponse{
		Station: SnowDepthStation{
			ID: st.ID, Triplet: st.Triplet, Name: st.Name, Elevation: st.ElevationFt,
			Latitude: st.Latitude, Longitude: st.Longitude, Distance: st.DistanceMiles, URL: st.URL,
		},
		Days:      make([]SnowDepthDay, len(d.Days)),
		Units:     SnowDepthUnits{Depth: "in", Elevation: "ft", Distance: "mi"},
		Source:    SnowDepthSource{Name: snowpack.SourceName, URL: snowpack.SourceURL},
		FetchedAt: d.FetchedAt.UTC(),
	}
	for i, day := range d.Days {
		resp.Days[i] = SnowDepthDay{Date: day.Date, Depth: day.DepthIn}
	}
	if d.Latest != nil {
		resp.Latest = &SnowDepthDay{Date: d.Latest.Date, Depth: d.Latest.DepthIn}
	}
	return resp
}
