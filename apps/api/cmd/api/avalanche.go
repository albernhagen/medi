package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"medi/internal/avalanche"

	"github.com/gin-gonic/gin"
)

// GetAvalancheForecastInput defines the query parameters for the avalanche forecast endpoint.
// The fields are pointers so that `required` rejects a missing value but accepts 0.
type GetAvalancheForecastInput struct {
	Latitude  *float64 `form:"latitude" binding:"required"`  // Latitude in decimal degrees
	Longitude *float64 `form:"longitude" binding:"required"` // Longitude in decimal degrees
}

// AvalancheForecastResponse is the avalanche forecast for a point.
type AvalancheForecastResponse struct {
	Zone   AvalancheZoneResponse   `json:"zone"`
	Center AvalancheCenterResponse `json:"center"`
	Author string                  `json:"author"`
	// IssuedAt is when the center published the forecast.
	IssuedAt time.Time `json:"issuedAt"`
	// ExpiresAt is when the center says the forecast stops being valid. Zero when the center gave none.
	ExpiresAt time.Time `json:"expiresAt"`
	// Expired is true once ExpiresAt has passed, or when there is no expiry time. An expired forecast has an empty danger list.
	Expired bool `json:"expired"`
	// Kind is "forecast", or "summary" when the center published text without danger ratings.
	Kind string `json:"kind" example:"forecast"`
	// LinkOnly is true when the center publishes its forecast only on its own site, as Utah does. The danger, problems and text are then empty: send people to forecastUrl.
	LinkOnly bool `json:"linkOnly"`
	// OverallDanger is the zone's single rating on avalanche.org's map. Given only when linkOnly is true and the forecast has not expired, else null.
	OverallDanger *AvalancheDangerBandResponse `json:"overallDanger"`
	// Danger is the danger by elevation band, today and tomorrow. Empty when expired, for a summary, and when linkOnly is true.
	Danger   []AvalancheDangerDayResponse `json:"danger"`
	Problems []AvalancheProblemResponse   `json:"problems"`
	// BottomLine is the summary, as HTML with only basic formatting tags and http(s) links.
	BottomLine string `json:"bottomLine"`
	// Discussion is the full hazard discussion, as HTML with only basic formatting tags and http(s) links.
	Discussion string `json:"discussion"`
	// ForecastURL links to the original forecast on the center's site.
	ForecastURL string `json:"forecastUrl"`
	// Source is where Medi got the forecast: avalanche.org or Avalanche Canada. Credit it with its link.
	Source AvalancheLinkResponse `json:"source"`
	// BandNames are the center's own names for its upper, middle and lower bands, such as "Alpine". Null when the center uses the default names.
	BandNames *AvalancheBandNamesResponse `json:"bandNames"`
	// Confidence is the forecaster's confidence in the center's words. Null when the center gives none.
	Confidence *string `json:"confidence"`
	// TravelAdvice is the center's terrain and travel advice, one plain sentence each.
	TravelAdvice []string `json:"travelAdvice"`
	// Summaries are the center's other texts, such as the avalanche, snowpack and weather summaries, each as HTML like bottomLine.
	Summaries []AvalancheTextResponse `json:"summaries"`
	// Notices are the center's warnings, watches, bulletins and notes in effect.
	Notices []AvalancheNoticeResponse `json:"notices"`
	// Message is the center's message for a forecast that lasts a long time, as HTML. Empty when none.
	Message string `json:"message"`
	// OtherForecast links the other source's forecast when both cover the point; null otherwise.
	OtherForecast *AvalancheLinkResponse `json:"otherForecast"`
	// EndedToday is today's danger from the forecast this one replaced, given when this one starts tomorrow and Medi saved the earlier one; null otherwise. It holds until midnight in the point's time zone.
	EndedToday *AvalancheEndedTodayResponse `json:"endedToday"`
}

// AvalancheEndedTodayResponse is today's danger from a forecast that has ended.
type AvalancheEndedTodayResponse struct {
	// Danger is the day's rating; its day is "today" and its date is always given.
	Danger AvalancheDangerDayResponse `json:"danger"`
	// EndedAt is when that forecast ended: its own end, or when the center published the newer one. Say so beside the rating.
	EndedAt time.Time `json:"endedAt" example:"2026-12-31T23:30:00Z"`
	// Until is midnight at the end of that day in the point's time zone.
	Until time.Time `json:"until" example:"2027-01-01T07:00:00Z"`
}

// AvalancheLinkResponse is a named link.
type AvalancheLinkResponse struct {
	Name string `json:"name" example:"Avalanche Canada"`
	URL  string `json:"url" example:"https://avalanche.ca/"`
}

// AvalancheBandNamesResponse are a center's names for its elevation bands.
type AvalancheBandNamesResponse struct {
	Upper  string `json:"upper" example:"Alpine"`
	Middle string `json:"middle" example:"Treeline"`
	Lower  string `json:"lower" example:"Below Treeline"`
}

// AvalancheTextResponse is one titled text of the forecast.
type AvalancheTextResponse struct {
	Title string `json:"title" example:"Snowpack Summary"`
	// Content is HTML with only basic formatting tags and http(s) links.
	Content string `json:"content"`
}

// AvalancheNoticeResponse is a warning, watch, bulletin or note from the center.
type AvalancheNoticeResponse struct {
	// Kind is "warning" for an avalanche warning, "watch" for an avalanche watch, "special" for a special avalanche bulletin, else "info".
	Kind string `json:"kind" example:"warning"`
	// Content is HTML with only basic formatting tags and http(s) links. Empty when the notice is in effect but its text could not be read: send people to forecastUrl.
	Content string `json:"content"`
}

// AvalancheZoneResponse identifies the forecast zone.
type AvalancheZoneResponse struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url"`
}

// AvalancheCenterResponse identifies the avalanche center that issued the forecast.
type AvalancheCenterResponse struct {
	ID    string `json:"id" example:"CAIC"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	City  string `json:"city"`
	State string `json:"state"`
}

// AvalancheDangerDayResponse is the danger for one day by elevation band.
type AvalancheDangerDayResponse struct {
	// Day is "today" or "tomorrow" for avalanche.org's days, counted from the day the forecast is for: an evening forecast's "today" is the next day. For a dated day it is "today", "tomorrow" or "later" against the forecast's own time zone.
	Day string `json:"day" example:"today"`
	// Date is the day, YYYY-MM-DD in the forecast's time zone; null when the source gives none.
	Date *string `json:"date" example:"2026-12-26"`
	// Label is the center's name for the day, such as "Saturday"; empty when it gives none.
	Label  string                      `json:"label" example:"Saturday"`
	Lower  AvalancheDangerBandResponse `json:"lower"`
	Middle AvalancheDangerBandResponse `json:"middle"`
	Upper  AvalancheDangerBandResponse `json:"upper"`
}

// AvalancheDangerBandResponse is the danger in one elevation band.
type AvalancheDangerBandResponse struct {
	// Level is 1 (Low) to 5 (Extreme), or null when the band is not rated.
	Level *int `json:"level" example:"3"`
	// Rating is "low", "moderate", "considerable", "high", "extreme", or a state with no level: "noRating", "earlySeason" or "unknown" (a value Medi doesn't know).
	Rating string `json:"rating" example:"considerable"`
	// Display is the center's own words for the rating, such as "3 - Considerable" or "Spring". Empty when the source gives none.
	Display string `json:"display" example:"3 - Considerable"`
}

// AvalancheProblemResponse is one avalanche problem.
type AvalancheProblemResponse struct {
	Name string `json:"name" example:"Wind Slab"`
	// Rank is 1 for the primary problem.
	Rank int `json:"rank" example:"1"`
	// Likelihood is "unlikely", "possible", "likely", "veryLikely" or "almostCertain"; null when unknown.
	Likelihood *string `json:"likelihood" example:"likely"`
	// LikelihoodText is the likelihood in words when it is not one value of the scale, such as "Very likely to likely"; null otherwise.
	LikelihoodText *string `json:"likelihoodText"`
	// Size is the destructive size range; null when the center gave none.
	Size *AvalancheSizeResponse `json:"size"`
	// Locations are the aspects and elevation bands where the problem exists.
	Locations []AvalancheLocationResponse `json:"locations"`
	// Discussion is HTML with only basic formatting tags and http(s) links.
	Discussion string `json:"discussion"`
}

// AvalancheSizeResponse is a destructive size range.
type AvalancheSizeResponse struct {
	Min float64 `json:"min" example:"1"`
	Max float64 `json:"max" example:"2"`
}

// AvalancheLocationResponse is one aspect at one elevation band.
type AvalancheLocationResponse struct {
	Aspect    string `json:"aspect" example:"northeast"`
	Elevation string `json:"elevation" example:"upper"`
}

// handleGetAvalancheForecast godoc
// @Summary Get the avalanche forecast for a point
// @Description Returns the avalanche forecast for the zone that covers a point, from avalanche.org (US) or Avalanche Canada (Canada): danger by elevation band for each forecast day, problems, bottom line, discussion or summaries, travel advice, issue and expiry times, the source to credit and a link to the original. 404 with code no_zone, off_season or no_forecast means there is nothing to show here; 502 with code source_failed means a source failed.
// @Tags avalanche
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.65840)
// @Success 200 {object} AvalancheForecastResponse
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 502 {object} map[string]string
// @Router /avalanche/forecast [get]
func (app *App) handleGetAvalancheForecast(c *gin.Context) {
	var input GetAvalancheForecastInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	forecast, err := app.avalancheService.GetForecast(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, avalanche.ErrInvalidLatitude), errors.Is(err, avalanche.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, avalanche.ErrNoZone):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "no_zone"})
		case errors.Is(err, avalanche.ErrOffSeason):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "off_season"})
		case errors.Is(err, avalanche.ErrNoForecast):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "no_forecast"})
		default:
			app.logger.Error("failed to get avalanche forecast",
				"latitude", *input.Latitude,
				"longitude", *input.Longitude,
				"error", err,
			)
			c.JSON(http.StatusBadGateway, gin.H{"error": "the avalanche forecast source failed", "code": "source_failed"})
		}
		return
	}

	c.JSON(http.StatusOK, toAvalancheForecastResponse(forecast))
}

func toAvalancheForecastResponse(f *avalanche.AvalancheForecast) AvalancheForecastResponse {
	resp := AvalancheForecastResponse{
		Zone: AvalancheZoneResponse{ID: f.Zone.Id, Name: f.Zone.Name, State: f.Zone.State, URL: f.Zone.URL},
		Center: AvalancheCenterResponse{
			ID: f.Center.Id, Name: f.Center.Name, URL: f.Center.URL, City: f.Center.City, State: f.Center.State,
		},
		Author:       f.Author,
		IssuedAt:     f.PublishedTime,
		ExpiresAt:    f.ExpiresTime,
		Expired:      f.Expired,
		Kind:         string(f.Kind),
		LinkOnly:     f.LinkOnly,
		Danger:       []AvalancheDangerDayResponse{},
		Problems:     make([]AvalancheProblemResponse, 0, len(f.Problems)),
		BottomLine:   f.BottomLine,
		Discussion:   f.HazardDiscussion,
		ForecastURL:  f.ForecastURL,
		Source:       AvalancheLinkResponse{Name: f.Source.Name, URL: f.Source.URL},
		TravelAdvice: append([]string{}, f.TravelAdvice...),
		Summaries:    make([]AvalancheTextResponse, 0, len(f.Summaries)),
		Notices:      make([]AvalancheNoticeResponse, 0, len(f.Notices)),
		Message:      f.Message,
	}
	if f.BandNames != (avalanche.BandNames{}) {
		resp.BandNames = &AvalancheBandNamesResponse{Upper: f.BandNames.Upper, Middle: f.BandNames.Middle, Lower: f.BandNames.Lower}
	}
	if f.Confidence != "" {
		c := f.Confidence
		resp.Confidence = &c
	}
	for _, t := range f.Summaries {
		resp.Summaries = append(resp.Summaries, AvalancheTextResponse{Title: t.Title, Content: t.Content})
	}
	for _, n := range f.Notices {
		resp.Notices = append(resp.Notices, AvalancheNoticeResponse{Kind: string(n.Kind), Content: n.Content})
	}
	if f.OtherForecast != nil {
		resp.OtherForecast = &AvalancheLinkResponse{Name: f.OtherForecast.Name, URL: f.OtherForecast.URL}
	}
	if f.LinkOnly && !f.Expired {
		overall := toDangerBand(f.OverallDanger, avalanche.BandDetail{})
		resp.OverallDanger = &overall
	}
	if !f.Expired {
		for _, d := range f.DangerRatings {
			resp.Danger = append(resp.Danger, toDangerDay(d))
		}
		if e := f.EndedToday; e != nil {
			resp.EndedToday = &AvalancheEndedTodayResponse{Danger: toDangerDay(e.Danger), EndedAt: e.EndedAt.UTC(), Until: e.Until.UTC()}
		}
	}
	for _, p := range f.Problems {
		resp.Problems = append(resp.Problems, toProblemResponse(p))
	}
	return resp
}

func toDangerDay(d avalanche.DangerRating) AvalancheDangerDayResponse {
	day := AvalancheDangerDayResponse{
		Day:    dayName(d.ValidDay),
		Label:  d.DayName,
		Lower:  toDangerBand(d.Lower, d.LowerDetail),
		Middle: toDangerBand(d.Middle, d.MiddleDetail),
		Upper:  toDangerBand(d.Upper, d.UpperDetail),
	}
	if d.Date != "" {
		day.Date = &d.Date
	}
	return day
}

// dayName turns avalanche.org's "current" into "today"; other values pass through.
func dayName(validDay string) string {
	if validDay == "current" {
		return "today"
	}
	return validDay
}

var dangerRatingNames = map[avalanche.DangerLevel]string{
	avalanche.DangerLow:          "low",
	avalanche.DangerModerate:     "moderate",
	avalanche.DangerConsiderable: "considerable",
	avalanche.DangerHigh:         "high",
	avalanche.DangerExtreme:      "extreme",
}

func toDangerBand(d avalanche.DangerLevel, detail avalanche.BandDetail) AvalancheDangerBandResponse {
	state := avalanche.BandState(d, detail)
	if state != avalanche.StateRated || !d.Rated() {
		if state == avalanche.StateRated {
			state = avalanche.StateNoRating
		}
		return AvalancheDangerBandResponse{Level: nil, Rating: string(state), Display: detail.Display}
	}
	level := int(d)
	return AvalancheDangerBandResponse{Level: &level, Rating: dangerRatingNames[d], Display: detail.Display}
}

var likelihoodNames = map[avalanche.Likelihood]string{
	avalanche.LikelihoodUnlikely:      "unlikely",
	avalanche.LikelihoodPossible:      "possible",
	avalanche.LikelihoodLikely:        "likely",
	avalanche.LikelihoodVeryLikely:    "veryLikely",
	avalanche.LikelihoodAlmostCertain: "almostCertain",
}

func toProblemResponse(p avalanche.AvalancheProblem) AvalancheProblemResponse {
	resp := AvalancheProblemResponse{
		Name:       p.Name,
		Rank:       p.Rank,
		Locations:  make([]AvalancheLocationResponse, 0, len(p.Location)),
		Discussion: p.Discussion,
	}
	if name, ok := likelihoodNames[p.Likelihood]; ok {
		resp.Likelihood = &name
	} else if p.LikelihoodText != "" {
		text := p.LikelihoodText
		resp.LikelihoodText = &text
	}
	if p.Size.Min > 0 || p.Size.Max > 0 {
		resp.Size = &AvalancheSizeResponse{Min: p.Size.Min, Max: p.Size.Max}
	}
	for _, loc := range p.Location {
		resp.Locations = append(resp.Locations, splitLocation(loc))
	}
	return resp
}

// splitLocation splits an avalanche.org location such as "north upper" into its
// aspect and elevation band. A value that does not have both is kept whole as the aspect.
func splitLocation(loc string) AvalancheLocationResponse {
	fields := strings.Fields(loc)
	if len(fields) != 2 {
		return AvalancheLocationResponse{Aspect: strings.TrimSpace(loc)}
	}
	return AvalancheLocationResponse{Aspect: fields[0], Elevation: fields[1]}
}
