package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/history"

	"github.com/gin-gonic/gin"
)

// historyTimeout bounds one request.
const historyTimeout = 20 * time.Second

// HistoryService puts together a point's stored days; *history.Service satisfies it.
type HistoryService interface {
	Get(ctx context.Context, latitude, longitude float64, from, to string) (*history.History, error)
}

// GetHistoryInput defines the query parameters of GET /history.
type GetHistoryInput struct {
	Latitude  *float64 `form:"latitude" binding:"required"`
	Longitude *float64 `form:"longitude" binding:"required"`
	From      string   `form:"from" binding:"required"`
	To        string   `form:"to" binding:"required"`
}

// HistoryResponse is the body of GET /history (MEDI-683).
type HistoryResponse struct {
	From string `json:"from" example:"2026-10-01"`
	To   string `json:"to" example:"2027-04-30"`
	// TimeZone is the point's IANA time zone. Dates are on its calendar.
	TimeZone string `json:"timeZone" example:"America/Denver"`
	// StationStatus is ok, none (no station within 25 miles) or failed (its days can't be read now).
	StationStatus string `json:"stationStatus" example:"ok" enums:"ok,none,failed"`
	// Station is null unless stationStatus is ok.
	Station *HistoryStation `json:"station"`
	// Days has one entry per local date, from and to included, oldest first.
	Days []HistoryDay `json:"days"`
	// Season is worked out from days, so it covers the range asked for.
	Season HistorySeason `json:"season"`
	Units  HistoryUnits  `json:"units"`
}

// HistoryStation is the station every day's station readings come from. Distance is from the asked point, in a
// straight line.
type HistoryStation struct {
	ID            string           `json:"id" example:"713"`
	Name          string           `json:"name" example:"Red Mountain Pass"`
	Network       string           `json:"network" example:"SNOTEL"`
	ElevationFeet float64          `json:"elevationFeet" example:"11060"`
	DistanceMiles float64          `json:"distanceMiles" example:"0.5"`
	URL           string           `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
	Source        SnowSeasonSource `json:"source"`
	// Unavailable are the values the station's network doesn't publish, and for which days.
	Unavailable []HistoryGap `json:"unavailable"`
}

// HistoryGap is a run of days, both ends included, for which the network doesn't publish a value.
type HistoryGap struct {
	Value string `json:"value" example:"depth" enums:"depth,newSnow,lowTemperature,highTemperature"`
	From  string `json:"from" example:"2026-09-01"`
	To    string `json:"to" example:"2026-09-30"`
}

// HistoryDay is one local date. A part with nothing stored is null.
type HistoryDay struct {
	Date string `json:"date" example:"2026-12-07"`
	// Avalanche is the last forecast issued for the day. Null means Medi has none, never low danger.
	Avalanche *HistoryAvalanche   `json:"avalanche"`
	Weather   *HistoryWeather     `json:"weather"`
	Station   *HistoryStationRead `json:"station"`
	// HasSummary says whether an AI summary was kept for the day.
	HasSummary bool `json:"hasSummary"`
}

// HistoryAvalanche is the avalanche forecast a center issued for the day.
type HistoryAvalanche struct {
	Zone   HistoryName `json:"zone"`
	Center HistoryName `json:"center"`
	// URL is the center's page for the forecast.
	URL      string    `json:"url" example:"https://avalanche.state.co.us/"`
	IssuedAt time.Time `json:"issuedAt" example:"2026-12-06T23:30:00Z"`
	// ExpiresAt is null when the center gave none.
	ExpiresAt *time.Time `json:"expiresAt" example:"2026-12-07T23:30:00Z"`
	// Danger is null when the forecast doesn't rate the day.
	Danger *HistoryDanger `json:"danger"`
	// Problems is empty when the forecast lists none, and null when Medi didn't read them, so they are not known.
	Problems []HistoryProblem `json:"problems"`
	// BottomLine is HTML with only basic formatting tags and http(s) links.
	BottomLine string `json:"bottomLine"`
}

// HistoryName is an ID and a name.
type HistoryName struct {
	ID   string `json:"id" example:"CAIC"`
	Name string `json:"name" example:"Colorado Avalanche Information Center"`
}

// HistoryDanger is the day's danger by elevation band.
type HistoryDanger struct {
	Upper  AvalancheDangerBandResponse `json:"upper"`
	Middle AvalancheDangerBandResponse `json:"middle"`
	Lower  AvalancheDangerBandResponse `json:"lower"`
}

// HistoryProblem is one avalanche problem. Its values are as in GET /avalanche/forecast.
type HistoryProblem struct {
	// Type is the source's own code, such as 4 or stormslab.
	Type string `json:"type" example:"stormslab"`
	Name string `json:"name" example:"Storm Slab"`
	Rank int    `json:"rank" example:"1"`
	// Likelihood is null when the center's value is not one of the scale; likelihoodText then has its words.
	Likelihood     *string                     `json:"likelihood" example:"likely"`
	LikelihoodText *string                     `json:"likelihoodText"`
	Size           *AvalancheSizeResponse      `json:"size"`
	Locations      []AvalancheLocationResponse `json:"locations"`
}

// HistoryWeather is what the weather models forecast for the day that morning. A value no model gave is null.
type HistoryWeather struct {
	GustMph          *HistorySpread    `json:"gustMph"`
	WindMph          *HistorySpread    `json:"windMph"`
	WindFrom         *HistoryDirection `json:"windFrom"`
	LowF             *HistorySpread    `json:"lowF"`
	HighF            *HistorySpread    `json:"highF"`
	FreezingLowFeet  *HistorySpread    `json:"freezingLowFeet"`
	FreezingHighFeet *HistorySpread    `json:"freezingHighFeet"`
	WaterInches      *HistorySpread    `json:"waterInches"`
	SnowInches       *HistorySpread    `json:"snowInches"`
}

// HistorySpread is the mean, lowest and highest across the models that have the value.
type HistorySpread struct {
	Mean   float64 `json:"mean" example:"0.42"`
	Min    float64 `json:"min" example:"0.2"`
	Max    float64 `json:"max" example:"0.7"`
	Models int     `json:"models" example:"7"`
}

// HistoryDirection is where the wind comes from.
type HistoryDirection struct {
	// MeanDegrees is null when the models have no common direction.
	MeanDegrees *int `json:"meanDegrees" example:"270"`
	// WithinDegrees is how far the furthest model is from the mean.
	WithinDegrees int `json:"withinDegrees" example:"35"`
	Models        int `json:"models" example:"7"`
}

// HistoryStationRead is the station's day. Each value is null when missing, never 0.
type HistoryStationRead struct {
	DepthInches   *float64 `json:"depthInches" example:"34"`
	NewSnowInches *float64 `json:"newSnowInches" example:"6"`
	WaterInches   *float64 `json:"waterInches" example:"8.1"`
	LowF          *float64 `json:"lowF" example:"9"`
	HighF         *float64 `json:"highF" example:"27"`
}

// HistorySeason is the "season so far", from the days of the answer.
type HistorySeason struct {
	DangerDays HistoryDangerDays `json:"dangerDays"`
	// HighDays are the days whose highest band was High or Extreme.
	HighDays []HistoryHighDay `json:"highDays"`
	// Problems are the avalanche problems listed, by first day.
	Problems []HistoryProblemRun `json:"problems"`
	// Snowfalls are the largest falls over 3 days at the station, largest first, at most 3 that share no day.
	Snowfalls []HistorySnowfall `json:"snowfalls"`
	// DrySpell is the longest run of days with under 0.5 inches of new snow at the station; null when none.
	DrySpell *HistoryDrySpell `json:"drySpell"`
	// LastAboveFreezing is the last day the station's high was above 32 °F; null when none.
	LastAboveFreezing *string `json:"lastAboveFreezing" example:"2026-12-18"`
}

// HistoryDangerDays is how many days had each level as the highest band's.
type HistoryDangerDays struct {
	Low          int `json:"low" example:"12"`
	Moderate     int `json:"moderate" example:"31"`
	Considerable int `json:"considerable" example:"22"`
	High         int `json:"high" example:"4"`
	Extreme      int `json:"extreme" example:"0"`
}

// HistoryHighDay is a day at High or Extreme.
type HistoryHighDay struct {
	Date   string `json:"date" example:"2026-12-28"`
	Level  int    `json:"level" example:"4"`
	Rating string `json:"rating" example:"high" enums:"high,extreme"`
}

// HistoryProblemRun is one avalanche problem over the range.
type HistoryProblemRun struct {
	Type     string `json:"type" example:"persistentslab"`
	Name     string `json:"name" example:"Persistent Slab"`
	FirstDay string `json:"firstDay" example:"2026-11-20"`
	// CurrentDays is how many days in a row up to the last forecast it has been listed; 0 when that one
	// doesn't list it.
	CurrentDays int `json:"currentDays" example:"9"`
}

// HistorySnowfall is the new snow from one day to another, both included.
type HistorySnowfall struct {
	From   string  `json:"from" example:"2026-12-26"`
	To     string  `json:"to" example:"2026-12-28"`
	Inches float64 `json:"inches" example:"27"`
}

// HistoryDrySpell is a run of days with no new snow.
type HistoryDrySpell struct {
	From string `json:"from" example:"2026-12-02"`
	To   string `json:"to" example:"2026-12-13"`
	Days int    `json:"days" example:"12"`
}

// HistoryUnits names the units of the response.
type HistoryUnits struct {
	Snow        string `json:"snow" example:"in"`
	Water       string `json:"water" example:"in"`
	Wind        string `json:"wind" example:"mph"`
	Temperature string `json:"temperature" example:"F"`
	Elevation   string `json:"elevation" example:"ft"`
	Distance    string `json:"distance" example:"mi"`
}

// handleGetHistory godoc
// @Summary Get everything Medi has stored about a point for each day of a date range
// @Description One entry per local date, at most 250 days: the last avalanche forecast issued that day for the zone that held the point (danger by elevation band, problems, bottom line, center and link), what the weather models forecast that morning (mean, lowest and highest across the models), the readings of the nearest snow station, and whether an AI summary was kept. A part with nothing stored is null: a day with no stored avalanche forecast has no danger, never Low. Season has figures worked out from the days of the answer. Everything comes from what Medi stored and from the snow station's record; no avalanche center and no weather model is asked.
// @Tags history
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Param from query string true "First local date, YYYY-MM-DD" example(2026-10-01)
// @Param to query string true "Last local date, YYYY-MM-DD, included" example(2027-04-30)
// @Success 200 {object} HistoryResponse
// @Failure 400 {object} ErrorResponse "a parameter is missing or out of range, or the range is over 250 days"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 429 {object} ErrorResponse "too many requests from this account"
// @Failure 503 {object} ErrorResponse "the stored days can't be read now (code history_unavailable), or the day's reads for everyone are used up (code daily_limit)"
// @Router /history [get]
func (app *App) handleGetHistory(c *gin.Context) {
	var input GetHistoryInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), historyTimeout)
	defer cancel()
	h, err := app.historyService.Get(ctx, *input.Latitude, *input.Longitude, input.From, input.To)
	switch {
	case errors.Is(err, history.ErrInvalidPoint), errors.Is(err, history.ErrInvalidRange):
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	case errors.Is(err, history.ErrDailyCap):
		app.logger.Warn("the day's history reads are used up", "cap_days", history.DailyDayCap)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the day's history reads are used up; try again after 00:00 UTC", Code: "daily_limit"})
		return
	case err != nil:
		app.logger.Error("failed to read an area's history", "error", err)
		c.JSON(http.StatusServiceUnavailable, ErrorResponse{Error: "the stored days can't be read now", Code: "history_unavailable"})
		return
	}
	resp := newHistoryResponse(h)
	resp.From, resp.To = input.From, input.To
	c.JSON(http.StatusOK, resp)
}

func newHistoryResponse(h *history.History) HistoryResponse {
	resp := HistoryResponse{
		TimeZone: h.TimeZone, StationStatus: string(h.StationStatus), Days: make([]HistoryDay, len(h.Days)),
		Season: newHistorySeason(h.Season),
		Units:  HistoryUnits{Snow: "in", Water: "in", Wind: "mph", Temperature: "F", Elevation: "ft", Distance: "mi"},
	}
	if h.Station != nil {
		st, src := h.Station.Station, h.Station.Source
		resp.Station = &HistoryStation{ID: st.ID, Name: st.Name, Network: st.Network, ElevationFeet: st.ElevationFt,
			DistanceMiles: st.DistanceMiles, URL: st.URL, Unavailable: make([]HistoryGap, len(h.Station.Unavailable)),
			Source: SnowSeasonSource{Name: src.Name, URL: src.URL, Attribution: src.Attribution}}
		for i, gap := range h.Station.Unavailable {
			resp.Station.Unavailable[i] = HistoryGap{Value: string(gap.Field), From: gap.From, To: gap.To}
		}
	}
	for i, d := range h.Days {
		day := HistoryDay{Date: d.Date, Avalanche: newHistoryAvalanche(d.Avalanche), Weather: newHistoryWeather(d.Weather), HasSummary: d.HasSummary}
		if s := d.Station; s != nil {
			day.Station = &HistoryStationRead{DepthInches: s.DepthIn, NewSnowInches: s.NewSnowIn, WaterInches: s.WaterIn, LowF: s.LowF, HighF: s.HighF}
		}
		resp.Days[i] = day
	}
	return resp
}

func newHistoryAvalanche(a *history.Avalanches) *HistoryAvalanche {
	if a == nil {
		return nil
	}
	out := &HistoryAvalanche{
		Zone: HistoryName{ID: a.ZoneID, Name: a.ZoneName}, Center: HistoryName{ID: a.CenterID, Name: a.CenterName},
		URL: a.SourceURL, IssuedAt: a.IssuedAt.UTC(), BottomLine: a.BottomLine,
	}
	if !a.ValidUntil.IsZero() {
		until := a.ValidUntil.UTC()
		out.ExpiresAt = &until
	}
	if a.Today != nil {
		band := func(b avalanchehistory.Band) AvalancheDangerBandResponse {
			return toDangerBand(avalanche.StoredBand(b.Level, b.Given))
		}
		out.Danger = &HistoryDanger{Upper: band(a.Today.Upper), Middle: band(a.Today.Middle), Lower: band(a.Today.Lower)}
	}
	if a.ProblemsSkipped {
		return out
	}
	out.Problems = make([]HistoryProblem, len(a.Problems))
	for i, p := range a.Problems {
		r := toProblemResponse(avalanche.StoredProblem(p.Name, p.Rank, p.Likelihood, p.Sizes, p.Locations))
		out.Problems[i] = HistoryProblem{Type: p.Type, Name: r.Name, Rank: r.Rank, Likelihood: r.Likelihood,
			LikelihoodText: r.LikelihoodText, Size: r.Size, Locations: r.Locations}
	}
	return out
}

func newHistoryWeather(w *history.DayWeather) *HistoryWeather {
	if w == nil {
		return nil
	}
	spread := func(s *history.Spread) *HistorySpread {
		if s == nil {
			return nil
		}
		return &HistorySpread{Mean: hundredths(s.Mean), Min: hundredths(s.Min), Max: hundredths(s.Max), Models: s.Models}
	}
	out := &HistoryWeather{
		GustMph: spread(w.GustMph), WindMph: spread(w.WindMph), LowF: spread(w.LowF), HighF: spread(w.HighF),
		FreezingLowFeet: spread(w.FreezingLowFt), FreezingHighFeet: spread(w.FreezingHighFt),
		WaterInches: spread(w.WaterIn), SnowInches: spread(w.SnowIn),
	}
	if d := w.WindFrom; d != nil {
		out.WindFrom = &HistoryDirection{MeanDegrees: d.Mean, WithinDegrees: d.Within, Models: d.Models}
	}
	return out
}

func hundredths(v float64) float64 { return math.Round(v*100) / 100 }

func newHistorySeason(s history.Season) HistorySeason {
	out := HistorySeason{
		DangerDays: HistoryDangerDays{Low: s.DangerDays[0], Moderate: s.DangerDays[1], Considerable: s.DangerDays[2],
			High: s.DangerDays[3], Extreme: s.DangerDays[4]},
		HighDays:  make([]HistoryHighDay, len(s.HighDays)),
		Problems:  make([]HistoryProblemRun, len(s.Problems)),
		Snowfalls: make([]HistorySnowfall, len(s.Snowfalls)),
	}
	for i, d := range s.HighDays {
		out.HighDays[i] = HistoryHighDay{Date: d.Date, Level: d.Level, Rating: dangerRatingNames[avalanche.DangerLevel(d.Level)]}
	}
	for i, p := range s.Problems {
		out.Problems[i] = HistoryProblemRun{Type: p.Type, Name: p.Name, FirstDay: p.FirstDay, CurrentDays: p.CurrentDays}
	}
	for i, f := range s.Snowfalls {
		out.Snowfalls[i] = HistorySnowfall{From: f.From, To: f.To, Inches: hundredths(f.Inches)}
	}
	if d := s.DrySpell; d != nil {
		out.DrySpell = &HistoryDrySpell{From: d.From, To: d.To, Days: d.Days}
	}
	if s.LastAboveFreezing != "" {
		out.LastAboveFreezing = &s.LastAboveFreezing
	}
	return out
}
