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

// maxPoints caps the distinct points one run reads forecasts for: about 6 areas for each of 10
// friends. Areas past it go out with one sentence instead of a forecast.
const maxPoints = 60

// digestOpenMeteoCap is the most weighted Open-Meteo calls one run may spend, about 25 a point. The
// count is in memory and this process is not the API's, so the digest gets a small cap of its own:
// with the API's 8,000 a day it stays under the free tier's 10,000.
const digestOpenMeteoCap = 1500

var errTooManyPoints = fmt.Errorf("more than %d distinct points in one run", maxPoints)

// read is what one point gave: a forecast, or the error that stopped it.
type read struct {
	forecast digest.Forecast
	err      error
}

// forecasts adapts the summary bundle builder (the weather and avalanche services) and the stored
// summaries to digest.Conditions (MEDI-174). It never asks Claude for a summary: it reads only
// what the API stored. One run reads each point once, however many people saved it and also when it
// failed, so a slow source is not asked again for each person.
type forecasts struct {
	locate func(lat, lon float64) (*types.ForecastPoint, error)
	build  func(types.ForecastPoint) (*summary.Bundle, error)
	// store is nil when there are no stored summaries to read.
	store  summary.Store
	now    func() time.Time
	logger *slog.Logger

	mu   sync.Mutex
	memo map[[2]float64]read
}

func (f *forecasts) For(ctx context.Context, a digest.Area) (digest.Forecast, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	f.mu.Lock()
	r, ok := f.memo[key]
	full := len(f.memo) >= maxPoints
	f.mu.Unlock()
	switch {
	case ok:
		return r.forecast, r.err
	case ctx.Err() != nil:
		return digest.Forecast{}, ctx.Err()
	case full:
		return digest.Forecast{}, errTooManyPoints
	}
	r.forecast, r.err = f.read(ctx, a)
	f.mu.Lock()
	if f.memo == nil {
		f.memo = map[[2]float64]read{}
	}
	f.memo[key] = r
	f.mu.Unlock()
	return r.forecast, r.err
}

// read asks the sources for one point and adds the stored summary.
func (f *forecasts) read(ctx context.Context, a digest.Area) (digest.Forecast, error) {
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
	addForecastText(&fc, b)
	if b.Weather.Missing != "" {
		fc.WeatherNote = "Medi could not read the weather forecast this morning."
		return fc
	}
	// A day with no data stays and shows as such; a day before today at the area is left out.
	today := localDate(now, b.TimeZone)
	for _, d := range b.Weather.Days {
		if d.Date < today {
			continue
		}
		day := weatherDay(d)
		day.Today = d.Date == today
		fc.Weather = append(fc.Weather, day)
	}
	return fc
}

// localDate is the calendar date at the area, as YYYY-MM-DD.
func localDate(now time.Time, zone string) string {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return now.In(loc).Format(time.DateOnly)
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

// addForecastText adds the forecasters' own words. A US area gets its NWS office's discussion; a
// Canadian area gets Environment Canada's town forecast and active alerts instead. The bundle has
// already sanitized every text.
func addForecastText(fc *digest.Forecast, b *summary.Bundle) {
	if b.Region == summary.RegionCanada {
		addCanada(fc, b)
		return
	}
	d := b.Discussion
	switch {
	case d.Missing != "" || d.Text == nil || d.Text.Text == "":
		fc.DiscussionNote = "No forecast discussion could be read for this area."
	default:
		fc.Discussion = &digest.Discussion{OfficeID: d.OfficeID, TimeZone: b.TimeZone, Text: d.Text.Text}
		if d.IssuedAt != nil {
			fc.Discussion.IssuedAt = *d.IssuedAt
		}
	}
}

func addCanada(fc *digest.Forecast, b *summary.Bundle) {
	t := b.TownForecast
	if t.Missing != "" || len(t.Periods) == 0 {
		fc.TownNote = "No Environment Canada town forecast could be read for this area."
	} else {
		tf := &digest.TownForecast{Town: t.Town, DistanceKm: t.DistanceKm, TimeZone: b.TimeZone}
		if t.IssuedAt != nil {
			tf.IssuedAt = *t.IssuedAt
		}
		for _, p := range t.Periods {
			if p.Text != nil {
				tf.Periods = append(tf.Periods, digest.TownPeriod{Name: p.Name, Text: p.Text.Text})
			}
		}
		fc.Town = tf
	}
	if b.Alerts.Missing != "" {
		fc.AlertsNote = "Medi could not read Environment Canada's alerts this morning. Check weather.gc.ca before you go."
		return
	}
	for _, a := range b.Alerts.Alerts {
		al := digest.Alert{Type: a.Type, TimeZone: b.TimeZone}
		if a.Name != nil {
			al.Name = a.Name.Text
		}
		if a.Text != nil {
			al.Text = a.Text.Text
		}
		if a.ExpiresAt != nil {
			al.ExpiresAt = *a.ExpiresAt
		}
		fc.Alerts = append(fc.Alerts, al)
	}
}
