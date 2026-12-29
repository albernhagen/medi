package main

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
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

// digestOpenMeteoCap is the most weighted Open-Meteo calls all digest runs may spend in a UTC day,
// about 15 a point when no saved answer is fresh (ADR-0115). The total is kept in Firestore (internal/digest/firestoreopenmeteo, MEDI-204), so
// the morning's runs share it; with the API's 8,000 a day it stays under the free tier's 10,000.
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

	mu     sync.Mutex
	memo   map[[2]float64]read
	points map[[2]float64]located
}

// located is what looking up one point gave.
type located struct {
	point *types.ForecastPoint
	err   error
}

// Ready looks up the area's point and reads no forecast. For uses the same answer.
func (f *forecasts) Ready(ctx context.Context, a digest.Area) error {
	_, err := f.point(ctx, a)
	return err
}

// point looks up each point once a run, also when it failed, and at most maxPoints of them.
func (f *forecasts) point(ctx context.Context, a digest.Area) (*types.ForecastPoint, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	f.mu.Lock()
	l, ok := f.points[key]
	full := len(f.points) >= maxPoints
	f.mu.Unlock()
	switch {
	case ok:
		return l.point, l.err
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case full:
		return nil, errTooManyPoints
	}
	l.point, l.err = f.locate(a.Latitude, a.Longitude)
	if l.err != nil {
		l.err = fmt.Errorf("look up the point: %w", l.err)
	}
	f.mu.Lock()
	if f.points == nil {
		f.points = map[[2]float64]located{}
	}
	f.points[key] = l
	f.mu.Unlock()
	return l.point, l.err
}

func (f *forecasts) For(ctx context.Context, a digest.Area) (digest.Forecast, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	f.mu.Lock()
	r, ok := f.memo[key]
	f.mu.Unlock()
	switch {
	case ok:
		return r.forecast, r.err
	case ctx.Err() != nil:
		return digest.Forecast{}, ctx.Err()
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
	point, err := f.point(ctx, a)
	if err != nil {
		return digest.Forecast{}, err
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
		if av.PublishedAt != nil {
			out.PublishedAt = *av.PublishedAt
		}
		out.Full = fullForecast(av, b.TimeZone)
	}
	fc := digest.Forecast{Avalanche: out}
	fc.WeatherSource, fc.WeatherURL = weatherSource(b)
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

// caicURL is CAIC's site. The email links CAIC's Regional Discussion there. Only the owner's email
// quotes it (regional.go, MEDI-177): CAIC's terms prohibit automated reading (ADR-0068).
const caicURL = "https://avalanche.state.co.us/"

// fullForecast is every text field of a current forecast, in the center's order (MEDI-176). The
// bundle has already sanitized each text, reduced it to plain text and cut it at its limit.
func fullForecast(av summary.AvalancheSection, zone string) *digest.FullForecast {
	full := &digest.FullForecast{Cut: av.ProblemsCut}
	add := func(heading string, t *summary.Text) {
		if t == nil || t.Text == "" {
			return
		}
		full.Sections = append(full.Sections, digest.TextSection{Heading: heading, Body: t.Text})
		full.Cut = full.Cut || t.Truncated
	}
	for _, d := range av.DangerRatings {
		full.Days = append(full.Days, digest.DangerDay{Label: dayLabel(d, zone), Bands: []digest.Band{
			{Name: "Above treeline", Level: levelOf(d.Upper)},
			{Name: "Near treeline", Level: levelOf(d.Middle)},
			{Name: "Below treeline", Level: levelOf(d.Lower)},
		}})
	}
	add("Bottom line", av.BottomLine)
	add("Confidence", av.Confidence)
	for i, p := range av.Problems {
		full.Sections = append(full.Sections, problemSection(i+1, p))
		full.Cut = full.Cut || p.LocationsCut || (p.Discussion != nil && p.Discussion.Truncated)
	}
	add("Forecast discussion", av.HazardDiscussion)
	for _, t := range av.Summaries {
		heading := "Summary"
		if t.Title != nil && t.Title.Text != "" {
			heading = t.Title.Text
		}
		add(heading, t.Body)
	}
	for _, n := range av.Notices {
		heading := "Note"
		if n.Kind == "warning" {
			heading = "Warning"
		}
		add(heading, n.Text)
	}
	var advice []string
	for _, t := range av.TravelAdvice {
		if t != nil && t.Text != "" {
			advice = append(advice, t.Text)
			full.Cut = full.Cut || t.Truncated
		}
	}
	add("Travel advice", &summary.Text{Text: strings.Join(advice, "\n")})
	add("Message", av.Message)
	if av.CenterID == "CAIC" {
		full.RegionalDiscussionURL = caicURL
	}
	return full
}

// dayLabel names a rated day, such as "Sun Dec 27", from its date, the center's name for it, or
// whether it is today or tomorrow.
func dayLabel(d summary.DangerDay, zone string) string {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	if t, err := time.ParseInLocation(time.DateOnly, d.Date, loc); err == nil {
		return t.Format("Mon Jan 2")
	}
	switch {
	case d.DayName != "":
		return d.DayName
	case d.ValidDay == "current":
		return "Today"
	case d.ValidDay == "tomorrow":
		return "Tomorrow"
	}
	return "Later"
}

// problemSection is one avalanche problem: its likelihood, size and locations, then its discussion.
func problemSection(n int, p summary.Problem) digest.TextSection {
	s := digest.TextSection{Heading: fmt.Sprintf("Problem %d", n)}
	if p.Name != "" {
		s.Heading += ": " + p.Name
	}
	var lines []string
	if p.Likelihood != "" {
		lines = append(lines, "Likelihood: "+p.Likelihood+".")
	}
	if size := sizeOf(p.SizeMin, p.SizeMax); size != "" {
		lines = append(lines, "Size: "+size+".")
	}
	if where := whereOf(p.Locations); where != "" {
		lines = append(lines, "Where: "+where+".")
	}
	if p.Discussion != nil && p.Discussion.Text != "" {
		lines = append(lines, p.Discussion.Text)
	}
	s.Body = strings.Join(lines, "\n")
	return s
}

// whereOf groups "northeast upper" style locations by band, top band first, such as "N, NE above
// treeline; NE near treeline". A location in any other form is kept as the center wrote it.
func whereOf(locations []string) string {
	aspects := []struct{ word, short string }{{"north", "N"}, {"northeast", "NE"}, {"east", "E"}, {"southeast", "SE"},
		{"south", "S"}, {"southwest", "SW"}, {"west", "W"}, {"northwest", "NW"}}
	bands := []struct{ word, name string }{{"upper", "above treeline"}, {"middle", "near treeline"}, {"lower", "below treeline"}}
	left := make(map[string]bool, len(locations))
	for _, l := range locations {
		left[l] = true
	}
	var parts []string
	for _, b := range bands {
		var in []string
		for _, a := range aspects {
			if key := a.word + " " + b.word; left[key] {
				in = append(in, a.short)
				delete(left, key)
			}
		}
		if len(in) > 0 {
			parts = append(parts, strings.Join(in, ", ")+" "+b.name)
		}
	}
	for _, l := range locations {
		if left[l] {
			parts = append(parts, l)
			delete(left, l)
		}
	}
	return strings.Join(parts, "; ")
}

// sizeOf is the problem's size range, such as "1 to 2.5", or "" when the center gave none.
func sizeOf(low, high *float64) string {
	num := func(v *float64) string { return strconv.FormatFloat(*v, 'f', -1, 64) }
	switch {
	case low != nil && high != nil && *low != *high:
		return num(low) + " to " + num(high)
	case low != nil:
		return num(low)
	case high != nil:
		return num(high)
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

// townForecast is nil when the forecast is missing or none of its periods has any text.
func townForecast(b *summary.Bundle) *digest.TownForecast {
	t := b.TownForecast
	if t.Missing != "" {
		return nil
	}
	tf := &digest.TownForecast{Town: t.Town, DistanceKm: t.DistanceKm, TimeZone: b.TimeZone}
	if t.IssuedAt != nil {
		tf.IssuedAt = *t.IssuedAt
	}
	for _, p := range t.Periods {
		if p.Text != nil && strings.TrimSpace(p.Text.Text) != "" {
			tf.Periods = append(tf.Periods, digest.TownPeriod{Name: p.Name, Text: p.Text.Text})
			tf.Cut = tf.Cut || p.Text.Truncated
		}
	}
	if len(tf.Periods) == 0 {
		return nil
	}
	return tf
}

// weatherSource is the weather source's own page for the point: Environment Canada for a Canadian
// area, the NWS forecast for a US one.
func weatherSource(b *summary.Bundle) (name, url string) {
	lat, lon := b.Point.Latitude, b.Point.Longitude
	if b.Region == summary.RegionCanada {
		return "Environment Canada forecast", fmt.Sprintf("https://weather.gc.ca/en/location/index.html?coords=%.4f,%.4f", lat, lon)
	}
	return "NWS forecast", fmt.Sprintf("https://forecast.weather.gov/MapClick.php?lat=%.4f&lon=%.4f", lat, lon)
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
	case d.Missing != "" || d.Text == nil || strings.TrimSpace(d.Text.Text) == "":
		fc.DiscussionNote = "No forecast discussion could be read for this area."
	default:
		fc.Discussion = &digest.Discussion{OfficeID: d.OfficeID, TimeZone: b.TimeZone, Text: d.Text.Text, Cut: d.Text.Truncated}
		if d.IssuedAt != nil {
			fc.Discussion.IssuedAt = *d.IssuedAt
		}
	}
}

func addCanada(fc *digest.Forecast, b *summary.Bundle) {
	fc.Town = townForecast(b)
	if fc.Town == nil {
		fc.TownNote = "No Environment Canada town forecast could be read for this area."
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
			al.Text, al.Cut = a.Text.Text, a.Text.Truncated
		}
		if a.ExpiresAt != nil {
			al.ExpiresAt = *a.ExpiresAt
		}
		fc.Alerts = append(fc.Alerts, al)
	}
}
