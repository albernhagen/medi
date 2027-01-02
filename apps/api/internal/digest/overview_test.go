package digest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

// outlook averages week inches over 7 days and half as much again over 14, with wind and gusts today.
func outlook(week float64) *Outlook {
	return &Outlook{Snow24h: snowSpan(0.34, 0, 0.6, 1.2), Snow3d: snowSpan(5.7, 3.9, 8.2, 14), Snow7d: snowSpan(week, week/2, week*1.5, week*2),
		Snow14dIn: f(week * 1.5), Wind: Wind{AverageMph: f(14.2), GustMph: f(31.6), GustFrom: "W", GustAt: gustAt}}
}

// gustAt is 2 PM in Denver on the day of redMountainForecast.
var gustAt = time.Date(2026, 12, 27, 14, 0, 0, 0, time.FixedZone("MST", -7*3600))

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

// attr is an element's attribute, or "".
func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// overviewRows is each row of the HTML part's table that shows, as its cells' text. Stacked, as a phone or a
// mail app without the style sheet shows it, is what the inline styles alone give. Otherwise it is the
// columns of a wide screen: everything but the stacked form's labels, the spans with no class. The browser test
// (apps/web/e2e/daily-email.spec.ts) checks the same two forms as Chromium draws them.
func overviewRows(t *testing.T, doc string, stacked bool) [][]string {
	t.Helper()
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	var cell strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		class := attr(n, "class")
		if stacked && strings.Contains(attr(n, "style"), "display:none") || !stacked && n.Data == "span" && class == "" {
			return
		}
		switch {
		case n.Type == html.TextNode:
			cell.WriteString(n.Data)
		case n.Data == "tr":
			rows = append(rows, nil)
		case n.Data == "td" || n.Data == "th":
			cell.Reset()
		case n.Data == "br" || !stacked && (class == "b" || class == "q"):
			cell.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Data == "td" || n.Data == "th" {
			rows[len(rows)-1] = append(rows[len(rows)-1], strings.Join(strings.Fields(cell.String()), " "))
		}
	}
	walk(root)
	return rows
}

// tableRows is the table's rows as columns, the headings first.
func tableRows(t *testing.T, doc string) [][]string {
	t.Helper()
	return overviewRows(t, doc, false)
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
		{"Area and danger", "24 h", "3 days", "7 days", "14 days", "Wind today, notes"},
		{"Red Mountain Pass Today 2 Moderate Tomorrow 3 Considerable", "0.3″ 0–0.6″", "6″ 4–8″", "12″ 6–18″", "18″",
			"14 mph, gusts 32 W at 2 PM Good snow: 6″ of dry snow by Friday, light wind"},
		{"Vail Pass Today – Tomorrow –", "–", "–", "–", "–", "–"},
		{"Wolf Creek Pass Today 4 High Tomorrow – Warning", "0.3″ 0–0.6″", "6″ 4–8″", "20″ 10–30″", "30″",
			"14 mph, gusts 32 W at 2 PM Rain possible Thu afternoon"},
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
		"Red Mountain Pass\nDanger today 2 Moderate, tomorrow 3 Considerable. Snow 24 h 0.3\" (likely 0–0.6\"), 3 days 6\" (likely 4–8\"), 7 days 12\" (likely 6–18\"), 14 days 18\". Wind 14 mph, gusts 32 W at 2 PM. Good snow: 6\" of dry snow by Friday, light wind.\n",
		"Vail Pass\nDanger today –, tomorrow –. Snow 24 h –, 3 days –, 7 days –, 14 days –. Wind –.\n",
		"Wolf Creek Pass\nDanger today 4 High, tomorrow –. Snow 24 h 0.3\" (likely 0–0.6\"), 3 days 6\" (likely 4–8\"), 7 days 20\" (likely 10–30\"), 14 days 30\". Wind 14 mph, gusts 32 W at 2 PM. Warning. Rain possible Thu afternoon.\n")
	// The colour of the higher day's danger is the row's left border, beside its number and word. Each name links to the area's page in
	// Medi, because Gmail drops in-page links; an area with no page address links to its short block.
	row := msg.HTML[strings.Index(msg.HTML, "<table"):strings.Index(msg.HTML, "</table>")]
	for _, want := range []string{
		`href="https://medi.example/forecast?latitude=37.48&amp;longitude=-106.8"`, `href="#area-1"`,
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

// On a phone each area is a block: name and danger, the snow averages with their periods, then the wind and notes.
// The inline styles alone give it, so it also holds where the mail app drops the style sheet.
func TestComposeGivenANarrowScreenThenEachAreaIsAStackedBlock(t *testing.T) {
	got := overviewRows(t, compose(t, threeAreas()...).HTML, true)
	want := []string{
		"Red Mountain Pass · Today 2 Moderate · Tomorrow 3 Considerable | 24 h 0.3″ | · 3 d 6″ | · 7 d 12″ | · 14 d 18″ | Wind 14 mph, gusts 32 W at 2 PM Good snow: 6″ of dry snow by Friday, light wind",
		"Vail Pass · Today – · Tomorrow – | 24 h – | · 3 d – | · 7 d – | · 14 d – | Wind –",
		"Wolf Creek Pass · Today 4 High · Tomorrow – · Warning | 24 h 0.3″ | · 3 d 6″ | · 7 d 20″ | · 14 d 30″ | Wind 14 mph, gusts 32 W at 2 PM Rain possible Thu afternoon",
	}
	if len(got) != len(want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for i := range want {
		if row := strings.Join(got[i], " | "); row != want[i] {
			t.Errorf("row %d: %q, want %q", i, row, want[i])
		}
	}
}

func TestWindLeavesOutOnlyWhatIsMissing(t *testing.T) {
	both := Wind{AverageMph: f(14.2), GustMph: f(31.6), GustFrom: "W", GustAt: gustAt}
	for name, c := range map[string]struct {
		change         func(*Wind)
		inches, metric string
	}{
		"nothing missing": {func(*Wind) {}, "14 mph, gusts 32 W at 2 PM", "23 km/h, gusts 51 W at 2 PM"},
		"no average":      {func(w *Wind) { w.AverageMph = nil }, "gusts 32 mph W at 2 PM", "gusts 51 km/h W at 2 PM"},
		"no gust":         {func(w *Wind) { w.GustMph = nil }, "14 mph", "23 km/h"},
		"no direction":    {func(w *Wind) { w.GustFrom = "" }, "14 mph, gusts 32 at 2 PM", "23 km/h, gusts 51 at 2 PM"},
		"no wind or gust": {func(w *Wind) { w.AverageMph, w.GustMph = nil, nil }, "–", "–"},
		"nothing":         {func(w *Wind) { *w = Wind{} }, "–", "–"},
		"calm":            {func(w *Wind) { w.AverageMph = f(0) }, "0 mph, gusts 32 W at 2 PM", "0 km/h, gusts 51 W at 2 PM"},
		"at midnight":     {func(w *Wind) { w.GustAt = gustAt.Add(-14 * time.Hour) }, "14 mph, gusts 32 W at 12 AM", "23 km/h, gusts 51 W at 12 AM"},
	} {
		w := both
		c.change(&w)
		if got := (units{}).wind(w); got != c.inches {
			t.Errorf("%s: %q, want %q", name, got, c.inches)
		}
		if got := metric.wind(w); got != c.metric {
			t.Errorf("%s, metric: %q, want %q", name, got, c.metric)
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
	if got := strings.Join(tableRows(t, failed.HTML)[1], " | "); got != "Vail Pass Today – Tomorrow – | – | – | – | – | –" || strings.Contains(failed.HTML, "#E32321") {
		t.Errorf("failed area's row %q", got)
	}
}

// One period the models don't cover is a dash, and the others still show.
func TestComposeGivenAMissingPeriodThenADashNeverZero(t *testing.T) {
	fc := redMountainForecast()
	fc.Outlook = &Outlook{Snow24h: snowSpan(0, 0, 0, 0), Snow3d: snowSpan(1, 0.5, 2, 3)}
	msg := compose(t, AreaForecast{vail, fc})
	if got := strings.Join(tableRows(t, msg.HTML)[1][1:], " | "); got != "0″ 0″ | 1″ 0.5–2″ | – | – | –" {
		t.Errorf("snow cells %q", got)
	}
	if !strings.Contains(msg.Body, `Snow 24 h 0" (likely 0"), 3 days 1" (likely 0.5–2"), 7 days –, 14 days –. Wind –.`) {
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

// A to Z whatever the case, accents, snow or a failed read, in the table and in the blocks below it.
func TestComposeOrdersTheTableAndTheBlocksByName(t *testing.T) {
	failed := Forecast{Failed: true, Outlook: outlook(99), DangerToday: 4}
	var list []AreaForecast
	for i, name := range []string{"vail Pass", "Écrins", "Zermatt", "alta", "Eagle", "Ecrins Nord", "Berthoud Pass"} {
		fc := redMountainForecast()
		fc.Outlook = outlook(float64(i))
		if name == "Eagle" {
			fc = failed
		}
		list = append(list, AreaForecast{Area{Name: name}, fc})
	}
	order := []string{"alta", "Berthoud Pass", "Eagle", "Écrins", "Ecrins Nord", "vail Pass", "Zermatt"}
	msg := compose(t, list...)
	rows := tableRows(t, msg.HTML)[1:]
	for i, name := range order {
		if !strings.HasPrefix(rows[i][0], name+" Today") {
			t.Errorf("row %d is %q, want %s", i, rows[i][0], name)
		}
		if !strings.Contains(block(t, msg.HTML, "area-"+strconv.Itoa(i+1)), ">"+name+"</h2>") {
			t.Errorf("block %d isn't %s", i+1, name)
		}
	}
	if got := strings.Join(rows[2], " | "); got != "Eagle Today – Tomorrow – | – | – | – | – | –" {
		t.Errorf("the failed area's row is %q, want dashes", got)
	}
	table, blocks, _ := strings.Cut(msg.Body, "-----")
	for name, part := range map[string]string{"table": table, "blocks": blocks} {
		lines := make([]string, len(order))
		for i, n := range order {
			lines[i] = "\n" + n + "\n"
		}
		inOrder(t, "text "+name, part, lines...)
	}
	// Names that differ only in case keep their order.
	same := []AreaForecast{{Area: Area{Name: "b"}}, {Area: Area{Name: "ALTA"}}, {Area: Area{Name: "alta"}}}
	sortByName(same)
	if same[0].Area.Name != "ALTA" || same[1].Area.Name != "alta" {
		t.Errorf("order %+v, want ALTA, alta, b", same)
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
	red := block(t, msg.HTML, "area-1")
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
		inOrder(t, name, part, overviewTitle, "Red Mountain Pass", "Bottom line", "Vail Pass", "The avalanche center is off-season.",
			"Wolf Creek Pass", "Bottom line", "Alerts", "Warning: snowfall warning", "Open in Medi",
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

// phoneAreas is threeAreas and the rows that are hardest to fit on a phone: the widest numbers with every note, a
// 60-character name with nowhere to break, and an area whose forecast failed.
func phoneAreas() []AreaForecast {
	list := threeAreas()
	list[1].Forecast.Outlook.GoodSnowIn, list[1].Forecast.Outlook.GoodSnowDay = 6.2, "Friday"
	return append(list,
		AreaForecast{Area{Name: "Rogers Pass, Glacier National Park"}, Forecast{Outlook: &Outlook{
			Snow24h: snowSpan(16.1, 10.3, 22.4, 30), Snow3d: snowSpan(54, 40.2, 68.6, 90), Snow7d: snowSpan(102, 100.2, 104, 140), Snow14dIn: f(154),
			Wind:     Wind{AverageMph: f(64), GustMph: f(112), GustFrom: "WNW", GustAt: gustAt.Add(-2 * time.Hour)},
			ThawNote: "Rain possible Wednesday afternoon", GoodSnow: "102″ of dry snow by Wednesday, light wind", GoodSnowIn: 102, GoodSnowDay: "Wednesday"},
			DangerToday: 3, DangerTomorrow: 3, Warning: true, Reported: reported(6, f(2.5))}},
		AreaForecast{Area{Name: strings.Repeat("Longname", 8)[:60]}, quietForecast()},
		AreaForecast{Area{Name: "Écrins"}, Forecast{Failed: true}})
}

// The emails in testdata are what Chromium draws at phone and desktop width, with and without the style sheet,
// in apps/web/e2e/daily-email.spec.ts. This holds them to what the template writes. After a change, rewrite
// them with: MEDI_UPDATE_EMAILS=1 go test ./internal/digest -run TestTheBrowserTestsEmails
func TestTheBrowserTestsEmailsAreWhatTheTemplateWrites(t *testing.T) {
	for name, compose := range map[string]func(*testing.T, ...AreaForecast) Message{"inches": compose, "metric": composeMetric} {
		path := filepath.Join("testdata", "email-"+name+".html")
		got := compose(t, phoneAreas()...).HTML
		if os.Getenv("MEDI_UPDATE_EMAILS") != "" {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		saved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(saved) != got {
			t.Errorf("%s is not what the template writes; see this test's comment", path)
		}
	}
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
	for _, want := range []string{`<b role="img" aria-label="6 inches">6″</b>`,
		`<span class="q" role="img" aria-label="likely 0 to 0.6 inches" style="display:none">0–0.6″</span>`} {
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
