package main

import (
	"context"
	"net/http"
	"time"

	"medi/internal/avalanchelog"

	"github.com/gin-gonic/gin"
)

// maxActivityReports caps the reports in one answer. The total and the summary count them all.
const maxActivityReports = 200

// AvalancheLog is Medi's stored avalanche reports, near a point or on a map. avalanchelog.Service satisfies it.
type AvalancheLog interface {
	Near(ctx context.Context, latitude, longitude float64, days int, access avalanchelog.Access) (avalanchelog.Found, error)
	NearWithin(ctx context.Context, latitude, longitude float64, days int, access avalanchelog.Access, keep func(avalanchelog.Nearby) bool) (avalanchelog.Found, error)
	Recent(ctx context.Context, latitude, longitude float64) (*avalanchelog.Recent, error)
	Map(ctx context.Context, q avalanchelog.MapQuery, access avalanchelog.Access) (avalanchelog.MapAnswer, error)
}

// GetAvalancheActivityInput defines the query parameters for avalanche activity
type GetAvalancheActivityInput struct {
	Latitude  *float64 `form:"latitude" binding:"required,min=-90,max=90"`
	Longitude *float64 `form:"longitude" binding:"required,min=-180,max=180"`
	Days      int      `form:"days" binding:"required,oneof=7 30"`
}

// AvalancheActivityResponse is what was reported near a point (MEDI-690).
type AvalancheActivityResponse struct {
	Days     int `json:"days" example:"7"`
	RadiusKm int `json:"radiusKm" example:"50"`
	// Reports are newest first, each with the avalanches it saw, if any. At most 200: when more were found,
	// the oldest ones without an avalanche are left out first.
	Reports []ActivityReportResponse `json:"reports"`
	// Total is how many reports were found, including those not listed.
	Total   int                           `json:"total" example:"12"`
	Summary ActivityReportSummaryResponse `json:"summary"`
	// Sources credits each source and says how current it is.
	Sources []ActivitySourceResponse `json:"sources"`
}

// ActivityReportResponse is one report. Title, region, text and weakLayers are a stranger's plain text: show
// them as text, never as HTML. The poster's name is never included.
type ActivityReportResponse struct {
	// Source is the ID of the entry in sources the report came from.
	Source string `json:"source" example:"avcan"`
	ID     string `json:"id" example:"0d6f1c2e-1111-4a5b-9c1d-000000000001"`
	// URL is the original report, or the source's page when the report has no known address.
	URL string `json:"url" example:"https://avalanche.ca/min"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date          string  `json:"date" example:"2026-12-24"`
	Latitude      float64 `json:"latitude" example:"51.3"`
	Longitude     float64 `json:"longitude" example:"-117.52"`
	DistanceMiles float64 `json:"distanceMiles" example:"4.2"`
	Title         string  `json:"title"`
	Region        string  `json:"region" example:"Selkirks"`
	// Text keeps its line breaks.
	Text         string `json:"text"`
	SawAvalanche bool   `json:"sawAvalanche"`
	// Instability are the signs of instability the observer reported; empty when nobody said.
	Instability []ActivitySignResponse `json:"instability"`
	// WeakLayers is what the observer said about weak layers, as plain text with its line breaks; empty when
	// nothing was said. Only CAIC's field reports have it.
	WeakLayers string `json:"weakLayers"`
	// ApproximateLocation is true when the source hides the exact place, so the position and the distance are
	// only roughly right.
	ApproximateLocation bool `json:"approximateLocation"`
	// Caught and Killed count people over the whole report; null when the source didn't say.
	Caught *int `json:"caught" extensions:"x-nullable"`
	Killed *int `json:"killed" extensions:"x-nullable"`
	// Incident is true when the source marked the report as an accident or a close call, or its observer was
	// caught in an avalanche. Only CAIC says so.
	Incident   bool                        `json:"incident"`
	Avalanches []ActivityAvalancheResponse `json:"avalanches"`
}

// ActivitySignResponse is one sign of instability, in Medi's codes, the same for every source.
type ActivitySignResponse struct {
	// Sign is cracking, collapsing (also called whumpfing), or none when the observer looked and saw neither.
	Sign string `json:"sign" enums:"cracking,collapsing,none"`
	// Strength is the source's own word for how strong it was; empty when it gives none.
	Strength string `json:"strength" example:"Moderate"`
}

// ActivityAvalancheResponse is one avalanche, in Medi's codes, the same for every source.
type ActivityAvalancheResponse struct {
	// Size is the destructive size, 1 to 5 in halves; null when not known.
	Size *float64 `json:"size" extensions:"x-nullable" example:"2.5"`
	// RelativeSize is R1 to R5 as a number; null when not given.
	RelativeSize *float64 `json:"relativeSize" extensions:"x-nullable"`
	Trigger      string   `json:"trigger" enums:"natural,person,explosive,other,unknown"`
	// Type is slab, loose, cornice or glide; empty when not known.
	Type string `json:"type" example:"slab"`
	// Problem is a code such as stormSlab, windSlab or looseWet; empty when not known.
	Problem string `json:"problem" example:"stormSlab"`
	// Aspects are compass points: N, NE, E, SE, S, SW, W or NW.
	Aspects []string `json:"aspects" example:"N,NE"`
	// Elevations are belowTreeline, nearTreeline or aboveTreeline.
	Elevations []string `json:"elevations" example:"aboveTreeline"`
}

// ActivitySummaryResponse counts every avalanche found, listed or not.
type ActivitySummaryResponse struct {
	Avalanches int `json:"avalanches" example:"5"`
	// LargestSize is the largest destructive size; null when no avalanche has one.
	LargestSize *float64 `json:"largestSize" extensions:"x-nullable" example:"2.5"`
	// PersonTriggered is how many avalanches people set off.
	PersonTriggered int `json:"personTriggered" example:"1"`
	// Rose counts avalanches by aspect and elevation band, without the empty cells. An avalanche on two
	// aspects counts under both.
	Rose []ActivityRoseResponse `json:"rose"`
}

// ActivityReportSummaryResponse also counts the field reports found, listed or not.
type ActivityReportSummaryResponse struct {
	ActivitySummaryResponse
	// Reports counts the field reports. A CAIC avalanche listed by itself, without one, is in reports and total
	// but not in this count, also when it has text.
	Reports int `json:"reports" example:"12"`
	// ReportsWithCracking and ReportsWithCollapsing count the reports with that sign of instability.
	ReportsWithCracking   int `json:"reportsWithCracking" example:"3"`
	ReportsWithCollapsing int `json:"reportsWithCollapsing" example:"2"`
}

// ActivityRoseResponse is one cell of the rose.
type ActivityRoseResponse struct {
	// Aspect is a compass point, or unknown.
	Aspect string `json:"aspect" example:"NE"`
	// Elevation is belowTreeline, nearTreeline, aboveTreeline or unknown.
	Elevation string `json:"elevation" example:"aboveTreeline"`
	Count     int    `json:"count" example:"2"`
}

// ActivitySourceResponse credits one source.
type ActivitySourceResponse struct {
	ID   string `json:"id" example:"avcan"`
	Name string `json:"name" example:"Avalanche Canada Mountain Information Network"`
	URL  string `json:"url" example:"https://avalanche.ca/min"`
	// Status is ok when the source was read in the last 30 minutes, stale when its stored reports are older
	// or some of the days asked for are not read yet, and failed when it was never read, so an empty answer says nothing.
	Status string `json:"status" enums:"ok,stale,failed"`
	// CollectedAt is when the source was last read; null when it never was.
	CollectedAt *time.Time `json:"collectedAt" extensions:"x-nullable"`
}

// handleGetAvalancheActivity godoc
// @Summary Get avalanche activity near a point
// @Description Returns the avalanches and field reports within 50 km of a point over the last 7 or 30 days, newest first, at most 200, each with the signs of instability and weak layers the observer reported, and with counts over all of them and each source's credit and status. It is served from Medi's own store, which is collected again when it is more than 30 minutes old; when that fails the stored reports come back with the source marked stale. The sources are Avalanche Canada's public reports and, in and near Colorado, the avalanches and field reports sent to CAIC. Only the accounts that may read CAIC's Regional Discussion get CAIC's: for any other account they are not in the reports, the counts or the sources. 503 with code store_unavailable means the store can't be read.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(51.3014)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-117.52)
// @Param days query int true "How many days back" Enums(7, 30)
// @Success 200 {object} AvalancheActivityResponse
// @Failure 400 {object} ErrorResponse
// @Failure 503 {object} ErrorResponse
// @Router /avalanche/activity [get]
func (app *App) handleGetAvalancheActivity(c *gin.Context) {
	// The answer depends on the account: never let a cache share it.
	c.Header("Cache-Control", "private, no-store")
	var input GetAvalancheActivityInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	// Only this route, the map's and Claude's list_nearby_avalanches give access to CAIC's reports (ADR-0327,
	// ADR-0338, ADR-0345).
	access := avalanchelog.Access{CAIC: app.isCAICReader(c.Request.Context())}
	found, err := app.avalancheLog.Near(c.Request.Context(), *input.Latitude, *input.Longitude, input.Days, access)
	if err != nil {
		app.logger.Error("failed to read avalanche activity", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "avalanche activity can't be read right now", Code: "store_unavailable"})
		return
	}
	c.JSON(http.StatusOK, toAvalancheActivityResponse(found, input.Days))
}

func toAvalancheActivityResponse(found avalanchelog.Found, days int) AvalancheActivityResponse {
	fieldReports := avalanchelog.OnlyFieldReports(found.Reports)
	resp := AvalancheActivityResponse{
		Days: days, RadiusKm: avalanchelog.RadiusKm, Total: len(found.Reports),
		Reports: []ActivityReportResponse{}, Sources: toActivitySources(found.Credits),
		Summary: ActivityReportSummaryResponse{
			ActivitySummaryResponse: toActivitySummary(avalanchelog.Summarise(found.Reports)), Reports: len(fieldReports),
			ReportsWithCracking:   avalanchelog.WithSign(fieldReports, avalanchelog.SignCracking),
			ReportsWithCollapsing: avalanchelog.WithSign(fieldReports, avalanchelog.SignCollapsing),
		},
	}
	for _, r := range avalanchelog.Newest(found.Reports, maxActivityReports) {
		item := ActivityReportResponse{
			Source: r.Source, ID: r.SourceID, URL: r.URL, Date: r.ObservedOn, Latitude: r.Latitude, Longitude: r.Longitude,
			DistanceMiles: r.DistanceMiles(),
			Title:         r.Title, Region: r.Region, Text: r.Text, SawAvalanche: r.SawAvalanche, Caught: r.Caught, Killed: r.Killed, Incident: r.Incident,
			Instability: []ActivitySignResponse{}, WeakLayers: r.WeakLayers, ApproximateLocation: r.ApproximateLocation,
			Avalanches: []ActivityAvalancheResponse{},
		}
		for _, sign := range r.Signs {
			item.Instability = append(item.Instability, ActivitySignResponse{Sign: sign.Code, Strength: sign.Strength})
		}
		for _, a := range r.Avalanches {
			item.Avalanches = append(item.Avalanches, ActivityAvalancheResponse{
				Size: a.DestructiveSize, RelativeSize: a.RelativeSize, Trigger: a.Trigger, Type: a.Type, Problem: a.Problem,
				Aspects: append([]string{}, a.Aspects...), Elevations: append([]string{}, a.Elevations...),
			})
		}
		resp.Reports = append(resp.Reports, item)
	}
	return resp
}

func toActivitySummary(summary avalanchelog.Summary) ActivitySummaryResponse {
	resp := ActivitySummaryResponse{Avalanches: summary.Avalanches, LargestSize: summary.LargestSize,
		PersonTriggered: summary.PersonTriggered, Rose: []ActivityRoseResponse{}}
	for _, cell := range summary.Rose {
		resp.Rose = append(resp.Rose, ActivityRoseResponse(cell))
	}
	return resp
}

func toActivitySources(credits []avalanchelog.Credit) []ActivitySourceResponse {
	resp := []ActivitySourceResponse{}
	for _, credit := range credits {
		source := ActivitySourceResponse{ID: credit.ID, Name: credit.Name, URL: credit.URL, Status: credit.Status}
		if !credit.CollectedAt.IsZero() {
			source.CollectedAt = &credit.CollectedAt
		}
		resp = append(resp, source)
	}
	return resp
}
