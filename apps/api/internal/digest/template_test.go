package digest

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

func f(v float64) *float64 { return &v }

// redMountain is the example area Andy asked for (MEDI-174): Red Mountain Pass, Colorado, in CAIC's
// zone 2660. The forecast values are made up for the test.
var redMountain = Area{Name: "Red Mountain Pass", PlaceName: "Ouray County, Colorado", Latitude: 37.8989, Longitude: -107.7128}

func redMountainForecast() Forecast {
	return Forecast{
		Avalanche: Avalanche{
			Center: "CAIC",
			Zone:   "Northern San Juan",
			URL:    "https://avalanche.state.co.us/",
			Bands: []Band{
				{Name: "Above treeline", Level: 3},
				{Name: "Near treeline", Level: 3},
				{Name: "Below treeline", Level: 2},
			},
			KeyMessages: "Wind-drifted snow is building fresh slabs on easterly slopes.\n\nAvoid steep slopes below ridgelines.",
			PublishedAt: time.Date(2026, 12, 27, 0, 30, 0, 0, time.UTC),
			ExpiresAt:   time.Date(2026, 12, 27, 23, 0, 0, 0, time.UTC),
			TimeZone:    "America/Denver",
			Full: &FullForecast{
				Days: []DangerDay{
					{Label: "Sun Dec 27", Bands: []Band{{Name: "Above treeline", Level: 3}, {Name: "Near treeline", Level: 3}, {Name: "Below treeline", Level: 2}}},
					{Label: "Mon Dec 28", Bands: []Band{{Name: "Above treeline", Level: 4}, {Name: "Near treeline", Level: 3}, {Name: "Below treeline"}}},
				},
				Sections: []TextSection{
					{Heading: "Bottom line", Body: "Wind-drifted snow is building fresh slabs on easterly slopes.\n\nAvoid steep slopes below ridgelines."},
					{Heading: "Problem 1: Wind Slab", Body: "Likelihood: Likely.\nSize: 1 to 2.\nWhere: NE, above treeline; E, near treeline.\nStrong west wind moved new snow onto lee slopes."},
					{Heading: "Forecast discussion", Body: "A storm on Christmas left 10 inches at Red Mountain Pass."},
				},
				RegionalDiscussionURL: "https://avalanche.state.co.us/",
			},
		},
		Summary: "Snow arrives tonight, but models disagree: 2 to 9 inches by Monday.",
		Weather: []WeatherDay{
			{Date: "2026-12-27", Today: true, SnowLowIn: f(0), SnowHighIn: f(0), GustLowMph: f(18), GustHighMph: f(31), WindFrom: "SW"},
			{Date: "2026-12-28", SnowLowIn: f(2.04), SnowHighIn: f(8.96), GustLowMph: f(35.4), GustHighMph: f(52.2), WindFrom: "W"},
			{Date: "2026-12-29", SnowLowIn: f(0.5), SnowHighIn: f(1.2)},
		},
	}
}

func compose(t *testing.T, list ...AreaForecast) Message {
	t.Helper()
	msg, err := Compose("andy@example.com", list)
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

// blockTag ends a line of text; inline tags such as strong and a don't.
var blockTag = map[string]bool{"p": true, "div": true, "h1": true, "h2": true, "h3": true, "h4": true, "br": true, "li": true, "body": true,
	"table": true, "tr": true, "td": true, "th": true}

// visibleText is the HTML part's text with whitespace collapsed, and its link targets.
func visibleText(t *testing.T, doc string) (string, []string) {
	t.Helper()
	z := html.NewTokenizer(strings.NewReader(doc))
	var b strings.Builder
	var hrefs []string
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " "), hrefs
		case html.TextToken:
			if !inTitle {
				b.Write(z.Text())
			}
		case html.StartTagToken:
			name, hasAttr := z.TagName()
			inTitle = string(name) == "title"
			if blockTag[string(name)] {
				b.WriteByte(' ')
			}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				if string(k) == "href" {
					hrefs = append(hrefs, string(v))
				}
			}
		case html.EndTagToken:
			inTitle = false
			if name, _ := z.TagName(); blockTag[string(name)] {
				b.WriteByte(' ')
			}
		}
	}
}

func TestComposeGivesBothPartsTheSameContent(t *testing.T) {
	msg := compose(t, AreaForecast{redMountain, redMountainForecast()}, AreaForecast{berthoud, Forecast{Failed: true}})
	if msg.HTML == "" || msg.Body == "" {
		t.Fatal("a part is empty")
	}
	text, hrefs := visibleText(t, msg.HTML)
	lines := 0
	for _, line := range strings.Split(msg.Body, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		switch {
		case line == "" || strings.Trim(line, "-") == "":
			continue
		case strings.HasPrefix(line, "Danger today "):
			// An overview row: one line here, table cells in the HTML part (TestComposeOpensWithTheOverviewTable).
			continue
		case strings.HasPrefix(line, "https://"):
			found := false
			for _, h := range hrefs {
				found = found || h == line
			}
			if !found {
				t.Errorf("link %q is not in the HTML part", line)
			}
		// The plain-text part writes inches with a straight quote, the HTML part with ″.
		case !strings.Contains(text, line) && !strings.Contains(text, strings.ReplaceAll(line, `"`, inchMark)):
			t.Errorf("line %q is not in the HTML part:\n%s", line, text)
		}
		lines++
	}
	if lines < 20 {
		t.Fatalf("only %d lines checked:\n%s", lines, msg.Body)
	}
	// The other way round: each HTML paragraph's words are in the plain-text part.
	plain := strings.Join(strings.Fields(msg.Body), " ")
	for _, want := range []string{"3 Considerable, above treeline", "2 Moderate, below treeline", "Avoid steep slopes below ridgelines.",
		"Today: no snow, gusts 18 to 31 mph from SW", "Mon Dec 28: 2.0–9.0″ of snow, gusts 35 to 52 mph from W",
		"Tue Dec 29: 0.5–1.2″ of snow", "CAIC, Northern San Juan. Expires Sun Dec 27, 4:00 PM MST.", failedLine,
		"Weather data by Open-Meteo.com, CC BY 4.0"} {
		if !strings.Contains(plain, straightQuote(want)) || !strings.Contains(text, want) {
			t.Errorf("%q missing from a part", want)
		}
	}
}

// inOrder fails unless each of order is in part after the one before it.
func inOrder(t *testing.T, name, part string, order ...string) {
	t.Helper()
	last := -1
	for _, s := range order {
		i := strings.Index(part[last+1:], s)
		if i < 0 {
			t.Fatalf("%s part: %q missing after %d (order %v):\n%s", name, s, last, order, part)
		}
		last += 1 + i
	}
}

func TestComposePutsDangerAndBottomLineBeforeSummaryAndWeather(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Problems = []Problem{{Name: "Wind Slab", Likelihood: "Likely", SizeMin: f(1), SizeMax: f(2)}}
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, overviewTitle, "Red Mountain Pass", "Red Mountain Pass", "Avalanche danger today", "3 Considerable", "Bottom line",
			"Wind-drifted snow", "Problems", "Wind Slab: likely, small to large (size 1 to 2)", "Summary", "Snow arrives tonight", "Weather", "Today:")
	}
}

func TestComposeLeavesOutAMissingSummary(t *testing.T) {
	fc := redMountainForecast()
	fc.Summary = ""
	msg := compose(t, AreaForecast{redMountain, fc})
	for name, part := range map[string]string{"text": msg.Body, "html": msg.HTML} {
		if strings.Contains(part, "Summary") || strings.Contains(part, summaryNote) {
			t.Errorf("%s part has a summary section:\n%s", name, part)
		}
		if !strings.Contains(part, "3 Considerable") || !strings.Contains(part, "Weather") {
			t.Errorf("%s part lost the danger or the weather", name)
		}
	}
}

func TestComposeShowsWhatChrisTomerSays(t *testing.T) {
	fc := redMountainForecast()
	fc.Video = &Video{Text: "Invented <b>snow</b> for the San Juans.", URL: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
		PublishedAt: time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC), TimeZone: "America/Denver"}
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, summaryNote, "What Chris Tomer says", "Invented <b>snow</b> for the San Juans.",
			"Summarized by AI from his video of Wed Dec 30.", "Watch it on YouTube", "Weather", "Today:")
	}
	if !strings.Contains(msg.HTML, `href="https://www.youtube.com/watch?v=aaaaaaaaaa1"`) || strings.Contains(msg.HTML, "<b>snow") {
		t.Error("the HTML part has no video link, or the summary's markup got through")
	}
	fc.Video = nil
	if msg := compose(t, AreaForecast{redMountain, fc}); strings.Contains(msg.HTML+msg.Body, "Tomer") {
		t.Error("the section shows without a summary")
	}
}

var pxWidth = regexp.MustCompile(`(?i)(?:^|[;\s])(min-width|width)\s*:\s*([0-9.]+)px`)

func TestComposeHasNoFixedWidthOver375px(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Bands = append(fc.Avalanche.Bands, Band{Name: "Glacier", Level: 5})
	msg := compose(t, AreaForecast{redMountain, fc}, AreaForecast{alta, Forecast{}})
	z := html.NewTokenizer(strings.NewReader(msg.HTML))
	checked := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		for hasAttr {
			var k, v []byte
			k, v, hasAttr = z.TagAttr()
			switch string(k) {
			case "width":
				n, err := strconv.ParseFloat(strings.TrimSuffix(string(v), "px"), 64)
				if err == nil && n > 375 {
					t.Errorf("<%s width=%q> is over 375 px", name, v)
				}
			case "style":
				for _, m := range pxWidth.FindAllStringSubmatch(string(v), -1) {
					checked++
					if n, _ := strconv.ParseFloat(m[2], 64); n > 375 {
						t.Errorf("<%s> has %s:%spx, over 375 px", name, m[1], m[2])
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no width found: the test is not looking at the template")
	}
}

func TestComposeSortsAndCleansAndEscapes(t *testing.T) {
	evil := Area{Name: "zeta\r\nBcc: x@evil.example <script>alert(1)</script>", Latitude: 1, Longitude: 2}
	fc := Forecast{Summary: "<b>bold</b>", Avalanche: Avalanche{URL: "javascript:alert(1)", KeyMessages: "a <img src=x>"}}
	msg := compose(t, AreaForecast{evil, fc}, AreaForecast{alta, Forecast{}})
	if msg.To != "andy@example.com" || msg.Subject != Subject {
		t.Fatalf("header fields %+v", msg)
	}
	if strings.Contains(msg.Body, "\r") || !strings.Contains(msg.Body, "zetaBcc: x@evil.example") {
		t.Fatalf("name not cleaned:\n%q", msg.Body)
	}
	if strings.Index(msg.Body, "Alta") > strings.Index(msg.Body, "zeta") {
		t.Fatal("areas not sorted by name")
	}
	for _, bad := range []string{"<script>", "<b>bold", "<img", "javascript:"} {
		if strings.Contains(msg.HTML, bad) {
			t.Errorf("HTML part has %q unescaped", bad)
		}
	}
	if !strings.Contains(msg.Body, "You have 2 saved areas in Medi.") {
		t.Fatalf("count missing:\n%s", msg.Body)
	}
	one := compose(t, AreaForecast{alta, Forecast{}})
	if !strings.Contains(one.Body, "You have 1 saved area in Medi.") || !strings.Contains(one.Body, "No avalanche danger rating for today.") {
		t.Fatalf("singular body:\n%s", one.Body)
	}
}

func TestComposeShowsANoteInsteadOfDangerWhenThereIsNoRating(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Note = "The avalanche forecast has expired."
	msg := compose(t, AreaForecast{redMountain, fc})
	if !strings.Contains(msg.Body, fc.Avalanche.Note) || strings.Contains(msg.Body, "Considerable") || strings.Contains(msg.HTML, "#FF9933") {
		t.Fatalf("want the note and no danger:\n%s", msg.Body)
	}
}

func TestComposeCutsLongKeyMessagesAndSaysSo(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.KeyMessages = strings.Repeat("word ", MaxKeyMessageRunes) + "\nsecond paragraph"
	msg := compose(t, AreaForecast{redMountain, fc})
	if !strings.Contains(msg.Body, "word…") || !strings.Contains(msg.Body, cutLine) || strings.Contains(msg.Body, "second paragraph") {
		t.Fatalf("key messages not cut:\n%s", msg.Body[:300])
	}
	if !strings.Contains(msg.Body, "Full forecast at CAIC") {
		t.Fatal("no link to the full forecast")
	}
}

func TestComposeAddsTheFullForecastAfterTheWeather(t *testing.T) {
	msg := compose(t, AreaForecast{redMountain, redMountainForecast()})
	html, hrefs := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": strings.Join(strings.Fields(msg.Body), " "), "html": html} {
		order := []string{"Weather", "Today:", "Full forecasts", "Full avalanche forecast",
			"Published Sat Dec 26, 5:30 PM MST. Expires Sun Dec 27, 4:00 PM MST.",
			"Danger by elevation", "Sun Dec 27", "Mon Dec 28", "4 High, above treeline", "No rating, below treeline",
			"Problem 1: Wind Slab", "Likelihood: Likely.", "Where: NE, above treeline; E, near treeline.",
			"Strong west wind moved new snow onto lee slopes.", "Forecast discussion", "A storm on Christmas",
			"Regional Discussion", "CAIC writes a longer Regional Discussion on its site.", "Regional Discussion at CAIC"}
		last := -1
		for _, s := range order {
			i := strings.Index(part[last+1:], s)
			if i < 0 {
				t.Fatalf("%s part: %q missing after %d (order %v):\n%s", name, s, last, order, part)
			}
			last += 1 + i
		}
		// The key messages were quoted whole in the short block, so the full text does not repeat them.
		_, full, _ := strings.Cut(part, "Full forecasts")
		if strings.Contains(full, "Bottom line") || strings.Count(part, "Avoid steep slopes below ridgelines.") != 1 {
			t.Errorf("%s part repeats the bottom line:\n%s", name, part)
		}
		if !strings.Contains(part, creditLine) {
			t.Errorf("%s part lacks the credit line", name)
		}
	}
	caic := 0
	for _, h := range hrefs {
		if h == "https://avalanche.state.co.us/" {
			caic++
		}
	}
	if caic != 2 {
		t.Fatalf("want links to the full forecast and the Regional Discussion, got hrefs %v", hrefs)
	}
}

func TestComposeRepeatsTheBottomLineWhenKeyMessagesWereCut(t *testing.T) {
	fc := redMountainForecast()
	long := strings.Repeat("word ", MaxKeyMessageRunes) + "end of the bottom line"
	fc.Avalanche.KeyMessages = long
	fc.Avalanche.Full.Sections[0].Body = long
	msg := compose(t, AreaForecast{redMountain, fc})
	_, full, _ := strings.Cut(msg.Body, "Full forecasts")
	if !strings.Contains(full, "Bottom line") || !strings.Contains(full, "end of the bottom line") {
		t.Fatalf("the full bottom line is missing:\n%s", msg.Body)
	}
}

func TestComposeLeavesOutTheFullForecastWithoutACurrentRating(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Note = "The avalanche forecast has expired and the center has not published a new one yet."
	msg := compose(t, AreaForecast{redMountain, fc})
	for name, part := range map[string]string{"text": msg.Body, "html": msg.HTML} {
		if strings.Contains(part, "Full avalanche forecast") || strings.Contains(part, "Wind Slab") || strings.Contains(part, "Published") {
			t.Errorf("%s part shows a forecast that is not current:\n%s", name, part)
		}
	}
}

func TestComposeEscapesScriptInTheFullForecast(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Full.Sections = append(fc.Avalanche.Full.Sections,
		TextSection{Heading: "<script>alert(1)</script>", Body: "before <script>alert(2)</script> after"})
	msg := compose(t, AreaForecast{redMountain, fc})
	if strings.Contains(strings.ToLower(msg.HTML), "<script") {
		t.Fatalf("HTML part has a script tag:\n%s", msg.HTML)
	}
}

func TestComposeCutsLongFullTextAndSaysSo(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Full.Sections = []TextSection{
		{Heading: "Forecast discussion", Body: strings.Repeat("word ", MaxFullTextRunes)},
		{Heading: "Message", Body: "never shown"},
	}
	msg := compose(t, AreaForecast{redMountain, fc})
	if !strings.Contains(msg.Body, "word…") || strings.Contains(msg.Body, "never shown") || strings.Count(msg.Body, cutLine) != 1 {
		t.Fatalf("full text not cut:\n%s", msg.Body[len(msg.Body)-800:])
	}
	fc = redMountainForecast()
	fc.Avalanche.Full.Cut = true
	if msg := compose(t, AreaForecast{redMountain, fc}); !strings.Contains(msg.Body, cutLine) {
		t.Fatal("a source text cut by the sanitizer does not say so")
	}
}

// longForecast fills every text a forecast can have to the bundle's limits (summary.MaxProblems and
// the rest), with characters the HTML part escapes, so the size test sees the worst case.
func longForecast() Forecast {
	fc := redMountainForecast()
	sentence := "Wind-drifted snow isn't bonding & slabs are 30\" deep on <steep> slopes; avoid them. "
	text := func(runes int) string {
		return strings.Repeat(sentence, runes/len(sentence)+1)[:runes]
	}
	fc.Avalanche.KeyMessages = text(4000)
	fc.Summary = text(600)
	var sections []TextSection
	for _, n := range []struct {
		heading string
		runes   int
		count   int
	}{{"Bottom line", 4000, 1}, {"Problem", 1500, 6}, {"Forecast discussion", 4000, 1}, {"Summary", 4000, 6}, {"Warning", 1500, 6}, {"Message", 4000, 1}} {
		for i := 0; i < n.count; i++ {
			sections = append(sections, TextSection{Heading: n.heading, Body: text(n.runes)})
		}
	}
	fc.Avalanche.Full.Sections = sections
	for len(fc.Avalanche.Full.Days) < 3 {
		fc.Avalanche.Full.Days = append(fc.Avalanche.Full.Days, fc.Avalanche.Full.Days[0])
	}
	return fc
}

// Gmail clips a message over about 102 KB, hiding the rest behind a link.
func TestComposeKeepsAThreeAreaDigestUnder100KB(t *testing.T) {
	fc := longForecast()
	list := []AreaForecast{{alta, fc}, {berthoud, fc}, {redMountain, fc}}
	msg := compose(t, list...)
	if n := len(msg.HTML); n >= 100_000 {
		t.Fatalf("HTML part is %d bytes, want under 100,000", n)
	}
	// Three areas get their full share of text: Compose did not have to shrink it.
	if full, err := render("andy@example.com", list, textSteps[0]); err != nil || full.HTML != msg.HTML {
		t.Fatalf("three areas did not get the whole budget (err %v)", err)
	}
	if strings.Count(msg.Body, "Full avalanche forecast") != 3 || strings.Count(msg.Body, cutLine) != 6 {
		t.Fatalf("want three cut full forecasts and three cut key messages")
	}
	t.Logf("three-area digest: HTML %d bytes, text %d bytes", len(msg.HTML), len(msg.Body))
}

func TestComposeSharesLessFullTextAsAreasAddUp(t *testing.T) {
	fc := longForecast()
	var list []AreaForecast
	for i := range 6 {
		list = append(list, AreaForecast{Area{Name: "Area " + strconv.Itoa(i)}, fc})
	}
	msg := compose(t, list...)
	if n := len(msg.HTML); n >= MaxHTMLBytes {
		t.Fatalf("six areas: HTML part is %d bytes, want under %d", n, MaxHTMLBytes)
	}
	if !strings.Contains(msg.Body, "Problem") || strings.Count(msg.Body, "Full avalanche forecast") != 6 {
		t.Fatalf("six areas: want some full text and every area's section:\n%s", msg.Body)
	}
}

func TestComposeLeavesOutFullForecastsWhenTheEmailIsTooBigWithoutThem(t *testing.T) {
	fc := longForecast()
	var list []AreaForecast
	for i := range 25 {
		list = append(list, AreaForecast{Area{Name: "Area " + strconv.Itoa(i)}, fc})
	}
	msg := compose(t, list...)
	if strings.Contains(msg.Body, "Full avalanche forecast") || !strings.Contains(msg.Body, fullLeftOut) {
		t.Fatal("25 areas at their limits still carry full forecasts, or don't say they are left out")
	}
	// The mailers refuse a body over 192 KB (smtpmail.MaxBodyBytes, resendmail.MaxBodyBytes).
	if n := len(msg.HTML) + len(msg.Body); n > 192<<10 {
		t.Fatalf("25 areas: both parts are %d bytes, over the mailers' 192 KB", n)
	}
}

func TestComposeSharesFullTextEvenlyBetweenAreas(t *testing.T) {
	long, short := longForecast(), redMountainForecast()
	textOf := func(t *testing.T, limit int, list ...AreaForecast) []int {
		t.Helper()
		msg, err := render("a@example.com", list, textLimits{Full: limit})
		if err != nil {
			t.Fatal(err)
		}
		var sizes []int
		for _, part := range strings.Split(msg.Body, "Full avalanche forecast")[1:] {
			part, _, _ = strings.Cut(part, "Regional Discussion")
			sizes = append(sizes, len(part))
		}
		return sizes
	}
	sizes := textOf(t, 3*MaxFullTextRunes, AreaForecast{alta, long}, AreaForecast{berthoud, long}, AreaForecast{redMountain, long},
		AreaForecast{Area{Name: "Vail Pass"}, long}, AreaForecast{Area{Name: "Wolf Creek"}, long})
	for i, n := range sizes {
		if n < 3*MaxFullTextRunes/5-200 {
			t.Errorf("area %d got %d bytes of text, want an even share: %v", i, n, sizes)
		}
	}
	// What a short forecast leaves goes to the area after it.
	sizes = textOf(t, MaxFullTextRunes, AreaForecast{alta, short}, AreaForecast{berthoud, long})
	if len(sizes) != 2 || sizes[1] < MaxFullTextRunes*3/4 {
		t.Errorf("sizes %v, want the second area to get what the first left", sizes)
	}
}

func TestComposeLinksEachAreaToItsSources(t *testing.T) {
	area := redMountain
	area.PortalURL = "https://medi.example/forecast?latitude=37.8989&longitude=-107.7128"
	fc := redMountainForecast()
	fc.WeatherSource = "NWS forecast"
	fc.WeatherURL = "https://forecast.weather.gov/MapClick.php?lat=37.8989&lon=-107.7128"
	msg := compose(t, AreaForecast{area, fc})
	_, hrefs := visibleText(t, msg.HTML)
	for _, want := range []string{"https://avalanche.state.co.us/", fc.WeatherURL, area.PortalURL} {
		found := false
		for _, h := range hrefs {
			found = found || h == want
		}
		if !found {
			t.Errorf("HTML part has no link to %s", want)
		}
		if !strings.Contains(msg.Body, want) {
			t.Errorf("plain-text part has no link to %s", want)
		}
	}
	if !strings.Contains(msg.Body, "NWS forecast") {
		t.Error("the weather link has no label")
	}
}

func TestComposeSkipsUnsafeSourceLinks(t *testing.T) {
	area := redMountain
	area.PortalURL = "javascript:alert(1)"
	fc := redMountainForecast()
	fc.WeatherURL = "ftp://example.com"
	msg := compose(t, AreaForecast{area, fc})
	if strings.Contains(msg.HTML, "javascript:") || strings.Contains(msg.HTML, "ftp://") {
		t.Error("an unsafe link got into the HTML part")
	}
}

func TestComposeShowsOpenMeteoCreditOnlyWithItsData(t *testing.T) {
	with := compose(t, AreaForecast{redMountain, redMountainForecast()})
	for name, part := range map[string]string{"text": with.Body, "html": with.HTML} {
		if !strings.Contains(part, "Weather data by Open-Meteo.com") || !strings.Contains(part, "CC BY 4.0") {
			t.Errorf("%s part has no Open-Meteo credit", name)
		}
	}
	without := compose(t, AreaForecast{redMountain, Forecast{Failed: true}})
	if strings.Contains(without.Body, "Open-Meteo") || strings.Contains(without.HTML, "Open-Meteo") {
		t.Error("the credit shows although no Open-Meteo data does")
	}
}

// The email never shows a day past day 7 (MEDI-342): the web page shows days 8 to 14 as ensemble
// chances, and the email makes no ensemble calls, so it must stop at a week however many days come.
func TestComposeNeverShowsADayPastDaySeven(t *testing.T) {
	// The weather lines go through emailDays, so a list's own cap raised past a week still stops
	// at day 7.
	for want, got := range map[int]int{3: 3, 7: 7, 8: 7, 14: 7} {
		if emailDays(want) != got {
			t.Errorf("emailDays(%d) = %d, want %d", want, emailDays(want), got)
		}
	}
	fc := redMountainForecast()
	fc.Weather = nil
	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	for d := range 14 {
		date := start.AddDate(0, 0, d)
		fc.Weather = append(fc.Weather, WeatherDay{Date: date.Format(time.DateOnly), Today: d == 0, SnowLowIn: f(1), SnowHighIn: f(2)})
	}
	msg := compose(t, AreaForecast{redMountain, fc})
	text, _ := visibleText(t, msg.HTML)
	for d := MaxEmailDays; d < 14; d++ {
		label := start.AddDate(0, 0, d).Format("Mon Jan 2")
		if strings.Contains(text, label) || strings.Contains(msg.Body, label) {
			t.Errorf("the email shows day %d (%s), past day %d", d+1, label, MaxEmailDays)
		}
	}
	for _, words := range []string{"14 days", "10 days", "8 days"} {
		if strings.Contains(text, words) || strings.Contains(msg.Body, words) {
			t.Errorf("the email names a total past a week: %q", words)
		}
	}
}
