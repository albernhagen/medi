package main

import (
	"context"
	"errors"
	"time"

	"medi/internal/weather"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's tools for what the national weather services wrote (MEDI-832): get_weather_warnings and
// get_forecast_discussion. They call no Open-Meteo.

// Who answered.
const (
	sourceNWS  = "National Weather Service"
	sourceECCC = "Environment Canada"
)

type weatherWarningsResult struct {
	Place  string `json:"place"`
	Source string `json:"source" jsonschema:"who answered: the National Weather Service in the US, Environment Canada in Canada"`
	// CheckedAt is this answer's time. The services keep an answer for 5 minutes (weather.AlertCacheTTL).
	CheckedAt time.Time                `json:"checkedAt" jsonschema:"when Medi answered, in UTC; the list is at most 5 minutes older"`
	Warnings  []WeatherAlert           `json:"warnings" jsonschema:"in force at the place, warnings first; empty means the source answered and has none"`
	Credit    *EnvironmentCanadaSource `json:"credit,omitempty" jsonschema:"give it with Environment Canada's words"`
	LeftOut   string                   `json:"leftOut,omitempty" jsonschema:"what was left out to keep the answer short"`
}

type forecastDiscussionResult struct {
	Place  string `json:"place"`
	Source string `json:"source" jsonschema:"who wrote it: the National Weather Service in the US, Environment Canada in Canada"`
	// Discussion is the US answer, TownForecast the Canadian one.
	Discussion   *ForecastDiscussionResponse `json:"discussion,omitempty" jsonschema:"the forecast office's own discussion of the weather in its region"`
	TownForecast *TownForecastTown           `json:"townForecast,omitempty" jsonschema:"the nearest town's forecast, in metric units"`
	Note         string                      `json:"note,omitempty" jsonschema:"say this with the answer"`
	Credit       *EnvironmentCanadaSource    `json:"credit,omitempty" jsonschema:"give it with Environment Canada's words"`
	LeftOut      string                      `json:"leftOut,omitempty" jsonschema:"what was left out to keep the answer short"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_weather_warnings",
			Title: "Weather warnings",
			Description: "Returns the weather warnings and watches in force at one place, in the source's own words, with their times and links: the National Weather Service's in the US, Environment Canada's in Canada. " +
				"Use it when the person asks about storms or hazards, or plans a trip for the next days. An error means it isn't known whether there are any, never that there are none. Avalanche danger is in get_avalanche_forecast.",
			Annotations: readOnly,
		}, app.mcpGetWeatherWarnings)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_forecast_discussion",
			Title: "Forecasters' discussion",
			Description: "Returns what the local forecasters wrote for one place, with its issue time and link: in the US the National Weather Service office's Area Forecast Discussion, which gives the reasoning and how sure they are; " +
				"in Canada, which has no discussion, Environment Canada's text forecast for the nearest town, in the valley. Use it for why the forecast is what it is; the numbers for the place itself are in get_forecast.",
			Annotations: readOnly,
		}, app.mcpGetForecastDiscussion)
	})
}

// wordsFailure says why there is no answer. A source's own error goes only to the log.
func (app *App) wordsFailure(place snowToolPlace, err error, what string) error {
	switch {
	case errors.Is(err, weather.ErrInvalidLatitude), errors.Is(err, weather.ErrInvalidLongitude):
		return err
	case errors.Is(err, weather.ErrNotInCanada), errors.Is(err, weather.ErrNotCovered):
		return errors.New("neither the National Weather Service nor Environment Canada covers this place")
	}
	app.logger.Error(what+" for Claude could not be read", "latitude", place.Latitude, "longitude", place.Longitude, "error", err)
	return errors.New(what + " could not be read right now; ask again in a minute")
}

func (app *App) mcpGetWeatherWarnings(_ context.Context, _ *mcp.CallToolRequest, in snowToolPlace) (*mcp.CallToolResult, weatherWarningsResult, error) {
	out := weatherWarningsResult{Place: in.label(), Source: sourceNWS, CheckedAt: app.mcp.now().UTC()}
	// Each service knows its own country from the time zone, with no call.
	alerts, err := app.usAlertService.GetAlerts(in.Latitude, in.Longitude)
	if errors.Is(err, weather.ErrNotCovered) {
		// The alerts alone: the town forecast costs more calls and would be thrown away.
		alerts, err = app.canadaAlertService.GetAlerts(in.Latitude, in.Longitude)
		out.Source, out.Credit = sourceECCC, &EnvironmentCanadaSource{Credit: weather.ECCCCredit, LicenceURL: weather.ECCCLicenceURL}
	}
	if err != nil {
		return nil, weatherWarningsResult{}, app.wordsFailure(in, err, "the weather warnings")
	}
	out.Warnings = newWeatherAlerts(alerts)
	var texts []*string
	for i := range out.Warnings {
		w := &out.Warnings[i]
		w.Name, w.Text, w.Issuer = plainWords(w.Name), plainWords(w.Text), plainWords(w.Issuer)
		for k := range w.Areas {
			w.Areas[k] = plainWords(w.Areas[k])
		}
		texts = append(texts, &w.Text)
	}
	shortenTexts(&out, &out.LeftOut, texts)
	return nil, out, nil
}

func (app *App) mcpGetForecastDiscussion(_ context.Context, _ *mcp.CallToolRequest, in snowToolPlace) (*mcp.CallToolResult, forecastDiscussionResult, error) {
	none := forecastDiscussionResult{}
	report, err := app.townForecastService.GetTownForecast(in.Latitude, in.Longitude)
	if errors.Is(err, weather.ErrNotInCanada) {
		d, err := app.weatherService.GetForecastDiscussion(in.Latitude, in.Longitude)
		if err != nil {
			return nil, none, app.wordsFailure(in, err, "the forecast discussion")
		}
		site := newForecastDiscussionResponse(d)
		site.ProductName, site.Text = plainWords(site.ProductName), plainWords(site.Text)
		out := forecastDiscussionResult{Place: in.label(), Source: sourceNWS, Discussion: &site}
		shortenTexts(&out, &out.LeftOut, []*string{&site.Text})
		return nil, out, nil
	}
	if err != nil {
		return nil, none, app.wordsFailure(in, err, "the town forecast")
	}
	// The same mapping as GET /weather/town-forecast.
	site := newTownForecastResponse(report)
	out := forecastDiscussionResult{Place: in.label(), Source: sourceECCC, Note: site.Note, Credit: &site.Source}
	switch site.TownForecast.Status {
	case townStatusNone:
		out.Note = "Environment Canada has no town forecast near this place."
	case townStatusFailed:
		return nil, none, app.wordsFailure(in, report.TownErr, "the town forecast")
	default:
		town := site.TownForecast.Town
		town.Name, town.Region = plainWords(town.Name), plainWords(town.Region)
		var texts []*string
		for i := range town.Periods {
			p := &town.Periods[i]
			p.Name, p.Label, p.Text = plainWords(p.Name), plainWords(p.Label), plainWords(p.Text)
			texts = append(texts, &p.Text)
		}
		out.TownForecast = town
		shortenTexts(&out, &out.LeftOut, texts)
	}
	return nil, out, nil
}
