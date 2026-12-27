package main

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"medi/internal/digest"
	"medi/internal/summary"
	"medi/internal/types"
)

// summaryMaxAge is the oldest stored summary the email shows. The API makes them; a summary from
// yesterday morning is left out rather than sent as today's.
const summaryMaxAge = 24 * time.Hour

// forecasts adapts the summary bundle builder (the weather and avalanche services) and the stored
// summaries to digest.Conditions (MEDI-174). It never asks Claude for a summary: it reads only
// what the API stored. One run builds each point once, however many people saved it.
type forecasts struct {
	locate func(lat, lon float64) (*types.ForecastPoint, error)
	build  func(types.ForecastPoint) (*summary.Bundle, error)
	// store is nil when there are no stored summaries to read.
	store  summary.Store
	now    func() time.Time
	logger *slog.Logger

	mu   sync.Mutex
	memo map[[2]float64]digest.Forecast
}

func (f *forecasts) For(ctx context.Context, a digest.Area) (digest.Forecast, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	f.mu.Lock()
	if fc, ok := f.memo[key]; ok {
		f.mu.Unlock()
		return fc, nil
	}
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return digest.Forecast{}, err
	}
	point, err := f.locate(a.Latitude, a.Longitude)
	if err != nil {
		return digest.Forecast{}, fmt.Errorf("look up the point: %w", err)
	}
	bundle, err := f.build(*point)
	if err != nil {
		return digest.Forecast{}, fmt.Errorf("gather the sources: %w", err)
	}
	now := f.now()
	fc := forecastFrom(bundle, now)
	if f.store != nil {
		c, _, found, err := summary.Latest(ctx, f.store, bundle, now, summaryMaxAge)
		switch {
		case err != nil:
			// The summary is optional: the email goes without it.
			f.logger.Warn("digest: could not read the stored summary; sending without it", "error", err)
		case found:
			fc.Summary = c.Summary
		}
	}
	f.mu.Lock()
	if f.memo == nil {
		f.memo = map[[2]float64]digest.Forecast{}
	}
	f.memo[key] = fc
	f.mu.Unlock()
	return fc, nil
}

// avalancheNotes are the sentences shown instead of a danger rating, by the bundle's missing reason.
var avalancheNotes = map[string]string{
	summary.MissingNoZone:       "No avalanche forecast zone covers this area.",
	summary.MissingNoForecast:   "No avalanche forecast is published now.",
	summary.MissingOffSeason:    "The avalanche center is off-season.",
	summary.MissingSourceFailed: "Medi could not read the avalanche forecast this morning.",
}

// forecastFrom maps a bundle to what the email shows. Danger and key messages come only from a
// current forecast (summary.CurrentDanger); an expired or missing one gets one sentence and no
// danger colour, as design.md asks.
func forecastFrom(b *summary.Bundle, now time.Time) digest.Forecast {
	av := b.Avalanche
	out := digest.Avalanche{
		Center:   av.Center,
		Zone:     av.Zone,
		URL:      av.URL,
		TimeZone: b.TimeZone,
	}
	if out.Center == "" {
		out.Center = av.CenterID
	}
	day, current := summary.CurrentDanger(b, now)
	switch {
	case av.Missing != "":
		out.Note = avalancheNotes[av.Missing]
		if out.Note == "" {
			out.Note = "No avalanche forecast for this area."
		}
	case av.Expired || (av.ExpiresAt != nil && !now.Before(*av.ExpiresAt)):
		out.Note = "The avalanche forecast has expired and the center has not published a new one yet."
	case av.LinkOnly:
		out.Note = "The center publishes this forecast on its own page."
	case !current:
		out.Note = "No avalanche danger rating for today."
	default:
		out.Bands = []digest.Band{
			{Name: "Above treeline", Level: levelOf(day.Upper)},
			{Name: "Near treeline", Level: levelOf(day.Middle)},
			{Name: "Below treeline", Level: levelOf(day.Lower)},
		}
		out.KeyMessages = keyMessages(av)
		if av.ExpiresAt != nil {
			out.ExpiresAt = *av.ExpiresAt
		}
	}
	fc := digest.Forecast{Avalanche: out}
	if b.Weather.Missing != "" {
		fc.WeatherNote = "Medi could not read the weather forecast this morning."
		return fc
	}
	// Every day stays, in order, so the first is always today; a day with no data shows as such.
	for _, d := range b.Weather.Days {
		fc.Weather = append(fc.Weather, weatherDay(d))
	}
	return fc
}

// levelOf is a band's danger level, or 0 (shown as "No rating") when the band is not rated.
func levelOf(b summary.Band) int {
	if b.State != "rated" {
		return 0
	}
	return b.Level
}

// keyMessages is the center's bottom line (Avalanche Canada's highlights), or its message when it
// has no bottom line. The bundle has already sanitized it and reduced it to plain text.
func keyMessages(av summary.AvalancheSection) string {
	for _, t := range []*summary.Text{av.BottomLine, av.Message} {
		if t != nil && t.Text != "" {
			return t.Text
		}
	}
	return ""
}

// weatherDay is the lowest and highest snow total and gust across the models, and the wind
// direction most models give (the first in model order on a tie).
func weatherDay(d summary.WeatherDay) digest.WeatherDay {
	out := digest.WeatherDay{Date: d.Date}
	votes := map[string]int{}
	best := 0
	for _, m := range d.Models {
		out.SnowLowIn, out.SnowHighIn = widen(out.SnowLowIn, out.SnowHighIn, m.SnowIn)
		out.GustLowMph, out.GustHighMph = widen(out.GustLowMph, out.GustHighMph, m.MaxGustMph)
		if m.WindDirection != nil && *m.WindDirection != "" {
			votes[*m.WindDirection]++
			if n := votes[*m.WindDirection]; n > best {
				best, out.WindFrom = n, *m.WindDirection
			}
		}
	}
	return out
}

func widen(low, high, v *float64) (*float64, *float64) {
	if v == nil {
		return low, high
	}
	if low == nil || *v < *low {
		low = v
	}
	if high == nil || *v > *high {
		high = v
	}
	return low, high
}
