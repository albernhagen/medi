package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"medi/internal/auth"
	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// caicURL is CAIC's site, the link every account sees.
const caicURL = "https://avalanche.state.co.us/"

// caicCenterID is avalanche.org's id for the Colorado Avalanche Information Center.
const caicCenterID = "CAIC"

// AvalancheDiscussionResponse is CAIC's Regional Discussion for a point (MEDI-84, ADR-0068).
type AvalancheDiscussionResponse struct {
	// Status is "shown" (discussion holds the text), "link_only" (this account sees only the link),
	// "paused" (CAIC asked not to be fetched, so Medi stopped for a day), "none" (no region holds
	// the point) or "failed" (CAIC could not be read). Only "shown" has a discussion.
	Status string `json:"status" example:"link_only"`
	// Source is CAIC's site: link to it whatever the status.
	Source AvalancheLinkResponse `json:"source"`
	// Discussion is null unless status is "shown".
	Discussion *RegionalDiscussionResponse `json:"discussion"`
}

// RegionalDiscussionResponse is the text of a Regional Discussion.
type RegionalDiscussionResponse struct {
	Title     string    `json:"title" example:"Central Mountains"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	// Expired is true once expiresAt has passed, or when CAIC gave no expiry time.
	Expired bool `json:"expired"`
	// Content is HTML with only basic formatting tags and http(s) links.
	Content string `json:"content"`
}

// handleGetAvalancheDiscussion godoc
// @Summary Get CAIC's Regional Discussion for a point
// @Description For the accounts MEDI_CAIC_OWNEREMAIL names and those the owner chose on the Admin page, at most 3 in all, and a point whose avalanche.org center is CAIC, returns CAIC's full Regional Discussion with its title, issue and expiry times. Every other account gets status link_only and the link to CAIC's site, and the API asks CAIC nothing. status paused, none or failed also come with the link only. 404 with code not_caic means the point's center is not CAIC.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-106.4453)
// @Success 200 {object} AvalancheDiscussionResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /avalanche/discussion [get]
func (app *App) handleGetAvalancheDiscussion(c *gin.Context) {
	// The answer depends on the account: never let a cache share it.
	c.Header("Cache-Control", "private, no-store")
	var input GetAvalancheForecastInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	resp, err := app.regionalDiscussionFor(c.Request.Context(), *input.Latitude, *input.Longitude)
	switch {
	case errors.Is(err, errNotCAIC):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "not_caic"})
	case err != nil:
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusOK, resp)
	}
}

// errNotCAIC means avalanche.org doesn't give the point to CAIC.
var errNotCAIC = errors.New("CAIC does not forecast this point")

// regionalDiscussionFor answers for the signed-in account of ctx, for GET /avalanche/discussion and for
// Claude's get_regional_discussion. Anyone but a CAIC reader gets link_only, and CAIC is asked nothing. An
// error is errNotCAIC, or avalanche.ErrInvalidLatitude or ErrInvalidLongitude.
func (app *App) regionalDiscussionFor(ctx context.Context, latitude, longitude float64) (AvalancheDiscussionResponse, error) {
	resp := AvalancheDiscussionResponse{
		Status: "link_only",
		Source: AvalancheLinkResponse{Name: "Colorado Avalanche Information Center", URL: caicURL},
	}
	if !app.isCAICReader(ctx) {
		return resp, nil
	}

	// Ask CAIC only for a point avalanche.org gives to CAIC. The forecast is usually cached: the
	// page asked for it first.
	forecast, err := app.avalancheService.GetForecast(latitude, longitude)
	switch {
	case errors.Is(err, avalanche.ErrInvalidLatitude), errors.Is(err, avalanche.ErrInvalidLongitude):
		return resp, err
	case errors.Is(err, avalanche.ErrNoZone), errors.Is(err, avalanche.ErrNoForecast),
		err == nil && forecast != nil && forecast.Center.Id != caicCenterID:
		return resp, errNotCAIC
	case err != nil || forecast == nil:
		app.logger.Error("failed to check the point's avalanche center for the CAIC discussion", "error", err)
		resp.Status = "failed"
		return resp, nil
	}

	d, err := app.regionalDiscussionService.GetRegionalDiscussion(latitude, longitude)
	switch {
	case err == nil:
		resp.Status = "shown"
		resp.Discussion = &RegionalDiscussionResponse{
			Title: d.Title, IssuedAt: d.IssuedAt, ExpiresAt: d.ExpiresAt, Expired: d.Expired, Content: d.Content,
		}
	case errors.Is(err, avalanche.ErrInvalidLatitude), errors.Is(err, avalanche.ErrInvalidLongitude):
		return resp, err
	case errors.Is(err, avalanche.ErrDiscussionPaused):
		resp.Status = "paused"
	case errors.Is(err, avalanche.ErrNoDiscussion):
		resp.Status = "none"
	default:
		app.logger.Error("failed to get the CAIC regional discussion", "error", err)
		resp.Status = "failed"
	}
	return resp, nil
}

// isCAICReader reports whether the signed-in account reads CAIC's full Regional Discussion and the avalanches
// reported to CAIC: MEDI_CAIC_OWNEREMAIL names it, or the owner chose it on the Admin page. When the choices can't be read, an account the setting doesn't name
// gets the link and none of the avalanches.
func (app *App) isCAICReader(ctx context.Context) bool {
	user, ok := auth.UserFrom(ctx)
	if !ok {
		return false
	}
	reads, err := app.invitesService.ReadsCAIC(ctx, user.Email)
	if err != nil {
		app.logger.Error("could not read who the owner chose as CAIC readers", "error", err)
	}
	return reads
}

// errNotCAICReader means the signed-in account may not read CAIC's Regional Discussion, live or saved.
var errNotCAICReader = errors.New("this account can't read CAIC's regional discussion")

// savedDiscussion returns the copy kept for a region and issue date (YYYY-MM-DD in America/Denver); found
// is false when none was stored. Any account but a CAIC reader gets errNotCAICReader before the store is
// read. No route calls it yet: the History view will (MEDI-673).
func (app *App) savedDiscussion(c *gin.Context, regionID, date string) (saved avalanche.SavedDiscussion, found bool, err error) {
	if !app.isCAICReader(c.Request.Context()) {
		return avalanche.SavedDiscussion{}, false, errNotCAICReader
	}
	return app.discussionHistory.Get(c.Request.Context(), regionID, date)
}
