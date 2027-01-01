package main

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/adminstatus/firestorestatus"
	"medi/internal/config"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/firestorerest"
	"medi/internal/invites"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary/firestorecalls"

	"github.com/gin-gonic/gin"
)

// AdminStatusService reads the state of the daily jobs and caps (internal/adminstatus).
type AdminStatusService interface {
	Read(ctx context.Context) adminstatus.Status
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

// AdminStatusResponse is the body of GET /admin/status.
type AdminStatusResponse struct {
	Jobs []JobStatus `json:"jobs"`
	Caps []CapStatus `json:"caps"`
	// DayEndsAt is the next midnight UTC, when every count starts again at 0.
	DayEndsAt time.Time `json:"dayEndsAt" example:"2027-01-01T00:00:00Z"`
}

// newAdminStatus reads the records the jobs and the caps keep in Firestore, against the caps this API and
// the morning email run with.
func newAdminStatus(cfg *config.Config, client *firestorerest.Client, logger *slog.Logger) *adminstatus.Service {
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
	}, time.Now, logger)
}

// handleGetAdminStatus godoc
// @Summary      Get the state of the daily jobs and caps
// @Description  When the morning email, the forecast check and the Chris Tomer video job last finished and whether they worked, and today's use of each daily cap. Reads only what Medi's own Firestore holds: it calls no data source and spends nothing from a cap. A line that can't be read is unknown and the rest stand. Only for the owner.
// @Tags         admin
// @Produce      json
// @Param        Authorization  header    string  true  "Bearer <Firebase ID token>"
// @Success      200            {object}  AdminStatusResponse
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Failure      403            {object}  ErrorResponse  "not_owner, or not_invited"
// @Router       /admin/status [get]
func (app *App) handleGetAdminStatus(c *gin.Context) {
	c.JSON(http.StatusOK, newAdminStatusResponse(app.adminStatus.Read(c.Request.Context())))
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
