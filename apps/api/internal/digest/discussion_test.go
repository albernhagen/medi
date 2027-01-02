package digest

import (
	"strings"
	"testing"
	"time"
)

// Quiet areas, Canadian blocks and the links that replace the full text (MEDI-472).

func disc(office, text string) *Discussion {
	return &Discussion{OfficeID: office, TimeZone: "America/Denver", Text: text,
		IssuedAt: time.Date(2026, 12, 27, 13, 5, 0, 0, time.UTC)}
}

// quietForecast meets the quiet-area rule: no warning or alert, danger 2 at most, and 0.8 inches at
// the top of the model range for the next 3 days.
func quietForecast() Forecast {
	fc := redMountainForecast()
	fc.Avalanche.Bands = []Band{{Name: "Above treeline", Level: 2}, {Name: "Near treeline", Level: 1}, {Name: "Below treeline", Level: 1}}
	fc.Outlook = &Outlook{Snow24h: snowSpan(0.1, 0, 0.1, 0.2), Snow3d: snowSpan(0.4, 0.2, 0.6, 0.8), Snow7d: snowSpan(0.5, 0.2, 0.7, 0.9)}
	fc.DangerToday, fc.DangerTomorrow = 2, 1
	return fc
}

func TestIsQuietFollowsTheRule(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Forecast)
		want   bool
	}{
		"quiet":                    {func(*Forecast) {}, true},
		"danger 3 in one band":     {func(f *Forecast) { f.Avalanche.Bands[2].Level = 3 }, false},
		"no rating in one band":    {func(f *Forecast) { f.Avalanche.Bands[0].Level = 0 }, true},
		"no bands":                 {func(f *Forecast) { f.Avalanche.Bands = nil }, true},
		"no current rating":        {func(f *Forecast) { f.Avalanche.Note = "Off-season."; f.Avalanche.Bands[0].Level = 4 }, true},
		"a warning":                {func(f *Forecast) { f.Warning = true }, false},
		"an avalanche watch":       {func(f *Forecast) { f.Avalanche.Notices = []string{"Avalanche watch"} }, false},
		"an alert":                 {func(f *Forecast) { f.Alerts = []Alert{{Type: "statement", Name: "special weather statement"}} }, false},
		"alerts could not be read": {func(f *Forecast) { f.AlertsNote = "Medi could not read the alerts." }, false},
		// The rule reads the highest model, not the average or likely range the table shows (MEDI-638).
		"highest model 1 inch in 3 days":    {func(f *Forecast) { f.Outlook.Snow3d = snowSpan(0.2, 0, 0.3, 1) }, false},
		"highest model 0.99 inch in 3 days": {func(f *Forecast) { f.Outlook.Snow3d = snowSpan(0.98, 0.98, 0.99, 0.99) }, true},
		"danger 4 tomorrow only":            {func(f *Forecast) { f.DangerTomorrow = 4 }, true},
		"no 3-day snow":                     {func(f *Forecast) { f.Outlook.Snow3d = nil }, false},
		"no outlook":                        {func(f *Forecast) { f.Outlook = nil }, false},
		"forecast failed":                   {func(f *Forecast) { f.Failed = true }, false},
		"an avalanche reported nearby":      {func(f *Forecast) { f.Reported = &Reported{Avalanches: 1} }, false},
		"avalanche forecast not out":        {func(f *Forecast) { f.NotOut = true }, false},
	} {
		fc := quietForecast()
		c.change(&fc)
		if got := isQuiet(fc); got != c.want {
			t.Errorf("%s: isQuiet = %v, want %v", name, got, c.want)
		}
	}
}

func TestComposeGivenAQuietAreaThenItHasARowAndANameInTheQuietLineButNoBlock(t *testing.T) {
	red := redMountainForecast()
	red.Outlook = outlook(12)
	msg := compose(t, AreaForecast{redMountain, red}, AreaForecast{Area{Name: "Alta"}, quietForecast()},
		AreaForecast{Area{Name: "Brighton"}, quietForecast()})
	rows := tableRows(t, msg.HTML)
	if len(rows) != 4 || !strings.HasPrefix(rows[1][0], "Alta Today 2 Moderate") || rows[1][2] != "0.4″ 0.2–0.6″" {
		t.Fatalf("rows %q, want a row for each quiet area", rows)
	}
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		if n := strings.Count(part, "Avalanche danger today"); n != 1 {
			t.Errorf("%s part: %d blocks, want 1", name, n)
		}
		inOrder(t, name, part, "Red Mountain Pass", "Weather", "Quiet today: Alta, Brighton.", quietRule)
		if strings.Count(part, "Alta") != 2 {
			t.Errorf("%s part: want Alta in its row and the quiet line only:\n%s", name, part)
		}
		// The quiet rows show Open-Meteo's snow, so the credit stays.
		if !strings.Contains(part, "Weather data by Open-Meteo.com") {
			t.Errorf("%s part lost the Open-Meteo credit", name)
		}
	}
	// With no portal address a quiet area's name links to the quiet line, a busy one's to its block.
	if !strings.Contains(msg.HTML, `href="#rest"`) || !strings.Contains(msg.HTML, `id="rest"`) || !strings.Contains(msg.HTML, `href="#area-1"`) {
		t.Error("the table's in-page links are wrong")
	}
	// No quiet areas, no quiet line.
	if one := compose(t, AreaForecast{redMountain, red}); strings.Contains(one.Body, "Quiet today") || strings.Contains(one.HTML, "Quiet today") {
		t.Error("a quiet line with no quiet area")
	}
}

// whistler is a Canadian area: Avalanche Canada's highlights as the bottom line, Environment Canada's
// town forecast and alerts.
var whistler = Area{Name: "Whistler", PortalURL: "https://medi.example/forecast?latitude=50.1&longitude=-122.9"}

func whistlerForecast() Forecast {
	return Forecast{
		Avalanche: Avalanche{Center: "Avalanche Canada", Zone: "Sea To Sky", URL: "https://avalanche.ca/forecasts/sea-to-sky",
			Bands:       []Band{{Name: "Alpine", Level: 3}, {Name: "Treeline", Level: 2}, {Name: "Below treeline", Level: 1}},
			KeyMessages: strings.Repeat("Wind slabs are building in the alpine. ", 12) + "Highlights end here.",
			TimeZone:    "America/Vancouver"},
		Town: &TownForecast{Town: "Whistler", DistanceKm: 4, Periods: []TownPeriod{{Name: "Tonight", Text: "Snow. Low minus 5."}}},
		Alerts: []Alert{{Type: "warning", Name: "snowfall warning", Text: "20 cm of snow expected."},
			{Type: "statement", Name: "special weather statement", Text: "Heavy snow at times."}},
		Outlook: &Outlook{Snow3d: snowSpan(0.1, 0, 0.1, 0.2)},
		Weather: []WeatherDay{{Date: "2026-12-27", Today: true, SnowLowIn: f(0), SnowHighIn: f(0)}},
	}
}

func TestComposeGivenACanadianAreaThenItsBlockUsesTheHighlightsAlertTitlesAndTheSameLinks(t *testing.T) {
	msg := compose(t, AreaForecast{whistler, whistlerForecast()})
	html, hrefs := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "Avalanche danger today", "3 Considerable, alpine", "Bottom line", "Wind slabs are building",
			cutLine, "Full forecast at Avalanche Canada", "Avalanche forecast in Medi", "Weather",
			"Alerts", "Warning: snowfall warning; Statement: special weather statement", "Town forecast and alerts in Medi", "Open in Medi",
			ecccCredit)
		for _, gone := range []string{"Highlights end here.", "20 cm of snow expected.", "Snow. Low minus 5.", "Town forecast for Whistler"} {
			if strings.Contains(part, gone) {
				t.Errorf("%s part: %q shows", name, gone)
			}
		}
	}
	for _, want := range []string{whistler.PortalURL + "#avalanche", whistler.PortalURL + "#discussion", "https://avalanche.ca/forecasts/sea-to-sky"} {
		if !strings.Contains(strings.Join(hrefs, " "), want) || !strings.Contains(msg.Body, want) {
			t.Errorf("a part has no link to %s", want)
		}
	}
	// The same quiet rule: with no alert and low danger and snow, a Canadian area gets no block.
	quiet := whistlerForecast()
	quiet.Alerts = nil
	quiet.Avalanche.Bands[0].Level = 2
	msg = compose(t, AreaForecast{whistler, quiet})
	if !strings.Contains(msg.Body, "Quiet today: Whistler.") || strings.Contains(msg.Body, "Avalanche danger today") {
		t.Errorf("a quiet Canadian area got a block:\n%s", msg.Body)
	}
}

// Each link names the office that wrote its area's discussion (MEDI-882): by its code when the name isn't
// known, and not at all when the discussion could not be read.
func TestComposeGivenUSAreasThenEachDiscussionLinkNamesItsOffice(t *testing.T) {
	pass := redMountain
	pass.PortalURL = "https://medi.example/forecast?latitude=37.9&longitude=-107.71"
	areas := []AreaForecast{{vail, redMountainForecast()}, {pass, redMountainForecast()}, {whistler, redMountainForecast()}}
	areas[0].Forecast.Discussion = disc("BOU", "Snow tonight.")
	areas[0].Forecast.Discussion.OfficeName = "Denver/Boulder"
	areas[1].Forecast.Discussion = disc("GJT", "Snow tonight.")
	areas[2].Forecast.DiscussionNote = "No forecast discussion could be read for this area."
	msg := compose(t, areas...)
	html := strings.ReplaceAll(msg.HTML, "&amp;", "&")
	for i, words := range []string{"NWS Denver/Boulder forecast discussion in Medi", "NWS GJT forecast discussion in Medi", "Forecast discussion in Medi"} {
		url := areas[i].Area.PortalURL + "#discussion"
		if !strings.Contains(msg.Body, "\n"+words+"\n"+url) {
			t.Errorf("text part: want %q above %s:\n%s", words, url, msg.Body)
		}
		if !strings.Contains(html, `href="`+url+`" style="color:#1747B5">`+words+"</a>") {
			t.Errorf("html part: want a link %q to %s", words, url)
		}
	}
	if strings.Contains(msg.Body, "Snow tonight.") {
		t.Errorf("the email quotes the discussion:\n%s", msg.Body)
	}
}

// NWS warnings are in the public domain and are not on the US forecast page, so they change neither the
// link's words nor the footer's credit.
func TestComposeGivenAUSAreaWithAWarningThenItShowsWithNoEnvironmentCanadaWords(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", "Snow tonight.")
	fc.Alerts = []Alert{{Type: "warning", Name: "Winter Storm Warning", Text: "12 to 24 inches."}}
	msg := compose(t, AreaForecast{vail, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "Alerts", "Warning: Winter Storm Warning", "NWS GJT forecast discussion in Medi")
		if strings.Contains(part, ecccCredit) || strings.Contains(part, "Town forecast") {
			t.Errorf("%s part credits Environment Canada for an NWS warning", name)
		}
	}
	if rows := tableRows(t, msg.HTML); len(rows) != 2 || !strings.HasSuffix(rows[1][0], "Warning") {
		t.Errorf("rows %q, want a warning", rows)
	}
}

// A Canadian area past the size cap keeps only its row, whose Warning comes from Environment Canada's
// alerts, so the footer still credits Environment Canada.
func TestRenderGivenACanadianRowWithNoBlockThenTheFooterStillCreditsEnvironmentCanada(t *testing.T) {
	msg, err := render("owner@example.com", []AreaForecast{{whistler, whistlerForecast()}}, sentAt, 0, false, units{})
	if err != nil {
		t.Fatal(err)
	}
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		if !strings.Contains(part, "No room in this email for Whistler") || !strings.Contains(part, "Warning") {
			t.Fatalf("%s part: want Whistler's row with a warning and no block:\n%s", name, part)
		}
		if !strings.Contains(part, ecccCredit) {
			t.Errorf("%s part has no Environment Canada credit", name)
		}
	}
}
