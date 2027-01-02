package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/snowpack"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's snowpack tools (MEDI-833): get_snowpack, get_snow_season and list_snow_stations. They read the
// services behind GET /snow/season, /snow/stations and /snow/stations/map, with those services' caches and
// daily caps, and never call Open-Meteo.
const (
	// snowToolMaxPlaces is the most places one get_snowpack call may ask for.
	snowToolMaxPlaces = 10
	// snowToolWait is how long get_snowpack waits for its places. One that is not in by then is marked failed,
	// so a slow source never holds back the others; its answer still fills the cache.
	snowToolWait = 25 * time.Second
	// snowToolMaxChars is the longest answer, as JSON.
	snowToolMaxChars = 60_000
	// snowToolMaxNameChars cuts a place's name, which comes back in the answer.
	snowToolMaxNameChars = 100
)

// Statuses of one place of get_snowpack.
const (
	snowPlaceOK        = "ok"
	snowPlaceNoStation = "no_station"
	snowPlaceFailed    = "failed"
)

const snowToolFailedReason = "The snow station source failed. Ask again in a minute."

var errSnowToolPanic = errors.New("a lookup for Claude panicked")

type snowToolPlace struct {
	Name      string  `json:"name,omitempty" jsonschema:"what to call the place in the answer"`
	Latitude  float64 `json:"latitude" jsonschema:"decimal degrees, -90 to 90"`
	Longitude float64 `json:"longitude" jsonschema:"decimal degrees, -180 to 180"`
}

// label is the name, cut to snowToolMaxNameChars, or else the coordinates.
func (p snowToolPlace) label() string {
	name := []rune(strings.TrimSpace(p.Name))
	if len(name) == 0 {
		return fmt.Sprintf("%g, %g", p.Latitude, p.Longitude)
	}
	return string(name[:min(len(name), snowToolMaxNameChars)])
}

type getSnowpackInput struct {
	Places []snowToolPlace `json:"places" jsonschema:"1 to 10 places in the US or Canada"`
}

type getSnowpackResult struct {
	Places []snowToolSnowpack `json:"places" jsonschema:"one entry for each place asked for, in the same order"`
	// Sources credits each source once.
	Sources []SnowSeasonSource `json:"sources" jsonschema:"where the numbers come from; show the attribution with them when there is one"`
}

type snowToolStation struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Network       string   `json:"network" jsonschema:"SNOTEL, BC snow station or AB snow station"`
	ElevationFeet *float64 `json:"elevationFeet"`
	DistanceMiles float64  `json:"distanceMiles" jsonschema:"from the place, in a straight line"`
	URL           string   `json:"url"`
}

// snowToolWater is the water in the snow against normal, as GET /snow/season's summary gives it.
type snowToolWater struct {
	Station       *snowToolStation `json:"station" jsonschema:"the station every number is from; null when there is none"`
	ReadingDate   *string          `json:"readingDate" jsonschema:"the station's day the water, normal and percents are for"`
	ReadingAt     *time.Time       `json:"readingAt" jsonschema:"when that day's water was read, in UTC; null when the source gives only the day"`
	WaterInches   *float64         `json:"waterInches" jsonschema:"snow water: the water held in the snow, not its depth"`
	NormalInches  *float64         `json:"normalInches" jsonschema:"normal snow water for the date"`
	Normal        *SnowNormal      `json:"normal" jsonschema:"what the normal is made from"`
	Percent       *int             `json:"percentOfNormal" jsonschema:"snow water as a percent of normal; null with percentOfNormalReason"`
	PercentReason *string          `json:"percentOfNormalReason" jsonschema:"why percentOfNormal is null"`
	UsualPeak     *SnowUsualPeak   `json:"usualPeak" jsonschema:"the station's median peak snow water and its usual date"`
	OfPeak        *int             `json:"percentOfUsualPeak" jsonschema:"snow water as a percent of the usual peak; null with percentOfUsualPeakReason"`
	OfPeakReason  *string          `json:"percentOfUsualPeakReason" jsonschema:"why percentOfUsualPeak is null"`
}

type snowToolSnowpack struct {
	Place     string  `json:"place"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Status    string  `json:"status" jsonschema:"ok, no_station (none in range) or failed (this place could not be done this time)"`
	snowToolWater
	DepthInches      *float64   `json:"depthInches" jsonschema:"snow depth at the same station; null with depthReason"`
	DepthReadingDate *string    `json:"depthReadingDate" jsonschema:"the station's day the depth is from"`
	DepthReadingAt   *time.Time `json:"depthReadingAt" jsonschema:"when the depth was read, in UTC; null when not known"`
	DepthReason      *string    `json:"depthReason" jsonschema:"why depthInches is null"`
}

type getSnowSeasonInput struct {
	snowToolPlace
	From string `json:"from,omitempty" jsonschema:"first day of a daily range, YYYY-MM-DD, in this season (October 1 to September 30); give to as well"`
	To   string `json:"to,omitempty" jsonschema:"last day of the daily range, YYYY-MM-DD"`
}

type getSnowSeasonResult struct {
	Place string `json:"place"`
	snowToolWater
	SeasonLabel string          `json:"seasonLabel" jsonschema:"such as 2026-27: October 1 to September 30"`
	Step        string          `json:"step" jsonschema:"week or day: how far apart the entries of days are"`
	Days        []SnowSeasonDay `json:"days" jsonschema:"inches of snow water: this season's, the normal, and the 10th and 90th percentiles, lowest and highest of past seasons; null when missing or not measured yet"`
	// PastSeasons are the ones the site's chart can show.
	PastSeasons []snowToolPastSeason `json:"pastSeasons" jsonschema:"the 10 newest past seasons and those with the highest and lowest peak on record"`
	LeftOut     string               `json:"leftOut,omitempty" jsonschema:"what was left out to keep the answer short"`
	Source      SnowSeasonSource     `json:"source" jsonschema:"where the numbers come from; show the attribution with them when there is one"`
}

type snowToolPastSeason struct {
	Label       string     `json:"label"`
	PeakInches  float64    `json:"peakInches"`
	PeakDate    string     `json:"peakDate"`
	HighestPeak bool       `json:"highestPeak" jsonschema:"the highest peak on record"`
	LowestPeak  bool       `json:"lowestPeak" jsonschema:"the lowest peak on record"`
	WaterInches []*float64 `json:"waterInches" jsonschema:"its snow water on the same calendar day as each entry of days; the whole list is null when leftOut names the season"`
}

type listSnowStationsInput struct {
	snowToolPlace
	MaxMiles *float64 `json:"maxMiles,omitempty" jsonschema:"how far to look, in miles, up to 50; 50 when left out"`
}

type listSnowStationsResult struct {
	Place    string                  `json:"place"`
	MaxMiles float64                 `json:"maxMiles"`
	Stations []snowToolListedStation `json:"stations" jsonschema:"nearest first; empty when no station in range has a recent reading"`
	// Unavailable are stations in range whose readings could not be fetched this time.
	Unavailable []snowToolStation    `json:"unavailable" jsonschema:"stations in range whose readings could not be fetched this time"`
	Sources     []SnowStationsSource `json:"sources" jsonschema:"where the readings come from; failed means some of its stations or readings are missing this time; show the attribution when there is one"`
	LeftOut     string               `json:"leftOut,omitempty" jsonschema:"what was left out to keep the answer short"`
}

type snowToolListedStation struct {
	snowToolStation
	Latitude         float64    `json:"latitude"`
	Longitude        float64    `json:"longitude"`
	ReadingDate      string     `json:"readingDate" jsonschema:"the station's day the readings are from"`
	ReadingAt        *time.Time `json:"readingAt" jsonschema:"when they were read, in UTC; null when not known"`
	DepthInches      *float64   `json:"depthInches"`
	NewSnow24hInches *float64   `json:"newSnow24hInches" jsonschema:"rise in depth over 24 hours"`
	NewSnow3dInches  *float64   `json:"newSnow3dInches" jsonschema:"rise in depth over 3 days; only the 3 stations nearest the place, within 15 miles, have it"`
	NewSnow7dInches  *float64   `json:"newSnow7dInches" jsonschema:"rise in depth over 7 days; same stations as newSnow3dInches"`
	WaterInches      *float64   `json:"waterInches" jsonschema:"snow water: the water held in the snow"`
	AirTempF         *float64   `json:"airTempF" jsonschema:"same stations as newSnow3dInches"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_snowpack",
			Title: "Snowpack against normal",
			Description: "Returns the measured snowpack now for 1 to 10 places in the US and Canada in one call: percent of normal, percent of the usual peak, snow water and snow depth, " +
				"each from the nearest snow station within 50 miles that has a recent reading and a normal. Use it for how the snowpack compares with a usual year. Percent of normal compares snow water, the water held in the snow, not depth. " +
				"Name the station and its reading time with the numbers. A place that failed has status failed and the others still come back.",
			Annotations: readOnly,
		}, app.mcpGetSnowpack)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_snow_season",
			Title: "Snow season so far",
			Description: "Returns one place's season of snow water against normal and past seasons, the same values as the season chart on Medi's site. " +
				"Use it for how the season went or how it compares with other years; get_snowpack has today alone, for several places. One entry a week from October 1, plus the newest reading; give from and to for every day of a range in this season. Past seasons are lined up with those days by calendar date.",
			Annotations: readOnly,
		}, app.mcpGetSnowSeason)
		mcp.AddTool(server, &mcp.Tool{
			Name:  "list_snow_stations",
			Title: "Snow stations near a place",
			Description: "Lists the snow stations within 50 miles of a place in the US or British Columbia, nearest first, with their latest snow depth, new snow, snow water and air temperature. " +
				"Use it for what was measured on the ground and where, such as last night's new snow. Alberta's stations are not in it; get_snowpack and get_snow_season use them.",
			Annotations: readOnly,
		}, app.mcpListSnowStations)
	})
}

func (app *App) mcpGetSnowpack(ctx context.Context, _ *mcp.CallToolRequest, in getSnowpackInput) (*mcp.CallToolResult, getSnowpackResult, error) {
	if len(in.Places) < 1 || len(in.Places) > snowToolMaxPlaces {
		return nil, getSnowpackResult{}, fmt.Errorf("give 1 to %d places, not %d", snowToolMaxPlaces, len(in.Places))
	}
	return nil, app.snowpackAt(ctx, in.Places, snowToolWait), nil
}

// snowpackAt looks up the places at the same time and answers within wait.
func (app *App) snowpackAt(ctx context.Context, places []snowToolPlace, wait time.Duration) getSnowpackResult {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	out := getSnowpackResult{Places: make([]snowToolSnowpack, len(places)), Sources: []SnowSeasonSource{}}
	credits := make([]*SnowSeasonSource, len(places))
	var wg sync.WaitGroup
	for i, place := range places {
		wg.Go(func() { out.Places[i], credits[i] = app.snowpackOf(ctx, place) })
	}
	wg.Wait()
	for _, credit := range credits {
		if credit != nil && !slices.Contains(out.Sources, *credit) {
			out.Sources = append(out.Sources, *credit)
		}
	}
	return out
}

// snowpackOf looks up one place and its source's credit, nil without a station. It answers when ctx ends.
func (app *App) snowpackOf(ctx context.Context, place snowToolPlace) (snowToolSnowpack, *SnowSeasonSource) {
	out := snowToolSnowpack{Place: place.label(), Latitude: place.Latitude, Longitude: place.Longitude}
	sum, err := snowToolBefore(ctx, app, func() (*snowpack.SnowpackSummary, error) {
		return app.snowSeasonService.GetSnowpackSummary(place.Latitude, place.Longitude)
	})
	if err != nil {
		reason := app.snowToolReason(place, err)
		out.Status = snowPlaceFailed
		if errors.Is(err, snowpack.ErrNoNormalStation) {
			out.Status = snowPlaceNoStation
		}
		out.PercentReason, out.OfPeakReason, out.DepthReason = &reason, &reason, &reason
		return out, nil
	}
	out.Status, out.snowToolWater = snowPlaceOK, newSnowToolWater(*sum)
	credit := SnowSeasonSource{Name: sum.Source.Name, URL: sum.Source.URL, Attribution: sum.Source.Attribution}

	depth, err := snowToolBefore(ctx, app, func() (*snowpack.StationReadings, error) {
		return app.snowDepthService.GetStationReadings(sum.Station)
	})
	switch {
	case err != nil:
		app.logger.Warn("a snowpack answer for Claude has no depth", "station", sum.Station.ID, "error", err)
		out.DepthReason = new("The station's snow depth could not be read this time.")
	case depth != nil && depth.DepthIn != nil:
		out.DepthInches, out.DepthReadingDate, out.DepthReadingAt = depth.DepthIn, &depth.Date, fetchedAt(depth.ReadingAt)
	case depth != nil && depth.DepthLeftOut:
		out.DepthReason = new("The station's newest snow depth is less than the water in its snow, which can't be right, so it is left out.")
	case sum.Station.Network == snowpack.NetworkAB:
		out.DepthReason = new("Medi reads no snow depth from Alberta's stations.")
	default:
		out.DepthReason = new("The station has sent no snow depth in the last few days.")
	}
	return out, &credit
}

func (app *App) mcpGetSnowSeason(_ context.Context, _ *mcp.CallToolRequest, in getSnowSeasonInput) (*mcp.CallToolResult, getSnowSeasonResult, error) {
	if (in.From == "") != (in.To == "") {
		return nil, getSnowSeasonResult{}, errors.New("give both from and to, or neither")
	}
	season, err := app.snowSeasonService.GetSnowSeason(in.Latitude, in.Longitude)
	if err != nil {
		return nil, getSnowSeasonResult{}, errors.New(app.snowToolReason(in.snowToolPlace, err))
	}
	step, rows := "week", season.Weekly()
	if in.From != "" {
		step = "day"
		if rows, err = season.Daily(in.From, in.To); err != nil {
			return nil, getSnowSeasonResult{}, err
		}
	}

	// The same mapping as GET /snow/season, over the chosen days.
	chosen := *season
	chosen.Days = rows.Days
	site := newSnowSeasonResponse(&chosen)
	out := getSnowSeasonResult{
		Place: in.label(), snowToolWater: newSnowToolWater(season.Summary), SeasonLabel: site.SeasonLabel, Step: step,
		Days: site.Days, PastSeasons: make([]snowToolPastSeason, len(site.PastSeasons)), Source: site.Source,
	}
	for i, p := range site.PastSeasons {
		out.PastSeasons[i] = snowToolPastSeason{Label: p.Label, PeakInches: p.PeakInches, PeakDate: p.PeakDate,
			HighestPeak: p.HighestPeak, LowestPeak: p.LowestPeak, WaterInches: rows.Past[i]}
	}
	// A whole season of days fits without the past seasons' daily water, which goes oldest first.
	var dropped []string
	for i := len(out.PastSeasons) - 1; i >= 0 && tooLongForClaude(out); i-- {
		out.PastSeasons[i].WaterInches = nil
		dropped = append(dropped, out.PastSeasons[i].Label)
		out.LeftOut = fmt.Sprintf("The daily snow water of the past seasons %s was left out to keep the answer under %d characters. Ask for a shorter range to get it.",
			strings.Join(dropped, ", "), snowToolMaxChars)
	}
	return nil, out, nil
}

func (app *App) mcpListSnowStations(_ context.Context, _ *mcp.CallToolRequest, in listSnowStationsInput) (*mcp.CallToolResult, listSnowStationsResult, error) {
	miles := snowpack.MapMaxDistanceMiles
	if in.MaxMiles != nil {
		miles = *in.MaxMiles
	}
	if miles <= 0 || miles > snowpack.MapMaxDistanceMiles {
		return nil, listSnowStationsResult{}, fmt.Errorf("maxMiles must be over 0 and at most %g", snowpack.MapMaxDistanceMiles)
	}
	got, err := snowpack.StationsAround(app.snowDepthService, in.Latitude, in.Longitude, miles)
	if err != nil {
		return nil, listSnowStationsResult{}, errors.New(app.snowToolReason(in.snowToolPlace, err))
	}
	out := listSnowStationsResult{
		Place: in.label(), MaxMiles: miles, Stations: make([]snowToolListedStation, len(got.Stations)),
		Unavailable: make([]snowToolStation, len(got.Unavailable)), Sources: newSnowStationsSources(got.Sources),
	}
	for i, r := range got.Stations {
		out.Stations[i] = snowToolListedStation{
			snowToolStation: newSnowToolStation(r.Station), Latitude: r.Station.Latitude, Longitude: r.Station.Longitude,
			ReadingDate: r.Date, ReadingAt: fetchedAt(r.ReadingAt), DepthInches: r.DepthIn, NewSnow24hInches: r.NewSnow24hIn,
			NewSnow3dInches: r.NewSnow3dIn, NewSnow7dInches: r.NewSnow7dIn, WaterInches: r.WaterIn, AirTempF: r.AirTempF,
		}
	}
	for i, st := range got.Unavailable {
		out.Unavailable[i] = newSnowToolStation(st)
	}
	for len(out.Stations) > 0 && tooLongForClaude(out) {
		out.Stations = out.Stations[:len(out.Stations)-1]
		out.LeftOut = fmt.Sprintf("The %d furthest stations were left out to keep the answer under %d characters.",
			len(got.Stations)-len(out.Stations), snowToolMaxChars)
	}
	return nil, out, nil
}

// snowToolBefore runs f and returns its answer, or ctx's error when ctx ends first. f runs on its own
// goroutine, where recoverMCP can't catch a panic, so a panic becomes an error here.
func snowToolBefore[T any](ctx context.Context, app *App, f func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				app.logger.Error("a lookup for Claude panicked", "panic", r)
				done <- answer{err: errSnowToolPanic}
			}
		}()
		value, err := f()
		done <- answer{value: value, err: err}
	}()
	select {
	case a := <-done:
		return a.value, a.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

// snowToolReason says in words why a lookup failed. A source's own error goes only to the log.
func (app *App) snowToolReason(place snowToolPlace, err error) string {
	switch {
	case errors.Is(err, snowpack.ErrInvalidLatitude), errors.Is(err, snowpack.ErrInvalidLongitude):
		return err.Error()
	case errors.Is(err, snowpack.ErrNoNormalStation):
		return fmt.Sprintf("No snow station within %g miles has a snow water reading from the last %d days and a normal to compare it with.",
			snowpack.NormalsMaxDistanceMiles, snowpack.MaxReadingAgeDays)
	}
	app.logger.Error("a snowpack lookup for Claude failed", "latitude", place.Latitude, "longitude", place.Longitude, "error", err)
	if errors.Is(err, context.DeadlineExceeded) {
		return "The snow station source took too long. Ask for this place again in a minute."
	}
	return snowToolFailedReason
}

func newSnowToolWater(sum snowpack.SnowpackSummary) snowToolWater {
	station := newSnowToolStation(sum.Station)
	out := snowToolWater{
		Station: &station, ReadingDate: &sum.Date, ReadingAt: fetchedAt(sum.ReadingAt()), WaterInches: &sum.WaterIn, NormalInches: &sum.NormalIn,
		Normal:  &SnowNormal{Kind: sum.Normal.Kind, Period: sum.Normal.Period, Years: sum.Normal.Years},
		Percent: sum.PercentOfNormal, OfPeak: sum.PercentOfPeak,
	}
	if sum.PercentOfNormal == nil {
		out.PercentReason = new(fmt.Sprintf("Too early to compare: the normal for this date is under %g inch of snow water.", snowpack.MinNormalForPercentIn))
	}
	if sum.Peak != nil {
		out.UsualPeak = &SnowUsualPeak{WaterInches: sum.Peak.WaterIn, Month: sum.Peak.Month, Day: sum.Peak.Day}
	}
	if sum.PercentOfPeak == nil {
		out.OfPeakReason = new("The station has no usual peak on record.")
	}
	return out
}

func newSnowToolStation(st snowpack.Station) snowToolStation {
	out := snowToolStation{ID: st.ID, Name: st.Name, Network: st.Network, DistanceMiles: st.DistanceMiles, URL: st.URL}
	// The networks' adapters leave the elevation 0 when the source gives none.
	if st.ElevationFt != 0 {
		out.ElevationFeet = &st.ElevationFt
	}
	return out
}

// tooLongForClaude reports whether the answer is over snowToolMaxChars as JSON, counted in bytes, which are
// never fewer than its characters.
func tooLongForClaude(answer any) bool {
	body, err := json.Marshal(answer)
	return err == nil && len(body) > snowToolMaxChars
}
