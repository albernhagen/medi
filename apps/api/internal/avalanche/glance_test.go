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
	g := Glance(ratedForecast(DangerRating{ValidDay: "tomorrow", Upper: DangerHigh}), nil)
	if g.Today != nil || g.Tomorrow == nil || len(g.Problems) != 0 {
		t.Errorf("today = %+v, tomorrow = %+v, problems = %v", g.Today, g.Tomorrow, g.Problems)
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
