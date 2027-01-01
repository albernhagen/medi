package digest

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// The overview table and short blocks (MEDI-305).

var (
	vail      = Area{Name: "Vail Pass", PortalURL: "https://medi.example/forecast?latitude=39.53&longitude=-106.21"}
	wolfCreek = Area{Name: "Wolf Creek Pass", PortalURL: "https://medi.example/forecast?latitude=37.48&longitude=-106.8"}
)

// snowSpan is snow averaging avg, likely low to high, with the highest model at most.
func snowSpan(avg, low, high, most float64) *SnowSpan {
	return &SnowSpan{AverageIn: avg, LikelyLowIn: low, LikelyHighIn: high, HighIn: most}
}

// outlook averages week inches over 7 days.
func outlook(week float64) *Outlook {
	return &Outlook{Snow24h: snowSpan(0.34, 0, 0.6, 1.2), Snow3d: snowSpan(5.7, 3.9, 8.2, 14), Snow7d: snowSpan(week, week/2, week*1.5, week*2)}
}

// threeAreas has Red Mountain Pass with 12 inches in 7 days, danger 2 today and 3 tomorrow and good snow; Wolf
// Creek with 20, danger 4 today, no rating tomorrow, a warning and rain; and Vail Pass with no outlook or rating.
func threeAreas() []AreaForecast {
	red := redMountainForecast()
	red.Outlook = outlook(12)
	red.Outlook.GoodSnow = "6″ of dry snow by Friday, light wind"
	red.DangerToday, red.DangerTomorrow = 2, 3
	wolf := redMountainForecast()
	wolf.Outlook = outlook(20)
	wolf.Outlook.ThawNote = "Rain possible Thu afternoon"
	wolf.DangerToday = 4
	wolf.Warning = true
	wolf.Avalanche.Bands = []Band{{Name: "Above treeline", Level: 4}, {Name: "Near treeline", Level: 3}, {Name: "Below treeline", Level: 2}}
	return []AreaForecast{{vail, Forecast{Avalanche: Avalanche{Note: "The avalanche center is off-season."}}}, {redMountain, red}, {wolfCreek, wolf}}
}

// The good-snow label's inches and day are for a metric email (units_test.go): in inches the text is the
// sentence alone.
func TestComposeGivenTheGoodSnowFieldsThenTheTextIsTheSame(t *testing.T) {
	without, with := threeAreas(), threeAreas()
	with[1].Forecast.Outlook.GoodSnowIn, with[1].Forecast.Outlook.GoodSnowDay = 6.2, "Friday"
	a, b := compose(t, without...), compose(t, with...)
	if a.HTML != b.HTML || a.Body != b.Body || a.Subject != b.Subject {
		t.Error("the fields changed the email")
	}
}

// tableRows is each row of the HTML part's first table, as its cells' text.
func tableRows(t *testing.T, doc string) [][]string {
	t.Helper()
	z := html.NewTokenizer(strings.NewReader(doc))
	var rows [][]string
	var cell *strings.Builder
	in := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return rows
		case html.StartTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "table":
				in = true
			case "tr":
				if in {
					rows = append(rows, nil)
				}
			case "td", "th":
				cell = &strings.Builder{}
			case "br":
				if cell != nil {
					cell.WriteByte(' ')
				}
			}
		case html.TextToken:
			if cell != nil {
				cell.Write(z.Text())
			}
		case html.EndTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "table":
				return rows
			case "td", "th":
				rows[len(rows)-1] = append(rows[len(rows)-1], strings.Join(strings.Fields(cell.String()), " "))
				cell = nil
			}
		}
	}
}

func TestComposeOpensWithTheOverviewTable(t *testing.T) {
	msg := compose(t, threeAreas()...)
	// Nothing but the title, the count and the table's own title and key come before the table.
	head, _, _ := strings.Cut(msg.HTML, "<table")
	text, _ := visibleText(t, head[strings.Index(head, "<body"):])
	if want := "Your Medi areas You have 3 saved areas in Medi. " + overviewTitle + " " + overviewKey; text != want {
		t.Fatalf("before the table: %q, want %q", text, want)
	}
	got := tableRows(t, msg.HTML)
	want := [][]string{
		{"Area and danger", "24 h", "3 days", "7 days"},
		{"Wolf Creek Pass Today 4 High Tomorrow – Warning Rain possible Thu afternoon", "0.3″ 0–0.6″", "6″ 4–8″", "20″ 10–30″"},
		{"Red Mountain Pass Today 2 Moderate Tomorrow 3 Considerable Good snow: 6″ of dry snow by Friday, light wind", "0.3″ 0–0.6″", "6″ 4–8″", "12″ 6–18″"},
		{"Vail Pass Today – Tomorrow –", "–", "–", "–"},
	}
	if len(got) != len(want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for i := range want {
		if strings.Join(got[i], " | ") != strings.Join(want[i], " | ") {
			t.Errorf("row %d: %q, want %q", i, got[i], want[i])
		}
	}
	// The plain-text part has the same rows, one line each, in the same order.
	inOrder(t, "text", msg.Body, overviewTitle, overviewKey,
		"Wolf Creek Pass\nDanger today 4 High, tomorrow –. Snow 24 h 0.3\" (likely 0–0.6\"), 3 days 6\" (likely 4–8\"), 7 days 20\" (likely 10–30\"). Warning. Rain possible Thu afternoon.\n",
		"Red Mountain Pass\nDanger today 2 Moderate, tomorrow 3 Considerable. Snow 24 h 0.3\" (likely 0–0.6\"), 3 days 6\" (likely 4–8\"), 7 days 12\" (likely 6–18\"). Good snow: 6\" of dry snow by Friday, light wind.\n",
		"Vail Pass\nDanger today –, tomorrow –. Snow 24 h –, 3 days –, 7 days –.\n")
	// The colour of the higher day's danger is the row's left border, beside its number and word. Each name links to the area's page in
	// Medi, because Gmail drops in-page links; an area with no page address links to its short block.
	row := msg.HTML[strings.Index(msg.HTML, "<table"):strings.Index(msg.HTML, "</table>")]
	for _, want := range []string{
		`href="https://medi.example/forecast?latitude=37.48&amp;longitude=-106.8"`, `href="#area-2"`,
		`href="https://medi.example/forecast?latitude=39.53&amp;longitude=-106.21"`,
		"border-left:6px solid #E32321", "border-left:6px solid #FF9933",
	} {
		if !strings.Contains(row, want) {
			t.Errorf("table lacks %s", want)
		}
	}
	for _, want := range []string{`id="area-1"`, `id="area-2"`, `id="area-3"`} {
		if !strings.Contains(msg.HTML, want) {
			t.Errorf("no short block with %s", want)
		}
	}
}

// The row's colour is the higher day's, always beside the number and word, and there is none with no rating.
func TestComposeGivenEachDaysDangerThenTheRowHasTheHigherDaysColour(t *testing.T) {
	for _, c := range []struct {
		today, tomorrow int
		cell            string
		colour          int
	}{
		{1, 2, "Vail Pass Today 1 Low Tomorrow 2 Moderate", 2},
		{5, 3, "Vail Pass Today 5 Extreme Tomorrow 3 Considerable", 5},
		{0, 4, "Vail Pass Today – Tomorrow 4 High", 4},
		{3, 0, "Vail Pass Today 3 Considerable Tomorrow –", 3},
		{0, 0, "Vail Pass Today – Tomorrow –", 0},
		{-1, 6, "Vail Pass Today – Tomorrow –", 0},
	} {
		fc := Forecast{DangerToday: c.today, DangerTomorrow: c.tomorrow}
		msg := compose(t, AreaForecast{vail, fc})
		if got := tableRows(t, msg.HTML)[1][0]; got != c.cell {
			t.Errorf("%d, %d: cell %q, want %q", c.today, c.tomorrow, got, c.cell)
		}
		table, _, _ := strings.Cut(msg.HTML, "</table>")
		for level, d := range danger {
			if got := strings.Contains(table, d.colour); got != (level == c.colour) {
				t.Errorf("%d, %d: danger %d's colour in the table is %v", c.today, c.tomorrow, level, got)
			}
		}
	}
	// An area whose forecast failed shows dashes only, whatever else came with it.
	failed := compose(t, AreaForecast{vail, Forecast{Failed: true, DangerToday: 4, Outlook: outlook(9)}})
	if got := strings.Join(tableRows(t, failed.HTML)[1], " | "); got != "Vail Pass Today – Tomorrow – | – | – | –" || strings.Contains(failed.HTML, "#E32321") {
		t.Errorf("failed area's row %q", got)
	}
}

// One period the models don't cover is a dash, and the others still show.
func TestComposeGivenAMissingPeriodThenADashNeverZero(t *testing.T) {
	fc := redMountainForecast()
	fc.Outlook = &Outlook{Snow24h: snowSpan(0, 0, 0, 0), Snow3d: snowSpan(1, 0.5, 2, 3)}
	msg := compose(t, AreaForecast{vail, fc})
	if got := strings.Join(tableRows(t, msg.HTML)[1][1:], " | "); got != "0″ 0″ | 1″ 0.5–2″ | –" {
		t.Errorf("snow cells %q", got)
	}
	if !strings.Contains(msg.Body, `Snow 24 h 0" (likely 0"), 3 days 1" (likely 0.5–2"), 7 days –.`) {
		t.Errorf("plain text:\n%s", msg.Body)
	}
	for _, part := range []string{msg.HTML, msg.Body} {
		if strings.Contains(part, "Good snow") || strings.Contains(part, "Rain possible") || strings.Contains(part, "Thaw") {
			t.Error("a note shows although the area has none")
		}
	}
}

func TestComposeShowsAWarningFromAnEnvironmentCanadaAlert(t *testing.T) {
	fc := Forecast{Outlook: outlook(5), Alerts: []Alert{{Type: "Warning", Name: "snowfall warning"}}}
	msg := compose(t, AreaForecast{Area{Name: "Whistler"}, fc})
	if rows := tableRows(t, msg.HTML); len(rows) != 2 || !strings.HasSuffix(rows[1][0], "Warning") {
		t.Fatalf("rows %q, want a warning", rows)
	}
	statement := compose(t, AreaForecast{Area{Name: "Whistler"}, Forecast{Alerts: []Alert{{Type: "statement", Name: "special weather statement"}}}})
	if rows := tableRows(t, statement.HTML); strings.Contains(rows[1][0], "Warning") {
		t.Fatalf("a statement shows as a warning: %q", rows)
	}
}

// The email never quotes a notice, so its block says what is in effect and links to the center, also
// when there is no current rating (MEDI-165).
func TestComposeGivenAnAvalancheNoticeThenTheRowAndTheBlockNameItWithTheCentersLink(t *testing.T) {
	const url = "https://avalanche.state.co.us/"
	for _, c := range []struct {
		name, mark string
		warning    bool
	}{
		{"Avalanche warning", "Warning", true},
		{"Avalanche watch", "Avalanche watch", false},
		{"Special avalanche bulletin", "Special avalanche bulletin", false},
	} {
		for _, note := range []string{"", "The center publishes this forecast on its own page."} {
			fc := quietForecast()
			fc.Warning, fc.Avalanche.Notices, fc.Avalanche.Note = c.warning, []string{c.name}, note
			msg := compose(t, AreaForecast{vail, fc})
			after := note
			if note == "" {
				after = "2 Moderate, above treeline"
			}
			if rows := tableRows(t, msg.HTML); !strings.HasSuffix(rows[1][0], " "+c.mark) {
				t.Errorf("row %q, want the mark %q", rows[1][0], c.mark)
			}
			html, hrefs := visibleText(t, msg.HTML)
			for part, text := range map[string]string{"text": msg.Body, "html": html} {
				inOrder(t, part, text, "Avalanche danger today",
					c.name+" in effect. Read it on the center's page, linked below.", after, "Full forecast at CAIC")
			}
			if !slices.Contains(hrefs, url) || !strings.Contains(msg.Body, url) {
				t.Errorf("%s: a part has no link to the center", c.name)
			}
		}
	}
	// With no link to give, the line doesn't promise one.
	fc := quietForecast()
	fc.Avalanche.Notices, fc.Avalanche.URL = []string{"Avalanche watch"}, ""
	if msg := compose(t, AreaForecast{vail, fc}); !strings.Contains(msg.Body, "Avalanche watch in effect. Read it on the center's page.") {
		t.Errorf("want the watch with no link promised:\n%s", msg.Body)
	}
}

func TestComposeOrdersTheTableAndTheBlocksByMostWeekSnow(t *testing.T) {
	list := threeAreas()
	failed := AreaForecast{Area{Name: "Aardvark"}, Forecast{Failed: true, Outlook: outlook(99)}}
	msg := compose(t, append(list, failed)...)
	html, _ := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		// Table, then the blocks in the same order: an area with no 7-day snow, or that failed, last by name.
		_, blocks, _ := strings.Cut(part, "Vail Pass")
		inOrder(t, name, blocks, "Wolf Creek Pass", "Red Mountain Pass", "Aardvark", "Vail Pass")
		inOrder(t, name, part, "Wolf Creek Pass", "Red Mountain Pass", "Aardvark", "Vail Pass")
	}
	// Ties go to the higher top model, then the name.
	a, b := redMountainForecast(), redMountainForecast()
	a.Outlook, b.Outlook = outlook(10), outlook(10)
	b.Outlook.Snow7d.HighIn = 25
	sorted := []AreaForecast{{Area{Name: "A"}, a}, {Area{Name: "C"}, a}, {Area{Name: "B"}, b}}
	sortByWeekSnow(sorted)
	if got := sorted[0].Area.Name + sorted[1].Area.Name + sorted[2].Area.Name; got != "BAC" {
		t.Fatalf("order %s, want BAC", got)
	}
}

// block is the HTML of the short block with the given id.
func block(t *testing.T, doc, id string) string {
	t.Helper()
	i := strings.Index(doc, `<div id="`+id+`"`)
	if i < 0 {
		t.Fatalf("no block %s", id)
	}
	end := strings.Index(doc[i:], "</div>")
	return doc[i : i+end]
}

func TestComposeShortBlockStatesDangerOnceAndLinksToMedi(t *testing.T) {
	list := threeAreas()
	list[1].Forecast.Avalanche.Problems = []Problem{{Name: "Wind Slab", Likelihood: "Likely", SizeMin: f(1), SizeMax: f(2)},
		{Name: "Persistent Slab", Likelihood: "Possible", SizeMin: f(2), SizeMax: f(3)}}
	list[1].Area.PortalURL = "https://medi.example/forecast?latitude=37.8989&longitude=-107.7128"
	msg := compose(t, list...)
	red := block(t, msg.HTML, "area-2")
	text, hrefs := visibleText(t, red)
	if n := strings.Count(text, "3 Considerable"); n != 2 || strings.Count(text, "2 Moderate") != 1 || strings.Contains(text, "Danger by elevation") {
		t.Fatalf("want each band once and no second danger list, got %d:\n%s", n, text)
	}
	for _, want := range []string{"Bottom line", "Wind Slab: likely, small to large (size 1 to 2)",
		"Persistent Slab: possible, large to very large (size 2 to 3)", "Summary", "Today:", "Open in Medi"} {
		if !strings.Contains(text, want) {
			t.Errorf("short block lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(strings.Join(hrefs, " "), list[1].Area.PortalURL) {
		t.Errorf("short block does not link to the forecast page: %v", hrefs)
	}
}

func TestComposePutsTheBlocksThenTheQuietAreasThenTheAreasLink(t *testing.T) {
	list := threeAreas()
	list[1].Forecast.Discussion = disc("GJT", "Snow tonight.")
	list[2].Forecast.Town = &TownForecast{Town: "Pagosa Springs", Periods: []TownPeriod{{Name: "Tonight", Text: "Snow."}}}
	list[2].Forecast.Alerts = []Alert{{Type: "warning", Name: "snowfall warning", Text: "Up to 30 cm."}}
	list = append(list, AreaForecast{Area{Name: "Alta"}, quietForecast()})
	msg := compose(t, list...)
	html, hrefs := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, overviewTitle, "Wolf Creek Pass", "Bottom line", "Alerts", "Warning: snowfall warning", "Open in Medi",
			"Red Mountain Pass", "Bottom line", "Vail Pass", "The avalanche center is off-season.",
			"Quiet today: Alta.", quietRule, "See all areas on the map", notificationsLink, creditLine)
		// Only the alert's title shows; its text and the discussion are in Medi.
		for _, gone := range []string{"Up to 30 cm.", "Snow tonight.", "Pagosa Springs"} {
			if strings.Contains(part, gone) {
				t.Errorf("%s part: %q shows", name, gone)
			}
		}
	}
	if !strings.Contains(strings.Join(hrefs, " "), "https://medi.example/areas") || !strings.Contains(msg.Body, "See all areas on the map\nhttps://medi.example/areas") {
		t.Errorf("no link to the Areas page: %v", hrefs)
	}
	if !strings.Contains(strings.Join(hrefs, " "), "https://medi.example/notifications") || !strings.Contains(msg.Body, notificationsLink+"\nhttps://medi.example/notifications\n") {
		t.Errorf("no link to the Notifications page: %v", hrefs)
	}
}

func TestComposeLeavesOutThePortalLinksWithoutAPortal(t *testing.T) {
	msg := compose(t, AreaForecast{redMountain, redMountainForecast()})
	for _, link := range []string{"See all areas on the map", notificationsLink} {
		if strings.Contains(msg.Body, link) || strings.Contains(msg.HTML, link) {
			t.Errorf("%q shows with no portal address", link)
		}
	}
}

// emPerChar is about how wide one character of Sofia Sans or a system sans is, in em: digits and the
// en dash are tabular, about 0.55 em; 0.6 em leaves room for wider letters.
const emPerChar = 0.6

var fontSize = regexp.MustCompile(`font-size:\s*([0-9.]+)px`)

// minContentPx estimates a cell's narrowest width: its longest word, as browsers wrap at spaces and
// after an en dash. Names may also wrap anywhere (overflow-wrap).
func minContentPx(cell string, px float64) float64 {
	longest := 0
	for _, word := range strings.Fields(strings.ReplaceAll(cell, "–", "– ")) {
		longest = max(longest, utf8.RuneCountInString(word))
	}
	return float64(longest) * emPerChar * px
}

// A test can't run a mail app, so this checks what makes a table readable at 320 px: it spans the
// width, nothing has a fixed width over it, its text is at least 14 px, and its columns' narrowest
// widths add up to less than the 288 px left inside the email's 16 px padding.
func TestComposeOverviewTableIsReadableAt320px(t *testing.T) {
	t.Run("inches", func(t *testing.T) { readableAt320px(t, compose) })
	t.Run("metric", func(t *testing.T) { readableAt320px(t, composeMetric) })
}

func readableAt320px(t *testing.T, compose func(*testing.T, ...AreaForecast) Message) {
	list := threeAreas()
	list = append(list, AreaForecast{Area{Name: "Rogers Pass, Glacier National Park"}, Forecast{Outlook: &Outlook{
		Snow24h: snowSpan(6.1, 0.3, 12.4, 20), Snow3d: snowSpan(24, 10.2, 38.6, 60), Snow7d: snowSpan(102, 100.2, 104, 140),
		GoodSnow: "102″ of dry snow by Wednesday, light wind", GoodSnowIn: 102, GoodSnowDay: "Wednesday"}, DangerToday: 3, DangerTomorrow: 3, Warning: true}})
	msg := compose(t, list...)
	table := msg.HTML[strings.Index(msg.HTML, "<table"):strings.Index(msg.HTML, "</table>")]
	open := table[:strings.Index(table, ">")]
	if !strings.Contains(open, `width="100%"`) || !strings.Contains(open, "width:100%") {
		t.Fatalf("the table does not span the email: %s", open)
	}
	px := 0.0
	if m := fontSize.FindStringSubmatch(open); m != nil {
		px, _ = strconv.ParseFloat(m[1], 64)
	}
	if px < 14 {
		t.Fatalf("table text is %v px, want at least 14 (design.md)", px)
	}
	if strings.Contains(table, "class=") || strings.Contains(msg.HTML, "<style") || strings.Contains(table, "<div") {
		t.Error("the table's layout is not only cells with inline styles")
	}
	for _, m := range fontSize.FindAllStringSubmatch(table, -1) {
		if n, _ := strconv.ParseFloat(m[1], 64); n < 14 {
			t.Errorf("text at %v px in the table", n)
		}
	}
	for _, m := range pxWidth.FindAllStringSubmatch(table, -1) {
		if n, _ := strconv.ParseFloat(m[2], 64); n > 288 {
			t.Errorf("%s:%spx in the table, over a phone's width", m[1], m[2])
		}
	}
	const cellPadding, edge, average = 8, 10, 16 // 4 px each side; the 6 px border and 4 px more beside it; the average's px
	widest := make([]float64, 4)
	for _, row := range tableRows(t, msg.HTML) {
		if len(row) != 4 {
			t.Fatalf("row %q has %d cells, want 4", row, len(row))
		}
		for i, cell := range row {
			w := minContentPx(cell, average) + cellPadding
			if i == 0 {
				// The name wraps anywhere, so the cell needs its longest word: a rating's.
				w = minContentPx("Considerable", px) + cellPadding + edge
			}
			widest[i] = max(widest[i], w)
		}
	}
	total := 0.0
	for _, w := range widest {
		total += w
	}
	if total > 288 {
		t.Fatalf("the table needs about %.0f px (columns %v), more than the 288 px a 320 px screen leaves", total, widest)
	}
	t.Logf("table needs about %.0f px at 320 px: columns %v", total, widest)
}

func TestSnowCellIsNarrow(t *testing.T) {
	for _, c := range []struct {
		avg, low, high float64
		want           snowView
	}{
		{0, 0, 0.04, snowView{"0″", "0″"}}, {0.3, 0.04, 0.6, snowView{"0.3″", "0–0.6″"}}, {0.96, 0.3, 0.96, snowView{"1″", "0.3–1″"}},
		{5.5, 2.04, 8.96, snowView{"6″", "2–9″"}}, {10.3, 10.2, 10.4, snowView{"10″", "10″"}}, {50, 0.2, 104.4, snowView{"50″", "0.2–104″"}},
	} {
		if got := snowCell(snowSpan(c.avg, c.low, c.high, 200), units{}); got != c.want {
			t.Errorf("snowCell(%v, %v, %v) = %q, want %q", c.avg, c.low, c.high, got, c.want)
		}
	}
	if snowCell(nil, units{}) != (snowView{Average: dash}) {
		t.Error("a missing period is not a dash alone")
	}
}

func TestProblemLineGivesLikelihoodAndSizeInWords(t *testing.T) {
	for _, c := range []struct {
		p    Problem
		want string
	}{
		{Problem{Name: "Wind Slab", Likelihood: "Likely", SizeMin: f(1), SizeMax: f(2)}, "Wind Slab: likely, small to large (size 1 to 2)"},
		{Problem{Name: "Storm Slab", Likelihood: "very likely", SizeMin: f(1), SizeMax: f(1.5)}, "Storm Slab: very likely, small to large (size 1 to 1.5)"},
		{Problem{Name: "Deep Persistent Slab", SizeMax: f(4)}, "Deep Persistent Slab: historic (size 4)"},
		{Problem{Name: "Wet Loose", SizeMin: f(1), SizeMax: f(1.4)}, "Wet Loose: small (size 1 to 1.4)"},
		{Problem{Name: "Cornice"}, "Cornice"},
		{Problem{Likelihood: "Possible"}, "Avalanche problem: possible"},
	} {
		if got := problemLine(c.p); got != c.want {
			t.Errorf("problemLine(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}

func TestComposeShowsNoProblemsWithoutACurrentRating(t *testing.T) {
	fc := redMountainForecast()
	fc.Avalanche.Note = "The avalanche forecast has expired."
	fc.Avalanche.Problems = []Problem{{Name: "Wind Slab"}}
	if msg := compose(t, AreaForecast{redMountain, fc}); strings.Contains(msg.Body, "Wind Slab") {
		t.Fatal("an expired forecast's problems show")
	}
}

func TestComposeWritesInchesWithTheMarkInHTMLAndAStraightQuoteInText(t *testing.T) {
	msg := compose(t, threeAreas()...)
	// The HTML part: the double prime, no space, once after a range, and the value's name in words.
	row := msg.HTML[strings.Index(msg.HTML, "<table"):strings.Index(msg.HTML, "</table>")]
	for _, want := range []string{`<strong role="img" aria-label="6 inches" style="font-size:16px">6″</strong>`,
		`<span role="img" aria-label="likely 0 to 0.6 inches" style="color:#55575C">0–0.6″</span>`} {
		if !strings.Contains(row, want) {
			t.Errorf("overview table has no %q:\n%s", want, row)
		}
	}
	// The per-area weather lines stay plain text with the mark: 14 lines an area, each wrapped in
	// words, would push a large digest past the mailers' size limit (discussion_test.go).
	if n := strings.Count(msg.HTML, `role="img"`); n != strings.Count(row, `role="img"`) {
		t.Errorf("%d spoken-name spans in the email, want only the overview table's", n)
	}
	if !regexp.MustCompile(`\d″ of snow`).MatchString(msg.HTML) {
		t.Errorf("no weather line writes its snow with the inch mark:\n%s", msg.HTML)
	}
	if strings.Contains(msg.HTML, " in of snow") || strings.Contains(msg.Body, " in of snow") {
		t.Error(`a part still writes " in" as the unit`)
	}
	// The plain-text part: a straight double quote, and never the double prime.
	if !strings.Contains(msg.Body, `Snow 24 h 0.3" (likely 0–0.6"), 3 days 6" (likely 4–8")`) {
		t.Errorf("plain text has no straight-quote inches:\n%s", msg.Body)
	}
	if strings.Contains(msg.Body, inchMark) {
		t.Error("plain text has the double prime")
	}
}

func TestSpokenSnowSaysTheUnitInWords(t *testing.T) {
	for in, want := range map[string]string{
		"2–9″": "2 to 9 inches", "1″": "1 inch", "0.6″": "0.6 inches",
		"Mon Dec 28: 2.0–9.0″ of snow": "Mon Dec 28: 2.0 to 9.0 inches of snow", "–": "–",
	} {
		if got := spokenSnow(in); got != want {
			t.Errorf("spokenSnow(%q) = %q, want %q", in, got, want)
		}
	}
}
