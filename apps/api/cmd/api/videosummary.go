package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"medi/internal/summary"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"

	"github.com/gin-gonic/gin"
)

// VideoSummaryService is the newest stored summary for a place, or a new one when nothing is stored;
// *videosummary.Service satisfies it. Its error comes with a Newest video unless the store can't be read.
type VideoSummaryService interface {
	Get(ctx context.Context, p videosummary.Place) (videosummary.Shown, error)
}

// AreaVideoSummaryResponse is the body of GET /areas/{id}/video-summary.
type AreaVideoSummaryResponse struct {
	AreaID string `json:"areaId" example:"q3Xk9TzP2mLwR8sVb1Yc"`
	// Video is the video the summary comes from, which may be days old; null when Medi has no summary for the
	// area. That never means he said nothing about it.
	Video *AreaVideo `json:"video" extensions:"x-nullable"`
	// NewestVideo is the newest video Medi knows, when the summary isn't from it or there is no summary. Left
	// out when the summary is from it, and when Medi knows no video.
	NewestVideo *AreaVideo `json:"newestVideo,omitempty"`
	// Summary is the takeaway, one or two plain sentences of at most 30 words; left out when there is
	// nothing to show, when Medi could not check it but has lines to show, and when restOfState is the only
	// line. The fields below are the
	// lines after it, each left out when the video says nothing for it or the line failed a check.
	Summary string `json:"summary,omitempty" example:"The next storm is Jan 9 to 10, and he doubts the forecast for it."`
	// Storms are at most 4, in date order.
	Storms []AreaVideoStorm `json:"storms,omitempty"`
	// Amounts are the ones he says, each with its place and period.
	Amounts string `json:"amounts,omitempty" example:"No amount for the Elk Mountains. The Front Range could see 5 to 9 inches by Jan 10."`
	// DependsOn is how sure he is and what has to happen first.
	DependsOn string `json:"dependsOn,omitempty" example:"Not sure. The snow only comes if the storm tracks south."`
	// Changed is what he says moved since his last video.
	Changed            string `json:"changed,omitempty" example:"The Jan 9 storm is slower than the day before."`
	WindAndTemperature string `json:"windAndTemperature,omitempty" example:"Colder behind the storm on Jan 11."`
	// RestOfState is what he says for the other parts of the area's state or province, at most 50 words. The
	// page shows it as "Rest of" State.
	RestOfState string `json:"restOfState,omitempty" example:"He favors the north: 6 to 10 inches at Steamboat by Jan 10. The Front Range misses out."`
	// State is the area's state or province; left out without restOfState.
	State string `json:"state,omitempty" example:"Colorado"`
}

// AreaVideoStorm is one storm the video names.
type AreaVideoStorm struct {
	When string `json:"when" example:"Jan 9 to 10"`
	What string `json:"what" example:"The storm he is watching for Colorado."`
}

// AreaVideo is one Chris Tomer video.
type AreaVideo struct {
	Title       string    `json:"title" example:"Mountain Weather Update 12/30"`
	URL         string    `json:"url" example:"https://www.youtube.com/watch?v=abcdefghijk"`
	PublishedAt time.Time `json:"publishedAt" example:"2026-12-30T16:30:00Z"`
}

// videoSummaryTimeout bounds one video summary request. Its answer may be longer than an area summary's, so a try may
// take 50 seconds (anthropic.LongestRequest): this holds a try and its retry, under Cloud Run's 120 seconds.
const videoSummaryTimeout = 110 * time.Second

// handleGetAreaVideoSummary godoc
// @Summary      What Chris Tomer says for a saved area
// @Description  For one of the signed-in user's areas: the newest AI summary Medi has of what a "Mountain Weather Update" video says for the area's part of its state, its state and the storms that reach it: a takeaway, then short lines for the storms, how much, how sure he is, what changed, wind and temperature, and the rest of the state, with the video's title, date and YouTube link. Areas in one county share it, and a county without one of its own shows another's in the same mountain region. It may be from an earlier video: newestVideo is then the newest one, which has no summary for the area yet. It is its own call because Claude can take several seconds when nothing is stored for an area; otherwise it asks Claude for nothing. Video is null when Medi has no summary for the area, for any reason. Another user's area answers 404, like a missing one.
// @Tags         areas
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Param        id             path      string  true  "Area ID"
// @Success      200            {object}  AreaVideoSummaryResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      404            {object}  ErrorResponse  "no such area for this user (code not_found)"
// @Failure      503            {object}  ErrorResponse  "the saved areas can't be read (code areas_unavailable), or the area's point or its stored summaries can't (code video_summary_unavailable)"
// @Router       /areas/{id}/video-summary [get]
func (app *App) handleGetAreaVideoSummary(c *gin.Context) {
	user, ok := areasUser(c)
	if !ok {
		return
	}
	area, err := app.areasService.Get(c.Request.Context(), user.UID, c.Param("id"))
	if err != nil {
		app.writeAreasError(c, err)
		return
	}
	resp := AreaVideoSummaryResponse{AreaID: area.ID}
	if app.videoSummaries == nil {
		c.JSON(http.StatusOK, resp)
		return
	}
	point, err := app.locationService.GetForecastPoint(area.Latitude, area.Longitude)
	if err != nil || point == nil {
		app.logger.Error("failed to look up the point of a saved area for its video summary", "error", err)
		c.JSON(http.StatusServiceUnavailable, videoSummaryUnavailable)
		return
	}
	place, ok := videosummary.PlaceOf(point.Location)
	if !ok {
		c.JSON(http.StatusOK, resp)
		return
	}
	// Not cancelled when the caller leaves: the Claude request is already counted and paid for.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), videoSummaryTimeout)
	defer cancel()
	shown, err := app.videoSummaries.Get(ctx, place)
	switch {
	case err != nil && shown.Newest.ID == "":
		app.logger.Error("the stored video summaries could not be read", "error", err)
		c.JSON(http.StatusServiceUnavailable, videoSummaryUnavailable)
		return
	case errors.Is(err, summary.ErrLimitReached), errors.Is(err, summary.ErrNotConfigured):
		app.logger.Warn("no video summary: no Claude request can be made now", "error", err)
	case err != nil:
		app.logger.Error("no video summary could be made", "error", err)
	}
	resp.fill(shown, place)
	c.JSON(http.StatusOK, resp)
}

var videoSummaryUnavailable = ErrorResponse{Code: "video_summary_unavailable", Error: "Couldn't load what Chris Tomer says"}

// fill sets what is shown for the place and the video it is from, and the newest video when that is another.
func (r *AreaVideoSummaryResponse) fill(shown videosummary.Shown, place videosummary.Place) {
	if newer, ok := shown.Newer(); ok {
		r.NewestVideo = areaVideo(newer)
	}
	if !shown.Found() {
		return
	}
	r.Summary, r.Amounts, r.DependsOn = shown.Takeaway, shown.Amounts, shown.DependsOn
	r.Changed, r.WindAndTemperature = shown.Changed, shown.WindAndTemperature
	if shown.RestOfState != "" {
		r.RestOfState, r.State = shown.RestOfState, place.State
	}
	for _, s := range shown.Storms {
		r.Storms = append(r.Storms, AreaVideoStorm(s))
	}
	r.Video = areaVideo(shown.Video)
}

func areaVideo(v videoforecast.Video) *AreaVideo {
	return &AreaVideo{Title: v.Title, URL: videoforecast.WatchURL(v.ID), PublishedAt: v.PublishedAt.UTC()}
}
