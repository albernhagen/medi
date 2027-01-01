package alertcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the area's zone, also where the system has no zone files
	"unicode"
	"unicode/utf8"

	"medi/internal/alerts"
	"medi/internal/avalanche"
	"medi/internal/weather"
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
	// publish time. For snow it is the date, and the claim adds which of the day's alerts it is.
	ID string
	// Tenths is the middle of the models' snow in tenths of an inch, for the snow alert only. It is kept with
	// the claim: later that day only half as much again is news.
	Tenths int
	// ToldBy are the IDs of events that make this one old news. For danger, the same day's higher levels: a fall
	// is no alert. For a warning whose text can't be read, a warning told the day before.
	ToldBy []string
	// Seen is a second ID recorded for a warning on each day it holds. A later check that can't tell which
	// warning it has, from a text it can't read or an update that names no earlier message, then still knows
	// that one was told.
	Seen string
	// Text is the sentence that tells it.
	Text string
	// Detail is the center's own bottom line, for the forecast follow-up; empty for every other event.
	Detail string
	// Credit is the line its source's licence asks for, in the email; zero for none.
	Credit Credit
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
			out = append(out, danger(date, level, g, zone))
		}
	}
	if wanted(alerts.AvalancheWarning) {
		for _, n := range f.Notices {
			if n.Kind == avalanche.NoticeWarning {
				out = append(out, warning(n, now.In(zone)))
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

func danger(date string, level avalanche.DangerLevel, g avalanche.DangerGlance, zone *time.Location) Event {
	id := func(l avalanche.DangerLevel) string { return date + "/" + strconv.Itoa(int(l)) }
	e := Event{Type: alerts.Danger, ID: id(level)}
	for l := level + 1; l <= avalanche.DangerExtreme; l++ {
		e.ToldBy = append(e.ToldBy, id(l))
	}
	e.Text = "Avalanche danger"
	if today := g.Today.Highest(); today.Rated() {
		e.Text += " today " + dangerWords(today)
		if g.EndedToday != nil {
			e.Text += " (from the forecast that ended at " + g.EndedToday.EndedAt.In(zone).Format("3:04 PM") + ")"
		}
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

// warning names a warning by the source's ID, or by its text when the source gives none, as Avalanche Canada.
// With neither, since the text could not be read, it is named by the day, and is old news when a warning was
// told that day or the day before. A new warning is then told once its text can be read. One first told
// without its text may be told a second time, which is better than not at all.
func warning(n avalanche.Notice, day time.Time) Event {
	named := func(day time.Time) string { return "day/" + day.Format(time.DateOnly) }
	e := Event{Type: alerts.AvalancheWarning, ID: named(day), Seen: named(day), Text: "Avalanche warning in effect."}
	switch {
	case n.ID != "":
		e.ID = "id/" + n.ID
	case n.Content != "":
		sum := sha256.Sum256([]byte(n.Content))
		e.ID = "text/" + hex.EncodeToString(sum[:])
	default:
		e.ToldBy = []string{named(day.AddDate(0, 0, -1))}
	}
	return e
}

// snowfall is the snow alert, when the middle of the models reaches the person's amount. One high model alone
// doesn't move the middle that far (MEDI-589). A nil range, with no saved forecast, gives nothing.
func snowfall(inches int, snow *SnowRange, now time.Time, zone *time.Location) []Event {
	if snow == nil {
		return nil
	}
	middle := snow.MiddleIn
	if snow.Models == 2 {
		// Halfway between two models the highest alone could reach the amount, so both must.
		middle = snow.LowestIn
	}
	// In tenths, as Medi shows snow, so that 5.99 in of sums reaches 6.
	tenths := int(math.Round(middle * 10))
	if tenths < inches*10 {
		return nil
	}
	text := "Snow in the next 24 hours: " + wholeInches(snow.LowestIn, snow.HighestIn)
	// With two models no number has most of them near it, so the range is all there is to say.
	if snow.Models != 2 && math.Round(snow.LowestIn) != math.Round(snow.HighestIn) {
		text += fmt.Sprintf(", most models near %.0f", math.Round(middle))
	}
	return []Event{{Type: alerts.Snow, ID: now.In(zone).Format(time.DateOnly), Tenths: tenths, Text: text + ".", Credit: openMeteoCredit}}
}

// weatherWarnings are the warnings in list. An avalanche warning is left out, since it has its own alert.
func weatherWarnings(list []weather.WeatherAlert, now time.Time, zone *time.Location) []Event {
	var out []Event
	for _, a := range list {
		if strings.EqualFold(a.Type, "warning") && !a.Avalanche {
			out = append(out, weatherWarning(a, now.In(zone)))
		}
	}
	return out
}

// weatherWarning names a warning so that an update that only extends or rewords it is old news, and one with
// a higher level is not. An NWS message names the earlier ones it replaces. Nothing links Environment Canada's,
// so a new one is named by its kind and publish time, and an update by its kind and the day: it is old news when
// a warning of that kind held that day or the day before.
func weatherWarning(a weather.WeatherAlert, now time.Time) Event {
	level := a.Level()
	named := func(message string, level int) string { return message + "/" + strconv.Itoa(level) }
	// from is a message's IDs at this level and above.
	from := func(message string, level int) (ids []string) {
		for l := level; l <= weather.MaxAlertLevel; l++ {
			ids = append(ids, named(message, l))
		}
		return ids
	}
	e := Event{Type: alerts.WeatherWarning, Text: warningText(a, now)}
	if a.Event == "" {
		e.ID = named("id/"+a.ID, level)
		e.Seen = e.ID
		// Its own record first, which settles a warning that holds for days with one read.
		e.ToldBy = []string{e.ID}
		for _, id := range a.Replaces {
			e.ToldBy = append(e.ToldBy, from("id/"+id, level)...)
		}
		return e
	}
	e.Credit = ecccCredit
	day := func(t time.Time) string { return "day/" + a.Event + "/" + t.Format(time.DateOnly) }
	e.Seen = named(day(now), level)
	if strings.EqualFold(a.Status, "issued") && a.PublishedAt != nil {
		e.ID = named("issued/"+a.Event+"/"+a.PublishedAt.UTC().Format(time.RFC3339), level)
		return e
	}
	e.ID = e.Seen
	e.ToldBy = append(from(day(now), level+1), from(day(now.AddDate(0, 0, -1)), level)...)
	return e
}

// warningText is the warning's name, when it holds, its level and who wrote it, such as "Winter Storm Warning
// until Thu Dec 31, 5:00 AM MST. Severity: severe. Issued by NWS Grand Junction CO." now is in the area's time zone.
func warningText(a weather.WeatherAlert, now time.Time) string {
	text := clean(a.Name)
	// Environment Canada writes its names in lower case.
	if first, size := utf8.DecodeRuneInString(text); size > 0 {
		text = string(unicode.ToUpper(first)) + text[size:]
	}
	when := func(word string, t *time.Time) {
		if t != nil && t.After(now) {
			text += word + t.In(now.Location()).Format("Mon Jan 2, 3:04 PM MST")
		}
	}
	when(" from ", a.StartsAt)
	when(" until ", a.EventEndsAt)
	text += "."
	switch {
	case a.RiskColour != "":
		text += " Level: " + a.RiskColour + "."
	case a.Severity != "":
		text += " Severity: " + a.Severity + "."
	}
	return text + " Issued by " + clean(a.Issuer) + "."
}
