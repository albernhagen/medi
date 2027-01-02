package main

import (
	"context"
	"errors"
	"time"

	"medi/internal/snowmap"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's get_estimated_snow (MEDI-837): NOAA's daily snow analysis at points, from the service behind
// GET /snow/map/point, with its memory and its daily cap. It never calls Open-Meteo.

// estimatedSnowNoData is the status of a place the analysis has no value for.
const estimatedSnowNoData = "no_data"

type getEstimatedSnowResult struct {
	Places []estimatedSnowPlace `json:"places" jsonschema:"one entry for each place asked for, in the same order"`
	Source SnowMapSource        `json:"source" jsonschema:"credit it with the numbers"`
}

type estimatedSnowPlace struct {
	Place       string   `json:"place"`
	Latitude    float64  `json:"latitude"`
	Longitude   float64  `json:"longitude"`
	Status      string   `json:"status" jsonschema:"ok, no_data (the analysis has nothing there) or failed (this place could not be done this time)"`
	Reason      string   `json:"reason,omitempty" jsonschema:"why a number is null"`
	DepthInches *float64 `json:"depthInches" jsonschema:"estimated snow depth; 0 means no snow"`
	WaterInches *float64 `json:"waterInches" jsonschema:"estimated water held in the snow"`
	// The times are the analysis's, one for each number.
	DepthValidAt *time.Time `json:"depthValidAt" jsonschema:"the time the depth is for, in UTC"`
	WaterValidAt *time.Time `json:"waterValidAt" jsonschema:"the time the water is for, in UTC"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_estimated_snow",
			Title: "Estimated snow on the ground",
			Description: "Returns NOAA's newest daily estimate of the snow depth, and of the water in that snow, at 1 to 10 places in the lower 48 states and in Canada south of about 54 degrees. " +
				"Use it where no snow station is near, or to compare the depth between places. It comes from a model and measurements on a grid of about 1 km, so call it an estimate and give its time. " +
				"get_snowpack has what a station measured and the percent of normal.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)},
		}, app.mcpGetEstimatedSnow)
	})
}

func (app *App) mcpGetEstimatedSnow(ctx context.Context, _ *mcp.CallToolRequest, in getSnowpackInput) (*mcp.CallToolResult, getEstimatedSnowResult, error) {
	if err := checkPlaces(len(in.Places), snowToolMaxPlaces); err != nil {
		return nil, getEstimatedSnowResult{}, err
	}
	points, errs := fewAtOnce(ctx, app, in.Places, snowToolWait, func(place snowToolPlace) (snowmap.Point, error) {
		return app.snowMap.Point(place.Latitude, place.Longitude)
	})
	out := getEstimatedSnowResult{Places: make([]estimatedSnowPlace, len(in.Places)), Source: SnowMapSource{Name: snowmap.SourceName, URL: snowmap.SourceURL}}
	for i, place := range in.Places {
		out.Places[i] = app.newEstimatedSnowPlace(place, points[i], errs[i])
	}
	return nil, out, nil
}

func (app *App) newEstimatedSnowPlace(place snowToolPlace, point snowmap.Point, err error) estimatedSnowPlace {
	out := estimatedSnowPlace{Place: place.label(), Latitude: place.Latitude, Longitude: place.Longitude}
	switch {
	case errors.Is(err, snowmap.ErrInvalidPoint):
		out.Status, out.Reason = snowPlaceFailed, err.Error()
		return out
	case errors.Is(err, snowmap.ErrDailyCap):
		out.Status, out.Reason = snowPlaceFailed, "Medi has used up its calls to NOAA's snow service for today. Places it hasn't looked up already fail until 00:00 UTC, so don't ask again before then."
		return out
	case err != nil:
		// Without the point, as on the site's route.
		app.logger.Error("a snow estimate for Claude failed", "error", err)
		out.Status, out.Reason = snowPlaceFailed, "NOAA's snow service failed or took too long. Ask for this place again in a minute."
		return out
	case point.DepthIn == nil && point.WaterIn == nil:
		out.Status = estimatedSnowNoData
		out.Reason = "NOAA's analysis has nothing here. It covers the lower 48 states and Canada south of about 54 degrees, on land. That doesn't mean no snow."
		return out
	case point.DepthIn == nil || point.WaterIn == nil:
		out.Reason = "NOAA has no usable value here for the number that is null."
	}
	out.Status, out.DepthInches, out.WaterInches = snowPlaceOK, round2Ptr(point.DepthIn), round2Ptr(point.WaterIn)
	out.DepthValidAt, out.WaterValidAt = fetchedAt(point.DepthValidAt), fetchedAt(point.WaterValidAt)
	return out
}
