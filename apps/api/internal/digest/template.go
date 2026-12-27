package digest

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"math"
	"sort"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxKeyMessageRunes caps one area's key messages. Email clients clip long messages (Gmail at
// about 100 KB), so the email keeps the start and links to the center's page for the rest.
const MaxKeyMessageRunes = 1200

// MaxWeatherDays caps the weather lines per area.
const MaxWeatherDays = 3

// MaxFullTextRunes caps one area's full forecast text (MEDI-176); the rest is on the center's page.
const MaxFullTextRunes = 12000

// MaxHTMLBytes is the HTML part's target size. Gmail clips a message over about 102 KB, hiding the
// rest behind a link, so Compose shares less full forecast text between the areas until the HTML
// fits, and leaves the full forecasts out when even that is too big.
const MaxHTMLBytes = 100_000

// fullTextBudgets are the full forecast text, in runes for all areas together, that Compose tries in
// turn. 0 keeps each full forecast's times and ratings without text; -1 leaves the sections out, which
// is the email as it was before MEDI-176.
var fullTextBudgets = []int{3 * MaxFullTextRunes, 2 * MaxFullTextRunes, MaxFullTextRunes, MaxFullTextRunes / 2, 0, -1}

// Forecast is what the digest shows for one area besides its name. The zero Forecast shows nothing
// but the area's name and a sentence that the forecast is missing.
type Forecast struct {
	// Failed means the area's forecast could not be read; the area shows one sentence instead.
	Failed    bool
	Avalanche Avalanche
	// Summary is the stored AI summary. Empty leaves the summary section out.
	Summary string
	// Weather is one entry per day, earliest first.
	Weather []WeatherDay
	// WeatherSource and WeatherURL name and link the weather source's own page for the area, such as
	// "NWS forecast". Empty leaves the link out.
	WeatherSource string
	WeatherURL    string
	// WeatherNote is one sentence when there is no weather, such as "The weather source failed."
	WeatherNote string
	// NotOut means the area's avalanche forecast for today was not out when the digest was sent, past
	// the cutoff. The email names these areas in a note at the top.
	NotOut bool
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
	// Bands are today's ratings, top band first.
	Bands []Band
	// KeyMessages is the center's bottom line, already reduced to plain text by the sanitizer.
	KeyMessages string
	// PublishedAt and ExpiresAt are when the forecast was published and when it expires; zero when
	// unknown. TimeZone is the area's IANA zone, for showing them.
	PublishedAt time.Time
	ExpiresAt   time.Time
	TimeZone    string
	// Full is the center's whole forecast, shown after the weather. Nil leaves the section out; it
	// shows only with a current rating (no Note).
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
	// RegionalDiscussionURL links CAIC's Regional Discussion, which the email never quotes.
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

// Band is one elevation band's rating. Level 1 to 5 is rated; anything else shows "No rating".
type Band struct {
	Name  string
	Level int
}

// WeatherDay is one day of key weather across the models: the lowest and highest snow total and
// gust. A nil value is missing.
type WeatherDay struct {
	// Date is YYYY-MM-DD. Today marks the day it is now at the area.
	Date        string
	Today       bool
	SnowLowIn   *float64
	SnowHighIn  *float64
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
	creditLine   = "Avalanche danger, key messages and forecast text are quoted from each avalanche center."
	summaryNote  = "Written by AI from the forecasts. Read the avalanche center's forecast before you go."
)

// view is what both templates render. Every string is final: cleaned, cut and worded.
type view struct {
	Count string
	// NotOut is the note naming the areas whose avalanche forecast was not out; empty for none.
	NotOut string
	// OpenMeteo is true when any area shows Open-Meteo weather, which needs the credit.
	OpenMeteo bool
	Areas     []areaView
}

type areaView struct {
	Name        string
	Place       string
	Failed      string
	Note        string
	Bands       []bandView
	Quote       []string
	Cut         string
	Source      string
	URL         string
	LinkText    string
	Summary     string
	SummaryNote string
	Weather     []string
	WeatherNote string
	WeatherLink string
	WeatherURL  string
	PortalURL   string
	Full        *fullView
}

// fullView is the full forecast section, every string final.
type fullView struct {
	Times    string
	Days     []dayView
	Sections []sectionView
	Cut      string
	CAICURL  string
}

type dayView struct {
	Label string
	Bands []bandView
}

type sectionView struct {
	Heading    string
	Paragraphs []string
}

type bandView struct {
	Rating  string // "3 Considerable" or "No rating"
	Name    string // "above treeline"
	Colour  string // empty for no rating
	Outline bool   // Extreme gets an outline, as design.md asks in dark mode
}

// Compose writes the digest for one person: their areas sorted by name, each with its danger and
// key messages first, then the summary, then key weather, then the center's full forecast. Important
// content comes first because email clients clip long messages. Text from the store and the sources
// is stripped of control characters; the HTML template escapes it.
func Compose(to string, list []AreaForecast) (Message, error) {
	sorted := append([]AreaForecast(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Area.Name) < strings.ToLower(sorted[j].Area.Name)
	})
	var msg Message
	for _, budget := range fullTextBudgets {
		var err error
		msg, err = render(to, sorted, budget)
		if err != nil || len(msg.HTML) < MaxHTMLBytes {
			return msg, err
		}
	}
	return msg, nil
}

// render writes both parts with at most budget runes of full forecast text for all areas; a negative
// budget leaves the full forecasts out. Each area gets an even share of what is left, so what a short
// forecast doesn't use goes to the areas after it and no area's text is lost to its place in the list.
func render(to string, sorted []AreaForecast, budget int) (Message, error) {
	v := view{Count: fmt.Sprintf("You have %d saved areas in Medi.", len(sorted))}
	if len(sorted) == 1 {
		v.Count = "You have 1 saved area in Medi."
	}
	var notOut []string
	texts := 0 // areas still to come that have a full forecast
	for _, ar := range sorted {
		if ar.Forecast.Avalanche.Full != nil {
			texts++
		}
	}
	for _, ar := range sorted {
		limit := budget
		if budget > 0 && texts > 0 {
			limit = budget / texts
		}
		area, used := areaOf(ar, limit)
		budget -= used
		if ar.Forecast.Avalanche.Full != nil {
			texts--
		}
		v.OpenMeteo = v.OpenMeteo || len(area.Weather) > 0
		v.Areas = append(v.Areas, area)
		if ar.Forecast.NotOut {
			notOut = append(notOut, area.Name)
		}
	}
	if len(notOut) > 0 {
		v.NotOut = "The avalanche forecast was not out yet for " + strings.Join(notOut, ", ") + ". Check your avalanche center before you go."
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

// areaOf is one area's view and the runes of full forecast text it used, at most limit; a negative
// limit leaves the full forecast out.
func areaOf(ar AreaForecast, limit int) (areaView, int) {
	a, r := ar.Area, ar.Forecast
	v := areaView{Name: clean(a.Name), Place: clean(a.PlaceName)}
	if v.Name == "" {
		v.Name = fmt.Sprintf("%.4f, %.4f", a.Latitude, a.Longitude)
	}
	v.PortalURL = httpURL(a.PortalURL)
	if r.Failed {
		v.Failed = failedLine
		return v, 0
	}
	if u := httpURL(r.WeatherURL); u != "" {
		v.WeatherURL = u
		v.WeatherLink = clean(r.WeatherSource)
		if v.WeatherLink == "" {
			v.WeatherLink = "Weather forecast"
		}
	}
	av := r.Avalanche
	v.Note = clean(av.Note)
	if v.Note == "" {
		for _, b := range av.Bands {
			v.Bands = append(v.Bands, bandOf(b))
		}
		if len(v.Bands) == 0 {
			v.Note = "No avalanche danger rating for today."
		}
	}
	v.Quote, v.Cut = paragraphs(av.KeyMessages, MaxKeyMessageRunes)
	v.Source = sourceLine(av)
	if u := httpURL(av.URL); u != "" {
		v.URL = u
		v.LinkText = "Full forecast"
		if c := clean(av.Center); c != "" {
			v.LinkText = "Full forecast at " + c
		}
	}
	if s := clean(r.Summary); s != "" {
		v.Summary, v.SummaryNote = s, summaryNote
	}
	loc := location(av.TimeZone)
	for i, d := range r.Weather {
		if i == MaxWeatherDays {
			break
		}
		v.Weather = append(v.Weather, weatherLine(d, loc))
	}
	if len(v.Weather) == 0 {
		v.WeatherNote = clean(r.WeatherNote)
		if v.WeatherNote == "" {
			v.WeatherNote = "No weather forecast came for this area."
		}
	}
	used := 0
	if av.Full != nil && v.Note == "" && limit >= 0 {
		v.Full, used = fullOf(av, v.Cut == "", min(MaxFullTextRunes, limit))
	}
	return v, used
}

// fullOf is the full forecast section and the runes of text it used, at most limit. When the key
// messages were quoted whole, the section they came from is not repeated.
func fullOf(av Avalanche, keyShownWhole bool, limit int) (*fullView, int) {
	full := av.Full
	v := &fullView{Times: timesLine(av)}
	for _, d := range full.Days {
		dv := dayView{Label: clean(d.Label)}
		for _, b := range d.Bands {
			dv.Bands = append(dv.Bands, bandOf(b))
		}
		if len(dv.Bands) > 0 {
			v.Days = append(v.Days, dv)
		}
	}
	key := strings.Join(strings.Fields(clean(av.KeyMessages)), " ")
	left := limit
	for _, s := range full.Sections {
		if keyShownWhole && key != "" && strings.Join(strings.Fields(clean(s.Body)), " ") == key {
			continue
		}
		paras, cut := paragraphs(s.Body, left)
		for _, p := range paras {
			left -= utf8.RuneCountInString(p)
		}
		// A section with a heading and no text, such as a problem the center only names, still shows.
		if len(paras) > 0 || (cut == "" && clean(s.Heading) != "") {
			heading := clean(s.Heading)
			if heading == "" {
				heading = "Forecast text"
			}
			v.Sections = append(v.Sections, sectionView{Heading: heading, Paragraphs: paras})
		}
		if cut != "" {
			v.Cut = cut
			break
		}
	}
	// A cut paragraph's "…" can take one rune past the limit.
	left = max(left, 0)
	if full.Cut {
		v.Cut = cutLine
	}
	v.CAICURL = httpURL(full.RegionalDiscussionURL)
	if len(v.Days) == 0 && len(v.Sections) == 0 && v.CAICURL == "" && v.Cut == "" {
		return nil, 0
	}
	return v, limit - left
}

// timesLine says when the forecast was published and when it expires, in the area's time zone.
func timesLine(av Avalanche) string {
	loc := location(av.TimeZone)
	var parts []string
	if !av.PublishedAt.IsZero() {
		parts = append(parts, "Published "+av.PublishedAt.In(loc).Format(timeFormat)+".")
	}
	if !av.ExpiresAt.IsZero() {
		parts = append(parts, "Expires "+av.ExpiresAt.In(loc).Format(timeFormat)+".")
	}
	return strings.Join(parts, " ")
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

// weatherLine is one day, such as "Today: 0.7 to 7.9 in of snow, gusts 20 to 35 mph from NW".
func weatherLine(d WeatherDay, loc *time.Location) string {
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
		parts = append(parts, span(*d.SnowLowIn, *d.SnowHighIn, "%.1f")+" in of snow")
	}
	if d.GustLowMph != nil && d.GustHighMph != nil {
		g := "gusts " + span(math.Round(*d.GustLowMph), math.Round(*d.GustHighMph), "%.0f") + " mph"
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

// The plain-text part. Each line here has the same words as the HTML part; links follow on their
// own line.
var textTemplate = texttemplate.Must(texttemplate.New("text").Parse(`Your Medi areas
{{.Count}}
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
{{- if .Note}}
{{.Note}}
{{- end}}
{{- range .Bands}}
{{.Rating}}, {{.Name}}
{{- end}}
{{- if .Quote}}

Key messages
{{- range .Quote}}
{{.}}
{{- end}}
{{- if .Cut}}
{{.Cut}}
{{- end}}
{{- end}}
{{- if .Source}}
{{.Source}}
{{- end}}
{{- if .URL}}
{{.LinkText}}
{{.URL}}
{{- end}}
{{- if .Summary}}

Summary
{{.Summary}}
{{.SummaryNote}}
{{- end}}

Weather
{{- range .Weather}}
{{.}}
{{- end}}
{{- if .WeatherNote}}
{{.WeatherNote}}
{{- end}}
{{- if .WeatherURL}}
{{.WeatherLink}}
{{.WeatherURL}}
{{- end}}
{{end}}{{if .PortalURL}}
Open this area in Medi
{{.PortalURL}}
{{end}}{{with .Full}}
Full avalanche forecast
{{- if .Times}}
{{.Times}}
{{- end}}
{{- if .Days}}

Danger by elevation
{{- range .Days}}
{{.Label}}
{{- range .Bands}}
{{.Rating}}, {{.Name}}
{{- end}}
{{- end}}
{{- end}}
{{- range .Sections}}

{{.Heading}}
{{- range .Paragraphs}}
{{.}}
{{- end}}
{{- end}}
{{- if .Cut}}
{{.Cut}}
{{- end}}
{{- if .CAICURL}}

Regional Discussion
CAIC writes a longer Regional Discussion on its site.
Regional Discussion at CAIC
{{.CAICURL}}
{{- end}}
{{end}}{{end}}
------------------------------------------------------------
{{if .OpenMeteo}}
Weather data by Open-Meteo.com, CC BY 4.0
` + openMeteoURL + `
` + ccByURL + `
{{end}}` + creditLine + `
`))

// Colours and sizes follow design.md: ink on a white ground, quiet text, 1 px rules, the danger
// scale colours only next to a rating's number and word, nothing smaller than 14 px. Styles are
// inline because many email clients drop a style sheet. Nothing has a fixed width over 375 px, so
// the email fits a phone; max-width only keeps lines short on a wide screen.
var htmlTemplate = htmltemplate.Must(htmltemplate.New("html").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>Your Medi areas</title>
</head>
<body style="margin:0;padding:0;background:#FFFFFF;color:#0D1B45;font-family:'Sofia Sans',system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:16px;line-height:1.5;font-variant-numeric:tabular-nums">
<div style="max-width:600px;margin:0 auto;padding:16px">
<h1 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">Your Medi areas</h1>
<p style="margin:4px 0 0;font-size:14px;color:#4A5680">{{.Count}}</p>
{{- if .NotOut}}
<p style="margin:16px 0 0;font-weight:700">{{.NotOut}}</p>
{{- end}}
{{range .Areas}}
<div style="border-top:1px solid #CFD8EE;margin-top:24px;padding-top:24px">
<h2 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">{{.Name}}</h2>
{{- if .Place}}
<p style="margin:4px 0 0;font-size:14px;color:#4A5680">{{.Place}}</p>
{{- end}}
{{- if .Failed}}
<p style="margin:16px 0 0">{{.Failed}}</p>
{{- else}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Avalanche danger today</h3>
{{- if .Note}}
<p style="margin:0;color:#4A5680">{{.Note}}</p>
{{- end}}
{{- range .Bands}}
<p style="margin:0 0 4px">{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:8px;vertical-align:-2px;border-radius:2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B3C0E6;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#4A5680">{{.Rating}}</span>{{end}}, {{.Name}}</p>
{{- end}}
{{- if .Quote}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Key messages</h3>
{{- range .Quote}}
<p style="margin:0 0 8px;font-size:18px">{{.}}</p>
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Cut}}</p>
{{- end}}
{{- end}}
{{- if .Source}}
<p style="margin:8px 0 0;font-size:14px;color:#4A5680">{{.Source}}</p>
{{- end}}
{{- if .URL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.URL}}" style="color:#1747B5">{{.LinkText}}</a></p>
{{- end}}
{{- if .Summary}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Summary</h3>
<p style="margin:0;font-size:18px;font-weight:600;line-height:1.35">{{.Summary}}</p>
<p style="margin:4px 0 0;font-size:14px;color:#4A5680">{{.SummaryNote}}</p>
{{- end}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Weather</h3>
{{- range .Weather}}
<p style="margin:0 0 4px">{{.}}</p>
{{- end}}
{{- if .WeatherNote}}
<p style="margin:0;color:#4A5680">{{.WeatherNote}}</p>
{{- end}}
{{- if .WeatherURL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.WeatherURL}}" style="color:#1747B5">{{.WeatherLink}}</a></p>
{{- end}}
{{- end}}
{{- if .PortalURL}}
<p style="margin:16px 0 0;font-size:14px"><a href="{{.PortalURL}}" style="color:#1747B5">Open this area in Medi</a></p>
{{- end}}
{{- with .Full}}
<h3 style="margin:24px 0 8px;font-size:18px;font-weight:700">Full avalanche forecast</h3>
{{- if .Times}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Times}}</p>
{{- end}}
{{- if .Days}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">Danger by elevation</h4>
{{- range .Days}}
<p style="margin:8px 0 4px;font-weight:600">{{.Label}}</p>
{{- range .Bands}}
<p style="margin:0 0 4px">{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:8px;vertical-align:-2px;border-radius:2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B3C0E6;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#4A5680">{{.Rating}}</span>{{end}}, {{.Name}}</p>
{{- end}}
{{- end}}
{{- end}}
{{- range .Sections}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">{{.Heading}}</h4>
{{- range .Paragraphs}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Cut}}</p>
{{- end}}
{{- if .CAICURL}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">Regional Discussion</h4>
<p style="margin:0">CAIC writes a longer Regional Discussion on its site.</p>
<p style="margin:4px 0 0;font-size:14px"><a href="{{.CAICURL}}" style="color:#1747B5">Regional Discussion at CAIC</a></p>
{{- end}}
{{- end}}
</div>
{{- end}}
<div style="border-top:1px solid #CFD8EE;margin-top:24px;padding-top:16px;font-size:14px;color:#4A5680">
{{- if .OpenMeteo}}
<p style="margin:0 0 4px"><a href="` + openMeteoURL + `" style="color:#1747B5">Weather data by Open-Meteo.com</a>, <a href="` + ccByURL + `" style="color:#1747B5">CC BY 4.0</a></p>
{{- end}}
<p style="margin:0">` + creditLine + `</p>
</div>
</div>
</body>
</html>
`))
