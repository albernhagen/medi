package digest

import (
	"regexp"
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

func outlook(week float64) *Outlook {
	return &Outlook{Snow24h: &SnowSpan{0, 0.6}, Snow3d: &SnowSpan{2.04, 8.96}, Snow7d: &SnowSpan{week / 2, week},
		GustMph: f(44.6), GustFrom: "WNW"}
}

// threeAreas has Red Mountain Pass with 12 inches in 7 days, Wolf Creek with 20, and Vail Pass with no outlook.
func threeAreas() []AreaForecast {
	red := redMountainForecast()
	red.Outlook = outlook(12)
	wolf := redMountainForecast()
	wolf.Outlook = outlook(20)
	wolf.Warning = true
	wolf.Avalanche.Bands = []Band{{Name: "Above treeline", Level: 4}, {Name: "Near treeline", Level: 3}, {Name: "Below treeline", Level: 2}}
	return []AreaForecast{{vail, Forecast{Avalanche: Avalanche{Note: "The avalanche center is off-season."}}}, {redMountain, red}, {wolfCreek, wolf}}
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
		{"Area", "24 h", "3 days", "7 days", "Gust"},
		{"Wolf Creek Pass 4 High Warning", "0–0.6″", "2–9″", "10–20″", "45 WNW"},
		{"Red Mountain Pass 3 Considerable", "0–0.6″", "2–9″", "6–12″", "45 WNW"},
		{"Vail Pass –", "–", "–", "–", "–"},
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
		"Wolf Creek Pass\nDanger today 4 High. Snow 24 h 0–0.6\", 3 days 2–9\", 7 days 10–20\". Gust 45 WNW. Warning.",
		"Red Mountain Pass\nDanger today 3 Considerable. Snow 24 h 0–0.6\", 3 days 2–9\", 7 days 6–12\". Gust 45 WNW.",
		"Vail Pass\nDanger today –. Snow 24 h –, 3 days –, 7 days –. Gust –.")
	// The danger colour sits beside the rating in the row. Each name links to the area's page in
	// Medi, because Gmail drops in-page links; an area with no page address links to its short block.
	row := msg.HTML[strings.Index(msg.HTML, "<table"):strings.Index(msg.HTML, "</table>")]
	for _, want := range []string{
		`href="https://medi.example/forecast?latitude=37.48&amp;longitude=-106.8"`, `href="#area-2"`,
		`href="https://medi.example/forecast?latitude=39.53&amp;longitude=-106.21"`,
		"background:#E32321", "background:#FF9933",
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
	// Ties go to the higher low, then the name.
	a, b := redMountainForecast(), redMountainForecast()
	a.Outlook, b.Outlook = outlook(10), outlook(10)
	b.Outlook.Snow7d.LowIn = 8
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
	// The danger by elevation stays in the full text at the end.
	_, full, _ := strings.Cut(msg.Body, "Full forecasts")
	if !strings.Contains(full, "Danger by elevation") {
		t.Error("the full text lost its danger by elevation")
	}
}

func TestComposePutsTheAreasLinkThenTheFullTextAtTheEnd(t *testing.T) {
	list := threeAreas()
	list[1].Forecast.Discussion = disc("GJT", "Snow tonight.")
	list[2].Forecast.Town = &TownForecast{Town: "Pagosa Springs", Periods: []TownPeriod{{Name: "Tonight", Text: "Snow."}}}
	list[2].Forecast.Alerts = []Alert{{Type: "warning", Name: "snowfall warning", Text: "Up to 30 cm."}}
	msg := compose(t, list...)
	html, hrefs := visibleText(t, msg.HTML)
	for name, part := range map[string]string{"text": msg.Body, "html": html} {
		inOrder(t, name, part, overviewTitle, "Wolf Creek Pass", "Bottom line", "Alerts", "Warning: snowfall warning", "Open in Medi",
			"Red Mountain Pass", "Bottom line", "Vail Pass", "The avalanche center is off-season.",
			"See all areas on the map", "Full forecasts",
			"Wolf Creek Pass", "Full avalanche forecast", "Danger by elevation", "Alerts", "Warning: snowfall warning", "Up to 30 cm.",
			"Town forecast for Pagosa Springs", "Red Mountain Pass", "Full avalanche forecast",
			"Area forecast discussion from NWS GJT", "Snow tonight.", creditLine)
		// The alert's text is only in the full text; the short block has its title.
		if strings.Count(part, "Up to 30 cm.") != 1 {
			t.Errorf("%s part: the alert text shows more than once", name)
		}
	}
	if !strings.Contains(strings.Join(hrefs, " "), "https://medi.example/areas") || !strings.Contains(msg.Body, "See all areas on the map\nhttps://medi.example/areas") {
		t.Errorf("no link to the Areas page: %v", hrefs)
	}
	// Vail Pass has no full text, so the section has no heading for it.
	_, full, _ := strings.Cut(msg.Body, "Full forecasts")
	if strings.Contains(full, "Vail Pass") {
		t.Errorf("an area with no full text has a heading in the full text:\n%s", full)
	}
}

func TestComposeLeavesOutTheAreasLinkWithoutAPortal(t *testing.T) {
	msg := compose(t, AreaForecast{redMountain, redMountainForecast()})
	if strings.Contains(msg.Body, "See all areas on the map") || strings.Contains(msg.HTML, "See all areas on the map") {
		t.Fatal("an Areas link with no portal address")
	}
}

// overviewAndBlocks is the HTML part up to the full text: what Compose never shortens.
func overviewAndBlocks(t *testing.T, msg Message) string {
	t.Helper()
	i := strings.Index(msg.HTML, ">Full forecasts<")
	if i < 0 {
		// A step with nothing left in the full text has no section; the footer follows the blocks.
		i = strings.Index(msg.HTML, creditLine)
	}
	if i < 0 {
		t.Fatal("no full text section and no footer")
	}
	return msg.HTML[:strings.LastIndex(msg.HTML[:i], "</div>")]
}

func TestComposeShortensOnlyTheFullTextToFit(t *testing.T) {
	var list []AreaForecast
	for i := range 25 {
		fc := longForecast()
		fc.Outlook = outlook(float64(i))
		fc.Avalanche.Problems = []Problem{{Name: "Wind Slab", Likelihood: "Likely", SizeMin: f(1), SizeMax: f(2)}}
		list = append(list, AreaForecast{Area{Name: "Area " + strconv.Itoa(i)}, fc})
	}
	sortByWeekSnow(list)
	whole, err := render("a@example.com", list, textSteps[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(whole.HTML) < MaxHTMLBytes {
		t.Fatalf("the test needs an email over %d bytes, got %d", MaxHTMLBytes, len(whole.HTML))
	}
	msg := compose(t, list...)
	if got, want := overviewAndBlocks(t, msg), overviewAndBlocks(t, whole); got != want {
		t.Fatal("Compose shortened the overview table or a short block to fit")
	}
	if rows := tableRows(t, msg.HTML); len(rows) != 26 {
		t.Fatalf("%d table rows, want a header and 25", len(rows))
	}
	if !strings.Contains(msg.Body, fullLeftOut) {
		t.Fatal("the full text is left out without a sentence saying so")
	}
	// The table and blocks never shrink, so with 25 full areas both parts must still fit what the
	// mailers accept together (smtpmail.MaxBodyBytes, resendmail.MaxBodyBytes).
	if n := len(msg.HTML) + len(msg.Body); n > 192<<10 {
		t.Fatalf("25 areas: both parts are %d bytes, over the mailers' 192 KB", n)
	}
	// Every step keeps the overview and the blocks whole.
	for i, step := range textSteps {
		m, err := render("a@example.com", list, step)
		if err != nil {
			t.Fatal(err)
		}
		if overviewAndBlocks(t, m) != overviewAndBlocks(t, whole) {
			t.Errorf("step %d changes the overview or a short block", i)
		}
	}
}

// emPerChar is about how wide one character of Sofia Sans or a system sans is, in em: digits and the
// en dash are tabular, about 0.55 em; 0.6 em leaves room for wider letters.
const emPerChar = 0.6

var fontSize = regexp.MustCompile(`font-size:\s*([0-9.]+)px`)

// minContentPx estimates a cell's narrowest width: its longest word, as browsers wrap at spaces and
// after an en dash, plus the swatch beside a rating. Names may also wrap anywhere (overflow-wrap).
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
	list := threeAreas()
	list = append(list, AreaForecast{Area{Name: "Rogers Pass, Glacier National Park"}, Forecast{Outlook: &Outlook{
		Snow24h: &SnowSpan{0.3, 12.4}, Snow3d: &SnowSpan{10.2, 38.6}, Snow7d: &SnowSpan{0.04, 104}, GustMph: f(102), GustFrom: "WNW"},
		Avalanche: Avalanche{Bands: []Band{{Name: "Above treeline", Level: 3}}}, Warning: true}})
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
	const cellPadding, swatch = 8, 20 // 4 px each side; 14 px swatch and its 6 px margin
	widest := make([]float64, 5)
	for _, row := range tableRows(t, msg.HTML) {
		if len(row) != 5 {
			t.Fatalf("row %q has %d cells, want 5", row, len(row))
		}
		for i, cell := range row {
			w := minContentPx(cell, px) + cellPadding
			if i == 0 {
				// The name wraps anywhere; the rating's word and the swatch with its number don't.
				w = max(minContentPx("Considerable", px), swatch+minContentPx("3", px)) + cellPadding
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
		low, high float64
		want      string
	}{{0, 0, "0″"}, {0, 0.04, "0″"}, {0.04, 0.6, "0–0.6″"}, {0.3, 0.96, "0.3–1″"}, {2.04, 8.96, "2–9″"}, {10.4, 10.2, "10″"}, {0.2, 104.4, "0.2–104″"}} {
		if got := snowCell(&SnowSpan{c.low, c.high}); got != c.want {
			t.Errorf("snowCell(%v, %v) = %q, want %q", c.low, c.high, got, c.want)
		}
	}
	if snowCell(nil) != dash {
		t.Error("a missing range is not a dash")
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
	for _, want := range []string{`<span role="img" aria-label="2 to 9 inches">2–9″</span>`,
		`<span role="img" aria-label="0 to 0.6 inches">0–0.6″</span>`} {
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
	if !strings.Contains(msg.Body, `Snow 24 h 0–0.6", 3 days 2–9"`) {
		t.Errorf("plain text has no straight-quote inches:\n%s", msg.Body)
	}
	if strings.Contains(msg.Body, inchMark) {
		t.Error("plain text has the double prime")
	}
}

func TestSpokenInchesSaysTheUnitInWords(t *testing.T) {
	for in, want := range map[string]string{
		"2–9″": "2 to 9 inches", "1″": "1 inch", "0.6″": "0.6 inches",
		"Mon Dec 28: 2.0–9.0″ of snow": "Mon Dec 28: 2.0 to 9.0 inches of snow", "–": "–",
	} {
		if got := spokenInches(in); got != want {
			t.Errorf("spokenInches(%q) = %q, want %q", in, got, want)
		}
	}
	if hasInches("–") || !hasInches("10″") {
		t.Error("hasInches is wrong")
	}
}
