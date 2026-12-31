package alertcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
	_ "time/tzdata" // the area's zone, also where the system has no zone files

	"medi/internal/alerts"
	"medi/internal/avalanche"
)

// Quiet hours, in the area's own time zone: nothing is sent from quietFrom until quietUntil.
const (
	quietFrom  = 21
	quietUntil = 6
)

// Quiet reports whether it is between 21:00 and 06:00 in the area's time zone.
func Quiet(now time.Time, zone *time.Location) bool {
	hour := now.In(zone).Hour()
	return hour >= quietFrom || hour < quietUntil
}

// Event is one thing to tell a person about an area.
type Event struct {
	Type alerts.Type
	// ID names the event, so that it is sent once: the area's date and level, the warning, or the forecast's
	// publish time.
	ID string
	// Higher are the IDs of the same day's higher danger levels. Someone told one of those is not told this
	// one: a fall is no alert.
	Higher []string
	// Text is the sentence that tells it.
	Text string
}

// Due is what the area's avalanche forecast gives a person with these choices to be told at now, whether or
// not it was told before. A nil forecast, one that could not be read, gives nothing.
func Due(choices alerts.Choices, f *avalanche.AvalancheForecast, now time.Time, zone *time.Location) []Event {
	if f == nil {
		return nil
	}
	f = current(f, now, zone)
	wanted := func(t alerts.Type) bool { return choices[t].Email || choices[t].Phone }
	date := now.In(zone).Format(time.DateOnly)
	var out []Event
	if wanted(alerts.Danger) {
		// Glance gives no danger for an expired forecast, and none for a band with no rating or in early season.
		g := avalanche.Glance(f, nil)
		level := g.RowDanger()
		if level.Rated() && int(level) >= choices[alerts.Danger].Level {
			out = append(out, danger(date, level, g))
		}
	}
	if wanted(alerts.AvalancheWarning) {
		for _, n := range f.Notices {
			if n.Kind == avalanche.NoticeWarning {
				out = append(out, Event{Type: alerts.AvalancheWarning, ID: warningID(n, date), Text: "Avalanche warning in effect."})
			}
		}
	}
	if wanted(alerts.NewForecast) && !f.Expired && f.Kind == avalanche.KindForecast && !f.PublishedTime.IsZero() {
		out = append(out, Event{Type: alerts.NewForecast, ID: f.PublishedTime.UTC().Format(time.RFC3339),
			Text: "New avalanche forecast, published " + f.PublishedTime.In(zone).Format("Mon Jan 2, 3:04 PM MST") + "."})
	}
	return out
}

// current is the forecast as it stands at now: its undated ratings named for the day it is, and expired once
// its time has passed, also when it was read a little before.
func current(f *avalanche.AvalancheForecast, now time.Time, zone *time.Location) *avalanche.AvalancheForecast {
	out := f.OnDay(now, zone.String())
	out.Expired = f.Expired || !now.Before(f.ExpiresTime)
	return out
}

func danger(date string, level avalanche.DangerLevel, g avalanche.DangerGlance) Event {
	id := func(l avalanche.DangerLevel) string { return date + "/" + strconv.Itoa(int(l)) }
	e := Event{Type: alerts.Danger, ID: id(level)}
	for l := level + 1; l <= avalanche.DangerExtreme; l++ {
		e.Higher = append(e.Higher, id(l))
	}
	e.Text = "Avalanche danger"
	if today := g.Today.Highest(); today.Rated() {
		e.Text += " today " + dangerWords(today)
	}
	if tomorrow := g.Tomorrow.Highest(); tomorrow.Rated() {
		if g.Today.Highest().Rated() {
			e.Text += ","
		}
		e.Text += " tomorrow " + dangerWords(tomorrow)
	}
	e.Text += "."
	return e
}

// dangerWords is a level as its number and word, such as "3 Considerable".
func dangerWords(l avalanche.DangerLevel) string { return strconv.Itoa(int(l)) + " " + l.String() }

// warningID names a warning by the source's ID, or by its text when the source gives none, as Avalanche
// Canada. With neither, since the text could not be read, it is named by the day: the person may then hear of
// one warning a second time, which is better than not at all.
func warningID(n avalanche.Notice, date string) string {
	switch {
	case n.ID != "":
		return "id/" + n.ID
	case n.Content != "":
		sum := sha256.Sum256([]byte(n.Content))
		return "text/" + hex.EncodeToString(sum[:])
	}
	return "day/" + date
}
