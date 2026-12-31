package avalanche

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func ratedForecast(days ...DangerRating) *AvalancheForecast {
	return &AvalancheForecast{
		Center:        AvalancheCenter{Name: "Avalanche Canada"},
		ExpiresTime:   time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC),
		ForecastURL:   "https://avalanche.ca/forecasts/x",
		Kind:          KindForecast,
		DangerRatings: days,
	}
}

func TestGlance_GivenRatedDays_ThenTheHighestBandOfTheFirstRatedDay(t *testing.T) {
	g := Glance(ratedForecast(
		DangerRating{ValidDay: "tomorrow", Date: "2026-12-27", DayName: "Sunday", Upper: DangerExtreme},
		DangerRating{ValidDay: "current", Date: "2026-12-26", DayName: "Saturday", Upper: DangerModerate, Middle: DangerConsiderable, Lower: DangerLow},
	), nil)
	if g.Status != GlanceRated || g.Level != DangerConsiderable || g.ValidDay != "today" || g.DayName != "Saturday" {
		t.Errorf("glance = %+v", g)
	}
	if g.CenterName != "Avalanche Canada" || g.ExpiresAt.IsZero() || g.ForecastURL == "" {
		t.Errorf("glance = %+v, want the center, expiry and link", g)
	}
}

func TestGlance_GivenAnEveningForecastWhoseFirstDayIsTomorrow_ThenThatDayIsNamed(t *testing.T) {
	g := Glance(ratedForecast(DangerRating{ValidDay: "tomorrow", Date: "2026-12-27", DayName: "Sunday", Upper: DangerHigh}), nil)
	if g.Status != GlanceRated || g.Level != DangerHigh || g.ValidDay != "tomorrow" || g.DayName != "Sunday" {
		t.Errorf("glance = %+v", g)
	}
}

func TestGlance_GivenNoRatingOrEarlySeason_ThenNoLevel(t *testing.T) {
	none := Glance(ratedForecast(DangerRating{ValidDay: "current"}), nil)
	if none.Status != GlanceNoRating || none.Level != DangerNone {
		t.Errorf("no rating: %+v", none)
	}
	early := Glance(ratedForecast(DangerRating{
		ValidDay: "current", Upper: DangerModerate, UpperDetail: BandDetail{State: StateEarlySeason, Display: "Early season"},
	}), nil)
	if early.Status != GlanceEarlySeason || early.Level != DangerNone {
		t.Errorf("early season: %+v", early)
	}
}

func TestGlance_GivenEachAnswerWithoutARating_ThenItsOwnStatus(t *testing.T) {
	expired := ratedForecast(DangerRating{ValidDay: "current", Upper: DangerHigh})
	expired.Expired = true
	linkOnly := &AvalancheForecast{LinkOnly: true, OverallDanger: DangerModerate}
	summary := &AvalancheForecast{Kind: KindSummary}
	for _, tc := range []struct {
		f     *AvalancheForecast
		err   error
		want  GlanceStatus
		level DangerLevel
	}{
		{expired, nil, GlanceExpired, DangerNone},
		{linkOnly, nil, GlanceLinkOnly, DangerModerate},
		{summary, nil, GlanceSummary, DangerNone},
		{nil, ErrNoZone, GlanceNoZone, DangerNone},
		{nil, ErrOffSeason, GlanceOffSeason, DangerNone},
		{nil, ErrNoForecast, GlanceNoForecast, DangerNone},
		{nil, fmt.Errorf("%w: timeout", ErrSourceFailed), GlanceFailed, DangerNone},
		{nil, errors.New("anything"), GlanceFailed, DangerNone},
	} {
		g := Glance(tc.f, tc.err)
		if g.Status != tc.want || g.Level != tc.level {
			t.Errorf("%v / %v: glance = %+v, want %s level %d", tc.f, tc.err, g, tc.want, tc.level)
		}
	}
}

func TestGlance_GivenANoticeInEffect_ThenTheRowSaysWhichEvenWhenTheForecastExpired(t *testing.T) {
	withNotice := func(kind NoticeKind, expired bool) *AvalancheForecast {
		f := ratedForecast(DangerRating{ValidDay: "current", Upper: DangerConsiderable})
		f.Notices = []Notice{{Kind: NoticeInfo, Content: "note"}, {Kind: kind, Content: "text"}}
		f.Expired = expired
		return f
	}
	if g := Glance(withNotice(NoticeWarning, false), nil); !g.Warning || g.Level != DangerConsiderable {
		t.Errorf("warning: %+v", g)
	}
	if g := Glance(withNotice(NoticeInfo, false), nil); g.Warning {
		t.Errorf("a note only: %+v", g)
	}
	if g := Glance(withNotice(NoticeWarning, true), nil); !g.Warning || g.Status != GlanceExpired {
		t.Errorf("a warning that outlasts its forecast: %+v", g)
	}
	for _, kind := range []NoticeKind{NoticeWatch, NoticeSpecial} {
		if g := Glance(withNotice(kind, false), nil); g.Warning || g.Bulletin != kind {
			t.Errorf("%s: %+v", kind, g)
		}
	}
	both := withNotice(NoticeWatch, false)
	both.Notices = append(both.Notices, Notice{Kind: NoticeWarning})
	if g := Glance(both, nil); !g.Warning || g.Bulletin != "" {
		t.Errorf("a warning and a watch: %+v", g)
	}
}

func TestGlance_GivenTodayAndTomorrow_ThenEachDaysBandsAndTodaysProblems(t *testing.T) {
	f := ratedForecast(
		DangerRating{ValidDay: "current", Upper: DangerConsiderable, Middle: DangerModerate, Lower: DangerNone,
			LowerDetail: BandDetail{State: StateEarlySeason}},
		DangerRating{ValidDay: "tomorrow", Upper: DangerHigh, Middle: DangerConsiderable, Lower: DangerModerate},
	)
	f.Center.Id = "CAIC"
	f.Problems = []AvalancheProblem{{Name: "Wind Slab", Rank: 2}, {Name: "Persistent Slab", Rank: 1}}
	g := Glance(f, nil)
	if g.CenterShortName != "CAIC" {
		t.Errorf("short name = %q", g.CenterShortName)
	}
	if g.Today == nil || *g.Today != (BandDangers{Upper: DangerConsiderable, Middle: DangerModerate, Lower: DangerNone}) {
		t.Errorf("today = %+v", g.Today)
	}
	if g.Tomorrow == nil || *g.Tomorrow != (BandDangers{Upper: DangerHigh, Middle: DangerConsiderable, Lower: DangerModerate}) {
		t.Errorf("tomorrow = %+v", g.Tomorrow)
	}
	if fmt.Sprint(g.Problems) != "[Persistent Slab Wind Slab]" {
		t.Errorf("problems = %v, want the primary first", g.Problems)
	}
}

func TestGlance_GivenAnEveningForecastOrALinkOnlyOne_ThenNoBandsForMissingDays(t *testing.T) {
	evening := ratedForecast(DangerRating{ValidDay: "tomorrow", Upper: DangerHigh})
	evening.Problems = []AvalancheProblem{{Name: "Wind Slab", Rank: 1}}
	g := Glance(evening, nil)
	if g.Today != nil || g.Tomorrow == nil || fmt.Sprint(g.Problems) != "[Wind Slab]" {
		t.Errorf("today = %+v, tomorrow = %+v, problems = %v", g.Today, g.Tomorrow, g.Problems)
	}
	later := ratedForecast(DangerRating{ValidDay: "later", Upper: DangerHigh})
	later.Problems = evening.Problems
	if g = Glance(later, nil); len(g.Problems) != 0 {
		t.Errorf("a forecast for neither day: problems = %v", g.Problems)
	}
	link := &AvalancheForecast{LinkOnly: true, OverallDanger: DangerModerate}
	g = Glance(link, nil)
	if g.Status != GlanceLinkOnly || g.Level != DangerModerate || g.Today != nil || g.Tomorrow != nil {
		t.Errorf("link-only glance = %+v, want the whole zone's level and no bands", g)
	}
}

func TestNoNewForecast_GivenAPublishTimeAndZone_ThenNamesTheDayInThatZone(t *testing.T) {
	// 9 PM on Monday in Denver is already Tuesday in UTC.
	published := time.Date(2026, 12, 29, 4, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		published time.Time
		zone      string
		want      string
	}{
		{"the area's zone", published, "America/Denver", "No new avalanche forecast since Mon, Dec 28."},
		{"no publish time", time.Time{}, "America/Denver", "No new avalanche forecast yet."},
		{"no zone", published, "", "No new avalanche forecast yet."},
		{"an unknown zone", published, "Mars/Olympus", "No new avalanche forecast yet."},
	} {
		if got := NoNewForecast(tc.published, tc.zone); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if day := PublishedDay(published, "America/Denver"); day != "2026-12-28" {
		t.Errorf("published day = %q, want 2026-12-28", day)
	}
}

func TestRowDanger_GivenTodayAndTomorrow_ThenTheHigherOfTheTwoOrNone(t *testing.T) {
	day := func(validDay string, upper, lower DangerLevel) DangerRating {
		return DangerRating{ValidDay: validDay, Upper: upper, Lower: lower}
	}
	expired := ratedForecast(day("current", DangerHigh, DangerHigh))
	expired.Expired = true
	early := day("current", DangerModerate, DangerNone)
	early.UpperDetail = BandDetail{State: StateEarlySeason}
	for _, tc := range []struct {
		name string
		f    *AvalancheForecast
		want DangerLevel
	}{
		{"today is higher", ratedForecast(day("current", DangerModerate, DangerHigh), day("tomorrow", DangerModerate, DangerLow)), DangerHigh},
		{"tomorrow is higher", ratedForecast(day("current", DangerLow, DangerLow), day("tomorrow", DangerExtreme, DangerLow)), DangerExtreme},
		{"only today is known", ratedForecast(day("current", DangerConsiderable, DangerLow)), DangerConsiderable},
		{"only tomorrow is known", ratedForecast(day("current", DangerNone, DangerNone), day("tomorrow", DangerModerate, DangerLow)), DangerModerate},
		{"a later day doesn't count", ratedForecast(day("current", DangerLow, DangerLow), day("later", DangerHigh, DangerHigh)), DangerLow},
		{"neither is rated", ratedForecast(day("current", DangerNone, DangerNone), day("tomorrow", DangerNone, DangerNone)), DangerNone},
		{"early season", ratedForecast(early), DangerNone},
		{"expired", expired, DangerNone},
		{"link only", &AvalancheForecast{LinkOnly: true, OverallDanger: DangerHigh}, DangerNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Glance(tc.f, nil).RowDanger(); got != tc.want {
				t.Errorf("row danger = %v, want %v", got, tc.want)
			}
		})
	}
	if got := Glance(nil, ErrNoZone).RowDanger(); got != DangerNone {
		t.Errorf("no zone: %v", got)
	}
}

func TestKnownDanger_GivenUndatedDays_ThenOnlyWhenTheyStillMeanTodayAndTomorrow(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	// Monday is December 28.
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, denver) }
	for _, tc := range []struct {
		name               string
		published, expires time.Time
		date, zone         string
		known              bool
	}{
		{"a morning forecast on its day", at(28, 7), at(29, 7), "2026-12-28", "America/Denver", true},
		{"a morning forecast after midnight", at(28, 7), at(29, 7), "2026-12-29", "America/Denver", false},
		{"an evening forecast on its evening", at(28, 17), at(29, 17), "2026-12-28", "America/Denver", false},
		{"a morning forecast updated in the afternoon, on its day", at(28, 16), at(29, 7), "2026-12-28", "America/Denver", true},
		{"an evening forecast the next day", at(28, 17), at(29, 17), "2026-12-29", "America/Denver", true},
		{"an evening forecast two days later", at(28, 17), at(30, 17), "2026-12-30", "America/Denver", false},
		{"a morning forecast updated in the afternoon, after midnight", at(28, 16), at(29, 7), "2026-12-29", "America/Denver", false},
		{"no publish time", time.Time{}, at(29, 7), "2026-12-28", "America/Denver", false},
		{"no zone", at(28, 7), at(29, 7), "2026-12-28", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ratedForecast(
				DangerRating{ValidDay: "current", Upper: DangerModerate, Middle: DangerLow, Lower: DangerLow},
				DangerRating{ValidDay: "tomorrow", Upper: DangerConsiderable, Middle: DangerLow, Lower: DangerLow},
			)
			f.PublishedTime, f.ExpiresTime = tc.published, tc.expires
			wantToday, wantTomorrow := DangerNone, DangerNone
			if tc.known {
				wantToday, wantTomorrow = DangerModerate, DangerConsiderable
			}
			if today, tomorrow := Glance(f, nil).KnownDanger(tc.date, tc.zone); today != wantToday || tomorrow != wantTomorrow {
				t.Errorf("known danger = %v, %v; want %v, %v", today, tomorrow, wantToday, wantTomorrow)
			}
		})
	}
}

func TestOnDay_GivenUndatedDays_ThenEachRatingIsNamedForTheDayItIsNow(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, denver) }
	const none, low, high = DangerNone, DangerLow, DangerHigh
	for _, tc := range []struct {
		name                    string
		published, expires, now time.Time
		zone                    string
		today, tomorrow         DangerLevel
		status                  GlanceStatus
	}{
		{"a morning forecast on its day", at(28, 7), at(29, 7), at(28, 9), "America/Denver", low, high, GlanceRated},
		{"a morning forecast after midnight", at(28, 7), at(29, 7), at(29, 6), "America/Denver", high, none, GlanceRated},
		{"an evening forecast on its evening", at(28, 17), at(29, 17), at(28, 18), "America/Denver", none, low, GlanceRated},
		{"an evening forecast the next day", at(28, 17), at(29, 17), at(29, 6), "America/Denver", low, high, GlanceRated},
		{"every day is over", at(27, 7), at(29, 17), at(29, 6), "America/Denver", none, none, GlanceNoRating},
		{"no publish time", time.Time{}, at(29, 7), at(29, 6), "America/Denver", low, high, GlanceRated},
		{"no zone", at(28, 7), at(29, 7), at(29, 6), "", low, high, GlanceRated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := ratedForecast(
				DangerRating{ValidDay: "current", Upper: low, Middle: low, Lower: low},
				DangerRating{ValidDay: "tomorrow", Upper: high, Middle: low, Lower: low},
			)
			f.PublishedTime, f.ExpiresTime = tc.published, tc.expires
			g := Glance(f.OnDay(tc.now, tc.zone), nil)
			if g.Today.Highest() != tc.today || g.Tomorrow.Highest() != tc.tomorrow || g.Status != tc.status {
				t.Errorf("today %v, tomorrow %v, %s; want %v, %v, %s", g.Today.Highest(), g.Tomorrow.Highest(), g.Status, tc.today, tc.tomorrow, tc.status)
			}
			if f.DangerRatings[0].ValidDay != "current" || f.DangerRatings[1].ValidDay != "tomorrow" {
				t.Errorf("the forecast was changed: %+v", f.DangerRatings)
			}
		})
	}
	// A dated day already has its word from its date.
	dated := ratedForecast(DangerRating{ValidDay: "current", Date: "2026-12-29", Upper: low})
	dated.PublishedTime, dated.ExpiresTime = at(28, 7), at(29, 7)
	if g := Glance(dated.OnDay(at(29, 6), "America/Denver"), nil); g.Today.Highest() != low {
		t.Errorf("a dated day: %+v", g.Today)
	}
	if (*AvalancheForecast)(nil).OnDay(at(29, 6), "America/Denver") != nil {
		t.Error("no forecast gave one")
	}
}

func TestKnownDanger_GivenDatedDays_ThenOnlyADayWithEveryBandRated(t *testing.T) {
	// Avalanche Canada dates its days, so they need no publish time.
	today, tomorrow := Glance(ratedForecast(
		DangerRating{ValidDay: "current", Date: "2026-12-26", Upper: DangerModerate, Middle: DangerModerate, Lower: DangerLow},
		DangerRating{ValidDay: "tomorrow", Date: "2026-12-27", Lower: DangerLow, UpperDetail: BandDetail{State: StateEarlySeason}},
	), nil).KnownDanger("2026-12-26", "America/Vancouver")
	if today != DangerModerate || tomorrow != DangerNone {
		t.Errorf("known danger = %v, %v; want Moderate and none", today, tomorrow)
	}
	if today, tomorrow := Glance(nil, ErrNoZone).KnownDanger("2026-12-26", "America/Vancouver"); today != DangerNone || tomorrow != DangerNone {
		t.Errorf("no zone: %v, %v", today, tomorrow)
	}
}
