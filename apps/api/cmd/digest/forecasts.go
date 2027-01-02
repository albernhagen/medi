package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
	"medi/internal/weather"
)

// maxPoints caps the distinct points one run reads forecasts for: about 6 areas for each of 10
// friends. Areas past it go out with one sentence instead of a forecast.
const maxPoints = 60

var errTooManyPoints = fmt.Errorf("more than %d distinct points in one run", maxPoints)

// read is what one point gave: a forecast at the point's own elevation, or the error that stopped it. The
// rest is what atElevation needs to work the weather out for an area with another default elevation.
type read struct {
	forecast digest.Forecast
	err      error
	// atHeight is nil when the point has no weather or heights are off.
	atHeight atHeight
	bundle   *summary.Bundle
	danger   avalanche.DangerGlance
	now      time.Time
}

// forecasts adapts the summary bundle builder (the weather and avalanche services) and the shared
// summaries (summaries.go) to digest.Conditions (MEDI-174). One run reads each point once, however many
// people saved it and also when it failed, so a slow source is not asked again for each person.
type forecasts struct {
	locate func(lat, lon float64) (*types.ForecastPoint, error)
	build  func(types.ForecastPoint) (*summary.Bundle, error)
	// glance is the area glance's snow, wind and notes for the overview table (MEDI-305). It reads the
	// forecast build just fetched, from the same cache, so it costs no call; nil leaves the table's
	// snow as dashes.
	glance func(types.ForecastPoint) (*weather.Today, error)
	// heights takes the forecast build just fetched for a point and gives its weather at other elevations,
	// with no Open-Meteo call (MEDI-652); nil leaves every area at its point's own elevation.
	heights func(types.ForecastPoint) atHeight
	// avalanche is the point's avalanche forecast, for the overview table's danger (MEDI-638); nil leaves
	// it as dashes.
	avalanche func(lat, lon float64) (*avalanche.AvalancheForecast, error)
	// recent counts the avalanches stored near a point over the last 7 days (MEDI-694), with no call to their
	// sources; nil leaves the email's line out.
	recent func(ctx context.Context, lat, lon float64) (*avalanchelog.Recent, error)
	// store is nil when there are no stored summaries to read.
	store summary.Store
	// ask makes a summary when no stored one is usable (MEDI-782), within summaryTime. Nil without a Claude
	// key: the email then shows only what is stored.
	ask         askSummary
	summaryTime *timeBudget
	// video reads the newest stored summary of a Chris Tomer video for a place (MEDI-408). It never asks
	// Claude. Nil leaves the email's video section out.
	video func(ctx context.Context, p videosummary.Place) (videosummary.Shown, error)
	// budget is the digest's Open-Meteo budget; the water history backfill spends from a share of it.
	budget *openmeteo.DailyBudget
	now    func() time.Time
	logger *slog.Logger

	mu     sync.Mutex
	memo   map[[2]float64]read
	points map[[2]float64]located
	// summaries is what each share key gave.
	summaries map[string]datedSummary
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

// For is the area's forecast, with its weather at the area's default elevation. Areas at one point share
// one read, whatever their defaults.
func (f *forecasts) For(ctx context.Context, a digest.Area) (digest.Forecast, error) {
	r, err := f.pointRead(ctx, a)
	if err != nil || a.DefaultElevationFeet == nil {
		return r.forecast, err
	}
	return f.atElevation(r, *a.DefaultElevationFeet), nil
}

// atElevation is the point's forecast with the table's snow and notes and the day lines worked out at feet.
// Everything else, such as danger, is the point's. When the weather can't be worked out at feet, all of it
// stays at the point's own elevation.
func (f *forecasts) atElevation(r read, feet float64) digest.Forecast {
	out := r.forecast
	if r.atHeight == nil {
		return out
	}
	forecast, today, err := r.atHeight(feet)
	if err != nil {
		if !errors.Is(err, weather.ErrElevationOutOfRange) {
			f.logger.Warn("digest: could not work the weather out at an area's default elevation; using the point's own", "error", err)
		}
		return out
	}
	out.Outlook = outlookFrom(today, r.danger)
	out.Weather = weatherDays(summary.MapWeather(forecast, r.bundle.Days).Days, r.now, r.bundle.TimeZone)
	return out
}

// pointRead reads the area's point once a run, also when it failed.
func (f *forecasts) pointRead(ctx context.Context, a digest.Area) (read, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	f.mu.Lock()
	r, ok := f.memo[key]
	f.mu.Unlock()
	switch {
	case ok:
		return r, r.err
	case ctx.Err() != nil:
		return read{}, ctx.Err()
	}
	r, err := f.read(ctx, a)
	r.err = err
	f.mu.Lock()
	if f.memo == nil {
		f.memo = map[[2]float64]read{}
	}
	f.memo[key] = r
	f.mu.Unlock()
	return r, r.err
}

// read asks the sources for one point.
func (f *forecasts) read(ctx context.Context, a digest.Area) (read, error) {
	point, err := f.point(ctx, a)
	if err != nil {
		return read{}, err
	}
	// Asked right before build, whose own first question is the same one: the service answers one of the two
	// from its cache, also when the source failed, so this adds no call.
	var av *avalanche.AvalancheForecast
	var avErr error
	if f.avalanche != nil {
		av, avErr = f.avalanche(point.Coordinates.Latitude, point.Coordinates.Longitude)
	}
	// build takes no context, so the past days it reads for a new summary learn here when the run ends.
	f.summaryTime.endsWith(ctx)
	bundle, err := f.build(*point)
	if err != nil {
		return read{}, fmt.Errorf("gather the sources: %w", err)
	}
	out := read{bundle: bundle, now: f.now()}
	if f.heights != nil && bundle.Weather.Missing == "" {
		// The builder reads the forecast at its rounded point, so that is where the saved one is.
		rounded := *point
		rounded.Coordinates = types.Coords{Latitude: bundle.Point.Latitude, Longitude: bundle.Point.Longitude}
		out.atHeight = f.heights(rounded)
	}
	now := out.now
	fc := forecastFrom(bundle, now)
	danger := avalanche.Glance(av.OnDay(now, bundle.TimeZone), avErr)
	fc.DangerToday, fc.DangerTomorrow = int(danger.Today.Highest()), int(danger.Tomorrow.Highest())
	if f.glance != nil {
		today, err := f.glance(*point)
		if err != nil {
			// The table's snow is optional: the row shows dashes.
			f.logger.Warn("digest: could not read the area glance; the overview shows dashes", "error", err)
		} else {
			fc.Outlook = outlookFrom(today, danger)
		}
	}
	fc.Video = f.videoFor(ctx, point, bundle.TimeZone, out.now)
	// After build, which collects Avalanche Canada's reports for a Canadian point.
	fc.Reported = f.reportedNear(ctx, a)
	out.forecast, out.danger = fc, danger
	return out, nil
}

// reportedNear is what was reported near the area in the last 7 days, or nil when none was or nobody can say. The
// line is optional: a failure is logged and the email goes without it.
func (f *forecasts) reportedNear(ctx context.Context, a digest.Area) *digest.Reported {
	if f.recent == nil {
		return nil
	}
	recent, err := f.recent(ctx, a.Latitude, a.Longitude)
	if err != nil {
		f.logger.Warn("digest: could not read the avalanches reported near an area; sending without them", "error", err)
		return nil
	}
	if recent == nil || recent.Avalanches == 0 {
		return nil
	}
	out := &digest.Reported{Avalanches: recent.Avalanches, LargestSize: recent.LargestSize}
	for _, source := range recent.Sources {
		out.Sources = append(out.Sources, digest.ReportSource{Name: source.Name, URL: source.URL})
	}
	return out
}

// videoFor is the newest stored video summary for the point's county or region, or nil when there is none or its
// video is over videosummary.MaxAge old. The section is optional: a failure is logged and the email goes
// without it.
func (f *forecasts) videoFor(ctx context.Context, point *types.ForecastPoint, zone string, now time.Time) *digest.Video {
	place, ok := videosummary.PlaceOf(point.Location)
	if f.video == nil || !ok {
		return nil
	}
	shown, err := f.video(ctx, place)
	if err != nil {
		f.logger.Warn("digest: could not read the video summary; sending without it", "error", err)
		return nil
	}
	if !shown.Found() || !videosummary.Current(shown.Video, now) {
		return nil
	}
	out := &digest.Video{
		Takeaway: shown.Takeaway, Amounts: shown.Amounts, DependsOn: shown.DependsOn, Changed: shown.Changed,
		WindAndTemperature: shown.WindAndTemperature, RestOfState: shown.RestOfState, State: place.State,
		URL: videoforecast.WatchURL(shown.Video.ID), PublishedAt: shown.Video.PublishedAt, TimeZone: zone,
	}
	if newer, ok := shown.Newer(); ok {
		out.NewerURL, out.NewerPublishedAt = videoforecast.WatchURL(newer.ID), newer.PublishedAt
	}
	for _, s := range shown.Storms {
		out.Storms = append(out.Storms, digest.VideoStorm{When: s.When, What: s.What})
	}
	return out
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
	b = ratingsOnDay(b, now)
	av := b.Avalanche
	out := digest.Avalanche{
		Center:   av.Center,
		Zone:     av.Zone,
		URL:      av.URL,
		TimeZone: b.TimeZone,
		Notices:  noticesInEffect(av),
	}
	if out.Center == "" {
		out.Center = av.CenterID
	}
	expired := av.Expired || (av.ExpiresAt != nil && !now.Before(*av.ExpiresAt))
	if av.Missing == "" && !expired {
		// Also for a forecast with no rating to show: the email says how fresh any forecast in force is.
		if av.ExpiresAt != nil {
			out.ExpiresAt = *av.ExpiresAt
		}
		if av.PublishedAt != nil {
			out.PublishedAt = *av.PublishedAt
		}
	}
	day, current := summary.CurrentDanger(b, now)
	switch {
	case av.Missing != "":
		out.Note = avalancheNotes[av.Missing]
		if out.Note == "" {
			out.Note = "No avalanche forecast for this area."
		}
	case expired:
		var published time.Time
		if av.PublishedAt != nil {
			published = *av.PublishedAt
		}
		out.Note = avalanche.NoNewForecast(published, b.TimeZone)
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
		for _, p := range av.Problems {
			out.Problems = append(out.Problems, digest.Problem{Name: p.Name, Likelihood: p.Likelihood, SizeMin: p.SizeMin, SizeMax: p.SizeMax})
		}
		out.Full = fullForecast(av, b.TimeZone)
	}
	fc := digest.Forecast{Avalanche: out, Warning: hasWarning(av)}
	fc.WeatherSource, fc.WeatherURL = weatherSource(b)
	addForecastText(&fc, b)
	if b.Weather.Missing != "" {
		fc.WeatherNote = "Medi could not read the weather forecast this morning."
		return fc
	}
	fc.Weather = weatherDays(b.Weather.Days, now, b.TimeZone)
	return fc
}

// weatherDays are the email's day lines. A day with no data stays and shows as such; a day before today at
// the area is left out.
func weatherDays(days []summary.WeatherDay, now time.Time, zone string) []digest.WeatherDay {
	var out []digest.WeatherDay
	today := localDate(now, zone)
	for _, d := range days {
		if d.Date < today {
			continue
		}
		day := weatherDay(d)
		day.Today = d.Date == today
		out = append(out, day)
	}
	return out
}

// ratingsOnDay is the bundle with its undated danger ratings named for the day it is at now, as the
// overview table's are, so an area's block and quiet line never give another day's danger as today's. The
// bundle itself is not changed.
func ratingsOnDay(b *summary.Bundle, now time.Time) *summary.Bundle {
	if b.Avalanche.PublishedAt == nil || b.Avalanche.ExpiresAt == nil {
		return b
	}
	out := *b
	out.Avalanche.DangerRatings = nil
	for _, d := range b.Avalanche.DangerRatings {
		if d.Date == "" {
			day, ok := avalanche.UndatedDay(d.ValidDay, *b.Avalanche.PublishedAt, *b.Avalanche.ExpiresAt, now, b.TimeZone)
			if !ok {
				continue
			}
			d.ValidDay = day
		}
		out.Avalanche.DangerRatings = append(out.Avalanche.DangerRatings, d)
	}
	return &out
}

// hasWarning is true when the center has an avalanche warning in effect. A watch or a bulletin isn't one.
func hasWarning(av summary.AvalancheSection) bool {
	for _, n := range av.Notices {
		if n.Kind == "warning" {
			return true
		}
	}
	return false
}

// noticesInEffect names each kind of avalanche warning, watch and special bulletin in effect once, a
// warning first. It doesn't need the notice's text, which Medi can't always read.
func noticesInEffect(av summary.AvalancheSection) []string {
	var names []string
	for _, k := range []struct{ kind, name string }{
		{"warning", "Avalanche warning"}, {"watch", "Avalanche watch"}, {"special", "Special avalanche bulletin"},
	} {
		if slices.ContainsFunc(av.Notices, func(n summary.NoticeText) bool { return n.Kind == k.kind }) {
			names = append(names, k.name)
		}
	}
	return names
}

// outlookFrom is the glance's snow, wind, rain or thaw note and good-snow reason for the overview table, from
// the code GET /areas/{id}/glance uses; nil for no glance. Good snow also needs the danger of both days.
func outlookFrom(t *weather.Today, g avalanche.DangerGlance) *digest.Outlook {
	if t == nil {
		return nil
	}
	span := func(r *weather.SnowRange) *digest.SnowSpan {
		if r == nil {
			return nil
		}
		return &digest.SnowSpan{AverageIn: r.Average, LikelyLowIn: r.LikelyLow, LikelyHighIn: r.LikelyHigh, HighIn: r.High}
	}
	today, tomorrow := g.KnownDanger(t.Date, t.TimeZone)
	o := &digest.Outlook{Snow24h: span(t.Next24h), Snow3d: span(t.Next3d), Snow7d: span(t.Next7d),
		GoodSnow: t.GoodSnowReason(weather.AvalancheDanger{Today: int(today), Tomorrow: int(tomorrow), Warning: g.Warning})}
	if t.Next14d != nil {
		o.Snow14dIn = &t.Next14d.Average
	}
	// The first of the glance's days is today.
	if len(t.Days) > 0 {
		o.Wind = windOf(t.Days[0])
	}
	if o.GoodSnow != "" {
		o.GoodSnowIn, o.GoodSnowDay = t.GoodSnow.AverageInches, t.GoodSnow.LastDay.String()
	}
	if t.Thaw != nil {
		o.ThawNote = t.Thaw.Text()
	}
	return o
}

// windOf is the day's wind for the overview table: the models' averages, as the Areas page's Wind columns show.
func windOf(d weather.GlanceDay) digest.Wind {
	var w digest.Wind
	if d.WindMph != nil {
		w.AverageMph = &d.WindMph.Average
	}
	if d.Gust != nil {
		w.GustMph, w.GustAt = &d.Gust.Average, d.Gust.PeaksAt
		if d.Gust.WindFromDeg != nil {
			w.GustFrom = types.NewWindDirection(*d.Gust.WindFromDeg).Cardinal
		}
	}
	return w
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

// caicURL is CAIC's site. The email links CAIC's Regional Discussion there. Since MEDI-472 no email quotes
// it and the digest never reads it: CAIC's terms prohibit automated reading (ADR-0068, ADR-0191).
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
		switch n.Kind {
		case "warning":
			heading = "Warning"
		case "watch":
			heading = "Avalanche watch"
		case "special":
			heading = "Special avalanche bulletin"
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
	if size := summary.SizeText(p.SizeMin, p.SizeMax); size != "" {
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

// whereOf says where a problem is, such as "N to E, above treeline; S, below treeline". A location Medi
// can't read is kept as the center wrote it.
func whereOf(locations []string) string {
	places, rest := summary.PlacesOf(locations)
	if len(places) > 0 {
		rest = append([]string{summary.Where(places)}, rest...)
	}
	return strings.Join(rest, "; ")
}

// weatherDay is the lowest and highest snow total and gust across the models, the snow type word, and
// the wind direction most models give (the first in model order on a tie).
func weatherDay(d summary.WeatherDay) digest.WeatherDay {
	out := digest.WeatherDay{Date: d.Date, SnowType: d.SnowType}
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

// addForecastText adds the forecasters' own words. Every area gets its weather alerts. A US area gets its
// NWS office's discussion; a Canadian area gets Environment Canada's town forecast instead. The bundle has
// already sanitized every text.
func addForecastText(fc *digest.Forecast, b *summary.Bundle) {
	addAlerts(fc, b)
	if b.Region == summary.RegionCanada {
		addCanada(fc, b)
		return
	}
	d := b.Discussion
	switch {
	case d.Missing != "" || d.Text == nil || strings.TrimSpace(d.Text.Text) == "":
		fc.DiscussionNote = "No forecast discussion could be read for this area."
	default:
		fc.Discussion = &digest.Discussion{OfficeID: d.OfficeID, OfficeName: d.OfficeName, TimeZone: b.TimeZone, Text: d.Text.Text, Cut: d.Text.Truncated}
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
}

// addAlerts adds the area's weather alerts, or one sentence when Medi doesn't have them: that never reads
// as "no alerts". A point outside the US and Canada is in the US region too, and there no read failed.
func addAlerts(fc *digest.Forecast, b *summary.Bundle) {
	if b.Alerts.Missing != "" {
		switch {
		case b.Region == summary.RegionCanada:
			fc.AlertsNote = "Medi could not read Environment Canada's alerts this morning. Check weather.gc.ca before you go."
		case b.Alerts.Missing == summary.MissingNotCovered:
			fc.AlertsNote = "Medi did not check weather warnings for this area, because it looks to be outside the United States."
		default:
			fc.AlertsNote = "Medi could not read the National Weather Service's warnings this morning. Check weather.gov before you go."
		}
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
