package alertcheck

import (
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/avalanche"
)

var denver = mustZone("America/Denver")

func mustZone(name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return zone
}

// at is a time on 2026-12-30 in Denver.
func at(hour, minute int) time.Time { return time.Date(2026, 12, 30, hour, minute, 0, 0, denver) }

func rating(day string, upper, middle, lower avalanche.DangerLevel) avalanche.DangerRating {
	return avalanche.DangerRating{ValidDay: day, Upper: upper, Middle: middle, Lower: lower}
}

// forecast is a US center's morning forecast for 2026-12-30, expiring the next morning.
func forecast(today, tomorrow avalanche.DangerLevel) *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{
		Center: avalanche.AvalancheCenter{Id: "CAIC", Name: "Colorado Avalanche Information Center"}, Kind: avalanche.KindForecast,
		PublishedTime: at(6, 30), ExpiresTime: at(6, 30).AddDate(0, 0, 1),
		DangerRatings: []avalanche.DangerRating{rating("current", today, today, 1), rating("tomorrow", tomorrow, tomorrow, 1)},
	}
}

// choose is every alert off but those given.
func choose(on map[alerts.Type]alerts.Choice) alerts.Choices {
	out := alerts.Choices{}
	for t := range (alerts.Changes{}).Choices() {
		out[t] = on[t]
	}
	return out
}

func dangerFrom(level int) alerts.Choices {
	return choose(map[alerts.Type]alerts.Choice{alerts.Danger: {Phone: true, Level: level}})
}

func TestQuiet_GivenTheAreasOwnClock_ThenFrom21To6(t *testing.T) {
	for _, c := range []struct {
		now   time.Time
		zone  string
		quiet bool
	}{
		{at(20, 59), "America/Denver", false}, {at(21, 0), "America/Denver", true}, {at(0, 0), "America/Denver", true},
		{at(5, 59), "America/Denver", true}, {at(6, 0), "America/Denver", false},
		{at(6, 30), "America/Los_Angeles", true}, {at(7, 0), "America/Los_Angeles", false},
	} {
		if got := Quiet(c.now, mustZone(c.zone)); got != c.quiet {
			t.Errorf("%s in %s: quiet = %v", c.now, c.zone, got)
		}
	}
}

func TestDue_Danger(t *testing.T) {
	earlySeason := forecast(0, 0)
	for i := range earlySeason.DangerRatings {
		d := &earlySeason.DangerRatings[i]
		early := avalanche.BandDetail{State: avalanche.StateEarlySeason}
		d.Upper, d.Middle, d.Lower = 4, 4, 4
		d.UpperDetail, d.MiddleDetail, d.LowerDetail = early, early, early
	}
	expired := forecast(5, 5)
	expired.Expired, expired.DangerRatings = true, nil
	// Read while in force, asked about after it expired.
	justExpired := forecast(5, 5)
	justExpired.ExpiresTime = at(8, 0)
	dated := forecast(0, 0)
	dated.DangerRatings = []avalanche.DangerRating{{ValidDay: "later", Date: "2027-01-01", Upper: 5, Middle: 5, Lower: 5}}
	linkOnly := forecast(0, 0)
	linkOnly.LinkOnly, linkOnly.OverallDanger, linkOnly.DangerRatings = true, 4, nil

	for name, c := range map[string]struct {
		f     *avalanche.AvalancheForecast
		level int
		id    string // "" for no alert
		text  string
	}{
		"today at the level":        {forecast(4, 2), 4, "2026-12-30/4", "Avalanche danger today 4 High, tomorrow 2 Moderate."},
		"tomorrow above the level":  {forecast(3, 5), 4, "2026-12-30/5", "Avalanche danger today 3 Considerable, tomorrow 5 Extreme."},
		"only tomorrow is rated":    {forecast(0, 3), 3, "2026-12-30/3", "Avalanche danger today 1 Low, tomorrow 3 Considerable."},
		"both under the level":      {forecast(3, 3), 4, "", ""},
		"no rating":                 {&avalanche.AvalancheForecast{Kind: avalanche.KindForecast, PublishedTime: at(6, 0), ExpiresTime: at(18, 0), DangerRatings: []avalanche.DangerRating{rating("current", 0, 0, 0)}}, 3, "", ""},
		"early season":              {earlySeason, 3, "", ""},
		"expired":                   {expired, 3, "", ""},
		"expired since it was read": {justExpired, 3, "", ""},
		"a day after tomorrow":      {dated, 3, "", ""},
		"only a map rating":         {linkOnly, 3, "", ""},
		"could not be read":         {nil, 3, "", ""},
	} {
		got := Due(dangerFrom(c.level), c.f, at(9, 0), denver)
		if c.id == "" {
			if len(got) != 0 {
				t.Errorf("%s: %+v, want no alert", name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].ID != c.id || got[0].Text != c.text {
			t.Errorf("%s: %+v, want %s %q", name, got, c.id, c.text)
		}
	}
	if got := Due(choose(nil), forecast(5, 5), at(9, 0), denver); len(got) != 0 {
		t.Errorf("with every alert off: %+v", got)
	}
	if got := Due(dangerFrom(3), forecast(3, 3), at(9, 0), denver); !slices.Equal(got[0].ToldBy, []string{"2026-12-30/4", "2026-12-30/5"}) {
		t.Errorf("the higher levels are %v", got[0].ToldBy)
	}
}

func TestDue_GivenAnUndatedForecastTheNextMorning_ThenItsTomorrowIsToday(t *testing.T) {
	f := forecast(5, 3)
	got := Due(dangerFrom(3), f, at(6, 10).AddDate(0, 0, 1), denver)
	if len(got) != 1 || got[0].ID != "2026-12-31/3" || got[0].Text != "Avalanche danger today 3 Considerable." {
		t.Errorf("%+v: yesterday's 5 must not be told as today's", got)
	}
}

// At 18:15 Colorado's forecast, published at 16:30, is for the next day: today's danger is the ended one's.
func TestDue_GivenTheEvening_ThenTodaysDangerIsTheOneThatEnded(t *testing.T) {
	evening := func(ended *avalanche.EndedToday) *avalanche.AvalancheForecast {
		f := forecast(2, 1)
		f.PublishedTime, f.ExpiresTime, f.EndedToday = at(16, 30), at(16, 30).AddDate(0, 0, 1), ended
		return f
	}
	ended := &avalanche.EndedToday{Danger: rating("current", 4, 3, 2), EndedAt: at(16, 30), Until: at(24, 0)}
	for _, c := range []struct {
		name     string
		f        *avalanche.AvalancheForecast
		now      time.Time
		id, text string
	}{
		{"saved", evening(ended), at(18, 15), "2026-12-30/4", "Avalanche danger today 4 High (from the forecast that ended at 4:30 PM), tomorrow 2 Moderate."},
		{"none saved", evening(nil), at(18, 15), "2026-12-30/2", "Avalanche danger tomorrow 2 Moderate."},
		{"after midnight", evening(ended), at(24, 5), "2026-12-31/2", "Avalanche danger today 2 Moderate, tomorrow 1 Low."},
		{"a morning forecast", forecast(3, 2), at(18, 15), "2026-12-30/3", "Avalanche danger today 3 Considerable, tomorrow 2 Moderate."},
	} {
		if got := Due(dangerFrom(2), c.f, c.now, denver); len(got) != 1 || got[0].ID != c.id || got[0].Text != c.text {
			t.Errorf("%s: %+v, want %s %q", c.name, got, c.id, c.text)
		}
	}
}

func TestDue_Warning(t *testing.T) {
	on := choose(map[alerts.Type]alerts.Choice{alerts.AvalancheWarning: {Email: true}})
	ids := func(notices ...avalanche.Notice) string {
		f := forecast(1, 1)
		f.Notices = notices
		f.Expired = true // a US warning can outlast the forecast
		var out []string
		for _, e := range Due(on, f, at(9, 0), denver) {
			out = append(out, e.ID)
		}
		return strings.Join(out, " ")
	}
	warning := func(id, content string) avalanche.Notice {
		return avalanche.Notice{Kind: avalanche.NoticeWarning, ID: id, Content: content}
	}
	if got := ids(warning("7", "a")); got != "id/7" || got != ids(warning("7", "a, corrected")) {
		t.Errorf("a warning with an ID is %q", got)
	}
	if a, b := ids(warning("", "a")), ids(warning("", "b")); !strings.HasPrefix(a, "text/") || a == b {
		t.Errorf("warnings with no ID are %q and %q", a, b)
	}
	if got := ids(warning("", "")); got != "day/2026-12-30" {
		t.Errorf("a warning that could not be read is %q", got)
	}
	if got := ids(avalanche.Notice{Kind: avalanche.NoticeWatch, ID: "8"}, avalanche.Notice{Kind: avalanche.NoticeInfo, Content: "x"}); got != "" {
		t.Errorf("a watch or a note gave %q", got)
	}
}

func TestDue_NewForecast(t *testing.T) {
	on := choose(map[alerts.Type]alerts.Choice{alerts.NewForecast: {Email: true}})
	f := forecast(1, 1)
	got := Due(on, f, at(9, 0), denver)
	if len(got) != 1 || got[0].ID != "2026-12-30T13:30:00Z" || got[0].Text != "New avalanche forecast, published Wed Dec 30, 6:30 AM MST." {
		t.Fatalf("%+v", got)
	}
	for name, change := range map[string]func(*avalanche.AvalancheForecast){
		"expired":         func(f *avalanche.AvalancheForecast) { f.Expired = true },
		"a summary":       func(f *avalanche.AvalancheForecast) { f.Kind = avalanche.KindSummary },
		"no publish time": func(f *avalanche.AvalancheForecast) { f.PublishedTime = time.Time{} },
	} {
		f := forecast(1, 1)
		change(f)
		if got := Due(on, f, at(9, 0), denver); len(got) != 0 {
			t.Errorf("%s: %+v, want nothing", name, got)
		}
	}
}

func TestMorningText(t *testing.T) {
	got := morningText([]morningArea{
		{name: "Red Mountain Pass", today: 3, snow: &SnowRange{LowIn: 1.6, HighIn: 9.4}},
		{name: "Berthoud Pass", today: 2, snow: &SnowRange{HighIn: 0.4}},
		{name: "Alta", snow: &SnowRange{LowIn: 2.6, HighIn: 3.2}},
		{name: "Jackson", unread: true}, {name: "Rogers Pass", notOut: true},
	})
	want := "Red Mountain Pass 3 Considerable, 2 to 9 in. Berthoud Pass 2 Moderate. Alta: no danger rating today, 3 in. " +
		"Jackson: avalanche forecast could not be read. Rogers Pass: avalanche forecast not out yet."
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	long := make([]morningArea, 25)
	for i := range long {
		long[i] = morningArea{name: strings.Repeat("&", 60), today: 3}
	}
	if got := morningText(long); !strings.HasSuffix(got, "more in Medi.") || strings.Count(got, "Considerable") >= 25 {
		t.Errorf("a long summary is not cut: %d bytes", len(got))
	}
}
