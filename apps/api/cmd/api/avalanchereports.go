package main

import (
	"errors"
	"net/http"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// AvalancheReportsResponse lists public reports near a point (MEDI-77).
type AvalancheReportsResponse struct {
	// Reports are the newest 20 reports within 50 km and 7 days, newest first.
	Reports []AvalancheReportResponse `json:"reports"`
	// Total is how many reports were found, including those not listed.
	Total int `json:"total" example:"15"`
	// Source credits Avalanche Canada's Mountain Information Network, where the public posts them.
	Source AvalancheLinkResponse `json:"source"`
}

// AvalancheReportResponse is one report a member of the public posted. Title and comments are a
// stranger's plain text: show them as text, never as HTML. The poster's name is never included.
type AvalancheReportResponse struct {
	ID string `json:"id" example:"0d6f1c2e-1111-4a5b-9c1d-000000000001"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date          string  `json:"date" example:"2026-12-24"`
	DistanceMiles float64 `json:"distanceMiles" example:"4.2"`
	Title         string  `json:"title"`
	Region        string  `json:"region" example:"Selkirks"`
	// Activities are codes: skiing, snowmobiling, snowboarding, snowshoeing, iceClimbing, mountaineering, snowbiking or other.
	Activities   []string `json:"activities"`
	SawAvalanche bool     `json:"sawAvalanche"`
	// Instability are codes: none, windLoading, whumpfing, shootingCracks or newSnow.
	Instability []string `json:"instability"`
	// Comments are plain text; line breaks are kept.
	Comments   string                      `json:"comments"`
	Avalanches []AvalancheReportedResponse `json:"avalanches"`
}

// AvalancheReportedResponse is one avalanche a report saw, in Avalanche Canada's codes.
type AvalancheReportedResponse struct {
	Size      string `json:"size" example:"1"`
	Aspect    string `json:"aspect" example:"N, NE"`
	Elevation string `json:"elevation" example:"belowTreeline"`
	Trigger   string `json:"trigger" example:"natural"`
	Problem   string `json:"problem" example:"stormSlab"`
}

// avalancheCanadaReportsURL is the Mountain Information Network's public page.
const avalancheCanadaReportsURL = "https://avalanche.ca/min"

// handleGetAvalancheReports godoc
// @Summary Get public avalanche reports near a point
// @Description Returns the reports members of the public posted to Avalanche Canada's Mountain Information Network within 50 km and 7 days of a point, newest first, at most 20, with the total found. They are not Avalanche Canada's forecasts. A point outside Canada gets an empty list. They come from Medi's store, so for 6 hours a failure at Avalanche Canada still lists the stored ones. 502 with code source_failed means Avalanche Canada fails and the stored reports are older than that or none is near, or the store failed.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(51.3014)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-117.52)
// @Success 200 {object} AvalancheReportsResponse
// @Failure 400 {object} map[string]string
// @Failure 502 {object} map[string]string
// @Router /avalanche/reports [get]
func (app *App) handleGetAvalancheReports(c *gin.Context) {
	var input GetAvalancheForecastInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	reports, err := app.reportsService.GetPublicReports(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, avalanche.ErrInvalidLatitude), errors.Is(err, avalanche.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			app.logger.Error("failed to get public avalanche reports", "error", err)
			c.JSON(http.StatusBadGateway, gin.H{"error": "the public reports source failed", "code": "source_failed"})
		}
		return
	}

	c.JSON(http.StatusOK, toAvalancheReportsResponse(reports))
}

func toAvalancheReportsResponse(r *avalanche.PublicReports) AvalancheReportsResponse {
	resp := AvalancheReportsResponse{
		Reports: make([]AvalancheReportResponse, 0, len(r.Reports)),
		Total:   r.Total,
		Source:  AvalancheLinkResponse{Name: "Avalanche Canada Mountain Information Network", URL: avalancheCanadaReportsURL},
	}
	for _, p := range r.Reports {
		item := AvalancheReportResponse{
			ID:            p.ID,
			Date:          p.Date,
			DistanceMiles: p.DistanceMiles,
			Title:         p.Title,
			Region:        p.Region,
			Activities:    append([]string{}, p.Activities...),
			SawAvalanche:  p.SawAvalanche,
			Instability:   append([]string{}, p.Instability...),
			Comments:      p.Comments,
			Avalanches:    make([]AvalancheReportedResponse, 0, len(p.Avalanches)),
		}
		for _, a := range p.Avalanches {
			item.Avalanches = append(item.Avalanches, AvalancheReportedResponse{
				Size: a.Size, Aspect: a.Aspect, Elevation: a.Elevation, Trigger: a.Trigger, Problem: a.Problem,
			})
		}
		resp.Reports = append(resp.Reports, item)
	}
	return resp
}
