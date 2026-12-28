package digest

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func disc(office, text string) *Discussion {
	return &Discussion{OfficeID: office, TimeZone: "America/Denver", Text: text,
		IssuedAt: time.Date(2026, 12, 27, 13, 5, 0, 0, time.UTC)}
}

func TestComposeShowsTheFullDiscussionWithItsIssueTime(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", "A trough moves in\ntonight.\n\n&&\n\nSnow follows on Monday.\n\n$$")
	msg := compose(t, AreaForecast{Area: redMountain, Forecast: fc})
	for _, part := range []string{msg.Body, msg.HTML} {
		for _, want := range []string{"NWS GJT", "Issued Sun Dec 27, 6:05 AM MST", "A trough moves in tonight.", "Snow follows on Monday."} {
			if !strings.Contains(part, want) {
				t.Errorf("missing %q in:\n%s", want, part)
			}
		}
	}
}

func TestComposeGivenTwoAreasInOneOfficeThenTheDiscussionIsOnce(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", "Unique discussion words.")
	other := fc
	msg := compose(t,
		AreaForecast{Area: Area{Name: "Aspen"}, Forecast: fc},
		AreaForecast{Area: Area{Name: "Vail"}, Forecast: other})
	for _, part := range []string{msg.Body, msg.HTML} {
		if n := strings.Count(part, "Unique discussion words."); n != 1 {
			t.Errorf("discussion shown %d times, want 1", n)
		}
		if !strings.Contains(part, "Used for: Aspen, Vail") {
			t.Errorf("missing the shared areas line in:\n%s", part)
		}
	}
}

func TestComposeGivenTwoOfficesThenEachDiscussionShows(t *testing.T) {
	a, b := redMountainForecast(), redMountainForecast()
	a.Discussion = disc("GJT", "Grand Junction words.")
	b.Discussion = disc("SLC", "Salt Lake words.")
	msg := compose(t, AreaForecast{Area: Area{Name: "A"}, Forecast: a}, AreaForecast{Area: Area{Name: "B"}, Forecast: b})
	if !strings.Contains(msg.Body, "Grand Junction words.") || !strings.Contains(msg.Body, "Salt Lake words.") {
		t.Errorf("both discussions should show:\n%s", msg.Body)
	}
}

func TestComposeShowsCanadianTownForecastAndAlertsInsteadOfADiscussion(t *testing.T) {
	fc := Forecast{
		Avalanche: Avalanche{Note: "The center publishes this forecast on its own page.", TimeZone: "America/Denver"},
		Town: &TownForecast{Town: "Whistler", DistanceKm: 4, TimeZone: "America/Denver",
			IssuedAt: time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC),
			Periods:  []TownPeriod{{Name: "Tonight", Text: "Snow. Low minus 5."}}},
		Alerts: []Alert{{Type: "warning", Name: "snowfall warning", Text: "20 cm of snow expected.",
			ExpiresAt: time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC), TimeZone: "America/Denver"}},
	}
	msg := compose(t, AreaForecast{Area: Area{Name: "Whistler"}, Forecast: fc})
	for _, part := range []string{msg.Body, msg.HTML} {
		for _, want := range []string{"Town forecast for Whistler (4 km away)", "Issued Sun Dec 27, 7:00 AM MST",
			"Tonight", "Snow. Low minus 5.", "Warning: snowfall warning", "20 cm of snow expected.", "Data Source: Environment and Climate Change Canada", "Expires Mon Dec 28, 7:00 AM MST"} {
			if !strings.Contains(part, want) {
				t.Errorf("missing %q in:\n%s", want, part)
			}
		}
		if strings.Contains(part, "Area forecast discussion") {
			t.Errorf("a Canadian area must not show an NWS discussion")
		}
	}
}

func TestComposeEscapesDiscussionText(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", "<script>alert(1)</script>")
	msg := compose(t, AreaForecast{Area: redMountain, Forecast: fc})
	if strings.Contains(msg.HTML, "<script>") {
		t.Error("discussion text must be escaped in HTML")
	}
}

func TestComposeCutsAVeryLongDiscussionAndSaysSo(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", strings.Repeat("word ", MaxDiscussionRunes))
	msg := compose(t, AreaForecast{Area: redMountain, Forecast: fc})
	if !strings.Contains(msg.Body, "The discussion continues on the NWS site.") {
		t.Error("a cut discussion should say so")
	}
}

func TestComposeGivenABlankDiscussionThenANoteInTheArea(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", " \n ")
	msg := compose(t, AreaForecast{Area: redMountain, Forecast: fc})
	for _, part := range []string{msg.Body, msg.HTML} {
		if !strings.Contains(part, "The forecast discussion came without text.") || strings.Contains(part, "NWS GJT") {
			t.Errorf("want only the note:\n%s", part)
		}
	}
}

func TestComposeGivenCutAlertAndTownTextThenSaysWhereTheRestIs(t *testing.T) {
	msg := compose(t, AreaForecast{Area: Area{Name: "Whistler"}, Forecast: Forecast{
		Town:   &TownForecast{Town: "Whistler", Periods: []TownPeriod{{Name: "Tonight", Text: "Snow."}}, Cut: true},
		Alerts: []Alert{{Type: "warning", Name: "snowfall warning", Text: strings.Repeat("snow ", MaxAlertRunes)}},
	}})
	for _, part := range []string{msg.Body, msg.HTML} {
		for _, want := range []string{"Some alert text is left out here.", "The town forecast continues at weather.gc.ca."} {
			if !strings.Contains(part, want) {
				t.Errorf("missing %q", want)
			}
		}
	}
}

// 25 areas is the most one person can save (areas.MaxAreas); 6 alerts and 6 periods are the bundle's caps.
func TestComposeKeepsTheLargestDigestInsideTheMailersLimitWithEveryAlertTitle(t *testing.T) {
	canada := longForecast()
	canada.Town = &TownForecast{Town: "Whistler", DistanceKm: 4}
	for i := range 6 {
		canada.Town.Periods = append(canada.Town.Periods, TownPeriod{Name: "Tonight", Text: strings.Repeat("snow ", 200)})
		canada.Alerts = append(canada.Alerts, Alert{Type: "warning", Name: "snowfall warning " + strconv.Itoa(i), Text: strings.Repeat("snow ", 400),
			ExpiresAt: time.Date(2026, 12, 28, 14, 0, 0, 0, time.UTC)})
	}
	var ca, us []AreaForecast
	for i := range 25 {
		name := Area{Name: "Area " + strconv.Itoa(i)}
		ca = append(ca, AreaForecast{name, canada})
		fc := longForecast()
		fc.Discussion = disc("O"+strconv.Itoa(i), strings.Repeat("word ", MaxDiscussionRunes/5))
		us = append(us, AreaForecast{name, fc})
	}
	for name, list := range map[string][]AreaForecast{"canada": ca, "us": us} {
		msg := compose(t, list...)
		t.Logf("%s: HTML %d bytes, text %d bytes", name, len(msg.HTML), len(msg.Body))
		// The mailers refuse a body over 192 KB (smtpmail.MaxBodyBytes, resendmail.MaxBodyBytes).
		if n := len(msg.HTML) + len(msg.Body); n > 192<<10 {
			t.Errorf("%s: both parts are %d bytes, over the mailers' 192 KB", name, n)
		}
		if name == "canada" && strings.Count(msg.Body, "Warning: snowfall warning ") != 25*6 {
			t.Error("an alert title was dropped")
		}
	}
}

func TestComposeGivenOneAreaThenKeepsTheWholeDiscussionBesideALongForecast(t *testing.T) {
	fc := longForecast()
	fc.Discussion = disc("GJT", strings.Repeat("word ", 1600)+"last words")
	if msg := compose(t, AreaForecast{redMountain, fc}); !strings.Contains(msg.HTML, "last words") {
		t.Error("an 8,000 character discussion was cut in a one-area digest")
	}
}
