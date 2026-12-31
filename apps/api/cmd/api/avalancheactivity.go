package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"medi/internal/avalanchelog"

	"github.com/gin-gonic/gin"
)

// maxActivityReports caps the reports in one answer. The summary still counts them all.
const maxActivityReports = 200

const errorCodeAvalanchesDown = "avalanche_activity_unavailable"

// AvalancheLog returns the stored avalanches and field reports near a point (MEDI-690).
type AvalancheLog interface {
	Near(ctx context.Context, latitude, longitude float64, days int) (*avalanchelog.Activity, error)
}

// GetAvalancheActivityInput is the query of GET /avalanche/activity.
type GetAvalancheActivityInput struct {
	Latitude  *float64 `form:"latitude" binding:"required"`
	Longitude *float64 `form:"longitude" binding:"required"`
	Days      int      `form:"days" binding:"required,oneof=7 30"`
}

// AvalancheActivityResponse is what is stored within 50 km of a point.
type AvalancheActivityResponse struct {
	Days     int `json:"days" example:"7"`
	RadiusKm int `json:"radiusKm" example:"50"`
	// Reports are the newest 200, newest first. A report that saw no avalanche has an empty list.
	Reports []ActivityReportResponse `json:"reports"`
	// Total is how many reports were found, including those not listed.
	Total int `json:"total" example:"15"`
	// Summary counts every report found, listed or not.
	Summary ActivitySummaryResponse  `json:"summary"`
	Sources []ActivitySourceResponse `json:"sources"`
}

// ActivityReportResponse is one report. Title, region and text are a stranger's plain text: show them
// as text, never as HTML. Who posted it is never included.
type ActivityReportResponse struct {
	// Source is the id of one of the answer's sources.
	Source string `json:"source" example:"avcan"`
	ID     string `json:"id" example:"0d6f1c2e-1111-4a5b-9c1d-000000000001"`
	// URL links to the original, or to the source's public page.
	URL string `json:"url" example:"https://avalanche.ca/min"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date          string  `json:"date" example:"2026-12-24"`
	Latitude      float64 `json:"latitude" example:"51.3"`
	Longitude     float64 `json:"longitude" example:"-117.52"`
	DistanceMiles float64 `json:"distanceMiles" example:"4.2"`
	Title         string  `json:"title"`
	Region        string  `json:"region" example:"Selkirks"`
	// Text keeps its line breaks.
	Text string `json:"text"`
	// Caught and Killed count people; null when the source doesn't say.
	Caught     *int                        `json:"caught"`
	Killed     *int                        `json:"killed"`
	Avalanches []ActivityAvalancheResponse `json:"avalanches"`
}

// ActivityAvalancheResponse is one avalanche in Medi's codes. Empty text means the source didn't say.
type ActivityAvalancheResponse struct {
	// Size is the destructive size, 1 to 5; null when not given.
	Size         *float64 `json:"size" example:"2.5"`
	RelativeSize string   `json:"relativeSize" example:"R2"`
	Trigger      string   `json:"trigger" enums:"natural,person,explosive,other,unknown"`
	// Type is slab, loose, cornice or glide.
	Type string `json:"type" example:"slab"`
	// Aspects are compass points: N, NE, E, SE, S, SW, W, NW.
	Aspects []string `json:"aspects"`
	// Band is below, near or above treeline.
	Band    string `json:"band" example:"above"`
	Problem string `json:"problem" example:"storm_slab"`
}

// ActivitySummaryResponse counts the avalanches.
type ActivitySummaryResponse struct {
	Avalanches int `json:"avalanches" example:"3"`
	// LargestSize is null when no avalanche has a size.
	LargestSize *float64 `json:"largestSize" example:"2.5"`
	// PersonTriggered is how many a person set off.
	PersonTriggered int `json:"personTriggered" example:"1"`
	// Rose counts avalanches by aspect and elevation band, without the zeros. An avalanche on two
	// aspects counts in both. Aspect or band is empty where the report didn't say.
	Rose []ActivityRoseResponse `json:"rose"`
}

// ActivityRoseResponse is one petal of the rose.
type ActivityRoseResponse struct {
	Aspect string `json:"aspect" example:"NE"`
	Band   string `json:"band" example:"above"`
	Count  int    `json:"count" example:"2"`
}

// ActivitySourceResponse credits a source and says how current its reports are.
type ActivitySourceResponse struct {
	ID   string `json:"id" example:"avcan"`
	Name string `json:"name" example:"Avalanche Canada Mountain Information Network"`
	URL  string `json:"url" example:"https://avalanche.ca/min"`
	// Status is ok; stale when the last collection is over 30 minutes old because newer ones failed; or
	// failed when none has worked.
	Status string `json:"status" enums:"ok,stale,failed"`
	// CollectedAt is when the source was last collected; null when it never was.
	CollectedAt *time.Time `json:"collectedAt"`
}

// handleGetAvalancheActivity godoc
// @Summary Get avalanches and field reports near a point
// @Description Returns the stored avalanches and field reports within 50 km of a point from the last 7 or 30 days, newest first, at most 200, with a summary of them all and a credit for each source. Reports a source took down are left out. A source whose newest collection failed has status stale and its stored reports are still listed.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(51.3014)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-117.52)
// @Param days query integer true "Days back" Enums(7, 30)
// @Success 200 {object} AvalancheActivityResponse
// @Failure 400 {object} ErrorResponse
// @Failure 503 {object} ErrorResponse
// @Router /avalanche/activity [get]
func (app *App) handleGetAvalancheActivity(c *gin.Context) {
	var input GetAvalancheActivityInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "latitude, longitude and days (7 or 30) are required", Code: errorCodeInvalidRequest})
		return
	}
	activity, err := app.avalancheLog.Near(c.Request.Context(), *input.Latitude, *input.Longitude, input.Days)
	switch {
	case errors.Is(err, avalanchelog.ErrInvalidLatitude), errors.Is(err, avalanchelog.ErrInvalidLongitude):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: errorCodeInvalidPoint})
	case err != nil:
		app.logger.Error("failed to get avalanche activity", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "avalanche activity can't be reached right now", Code: errorCodeAvalanchesDown})
	default:
		c.JSON(http.StatusOK, toAvalancheActivityResponse(activity, input.Days))
	}
}

func toAvalancheActivityResponse(a *avalanchelog.Activity, days int) AvalancheActivityResponse {
	summary := avalanchelog.Summarize(a.Reports)
	resp := AvalancheActivityResponse{
		Days:     days,
		RadiusKm: avalanchelog.RadiusKm,
		Reports:  []ActivityReportResponse{},
		Total:    len(a.Reports),
		Summary: ActivitySummaryResponse{
			Avalanches:      summary.Avalanches,
			LargestSize:     knownSize(summary.LargestSize),
			PersonTriggered: summary.PersonTriggered,
			Rose:            []ActivityRoseResponse{},
		},
		Sources: []ActivitySourceResponse{},
	}
	for _, p := range summary.Rose {
		resp.Summary.Rose = append(resp.Summary.Rose, ActivityRoseResponse{Aspect: p.Aspect, Band: string(p.Band), Count: p.Count})
	}
	for _, s := range a.Sources {
		source := ActivitySourceResponse{ID: s.ID, Name: s.Name, URL: s.URL, Status: string(s.Status)}
		if !s.CollectedAt.IsZero() {
			source.CollectedAt = &s.CollectedAt
		}
		resp.Sources = append(resp.Sources, source)
	}
	for _, r := range a.Reports[:min(len(a.Reports), maxActivityReports)] {
		item := ActivityReportResponse{
			Source:        r.Source,
			ID:            r.SourceID,
			URL:           r.URL,
			Date:          r.Date,
			Latitude:      r.Latitude,
			Longitude:     r.Longitude,
			DistanceMiles: r.DistanceMiles(),
			Title:         r.Title,
			Region:        r.Region,
			Text:          r.Text,
			Caught:        r.Caught,
			Killed:        r.Killed,
			Avalanches:    []ActivityAvalancheResponse{},
		}
		for _, v := range r.Avalanches {
			item.Avalanches = append(item.Avalanches, ActivityAvalancheResponse{
				Size:         knownSize(v.Size),
				RelativeSize: v.RelativeSize,
				Trigger:      string(v.Trigger),
				Type:         v.Type,
				Aspects:      append([]string{}, v.Aspects...),
				Band:         string(v.Band),
				Problem:      v.Problem,
			})
		}
		resp.Reports = append(resp.Reports, item)
	}
	return resp
}

// knownSize is nil for a size that wasn't given.
func knownSize(size float64) *float64 {
	if size == 0 {
		return nil
	}
	return &size
}
