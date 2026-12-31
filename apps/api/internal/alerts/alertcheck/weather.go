package alertcheck

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"medi/internal/alerts"
)

// The snow alert's rule (MEDI-589, ADR-0335): starting values, easy to tune.
const (
	// snowMinModels is the fewest models that have a middle. With one or two, the highest model alone could
	// bring it up to the person's amount.
	snowMinModels = 3
	// snowGrowth is how many times the snow last told it takes to be told again the same day.
	snowGrowth = 1.5
	// maxSnowAlerts bounds the snow alerts of one area and day.
	maxSnowAlerts = 10
)

// maxWarningLevel is the highest WeatherWarning.Level.
const maxWarningLevel = 4

// openMeteo is the credit Open-Meteo's licence asks for, as the daily email has it.
var openMeteo = Credit{Text: "Weather data by Open-Meteo.com, CC BY 4.0", URL: "https://open-meteo.com/"}

// WeatherWarning is one weather warning in force at a point, or one that starts later.
type WeatherWarning struct {
	// ID is the source's ID for this message, and Replaces those of the earlier messages it updates. Both are
	// empty from a source that doesn't link its messages, as Environment Canada.
	ID       string
	Replaces []string
	// Event is the source's own number for the event, the same in every message about it for as long as it lasts,
	// though used again a year later. Empty when the source gives none.
	Event string
	// EventSince is when the earliest message known about that event was sent; nil when it isn't known.
	EventSince *time.Time
	// Kind names the kind of event the same way in every message about it.
	Kind string
	// Level is how bad the source says it is, from 1 to maxWarningLevel; 0 when it doesn't say.
	Level int
	// NewAt is when the source published it, when it marks this message as the warning's first; nil for an update,
	// and when the source links its messages but gave no event number.
	NewAt *time.Time
	// Name is the source's own title, such as "Winter Storm Warning".
	Name string
	// Source is who warns, in Medi's words, such as "the National Weather Service".
	Source string
	// StartsAt and EndsAt are the event's; nil when the source gives none.
	StartsAt, EndsAt *time.Time
	Credit           Credit
}

// DueSnow is the snow alert at now: one when the middle of the models reaches the person's amount, to the tenth
// of an inch. It gives the lowest to the highest model. Snow is nil when no recent forecast is saved.
func DueSnow(choices alerts.Choices, snow *SnowRange, now time.Time, zone *time.Location) []Event {
	choice := choices[alerts.Snow]
	if !choice.Email && !choice.Phone || snow == nil || snow.Models < snowMinModels {
		return nil
	}
	middle := math.Round(snow.MiddleIn*10) / 10
	if middle <= 0 || middle < float64(choice.Inches) {
		return nil
	}
	return []Event{{Type: alerts.Snow, ID: now.In(zone).Format(time.DateOnly), Inches: middle, Credit: openMeteo,
		Text: fmt.Sprintf("Snow in the next 24 hours: %s, most models near %.0f.", wholeInches(snow.LowestIn, snow.HighestIn), middle)}}
}

// wholeInches is a range in whole inches, such as "2 to 9 in".
func wholeInches(low, high float64) string {
	if low, high = math.Round(low), math.Round(high); low != high {
		return fmt.Sprintf("%.0f to %.0f in", low, high)
	}
	return fmt.Sprintf("%.0f in", high)
}

// DueWeatherWarnings is an event for each weather warning. One told before at the same or a higher level is old
// news, however often the source extends or rewords it.
func DueWeatherWarnings(choices alerts.Choices, list []WeatherWarning, now time.Time, zone *time.Location) []Event {
	if choice := choices[alerts.WeatherWarning]; !choice.Email && !choice.Phone {
		return nil
	}
	var out []Event
	for _, w := range list {
		e := Event{Type: alerts.WeatherWarning, Text: warningText(w, zone), Credit: w.Credit}
		switch {
		case w.Event != "":
			numbered(&e, w, now.In(zone))
		case w.ID != "":
			linked(&e, w)
		default:
			byDay(&e, w, now.In(zone))
		}
		out = append(out, e)
	}
	return out
}

// numbered names a warning by its event's number and the year the event began, since the numbers start again each
// year. It needs no chain of messages, which can break: a day's messages come and go between two mornings' checks.
// For the same reason an update after New Year may no longer show that its event began the year before. So the
// number is also recorded on each day the warning holds, and an update is old news when that was done today or
// yesterday. An event's first message never is by the day alone: last year's event may just have had its number.
func numbered(e *Event, w WeatherWarning, day time.Time) {
	named := func(level int, when string) string {
		return strings.Join([]string{"event", strconv.Itoa(level), when, w.Event}, "/")
	}
	since := day
	if w.EventSince != nil {
		since = *w.EventSince
	}
	year := since.UTC().Format("2006")
	today, yesterday := day.Format(time.DateOnly), day.AddDate(0, 0, -1).Format(time.DateOnly)
	e.ID, e.Seen = named(w.Level, year), named(w.Level, today)
	told := []string{year} // first, so that one read settles a warning told before
	if w.NewAt == nil {
		told = append(told, today, yesterday)
	}
	for _, when := range told {
		for _, level := range sameOrWorse(w.Level) {
			e.ToldBy = append(e.ToldBy, named(level, when))
		}
	}
}

// linked names a warning by its message, for a source that links them but gave no event number. Each message seen is recorded, also one that is old news, so a chain
// of updates is followed however long it gets. A message under another name, such as a Blizzard Warning in place
// of a Winter Storm Warning, is another warning.
func linked(e *Event, w WeatherWarning) {
	named := func(id string, level int) string {
		return strings.Join([]string{"id", w.Kind, strconv.Itoa(level), id}, "/")
	}
	e.ID = named(w.ID, w.Level)
	e.Seen = e.ID
	e.ToldBy = []string{e.ID} // first, so that one read settles a warning seen before
	for _, id := range w.Replaces {
		for _, level := range sameOrWorse(w.Level) {
			e.ToldBy = append(e.ToldBy, named(id, level))
		}
	}
}

// byDay names a warning whose source doesn't link its messages. Its kind and level are recorded on each day it
// holds, and an update is old news when that was done today or yesterday. One the source marks as new is named by
// when it was published and told whatever came before it, so a second storm's warning right after the first is
// told too, also at a lower level. A lowering that the source marks as new is told as well: better that than a
// storm nobody hears of.
func byDay(e *Event, w WeatherWarning, day time.Time) {
	named := func(level int, when string) string {
		return strings.Join([]string{"kind", w.Kind, strconv.Itoa(level), when}, "/")
	}
	today, yesterday := day.Format(time.DateOnly), day.AddDate(0, 0, -1).Format(time.DateOnly)
	e.ID, e.Seen = named(w.Level, today), named(w.Level, today)
	if w.NewAt != nil {
		e.ID = named(w.Level, "new/"+w.NewAt.UTC().Format(time.RFC3339))
		return
	}
	for _, when := range []string{today, yesterday} {
		for _, level := range sameOrWorse(w.Level) {
			e.ToldBy = append(e.ToldBy, named(level, when))
		}
	}
}

// sameOrWorse is the level, every higher one, and 0: a message that gave no level may have been as bad.
func sameOrWorse(level int) []int {
	out := []int{level}
	for l := level + 1; l <= maxWarningLevel; l++ {
		out = append(out, l)
	}
	if level > 0 {
		out = append(out, 0)
	}
	return out
}

// warningText is the warning in two sentences. The name is the source's; its text is never quoted.
func warningText(w WeatherWarning, zone *time.Location) string {
	at := func(t time.Time) string { return t.In(zone).Format("Mon Jan 2, 3:04 PM MST") }
	text := "Weather warning: " + clean(w.Name)
	if w.StartsAt != nil {
		text += ", from " + at(*w.StartsAt)
	}
	if w.EndsAt != nil {
		text += " until " + at(*w.EndsAt)
	}
	return text + ". From " + w.Source + "."
}
