package digest

import (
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
	fc.Discussion = disc("GJT", "A trough moves in\ntonight.\n\nSnow follows on Monday.")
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
			"Tonight", "Snow. Low minus 5.", "Warning: snowfall warning", "20 cm of snow expected.", "Expires Mon Dec 28, 7:00 AM MST"} {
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
