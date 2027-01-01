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
	// CenterName, PublishedAt, ExpiresAt and ForecastURL are set whenever a forecast came back.
	CenterName  string
	PublishedAt time.Time
	ExpiresAt   time.Time
	ForecastURL string
	// Warning is true when an avalanche warning is in effect. It can outlast an expired US forecast.
	Warning bool
	// Bulletin is NoticeWatch or NoticeSpecial when one is in effect and no warning is; else empty.
	Bulletin NoticeKind
	// CenterShortName is the center's short name, its ID such as "CAIC"; set with CenterName.
	CenterShortName string
	// Today and Tomorrow are each band's danger for that day (MEDI-293); nil when the forecast has no such
	// day or isn't a rated forecast (expired, link-only, a summary).
	Today    *BandDangers
	Tomorrow *BandDangers
	// EndedToday is set when Today, and Level with it, come from the center's earlier forecast and not from
	// this one, which starts tomorrow (MEDI-885). Say so beside the rating.
	EndedToday *EndedToday
	// Problems are the forecast's avalanche problem names, primary first. Empty when there is no rated forecast,
	// or it covers neither today nor tomorrow. An evening forecast has them while its first day is tomorrow.
	Problems []string
}

// BandDangers is one day's danger by elevation band. A band is DangerNone unless it is rated 1 to 5:
// "no rating" and "early season" never become a level.
type BandDangers struct {
	Upper  DangerLevel // above treeline
	Middle DangerLevel // near treeline
	Lower  DangerLevel // below treeline
	// Date is the day, YYYY-MM-DD, when the source gives one; avalanche.org's days have none.
	Date string
}

// Highest is the day's highest rated band, DangerNone when no band is rated or there is no such day.
func (b *BandDangers) Highest() DangerLevel {
	if b == nil {
		return DangerNone
	}
	return max(DangerNone, b.Upper, b.Middle, b.Lower)
}

// RowDanger is the higher of today's and tomorrow's danger, DangerNone when neither is known (MEDI-636). A
// link-only zone's single map rating names no day, so it doesn't count.
func (g DangerGlance) RowDanger() DangerLevel {
	return max(g.Today.Highest(), g.Tomorrow.Highest())
}

// eveningIssueHour is the local hour from which a US forecast's "current" day is the day after it was
// published. Centers that publish the evening before do it from about 16:30; the others in the morning.
const eveningIssueHour = 15

// KnownDanger is the danger today and tomorrow for a rule that must not take an unknown rating as low
// (MEDI-636): each day's highest band, or DangerNone when a band has no rating or the rating may be for
// another day. Today's from a forecast that ended counts as unknown. date is the area's current day,
// YYYY-MM-DD, and zone its IANA time zone.
func (g DangerGlance) KnownDanger(date, zone string) (today, tomorrow DangerLevel) {
	undatedCurrent := g.undatedDaysAreCurrent(date, zone)
	known := func(b *BandDangers) DangerLevel {
		if b == nil || !b.Upper.Rated() || !b.Middle.Rated() || !b.Lower.Rated() || (b.Date == "" && !undatedCurrent) {
			return DangerNone
		}
		return b.Highest()
	}
	if g.EndedToday != nil {
		return DangerNone, known(g.Tomorrow)
	}
	return known(g.Today), known(g.Tomorrow)
}

// undatedDaysAreCurrent is whether days that say only "current" and "tomorrow" still mean date and the day
// after. On any other day its ratings are for other days, even while the forecast is valid.
func (g DangerGlance) undatedDaysAreCurrent(date, zone string) bool {
	current, ok := undatedCurrentDay(g.PublishedAt, g.ExpiresAt, zone)
	return ok && current.Format(time.DateOnly) == date
}

// undatedCurrentDay is noon on the day a forecast calls "current" when it gives no dates: the day it was
// published, or the day after for an evening forecast, one published from eveningIssueHour that lasts past
// noon the next day. False with no publish time or no usable zone.
func undatedCurrentDay(published, expires time.Time, zone string) (time.Time, bool) {
	if published.IsZero() || zone == "" {
		return time.Time{}, false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, false
	}
	local := published.In(loc)
	noon := func(days int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+days, 12, 0, 0, 0, loc)
	}
	if local.Hour() >= eveningIssueHour && !expires.Before(noon(1)) {
		return noon(1), true
	}
	return noon(0), true
}

// UndatedDay is what an undated rating's "current" or "tomorrow" means at now in zone, since a forecast can
// still be valid the day after the one it calls "current": then its "tomorrow" is today. It gives "current",
// "tomorrow" or "later", and false for a day that is over. The word is kept as it is when it names neither
// day, or when the forecast's day can't be worked out.
func UndatedDay(validDay string, published, expires, now time.Time, zone string) (string, bool) {
	current, ok := undatedCurrentDay(published, expires, zone)
	ahead, named := dayOrder[validDay]
	if !ok || !named || ahead > 1 {
		return validDay, true
	}
	local := now.In(current.Location())
	day := current.AddDate(0, 0, ahead).Format(time.DateOnly)
	switch today := local.Format(time.DateOnly); {
	case day < today:
		return "", false
	case day == today:
		return "current", true
	case day == time.Date(local.Year(), local.Month(), local.Day()+1, 12, 0, 0, 0, local.Location()).Format(time.DateOnly):
		return "tomorrow", true
	}
	return "later", true
}

// OnDay is the forecast with its undated ratings named for the day it is at now in zone (UndatedDay), and
// without those for a day that is over, EndedToday included. Dated ratings stay as they are; so does a nil
// forecast.
func (f *AvalancheForecast) OnDay(now time.Time, zone string) *AvalancheForecast {
	if f == nil {
		return nil
	}
	out := *f
	if f.EndedToday != nil && !now.Before(f.EndedToday.Until) {
		out.EndedToday = nil
	}
	out.DangerRatings = make([]DangerRating, 0, len(f.DangerRatings))
	for _, d := range f.DangerRatings {
		if d.Date == "" {
			day, ok := UndatedDay(d.ValidDay, f.PublishedTime, f.ExpiresTime, now, zone)
			if !ok {
				continue
			}
			d.ValidDay = day
		}
		out.DangerRatings = append(out.DangerRatings, d)
	}
	return &out
}

var dayOrder = map[string]int{"current": 0, "today": 0, "tomorrow": 1, "later": 2}

// Glance turns the avalanche service's answer for a point into one line. err is GetForecast's error. It takes
// the ratings' day words as they are: name them for the current day first, with OnDay.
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
	g := DangerGlance{CenterName: f.Center.Name, CenterShortName: f.Center.Id, PublishedAt: f.PublishedTime, ExpiresAt: f.ExpiresTime, ForecastURL: f.ForecastURL}
	for _, n := range f.Notices {
		switch n.Kind {
		case NoticeWarning:
			g.Warning = true
		case NoticeWatch, NoticeSpecial:
			g.Bulletin = n.Kind
		}
	}
	if g.Warning {
		g.Bulletin = ""
	}
	switch {
	case f.Expired:
		g.Status = GlanceExpired
		return g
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

	ratings := f.DangerRatings
	if f.EndedToday != nil && f.StartsAfterToday() {
		g.EndedToday = f.EndedToday
		ratings = append([]DangerRating{f.EndedToday.Danger}, ratings...)
	}
	g.Today, g.Tomorrow = bandDangers(ratings, "today"), bandDangers(ratings, "tomorrow")
	if g.Today != nil || g.Tomorrow != nil {
		g.Problems = problemNames(f.Problems)
	}

	days := append([]DangerRating(nil), ratings...)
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

// bandDangers is the bands of the first rating for day ("today" or "tomorrow"), or nil when there is none.
func bandDangers(ratings []DangerRating, day string) *BandDangers {
	rated := func(level DangerLevel, detail BandDetail) DangerLevel {
		if BandState(level, detail) == StateRated && level.Rated() {
			return level
		}
		return DangerNone
	}
	for _, d := range ratings {
		if dayWord(d.ValidDay) == day {
			return &BandDangers{
				Upper:  rated(d.Upper, d.UpperDetail),
				Middle: rated(d.Middle, d.MiddleDetail),
				Lower:  rated(d.Lower, d.LowerDetail),
				Date:   d.Date,
			}
		}
	}
	return nil
}

// problemNames lists the problems' names by rank, primary first, leaving out empty names.
func problemNames(problems []AvalancheProblem) []string {
	sorted := append([]AvalancheProblem(nil), problems...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Rank < sorted[j].Rank })
	names := []string{}
	for _, p := range sorted {
		if p.Name != "" {
			names = append(names, p.Name)
		}
	}
	return names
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

// NoNewForecast is the one sentence Medi shows in place of an expired forecast: the center has not
// posted a new one, and the day it posted the last. "Expired" alone read as if Medi were broken (Andy,
// 2026-12-30). zone is the area's IANA time zone; with no publish time or no usable zone the day is
// left out, since a day in the wrong zone can be the wrong day.
func NoNewForecast(published time.Time, zone string) string {
	if day := PublishedDay(published, zone); day != "" {
		t, _ := time.Parse(time.DateOnly, day)
		return "No new avalanche forecast since " + t.Format("Mon, Jan 2") + "."
	}
	return "No new avalanche forecast yet."
}

// PublishedDay is the day a forecast was published in zone, YYYY-MM-DD, or "" with no time or zone.
func PublishedDay(published time.Time, zone string) string {
	if published.IsZero() || zone == "" {
		return ""
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return ""
	}
	return published.In(loc).Format(time.DateOnly)
}
