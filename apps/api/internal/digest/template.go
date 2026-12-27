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

// MaxDiscussionRunes caps one discussion. NWS discussions run 3,000 to 8,000 characters; the bundle
// already cuts at 12,000.
const MaxDiscussionRunes = 12000

// MaxAlertRunes caps one alert's text.
const MaxAlertRunes = 2000

// MaxWeatherDays caps the weather lines per area.
const MaxWeatherDays = 3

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
	// WeatherNote is one sentence when there is no weather, such as "The weather source failed."
	WeatherNote string
	// Discussion is the NWS forecast discussion for a US area; nil for a Canadian area or when it
	// could not be read. The email shows each office's discussion once, however many areas share it.
	Discussion *Discussion
	// DiscussionNote is one sentence when a US area has no discussion.
	DiscussionNote string
	// Town is Environment Canada's town forecast for a Canadian area; nil otherwise.
	Town *TownForecast
	// TownNote is one sentence when a Canadian area has no town forecast.
	TownNote string
	// Alerts are Environment Canada's active alerts, most severe first. AlertsNote is one sentence
	// when they could not be read.
	Alerts     []Alert
	AlertsNote string
}

// Discussion is an NWS office's forecast discussion. Text is already reduced to plain text by the
// sanitizer.
type Discussion struct {
	// OfficeID is the forecast office, such as "GJT"; areas with the same one share the discussion.
	OfficeID string
	// IssuedAt is when the office issued it; zero when unknown. TimeZone is an IANA zone to show it in.
	IssuedAt time.Time
	TimeZone string
	Text     string
}

// TownForecast is Environment Canada's text forecast for the town nearest the area.
type TownForecast struct {
	Town       string
	DistanceKm int
	IssuedAt   time.Time
	TimeZone   string
	Periods    []TownPeriod
}

// TownPeriod is one period's text, such as "Tonight".
type TownPeriod struct {
	Name string
	Text string
}

// Alert is one Environment Canada alert.
type Alert struct {
	// Type is warning, watch, advisory or statement.
	Type      string
	Name      string
	Text      string
	ExpiresAt time.Time
	TimeZone  string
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
	// ExpiresAt is when the forecast expires; zero when unknown. TimeZone is the area's IANA zone,
	// for showing it.
	ExpiresAt time.Time
	TimeZone  string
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
	summaryNote  = "Written by AI from the forecasts. Read the avalanche center's forecast before you go."
)

// view is what both templates render. Every string is final: cleaned, cut and worded.
type view struct {
	Count string
	Areas []areaView
	// Discussions holds each NWS office's discussion once, after the areas.
	Discussions []discussionView
}

type discussionView struct {
	Office string // "Area forecast discussion from NWS GJT"
	Issued string // "Issued Mon Jan 2, 3:04 PM MST", or empty
	Areas  string // "Used for: Aspen, Vail"
	Text   []string
	Cut    string
}

type townView struct {
	Title   string
	Issued  string
	Periods []townPeriodView
}

type townPeriodView struct{ Name, Text string }

type alertView struct {
	Title   string // "Warning: Snowfall warning"
	Text    []string
	Expires string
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
	// DiscussionNote is shown in the area when its office's discussion is not available.
	DiscussionNote string
	Town           *townView
	TownNote       string
	Alerts         []alertView
	AlertsNote     string
}

type bandView struct {
	Rating  string // "3 Considerable" or "No rating"
	Name    string // "above treeline"
	Colour  string // empty for no rating
	Outline bool   // Extreme gets an outline, as design.md asks in dark mode
}

// Compose writes the digest for one person: their areas sorted by name, each with its danger and
// key messages first, then the summary, then key weather. Important content comes first because
// email clients clip long messages. Text from the store and the sources is stripped of control
// characters; the HTML template escapes it.
func Compose(to string, list []AreaForecast) (Message, error) {
	sorted := append([]AreaForecast(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Area.Name) < strings.ToLower(sorted[j].Area.Name)
	})
	v := view{Count: fmt.Sprintf("You have %d saved areas in Medi.", len(sorted))}
	if len(sorted) == 1 {
		v.Count = "You have 1 saved area in Medi."
	}
	for _, ar := range sorted {
		v.Areas = append(v.Areas, areaOf(ar))
	}
	v.Discussions = discussionsOf(sorted)
	var text, html bytes.Buffer
	if err := textTemplate.Execute(&text, v); err != nil {
		return Message{}, fmt.Errorf("render the plain-text part: %w", err)
	}
	if err := htmlTemplate.Execute(&html, v); err != nil {
		return Message{}, fmt.Errorf("render the HTML part: %w", err)
	}
	return Message{To: to, Subject: Subject, Body: text.String(), HTML: html.String()}, nil
}

func areaOf(ar AreaForecast) areaView {
	a, r := ar.Area, ar.Forecast
	v := areaView{Name: clean(a.Name), Place: clean(a.PlaceName)}
	if v.Name == "" {
		v.Name = fmt.Sprintf("%.4f, %.4f", a.Latitude, a.Longitude)
	}
	if r.Failed {
		v.Failed = failedLine
		return v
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
	for _, al := range r.Alerts {
		v.Alerts = append(v.Alerts, alertOf(al))
	}
	v.AlertsNote = clean(r.AlertsNote)
	if r.Town != nil {
		if t := townOf(r.Town); len(t.Periods) > 0 {
			v.Town = t
		}
	}
	if v.Town == nil {
		v.TownNote = clean(r.TownNote)
	}
	if r.Discussion == nil {
		v.DiscussionNote = clean(r.DiscussionNote)
	}
	return v
}

// discussionsOf returns each office's discussion once, in the order the areas first use them, with the
// names of the areas that share it. The first discussion seen for an office is the one shown.
func discussionsOf(sorted []AreaForecast) []discussionView {
	var out []discussionView
	index := map[string]int{}
	names := map[string][]string{}
	for _, ar := range sorted {
		d := ar.Forecast.Discussion
		if ar.Forecast.Failed || d == nil {
			continue
		}
		office := strings.ToUpper(clean(d.OfficeID))
		area := clean(ar.Area.Name)
		if area == "" {
			area = fmt.Sprintf("%.4f, %.4f", ar.Area.Latitude, ar.Area.Longitude)
		}
		if _, ok := index[office]; ok {
			names[office] = append(names[office], area)
			continue
		}
		text, cut := paragraphs(wrapped(d.Text), MaxDiscussionRunes)
		if len(text) == 0 {
			continue
		}
		v := discussionView{Office: "Area forecast discussion from NWS " + office, Text: text}
		if cut != "" {
			v.Cut = "The discussion continues on the NWS site."
		}
		if office == "" {
			v.Office = "Area forecast discussion from the National Weather Service"
		}
		v.Issued = issuedLine(d.IssuedAt, d.TimeZone)
		index[office] = len(out)
		names[office] = []string{area}
		out = append(out, v)
	}
	for office, i := range index {
		out[i].Areas = "Used for: " + strings.Join(names[office], ", ")
	}
	return out
}

// wrapped joins the hard-wrapped lines of an NWS product into paragraphs: a blank line ends one.
func wrapped(s string) string {
	var paras []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		if f := strings.Join(strings.Fields(p), " "); f != "" {
			paras = append(paras, f)
		}
	}
	return strings.Join(paras, "\n")
}

// issuedLine is "Issued Mon Jan 2, 3:04 PM MST", or empty when the time is unknown.
func issuedLine(t time.Time, tz string) string {
	if t.IsZero() {
		return ""
	}
	return "Issued " + t.In(location(tz)).Format("Mon Jan 2, 3:04 PM MST")
}

func townOf(t *TownForecast) *townView {
	v := &townView{Title: "Town forecast"}
	if n := clean(t.Town); n != "" {
		v.Title = "Town forecast for " + n
		if t.DistanceKm > 0 {
			v.Title += fmt.Sprintf(" (%d km away)", t.DistanceKm)
		}
	}
	v.Issued = issuedLine(t.IssuedAt, t.TimeZone)
	for _, p := range t.Periods {
		if text := strings.Join(strings.Fields(clean(p.Text)), " "); text != "" {
			v.Periods = append(v.Periods, townPeriodView{Name: clean(p.Name), Text: text})
		}
	}
	return v
}

func alertOf(a Alert) alertView {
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
	v := alertView{Title: title}
	v.Text, _ = paragraphs(wrapped(a.Text), MaxAlertRunes)
	if !a.ExpiresAt.IsZero() {
		v.Expires = "Expires " + a.ExpiresAt.In(location(a.TimeZone)).Format("Mon Jan 2, 3:04 PM MST")
	}
	return v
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
		exp := "Expires " + av.ExpiresAt.In(location(av.TimeZone)).Format("Mon Jan 2, 3:04 PM MST")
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
{{- if .AlertsNote}}

Alerts
{{.AlertsNote}}
{{- end}}
{{- if .Alerts}}

Alerts
{{- range .Alerts}}
{{.Title}}
{{- range .Text}}
{{.}}
{{- end}}
{{- if .Expires}}
{{.Expires}}
{{- end}}
{{- end}}
{{- end}}
{{- with .Town}}

{{.Title}}
{{- if .Issued}}
{{.Issued}}
{{- end}}
{{- range .Periods}}
{{.Name}}: {{.Text}}
{{- end}}
{{- end}}
{{- if .TownNote}}

Town forecast
{{.TownNote}}
{{- end}}
{{- if .DiscussionNote}}

Forecast discussion
{{.DiscussionNote}}
{{- end}}
{{end}}{{end}}
{{- range .Discussions}}
------------------------------------------------------------

{{.Office}}
{{- if .Issued}}
{{.Issued}}
{{- end}}
{{.Areas}}
{{range .Text}}
{{.}}
{{end}}
{{- if .Cut}}{{.Cut}}
{{end}}
{{- end}}
------------------------------------------------------------

Weather data by Open-Meteo.com, CC BY 4.0
` + openMeteoURL + `
` + ccByURL + `
Avalanche danger and key messages are quoted from each avalanche center.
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
{{- if .AlertsNote}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Alerts</h3>
<p style="margin:0;color:#4A5680">{{.AlertsNote}}</p>
{{- end}}
{{- if .Alerts}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Alerts</h3>
{{- range .Alerts}}
<p style="margin:0 0 4px"><strong style="font-weight:800">{{.Title}}</strong></p>
{{- range .Text}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- if .Expires}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Expires}}</p>
{{- end}}
{{- end}}
{{- end}}
{{- with .Town}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">{{.Title}}</h3>
{{- if .Issued}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Issued}}</p>
{{- end}}
{{- range .Periods}}
<p style="margin:0 0 8px"><strong>{{.Name}}:</strong> {{.Text}}</p>
{{- end}}
{{- end}}
{{- if .TownNote}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Town forecast</h3>
<p style="margin:0;color:#4A5680">{{.TownNote}}</p>
{{- end}}
{{- if .DiscussionNote}}
<h3 style="margin:16px 0 8px;font-size:18px;font-weight:700">Forecast discussion</h3>
<p style="margin:0;color:#4A5680">{{.DiscussionNote}}</p>
{{- end}}
{{- end}}
</div>
{{- end}}
{{- range .Discussions}}
<div style="border-top:1px solid #CFD8EE;margin-top:24px;padding-top:24px">
<h2 style="margin:0;font-size:20px;font-weight:750;line-height:1.25">{{.Office}}</h2>
{{- if .Issued}}
<p style="margin:4px 0 0;font-size:14px;color:#4A5680">{{.Issued}}</p>
{{- end}}
<p style="margin:4px 0 12px;font-size:14px;color:#4A5680">{{.Areas}}</p>
{{- range .Text}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#4A5680">{{.Cut}}</p>
{{- end}}
</div>
{{- end}}
<div style="border-top:1px solid #CFD8EE;margin-top:24px;padding-top:16px;font-size:14px;color:#4A5680">
<p style="margin:0"><a href="` + openMeteoURL + `" style="color:#1747B5">Weather data by Open-Meteo.com</a>, <a href="` + ccByURL + `" style="color:#1747B5">CC BY 4.0</a></p>
<p style="margin:4px 0 0">Avalanche danger and key messages are quoted from each avalanche center.</p>
</div>
</div>
</body>
</html>
`))
