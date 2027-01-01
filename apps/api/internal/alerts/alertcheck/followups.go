package alertcheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"medi/internal/alerts"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/htmltext"
	"medi/internal/push"
)

// The two follow-ups to the daily email (MEDI-783, ADR-0937): today's avalanche forecast, when the email went
// without it, and Chris Tomer's new video.

const (
	// videoWait is how long a video's message waits for the summaries of all the person's areas, from the first
	// summary stored for the video. The video job writes them one after the other, over some minutes.
	videoWait = 30 * time.Minute
	// maxBottomLineRunes cuts a center's bottom line.
	maxBottomLineRunes = 2000
)

// Emailed reads what a person's daily email of day (digest.Day) carried, by saved area ID. It is empty while the
// email is not out. *firestoresent.Log is it.
type Emailed interface {
	Areas(ctx context.Context, email, day string) (map[string]digest.SentArea, error)
}

// ErrNotAsked is Videos.Place's answer for a point it did not ask about in this check. A later check may.
var ErrNotAsked = errors.New("the county was not looked up in this check")

// Videos reads Chris Tomer's newest video and its stored summaries. It must never ask Claude.
type Videos interface {
	// Newest returns the newest video, or nil when none is recent enough to tell as new.
	Newest(ctx context.Context) (*Video, error)
	// Place names the county a point is in, as Video.Summaries does, or "" when the lookup names none. It keeps
	// each answer for the check. It returns an error wrapping ErrNotAsked when it has no answer and will not ask,
	// because a limit of the check is reached or ctx ends. Its errors never hold the point.
	Place(ctx context.Context, latitude, longitude float64) (string, error)
}

// Video is one video with the summaries stored for it.
type Video struct {
	ID          string
	PublishedAt time.Time
	// StartedAt is when its first summary was made.
	StartedAt time.Time
	// Summaries are by Place. A place with no entry has not been written for yet.
	Summaries map[string]VideoSummary
}

// VideoSummary is what the video says for one place, as stored.
type VideoSummary struct {
	Takeaway string
	Changed  string
	// Nothing is true when the video says nothing for the place.
	Nothing bool
}

// afterEmail is today's avalanche forecast (not a center's summary, which is no forecast) when it is out and the person's daily email went out without it.
func (r *run) afterEmail(ctx context.Context, email string, a Area, f *avalanche.AvalancheForecast, now time.Time, zone *time.Location, who slog.Attr) []Event {
	f, day := current(f, now, zone), digest.Day(now)
	if r.Emailed == nil || f.Expired || f.Kind != avalanche.KindForecast || !digest.PublishedFor(day, digest.AvalancheForecast{Published: f.PublishedTime, Expires: f.ExpiresTime}) {
		return nil
	}
	sent, ok := r.emailed[email]
	if !ok {
		var err error
		if sent, err = r.Emailed.Areas(ctx, email, day); err != nil {
			r.fail("could not read what the daily email carried; no alert about a later avalanche forecast", who, "error", err)
			sent = nil
		}
		r.emailed[email] = sent
	}
	if had, ok := sent[a.ID]; ok && !had.Today {
		return []Event{lateForecast(f, day, avalanche.DangerLevel(had.Danger), zone)}
	}
	return nil
}

// lateForecast tells a forecast that is for today: its danger by elevation, how the day's highest rating moved
// from the one in the email, and the center's bottom line.
func lateForecast(f *avalanche.AvalancheForecast, day string, emailed avalanche.DangerLevel, zone *time.Location) Event {
	text := "Today's avalanche forecast is out"
	if !f.PublishedTime.IsZero() {
		text += ", published " + clockTime(f.PublishedTime, zone)
	}
	text += "."
	today := avalanche.Glance(f, nil).Today
	switch high := today.Highest(); {
	case f.LinkOnly:
		text += " The center publishes it on its own page."
	case !high.Rated():
		text += " No danger rating for today."
	default:
		text += " " + bandWords(f.BandNames, *today) + "."
		if emailed.Rated() && high != emailed {
			direction := "Up"
			if high < emailed {
				direction = "Down"
			}
			text += " " + direction + " from " + dangerWords(emailed) + " in your email."
		}
	}
	e := Event{Type: alerts.ForecastAfterEmail, ID: day, Text: text}
	for _, html := range []string{f.BottomLine, f.Message} {
		if line := cut(oneLine(htmltext.ToPlain(html)), maxBottomLineRunes); line != "" {
			e.Quote = "Bottom line: " + line
			break
		}
	}
	return e
}

// bandWords is the danger by elevation, under the center's own band names when it has them.
func bandWords(names avalanche.BandNames, d avalanche.BandDangers) string {
	var out []string
	for _, band := range []struct {
		name, usual string
		level       avalanche.DangerLevel
	}{{names.Upper, "Above treeline", d.Upper}, {names.Middle, "Near treeline", d.Middle}, {names.Lower, "Below treeline", d.Lower}} {
		name, words := clean(band.name), "no rating"
		if name == "" {
			name = band.usual
		}
		if band.level.Rated() {
			words = dangerWords(band.level)
		}
		out = append(out, name+" "+words)
	}
	return strings.Join(out, ", ")
}

// clockTime is a time in the area's zone, such as "Wed Dec 30, 7:05 AM MST".
func clockTime(t time.Time, zone *time.Location) string {
	return t.In(zone).Format("Mon Jan 2, 3:04 PM MST")
}

// videoMessage is the one message about a video, with its claim.
type videoMessage struct {
	key  Key
	text videoText
}

// newVideo sends each account's notification about the newest video and returns what the person's email has to
// say of it, or nil. The email is for the person, so its areas are those of every account.
func (r *run) newVideo(ctx context.Context, email string, accounts []*account, who slog.Attr) *videoMessage {
	var mail []Area
	for _, acc := range accounts {
		var phone []Area
		for _, a := range acc.areas {
			if a.Choices[alerts.NewVideo].Phone {
				phone = append(phone, a)
			}
			if a.Choices[alerts.NewVideo].Email {
				mail = append(mail, a)
			}
		}
		if len(phone) == 0 || r.newest(ctx) == nil || !r.devices(ctx, acc, who) {
			continue
		}
		m := r.videoFor(ctx, Key{Person: email, UserID: acc.user.UID, Alert: alerts.NewVideo, Route: ByPhone}, phone, who)
		if m != nil && r.claimVideo(ctx, m, who) {
			link := r.Portal + "/areas"
			if len(m.text.Parts) == 1 {
				link = m.text.Parts[0].URL
			}
			r.notify(ctx, acc, push.Message{Title: videoTitle, Body: m.text.phoneText(), Navigate: link, TTL: alertTTL, Urgency: push.UrgencyNormal}, []Key{m.key}, who)
		}
	}
	if len(mail) == 0 {
		return nil
	}
	return r.videoFor(ctx, Key{Person: email, Alert: alerts.NewVideo, Route: ByEmail}, mail, who)
}

// newest reads the newest video once a check. When it can't be read, nobody is told about it in this check.
func (r *run) newest(ctx context.Context) *Video {
	if r.Videos == nil || r.videoRead {
		return r.video
	}
	r.videoRead = true
	v, err := r.Videos.Newest(ctx)
	if err != nil {
		r.fail("could not read the newest video or its summaries; no alert about it", "error", err)
		return nil
	}
	r.video = v
	return v
}

// videoFor is what the newest video says for the areas, or nil: none of them has a summary, it was told before,
// it is quiet hours at one of them, a county was not looked up in this check, or a summary is still being written.
// key has no Event yet.
//
// Areas it says nothing for cost a place lookup each, so that answer is recorded for these areas and these
// summaries. A later check then looks nothing up until one of them changes.
func (r *run) videoFor(ctx context.Context, key Key, areas []Area, who slog.Attr) *videoMessage {
	v := r.newest(ctx)
	if v == nil || ctx.Err() != nil {
		return nil
	}
	key.Event = v.ID
	nothing := key
	nothing.Event = v.ID + "/nothing/" + fingerprint(v, areas)
	if told, err := r.toldBy(ctx, key, []string{key.Event, nothing.Event}); err != nil || told {
		if err != nil {
			r.fail("could not read an alert's record; not sending it", who, "alert", key.Alert, "route", key.Route, "error", err)
		}
		return nil
	}
	now := r.Now()
	zones := make([]*time.Location, len(areas))
	for i, a := range areas {
		var err error
		if zones[i], err = r.zone(a); err != nil {
			r.fail("could not tell an area's time zone; no alert about the new video", who, "error", err)
			return nil
		}
		if Quiet(now, zones[i]) {
			return nil
		}
	}
	var text videoText
	parts := map[string]int{} // by place
	unwritten, failed := false, false
	for i, a := range areas {
		place, err := r.Videos.Place(r.lookups, a.Latitude, a.Longitude)
		if errors.Is(err, ErrNotAsked) {
			// A message now would leave this area out for good. Nothing is claimed, so a later check asks.
			r.Logger.Warn("alerts: the new video waits for a later check", who, "reason", err)
			return nil
		}
		if err != nil {
			r.fail("could not look up an area's county for the new video", who, "error", err)
			failed = true
			continue
		}
		s, written := v.Summaries[place]
		if place == "" || s.Nothing {
			continue
		}
		if !written {
			unwritten = true
			continue
		}
		at, ok := parts[place]
		if !ok {
			if len(parts) == 0 {
				text.Published = "Published " + clockTime(v.PublishedAt, zones[i]) + "."
			}
			at, parts[place] = len(text.Parts), len(text.Parts)
			text.Parts = append(text.Parts, videoPart{Takeaway: oneLine(s.Takeaway), Changed: oneLine(s.Changed), URL: digest.AreaURL(r.Portal, a.Latitude, a.Longitude)})
		}
		if name := clean(a.Name); !slices.Contains(text.Parts[at].Areas, name) {
			text.Parts[at].Areas = append(text.Parts[at].Areas, name)
		}
	}
	switch {
	case len(text.Parts) == 0 && !failed:
		if _, err := r.Sent.Claim(ctx, nothing, 0); err != nil {
			r.fail("could not record that the new video says nothing for a person", who, "error", err)
		}
		return nil
	case len(text.Parts) == 0, (unwritten || failed) && now.Before(v.StartedAt.Add(videoWait)):
		return nil
	}
	return &videoMessage{key: key, text: text}
}

// claimVideo reports whether this check won the message.
func (r *run) claimVideo(ctx context.Context, m *videoMessage, who slog.Attr) bool {
	ok, err := r.Sent.Claim(ctx, m.key, 0)
	if err != nil {
		r.fail("could not claim an alert; not sending it", who, "alert", m.key.Alert, "route", m.key.Route, "error", err)
	}
	return ok && err == nil
}

// fingerprint names the areas' points and the places the video says something for.
func fingerprint(v *Video, areas []Area) string {
	var lines []string
	for place, s := range v.Summaries {
		if !s.Nothing {
			lines = append(lines, place)
		}
	}
	for _, a := range areas {
		lines = append(lines, fmt.Sprintf("%.5f,%.5f", a.Latitude, a.Longitude))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:8])
}
