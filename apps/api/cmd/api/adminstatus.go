package main

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/adminstatus/firestorestatus"
	"medi/internal/areas/firestoreareas"
	"medi/internal/config"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/firestorerest"
	"medi/internal/invites"
	"medi/internal/officialplaces"
	"medi/internal/placecandidates"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary/firestorecalls"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"

	"github.com/gin-gonic/gin"
)

// AdminStatusService reads the state of the daily jobs and caps (internal/adminstatus).
type AdminStatusService interface {
	Read(ctx context.Context) adminstatus.Status
	// ReadForPage also lists the candidate official places and counts the newest video's summaries, for the Admin
	// page only: Claude's tool gets nothing from another user's areas.
	ReadForPage(ctx context.Context) adminstatus.Status
}

// JobStatus is one daily job's last run. It never holds an error's text.
type JobStatus struct {
	Job string `json:"job" enums:"morning_email,forecast_check,tomer_video" example:"morning_email"`
	// State is no_record when no run is recorded yet, and unknown when the record can't be read.
	State string `json:"state" enums:"worked,failed,no_record,unknown" example:"worked"`
	// FinishedAt is when the last run ended, absent with no_record and unknown.
	FinishedAt *time.Time `json:"finishedAt,omitempty" example:"2026-12-31T14:30:12Z"`
	// Late is true when that is more than 26 hours ago.
	Late bool `json:"late" example:"false"`
}

// CapStatus is today's use of one daily cap.
type CapStatus struct {
	Name  string `json:"name" enums:"open_meteo_site,open_meteo_email,claude,welcome_emails" example:"claude"`
	Limit int    `json:"limit" example:"40"`
	// Used is absent when the day's count can't be read.
	Used *int `json:"used,omitempty" example:"7"`
	// Reached is true when one more use no longer fits, so Medi makes none until dayEndsAt.
	Reached bool `json:"reached" example:"false"`
}

// AdminStatusResponse is the jobs and caps of GET /admin/status, and what Claude's get_admin_status answers.
type AdminStatusResponse struct {
	Jobs []JobStatus `json:"jobs"`
	Caps []CapStatus `json:"caps"`
	// DayEndsAt is the next midnight UTC, when every count starts again at 0.
	DayEndsAt time.Time `json:"dayEndsAt" example:"2027-01-01T00:00:00Z"`
}

// PlaceCandidate is a spot two or more users saved as a custom place. It names no user and no saved point.
type PlaceCandidate struct {
	// Name is the name most of those users gave it, or Unnamed spot.
	Name string `json:"name" example:"Secret Bowl"`
	// Latitude and Longitude are the middle of their areas, to 2 decimals.
	Latitude  float64 `json:"latitude" example:"37.91"`
	Longitude float64 `json:"longitude" example:"-107.71"`
	// ElevationFeet is to the nearest 100 ft, absent when none of the areas has a stored elevation.
	ElevationFeet *float64 `json:"elevationFeet,omitempty" example:"11200"`
	Users         int      `json:"users" example:"3"`
}

// TomerVideoStatus is how far the summaries of Chris Tomer's newest video are. Areas in one county share a
// summary. It holds no text of a summary or a transcript, and no county or area.
type TomerVideoStatus struct {
	// PublishedAt is when the newest video came out, absent when none is stored.
	PublishedAt *time.Time `json:"publishedAt,omitempty" example:"2026-12-31T16:00:00Z"`
	// Written is how many counties with a saved area have a summary of it.
	Written int `json:"written" example:"4"`
	// Refused are the counties with none because Claude's answers broke a rule, by rule, most counties first.
	Refused []TomerVideoRefusal `json:"refused"`
}

// TomerVideoRefusal is one rule, in Medi's fixed words, and how many counties' last answer broke it.
type TomerVideoRefusal struct {
	Rule     string `json:"rule" example:"takeaway: an amount that is not in the transcript"`
	Counties int    `json:"counties" example:"1"`
}

// AdminStatusPageResponse is the body of GET /admin/status.
type AdminStatusPageResponse struct {
	AdminStatusResponse
	// Candidates are at most 50, most users first, and absent when the saved areas can't be read.
	Candidates []PlaceCandidate `json:"candidates,omitzero"`
	// TomerVideo is absent when it can't be read.
	TomerVideo *TomerVideoStatus `json:"tomerVideo,omitempty"`
}

// newAdminStatus reads the records the jobs and the caps keep in Firestore, against the caps this API and
// the morning email run with, the candidate places from every user's saved areas, and the summaries of Chris
// Tomer's newest video.
func newAdminStatus(cfg *config.Config, client *firestorerest.Client, official *officialplaces.List, logger *slog.Logger) *adminstatus.Service {
	forecast := int(math.Ceil(openmeteo.ForecastRequestCost(cfg.App.ForecastDays)))
	site := int(cfg.OpenMeteo.DailyCap)
	return adminstatus.NewService(firestorestatus.NewRuns(client), []adminstatus.Cap{
		{Name: adminstatus.OpenMeteoSite, Limit: site, Cost: forecast,
			Counter: firestorestatus.NewCounts(client, firestoreopenmeteo.APICollection)},
		{Name: adminstatus.OpenMeteoEmail, Limit: min(site, openmeteo.DigestDailyCap), Cost: forecast,
			Counter: firestorestatus.NewCounts(client, firestoreopenmeteo.Collection)},
		{Name: adminstatus.Claude, Limit: cfg.Anthropic.DailyCap,
			Counter: firestorestatus.NewCounts(client, firestorecalls.Collection)},
		{Name: adminstatus.WelcomeEmails, Limit: invites.MaxWelcomesPerDay,
			Counter: firestorestatus.NewCounts(client, welcomeSends)},
	}, placecandidates.NewService(firestoreareas.New(client), func(name string, latitude, longitude float64) bool {
		_, ok := official.Named(name, latitude, longitude)
		return ok
	}), func(ctx context.Context) (videosummary.Coverage, error) {
		return videosummary.ReadCoverage(ctx, firestorevideos.New(client), firestorevideosummaries.New(client))
	}, time.Now, logger)
}

// handleGetAdminStatus godoc
// @Summary      Get the state of the daily jobs, caps and video summaries, and the candidate official places
// @Description  When the morning email, the forecast check and the Chris Tomer video job last finished and whether they worked, and today's use of each daily cap. Also lists the spots two or more users saved as custom places within 1 mile of each other, with no user and no saved point, and says how many counties have a summary of Chris Tomer's newest video and which rule refused the others. Reads only what Medi's own Firestore holds: it calls no data source and spends nothing from a cap. A line that can't be read is unknown and the rest stand. Only for the owner.
// @Tags         admin
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  AdminStatusPageResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Router       /admin/status [get]
func (app *App) handleGetAdminStatus(c *gin.Context) {
	c.JSON(http.StatusOK, newAdminStatusPageResponse(app.adminStatus.ReadForPage(c.Request.Context())))
}

func newAdminStatusPageResponse(status adminstatus.Status) AdminStatusPageResponse {
	body := AdminStatusPageResponse{AdminStatusResponse: newAdminStatusResponse(status), TomerVideo: newTomerVideoStatus(status.Video)}
	if status.Candidates == nil {
		return body
	}
	body.Candidates = make([]PlaceCandidate, len(status.Candidates))
	for i, c := range status.Candidates {
		body.Candidates[i] = PlaceCandidate{Name: c.Name, Latitude: c.Latitude, Longitude: c.Longitude, Users: c.Users}
		if c.ElevationKnown {
			body.Candidates[i].ElevationFeet = &c.ElevationFeet
		}
	}
	return body
}

func newTomerVideoStatus(v *videosummary.Coverage) *TomerVideoStatus {
	if v == nil {
		return nil
	}
	out := &TomerVideoStatus{Written: v.Written, Refused: []TomerVideoRefusal{}}
	if !v.PublishedAt.IsZero() {
		out.PublishedAt = &v.PublishedAt
	}
	for rule, counties := range v.Refused {
		out.Refused = append(out.Refused, TomerVideoRefusal{Rule: rule, Counties: counties})
	}
	slices.SortFunc(out.Refused, func(a, b TomerVideoRefusal) int {
		return cmp.Or(cmp.Compare(b.Counties, a.Counties), cmp.Compare(a.Rule, b.Rule))
	})
	return out
}

func newAdminStatusResponse(status adminstatus.Status) AdminStatusResponse {
	body := AdminStatusResponse{Jobs: make([]JobStatus, len(status.Jobs)), Caps: make([]CapStatus, len(status.Caps)), DayEndsAt: status.DayEndsAt}
	for i, j := range status.Jobs {
		body.Jobs[i] = JobStatus{Job: string(j.Job), State: string(j.State), Late: j.Late}
		if !j.FinishedAt.IsZero() {
			body.Jobs[i].FinishedAt = &j.FinishedAt
		}
	}
	for i, l := range status.Caps {
		body.Caps[i] = CapStatus{Name: string(l.Name), Limit: l.Limit, Reached: l.Reached}
		if l.Known {
			body.Caps[i].Used = &l.Used
		}
	}
	return body
}
