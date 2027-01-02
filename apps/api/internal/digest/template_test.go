package digest

import (
	"fmt"
	"regexp"
	"slices"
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
			{Date: "2026-12-28", SnowLowIn: f(2.04), SnowHighIn: f(8.96), SnowType: "Light", GustLowMph: f(35.4), GustHighMph: f(52.2), WindFrom: "W"},
			{Date: "2026-12-29", SnowLowIn: f(0.5), SnowHighIn: f(1.2)},
		},
	}
}

// sentAt is when the tests' emails are sent: 06:00 in Denver on the day of redMountainForecast.
var sentAt = time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)

func compose(t *testing.T, list ...AreaForecast) Message {
	t.Helper()
	msg, err := Compose("andy@example.com", list, sentAt)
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
		"Today: no snow, gusts 18 to 31 mph from SW", "Mon Dec 28: 2.0–9.0″ of snow (Light), gusts 35 to 52 mph from W",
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

// reported is n avalanches from a made-up source.
func reported(n int, largest *float64) *Reported {
	return &Reported{Avalanches: n, LargestSize: largest, Sources: []ReportSource{{Name: "Invented Network", URL: "https://example.invalid/min"}}}
}

func TestComposeGivenReportedAvalanchesThenOneLineUnderTheDangerRatingAndTheirCredit(t *testing.T) {
	const credit = "Avalanche reports from Invented Network"
	two := func(r *Reported) []AreaForecast {
		fc := redMountainForecast()
		fc.Reported = r
		return []AreaForecast{{redMountain, fc}, {berthoud, fc}}
	}
	for name, c := range map[string]struct {
		reported             *Reported
		inches, inKilometres string
	}{
		"several": {reported(6, f(2.5)), "6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5.",
			"6 avalanches reported within 50 km in the last 7 days. Largest size 2.5."},
		"one": {reported(1, f(2)), "1 avalanche reported within 31 miles in the last 7 days. Size 2.",
			"1 avalanche reported within 50 km in the last 7 days. Size 2."},
		"no size": {reported(3, nil), "3 avalanches reported within 31 miles in the last 7 days.",
			"3 avalanches reported within 50 km in the last 7 days."},
	} {
		for line, msg := range map[string]Message{c.inches: compose(t, two(c.reported)...), c.inKilometres: composeMetric(t, two(c.reported)...)} {
			html, hrefs := visibleText(t, msg.HTML)
			for part, text := range map[string]string{"text": strings.Join(strings.Fields(msg.Body), " "), "html": html} {
				inOrder(t, name+" "+part, text, "2 Moderate, below treeline "+line+" Bottom line", "2 Moderate, below treeline "+line+" Bottom line", credit)
				if n := strings.Count(text, credit); n != 1 {
					t.Errorf("%s, %s: the source is credited %d times, want once", name, part, n)
				}
			}
			if !slices.Contains(hrefs, "https://example.invalid/min") {
				t.Errorf("%s: the credit has no link: %v", name, hrefs)
			}
		}
	}
	for name, r := range map[string]*Reported{"none": nil, "a count of 0": reported(0, nil)} {
		if msg := compose(t, two(r)...); strings.Contains(msg.Body+msg.HTML, " reported within ") || strings.Contains(msg.Body+msg.HTML, credit) {
			t.Errorf("%s: the email has a line or a credit:\n%s", name, msg.Body)
		}
	}
	// With no rating to show, the line is under the sentence that says so.
	fc := redMountainForecast()
	fc.Avalanche.Note, fc.Reported = "The avalanche center is off-season.", reported(1, f(2))
	inOrder(t, "text", compose(t, AreaForecast{redMountain, fc}).Body, "The avalanche center is off-season.\n1 avalanche reported within")
	// A source's address is a link only when it is one.
	bad := reported(1, nil)
	bad.Sources[0].URL = "javascript:alert(1)"
	if msg := compose(t, two(bad)...); strings.Contains(msg.HTML+msg.Body, "javascript") {
		t.Error("the email links to an address that isn't http")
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
	fc.Video = &Video{Takeaway: "Invented <b>snow</b> for the San Juans.", Storms: []VideoStorm{{"Jan 2 to 4", "A <i>big</i> one."}, {"Jan 8", "A weak one."}},
		Amounts: "No amount here.", DependsOn: `Not sure, "a coin flip".`, Changed: "Slower.", WindAndTemperature: "Colder behind it.", URL: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
		PublishedAt: time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC), TimeZone: "America/Denver"}
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, summaryNote, "What Chris Tomer says", "Invented <b>snow</b> for the San Juans.",
			"Storms", "Jan 2 to 4: A <i>big</i> one.", "Jan 8: A weak one.", "How much", "No amount here.", "How sure he is", `Not sure, "a coin flip".`,
			"What changed", "Slower.", "Wind and temperature", "Colder behind it.", "Chris Tomer, Wed, Dec 30, 7:00 PM. Summarized by AI from his video.", "Watch it on YouTube", "Weather", "Today:")
	}
	if !strings.Contains(msg.HTML, `href="https://www.youtube.com/watch?v=aaaaaaaaaa1"`) || strings.Contains(msg.HTML, "<b>snow") || strings.Contains(msg.HTML, "<i>big") {
		t.Error("the HTML part has no video link, or the summary's markup got through")
	}
	fc.Video = &Video{Takeaway: "Only a takeaway.", Changed: "Slower."}
	msg = compose(t, AreaForecast{redMountain, fc})
	html, _ = visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "Only a takeaway.", "What changed", "Slower.", "Summarized by AI")
		for _, empty := range []string{"Storms", "How much", "How sure he is", "Wind and temperature"} {
			if strings.Contains(part, empty) {
				t.Errorf("%s part has the empty line %q", name, empty)
			}
		}
	}
	// The takeaway failed its check (MEDI-772): the lines show, with no gap or word about it.
	fc.Video = &Video{Changed: "Slower."}
	msg = compose(t, AreaForecast{redMountain, fc})
	html, _ = visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "What Chris Tomer says", "What changed", "Slower.", "Summarized by AI")
	}
	if !strings.Contains(msg.Body, "What Chris Tomer says\n\nWhat changed\nSlower.\n") || strings.Contains(msg.HTML, `font-weight:600"></p>`) {
		t.Errorf("an empty takeaway leaves a gap:\n%s", msg.Body)
	}
	for _, none := range []*Video{nil, {URL: "https://www.youtube.com/watch?v=aaaaaaaaaa1"}} {
		fc.Video = none
		if msg := compose(t, AreaForecast{redMountain, fc}); strings.Contains(msg.HTML+msg.Body, "Tomer") {
			t.Error("the section shows without a summary")
		}
	}
}

// MEDI-907: an older video's summary still shows, and says so in words.
func TestComposeDatesAnOlderVideo(t *testing.T) {
	const old = "From his video of Mon, Dec 28. Medi has no newer summary for this area yet."
	const newest = "Watch his newest video, Thu, Dec 31"
	sent := time.Date(2026, 12, 31, 12, 30, 0, 0, time.UTC) // 5:30 AM in Denver
	for name, tc := range map[string]struct {
		video Video
		want  []string
		not   string
	}{
		"today's, just after midnight": {video: Video{PublishedAt: time.Date(2026, 12, 31, 7, 1, 0, 0, time.UTC)}, want: []string{"Snow."}, not: "From his video"},
		"yesterday's, just after midnight": {video: Video{PublishedAt: time.Date(2026, 12, 30, 7, 1, 0, 0, time.UTC)},
			want: []string{"Snow.", "Chris Tomer, yesterday 12:01 AM."}, not: "From his video"},
		"the day before, just before midnight": {video: Video{PublishedAt: time.Date(2026, 12, 30, 6, 59, 0, 0, time.UTC)},
			want: []string{"From his video of Tue, Dec 29. Medi has no newer summary for this area yet.", "Snow."}, not: "newest video"},
		"three days old, with a newer video": {video: Video{PublishedAt: time.Date(2026, 12, 28, 17, 0, 0, 0, time.UTC),
			NewerURL: "https://www.youtube.com/watch?v=aaaaaaaaaa2", NewerPublishedAt: time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)},
			want: []string{old, "Snow.", "Chris Tomer, Mon, Dec 28, 10:00 AM.", newest}, not: "nothing"},
	} {
		t.Run(name, func(t *testing.T) {
			fc := redMountainForecast()
			tc.video.Takeaway, tc.video.TimeZone = "Snow.", "America/Denver"
			fc.Video = &tc.video
			msg, err := Compose("friend@example.com", []AreaForecast{{redMountain, fc}}, sent)
			if err != nil {
				t.Fatal(err)
			}
			html, _ := visibleText(t, msg.HTML)
			for part, text := range map[string]string{"text": msg.Body, "html": html} {
				inOrder(t, part, text, append([]string{"What Chris Tomer says"}, tc.want...)...)
				if _, block, _ := strings.Cut(text, "What Chris Tomer says"); strings.Contains(block, tc.not) {
					t.Errorf("%s part has %q", part, tc.not)
				}
			}
			if tc.video.NewerURL != "" && (!strings.Contains(msg.HTML, `href="`+tc.video.NewerURL+`"`) || !strings.Contains(msg.Body, newest+"\n"+tc.video.NewerURL)) {
				t.Error("the newer video has no link")
			}
		})
	}
}

func TestComposeShowsTheRestOfAStateOnce(t *testing.T) {
	area := func(name string, v Video) AreaForecast {
		fc := redMountainForecast()
		fc.Video = &v
		a := redMountain
		a.Name = name
		return AreaForecast{a, fc}
	}
	const label = "Rest of Colorado"
	first := area("A", Video{Takeaway: "Snow for the San Juans.", Amounts: "A foot.", RestOfState: "The <b>north</b> does best.", State: "Colorado", Changed: "Slower."})
	second := area("B", Video{Takeaway: "Snow for the Park Range.", Amounts: "An inch.", RestOfState: "The south misses out.", State: "Colorado"})
	other := area("C", Video{Takeaway: "Dry.", RestOfState: "Less in the Wasatch.", State: "Utah"})
	parts := func(list ...AreaForecast) map[string]string {
		msg := compose(t, list...)
		html, _ := visibleText(t, msg.HTML)
		return map[string]string{"text": msg.Body, "html": html}
	}
	for name, part := range parts(second, other, first) {
		inOrder(t, name, part, "Snow for the San Juans.", "How much", "A foot.", label, "The <b>north</b> does best.", "What changed", "Slower.",
			"Snow for the Park Range.", "How much", "An inch.", "Dry.", "Rest of Utah", "Less in the Wasatch.")
		if strings.Count(part, label) != 1 || strings.Contains(part, "The south misses out.") {
			t.Errorf("%s part: want %q once, for the first area:\n%s", name, label, part)
		}
	}
	// The first area with the line may not be the first with a video, and an area with only that line has no
	// section when it is already shown.
	bare := area("A", Video{Takeaway: "Snow for the San Juans.", State: "Colorado"})
	only := area("D", Video{RestOfState: "Little anywhere.", State: "Colorado"})
	for name, part := range parts(bare, second, only) {
		inOrder(t, name, part, "Snow for the San Juans.", "Snow for the Park Range.", label, "The south misses out.")
		if strings.Count(part, label) != 1 || strings.Contains(part, "Little anywhere.") || strings.Count(part, "What Chris Tomer says") != 2 {
			t.Errorf("%s part: want the line once and two sections:\n%s", name, part)
		}
	}
	// Blocks can be from different videos (MEDI-907): the newest video's line is the one shown, even when an
	// older one's block comes first.
	dec28 := time.Date(2026, 12, 28, 16, 0, 0, 0, time.UTC)
	older := area("A", Video{Takeaway: "Snow for the San Juans.", RestOfState: "Old word on the north.", State: "Colorado", PublishedAt: dec28})
	newer := area("B", Video{Takeaway: "Snow for the Park Range.", RestOfState: "New word on the south.", State: "Colorado", PublishedAt: dec28.AddDate(0, 0, 3)})
	for name, part := range parts(older, newer) {
		inOrder(t, name, part, "Snow for the San Juans.", "Snow for the Park Range.", label, "New word on the south.")
		if strings.Count(part, label) != 1 || strings.Contains(part, "Old word on the north.") {
			t.Errorf("%s part: want %q once, from the newest video:\n%s", name, label, part)
		}
	}
	// A quiet area has no block, so its line must not use up the state's one.
	quiet := area("A", Video{RestOfState: "Hidden.", State: "Colorado"})
	quiet.Forecast.Avalanche.Bands, quiet.Forecast.Outlook = []Band{{Name: "Above treeline", Level: 1}}, &Outlook{Snow3d: &SnowSpan{}}
	for name, part := range parts(quiet, only) {
		if !strings.Contains(part, "Quiet today: A.") || !strings.Contains(part, "Little anywhere.") || strings.Contains(part, "Hidden.") {
			t.Errorf("%s part: want the line of the first area with a block:\n%s", name, part)
		}
	}
	for name, part := range parts(area("A", Video{Takeaway: "Dry.", RestOfState: "Nameless."})) {
		if strings.Contains(part, "Rest of") || strings.Contains(part, "Nameless.") {
			t.Errorf("%s part has a line for no state", name)
		}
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

// The email carries no full forecast text (MEDI-472): no "Full forecasts" section, no discussion,
// no full avalanche forecast. Each block links to the area's sections in Medi instead.
func TestComposeHasNoFullForecastsSection(t *testing.T) {
	fc := redMountainForecast()
	fc.Discussion = disc("GJT", "Unique discussion words.")
	fc.Avalanche.Full.Sections = append(fc.Avalanche.Full.Sections, TextSection{Heading: "Message", Body: "<script>alert(1)</script>"})
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		for _, gone := range []string{"Full forecasts", "Full avalanche forecast", "Danger by elevation", "A storm on Christmas",
			"Strong west wind", "Published", "Unique discussion words.", "Area forecast discussion", "Regional Discussion"} {
			if strings.Contains(part, gone) {
				t.Errorf("%s part still has %q", name, gone)
			}
		}
		// The bottom line shows once, in the block.
		if strings.Count(part, "Avoid steep slopes below ridgelines.") != 1 || !strings.Contains(part, creditLine) {
			t.Errorf("%s part: want the bottom line once and the credit line:\n%s", name, part)
		}
	}
	if strings.Contains(strings.ToLower(msg.HTML), "<script") {
		t.Error("HTML part has a script tag")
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
	// Chris Tomer's fields at their word limits (internal/videosummary).
	words := func(n int) string { return `"It isn't in yet"` + strings.Repeat(" snowy", n-4) }
	storm := VideoStorm{When: "Late on Jan 2 to midday on Jan 4", What: words(20)}
	fc.Video = &Video{Takeaway: words(30), Storms: []VideoStorm{storm, storm, storm, storm}, Amounts: words(35), DependsOn: words(35),
		Changed: words(25), WindAndTemperature: words(30), RestOfState: words(50), State: "British Columbia", URL: "https://www.youtube.com/watch?v=aaaaaaaaaa1",
		PublishedAt: time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC), TimeZone: "America/Denver"}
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

// limitName is area i's name at its longest, 60 characters (areas.MaxNameRunes), a third of them ones the
// HTML part escapes. The names sort by i.
func limitName(i int) string {
	name := fmt.Sprintf("Area %02d ", i)
	return name + strings.Repeat("Wa&", 20)[:60-len(name)]
}

// twentyFiveAtTheirLimits is the largest digest: 25 areas (areas.MaxAreas), each with every text at
// the bundle's limits, 6 problems, and for Canada 6 alerts with long titles.
func twentyFiveAtTheirLimits(canada bool) []AreaForecast {
	var list []AreaForecast
	for i := range 25 {
		fc := longForecast()
		fc.Outlook = outlook(float64(100 + i))
		fc.Outlook.ThawNote, fc.Outlook.GoodSnow = "Rain possible Thu afternoon", "100″ of dry snow by Wednesday, light wind"
		fc.Outlook.GoodSnowIn, fc.Outlook.GoodSnowDay = 100, "Wednesday"
		fc.DangerToday, fc.DangerTomorrow = 3, 3
		fc.Warning, fc.Reported = true, reported(1000, f(4.5))
		fc.Avalanche.Notices = []string{"Avalanche warning", "Avalanche watch", "Special avalanche bulletin"}
		fc.WeatherSource, fc.WeatherURL = "NWS forecast", "https://forecast.weather.gov/MapClick.php?lat=37.8989&lon=-107.7128"
		for range 6 {
			fc.Avalanche.Problems = append(fc.Avalanche.Problems, Problem{Name: "Persistent Slab", Likelihood: "Very likely", SizeMin: f(1.5), SizeMax: f(3.5)})
		}
		if canada {
			fc.Town = &TownForecast{Town: "Whistler", Periods: []TownPeriod{{Name: "Tonight", Text: strings.Repeat("snow ", 200)}}}
			for j := range 6 {
				fc.Alerts = append(fc.Alerts, Alert{Type: "warning", Name: "snowfall warning for the Sea to Sky Highway " + strconv.Itoa(j),
					Text: strings.Repeat("snow ", 400)})
			}
		}
		area := Area{Name: limitName(i), PlaceName: "Ouray County, Colorado",
			PortalURL: "https://medi.example/forecast?latitude=37.8989&longitude=-107.7128"}
		list = append(list, AreaForecast{area, fc})
	}
	return list
}

// Gmail clips a message over about 102 KB, hiding the rest behind a link. 25 busy areas at their
// limits stay under 100 KB: every area keeps its table row, the blocks end where the limit comes,
// and one line names the areas past it. Both parts stay under the mailers' 192 KB
// (smtpmail.MaxBodyBytes, resendmail.MaxBodyBytes).
func TestComposeKeepsTwentyFiveAreasAtTheirLimitsUnder100KB(t *testing.T) {
	t.Run("inches", func(t *testing.T) { keepsUnder100KB(t, compose, 7) })
	// Canadian areas' longer metric text, with the reported avalanches' line, leaves room for one block fewer.
	t.Run("metric", func(t *testing.T) { keepsUnder100KB(t, composeMetric, 6) })
}

// canadaBlocks is the fewest blocks the email of 25 Canadian areas may hold; US areas always keep 7.
func keepsUnder100KB(t *testing.T, compose func(*testing.T, ...AreaForecast) Message, canadaBlocks int) {
	for _, canada := range []bool{false, true} {
		msg := compose(t, twentyFiveAtTheirLimits(canada)...)
		blocks := strings.Count(msg.HTML, `<div id="area-`)
		t.Logf("canada %v: HTML %d bytes, text %d bytes, %d blocks", canada, len(msg.HTML), len(msg.Body), blocks)
		if n := len(msg.HTML); n >= MaxHTMLBytes {
			t.Errorf("canada %v: HTML part is %d bytes, want under %d", canada, n, MaxHTMLBytes)
		}
		if n := len(msg.HTML) + len(msg.Body); n > 192<<10 {
			t.Errorf("canada %v: both parts are %d bytes, over the mailers' 192 KB", canada, n)
		}
		rows := tableRows(t, msg.HTML)
		if len(rows) != 26 {
			t.Fatalf("canada %v: %d table rows, want a header and 25", canada, len(rows))
		}
		for i, row := range rows[1:] {
			if !strings.HasPrefix(row[0], limitName(i)) || !strings.Contains(row[5], "Rain possible") || !strings.Contains(row[5], "Good snow: ") {
				t.Errorf("canada %v: row %d is %q, want %s with its notes", canada, i, row[0], limitName(i))
			}
		}
		least := 7
		if canada {
			least = canadaBlocks
		}
		if blocks < least || strings.Count(msg.Body, cutLine) != blocks {
			t.Errorf("canada %v: %d blocks, want at least %d, each with a cut bottom line", canada, blocks, least)
		}
		// The areas with no block are named, in the table's order, in both parts.
		var rest []string
		for i := blocks; i < 25; i++ {
			rest = append(rest, limitName(i))
		}
		line := "No room in this email for " + strings.Join(rest, ", ") + ". "
		html, _ := visibleText(t, msg.HTML)
		if !strings.Contains(msg.Body, line+moreNote) || !strings.Contains(html, line+moreNote) {
			t.Errorf("canada %v: want %q in both parts:\n%s", canada, line, msg.Body[len(msg.Body)-2000:])
		}
		if canada && strings.Count(msg.Body, "Warning: snowfall warning for the Sea to Sky Highway ") != blocks*6 {
			t.Error("an alert title was dropped from a block")
		}
	}
	// Three busy areas at their limits keep every block.
	msg := compose(t, twentyFiveAtTheirLimits(true)[:3]...)
	if strings.Count(msg.HTML, `<div id="area-`) != 3 || strings.Contains(msg.Body, "No room") {
		t.Error("three areas lost a block")
	}
}

func TestComposeQuotesTheStartOfALongBottomLine(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.KeyMessages = strings.Repeat("abcd ", 79) + "lastword ends past four hundred characters"
	msg := compose(t, AreaForecast{redMountain, fc})
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		if !strings.Contains(part, "abcd…") || strings.Contains(part, "lastword") || !strings.Contains(part, cutLine) {
			t.Errorf("%s part: want the first 400 characters and a line saying it continues:\n%s", name, part)
		}
	}
	// A bottom line of 400 characters or fewer shows whole.
	fc.Avalanche.KeyMessages = strings.Repeat("abcd ", 79) + "last"
	if msg := compose(t, AreaForecast{redMountain, fc}); strings.Contains(msg.Body, cutLine) || !strings.Contains(msg.Body, "abcd last") {
		t.Errorf("a 399-character bottom line was cut:\n%s", msg.Body)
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
	for _, want := range []string{"https://avalanche.state.co.us/", fc.WeatherURL, area.PortalURL,
		area.PortalURL + "#avalanche", area.PortalURL + "#discussion"} {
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
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, "Full forecast at CAIC", "Avalanche forecast in Medi", "Weather", "Forecast discussion in Medi", "Open in Medi")
	}
	// With no portal address there is nothing in Medi to link to.
	msg = compose(t, AreaForecast{redMountain, fc})
	if strings.Contains(msg.Body, "in Medi\n") || strings.Contains(msg.HTML, "#avalanche") || strings.Contains(msg.HTML, "#discussion") {
		t.Errorf("links into Medi with no portal address:\n%s", msg.Body)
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

func TestWeatherLineSaysTheSnowTypeBesideTheSnow(t *testing.T) {
	for _, c := range []struct {
		low, high float64
		kind      string
		want      string
	}{
		{2, 9, "Very light", "Today: 2.0–9.0″ of snow (Very light)"},
		{1, 4, "Rain and snow", "Today: 1.0–4.0″ of snow (Rain and snow)"},
		{0, 0, "Rain", "Today: no snow (Rain)"},
		{0, 0.4, "", "Today: 0.0–0.4″ of snow"},
	} {
		if got := weatherLine(WeatherDay{Today: true, SnowLowIn: f(c.low), SnowHighIn: f(c.high), SnowType: c.kind}, time.UTC, units{}); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	// The word stays in the short block: the overview table is snow alone.
	msg := compose(t, AreaForecast{redMountain, redMountainForecast()})
	if table, _, _ := strings.Cut(msg.HTML, "</table>"); strings.Contains(table, "Light") || !strings.Contains(msg.Body, `9.0" of snow (Light)`) {
		t.Errorf("the snow type is in the overview table or missing from the text part:\n%s", msg.Body)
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

// The email never shows a day past day 7 (MEDI-342): the web page shows days 8 to 14 too
// (MEDI-619), but the email must stop at a week however many days come. Only the overview's 14-day snow
// total goes further (MEDI-767).
func TestComposeNeverShowsADayPastDaySeven(t *testing.T) {
	// The weather lines go through emailDays, so a list's own cap raised past a week still stops
	// at day 7.
	for want, got := range map[int]int{3: 3, 7: 7, 8: 7, 14: 7} {
		if emailDays(want) != got {
			t.Errorf("emailDays(%d) = %d, want %d", want, emailDays(want), got)
		}
	}
	fc := redMountainForecast()
	fc.Weather, fc.Outlook = nil, outlook(12)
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
	for _, words := range []string{"10 days", "8 days"} {
		if strings.Contains(text, words) || strings.Contains(msg.Body, words) {
			t.Errorf("the email names a total past a week: %q", words)
		}
	}
	if !strings.Contains(msg.Body, `14 days 18".`) || tableRows(t, msg.HTML)[1][4] != "18″" {
		t.Errorf("the 14-day snow total is missing:\n%s", msg.Body)
	}
}
