package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"medi/internal/snowmap"

	"github.com/gin-gonic/gin"
)

// SnowMapService is what the snow map routes need; *snowmap.Service satisfies it.
type SnowMapService interface {
	Tile(t snowmap.Tile) ([]byte, error)
	Point(latitude, longitude float64) (snowmap.Point, error)
}

// SnowMapPointResponse is the body of GET /snow/map/point: NOAA's daily snow analysis at a point.
type SnowMapPointResponse struct {
	// DepthInches is the snow depth. It is null when NOAA has no data at the point, and 0 when it has no snow.
	DepthInches *float64 `json:"depthInches" extensions:"x-nullable" example:"34.25"`
	// WaterInches is the water in the snow. It is null when NOAA has no usable value at the point.
	WaterInches *float64 `json:"waterInches" extensions:"x-nullable" example:"11.73"`
	// DepthValidAt and WaterValidAt are the times each analysis is for, in UTC. They are normally the same.
	DepthValidAt time.Time     `json:"depthValidAt" example:"2026-12-31T12:00:00Z"`
	WaterValidAt time.Time     `json:"waterValidAt" example:"2026-12-31T12:00:00Z"`
	Units        SnowMapUnits  `json:"units"`
	Source       SnowMapSource `json:"source"`
}

// SnowMapUnits names the units of the response.
type SnowMapUnits struct {
	Snow string `json:"snow" example:"in"`
}

// SnowMapSource is NOAA's credit, to show with the numbers and the map.
type SnowMapSource struct {
	Name string `json:"name" example:"NOAA National Weather Service, National Operational Hydrologic Remote Sensing Center"`
	URL  string `json:"url" example:"https://www.nohrsc.noaa.gov/nsa/"`
}

// handleGetSnowMapTile godoc
// @Summary Get a map tile of snow depth or snow water
// @Description A picture of NOAA's daily snow analysis for one standard web map tile (EPSG:3857, y counted from the north): a PNG of 1024 by 1024 pixels, transparent where there is no data. It covers the lower 48 states and Canada to about 54 degrees north, on a grid of about 1 km. Zoom 7 already shows every cell, so a map enlarges it beyond that. A tile is kept in memory until NOAA has a new analysis, which Medi checks at most hourly. A failed request to NOAA is tried once more before the answer is 502.
// @Tags snow
// @Produce png
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param layer path string true "The map" Enums(depth, water)
// @Param z path int true "Zoom" minimum(4) maximum(7) example(7)
// @Param x path int true "Tile column, from 0 in the west to 2^z - 1" example(25)
// @Param y path int true "Tile row, from 0 in the north to 2^z - 1" example(49)
// @Success 200 {file} file "PNG picture"
// @Failure 400 {object} ErrorResponse "unknown layer, or zoom, x or y out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 502 {object} ErrorResponse "NOAA's snow service failed (code source_failed)"
// @Router /snow/map/{layer}/{z}/{x}/{y} [get]
func (app *App) handleGetSnowMapTile(c *gin.Context) {
	t := snowmap.Tile{Layer: snowmap.Layer(c.Param("layer"))}
	for name, to := range map[string]*int{"z": &t.Z, "x": &t.X, "y": &t.Y} {
		var err error
		if *to, err = strconv.Atoi(c.Param(name)); err != nil {
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: "zoom, x and y must be whole numbers"})
			return
		}
	}
	picture, err := app.snowMap.Tile(t)
	if err != nil {
		app.snowMapError(c, err)
		return
	}
	// The picture is the same for everyone. Private, because the route needs a sign-in.
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "image/png", picture)
}

// handleGetSnowMapPoint godoc
// @Summary Get snow depth and snow water at a point
// @Description What NOAA's daily snow analysis has for the point's cell of about 1 km, in inches to two decimals: the snow depth and the water in it (snow water equivalent). A value is null where NOAA has no data, as at sea or north of about 54 degrees, never 0 or a negative number; 0 means no snow. The water is also null when it is more than the depth, which can't be right. The point is rounded to a thousandth of a degree. An answer is kept in memory until NOAA has a new analysis, which Medi checks at most hourly. It is an estimate from a model and measurements, not a reading at the point.
// @Tags snow
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Success 200 {object} SnowMapPointResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 502 {object} ErrorResponse "NOAA's snow service failed (code source_failed)"
// @Router /snow/map/point [get]
func (app *App) handleGetSnowMapPoint(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	point, err := app.snowMap.Point(*input.Latitude, *input.Longitude)
	if err != nil {
		app.snowMapError(c, err)
		return
	}
	c.JSON(http.StatusOK, SnowMapPointResponse{
		DepthInches: round2Ptr(point.DepthIn), WaterInches: round2Ptr(point.WaterIn),
		DepthValidAt: point.DepthValidAt, WaterValidAt: point.WaterValidAt,
		Units:  SnowMapUnits{Snow: "in"},
		Source: SnowMapSource{Name: snowmap.SourceName, URL: snowmap.SourceURL},
	})
}

func (app *App) snowMapError(c *gin.Context, err error) {
	if errors.Is(err, snowmap.ErrInvalidTile) || errors.Is(err, snowmap.ErrInvalidPoint) {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	app.logger.Error("failed to get the snow map", "error", err)
	c.JSON(http.StatusBadGateway, ErrorResponse{Error: "NOAA's snow service failed", Code: "source_failed"})
}
