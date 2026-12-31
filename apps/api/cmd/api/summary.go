package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"medi/internal/summary"
	"medi/internal/types"

	"github.com/gin-gonic/gin"
)

// summaryTimeout bounds one request: building the sources, then Claude (30 seconds a try, one retry).
const summaryTimeout = 75 * time.Second

// Statuses of GET /areas/{id}/summary.
const (
	summaryReady         = "ready"
	summaryLimitReached  = "limit_reached"
	summaryUnavailable   = "unavailable"
	summaryNotConfigured = "not_configured"
)

// SummaryService is the stored-or-new summary for one bundle; *summary.Service satisfies it.
type SummaryService interface {
	Get(ctx context.Context, b *summary.Bundle) (summary.Answer, error)
}

// SummaryBundler gathers the sources for one forecast point; *summary.Builder satisfies it.
type SummaryBundler interface {
	Build(point types.ForecastPoint) (*summary.Bundle, error)
}

// AreaSummaryResponse is the body of GET /areas/{id}/summary.
type AreaSummaryResponse struct {
	AreaID string `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	// Status is ready, limit_reached (the day's Claude calls are used up; Summary is the last one when
	// its avalanche forecast is still current), unavailable (no summary could be made or its forecast
	// has expired) or not_configured (no Claude key).
	Status string `json:"status" example:"ready" enums:"ready,limit_reached,unavailable,not_configured"`
	// Summary is up to three sentences; left out when there is none to show.
	Summary     string                `json:"summary,omitempty" example:"Light snow overnight, danger Moderate."`
	Suggestions *AreaSummarySuggested `json:"suggestions,omitempty"`
	// Watch and Gaps are short notes: what to watch for, and what the sources did not say.
	Watch []string `json:"watch,omitempty"`
	Gaps  []string `json:"gaps,omitempty"`
	// CreatedAt is when the summary was made, in UTC.
	CreatedAt *time.Time `json:"createdAt,omitempty" example:"2026-12-27T14:00:00Z"`
	// ForecastURL links to the avalanche center's forecast; left out when the area has none.
	ForecastURL string `json:"forecastUrl,omitempty"`
}

// AreaSummarySuggested holds the aspects and elevation bands to ride and to avoid.
type AreaSummarySuggested struct {
	Ride []AreaSummarySuggestion `json:"ride"`
	// Avoid has one item for each avalanche problem and each danger rating of Considerable or higher,
	// built from the avalanche center's forecast.
	Avoid []AreaSummarySuggestion `json:"avoid"`
}

// AreaSummarySuggestion is one line to ride or avoid: where, and the reason.
type AreaSummarySuggestion struct {
	// Title is the avalanche problem or danger rating of an avoid item; empty for ride items.
	Title string `json:"title" example:"Wind Slab"`
	// Where is the places in words; empty when Medi can read none of a problem's locations.
	Where  string             `json:"where" example:"N to E, above treeline"`
	Places []AreaSummaryPlace `json:"places"`
	Reason string             `json:"reason"`
}

// AreaSummaryPlace is a set of aspects that all apply in each of the elevation bands.
type AreaSummaryPlace struct {
	Aspects []string `json:"aspects" example:"N,NE,E" enums:"N,NE,E,SE,S,SW,W,NW"`
	// Bands are relative to treeline.
	Bands []string `json:"bands" example:"above" enums:"below,near,above"`
}

// handleGetAreaSummary godoc
// @Summary      An AI summary and suggestions for a saved area
// @Description  For one of the signed-in user's areas: a short summary of the conditions, the aspects and elevations to ride and to avoid, when it was made and the avalanche center's forecast link. It is its own call, apart from the forecast and the glance, because Claude can take several seconds. One summary is shared by every area with the same point, time zone and avalanche zone, and kept for hours. Status is ready, limit_reached (the day's Claude calls are used up; the last summary comes back when its avalanche forecast is still current), unavailable or not_configured (no Claude key). Another user's area answers 404, like a missing one.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      200            {object}  AreaSummaryResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable)"
// @Router       /areas/{id}/summary [get]
func (app *App) handleGetAreaSummary(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	area, err := app.areasService.Get(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	resp := AreaSummaryResponse{AreaID: area.ID, Status: summaryUnavailable}
	if app.summaryService == nil || app.summaryBundles == nil {
		resp.Status = summaryNotConfigured
		c.JSON(http.StatusOK, resp)
		return
	}

	// Not cancelled when the caller leaves (the web server gives up after 45 seconds): the Claude call
	// is already counted and paid for, so it finishes and the summary is stored for the next request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), summaryTimeout)
	defer cancel()
	point, err := app.locationService.GetForecastPoint(area.Latitude, area.Longitude)
	if err != nil || point == nil {
		app.logger.Error("failed to look up the point of a saved area for its summary", "error", err)
		c.JSON(http.StatusOK, resp)
		return
	}
	bundle, err := app.summaryBundles.Build(*point)
	if err != nil {
		app.logger.Error("failed to gather the sources for an area's summary", "error", err)
		c.JSON(http.StatusOK, resp)
		return
	}
	resp.ForecastURL = bundle.Avalanche.URL

	answer, err := app.summaryService.Get(ctx, bundle)
	switch {
	case errors.Is(err, summary.ErrNotStored):
		// The summary was made but not kept: the next request pays for another call.
		app.logger.Error("a new summary could not be stored", "error", err)
	case errors.Is(err, summary.ErrDatedNotStored):
		// The summary is stored, so the next request makes no call; only the day's copy is missing.
		app.logger.Error("the dated copy of a new summary could not be stored", "error", err)
	case err != nil:
		app.logger.Error("the summary service failed", "error", err)
		c.JSON(http.StatusOK, resp)
		return
	}
	resp.fill(answer)
	if resp.Status == summaryUnavailable {
		if answer.Cause != nil {
			app.logger.Error("no summary could be made", "error", answer.Cause)
		} else {
			app.logger.Info("no summary to show: the avalanche forecast has expired", "status", string(answer.Status))
		}
	}
	c.JSON(http.StatusOK, resp)
}

// fill sets the status and, when the answer has one, the summary from a service answer.
func (r *AreaSummaryResponse) fill(a summary.Answer) {
	switch {
	case errors.Is(a.Cause, summary.ErrNotConfigured):
		r.Status = summaryNotConfigured
	case errors.Is(a.Cause, summary.ErrLimitReached):
		r.Status = summaryLimitReached
	case a.Status == summary.StatusNew || a.Status == summary.StatusStored:
		r.Status = summaryReady
	default:
		r.Status = summaryUnavailable
	}
	// Only a summary the service vouched for is shown: new, stored, or the last one with a current forecast.
	if a.Conditions == nil || a.Status == summary.StatusOutOfDate || a.Status == summary.StatusNone {
		return
	}
	cond := a.Conditions
	r.Summary = cond.Summary
	r.Suggestions = &AreaSummarySuggested{Ride: suggestionsOf(cond.Ride), Avoid: suggestionsOf(cond.Avoid)}
	r.Watch = cond.Watch
	r.Gaps = cond.Gaps
	made := a.MadeAt.UTC()
	r.CreatedAt = &made
}

func suggestionsOf(in []summary.Suggestion) []AreaSummarySuggestion {
	out := make([]AreaSummarySuggestion, 0, len(in))
	for _, s := range in {
		places := make([]AreaSummaryPlace, 0, len(s.Places))
		for _, p := range s.Places {
			places = append(places, AreaSummaryPlace{Aspects: p.Aspects, Bands: p.Bands})
		}
		out = append(out, AreaSummarySuggestion{Title: s.Title, Where: summary.Where(s.Places), Places: places, Reason: s.Reason})
	}
	return out
}
