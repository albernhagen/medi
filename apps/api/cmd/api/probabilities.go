package main

import (
	"errors"
	"math"
	"net/http"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/weather"

	"github.com/gin-gonic/gin"
)

// WeatherProbabilitiesResponse is the body of GET /weather/probabilities: ensemble percentiles per hour
// and chances and snowfall ranges per local day, for each model and for all models together, for 14
// days. Totals are worked out inside each member before percentiles are taken, from members anchored to their
// parent model (ADR-0330); the fields starting with raw come from the raw members. A value with no members
// behind it is null.
type WeatherProbabilitiesResponse struct {
	Point WeatherForecastPoint `json:"point"`
	Units ProbabilityUnits     `json:"units"`
	// Percentiles names the percentiles in every spread, in order: p10, p25, p50, p75 and p90.
	Percentiles []float64        `json:"percentiles" example:"10,25,50,75,90"`
	Hourly      ProbabilityTimes `json:"hourly"`
	Daily       ProbabilityDates `json:"daily"`
	// Models has each ensemble with any value, conventional first, then AI. A model with no data, or whose
	// request failed, is left out; the others stay.
	Models []ProbabilityModel `json:"models"`
	// Combined is every model's members together, each model weighted equally.
	Combined ProbabilityModel `json:"combined"`
	// FetchedAt is when the data came from Open-Meteo, in UTC. Left out when unknown.
	FetchedAt *time.Time    `json:"fetchedAt,omitempty" example:"2026-12-25T17:00:00Z"`
	Source    WeatherSource `json:"source"`
	// Adjustment says whether the days' adjusted snow chances differ from the unadjusted ones, and with which station
	// fit (MEDI-339). modelsWithoutFactor lists ensembles by id. With any status but adjusted, the days'
	// adjusted numbers equal the unadjusted ones and the hours have no adjusted totals.
	Adjustment WeatherAdjustment `json:"adjustment"`
	DerivedElevationInfo
}

// ProbabilityTimes lists the hours. Every model's hourly arrays have one entry per time.
type ProbabilityTimes struct {
	// Times are the start of each hour, local to the point, with their UTC offset (RFC 3339).
	Times []string `json:"times" example:"2026-12-25T00:00:00-07:00"`
}

// ProbabilityDates lists the local days. Every model's daily list has one entry per date.
type ProbabilityDates struct {
	Dates []string `json:"dates" example:"2026-12-25"`
}

// ProbabilityUnits names the unit of each kind of value.
type ProbabilityUnits struct {
	Snowfall      string `json:"snowfall" example:"in"`
	Precipitation string `json:"precipitation" example:"in"`
	// WindSpeed is the unit of the gusts.
	WindSpeed   string `json:"windSpeed" example:"mph"`
	Temperature string `json:"temperature" example:"°F"`
	Chance      string `json:"chance" example:"%"`
}

// ProbabilityModel is one ensemble's percentiles and chances, or all ensembles' for id "All".
type ProbabilityModel struct {
	ID   string `json:"id" example:"EcmwfEnsemble"`
	Name string `json:"name" example:"ECMWF ensemble"`
	// Kind is how the model is made: conventional (physics) or ai (machine-learned). Left out of combined,
	// which mixes both.
	Kind string `json:"kind,omitempty" enums:"conventional,ai" example:"conventional"`
	// Members is how many members, control run included, had any value.
	Members int `json:"members" example:"51"`
	// AdjustmentFactor is what this ensemble's anchored members' water is multiplied by for the adjusted numbers:
	// its parent model's factor from the station fit. Left out when it has none, and on combined.
	AdjustmentFactor *float64          `json:"adjustmentFactor,omitempty" example:"1.22"`
	Hourly           ProbabilityHourly `json:"hourly"`
	Daily            []ProbabilityDay  `json:"daily"`
}

// ProbabilityHourly holds one spread per hour. null means no member had a value that hour.
type ProbabilityHourly struct {
	// SnowTotal is the snowfall from the first hour to the end of this one, from members anchored to their parent
	// model: every member's water is multiplied by the day's anchorFactor, in the hours the parent has values for.
	SnowTotal []*ProbabilitySpread `json:"snowTotal"`
	// PrecipitationTotal is the precipitation, as water, from the first hour to the end of this one, from the
	// same anchored members.
	PrecipitationTotal []*ProbabilitySpread `json:"precipitationTotal"`
	// RawSnowTotal is snowTotal from the raw members, before the anchor.
	RawSnowTotal []*ProbabilitySpread `json:"rawSnowTotal"`
	// RawPrecipitationTotal is precipitationTotal from the raw members, before the anchor.
	RawPrecipitationTotal []*ProbabilitySpread `json:"rawPrecipitationTotal"`
	// AdjustedSnowTotal is snowTotal with each member's anchored water multiplied by its parent model's station
	// fit factor too, as the days' adjusted chances are. Left out when no ensemble behind
	// it has a factor.
	AdjustedSnowTotal []*ProbabilitySpread `json:"adjustedSnowTotal,omitempty"`
	// AdjustedPrecipitationTotal is precipitationTotal with the same adjustment. Left out with adjustedSnowTotal.
	AdjustedPrecipitationTotal []*ProbabilitySpread `json:"adjustedPrecipitationTotal,omitempty"`
	// Gust is the highest gust in the hour, from the models that send gusts (GFS and ECMWF) only.
	Gust []*ProbabilitySpread `json:"gust"`
	// Temperature is the hour's temperature at the answer's elevation, from the ensembles that send it only. The
	// anchor and the station fit don't change it.
	Temperature []*ProbabilitySpread `json:"temperature"`
}

// ProbabilitySpread is the percentiles across members for one hour, and how many members they come from.
type ProbabilitySpread struct {
	P10     float64 `json:"p10" example:"0.4"`
	P25     float64 `json:"p25" example:"1.1"`
	P50     float64 `json:"p50" example:"2.3"`
	P75     float64 `json:"p75" example:"4"`
	P90     float64 `json:"p90" example:"6.2"`
	Members int     `json:"members" example:"51"`
}

// ProbabilityDay gives the chance of each threshold on one local day.
type ProbabilityDay struct {
	Date string `json:"date" example:"2026-12-25"`
	// AnchorFactor is what every member's water was multiplied by this day, in the hours its parent single model
	// has water values for, so that the ensemble's mean water there matches the parent's: from 0.5 to 2.5, and 1 when
	// either had under 0.05 in. Left out when the parent has no water for the day, so its members are the raw
	// ones, and on combined, which mixes them.
	AnchorFactor *float64 `json:"anchorFactor,omitempty" example:"1.47"`
	// Snow is the chance the day's snowfall is at least 1, 6 and 12 inches, from the anchored members.
	Snow []ProbabilityChance `json:"snow"`
	// Snowfall is the range of the day's snowfall, from each member's day total.
	Snowfall ProbabilityDayRange `json:"snowfall"`
	// Gust is the chance the day's highest gust is at least 30 and 50 mph, from the models that send gusts.
	Gust []ProbabilityChance `json:"gust"`
	// RawSnow is snow from the raw members, before the anchor.
	RawSnow []ProbabilityChance `json:"rawSnow"`
	// RawSnowfall is snowfall from the raw members.
	RawSnowfall ProbabilityDayRange `json:"rawSnowfall"`
	// AdjustedSnow is snow with each member's anchored water multiplied by its parent model's station fit factor
	// too; equal to snow where there is no factor.
	AdjustedSnow []ProbabilityChance `json:"adjustedSnow"`
	// AdjustedSnowfall is snowfall with the same adjustment.
	AdjustedSnowfall ProbabilityDayRange `json:"adjustedSnowfall"`
}

// ProbabilityChance is the chance of reaching AtLeast. Chance is null, and Members 0, when no member fully
// covers the day.
type ProbabilityChance struct {
	AtLeast float64  `json:"atLeast" example:"6"`
	Chance  *float64 `json:"chance" example:"35.3"`
	Members int      `json:"members" example:"51"`
}

// ProbabilityDayRange is the 10th, 50th and 90th percentile of one day's total across members. Each is
// null, and Members 0, when no member fully covers the day.
type ProbabilityDayRange struct {
	P10     *float64 `json:"p10" example:"0.5"`
	P50     *float64 `json:"p50" example:"3.2"`
	P90     *float64 `json:"p90" example:"8.1"`
	Members int      `json:"members" example:"51"`
}

var probabilityUnits = ProbabilityUnits{Snowfall: "in", Precipitation: "in", WindSpeed: "mph", Temperature: "°F", Chance: "%"}

// handleGetWeatherProbabilities godoc
// @Summary Get ensemble percentiles of snow, precipitation, gusts and temperature and chances of snow and gusts for a point
// @Description Looks up the point, then the GFS, ECMWF, GEM, ECMWF AI and GFS AI ensembles for 14 days, in two Open-Meteo requests. Per model and for all models together (each model weighted equally): the 10th, 25th, 50th, 75th and 90th percentiles per hour of the running snow and precipitation totals, of gusts and of temperature, and per local day the 10th, 50th and 90th percentiles of the day's snowfall and the chance of at least 1, 6 and 12 inches of snow and of gusts of at least 30 and 50 mph. Only GFS and ECMWF send gusts. An ensemble that sends no gusts or no temperature has null there and is left out of the combined ones. Every number carries the member count behind it. Members are anchored to their parent single model: each day, every member's water is multiplied by one factor (daily anchorFactor, 0.5 to 2.5) that brings the ensemble's mean water to the parent's; it is 1 when either has under 0.05 in, and hours past the end of the parent's run are not multiplied. rawSnowTotal, rawPrecipitationTotal, rawSnow and rawSnowfall are the same numbers from the members before that. When one request fails, the other's models still answer. Each call can spend Open-Meteo calls, up to the shared daily cap. With elevationFeet, the chances are worked out at that elevation from the same ensembles at the point's own (derived true): each hour's rain or snow split and snow ratio come from the forecast worked out there; temperature moves by 0.65°C per 100 m, as in the forecast; water and gusts do not change. No Open-Meteo call is made for the other elevation. Each day also has adjustedSnow and adjustedSnowfall: the same, with each member's anchored water multiplied by its parent model's factor from the point's stored station fit; they equal the unadjusted ones when there is no factor, and adjustment says why. Where a factor applies, each hour also has the percentiles of the adjusted running totals, adjustedSnowTotal and adjustedPrecipitationTotal; they are left out where none does. Gusts are not adjusted. The fit is read from storage: it costs no Open-Meteo call.
// @Tags weather
// @Produce json
// @Param latitude query number true "Latitude in decimal degrees" minimum(-90) maximum(90) example(39.11539)
// @Param longitude query number true "Longitude in decimal degrees" minimum(-180) maximum(180) example(-107.65840)
// @Param elevationFeet query number false "Elevation in feet to work the chances out at: 0 to 20,500 and within 6,000 of the point's own" example(12518)
// @Success 200 {object} WeatherProbabilitiesResponse
// @Failure 400 {object} ErrorResponse "latitude or longitude missing or out of range, or elevationFeet not a number or out of range (code invalid_elevation)"
// @Failure 404 {object} ErrorResponse "the point is outside the US and Canada (code not_covered)"
// @Failure 502 {object} ErrorResponse "a provider failed, or no ensemble had data"
// @Failure 503 {object} ErrorResponse "the Open-Meteo daily call limit refused both requests (code daily_limit); Retry-After says when calls start again"
// @Router /weather/probabilities [get]
func (app *App) handleGetWeatherProbabilities(c *gin.Context) {
	var input GetForecastPointInput
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}

	elevation, ok := elevationQuery(c)
	if !ok {
		return
	}

	point, ok := app.forecastPointFor(c, input)
	if !ok {
		return
	}

	var probabilities *weather.Probabilities
	var err error
	if elevation != nil {
		probabilities, err = app.probabilityService.GetProbabilitiesAtElevation(*point, *elevation)
	} else {
		probabilities, err = app.probabilityService.GetProbabilities(*point)
	}
	if err != nil {
		if errors.Is(err, weather.ErrElevationOutOfRange) {
			writeElevationOutOfRange(c)
			return
		}
		if errors.Is(err, openmeteo.ErrDailyLimit) {
			writeDailyLimit(c, err)
			return
		}
		app.logger.Error("failed to get weather probabilities",
			"latitude", *input.Latitude, "longitude", *input.Longitude, "error", err)
		c.JSON(http.StatusBadGateway, ErrorResponse{Error: "failed to get probabilities"})
		return
	}

	c.JSON(http.StatusOK, newWeatherProbabilitiesResponse(probabilities))
}

// newWeatherProbabilitiesResponse turns the domain probabilities into the response.
func newWeatherProbabilitiesResponse(p *weather.Probabilities) WeatherProbabilitiesResponse {
	resp := WeatherProbabilitiesResponse{
		Point:       newWeatherForecastPoint(p.ForecastPoint, p.Timezone),
		Units:       probabilityUnits,
		Percentiles: weather.Percentiles,
		Models:      make([]ProbabilityModel, 0, len(p.Models)),
		FetchedAt:   fetchedAt(p.FetchedAt),
		Source:      openMeteoSource,
		Adjustment: WeatherAdjustment{
			Status:              string(p.Adjustment.Status),
			Reason:              p.Adjustment.Reason,
			StationName:         p.Adjustment.StationName,
			From:                p.Adjustment.From,
			To:                  p.Adjustment.To,
			ModelsWithoutFactor: append([]string{}, p.Adjustment.ModelsWithoutFactor...),
		},

		DerivedElevationInfo: newDerivedElevationInfo(p.Derived),
	}
	resp.Hourly.Times = make([]string, len(p.Hours))
	for i, h := range p.Hours {
		resp.Hourly.Times[i] = h.Format(time.RFC3339)
	}
	resp.Daily.Dates = make([]string, len(p.Days))
	for i, d := range p.Days {
		resp.Daily.Dates[i] = d.Format(time.DateOnly)
	}

	names := map[string]string{weather.EnsembleAll: "All models"}
	for _, m := range weather.EnsembleModels {
		names[m.ID] = m.Name
	}
	for _, m := range p.Models {
		resp.Models = append(resp.Models, newProbabilityModel(m, names[m.Model], resp.Daily.Dates))
	}
	resp.Combined = newProbabilityModel(p.Combined, names[weather.EnsembleAll], resp.Daily.Dates)
	return resp
}

func newProbabilityModel(m weather.ModelProbabilities, name string, dates []string) ProbabilityModel {
	out := ProbabilityModel{
		ID:      m.Model,
		Name:    name,
		Kind:    string(m.Kind),
		Members: m.Members,
		Hourly: ProbabilityHourly{
			SnowTotal:          spreads(m.SnowTotal),
			PrecipitationTotal: spreads(m.PrecipitationTotal),
			Gust:               spreads(m.Gust),
			Temperature:        spreads(m.Temperature),

			RawSnowTotal:          spreads(m.RawSnowTotal),
			RawPrecipitationTotal: spreads(m.RawPrecipitationTotal),

			AdjustedSnowTotal:          spreads(m.AdjustedSnowTotal),
			AdjustedPrecipitationTotal: spreads(m.AdjustedPrecipitationTotal),
		},
		Daily: make([]ProbabilityDay, len(m.Days)),
	}
	if m.Factor > 0 {
		factor := m.Factor
		out.AdjustmentFactor = &factor
	}
	for i, d := range m.Days {
		out.Daily[i] = ProbabilityDay{
			Date:     dates[i],
			Snow:     chances(d.SnowAtLeast, weather.SnowThresholdsInches),
			Snowfall: dayRange(d.Snowfall),
			Gust:     chances(d.GustAtLeast, weather.GustThresholdsMph),

			RawSnow:     chances(d.RawSnowAtLeast, weather.SnowThresholdsInches),
			RawSnowfall: dayRange(d.RawSnowfall),

			AdjustedSnow:     chances(d.AdjustedSnowAtLeast, weather.SnowThresholdsInches),
			AdjustedSnowfall: dayRange(d.AdjustedSnowfall),
		}
		if d.AnchorFactor > 0 {
			factor := round2(d.AnchorFactor)
			out.Daily[i].AnchorFactor = &factor
		}
	}
	return out
}

func spreads(in []weather.Spread) []*ProbabilitySpread {
	out := make([]*ProbabilitySpread, len(in))
	for i, s := range in {
		if s.Members == 0 || len(s.Values) != 5 {
			continue
		}
		out[i] = &ProbabilitySpread{
			P10: round2(s.Values[0]), P25: round2(s.Values[1]), P50: round2(s.Values[2]),
			P75: round2(s.Values[3]), P90: round2(s.Values[4]), Members: s.Members,
		}
	}
	return out
}

func dayRange(s weather.Spread) ProbabilityDayRange {
	if s.Members == 0 || len(s.Values) != 5 {
		return ProbabilityDayRange{}
	}
	at := func(i int) *float64 {
		v := round2(s.Values[i])
		return &v
	}
	return ProbabilityDayRange{P10: at(0), P50: at(2), P90: at(4), Members: s.Members}
}

func chances(in []weather.Chance, thresholds []float64) []ProbabilityChance {
	out := make([]ProbabilityChance, len(in))
	for i, ch := range in {
		out[i] = ProbabilityChance{AtLeast: thresholds[i], Members: ch.Members}
		if ch.Members > 0 {
			pct := math.Round(ch.Probability*1000) / 10
			out[i].Chance = &pct
		}
	}
	return out
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
