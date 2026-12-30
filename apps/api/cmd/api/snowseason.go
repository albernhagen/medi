package main

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

// SnowSeasonResponse is the body of GET /snow/season: snow water equivalent (the water held in the snow,
// never depth) against normal at one SNOTEL, British Columbia or Alberta station, and the season's history
// (MEDI-473, MEDI-474, MEDI-495).
type SnowSeasonResponse struct {
	Station SnowSeasonStation `json:"station"`
	Summary SnowpackSummary   `json:"summary"`
	Normal  SnowNormal        `json:"normal"`
	// Season is the year the season ends in; it runs October 1 to September 30. SeasonLabel names it.
	Season      int    `json:"season" example:"2027"`
	SeasonLabel string `json:"seasonLabel" example:"2026-27"`
	// Days has one entry per day of the season, October 1 first.
	Days []SnowSeasonDay `json:"days"`
	// PastSeasons are the 10 newest complete past seasons and the highest and lowest peaks on record, newest
	// first, each once.
	PastSeasons []SnowPastSeason `json:"pastSeasons"`
	Units       SnowSeasonUnits  `json:"units"`
	Source      SnowSeasonSource `json:"source"`
	// FetchedAt is when the season's record came from the source.
	FetchedAt time.Time `json:"fetchedAt" example:"2026-12-30T16:00:00Z"`
}

// SnowSeasonStation is the station the numbers come from. Distance is from the asked point, in a straight
// line.
type SnowSeasonStation struct {
	ID   string `json:"id" example:"713"`
	Name string `json:"name" example:"Red Mountain Pass"`
	// Network is SNOTEL, "BC snow station" or "AB snow station".
	Network       string  `json:"network" example:"SNOTEL"`
	ElevationFeet float64 `json:"elevationFeet" example:"11060"`
	DistanceMiles float64 `json:"distanceMiles" example:"0.5"`
	URL           string  `json:"url" example:"https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"`
}

// SnowpackSummary is the water now against normal.
type SnowpackSummary struct {
	// Date is the station's newest day, from the last 3, with both water and a normal.
	Date         string  `json:"date" example:"2026-12-29"`
	WaterInches  float64 `json:"waterInches" example:"11.8"`
	NormalInches float64 `json:"normalInches" example:"9.5"`
	// PercentOfNormal is water over normal, a whole number; null with PercentReason too_early when the normal is
	// under 1.0 inch.
	PercentOfNormal *int    `json:"percentOfNormal" example:"124"`
	PercentReason   *string `json:"percentReason" example:"too_early"`
	// UsualPeak is the station's median peak; null when the source has none.
	UsualPeak *SnowUsualPeak `json:"usualPeak"`
	// PercentOfPeak is water now over the usual peak, a whole number; null without a peak.
	PercentOfPeak *int `json:"percentOfPeak" example:"47"`
}

// SnowUsualPeak is the station's median peak water and its usual date.
type SnowUsualPeak struct {
	WaterInches float64 `json:"waterInches" example:"25"`
	Month       int     `json:"month" example:"4"`
	Day         int     `json:"day" example:"25"`
}

// SnowNormal says what the normal is: for SNOTEL the 1991-2020 median, years null; for a British Columbia or
// Alberta station the median of all years on record, with how many years it covers on the summary's date.
type SnowNormal struct {
	Kind   string `json:"kind" example:"median"`
	Period string `json:"period" example:"1991-2020"`
	Years  *int   `json:"years" example:"32"`
}

// SnowSeasonSource credits the station's network. Attribution is the licence's statement to show with the
// data: set for British Columbia's and Alberta's, empty for SNOTEL.
type SnowSeasonSource struct {
	Name        string `json:"name" example:"USDA NRCS SNOTEL"`
	URL         string `json:"url" example:"https://wcc.sc.egov.usda.gov/"`
	Attribution string `json:"attribution" example:"Contains information licensed under the Open Government Licence - British Columbia."`
}

// SnowSeasonDay is one day of the season, in inches. Each value is null when missing, never 0. Water is this
// season's; the rest come from past seasons, this one left out, and are null with under 10 past seasons.
type SnowSeasonDay struct {
	Date          string   `json:"date" example:"2026-12-29"`
	WaterInches   *float64 `json:"waterInches" example:"11.8"`
	NormalInches  *float64 `json:"normalInches" example:"9.5"`
	P10Inches     *float64 `json:"p10Inches" example:"5.2"`
	P90Inches     *float64 `json:"p90Inches" example:"13.4"`
	LowestInches  *float64 `json:"lowestInches" example:"2.1"`
	HighestInches *float64 `json:"highestInches" example:"17"`
}

// SnowPastSeason is one past season's daily water, from its October 1 (Start) to September 30, null when
// missing. Recent, HighestPeak and LowestPeak say why it is listed; more than one can be true.
type SnowPastSeason struct {
	Season      int        `json:"season" example:"2026"`
	Label       string     `json:"label" example:"2025-26"`
	Start       string     `json:"start" example:"2025-10-01"`
	WaterInches []*float64 `json:"waterInches"`
	PeakInches  float64    `json:"peakInches" example:"22.4"`
	PeakDate    string     `json:"peakDate" example:"2026-04-12"`
	Recent      bool       `json:"recent" example:"true"`
	HighestPeak bool       `json:"highestPeak" example:"false"`
	LowestPeak  bool       `json:"lowestPeak" example:"false"`
}

// SnowSeasonUnits names the units of the response.
type SnowSeasonUnits struct {
	Water     string `json:"water" example:"in"`
	Elevation string `json:"elevation" example:"ft"`
	Distance  string `json:"distance" example:"mi"`
}

// handleGetSnowSeason godoc
// @Summary Get snow water against normal and the season's history at the nearest SNOTEL, British Columbia or Alberta station
// @Description Snow water equivalent (the water held in the snow, never depth) at the nearest station within 50 miles, SNOTEL's, British Columbia's and Alberta's together, that has a water reading from the last 3 days and a normal for that day, asking at most 5 SNOTEL and 5 Alberta stations, nearest first; British Columbia's cost no call of their own. When one network fails, the others' stations are still used. The summary gives the water now, the normal (for SNOTEL the 1991 to 2020 median for the date; for British Columbia and Alberta the median of every past year on record for the date, with at least 10 years, and normal.years says how many), percent of normal as a whole number (null with reason too_early when the normal is under 1.0 inch), the usual peak and the water now as a percent of it. Days has one entry per day from October 1 to September 30 with this season's water, the normal, the 10th and 90th percentiles and the lowest and highest of past seasons; a value is null when missing, never 0, and the bands need 10 past seasons. PastSeasons has the 10 newest complete past seasons and the highest and lowest peaks on record. Summaries are cached for 1 hour and season histories for 6 hours.
// @Tags snow
// @Produce json
// @Param Authorization header string true "Bearer <Firebase ID token>"
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(37.8989)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.7128)
// @Success 200 {object} SnowSeasonResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range"
// @Failure 401 {object} ErrorResponse "no valid token"
// @Failure 404 {object} ErrorResponse "no station with a recent reading and a normal within 50 miles (code no_station)"
// @Failure 502 {object} ErrorResponse "a snow station source failed and no other station qualified (code source_failed)"
// @Router /snow/season [get]
func (app *App) handleGetSnowSeason(c *gin.Context) {
	var input GetForecastDiscussionInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	s, err := app.snowSeasonService.GetSnowSeason(*input.Latitude, *input.Longitude)
	if err != nil {
		switch {
		case errors.Is(err, snowpack.ErrInvalidLatitude), errors.Is(err, snowpack.ErrInvalidLongitude):
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		case errors.Is(err, snowpack.ErrNoNormalStation):
			c.JSON(http.StatusNotFound, ErrorResponse{Error: err.Error(), Code: errorCodeNoStation})
		default:
			app.logger.Error("failed to get the snow season", "latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
			c.JSON(http.StatusBadGateway, ErrorResponse{Error: "the snow station source failed", Code: "source_failed"})
		}
		return
	}
	c.JSON(http.StatusOK, newSnowSeasonResponse(s))
}

func seasonLabel(season int) string {
	return fmt.Sprintf("%d-%02d", season-1, season%100)
}

func newSnowSeasonResponse(s *snowpack.SnowSeason) SnowSeasonResponse {
	st, sum := s.Summary.Station, s.Summary
	resp := SnowSeasonResponse{
		Station: SnowSeasonStation{ID: st.ID, Name: st.Name, Network: st.Network, ElevationFeet: st.ElevationFt,
			DistanceMiles: st.DistanceMiles, URL: st.URL},
		Summary: SnowpackSummary{Date: sum.Date, WaterInches: sum.WaterIn, NormalInches: sum.NormalIn,
			PercentOfNormal: sum.PercentOfNormal, PercentOfPeak: sum.PercentOfPeak},
		Normal:      SnowNormal{Kind: sum.Normal.Kind, Period: sum.Normal.Period, Years: sum.Normal.Years},
		Season:      s.Season,
		SeasonLabel: seasonLabel(s.Season),
		Days:        make([]SnowSeasonDay, len(s.Days)),
		PastSeasons: make([]SnowPastSeason, len(s.PastSeasons)),
		Units:       SnowSeasonUnits{Water: "in", Elevation: "ft", Distance: "mi"},
		Source:      SnowSeasonSource{Name: sum.Source.Name, URL: sum.Source.URL, Attribution: sum.Source.Attribution},
		FetchedAt:   s.FetchedAt.UTC(),
	}
	if sum.PercentReason != "" {
		reason := sum.PercentReason
		resp.Summary.PercentReason = &reason
	}
	if sum.Peak != nil {
		resp.Summary.UsualPeak = &SnowUsualPeak{WaterInches: sum.Peak.WaterIn, Month: sum.Peak.Month, Day: sum.Peak.Day}
	}
	for i, d := range s.Days {
		resp.Days[i] = SnowSeasonDay{Date: d.Date, WaterInches: d.WaterIn, NormalInches: d.NormalIn, P10Inches: d.P10In,
			P90Inches: d.P90In, LowestInches: d.MinIn, HighestInches: d.MaxIn}
	}
	for i, ps := range s.PastSeasons {
		resp.PastSeasons[i] = SnowPastSeason{Season: ps.Season, Label: seasonLabel(ps.Season), Start: ps.Start,
			WaterInches: ps.WaterIn, PeakInches: ps.PeakIn, PeakDate: ps.PeakDate, Recent: ps.Recent,
			HighestPeak: ps.HighestPeak, LowestPeak: ps.LowestPeak}
	}
	return resp
}
