package alertcheck

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"medi/internal/alerts"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/htmltext"
)

// The two follow-ups to the morning email (MEDI-783, ADR-0972): today's avalanche forecast, when it came out
// after the email had gone without it, and Chris Tomer's new video.

const (
	// videoNews is how long a video is news. An older one is never told, such as to someone just invited.
	videoNews = 24 * time.Hour
	// videoSettles is how long the check waits after the last text it found for a person while another of their
	// areas has none: the job that writes them, one county at a time, may still be running. Each person gets one
	// message a video, so one sent too early would miss those areas.
	videoSettles = 15 * time.Minute
	// maxBottomLine and maxPhoneBottomLine cut the center's bottom line, in characters.
	maxBottomLine      = 2000
	maxPhoneBottomLine = 300
	// maxVideoLine cuts his lines. They are stored under 250 characters.
	maxVideoLine = 400
)

// Emailed reads what a day's daily email carried, by area ID: nothing while that email has not been sent.
type Emailed interface {
	Areas(ctx context.Context, email, day string) (map[string]digest.SentArea, error)
}

// Video is one video of Chris Tomer's.
type Video struct {
	ID          string
	URL         string
	PublishedAt time.Time
}

// VideoText is what is stored of a video for one area, in the words the area's page shows.
type VideoText struct {
	// Takeaway and Changed may be empty, also both, when only his other lines are stored.
	Takeaway, Changed string
	MadeAt            time.Time
}

// Videos reads what is stored of Chris Tomer's videos. It must never ask Claude.
type Videos interface {
	// Newest is the newest video with a transcript; found is false when there is none.
	Newest(ctx context.Context) (v Video, found bool, err error)
	// Text is what that video says for the area's county or its mountain region, never another video's text.
	// found is false when nothing is stored.
	Text(ctx context.Context, v Video, a Area) (text VideoText, found bool, err error)
}

// afterEmail is the follow-up for an avalanche forecast that came out after the area's daily email went out
// without it. sent is what the email carried of the area.
func afterEmail(day string, f *avalanche.AvalancheForecast, sent digest.SentArea, now time.Time, zone *time.Location) (Event, bool) {
	if sent.Forecast || !isDaysForecast(day, f, now) {
		return Event{}, false
	}
	e := Event{Type: alerts.ForecastAfterEmail, ID: day, Text: "Today's avalanche forecast is out. "}
	if f.LinkOnly {
		e.Text += "The center publishes it on its own page."
		return e, true
	}
	e.Text += dangerByElevation(avalanche.Glance(current(f, now, zone), nil).Today, avalanche.DangerLevel(sent.Danger))
	// As the daily email has it: the bottom line, or the center's message when it has none.
	for _, text := range []string{f.BottomLine, f.Message} {
		if line := oneLine(htmltext.ToPlain(text)); line != "" {
			e.Detail = cut(line, maxBottomLine)
			break
		}
	}
	return e, true
}

// isDaysForecast reports whether f is the forecast for day, by the rule the daily email waits for one, and still in
// force.
func isDaysForecast(day string, f *avalanche.AvalancheForecast, now time.Time) bool {
	return f != nil && f.Kind == avalanche.KindForecast && !f.Expired && now.Before(f.ExpiresTime) &&
		digest.ValidFor(day, digest.AvalancheForecast{Published: f.PublishedTime, Expires: f.ExpiresTime})
}

// dangerByElevation is today's danger, highest first and then each band, and how it moved from what the email gave.
func dangerByElevation(today *avalanche.BandDangers, before avalanche.DangerLevel) string {
	highest := today.Highest()
	if !highest.Rated() {
		return "It has no danger rating for today."
	}
	text := "Danger today " + dangerWords(highest)
	switch {
	case !before.Rated() || before == highest:
	case before < highest:
		text += ", up from " + dangerWords(before) + " in your morning email"
	default:
		text += ", down from " + dangerWords(before) + " in your morning email"
	}
	band := func(l avalanche.DangerLevel) string {
		if !l.Rated() {
			return "no rating"
		}
		return dangerWords(l)
	}
	return text + ". Above treeline " + band(today.Upper) + ", near treeline " + band(today.Middle) + ", below treeline " + band(today.Lower) + "."
}

// lateForecast is afterEmail over what the day's email to the person carried, which is read only once the
// day's forecast is out.
func (r *run) lateForecast(ctx context.Context, email string, a Area, f *avalanche.AvalancheForecast, now time.Time, zone *time.Location, who slog.Attr) (Event, bool) {
	day := digest.Day(now)
	if !isDaysForecast(day, f, now) {
		return Event{}, false
	}
	if r.sentTo != email {
		sent, err := r.Emailed.Areas(ctx, email, day)
		if err != nil {
			r.fail("could not read what the daily email carried; no forecast follow-up", who, "error", err)
		}
		r.sentTo, r.sentAreas = email, sent
	}
	sent, ok := r.sentAreas[a.ID]
	if !ok {
		return Event{}, false // no email yet, or the area was not in it
	}
	return afterEmail(day, f, sent, now, zone)
}

// newestVideo asks once a check.
func (r *run) newestVideo(ctx context.Context) (Video, bool) {
	if !r.videoAsked {
		r.videoAsked = true
		var err error
		if r.video, r.videoFound, err = r.Videos.Newest(ctx); err != nil {
			r.videoFound = false
			r.fail("could not read the newest video; no video follow-up", "error", err)
		}
	}
	return r.video, r.videoFound
}

// videoMessage is what one message says about a new video.
type videoMessage struct {
	Published string
	URL       string
	Texts     []videoTexts
	// key is the claim: one for each person, route and video.
	key Key
}

// videoTexts is one summary with the areas it is for.
type videoTexts struct {
	Areas             []videoArea
	Takeaway, Changed string
}

type videoArea struct{ Name, URL string }

// Names is the areas' names, such as "Red Mountain Pass, Ouray".
func (t videoTexts) Names() string {
	names := make([]string, len(t.Areas))
	for i, a := range t.Areas {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

// newVideo is what to tell about the newest video for the areas in list, or nil: when it is no longer news, was
// told before, has nothing stored for them, or has to wait. It waits while one of the areas is in quiet hours,
// and while more texts may be on their way (videoSettles). It claims nothing. key names the person and the route.
func (r *run) newVideo(ctx context.Context, key Key, list []Area, who slog.Attr) *videoMessage {
	if len(list) == 0 || ctx.Err() != nil {
		return nil
	}
	now := r.Now()
	v, found := r.newestVideo(ctx)
	if !found || now.Sub(v.PublishedAt) >= videoNews {
		return nil
	}
	var home *time.Location
	for _, a := range list {
		zone, err := r.zone(a)
		if err != nil {
			r.fail("could not tell an area's time zone; no video follow-up", who, "error", err)
			return nil
		}
		if Quiet(now, zone) {
			return nil
		}
		if home == nil {
			home = zone
		}
	}
	key.Alert, key.Event = alerts.NewVideo, v.ID
	// Before the texts, which need each area's county looked up.
	if _, told, err := r.Sent.Sent(ctx, key); err != nil || told {
		if err != nil {
			r.fail("could not read an alert's record; not sending it", who, "alert", key.Alert, "route", key.Route, "error", err)
		}
		return nil
	}
	m := &videoMessage{URL: v.URL, Published: v.PublishedAt.In(home).Format("Mon Jan 2, 3:04 PM MST"), key: key}
	missing, newest := false, time.Time{}
	for _, a := range list {
		text, ok := r.videoText(ctx, v, a, who)
		if !ok {
			missing = true
			continue
		}
		if text.MadeAt.After(newest) {
			newest = text.MadeAt
		}
		m.add(videoArea{Name: clean(a.Name), URL: videoURL(r.Portal, a)}, cut(oneLine(text.Takeaway), maxVideoLine), cut(oneLine(text.Changed), maxVideoLine))
	}
	if len(m.Texts) == 0 || missing && now.Sub(newest) < videoSettles {
		return nil
	}
	return m
}

// add puts the area with the areas that have the same text. An area that lacks a line the others have, because it
// names another county (ADR-0952), shows apart from them. A place saved twice under one name shows once.
func (m *videoMessage) add(a videoArea, takeaway, changed string) {
	i := slices.IndexFunc(m.Texts, func(t videoTexts) bool { return t.Takeaway == takeaway && t.Changed == changed })
	if i < 0 {
		i, m.Texts = len(m.Texts), append(m.Texts, videoTexts{Takeaway: takeaway, Changed: changed})
	}
	if !slices.Contains(m.Texts[i].Areas, a) {
		m.Texts[i].Areas = append(m.Texts[i].Areas, a)
	}
}

// videoText reads each point's text once a check, also when that failed.
func (r *run) videoText(ctx context.Context, v Video, a Area, who slog.Attr) (VideoText, bool) {
	at := [2]float64{a.Latitude, a.Longitude}
	got, ok := r.videoTexts[at]
	if !ok {
		var err error
		if got.text, got.found, err = r.Videos.Text(ctx, v, a); err != nil {
			got.found = false
			r.fail("could not read what the new video says for an area", who, "error", err)
		}
		r.videoTexts[at] = got
	}
	return got.text, got.found
}

// storedText is what Videos.Text gave.
type storedText struct {
	text  VideoText
	found bool
}

// claimVideo makes the message's claim. False means another check has it, or the claim could not be made.
func (r *run) claimVideo(ctx context.Context, m *videoMessage, who slog.Attr) bool {
	ok, err := r.Sent.Claim(ctx, m.key, 0)
	if err != nil {
		r.fail("could not claim an alert; not sending it", who, "alert", m.key.Alert, "route", m.key.Route, "error", err)
	}
	return ok && err == nil
}

// videoURL is the area's page at what Chris Tomer says.
func videoURL(portal string, a Area) string {
	url := digest.AreaURL(portal, a.Latitude, a.Longitude)
	if url == "" {
		return ""
	}
	return url + "&view=tomer"
}

// oneLine is a source's text on one line, without control characters.
func oneLine(s string) string { return strings.Join(strings.Fields(htmltext.Clean(s)), " ") }

// cut shortens text to limit characters, at the end of a word where there is one.
func cut(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	short := string(runes[:limit-1])
	if at := strings.LastIndex(short, " "); at > 0 {
		short = short[:at]
	}
	return short + "…"
}
