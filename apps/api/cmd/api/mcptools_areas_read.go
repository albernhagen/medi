package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"medi/internal/forecastscore"
	"medi/internal/history"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/types"
	"medi/internal/videosummary"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's tools for what Medi stored about an area (MEDI-835): get_area_summary, get_area_history and
// get_forecast_scores. None can ask Claude or Gemini for anything: they only have the stores.
const (
	// storedSummaryMaxAge is the oldest summary shown, as in the daily email (summaryMaxAge in cmd/digest).
	storedSummaryMaxAge = 24 * time.Hour
	// historyToolMaxDays is the most days one get_area_history call gives.
	historyToolMaxDays = 31
)

// Statuses of each part of get_area_summary.
const (
	storedPartOK     = "stored"
	storedPartNone   = "none"
	storedPartFailed = "failed"
)

type areaIDInput struct {
	AreaID string `json:"areaId" jsonschema:"the area's id, from list_areas"`
}

type getAreaSummaryResult struct {
	Area    string          `json:"area"`
	Summary areaToolSummary `json:"summary" jsonschema:"Medi's AI summary of the conditions"`
	Tomer   areaToolVideo   `json:"chrisTomer" jsonschema:"the newest AI summary Medi has of what Chris Tomer says for the area in a Mountain Weather Update video"`
}

type areaToolSummary struct {
	Status string `json:"status" jsonschema:"stored, none (nothing current is stored) or failed"`
	Note   string `json:"note,omitempty" jsonschema:"why there is no summary; say it"`
	// CreatedAt matters: "today" in the text is that day.
	CreatedAt   *time.Time              `json:"createdAt,omitempty" jsonschema:"when it was made, in UTC; today in its text means that day"`
	Text        string                  `json:"text,omitempty"`
	Ride        []AreaSummarySuggestion `json:"ride,omitempty" jsonschema:"where the summary suggests riding: an AI's suggestion, never a statement that a slope is safe"`
	Avoid       []AreaSummarySuggestion `json:"avoid,omitempty" jsonschema:"where to stay off, from the avalanche center's forecast; give it with ride"`
	Watch       []string                `json:"watch,omitempty"`
	Gaps        []string                `json:"gaps,omitempty" jsonschema:"what the sources did not say"`
	ForecastURL string                  `json:"forecastUrl,omitempty" jsonschema:"the avalanche center's forecast: always give it"`
}

type areaToolVideo struct {
	Status string `json:"status" jsonschema:"stored, none or failed"`
	Note   string `json:"note,omitempty" jsonschema:"what to say with it"`
	// AreaVideoSummaryResponse is GET /areas/{id}/video-summary's answer.
	Video *AreaVideoSummaryResponse `json:"fromVideo,omitempty" jsonschema:"credit Chris Tomer and give the video's link and its date, publishedAt: it may be days old. newestVideo is a newer video Medi has no summary of for the area"`
}

type getAreaHistoryInput struct {
	AreaID    string   `json:"areaId,omitempty" jsonschema:"an area's id, from list_areas; give this or a point, not both"`
	Name      string   `json:"name,omitempty" jsonschema:"what to call the point in the answer"`
	Latitude  *float64 `json:"latitude,omitempty" jsonschema:"decimal degrees; give it with longitude"`
	Longitude *float64 `json:"longitude,omitempty" jsonschema:"decimal degrees"`
	From      string   `json:"from" jsonschema:"first day, YYYY-MM-DD in the place's time zone"`
	To        string   `json:"to" jsonschema:"last day, YYYY-MM-DD, included; one call gives at most 31 days"`
}

type getAreaHistoryResult struct {
	Place string `json:"place"`
	From  string `json:"from"`
	To    string `json:"to" jsonschema:"the last day in this answer, which can be before the one asked for: see more"`
	// More is how the caller gets the days that didn't fit.
	More          string           `json:"more,omitempty" jsonschema:"set when days were left out: how to ask for the next ones"`
	LeftOut       string           `json:"leftOut,omitempty" jsonschema:"what was cut to keep the answer short"`
	TimeZone      string           `json:"timeZone"`
	StationStatus string           `json:"stationStatus" jsonschema:"ok, none (no station within 25 miles) or failed"`
	Station       *HistoryStation  `json:"station" jsonschema:"where the station values were measured; credit its source"`
	Days          []historyToolDay `json:"days" jsonschema:"one for each date, oldest first; a part with nothing stored is null"`
}

type historyToolDay struct {
	Date       string                `json:"date"`
	Avalanche  *historyToolAvalanche `json:"avalanche" jsonschema:"the last forecast issued for the day; null means Medi has none, never that the danger was low"`
	Weather    *HistoryWeather       `json:"forecastWeather" jsonschema:"what the models forecast for the day that morning, across the models: not what was measured"`
	Station    *HistoryStationRead   `json:"measured" jsonschema:"what the station measured"`
	HasSummary bool                  `json:"hasSummary" jsonschema:"whether Medi kept an AI summary of the day; History on the area's page in Medi has it"`
}

type historyToolAvalanche struct {
	Zone       string                 `json:"zone"`
	Center     string                 `json:"center"`
	URL        string                 `json:"url" jsonschema:"the center's page: give it with its words"`
	IssuedAt   time.Time              `json:"issuedAt"`
	Danger     *HistoryDanger         `json:"danger" jsonschema:"by elevation band; null when the forecast didn't rate the day"`
	Problems   []avalancheToolProblem `json:"problems" jsonschema:"empty when the forecast lists none, null when they are not known"`
	BottomLine string                 `json:"bottomLine"`
}

type getForecastScoresInput struct {
	AreaID string `json:"areaId,omitempty" jsonschema:"an area's id, from list_areas; without it, the scores at Medi's benchmark sites"`
}

type getForecastScoresResult struct {
	MinDays   int     `json:"minDays" jsonschema:"fewer days than this give no ratio or correlation"`
	MinInches float64 `json:"minMeasuredInches" jsonschema:"less measured water than this gives no ratio or correlation"`
	// Sites has one entry for an area.
	Sites []BenchmarkSiteScores `json:"sites" jsonschema:"the area asked for, or each benchmark site. ratio is forecast water divided by measured water: above 1 is too much. correlation is from -1 to 1, higher is better. daysAhead is how many days before the forecast was made. status ok has scores; no_scored_days, no_station and unavailable have none"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_area_summary",
			Title: "Summary of one of my areas",
			Description: "Returns what Medi has stored in words for one of the person's saved areas: its AI summary of the conditions, and the newest summary of what Chris Tomer says for the area in a video, which may be days old. " +
				"Use it when the person asks for Medi's summary or for Chris Tomer; compare_areas has the numbers. It only reads what is stored and never makes a new one. When a part's status is none, say that none is stored." + avalancheToolRules,
			Annotations: readOnly,
		}, app.mcpGetAreaSummary)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_area_history",
			Title: "Past days at a place",
			Description: "Returns what Medi stored for each past day at one of the person's areas or at a point: the avalanche forecast issued for the day, the weather the models forecast that morning, and what the nearest snow station measured. " +
				"Use it for days that are over, such as what a storm did; get_forecast has the days ahead. At most 31 days a call: when more is there, it says how to ask for the next days." + avalancheToolRules,
			Annotations: readOnly,
		}, app.mcpGetAreaHistory)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_forecast_scores",
			Title: "How close the models have been",
			Description: "Returns how close each weather model's water forecasts, made 1 to 3 days ahead, came to what the nearest snow station measured over the last 60 days: at one of the person's areas, or at Medi's benchmark sites without an area. " +
				"Use it when the person asks which model to trust. The scores are for water (rain and melted snow), not snow depth. Name the station and the sources.",
			Annotations: readOnly,
		}, app.mcpGetForecastScores)
	})
}

func (app *App) mcpGetAreaSummary(ctx context.Context, _ *mcp.CallToolRequest, in areaIDInput) (*mcp.CallToolResult, getAreaSummaryResult, error) {
	area, err := app.ownArea(ctx, in.AreaID, "get_area_summary")
	if err != nil {
		return nil, getAreaSummaryResult{}, err
	}
	out := getAreaSummaryResult{Area: area.Name}
	ctx, cancel := context.WithTimeout(ctx, weatherToolWait)
	defer cancel()
	point, err := snowToolBefore(ctx, app, func() (*types.ForecastPoint, error) {
		return app.claude.locations.GetForecastPoint(area.Latitude, area.Longitude)
	})
	if err != nil {
		note := "The area's point could not be looked up, so what is stored can't be found. Ask again in a minute."
		if errors.Is(err, location.ErrNotCovered) {
			note = "Medi covers only the US and Canada."
		} else {
			app.logger.Error("failed to look up the point of a saved area for Claude", "error", err)
		}
		out.Summary, out.Tomer = areaToolSummary{Status: storedPartFailed, Note: note}, areaToolVideo{Status: storedPartFailed, Note: note}
		return nil, out, nil
	}
	out.Summary = app.storedSummary(ctx, *point)
	out.Tomer = app.storedVideoSummary(ctx, area.ID, point.Location)
	return nil, out, nil
}

// storedSummary reads the summary stored for the point, checked again against the avalanche forecast of now.
func (app *App) storedSummary(ctx context.Context, point types.ForecastPoint) areaToolSummary {
	failed := areaToolSummary{Status: storedPartFailed, Note: "The stored summary could not be read right now. Ask again in a minute."}
	bundle, err := snowToolBefore(ctx, app, func() (*summary.Bundle, error) { return app.claudeAreas.bundles.Build(point) })
	if err != nil {
		app.logger.Error("failed to gather an area's avalanche forecast for Claude", "error", err)
		return failed
	}
	if bundle.Avalanche.Missing == summary.MissingSourceFailed {
		failed.Note = "The avalanche forecast could not be read, so Medi can't tell whether the stored summary is still current. Ask again in a minute."
		return failed
	}
	out := areaToolSummary{Status: storedPartNone, ForecastURL: plainWords(bundle.Avalanche.URL),
		Note: "Medi has no current AI summary stored for this area, and this tool never makes one. Opening the area in Medi can make one."}
	c, madeAt, found, err := summary.Latest(ctx, app.claudeAreas.summaries, bundle, app.mcp.now(), storedSummaryMaxAge)
	if err != nil {
		app.logger.Error("a stored summary could not be read for Claude", "error", err)
		return failed
	}
	if !found {
		return out
	}
	made := madeAt.UTC()
	out.Status, out.Note, out.CreatedAt, out.Text = storedPartOK, "", &made, c.Summary
	out.Ride, out.Avoid, out.Watch, out.Gaps = suggestionsOf(c.Ride), suggestionsOf(c.Avoid), c.Watch, c.Gaps
	return out
}

// storedVideoSummary reads the newest video summary stored for the area's county or its region, of any age.
func (app *App) storedVideoSummary(ctx context.Context, areaID string, at types.LocationInfo) areaToolVideo {
	none := areaToolVideo{Status: storedPartNone,
		Note: "Medi has no summary of a Chris Tomer video for this area yet. That doesn't mean he said nothing about it."}
	place, ok := videosummary.PlaceOf(at)
	if !ok {
		return none
	}
	shown, err := videosummary.NewReader(app.claudeAreas.transcripts, app.claudeAreas.videoSummaries).Get(ctx, place)
	if err != nil {
		app.logger.Error("a stored video summary could not be read for Claude", "error", err)
		return areaToolVideo{Status: storedPartFailed, Note: "Chris Tomer's part could not be read right now. Ask again in a minute."}
	}
	video := AreaVideoSummaryResponse{AreaID: areaID}
	video.fill(shown, place)
	if video.NewestVideo != nil {
		video.NewestVideo.Title = plainWords(video.NewestVideo.Title)
	}
	if !shown.Found() {
		if video.NewestVideo != nil {
			none.Video = &video
		}
		return none
	}
	video.Video.Title = plainWords(video.Video.Title)
	return areaToolVideo{Status: storedPartOK, Video: &video}
}

func (app *App) mcpGetAreaHistory(ctx context.Context, _ *mcp.CallToolRequest, in getAreaHistoryInput) (*mcp.CallToolResult, getAreaHistoryResult, error) {
	none := getAreaHistoryResult{}
	var place snowToolPlace
	switch {
	case (in.Latitude == nil) != (in.Longitude == nil):
		return nil, none, errors.New("give both latitude and longitude")
	case (in.AreaID == "") == (in.Latitude == nil):
		return nil, none, errors.New("give an areaId, or a latitude and longitude, and not both")
	case in.AreaID != "":
		area, err := app.ownArea(ctx, in.AreaID, "get_area_history")
		if err != nil {
			return nil, none, err
		}
		place = snowToolPlace{Name: area.Name, Latitude: area.Latitude, Longitude: area.Longitude}
	default:
		place = snowToolPlace{Name: in.Name, Latitude: *in.Latitude, Longitude: *in.Longitude}
	}
	from, err1 := time.Parse(time.DateOnly, in.From)
	asked, err2 := time.Parse(time.DateOnly, in.To)
	if err1 != nil || err2 != nil || asked.Before(from) {
		return nil, none, errors.New("from and to must be two dates in order, YYYY-MM-DD")
	}
	to := from.AddDate(0, 0, historyToolMaxDays-1)
	if asked.Before(to) {
		to = asked
	}

	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	h, err := app.historyService.Get(ctx, place.Latitude, place.Longitude, in.From, to.Format(time.DateOnly))
	switch {
	case errors.Is(err, history.ErrInvalidPoint), errors.Is(err, history.ErrInvalidRange):
		return nil, none, err
	case errors.Is(err, history.ErrDailyCap):
		app.logger.Warn("the day's history reads are used up", "cap_days", history.DailyDayCap)
		return nil, none, errors.New("the day's history reads are used up; try again after 00:00 UTC")
	case err != nil:
		app.logger.Error("failed to read a place's history for Claude", "error", err)
		return nil, none, errors.New("the stored days can't be read now; ask again in a minute")
	}

	// The same mapping as GET /history.
	site := newHistoryResponse(h)
	out := getAreaHistoryResult{Place: place.label(), From: in.From, TimeZone: site.TimeZone, StationStatus: site.StationStatus, Station: site.Station}
	if out.Station != nil {
		out.Station.Name = plainWords(out.Station.Name)
	}
	days := make([]historyToolDay, len(site.Days))
	var texts []*string
	for i, d := range site.Days {
		days[i] = historyToolDay{Date: d.Date, Avalanche: newHistoryToolAvalanche(d.Avalanche), Weather: d.Weather, Station: d.Station, HasSummary: d.HasSummary}
		if days[i].Avalanche != nil {
			texts = append(texts, &days[i].Avalanche.BottomLine)
		}
	}
	// keep leaves the first n days in the answer and says how to get the rest.
	keep := func(n int) {
		last := from.AddDate(0, 0, n-1)
		out.Days, out.To, out.More = days[:n], last.Format(time.DateOnly), ""
		if last.Before(asked) {
			out.More = fmt.Sprintf("These are the days to %s: one call gives at most %d. For the next days ask again with from %s and to %s.",
				out.To, historyToolMaxDays, last.AddDate(0, 0, 1).Format(time.DateOnly), in.To)
		}
	}
	keep(len(days))
	shortenTexts(&out, &out.LeftOut, texts)
	for n := len(days) - 1; n > 0 && tooLongForClaude(out); n-- {
		keep(n)
	}
	return nil, out, nil
}

func newHistoryToolAvalanche(a *HistoryAvalanche) *historyToolAvalanche {
	if a == nil {
		return nil
	}
	out := &historyToolAvalanche{Zone: plainWords(a.Zone.Name), Center: plainWords(a.Center.Name), URL: plainWords(a.URL),
		IssuedAt: a.IssuedAt, Danger: a.Danger, BottomLine: summary.HTMLToText(a.BottomLine)}
	if a.Danger != nil {
		for _, band := range []*AvalancheDangerBandResponse{&a.Danger.Upper, &a.Danger.Middle, &a.Danger.Lower} {
			band.Display = plainWords(band.Display)
		}
	}
	if a.Problems == nil {
		return out
	}
	out.Problems = make([]avalancheToolProblem, len(a.Problems))
	for i, p := range a.Problems {
		out.Problems[i] = avalancheToolProblem{Name: plainWords(p.Name), Rank: p.Rank, Size: p.Size, Locations: byElevation(p.Locations)}
		switch {
		case p.Likelihood != nil:
			out.Problems[i].Likelihood = *p.Likelihood
		case p.LikelihoodText != nil:
			out.Problems[i].Likelihood = plainWords(*p.LikelihoodText)
		}
	}
	return out
}

func (app *App) mcpGetForecastScores(ctx context.Context, _ *mcp.CallToolRequest, in getForecastScoresInput) (*mcp.CallToolResult, getForecastScoresResult, error) {
	scorer, sites := app.claudeAreas.benchmark, forecastscore.BenchmarkSites
	if in.AreaID != "" {
		area, err := app.ownArea(ctx, in.AreaID, "get_forecast_scores")
		if err != nil {
			return nil, getForecastScoresResult{}, err
		}
		// An area is scored like a site, but by the rules of its own page.
		scorer = app.claudeAreas.scores
		sites = []forecastscore.BenchmarkSite{{ID: area.ID, Name: area.Name, Latitude: area.Latitude, Longitude: area.Longitude}}
	}
	ctx, cancel := context.WithTimeout(ctx, weatherToolWait)
	defer cancel()
	results, err := snowToolBefore(ctx, app, func() ([]forecastscore.BenchmarkResult, error) { return forecastscore.Benchmark(scorer, sites), nil })
	if err == nil && len(results) == 1 {
		err = results[0].Err
	}
	if err != nil {
		if limit := (*openmeteo.DailyLimitError)(nil); errors.As(err, &limit) {
			return nil, getForecastScoresResult{}, errors.New(claudeLimitReason(limit.ResetAt))
		}
		app.logger.Error("failed to score the forecasts for Claude", "error", err)
		return nil, getForecastScoresResult{}, errors.New("the forecast scores could not be read right now; ask again in a minute")
	}
	out := getForecastScoresResult{MinDays: forecastscore.MinDays, MinInches: forecastscore.MinMeasuredInches, Sites: make([]BenchmarkSiteScores, len(results))}
	for i, r := range results {
		if r.Err != nil {
			app.logger.Error("failed to score the forecasts at a benchmark site for Claude", "site", r.Site.ID, "error", r.Err)
		}
		// The same mapping as the site's, with the models' names.
		out.Sites[i] = newBenchmarkSiteScores(r)
		for k := range out.Sites[i].Scores {
			out.Sites[i].Scores[k].Model = modelName(out.Sites[i].Scores[k].Model)
		}
		if st := out.Sites[i].Station; st != nil {
			st.Name = plainWords(st.Name)
		}
	}
	return nil, out, nil
}
