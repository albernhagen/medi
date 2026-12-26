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

func TestGlance_GivenAWarning_ThenWarningUnlessExpired(t *testing.T) {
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
	if g := Glance(withNotice(NoticeWarning, true), nil); g.Warning || g.Status != GlanceExpired {
		t.Errorf("expired: %+v", g)
	}
}
