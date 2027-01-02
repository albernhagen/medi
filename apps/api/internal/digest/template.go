package digest

import (
	"bytes"
	"cmp"
	"fmt"
	htmltemplate "html/template"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// MaxKeyMessageRunes caps one area's bottom line (MEDI-472). The email is a short daily read: it
// quotes the start and says the rest is in Medi and on the center's page.
const MaxKeyMessageRunes = 400

// MaxHTMLBytes is the HTML part's target size. Gmail clips a message over about 102 KB, hiding the
// rest behind a link. Compose ends the short blocks early only when the email would reach it.
const MaxHTMLBytes = 100_000

// The quiet-area rule (MEDI-472): an area with no warning or alert, danger at most quietDanger in
// every band (or no rating), and less than quietSnowIn of snow at the top of the model range for the
// next 3 days gets a row in the table and a name in the quiet line, but no block.
const (
	quietDanger = 2
	quietSnowIn = 1.0
)

// MaxWeatherDays caps the weather lines per area.
const MaxWeatherDays = 3

// MaxEmailDays is the furthest day the email ever gives a line of its own, counting today as day 1
// (MEDI-342). The web page shows the models' snow to day 14 (MEDI-619); emailDays holds every per-day list
// in the email to day 7. Only the overview's 14-day snow total goes further (MEDI-767).
const MaxEmailDays = 7

// emailDays is how many days a per-day list in the email shows when it wants `want`: never more
// than MaxEmailDays, whatever a list's own cap is raised to.
func emailDays(want int) int {
	return min(want, MaxEmailDays)
}

// Forecast is what the digest shows for one area besides its name. The zero Forecast shows nothing
// but the area's name and a sentence that the forecast is missing.
type Forecast struct {
	// Failed means the area's forecast could not be read; the area shows one sentence instead.
	Failed    bool
	Avalanche Avalanche
	// Summary is the AI summary. Empty leaves the summary section out.
	Summary string
	// SummaryMadeAt is when the AI summary was made; zero when unknown.
	SummaryMadeAt time.Time
	// Video is the newest summary of what Chris Tomer says for the area (MEDI-408); nil leaves it out.
	Video *Video
	// Weather is one entry per day, earliest first.
	Weather []WeatherDay
	// WeatherSource and WeatherURL name and link the weather source's own page for the area, such as
	// "NWS forecast". Empty leaves the link out.
	WeatherSource string
	WeatherURL    string
	// WeatherNote is one sentence when there is no weather, such as "The weather source failed."
	WeatherNote string
	// NotOut means the area's avalanche forecast for today was not out when the digest was sent, past
	// the cutoff. The email names these areas in a note at the top, but for one whose block says that an
	// older forecast is still in force, or has today's after all (the run's lookup failed, the read worked).
	NotOut bool
	// Stopped means there is no avalanche forecast for today and the run did not wait for one: the
	// center's newest is older than the day before, or it has none. The note at the top leaves the area
	// out, and the area is never quiet, so its block keeps the sentence saying so.
	Stopped bool
	// Discussion is the NWS forecast discussion for a US area; nil for a Canadian area or when it
	// could not be read. Since MEDI-472 the email does not quote it: each block links to the area's
	// discussion section in Medi. The office, Town and its note still pick that link's words.
	Discussion *Discussion
	// DiscussionNote is one sentence when a US area has no discussion.
	DiscussionNote string
	// Town is Environment Canada's town forecast for a Canadian area; nil otherwise.
	Town *TownForecast
	// TownNote is one sentence when a Canadian area has no town forecast.
	TownNote string
	// Alerts are the active weather alerts, most severe first: Environment Canada's for a Canadian area,
	// the NWS warnings and watches for a US one. AlertsNote is one sentence when Medi
	// does not have them.
	Alerts     []Alert
	AlertsNote string
	// Outlook is the area's snow, wind and notes for the overview table (MEDI-305); nil shows dashes.
	Outlook *Outlook
	// DangerToday and DangerTomorrow are each day's highest danger for the overview table, 1 to 5; 0
	// when the day has no current rating (MEDI-638).
	DangerToday, DangerTomorrow int
	// Reported is the avalanches reported near the area in the last 7 days; nil when none was, or Medi can't say.
	Reported *Reported
	// Warning is true when a warning is in effect, such as an avalanche center's warning notice. A
	// weather alert of type warning counts too, whatever this says.
	Warning bool
}

// Reported counts the avalanches reported within reportedKm of an area in the last 7 days (MEDI-694). The email
// is the same for everyone who saved the area, so only sources every account may see are counted.
type Reported struct {
	Avalanches int
	// LargestSize is the largest destructive size; nil when no report has one.
	LargestSize *float64
	// Sources are credited at the foot of the email.
	Sources []ReportSource
}

// ReportSource is a source of avalanche reports and its page.
type ReportSource struct{ Name, URL string }

// Video is the newest stored summary of a Chris Tomer "Mountain Weather Update" video for one area. An
// empty field is not shown, and neither is the section when all are empty.
type Video struct {
	Takeaway           string
	Storms             []VideoStorm
	Amounts            string
	DependsOn          string
	Changed            string
	WindAndTemperature string
	// RestOfState is what he says for the other parts of State, the area's state or province. The email shows it
	// once a state.
	RestOfState, State string
	// URL is the video on YouTube.
	URL string
	// PublishedAt is when the video came out; zero when unknown.
	PublishedAt time.Time
	// NewerURL and NewerPublishedAt are a newer video Medi has no summary of for the area; empty when there is none.
	NewerURL         string
	NewerPublishedAt time.Time
	// TimeZone is the area's IANA zone, for the video's day and time.
	TimeZone string
}

// VideoStorm is one storm he names: its dates and what he says of it.
type VideoStorm struct{ When, What string }

// Outlook is the area glance's snow over the next 24 hours, 3 days and 7 days, from the current hour,
// with its wind and notes (MEDI-293, MEDI-638). A nil span is missing and shows a dash.
type Outlook struct {
	Snow24h, Snow3d, Snow7d *SnowSpan
	// Snow14dIn is the models' average snow to the end of the forecast's 14th day, in inches; nil when it is
	// missing. It has no likely range: few models reach that far (MEDI-767).
	Snow14dIn *float64
	Wind      Wind
	// ThawNote is when rain or a thaw may come in the next 3 days, such as "Rain possible Thu afternoon";
	// empty for none.
	ThawNote string
	// GoodSnow is why the next 3 days are good snow, such as "9″ of dry snow by Friday, light wind"; empty
	// when they aren't.
	GoodSnow string
	// GoodSnowIn and GoodSnowDay are that sentence's snow in inches, before rounding, and its day, such as
	// "Friday"; zero and empty without one. A metric email writes its own sentence from them.
	GoodSnowIn  float64
	GoodSnowDay string
}

// Wind is today's wind at the area. Each part can be missing on its own; the zero Wind shows a dash.
type Wind struct {
	// AverageMph is the daytime average, and GustMph the day's strongest gust; nil when missing.
	AverageMph, GustMph *float64
	// GustFrom is where that gust comes from, such as "W"; empty when unknown.
	GustFrom string
	// GustAt is the hour it comes, in the area's time zone.
	GustAt time.Time
}

// SnowSpan is the models' snow over a window, in inches.
type SnowSpan struct {
	// AverageIn is the models' average, the table's main number; LikelyLowIn and LikelyHighIn are the
	// likely range (25% to 75% of the models) under it.
	AverageIn, LikelyLowIn, LikelyHighIn float64
	// HighIn is the highest model, which the quiet-area rule reads.
	HighIn float64
}

// Discussion is an NWS office's forecast discussion. Text is already reduced to plain text by the
// sanitizer.
type Discussion struct {
	// OfficeID is the forecast office, such as "GJT"; areas with the same one share the discussion.
	OfficeID string
	// OfficeName is the office's place name, such as "Grand Junction"; empty when unknown.
	OfficeName string
	// IssuedAt is when the office issued it; zero when unknown. TimeZone is an IANA zone to show it in.
	IssuedAt time.Time
	TimeZone string
	Text     string
	// Cut means the text was already shortened before it got here.
	Cut bool
}

// TownForecast is Environment Canada's text forecast for the town nearest the area.
type TownForecast struct {
	Town       string
	DistanceKm int
	IssuedAt   time.Time
	TimeZone   string
	Periods    []TownPeriod
	// Cut means a period's text was already shortened.
	Cut bool
}

// TownPeriod is one period's text, such as "Tonight".
type TownPeriod struct {
	Name string
	Text string
}

// Alert is one weather alert, from Environment Canada or NWS.
type Alert struct {
	// Type is warning, watch, advisory or statement.
	Type      string
	Name      string
	Text      string
	ExpiresAt time.Time
	TimeZone  string
	// Cut means the text was already shortened.
	Cut bool
}

// Avalanche is the area's avalanche forecast as the digest shows it.
type Avalanche struct {
	// Center and Zone name the source, such as "CAIC" and "Northern San Juan".
	Center string
	Zone   string
	// URL is the center's page for this forecast.
	URL string
	// Note is one sentence when there is no current rating, such as "No avalanche forecast is
	// published now." A Note hides the danger bands.
	Note string
	// Notices names each avalanche warning, watch and special bulletin in effect, a warning first, such as
	// "Avalanche watch". The email names them and links to the center; it never quotes their text.
	Notices []string
	// Bands are today's ratings, top band first.
	Bands []Band
	// KeyMessages is the center's bottom line, already reduced to plain text by the sanitizer.
	KeyMessages string
	// Problems are today's avalanche problems, most important first, for the area's short block.
	Problems []Problem
	// PublishedAt and ExpiresAt are when the forecast was published and when it expires; zero when
	// unknown. TimeZone is the area's IANA zone, for showing them.
	PublishedAt time.Time
	ExpiresAt   time.Time
	TimeZone    string
	// Full is the center's whole forecast; non-nil only with a current rating. Since MEDI-472 the
	// email does not quote it: each block links to the area's avalanche section in Medi.
	Full *FullForecast
}

// FullForecast is every text field of the center's forecast, already reduced to plain text by the
// sanitizer.
type FullForecast struct {
	// Days are the danger ratings by elevation, one entry per day the center rates.
	Days []DangerDay
	// Sections are the center's texts in order, such as the bottom line and each problem.
	Sections []TextSection
	// Cut says the source text was longer than Medi keeps, so the rest is on the center's page.
	Cut bool
	// RegionalDiscussionURL links CAIC's Regional Discussion page. Since MEDI-472 the email quotes
	// no full text, so nobody's email reads or quotes the discussion itself.
	RegionalDiscussionURL string
}

// DangerDay is one day's ratings, top band first. Label names the day, such as "Sun Dec 27".
type DangerDay struct {
	Label string
	Bands []Band
}

// TextSection is one titled text. Body is plain text; blank lines and line breaks split paragraphs.
type TextSection struct {
	Heading string
	Body    string
}

// Problem is one avalanche problem as the center names it. Likelihood is the center's word, such as
// "Likely"; SizeMin and SizeMax are on the destructive size scale, 1 to 5, nil when not given.
type Problem struct {
	Name             string
	Likelihood       string
	SizeMin, SizeMax *float64
}

// Band is one elevation band's rating. Level 1 to 5 is rated; anything else shows "No rating".
type Band struct {
	Name  string
	Level int
}

// WeatherDay is one day of key weather across the models: the lowest and highest snow total and
// gust. A nil value is missing.
type WeatherDay struct {
	// Date is YYYY-MM-DD. Today marks the day it is now at the area.
	Date       string
	Today      bool
	SnowLowIn  *float64
	SnowHighIn *float64
	// SnowType is what kind of snow it is in one word, such as "Light" or "Rain and snow", the same as on
	// the forecast page (MEDI-426). Empty with too little snow and no rain.
	SnowType    string
	GustLowMph  *float64
	GustHighMph *float64
	// WindFrom is the direction most models give, such as "NW".
	WindFrom string
}

// AreaForecast is one area with its forecast.
type AreaForecast struct {
	Area     Area
	Forecast Forecast
}

// danger holds the North American Public Avalanche Danger Scale's words and colours (design.md).
var danger = map[int]struct{ word, colour string }{
	1: {"Low", "#55B64F"},
	2: {"Moderate", "#F4E500"},
	3: {"Considerable", "#FF9933"},
	4: {"High", "#E32321"},
	5: {"Extreme", "#000000"},
}

// Credit lines, the same in both parts.
const (
	openMeteoURL = "https://open-meteo.com/"
	ccByURL      = "https://creativecommons.org/licenses/by/4.0/"
	failedLine   = "Medi could not read this area's forecast this morning. Open Medi to see it."
	cutLine      = "The center's message continues on its page."
	creditLine   = "Avalanche danger and bottom lines are quoted from each avalanche center."
	ecccCredit   = "Data Source: Environment and Climate Change Canada"
	ecccURL      = "https://eccc-msc.github.io/open-data/licence/readme_en/"
	reportCredit = "Avalanche reports from "
	summaryNote  = "Written by AI from the forecasts. Read the avalanche center's forecast before you go."
	// notificationsLink is the words of the footer's link to the Notifications page.
	notificationsLink = "Choose what Medi sends you"
	// moreNote follows the names of the areas with no room for a block.
	moreNote = "Their rows above have today's danger and snow. Open each in Medi for the rest."
	// quietRule follows the quiet areas' names: what makes an area quiet.
	quietRule       = quietRuleStart + "1 inch" + quietRuleEnd
	quietRuleMetric = quietRuleStart + "2.5 cm" + quietRuleEnd
	quietRuleStart  = "No warning or alert, danger 2 Moderate or lower or no rating, and under "
	quietRuleEnd    = " of snow in the next 3 days."
)

// view is what both templates render. Every string is final: cleaned, cut and worded.
type view struct {
	Count string
	// Metric picks the metric wording of the sentences that are part of the templates.
	Metric bool
	// NotOut is the note naming the areas whose avalanche forecast was not out; empty for none.
	NotOut string
	// OpenMeteo is true when any area shows Open-Meteo weather, which needs the credit.
	OpenMeteo bool
	// ECCC is true when any row or block draws on Environment Canada's alerts, whose licence asks for the
	// credit.
	ECCC bool
	// ReportSources are the sources of the avalanche reports counted in any block, each once.
	ReportSources []ReportSource
	// Rows is the overview table, one row per area, in order.
	Rows []rowView
	// Areas are the short blocks, in the table's order, quiet areas left out.
	Areas []areaView
	// Quiet names the quiet areas in one line, such as "Quiet today: Alta, Vail Pass."; empty for none.
	Quiet string
	// More names the busy areas past the last block that fits the size limit; empty for none.
	More string
	// AreasURL is the portal's Areas page; empty leaves the link out.
	AreasURL string
	// NotificationsURL is the portal's Notifications page; empty leaves the link out.
	NotificationsURL string
}

// rowView is one row of the overview table, every string final.
type rowView struct {
	// Link is where the area's name goes: its page in Medi, or with no portal address the short
	// block below ("#area-1") or, for an area with no block, the lines naming them ("#rest"). Gmail drops in-page
	// links, so the page is the link that always works.
	Link string
	Name string
	// Today and Tomorrow are each day's highest danger, such as "3 Considerable", or "–" when it has no
	// current rating.
	Today, Tomorrow string
	// Edge is the colour of the row's left border: the danger colour of the higher of the two days, or
	// the email's white ground when neither is rated.
	Edge                             string
	Snow24h, Snow3d, Snow7d, Snow14d snowView
	// Wind is today's wind in one line, such as "14 mph, gusts 32 W at 2 PM", or "–".
	Wind string
	// Warning is "Warning" when one is in effect, else the name of a watch or special bulletin, else empty.
	Warning string
	// Thaw is the rain or thaw note and GoodSnow the good-snow label's reason; empty for none.
	Thaw, GoodSnow string
}

// snowView is one snow cell: the average, such as "6″", over the likely range, such as "5–8″". A missing
// period is "–" with no range, and the 14-day one never has a range.
type snowView struct{ Average, Likely string }

// videoView is the video section, every string final.
type videoView struct {
	Takeaway string // empty when only lines are shown
	Lines    []videoLine
	Note     string // "Chris Tomer, yesterday 9:08 AM. Summarized by AI from his video."
	URL      string // empty for a bad link
	// Old says the video's day when it is older than yesterday's (MEDI-907): "From his video of Mon, Dec 28. Medi
	// has no newer summary for this area yet." Empty for a newer one.
	Old string
	// Newer names a newer video Medi has no summary of, "Watch his newest video, Thu, Dec 31", and links to it.
	// Both are empty without one.
	Newer, NewerURL string
	// Rest is the label of the line for the rest of the state, such as "Rest of Colorado"; empty without one.
	Rest string
	// PublishedAt is when the video the text is from came out.
	PublishedAt time.Time
}

// onceAState leaves each "Rest of" line in one block: the one from the newest video, since blocks can be from
// different videos (MEDI-907), and the first of those. A section with nothing left to show is taken out.
func onceAState(areas []areaView) {
	keep := map[string]int{} // the block that shows each label
	for i, a := range areas {
		if v := a.Video; v != nil && v.Rest != "" {
			if j, ok := keep[v.Rest]; !ok || v.PublishedAt.After(areas[j].Video.PublishedAt) {
				keep[v.Rest] = i
			}
		}
	}
	for i := range areas {
		v := areas[i].Video
		if v == nil || v.Rest == "" || keep[v.Rest] == i {
			continue
		}
		v.Lines = slices.DeleteFunc(v.Lines, func(l videoLine) bool { return l.Label == v.Rest })
		if v.Takeaway == "" && len(v.Lines) == 0 {
			areas[i].Video = nil
		}
	}
}

// videoLine is a label with its text, one line per storm under "Storms".
type videoLine struct {
	Label string
	Items []string
}

// videoLines are the labelled lines with content, with the forecast page's labels in its order
// (apps/web/app/forecast/video-summary.ts).
func videoLines(v Video) []videoLine {
	var storms []string
	for _, s := range v.Storms {
		storms = append(storms, clean(s.When)+": "+clean(s.What))
	}
	var out []videoLine
	if len(storms) > 0 {
		out = append(out, videoLine{"Storms", storms})
	}
	for _, l := range []struct{ label, text string }{
		{"How much", v.Amounts},
		{restLabel(v), v.RestOfState},
		{"How sure he is", v.DependsOn},
		{"What changed", v.Changed},
		{"Wind and temperature", v.WindAndTemperature},
	} {
		if text := clean(l.text); text != "" && l.label != "" {
			out = append(out, videoLine{l.label, []string{text}})
		}
	}
	return out
}

// restLabel is the label of RestOfState, such as "Rest of Colorado", or "" when either is missing.
func restLabel(v Video) string {
	state := clean(v.State)
	if state == "" || clean(v.RestOfState) == "" {
		return ""
	}
	return "Rest of " + state
}

// areaView is one area's short block, with Chris Tomer's summary (Video) after Summary.
type areaView struct {
	// Anchor is the short block's id, which the overview table links to.
	Anchor string
	Name   string
	// Quiet is true for an area that gets no block (the quiet-area rule).
	Quiet bool
	// Problems are one line each, such as "Wind Slab: likely, small to large (size 1 to 2)".
	Problems []string
	Place    string
	Failed   string
	Notices  []string // "Avalanche watch in effect. Read it on the center's page, linked below."
	Fresh    string   // "Avalanche forecast for today, issued yesterday 4:30 PM."; empty when not known
	NewerDue bool     // Fresh says "for today", but that forecast ends this morning and a newer one is due
	Note     string
	Bands    []bandView
	// Reported is "6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5."; empty for none.
	Reported    string
	Quote       []string
	Cut         string
	Source      string
	URL         string
	LinkText    string
	Summary     string
	SummaryNote string
	Video       *videoView
	Weather     []string
	WeatherNote string
	// AlertTitles is every different alert's title on one line.
	AlertTitles string
	AlertsNote  string
	WeatherLink string
	WeatherURL  string
	PortalURL   string
	// AvalancheURL and DiscussionURL open the area's forecast page in Medi at its avalanche section
	// and its discussion section (the NWS discussion, or Environment Canada's town forecast and
	// alerts); empty with no portal address. DiscussionLink is the second link's words.
	AvalancheURL   string
	DiscussionURL  string
	DiscussionLink string
}

type bandView struct {
	Rating  string // "3 Considerable" or "No rating"
	Name    string // "above treeline"
	Colour  string // empty for no rating
	Outline bool   // Extreme gets an outline, as design.md asks in dark mode
}

// Compose writes the digest for one person (MEDI-305, MEDI-472): an overview table with a row per
// area, by name from A to Z; then a short block per area in the same order, with its danger, the
// start of its bottom line, problems, summary, weather, alert titles and links into Medi for the full
// text; then one line naming the quiet areas, which get no block; then a link to the Areas page. The
// email carries no full forecast text: each block links to it in Medi. Text from the store and the
// sources is stripped of control characters; the HTML template escapes it.
//
// Gmail clips a message over about 102 KB. Only when the email would still reach MaxHTMLBytes (many
// busy areas, each at its limits) does it end the blocks early: the areas past the last block that
// fits keep their table row and are named in one line, like the quiet areas.
//
// now is when the email is sent, which "today" and "yesterday" in its freshness lines count from. Snow is in
// inches and gusts in mph; a run writes each person's own units (Units).
func Compose(to string, list []AreaForecast, now time.Time) (Message, error) {
	return writeEmail(to, list, now, false, units{})
}

// writeEmail is Compose for a person who may have areas left out of the email because their daily email is
// off (MEDI-586), in that person's units. With someLeftOut the opening line counts only the areas in the email.
func writeEmail(to string, list []AreaForecast, now time.Time, someLeftOut bool, u units) (Message, error) {
	sorted := append([]AreaForecast(nil), list...)
	sortByName(sorted)
	var msg Message
	for blocks := len(sorted); blocks >= 0; blocks-- {
		var err error
		msg, err = render(to, sorted, now, blocks, someLeftOut, u)
		if err != nil || len(msg.HTML) < MaxHTMLBytes {
			return msg, err
		}
	}
	return msg, nil
}

// render writes both parts, with at most maxBlocks short blocks.
func render(to string, sorted []AreaForecast, now time.Time, maxBlocks int, someLeftOut bool, u units) (Message, error) {
	v := view{Count: fmt.Sprintf("You have %d saved areas in Medi.", len(sorted)), Metric: u.metric}
	switch {
	case someLeftOut:
		v.Count = fmt.Sprintf("This email covers %d of your saved areas.", len(sorted))
	case len(sorted) == 1:
		v.Count = "You have 1 saved area in Medi."
	}
	var notOut, quiet, more []string
	v.AreasURL, v.NotificationsURL = portalPage(sorted, "/areas"), portalPage(sorted, "/notifications")
	for _, ar := range sorted {
		area := areaOf(ar, now, u)
		if !area.Quiet && len(v.Areas) < maxBlocks {
			area.Anchor = fmt.Sprintf("area-%d", len(v.Areas)+1)
		}
		v.Rows = append(v.Rows, rowOf(ar, area, u))
		// A block that says its forecast is an older one, or has the day's, needs no note. An area with no
		// block does, and so does one whose "for today" forecast ends this morning.
		if ar.Forecast.NotOut && (area.Fresh == "" || area.NewerDue || area.Anchor == "") {
			notOut = append(notOut, area.Name)
		}
		// A row with no block still shows Open-Meteo's snow, so its weather counts for the credit.
		v.OpenMeteo = v.OpenMeteo || len(area.Weather) > 0
		// So can its Warning, which may come from Environment Canada's alerts: credit them for any row.
		v.ECCC = v.ECCC || (canadian(ar.Forecast) && area.AlertTitles != "")
		switch {
		case area.Quiet:
			quiet = append(quiet, area.Name)
		case area.Anchor == "":
			more = append(more, area.Name)
		default:
			v.Areas = append(v.Areas, area)
			if area.Reported != "" {
				v.ReportSources = withSources(v.ReportSources, ar.Forecast.Reported.Sources)
			}
		}
	}
	onceAState(v.Areas)
	if len(notOut) > 0 {
		v.NotOut = "The avalanche forecast was not out yet for " + strings.Join(notOut, ", ") + ". Check your avalanche center before you go."
	}
	if len(more) > 0 {
		v.More = "No room in this email for " + strings.Join(more, ", ") + ". " + moreNote
	}
	if len(quiet) > 0 {
		v.Quiet = "Quiet today: " + strings.Join(quiet, ", ") + "."
	}
	var text, html bytes.Buffer
	if err := textTemplate.Execute(&text, v); err != nil {
		return Message{}, fmt.Errorf("render the plain-text part: %w", err)
	}
	if err := htmlTemplate.Execute(&html, v); err != nil {
		return Message{}, fmt.Errorf("render the HTML part: %w", err)
	}
	return Message{To: to, Subject: Subject, Body: text.String(), HTML: html.String()}, nil
}

// isQuiet is the quiet-area rule (MEDI-472): the forecast was read and is out, no warning or alert
// (an avalanche watch or special bulletin counts as one, and so does an alert read that failed), danger at most quietDanger in every band or no rating, and under
// quietSnowIn of snow at the top of the model range for the next 3 days. Missing snow is not quiet, and neither
// is an area with an avalanche reported nearby, whose block says so (MEDI-694).
func isQuiet(r Forecast) bool {
	if r.Failed || r.Reported != nil || r.NotOut || r.Stopped || r.Warning || len(r.Avalanche.Notices) > 0 || len(r.Alerts) > 0 || clean(r.AlertsNote) != "" {
		return false
	}
	if clean(r.Avalanche.Note) == "" {
		for _, b := range r.Avalanche.Bands {
			if _, rated := danger[b.Level]; rated && b.Level > quietDanger {
				return false
			}
		}
	}
	o := r.Outlook
	return o != nil && o.Snow3d != nil && o.Snow3d.HighIn < quietSnowIn
}

// areaOf is one area's short block in an email sent at now, with its weather in u.
func areaOf(ar AreaForecast, now time.Time, u units) areaView {
	a, r := ar.Area, ar.Forecast
	v := areaView{Name: clean(a.Name), Place: clean(a.PlaceName)}
	if v.Name == "" {
		v.Name = fmt.Sprintf("%.4f, %.4f", a.Latitude, a.Longitude)
	}
	v.PortalURL = httpURL(a.PortalURL)
	if r.Failed {
		v.Failed = failedLine
		return v
	}
	v.Quiet = isQuiet(r)
	if u := httpURL(r.WeatherURL); u != "" {
		v.WeatherURL = u
		v.WeatherLink = clean(r.WeatherSource)
		if v.WeatherLink == "" {
			v.WeatherLink = "Weather forecast"
		}
	}
	av := r.Avalanche
	loc := location(av.TimeZone)
	v.Fresh, v.NewerDue = avalancheFreshness(av, now)
	v.Note = clean(av.Note)
	if v.Note == "" {
		for _, b := range av.Bands {
			v.Bands = append(v.Bands, bandOf(b))
		}
		if len(v.Bands) == 0 {
			v.Note = "No avalanche danger rating for today."
		}
	}
	v.Reported = reportedLine(r.Reported, u)
	v.Quote, v.Cut = paragraphs(av.KeyMessages, MaxKeyMessageRunes)
	v.Source = sourceLine(av)
	if u := httpURL(av.URL); u != "" {
		v.URL = u
		v.LinkText = "Full forecast"
		if c := clean(av.Center); c != "" {
			v.LinkText = "Full forecast at " + c
		}
	}
	for _, n := range av.Notices {
		line := clean(n) + " in effect. Read it on the center's page"
		if v.URL != "" {
			line += ", linked below"
		}
		v.Notices = append(v.Notices, line+".")
	}
	if s := clean(r.Summary); s != "" {
		v.Summary, v.SummaryNote = s, strings.TrimSpace(summaryNote+" "+summaryFreshness(r.SummaryMadeAt, now, loc))
	}
	if vid := r.Video; vid != nil {
		takeaway, lines := clean(vid.Takeaway), videoLines(*vid)
		if takeaway != "" || len(lines) > 0 {
			v.Video = &videoView{
				Takeaway: takeaway, Lines: lines,
				Note: strings.TrimSpace(videoFreshness(*vid, now) + " Summarized by AI from his video."),
				URL:  httpURL(vid.URL), Old: oldVideo(*vid, now), Rest: restLabel(*vid), PublishedAt: vid.PublishedAt,
			}
			if url := httpURL(vid.NewerURL); url != "" {
				v.Video.Newer, v.Video.NewerURL = "Watch his newest video, "+videoDay(vid.NewerPublishedAt, *vid), url
			}
		}
	}
	for i, d := range r.Weather {
		if i == emailDays(MaxWeatherDays) {
			break
		}
		v.Weather = append(v.Weather, weatherLine(d, loc, u))
	}
	if len(v.Weather) == 0 {
		v.WeatherNote = clean(r.WeatherNote)
		if v.WeatherNote == "" {
			v.WeatherNote = "No weather forecast came for this area."
		}
	}
	v.AlertTitles = alertTitles(r.Alerts)
	v.AlertsNote = clean(r.AlertsNote)
	if v.Note == "" {
		for _, p := range av.Problems {
			v.Problems = append(v.Problems, problemLine(p))
		}
	}
	if v.PortalURL != "" {
		// The forecast page's sections carry these ids (apps/web/app/forecast). A signed-out reader
		// signs in first.
		if clean(av.Center) != "" || v.URL != "" || len(av.Bands) > 0 {
			v.AvalancheURL = v.PortalURL + "#avalanche"
		}
		v.DiscussionURL = v.PortalURL + "#discussion"
		v.DiscussionLink = discussionLink(r)
	}
	return v
}

// discussionLink is the words of the link to the area's discussion section. They name the forecast office
// that wrote the discussion, by its code when its name isn't known.
func discussionLink(r Forecast) string {
	if canadian(r) {
		return "Town forecast and alerts in Medi"
	}
	if r.Discussion != nil {
		if office := cmp.Or(clean(r.Discussion.OfficeName), clean(r.Discussion.OfficeID)); office != "" {
			return "NWS " + office + " forecast discussion in Medi"
		}
	}
	return "Forecast discussion in Medi"
}

// canadian is true for an area with Environment Canada's town forecast, or a note that it could not be
// read. Its page shows the town forecast and alerts where a US area's shows the NWS discussion.
func canadian(r Forecast) bool {
	return r.Town != nil || clean(r.TownNote) != ""
}

// sortByName orders the areas from A to Z as the Areas page does by default (apps/web/app/areas/compare.ts):
// lower case, then English order, where an accent counts only between names that are otherwise the same. Equal
// names keep their order.
func sortByName(list []AreaForecast) {
	english := collate.New(language.AmericanEnglish)
	slices.SortStableFunc(list, func(a, b AreaForecast) int {
		return english.CompareString(strings.ToLower(a.Area.Name), strings.ToLower(b.Area.Name))
	})
}

// dash stands for a missing value in the overview table.
const dash = "–"

// nbsp keeps a period and its snow together where a stacked row wraps: "24 h 6″".
const nbsp = "\u00a0"

// ground is the email's background, for a row with no danger colour.
const ground = "#FFFFFF"

// rowOf is the area's row in the overview table, with its snow and wind in u.
func rowOf(ar AreaForecast, area areaView, u units) rowView {
	link := area.PortalURL
	if link == "" {
		link = "#" + area.Anchor
		if area.Anchor == "" {
			link = "#rest"
		}
	}
	none := snowView{Average: dash}
	r := rowView{Link: link, Name: area.Name, Today: dash, Tomorrow: dash, Edge: ground, Snow24h: none, Snow3d: none, Snow7d: none, Snow14d: none, Wind: dash}
	fc := ar.Forecast
	if fc.Failed {
		return r
	}
	r.Today, r.Tomorrow = dangerCell(fc.DangerToday), dangerCell(fc.DangerTomorrow)
	if d, ok := danger[max(fc.DangerToday, fc.DangerTomorrow)]; ok {
		r.Edge = d.colour
	}
	if o := fc.Outlook; o != nil {
		r.Snow24h, r.Snow3d, r.Snow7d = snowCell(o.Snow24h, u), snowCell(o.Snow3d, u), snowCell(o.Snow7d, u)
		if o.Snow14dIn != nil {
			r.Snow14d.Average = u.snow(*o.Snow14dIn)
		}
		r.Wind = u.wind(o.Wind)
		r.Thaw, r.GoodSnow = clean(o.ThawNote), u.goodSnow(*o)
	}
	warning := fc.Warning
	for _, a := range fc.Alerts {
		warning = warning || strings.EqualFold(strings.TrimSpace(a.Type), "warning")
	}
	switch {
	case warning:
		r.Warning = "Warning"
	case len(fc.Avalanche.Notices) > 0:
		r.Warning = clean(fc.Avalanche.Notices[0])
	}
	return r
}

// dangerCell is a day's highest danger as number and word, or a dash when it isn't rated 1 to 5.
func dangerCell(level int) string {
	if _, ok := danger[level]; !ok {
		return dash
	}
	return bandOf(Band{Level: level}).Rating
}

// snowCell is the models' average with the likely range, such as "6″" and "5–8″", or "15 cm" and "13–20 cm".
func snowCell(s *SnowSpan, u units) snowView {
	if s == nil {
		return snowView{Average: dash}
	}
	return snowView{Average: u.snow(s.AverageIn), Likely: u.snowRange(s.LikelyLowIn, s.LikelyHighIn)}
}

// units writes snow and wind for one reader: in inches and mph, or with metric in centimetres and km/h. The
// rounding in metric is the web formatter's (apps/web/lib/units.ts).
type units struct{ metric bool }

const (
	// inchMark is the double prime the HTML part writes after inches, with no space (design.md, Numbers
	// and units). The plain-text part writes a straight double quote instead; see straightQuote.
	inchMark = "″"
	// cmMark follows centimetres, in both parts.
	cmMark = " cm"

	cmPerInch = 2.54
	kmPerMile = 1.609344
)

// mark is what follows a length of snow.
func (u units) mark() string {
	if u.metric {
		return cmMark
	}
	return inchMark
}

// amount is a length of snow, given in inches, as a number in the reader's unit.
func (u units) amount(in float64) string {
	if u.metric {
		return rounded(in * cmPerInch)
	}
	return rounded(in)
}

// snow is a length of snow, given in inches: "6″" or "15 cm".
func (u units) snow(in float64) string { return u.amount(in) + u.mark() }

// snowRange is a range of snow, given in inches: "5–8″" or "13–20 cm".
func (u units) snowRange(low, high float64) string {
	return rangeOf(u.amount(low), u.amount(high), u.mark())
}

// daySnow is a weather line's range of snow, given in inches: "0.7–7.9″", always in tenths, or "2–20 cm".
func (u units) daySnow(low, high float64) string {
	if u.metric {
		return u.snowRange(low, high)
	}
	return rangeOf(fmt.Sprintf("%.1f", low), fmt.Sprintf("%.1f", high), inchMark)
}

// gusts is a range of gusts, given in mph: "20 to 35 mph" or "32 to 56 km/h".
func (u units) gusts(low, high float64) string {
	return span(u.speed(low), u.speed(high), "%.0f") + u.speedMark()
}

// speed is a wind speed, given in mph, as a whole number in the reader's unit.
func (u units) speed(mph float64) float64 {
	if u.metric {
		mph *= kmPerMile
	}
	return math.Round(mph)
}

// speedMark is what follows a wind speed.
func (u units) speedMark() string {
	if u.metric {
		return " km/h"
	}
	return " mph"
}

// distance is a whole distance, given in kilometres, in the reader's unit: "31 miles" or "50 km".
func (u units) distance(km float64) string {
	if u.metric {
		return fmt.Sprintf("%.0f km", km)
	}
	return fmt.Sprintf("%.0f miles", km/kmPerMile)
}

// wind is today's wind in one line: "14 mph, gusts 32 W at 2 PM". A missing part is left out, and the unit
// then stands by the gust: "gusts 32 mph W at 2 PM". With neither speed it is a dash, never 0.
func (u units) wind(w Wind) string {
	average, mark := "", u.speedMark()
	if w.AverageMph != nil {
		average, mark = fmt.Sprintf("%.0f%s", u.speed(*w.AverageMph), mark), ""
	}
	if w.GustMph == nil {
		return cmp.Or(average, dash)
	}
	gust := fmt.Sprintf("gusts %.0f%s", u.speed(*w.GustMph), mark)
	if from := clean(w.GustFrom); from != "" {
		gust += " " + from
	}
	if !w.GustAt.IsZero() {
		gust += " at " + w.GustAt.Format("3 PM")
	}
	if average == "" {
		return gust
	}
	return average + ", " + gust
}

// goodSnow is why the area has good snow, or "". weather.GoodSnowReason writes the sentence in inches; the
// metric one has the same words, which a test in cmd/digest checks.
func (u units) goodSnow(o Outlook) string {
	if !u.metric || o.GoodSnow == "" {
		return clean(o.GoodSnow)
	}
	return u.snow(o.GoodSnowIn) + " of dry snow by " + clean(o.GoodSnowDay) + ", light wind"
}

// rangeOf is "low–high" with the mark once, after the higher end, or "n" with the mark when both ends show
// the same.
func rangeOf(low, high, mark string) string {
	if low == high {
		return low + mark
	}
	return low + "–" + high + mark
}

// straightQuote writes inches as the plain-text part does: 35" for 35″, since a plain-text mail
// app may not have the double prime in its font.
func straightQuote(s string) string {
	return strings.ReplaceAll(s, inchMark, `"`)
}

var (
	snowRangeWords = regexp.MustCompile(`(\d+(?:\.\d+)?)–(\d+(?:\.\d+)?)(″| cm\b)`)
	snowWords      = regexp.MustCompile(`(\d+(?:\.\d+)?)(?:″| cm\b)`)
)

// spokenSnow is what a screen reader should say for text holding snow: "2–9″" is "2 to 9 inches", "1″" is
// "1 inch" and "5–23 cm" is "5 to 23 centimetres". The HTML part gives it as the accessible name of a value
// standing alone.
func spokenSnow(s string) string {
	s = snowRangeWords.ReplaceAllString(s, "$1 to $2$3")
	return snowWords.ReplaceAllStringFunc(s, func(m string) string {
		n, metric := strings.CutSuffix(m, cmMark)
		one, many := " centimetre", " centimetres"
		if !metric {
			n, one, many = strings.TrimSuffix(m, inchMark), " inch", " inches"
		}
		if n == "1" {
			return n + one
		}
		return n + many
	})
}

// rounded shows snow in whole numbers, a tenth under 1, and 0 under a twentieth, so a cell stays narrow
// enough for a phone.
func rounded(v float64) string {
	switch tenths := math.Round(v*10) / 10; {
	case tenths <= 0:
		return "0"
	case tenths < 1:
		return fmt.Sprintf("%.1f", tenths)
	}
	return fmt.Sprintf("%.0f", math.Round(v))
}

// reportedKm is avalanchelog.RadiusKm, how near to the area a reported avalanche is.
const reportedKm = 50

// reportedLine is the area page's sentence for the avalanches reported nearby (patternText in
// apps/web/app/forecast/recent-avalanches.ts), without where they were and who set them off; "" for none.
func reportedLine(r *Reported, u units) string {
	if r == nil || r.Avalanches < 1 {
		return ""
	}
	noun, size := "avalanches", "Largest size"
	if r.Avalanches == 1 {
		noun, size = "avalanche", "Size"
	}
	line := fmt.Sprintf("%d %s reported within %s in the last 7 days.", r.Avalanches, noun, u.distance(reportedKm))
	if r.LargestSize != nil {
		line += " " + size + " " + sizeNumber(*r.LargestSize) + "."
	}
	return line
}

// withSources adds the sources that aren't in the list yet, leaving out one with no name or usable address.
func withSources(list, more []ReportSource) []ReportSource {
	for _, s := range more {
		s = ReportSource{Name: clean(s.Name), URL: httpURL(s.URL)}
		if s.Name != "" && s.URL != "" && !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}

// problemLine is one avalanche problem with its likelihood and size in words, such as
// "Wind Slab: likely, small to large (size 1 to 2)".
func problemLine(p Problem) string {
	name := clean(p.Name)
	if name == "" {
		name = "Avalanche problem"
	}
	var parts []string
	if l := strings.TrimSpace(clean(p.Likelihood)); l != "" {
		parts = append(parts, strings.ToLower(l))
	}
	if s := sizeWords(p.SizeMin, p.SizeMax); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return name
	}
	return name + ": " + strings.Join(parts, ", ")
}

// sizeWords names a size range on the destructive size scale, such as "small to large (size 1 to 2)";
// "" when neither end is given.
func sizeWords(low, high *float64) string {
	if low == nil && high == nil {
		return ""
	}
	if low == nil {
		low = high
	}
	if high == nil {
		high = low
	}
	words, size := sizeWord(*low), sizeNumber(*low)
	if *high != *low {
		size += " to " + sizeNumber(*high)
		if w := sizeWord(*high); w != words {
			words += " to " + w
		}
	}
	return words + " (size " + size + ")"
}

// sizeNumber is a destructive size as a number: "2" or "2.5".
func sizeNumber(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// sizeWord is the size scale's word: 1 small, 2 large, 3 very large, 4 and 5 historic. A half size
// takes the word of the size above it, such as 1.5 large.
func sizeWord(v float64) string {
	switch {
	case v < 1.5:
		return "small"
	case v < 2.5:
		return "large"
	case v < 3.5:
		return "very large"
	}
	return "historic"
}

// portalPage is the portal's page at path, from the first area's portal link; "" when none has one.
func portalPage(list []AreaForecast, path string) string {
	for _, ar := range list {
		u, err := url.Parse(httpURL(ar.Area.PortalURL))
		if err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + path
		}
	}
	return ""
}

// alertTitles is every different alert's title on one line, such as "Warning: snowfall warning".
func alertTitles(alerts []Alert) string {
	var titles []string
	for _, a := range alerts {
		if t := alertTitle(a); !slices.Contains(titles, t) {
			titles = append(titles, t)
		}
	}
	return strings.Join(titles, "; ")
}

// alertTitle is the alert's type and name, such as "Warning: snowfall warning".
func alertTitle(a Alert) string {
	title := clean(a.Name)
	if t := clean(a.Type); t != "" {
		if title == "" {
			title = t
		} else {
			title = strings.ToUpper(t[:1]) + t[1:] + ": " + title
		}
	}
	if title == "" {
		title = "Alert"
	}
	return title
}

func bandOf(b Band) bandView {
	v := bandView{Rating: "No rating", Name: strings.ToLower(clean(b.Name))}
	if d, ok := danger[b.Level]; ok {
		v.Rating = fmt.Sprintf("%d %s", b.Level, d.word)
		v.Colour = d.colour
		v.Outline = b.Level == 5
	}
	return v
}

// sourceLine names the center and zone and says when the forecast expires.
func sourceLine(av Avalanche) string {
	parts := []string{}
	if c := clean(av.Center); c != "" {
		parts = append(parts, c)
	}
	if z := clean(av.Zone); z != "" {
		parts = append(parts, z)
	}
	line := strings.Join(parts, ", ")
	if !av.ExpiresAt.IsZero() {
		exp := "Expires " + av.ExpiresAt.In(location(av.TimeZone)).Format(timeFormat)
		if line == "" {
			return exp + "."
		}
		return line + ". " + exp + "."
	}
	if line == "" {
		return ""
	}
	return line + "."
}

// timeFormat shows a publish or expiry time, such as "Sun Dec 27, 4:00 PM MST".
const timeFormat = "Mon Jan 2, 3:04 PM MST"

// paragraphs splits plain text into cleaned paragraphs, at most limit runes in all. When it cuts,
// it ends at a word with "…" and returns cutLine.
func paragraphs(s string, limit int) ([]string, string) {
	var out []string
	left := limit
	for _, p := range strings.Split(s, "\n") {
		p = strings.Join(strings.Fields(clean(p)), " ")
		if p == "" {
			continue
		}
		if left <= 0 {
			return out, cutLine
		}
		if n := utf8.RuneCountInString(p); n > left {
			runes := []rune(p)[:left]
			cut := strings.TrimRightFunc(string(runes), func(r rune) bool { return !unicode.IsSpace(r) })
			if strings.TrimSpace(cut) == "" {
				cut = string(runes)
			}
			out = append(out, strings.TrimRightFunc(cut, unicode.IsSpace)+"…")
			return out, cutLine
		}
		left -= utf8.RuneCountInString(p)
		out = append(out, p)
	}
	return out, ""
}

// weatherLine is one day, such as "Today: 0.7–7.9″ of snow (Light), gusts 20 to 35 mph from NW", or in metric
// "Today: 2–20 cm of snow (Light), gusts 32 to 56 km/h from NW".
func weatherLine(d WeatherDay, loc *time.Location, u units) string {
	label := "Today"
	if !d.Today {
		label = clean(d.Date)
		if t, err := time.ParseInLocation(time.DateOnly, d.Date, loc); err == nil {
			label = t.Format("Mon Jan 2")
		}
	}
	var parts []string
	switch {
	case d.SnowLowIn == nil || d.SnowHighIn == nil:
		parts = append(parts, "no snow forecast")
	case *d.SnowHighIn < 0.05:
		parts = append(parts, "no snow")
	default:
		parts = append(parts, u.daySnow(*d.SnowLowIn, *d.SnowHighIn)+" of snow")
	}
	if t := clean(d.SnowType); t != "" {
		parts[0] += " (" + t + ")"
	}
	if d.GustLowMph != nil && d.GustHighMph != nil {
		g := "gusts " + u.gusts(*d.GustLowMph, *d.GustHighMph)
		if w := clean(d.WindFrom); w != "" {
			g += " from " + w
		}
		parts = append(parts, g)
	}
	return label + ": " + strings.Join(parts, ", ")
}

// span is "low to high", or one number when they round the same.
func span(low, high float64, format string) string {
	l, h := fmt.Sprintf(format, low), fmt.Sprintf(format, high)
	if l == h {
		return l
	}
	return l + " to " + h
}

func location(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// httpURL returns s when it is an absolute http or https URL with no spaces, else "".
func httpURL(s string) string {
	s = strings.TrimSpace(s)
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return ""
	}
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return s
	}
	return ""
}

// The plain-text part, in the HTML part's order. Each line here has the same words as the HTML part,
// but for the overview table, which is one line per area; links follow on their own line.
var textTemplate = texttemplate.Must(texttemplate.New("text").Funcs(texttemplate.FuncMap{
	"straight": straightQuote,
}).Parse(`{{define "snow"}}{{straight .Average}}{{if .Likely}} (likely {{straight .Likely}}){{end}}{{end}}Your Medi areas
{{.Count}}

` + overviewTitle + `
` + overviewKeyEither + `
{{range $i, $r := .Rows}}{{if $i}}
{{end}}{{with $r}}
{{.Name}}
Danger today {{.Today}}, tomorrow {{.Tomorrow}}. Snow 24 h {{template "snow" .Snow24h}}, 3 days {{template "snow" .Snow3d}}, 7 days {{template "snow" .Snow7d}}, 14 days {{template "snow" .Snow14d}}. Wind {{.Wind}}.{{if .Warning}} {{.Warning}}.{{end}}{{if .Thaw}} {{.Thaw}}.{{end}}{{if .GoodSnow}} Good snow: {{straight .GoodSnow}}.{{end}}
{{- end}}{{end}}
{{- if .NotOut}}

{{.NotOut}}
{{- end}}
{{range .Areas}}
------------------------------------------------------------

{{.Name}}
{{- if .Place}}
{{.Place}}{{end}}
{{if .Failed}}
{{.Failed}}
{{else}}
Avalanche danger today
{{- range .Notices}}
{{.}}
{{- end}}
{{- if .Fresh}}
{{.Fresh}}
{{- end}}
{{- if .Note}}
{{.Note}}
{{- end}}
{{- range .Bands}}
{{.Rating}}, {{.Name}}
{{- end}}
{{- if .Reported}}
{{.Reported}}
{{- end}}
{{- if .Quote}}

Bottom line
{{- range .Quote}}
{{.}}
{{- end}}
{{- if .Cut}}
{{.Cut}}
{{- end}}
{{- end}}
{{- if .Problems}}

Problems
{{- range .Problems}}
{{.}}
{{- end}}
{{- end}}
{{- if .Source}}
{{if .Problems}}
{{end}}{{.Source}}
{{- end}}
{{- if .URL}}
{{.LinkText}}
{{.URL}}
{{- end}}
{{- if .AvalancheURL}}
Avalanche forecast in Medi
{{.AvalancheURL}}
{{- end}}
{{- if .Summary}}

Summary
{{.Summary}}
{{.SummaryNote}}
{{- end}}
{{- with .Video}}

What Chris Tomer says
{{- if .Old}}
{{.Old}}
{{- end}}
{{- if .Takeaway}}
{{.Takeaway}}
{{- end}}
{{- range .Lines}}

{{.Label}}
{{- range .Items}}
{{.}}
{{- end}}
{{- end}}

{{.Note}}
{{- if .URL}}
Watch it on YouTube
{{.URL}}
{{- end}}
{{- if .Newer}}
{{.Newer}}
{{.NewerURL}}
{{- end}}
{{- end}}

Weather
{{- range .Weather}}
{{straight .}}
{{- end}}
{{- if .WeatherNote}}
{{.WeatherNote}}
{{- end}}
{{- if .WeatherURL}}
{{.WeatherLink}}
{{.WeatherURL}}
{{- end}}
{{- if .AlertsNote}}

Alerts
{{.AlertsNote}}
{{- end}}
{{- if .AlertTitles}}

Alerts
{{.AlertTitles}}
{{- end}}
{{- if .DiscussionURL}}

{{.DiscussionLink}}
{{.DiscussionURL}}
{{- end}}
{{end}}{{if .PortalURL}}
Open in Medi
{{.PortalURL}}
{{end}}{{end}}
{{- if or .More .Quiet}}
------------------------------------------------------------
{{if .More}}
{{.More}}
{{end}}{{if .Quiet}}
{{.Quiet}}
` + quietRuleEither + `
{{end}}{{end}}
{{- if .AreasURL}}
------------------------------------------------------------

See all areas on the map
{{.AreasURL}}
{{end}}
------------------------------------------------------------
{{if .NotificationsURL}}
` + notificationsLink + `
{{.NotificationsURL}}
{{end}}{{if .OpenMeteo}}
Weather data by Open-Meteo.com, CC BY 4.0
` + openMeteoURL + `
` + ccByURL + `
{{end}}{{if .ECCC}}` + ecccCredit + `
` + ecccURL + `
{{end}}{{range .ReportSources}}` + reportCredit + `{{.Name}}
{{.URL}}
{{end}}` + creditLine + `
`))

// The overview table's title and key, the same in both parts.
const (
	overviewTitle     = "Overview, A to Z"
	overviewKey       = "Snow in inches" + overviewKeyEnd
	overviewKeyMetric = "Snow in centimetres" + overviewKeyEnd
	overviewKeyEnd    = " for the next 24 hours, 3 days, 7 days and 14 days: the models' average, then, where it shows, the likely range (the middle half of the models). Wind is today's daytime average, then the day's strongest gust. Danger is the day's highest at any elevation."
)

// Each sentence in the reader's units, as template text.
const (
	overviewKeyEither = `{{if .Metric}}` + overviewKeyMetric + `{{else}}` + overviewKey + `{{end}}`
	quietRuleEither   = `{{if .Metric}}` + quietRuleMetric + `{{else}}` + quietRule + `{{end}}`
)

// Colours and sizes follow design.md: ink on a white ground, quiet text, 1 px rules, the danger
// scale colours only next to a rating's number and word, nothing smaller than 14 px. Styles are
// inline because many email clients drop a style sheet: they alone must give a complete email, and a
// style sheet may only add to it, here the overview's columns (ADR-0767). Nothing has a fixed width over
// 375 px, so the email fits a phone; max-width only keeps lines short on a wide screen.
//
// The overview is a real table whose inline styles stack each row as a block: name and danger, then the
// snow averages with their periods, then the wind and notes (MEDI-767). So it still fits a phone where the
// mail app drops the style sheet, as Gmail does for some accounts. From 480 px the style sheet turns the
// rows (r) back into columns, shows the headings and the likely ranges (q), and hides the plain spans, which
// are the stacked form's labels and dots. There, t is a cell of text and b a line of its own. The row's
// danger colour is its left border, as wide in every row so the names line up. 25 rows have to leave room
// for the blocks under MaxHTMLBytes, so what a row can do without sits in the style sheet.
var htmlTemplate = htmltemplate.Must(htmltemplate.New("html").Funcs(htmltemplate.FuncMap{
	"spoken": spokenSnow,
}).Parse(`{{define "snow"}}{{if eq .Average "` + dash + `"}}{{.Average}}{{else}}<b role="img" aria-label="{{spoken .Average}}">{{.Average}}</b>{{if .Likely}}<span class="q" role="img" aria-label="likely {{spoken .Likely}}" style="display:none">{{.Likely}}</span>{{end}}{{end}}{{end}}{{define "danger"}}{{if eq . "` + dash + `"}}{{.}}{{else}}<b>{{.}}</b>{{end}}{{end}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>Your Medi areas</title>
<style>
.r b{font-size:16px;white-space:nowrap}
.r .t b{font-size:14px;font-weight:800}
@media only screen and (min-width:480px){
.r{display:table-row!important}
.r td,.r th{display:table-cell!important;padding:8px 4px;text-align:right;vertical-align:top;overflow-wrap:normal}
.r .t{width:24%;padding-left:8px;text-align:left;white-space:normal;overflow-wrap:anywhere}
.r b{font-size:14px}
.r .t b{white-space:normal}
.r th{white-space:nowrap}
.r th,.r .q{color:#55575C}
.r span{display:none!important}
.r .b,.r .q{display:block!important}
}
</style>
</head>
<body style="margin:0;padding:0;background:#FFFFFF;color:#0A0A0A;font-family:'Sofia Sans',system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:16px;line-height:1.5;font-variant-numeric:tabular-nums">
<div style="max-width:600px;margin:0 auto;padding:16px;overflow-wrap:anywhere">
<h1 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">Your Medi areas</h1>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.Count}}</p>
<h2 style="margin:24px 0 4px;font-size:20px;font-weight:750;line-height:1.25">` + overviewTitle + `</h2>
<p style="margin:0 0 8px;font-size:14px;color:#55575C">` + overviewKeyEither + `</p>
<table width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;font-size:14px;line-height:1.35">
<tr class="r" style="display:none;border-left:6px solid ` + ground + `">
<th scope="col" class="t">Area and danger</th>
<th scope="col">24 h</th>
<th scope="col">3 days</th>
<th scope="col">7 days</th>
<th scope="col">14 days</th>
<th scope="col" class="t">Wind today, notes</th>
</tr>
{{- range .Rows}}
<tr class="r" style="display:block;padding:8px;border-top:1px solid #D5D6DA;border-left:6px solid {{.Edge}}">
<td class="t" style="display:block"><a href="{{.Link}}" style="color:#1747B5;font-weight:700">{{.Name}}</a><span> · </span><span class="b">Today {{template "danger" .Today}}</span><span> · </span><span class="b">Tomorrow {{template "danger" .Tomorrow}}</span>{{if .Warning}}<span> · </span><b class="b">{{.Warning}}</b>{{end}}</td>
<td style="display:inline"><span>24` + nbsp + `h` + nbsp + `</span>{{template "snow" .Snow24h}}</td>
<td style="display:inline"><span>· 3` + nbsp + `d` + nbsp + `</span>{{template "snow" .Snow3d}}</td>
<td style="display:inline"><span>· 7` + nbsp + `d` + nbsp + `</span>{{template "snow" .Snow7d}}</td>
<td style="display:inline"><span>· 14` + nbsp + `d` + nbsp + `</span>{{template "snow" .Snow14d}}</td>
<td class="t" style="display:block"><span>Wind </span>{{.Wind}}{{if .Thaw}}<br>{{.Thaw}}{{end}}{{if .GoodSnow}}<br><b>Good snow:</b> {{.GoodSnow}}{{end}}</td>
</tr>
{{- end}}
</table>
{{- if .NotOut}}
<p style="margin:16px 0 0;font-weight:700">{{.NotOut}}</p>
{{- end}}
{{range .Areas}}
<div id="{{.Anchor}}" style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:24px">
<h2 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">{{.Name}}</h2>
{{- if .Place}}
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.Place}}</p>
{{- end}}
{{- if .Failed}}
<p style="margin:16px 0 0">{{.Failed}}</p>
{{- else}}
<h3 style="margin:16px 0 8px;font-size:18px">Avalanche danger today</h3>
{{- range .Notices}}
<p style="margin:0 0 8px;font-weight:700">{{.}}</p>
{{- end}}
{{- if .Fresh}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Fresh}}</p>
{{- end}}
{{- if .Note}}
<p style="margin:0;color:#55575C">{{.Note}}</p>
{{- end}}
{{- if .Bands}}
<p style="margin:0">{{range $i, $b := .Bands}}{{if $i}}<br>{{end}}{{with $b}}{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:8px;vertical-align:-2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B6B8BE;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#55575C">{{.Rating}}</span>{{end}}, {{.Name}}{{end}}{{end}}</p>
{{- end}}
{{- if .Reported}}
<p style="margin:8px 0 0">{{.Reported}}</p>
{{- end}}
{{- if .Quote}}
<h3 style="margin:16px 0 8px;font-size:18px">Bottom line</h3>
{{- range .Quote}}
<p style="margin:0 0 8px;font-size:18px">{{.}}</p>
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Cut}}</p>
{{- end}}
{{- end}}
{{- if .Problems}}
<h3 style="margin:16px 0 8px;font-size:18px">Problems</h3>
{{- range .Problems}}
<p style="margin:0 0 4px">{{.}}</p>
{{- end}}
{{- end}}
{{- if .Source}}
<p style="margin:8px 0 0;font-size:14px;color:#55575C">{{.Source}}</p>
{{- end}}
{{- if .URL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.URL}}" style="color:#1747B5">{{.LinkText}}</a></p>
{{- end}}
{{- if .AvalancheURL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.AvalancheURL}}" style="color:#1747B5">Avalanche forecast in Medi</a></p>
{{- end}}
{{- if .Summary}}
<h3 style="margin:16px 0 8px;font-size:18px">Summary</h3>
<p style="margin:0;font-size:18px;font-weight:600;line-height:1.35">{{.Summary}}</p>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.SummaryNote}}</p>
{{- end}}
{{- with .Video}}
<h3 style="margin:16px 0 8px;font-size:18px">What Chris Tomer says</h3>
{{- if .Old}}
<p style="margin:0 0 8px">{{.Old}}</p>
{{- end}}
{{- if .Takeaway}}
<p style="margin:0;font-weight:600">{{.Takeaway}}</p>
{{- end}}
{{- range .Lines}}
<p style="margin:8px 0 0"><strong style="font-weight:700">{{.Label}}</strong>{{range .Items}}<br>{{.}}{{end}}</p>
{{- end}}
<p style="margin:8px 0 0;font-size:14px;color:#55575C">{{.Note}}{{if .URL}} <a href="{{.URL}}" style="color:#1747B5">Watch it on YouTube</a>{{end}}{{if .Newer}} <a href="{{.NewerURL}}" style="color:#1747B5">{{.Newer}}</a>{{end}}</p>
{{- end}}
<h3 style="margin:16px 0 8px;font-size:18px">Weather</h3>
{{- if .Weather}}
<p style="margin:0">{{range $i, $w := .Weather}}{{if $i}}<br>{{end}}{{$w}}{{end}}</p>
{{- end}}
{{- if .WeatherNote}}
<p style="margin:0;color:#55575C">{{.WeatherNote}}</p>
{{- end}}
{{- if .WeatherURL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.WeatherURL}}" style="color:#1747B5">{{.WeatherLink}}</a></p>
{{- end}}
{{- if .AlertsNote}}
<h3 style="margin:16px 0 8px;font-size:18px">Alerts</h3>
<p style="margin:0;color:#55575C">{{.AlertsNote}}</p>
{{- end}}
{{- if .AlertTitles}}
<h3 style="margin:16px 0 8px;font-size:18px">Alerts</h3>
<p style="margin:0"><strong style="font-weight:800">{{.AlertTitles}}</strong></p>
{{- end}}
{{- if .DiscussionURL}}
<p style="margin:16px 0 0;font-size:14px"><a href="{{.DiscussionURL}}" style="color:#1747B5">{{.DiscussionLink}}</a></p>
{{- end}}
{{- end}}
{{- if .PortalURL}}
<p style="margin:16px 0 0;font-size:14px"><a href="{{.PortalURL}}" style="color:#1747B5">Open in Medi</a></p>
{{- end}}
</div>
{{- end}}
{{- if or .More .Quiet}}
<div id="rest" style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:16px">
{{- if .More}}
<p style="margin:0 0 16px">{{.More}}</p>
{{- end}}
{{- if .Quiet}}
<p style="margin:0;font-weight:700">{{.Quiet}}</p>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">` + quietRuleEither + `</p>
{{- end}}
</div>
{{- end}}
{{- if .AreasURL}}
<div style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:16px">
<p style="margin:0"><a href="{{.AreasURL}}" style="color:#1747B5;font-weight:700">See all areas on the map</a></p>
</div>
{{- end}}
<div style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:16px;font-size:14px;color:#55575C">
{{- if .NotificationsURL}}
<p style="margin:0 0 4px"><a href="{{.NotificationsURL}}" style="color:#1747B5">` + notificationsLink + `</a></p>
{{- end}}
{{- if .OpenMeteo}}
<p style="margin:0 0 4px"><a href="` + openMeteoURL + `" style="color:#1747B5">Weather data by Open-Meteo.com</a>, <a href="` + ccByURL + `" style="color:#1747B5">CC BY 4.0</a></p>
{{- end}}
{{- if .ECCC}}
<p style="margin:0 0 4px"><a href="` + ecccURL + `" style="color:#1747B5">` + ecccCredit + `</a></p>
{{- end}}
{{- range .ReportSources}}
<p style="margin:0 0 4px"><a href="{{.URL}}" style="color:#1747B5">` + reportCredit + `{{.Name}}</a></p>
{{- end}}
<p style="margin:0">` + creditLine + `</p>
</div>
</div>
</body>
</html>
`))
