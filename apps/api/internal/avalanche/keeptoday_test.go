package avalanche

import (
	"errors"
	"log/slog"
	"testing"
	"time"
)

type fixedForecast struct{ f *AvalancheForecast }

func (s fixedForecast) GetForecast(float64, float64) (*AvalancheForecast, error) {
	if s.f == nil {
		return nil, ErrNoZone
	}
	return s.f, nil
}

type fixedZone string

func (z fixedZone) GetTimezone(float64, float64) (string, error) {
	if z == "" {
		return "", errors.New("no time zone")
	}
	return string(z), nil
}

// fakeSaved has one day's danger, and keeps what it was asked.
type fakeSaved struct {
	day   *SavedDay
	err   error
	asked []string
	// replacedAt is the publish time of the forecast that replaced today's, as last asked.
	replacedAt time.Time
}

func (s *fakeSaved) DangerOn(country string, _, _ float64, day, replacedAt time.Time) (*SavedDay, error) {
	s.replacedAt = replacedAt
	s.asked = append(s.asked, country+" "+day.Format(time.RFC3339))
	return s.day, s.err
}

func utc(month time.Month, day, hour, minute int) time.Time {
	year := 2026
	if month == time.January {
		year = 2027
	}
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

func bands(validDay string, level DangerLevel) DangerRating {
	return DangerRating{ValidDay: validDay, Upper: level, Middle: level, Lower: level}
}

// coloradoEvening is CAIC's forecast of 2026-12-31 as avalanche.org had it: published at 16:30 in Denver for
// January 1, and in force until 16:30 that day.
func coloradoEvening() *AvalancheForecast {
	return &AvalancheForecast{Center: AvalancheCenter{Id: "CAIC"}, Kind: KindForecast, Source: Source{Name: AvalancheOrgName},
		PublishedTime: utc(12, 31, 23, 30), ExpiresTime: utc(1, 1, 23, 30),
		DangerRatings: []DangerRating{bands("current", DangerModerate), bands("tomorrow", DangerLow)}}
}

// wyomingMorning is BTAC's of the same day: published at 06:51 in Denver, in force until midnight.
func wyomingMorning() *AvalancheForecast {
	f := coloradoEvening()
	f.Center.Id, f.PublishedTime, f.ExpiresTime = "BTAC", utc(12, 31, 13, 51), utc(1, 1, 7, 0)
	f.DangerRatings = []DangerRating{bands("current", DangerHigh), bands("tomorrow", DangerConsiderable)}
	return f
}

// savedColorado is December 31 in the forecast CAIC replaced.
func savedColorado() *SavedDay {
	d := bands("", DangerConsiderable)
	d.Date = "2026-12-31"
	return &SavedDay{Danger: d, ExpiresAt: utc(12, 31, 23, 30)}
}

func TestKeepToday_GivenAnEvening_ThenTodaysDangerUntilMidnightInTheAreasZone(t *testing.T) {
	const none = DangerNone
	canada := coloradoEvening()
	canada.Source.Name, canada.TimeZone = AvalancheCanadaName, "America/Creston"
	canada.DangerRatings = []DangerRating{{ValidDay: "tomorrow", Date: "2027-01-01", Upper: DangerLow, Middle: DangerLow, Lower: DangerLow}}
	expired := coloradoEvening()
	expired.Expired = true
	linkOnly := coloradoEvening()
	linkOnly.LinkOnly, linkOnly.DangerRatings = true, nil
	// A morning forecast, in force until the next morning, that a new one replaced at 16:30.
	replaced := savedColorado()
	replaced.ExpiresAt = utc(1, 1, 14, 0)
	for _, tc := range []struct {
		name            string
		f               *AvalancheForecast
		saved           fakeSaved
		now             time.Time
		zone            string
		today, tomorrow DangerLevel
		asked           string
		ended           bool
	}{
		{"Colorado at 18:15", coloradoEvening(), fakeSaved{day: savedColorado()}, utc(1, 1, 1, 15), "America/Denver", DangerConsiderable, DangerModerate, "US 2026-12-31T00:00:00-07:00", true},
		{"Colorado at 23:59", coloradoEvening(), fakeSaved{day: savedColorado()}, utc(1, 1, 6, 59), "America/Denver", DangerConsiderable, DangerModerate, "US 2026-12-31T00:00:00-07:00", true},
		{"Colorado after midnight", coloradoEvening(), fakeSaved{day: savedColorado()}, utc(1, 1, 7, 1), "America/Denver", DangerModerate, DangerLow, "", false},
		{"Wyoming at 18:15, already January 1 in UTC", wyomingMorning(), fakeSaved{day: savedColorado()}, utc(1, 1, 1, 15), "America/Denver", DangerHigh, DangerConsiderable, "", false},
		{"a forecast replaced before its end", coloradoEvening(), fakeSaved{day: replaced}, utc(1, 1, 1, 15), "America/Denver", DangerConsiderable, DangerModerate, "US 2026-12-31T00:00:00-07:00", true},
		{"Canada, in the forecast's own zone", canada, fakeSaved{day: savedColorado()}, utc(1, 1, 1, 15), "", DangerConsiderable, DangerLow, "CA 2026-12-31T00:00:00-07:00", true},
		{"none saved", coloradoEvening(), fakeSaved{}, utc(1, 1, 1, 15), "America/Denver", none, DangerModerate, "US 2026-12-31T00:00:00-07:00", false},
		{"the saved ones can't be read", coloradoEvening(), fakeSaved{err: errors.New("firestore down")}, utc(1, 1, 1, 15), "America/Denver", none, DangerModerate, "US 2026-12-31T00:00:00-07:00", false},
		{"an expired forecast", expired, fakeSaved{day: savedColorado()}, utc(1, 1, 1, 15), "America/Denver", none, none, "", false},
		{"a link-only forecast", linkOnly, fakeSaved{day: savedColorado()}, utc(1, 1, 1, 15), "America/Denver", none, none, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := KeepToday(fixedForecast{tc.f}, &tc.saved, fixedZone(tc.zone), slog.New(slog.DiscardHandler), func() time.Time { return tc.now })
			f, err := s.GetForecast(39, -106)
			if err != nil {
				t.Fatal(err)
			}
			zone := tc.zone
			if f.TimeZone != "" {
				zone = f.TimeZone
			}
			g := Glance(f.OnDay(tc.now, zone), nil)
			if g.Today.Highest() != tc.today || g.Tomorrow.Highest() != tc.tomorrow || g.RowDanger() != max(tc.today, tc.tomorrow) {
				t.Errorf("today %v, tomorrow %v; want %v, %v", g.Today.Highest(), g.Tomorrow.Highest(), tc.today, tc.tomorrow)
			}
			asked := ""
			if len(tc.saved.asked) > 0 {
				asked = tc.saved.asked[0]
			}
			if asked != tc.asked || asked != "" && !tc.saved.replacedAt.Equal(tc.f.PublishedTime) {
				t.Errorf("asked the saved forecasts for %q before %v, want %q before %v", asked, tc.saved.replacedAt, tc.asked, tc.f.PublishedTime)
			}
			if (g.EndedToday != nil) != tc.ended {
				t.Fatalf("ended = %+v, want one: %v", g.EndedToday, tc.ended)
			}
			if !tc.ended {
				return
			}
			if !g.EndedToday.EndedAt.Equal(utc(12, 31, 23, 30)) || !g.EndedToday.Until.Equal(utc(1, 1, 7, 0)) || g.ValidDay != "today" || g.Level != tc.today {
				t.Errorf("ended = %+v, %s %v; want 16:30, until midnight, as today's level", g.EndedToday, g.ValidDay, g.Level)
			}
			// Good snow stays off on such an evening (MEDI-636).
			if today, _ := g.KnownDanger("2026-12-31", "America/Denver"); today != none {
				t.Errorf("known danger today = %v, want none", today)
			}
			// A copy read before midnight and used after it.
			if late := Glance(f.OnDay(utc(1, 1, 7, 0), zone), nil); late.EndedToday != nil || late.Today.Highest() == DangerConsiderable {
				t.Errorf("after midnight: %+v", late)
			}
		})
	}
}

func TestKeepToday_GivenNoForecastOrNoTimeZone_ThenTheServicesOwnAnswer(t *testing.T) {
	saved := &fakeSaved{day: savedColorado()}
	now := func() time.Time { return utc(1, 1, 1, 15) }
	if _, err := KeepToday(fixedForecast{}, saved, fixedZone("America/Denver"), slog.New(slog.DiscardHandler), now).GetForecast(39, -106); !errors.Is(err, ErrNoZone) {
		t.Errorf("err = %v, want ErrNoZone", err)
	}
	f, err := KeepToday(fixedForecast{coloradoEvening()}, saved, fixedZone(""), slog.New(slog.DiscardHandler), now).GetForecast(39, -106)
	if err != nil || f.EndedToday != nil || len(saved.asked) != 0 {
		t.Errorf("without a time zone: %+v, %v, asked %v", f, err, saved.asked)
	}
}
