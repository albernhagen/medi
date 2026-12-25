package main

import (
	"errors"
	"net/http"
	"time"

	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// Statuses of the town forecast and alert parts of GET /weather/town-forecast.
const (
	townStatusOK     = "ok"
	townStatusNone   = "none"
	townStatusFailed = "failed"
)

// TownForecastResponse is Environment Canada's nearest town forecast and the alerts for a Canadian point.
// The town forecast and the alerts each carry their own status, so one failing never hides the other.
type TownForecastResponse struct {
	// Note says what the town forecast is and is not.
	Note                    string                  `json:"note" example:"Town forecasts are valley forecasts for the named town, not the forecast for the point."`
	TownForecast            TownForecastPart        `json:"townForecast"`
	Alerts                  TownAlertsPart          `json:"alerts"`
	MountainWeatherForecast MountainWeatherForecast `json:"mountainWeatherForecast"`
	Source                  EnvironmentCanadaSource `json:"source"`
}

// TownForecastPart is the nearest town forecast. Status is ok (Town is set), none (no town within the
// largest search box) or failed (Environment Canada failed; Error says so).
type TownForecastPart struct {
	Status string            `json:"status" enums:"ok,none,failed" example:"ok"`
	Error  string            `json:"error,omitempty"`
	Town   *TownForecastTown `json:"town,omitempty"`
}

// TownForecastTown is one town's forecast, word for word, in Environment Canada's metric units.
type TownForecastTown struct {
	ID         string               `json:"id" example:"bc-65"`
	Name       string               `json:"name" example:"Revelstoke"`
	Region     string               `json:"region" example:"West Columbia"`
	Latitude   float64              `json:"latitude" example:"51.0"`
	Longitude  float64              `json:"longitude" example:"-118.2"`
	DistanceKm float64              `json:"distanceKm" example:"52.3"`
	IssuedAt   time.Time            `json:"issuedAt"`
	URL        string               `json:"url" example:"https://weather.gc.ca/en/location/index.html?coords=51.0,-118.2"`
	Periods    []TownForecastPeriod `json:"periods"`
}

// TownForecastPeriod is one period's text, unchanged.
type TownForecastPeriod struct {
	Name  string `json:"name" example:"Today"`
	Label string `json:"label" example:"Friday"`
	Text  string `json:"text" example:"Periods of snow. Amount 2 to 4 cm."`
}

// TownAlertsPart is the alerts whose area holds the point. Status is ok (Items is set, maybe empty) or failed
// (Items is left out: a failed lookup says nothing about whether there are alerts).
type TownAlertsPart struct {
	Status string       `json:"status" enums:"ok,failed" example:"ok"`
	Error  string       `json:"error,omitempty"`
	Items  *[]TownAlert `json:"items,omitempty"`
}

// TownAlert is one Environment Canada alert. Name and text are unchanged.
type TownAlert struct {
	Type        string     `json:"type" example:"warning"`
	Name        string     `json:"name" example:"snowfall warning"`
	Text        string     `json:"text"`
	Status      string     `json:"status" example:"issued"`
	Areas       []string   `json:"areas"`
	PublishedAt *time.Time `json:"publishedAt"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	EventEndsAt *time.Time `json:"eventEndsAt"`
}

// MountainWeatherForecast links to Avalanche Canada's Mountain Weather Forecast.
type MountainWeatherForecast struct {
	Name string `json:"name" example:"Avalanche Canada Mountain Weather Forecast"`
	URL  string `json:"url" example:"https://www.avalanche.ca/weather/forecast"`
}

// EnvironmentCanadaSource is the credit and licence Environment Canada's data needs.
type EnvironmentCanadaSource struct {
	Credit     string `json:"credit" example:"Data Source: Environment and Climate Change Canada"`
	LicenceURL string `json:"licenceUrl" example:"https://eccc-msc.github.io/open-data/licence/readme_en"`
}

const townForecastNote = "Town forecasts are valley forecasts for the named town, not the forecast for the point."

// handleGetTownForecast godoc
// @Summary Get the Environment Canada town forecast and alerts for a Canadian point
// @Description For a point in Canada: the nearest Environment Canada town forecast (town name, position, distance from the point, issue time, every period's text word for word in metric units, link to the original), the Environment Canada alerts whose area holds the point and have not ended or expired, a link to Avalanche Canada's Mountain Weather Forecast, and the credit and licence. The town forecast and the alerts each have a status (ok, none, failed), so one failing does not hide the other; failed alerts have no items. 404 with code not_covered outside Canada; 502 with code source_failed when both parts failed.
// @Tags weather
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(51.3)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-117.52)
// @Success 200 {object} TownForecastResponse
// @Failure 400 {object} ErrorResponse
// @Failure 404 {object} ErrorResponse
// @Failure 502 {object} ErrorResponse
// @Router /weather/town-forecast [get]
func (app *App) handleGetTownForecast(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	r, err := app.townForecastService.GetTownForecast(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, weather.ErrInvalidLatitude), errors.Is(err, weather.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		case errors.Is(err, weather.ErrNotInCanada):
			c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: errorCodeNotCovered})
		default:
			app.logger.Error("failed to get town forecast", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the town forecast source failed", Code: "source_failed"})
		}
		return
	}

	resp := newTownForecastResponse(r)
	if resp.TownForecast.Status == townStatusFailed && resp.Alerts.Status == townStatusFailed {
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the town forecast source failed", Code: "source_failed"})
		return
	}
	c.JSON(http.StatusOK, resp)
}

func newTownForecastResponse(r *weather.TownForecastReport) TownForecastResponse {
	resp := TownForecastResponse{
		Note:                    townForecastNote,
		MountainWeatherForecast: MountainWeatherForecast{Name: "Avalanche Canada Mountain Weather Forecast", URL: weather.MountainWeatherForecastURL},
		Source:                  EnvironmentCanadaSource{Credit: weather.ECCCCredit, LicenceURL: weather.ECCCLicenceURL},
	}

	switch {
	case errors.Is(r.TownErr, weather.ErrNoTownNearby):
		resp.TownForecast = TownForecastPart{Status: townStatusNone}
	case r.TownErr != nil || r.Town == nil:
		resp.TownForecast = TownForecastPart{Status: townStatusFailed, Error: "the Environment Canada town forecast lookup failed"}
	default:
		t := r.Town
		v := &TownForecastTown{
			ID: t.ID, Name: t.Name, Region: t.Region, Latitude: t.Latitude, Longitude: t.Longitude,
			DistanceKm: t.DistanceKm, IssuedAt: t.IssuedAt, URL: t.URL,
			Periods: make([]TownForecastPeriod, len(t.Periods)),
		}
		for i, p := range t.Periods {
			v.Periods[i] = TownForecastPeriod{Name: p.Name, Label: p.Label, Text: p.Text}
		}
		resp.TownForecast = TownForecastPart{Status: townStatusOK, Town: v}
	}

	if r.AlertsErr != nil || r.Alerts == nil {
		resp.Alerts = TownAlertsPart{Status: townStatusFailed, Error: "the Environment Canada alert lookup failed: alerts are unknown"}
	} else {
		items := make([]TownAlert, len(r.Alerts))
		for i, a := range r.Alerts {
			areas := a.Areas
			if areas == nil {
				areas = []string{}
			}
			items[i] = TownAlert{
				Type: a.Type, Name: a.Name, Text: a.Text, Status: a.Status, Areas: areas,
				PublishedAt: a.PublishedAt, ExpiresAt: a.ExpiresAt, EventEndsAt: a.EventEndsAt,
			}
		}
		resp.Alerts = TownAlertsPart{Status: townStatusOK, Items: &items}
	}
	return resp
}
