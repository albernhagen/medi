package avalanche

import (
	"errors"
	"sort"
	"time"
)

// GlanceStatus is what a saved area's avalanche line says (MEDI-135). Only GlanceRated has a level from
// the forecast's days; GlanceLinkOnly may carry the zone's single rating. The others are answers with no
// level, kept apart so the page can say which.
type GlanceStatus string

const (
	GlanceRated       GlanceStatus = "rated"
	GlanceNoRating    GlanceStatus = "no_rating"
	GlanceEarlySeason GlanceStatus = "early_season"
	// GlanceSummary: the center published text without danger ratings.
	GlanceSummary  GlanceStatus = "summary"
	GlanceExpired  GlanceStatus = "expired"
	GlanceLinkOnly GlanceStatus = "link_only"
	GlanceNoZone   GlanceStatus = "no_zone"
	// GlanceOffSeason is the no-forecast case where the center says it is off-season.
	GlanceOffSeason  GlanceStatus = "off_season"
	GlanceNoForecast GlanceStatus = "no_forecast"
	GlanceFailed     GlanceStatus = "failed"
)

// DangerGlance is the avalanche danger in one line: the highest rating of the first rated day.
type DangerGlance struct {
	Status GlanceStatus
	// Level is set for GlanceRated, and for GlanceLinkOnly when the zone's map rating is 1 to 5; else
	// DangerNone. "No rating" and "early season" never become a level.
	Level DangerLevel
	// ValidDay is "today", "tomorrow" or "later" for the rated day; Date and DayName as the center gave them.
	ValidDay string
	Date     string
	DayName  string
	// CenterName, ExpiresAt and ForecastURL are set whenever a forecast came back.
	CenterName  string
	ExpiresAt   time.Time
	ForecastURL string
	// Warning is true when the forecast carries a special public avalanche warning and hasn't expired.
	Warning bool
}

var dayOrder = map[string]int{"current": 0, "today": 0, "tomorrow": 1, "later": 2}

// Glance turns the avalanche service's answer for a point into one line. err is GetForecast's error.
func Glance(f *AvalancheForecast, err error) DangerGlance {
	switch {
	case errors.Is(err, ErrNoZone):
		return DangerGlance{Status: GlanceNoZone}
	case errors.Is(err, ErrOffSeason):
		return DangerGlance{Status: GlanceOffSeason}
	case errors.Is(err, ErrNoForecast):
		return DangerGlance{Status: GlanceNoForecast}
	case err != nil || f == nil:
		return DangerGlance{Status: GlanceFailed}
	}
	g := DangerGlance{CenterName: f.Center.Name, ExpiresAt: f.ExpiresTime, ForecastURL: f.ForecastURL}
	switch {
	case f.Expired:
		g.Status = GlanceExpired
		return g
	}
	for _, n := range f.Notices {
		if n.Kind == NoticeWarning {
			g.Warning = true
		}
	}
	switch {
	case f.LinkOnly:
		g.Status = GlanceLinkOnly
		if f.OverallDanger.Rated() {
			g.Level = f.OverallDanger
		}
		return g
	case f.Kind == KindSummary:
		g.Status = GlanceSummary
		return g
	}

	days := append([]DangerRating(nil), f.DangerRatings...)
	sort.SliceStable(days, func(i, j int) bool { return order(days[i].ValidDay) < order(days[j].ValidDay) })
	early := false
	for _, d := range days {
		bands := []struct {
			level  DangerLevel
			detail BandDetail
		}{{d.Upper, d.UpperDetail}, {d.Middle, d.MiddleDetail}, {d.Lower, d.LowerDetail}}
		highest := DangerNone
		for _, b := range bands {
			state := BandState(b.level, b.detail)
			if state == StateEarlySeason {
				early = true
			}
			if state == StateRated && b.level.Rated() && b.level > highest {
				highest = b.level
			}
		}
		if highest.Rated() {
			g.Status, g.Level = GlanceRated, highest
			g.ValidDay, g.Date, g.DayName = dayWord(d.ValidDay), d.Date, d.DayName
			return g
		}
	}
	g.Status = GlanceNoRating
	if early {
		g.Status = GlanceEarlySeason
	}
	return g
}

func order(validDay string) int {
	if n, ok := dayOrder[validDay]; ok {
		return n
	}
	return len(dayOrder)
}

// dayWord turns avalanche.org's "current" into "today".
func dayWord(validDay string) string {
	if validDay == "current" {
		return "today"
	}
	return validDay
}
