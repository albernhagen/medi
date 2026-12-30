package digest

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"math"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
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

// MaxTownRunes caps one town forecast; the bundle already keeps at most 6 periods of 1,000 characters.
const MaxTownRunes = 6000

// MaxWeatherDays caps the weather lines per area.
const MaxWeatherDays = 3

// MaxEmailDays is the furthest day the email ever shows, counting today as day 1 (MEDI-342).
// Forecast skill drops past a week, so the web page shows days 8 to 14 as ensemble chances and
// ranges; the email makes no ensemble calls and stops at day 7. The overview's widest column is
// 7 days, and emailDays holds every per-day list to it.
const MaxEmailDays = 7

// emailDays is how many days a per-day list in the email shows when it wants `want`: never more
// than MaxEmailDays, whatever a list's own cap is raised to.
func emailDays(want int) int {
	return min(want, MaxEmailDays)
}

// MaxFullTextRunes caps one area's full forecast text (MEDI-176); the rest is on the center's page.
const MaxFullTextRunes = 12000

// MaxHTMLBytes is the HTML part's target size. Gmail clips a message over about 102 KB, hiding the
// rest behind a link, so Compose shows less of the forecasters' text until the HTML fits.
const MaxHTMLBytes = 100_000

// textLimits caps the forecasters' own text in one email, in runes.
type textLimits struct {
	// Full is the full avalanche forecast text for all areas together. 0 keeps each full forecast's
	// times and ratings without text; -1 leaves the sections out.
	Full int
	// Discussion caps each NWS office's discussion, Alert each alert's text, and Town each area's town
	// forecast. At 0 the title stays, with a sentence saying where the text is.
	Discussion, Alert, Town int
	// NoFull leaves the whole "Full forecasts" section out, with one sentence saying so.
	NoFull bool
}

// textSteps are the limits Compose tries in turn until the email fits. Every step shortens only the
// "Full forecasts" section at the end; the overview table and the short blocks always stay whole
// (MEDI-305). The last step leaves the section out.
var textSteps = []textLimits{
	{Full: 3 * MaxFullTextRunes, Discussion: MaxDiscussionRunes, Alert: MaxAlertRunes, Town: MaxTownRunes},
	{Full: 2 * MaxFullTextRunes, Discussion: MaxDiscussionRunes, Alert: MaxAlertRunes, Town: MaxTownRunes},
	{Full: MaxFullTextRunes, Discussion: 8000, Alert: 1000, Town: 3000},
	{Full: MaxFullTextRunes / 2, Discussion: 4000, Alert: 1000, Town: 2000},
	{Full: 0, Discussion: 2000, Alert: 400, Town: 1000},
	{Full: -1, Discussion: 1000, Alert: 200},
	{Full: -1},
	{Full: -1, NoFull: true},
}

// fullLeftOut replaces the full text when the email would be too big with it.
const fullLeftOut = "The full forecasts are left out to keep this email small enough for mail apps. Open each area in Medi, or its center's page, to read them."

// Forecast is what the digest shows for one area besides its name. The zero Forecast shows nothing
// but the area's name and a sentence that the forecast is missing.
type Forecast struct {
	// Failed means the area's forecast could not be read; the area shows one sentence instead.
	Failed    bool
	Avalanche Avalanche
	// Summary is the stored AI summary. Empty leaves the summary section out.
	Summary string
	// Video is what Chris Tomer's newest video says for the area (MEDI-408); nil leaves it out.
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
	// the cutoff. The email names these areas in a note at the top.
	NotOut bool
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
	// Outlook is the area's snow and gust for the overview table (MEDI-305); nil shows dashes.
	Outlook *Outlook
	// Warning is true when a warning is in effect, such as an avalanche center's warning notice. An
	// Environment Canada alert of type warning counts too, whatever this says.
	Warning bool
}

// Video is the stored summary of Chris Tomer's newest "Mountain Weather Update" video for one area.
type Video struct {
	Text string
	// URL is the video on YouTube.
	URL         string
	PublishedAt time.Time
	// TimeZone is the area's IANA zone, for the video's date.
	TimeZone string
}

// Outlook is the area glance's snow ranges and peak gust (MEDI-293), from the current hour. A nil
// range or gust is missing and shows a dash.
type Outlook struct {
	Snow24h, Snow3d, Snow7d *SnowSpan
	// GustMph is the middle of the models' highest gusts over the next 24 hours; GustFrom is where it
	// comes from, such as "WNW", or empty.
	GustMph  *float64
	GustFrom string
}

// SnowSpan is the lowest and highest model's snow over a window, in inches.
type SnowSpan struct {
	LowIn, HighIn float64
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

// Alert is one Environment Canada alert.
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
	// RegionalDiscussionURL links CAIC's Regional Discussion. Only the named accounts' emails quote it.
	RegionalDiscussionURL string
	// RegionalDiscussion is CAIC's Regional Discussion in full. Nil for everyone but the named accounts
	// (ADR-0144, MEDI-177); the Service sets it on a copy, never on a shared FullForecast.
	RegionalDiscussion *RegionalDiscussion
}

// RegionalDiscussion is CAIC's Regional Discussion, already reduced to plain text by the sanitizer.
type RegionalDiscussion struct {
	// Title names the region, such as "Central Mountains".
	Title string
	// IssuedAt is when CAIC issued it; zero when unknown. TimeZone is an IANA zone to show it in.
	IssuedAt time.Time
	TimeZone string
	Text     string
	// Cut means the text was already shortened before it got here.
	Cut bool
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
	ecccCredit   = "Data Source: Environment and Climate Change Canada"
	ecccURL      = "https://eccc-msc.github.io/open-data/licence/readme_en/"
	summaryNote  = "Written by AI from the forecasts. Read the avalanche center's forecast before you go."
)

// view is what both templates render. Every string is final: cleaned, cut and worded.
type view struct {
	Count string
	// NotOut is the note naming the areas whose avalanche forecast was not out; empty for none.
	NotOut string
	// OpenMeteo is true when any area shows Open-Meteo weather, which needs the credit.
	OpenMeteo bool
	// ECCC is true when any area shows Environment Canada's town forecast or alerts, whose licence asks
	// for the credit.
	ECCC bool
	// Rows is the overview table, one row per area in Areas' order.
	Rows  []rowView
	Areas []areaView
	// AreasURL is the portal's Areas page; empty leaves the link out.
	AreasURL string
	// HasFull is true when the "Full forecasts" section has anything in it.
	HasFull bool
	// FullLeftOut is one sentence when the email was too big for the full text; the section then holds
	// nothing else.
	FullLeftOut string
	// Discussions holds each NWS office's discussion once, at the end of the full text.
	Discussions []discussionView
}

// rowView is one row of the overview table, every string final.
type rowView struct {
	// Link is where the area's name goes: its page in Medi, or with no portal address the short
	// block below ("#area-1"). Gmail drops in-page links, so the page is the link that always works.
	Link string
	Name string
	// Danger is today's highest rating, or "–" with no colour when there is none.
	Danger bandView
	// Snow24h, Snow3d and Snow7d are "lowest–highest" inches with the inch mark, such as "2–9″",
	// or "–".
	Snow24h, Snow3d, Snow7d string
	// Gust is the peak gust in mph with its direction, such as "45 WNW", or "–".
	Gust string
	// Warning is "Warning" when one is in effect, else empty.
	Warning string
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
	Cut     string
}

type townPeriodView struct{ Name, Text string }

type alertView struct {
	Title   string // "Warning: Snowfall warning"
	Text    []string
	Expires string
}

// videoView is the video section, every string final.
type videoView struct {
	Text string
	Note string // "Summarized by AI from his video of Wed Dec 30."
	URL  string // empty for a bad link
}

type areaView struct {
	// Anchor is the short block's id, which the overview table links to.
	Anchor string
	Name   string
	// Problems are one line each, such as "Wind Slab: likely, small to large (size 1 to 2)".
	Problems []string
	// HasFull is true when the area has anything for the "Full forecasts" section.
	HasFull     bool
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
	Video       *videoView
	Weather     []string
	WeatherNote string
	// DiscussionNote is shown in the area when its office's discussion is not available.
	DiscussionNote string
	Town           *townView
	TownNote       string
	// AlertTitles is every different alert's title on one line, for the short block; the alerts' text
	// is in the full section.
	AlertTitles string
	Alerts      []alertView
	AlertsCut   string
	AlertsNote  string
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
	// Regional is CAIC's full Regional Discussion; set for the named accounts only.
	Regional *regionalView
}

type regionalView struct {
	Title      string
	Issued     string
	Paragraphs []string
	Cut        string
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
	level   int    // 1 to 5, or 0 for no rating
}

// Compose writes the digest for one person (MEDI-305): an overview table with a row per area, most
// 7-day snow first; then a short block per area in the same order, with its danger, bottom line,
// problems, summary and weather; then a link to the Areas page; then every area's full forecast text.
// Important content comes first because email clients clip long messages, and only the full text is
// shortened to fit. Text from the store and the sources is stripped of control characters; the HTML
// template escapes it.
func Compose(to string, list []AreaForecast) (Message, error) {
	sorted := append([]AreaForecast(nil), list...)
	sortByWeekSnow(sorted)
	var msg Message
	for _, limits := range textSteps {
		var err error
		msg, err = render(to, sorted, limits)
		if err != nil || len(msg.HTML) < MaxHTMLBytes {
			return msg, err
		}
	}
	return msg, nil
}

// render writes both parts within limits. Each area gets an even share of the full forecast text that
// is left, so what a short forecast doesn't use goes to the areas after it and no area's text is lost to
// its place in the list.
func render(to string, sorted []AreaForecast, limits textLimits) (Message, error) {
	budget := limits.Full
	v := view{Count: fmt.Sprintf("You have %d saved areas in Medi.", len(sorted))}
	if len(sorted) == 1 {
		v.Count = "You have 1 saved area in Medi."
	}
	var notOut []string
	regionals := map[string]string{} // each Regional Discussion's text to the first area that shows it
	texts := 0                       // areas still to come that have a full forecast
	for _, ar := range sorted {
		if ar.Forecast.Avalanche.Full != nil {
			texts++
		}
	}
	v.AreasURL = areasURL(sorted)
	for i, ar := range sorted {
		limit := budget
		if budget > 0 && texts > 0 {
			limit = budget / texts
		}
		area, used := areaOf(ar, limit, limits)
		area.Anchor = fmt.Sprintf("area-%d", i+1)
		budget -= used
		if ar.Forecast.Avalanche.Full != nil {
			texts--
		}
		v.OpenMeteo = v.OpenMeteo || len(area.Weather) > 0
		if area.Full != nil && area.Full.Regional != nil {
			shareRegional(area.Full.Regional, area.Name, regionals)
		}
		v.ECCC = v.ECCC || area.Town != nil || len(area.Alerts) > 0
		v.Rows = append(v.Rows, rowOf(ar, area))
		v.Areas = append(v.Areas, area)
		if ar.Forecast.NotOut {
			notOut = append(notOut, area.Name)
		}
	}
	if len(notOut) > 0 {
		v.NotOut = "The avalanche forecast was not out yet for " + strings.Join(notOut, ", ") + ". Check your avalanche center before you go."
	}
	if limits.NoFull {
		v.FullLeftOut, v.HasFull = fullLeftOut, true
		for i := range v.Areas {
			v.Areas[i].HasFull = false
		}
	} else {
		v.Discussions = discussionsOf(sorted, limits.Discussion)
		v.HasFull = len(v.Discussions) > 0 || slices.ContainsFunc(v.Areas, func(a areaView) bool { return a.HasFull })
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
func areaOf(ar AreaForecast, limit int, limits textLimits) (areaView, int) {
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
	if vid := r.Video; vid != nil && clean(vid.Text) != "" {
		v.Video = &videoView{
			Text: clean(vid.Text),
			Note: "Summarized by AI from his video of " + vid.PublishedAt.In(location(vid.TimeZone)).Format("Mon Jan 2") + ".",
			URL:  httpURL(vid.URL),
		}
	}
	loc := location(av.TimeZone)
	for i, d := range r.Weather {
		if i == emailDays(MaxWeatherDays) {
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
		view, cut := alertOf(al, limits.Alert)
		v.Alerts = append(v.Alerts, view)
		if cut {
			v.AlertsCut = "Some alert text is left out here. Read the alerts in full at weather.gc.ca."
		}
	}
	v.AlertTitles = alertTitles(v.Alerts)
	if limits.Alert == 0 && len(v.Alerts) > 1 {
		v.Alerts = []alertView{{Title: alertTitles(v.Alerts)}}
	}
	v.AlertsNote = clean(r.AlertsNote)
	if r.Town != nil {
		v.Town = townOf(r.Town, limits.Town)
	}
	if v.Town == nil {
		v.TownNote = clean(r.TownNote)
		if v.TownNote == "" && r.Town != nil {
			v.TownNote = "The town forecast came without text."
		}
	}
	if !hasDiscussion(r.Discussion) {
		v.DiscussionNote = clean(r.DiscussionNote)
		if v.DiscussionNote == "" && r.Discussion != nil {
			v.DiscussionNote = "The forecast discussion came without text."
		}
	}
	if v.Note == "" {
		for _, p := range av.Problems {
			v.Problems = append(v.Problems, problemLine(p))
		}
	}
	used := 0
	if av.Full != nil && v.Note == "" && limit >= 0 {
		v.Full, used = fullOf(av, v.Cut == "", min(MaxFullTextRunes, limit), limits.Discussion)
	}
	v.HasFull = v.Full != nil || v.Town != nil || v.TownNote != "" || len(v.Alerts) > 0 || v.DiscussionNote != ""
	return v, used
}

// sortByWeekSnow orders the areas by the most 7-day snow first: the highest model's total, then the
// lowest's, then the name. Areas with no 7-day snow come last, by name.
func sortByWeekSnow(list []AreaForecast) {
	week := func(ar AreaForecast) *SnowSpan {
		if ar.Forecast.Failed || ar.Forecast.Outlook == nil {
			return nil
		}
		return ar.Forecast.Outlook.Snow7d
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := week(list[i]), week(list[j])
		switch {
		case a != nil && b == nil:
			return true
		case a == nil && b != nil:
			return false
		case a != nil && a.HighIn != b.HighIn:
			return a.HighIn > b.HighIn
		case a != nil && a.LowIn != b.LowIn:
			return a.LowIn > b.LowIn
		}
		return strings.ToLower(list[i].Area.Name) < strings.ToLower(list[j].Area.Name)
	})
}

// dash stands for a missing value in the overview table.
const dash = "–"

// rowOf is the area's row in the overview table.
func rowOf(ar AreaForecast, area areaView) rowView {
	link := area.PortalURL
	if link == "" {
		link = "#" + area.Anchor
	}
	r := rowView{Link: link, Name: area.Name, Danger: bandView{Rating: dash},
		Snow24h: dash, Snow3d: dash, Snow7d: dash, Gust: dash}
	fc := ar.Forecast
	if fc.Failed {
		return r
	}
	top := 0
	for _, b := range area.Bands {
		if _, ok := danger[b.level]; ok && b.level > top {
			top, r.Danger = b.level, b
		}
	}
	if o := fc.Outlook; o != nil {
		r.Snow24h, r.Snow3d, r.Snow7d = snowCell(o.Snow24h), snowCell(o.Snow3d), snowCell(o.Snow7d)
		if o.GustMph != nil {
			r.Gust = fmt.Sprintf("%.0f", math.Round(*o.GustMph))
			if w := clean(o.GustFrom); w != "" {
				r.Gust += " " + w
			}
		}
	}
	warning := fc.Warning
	for _, a := range fc.Alerts {
		warning = warning || strings.EqualFold(strings.TrimSpace(a.Type), "warning")
	}
	if warning {
		r.Warning = "Warning"
	}
	return r
}

// snowCell is "lowest–highest" inches, such as "0.3–4″", or one number when they show the same.
func snowCell(s *SnowSpan) string {
	if s == nil {
		return dash
	}
	return inchRange(inches(s.LowIn), inches(s.HighIn))
}

// inchMark is the double prime the HTML part writes after inches, with no space (design.md, Numbers
// and units). The plain-text part writes a straight double quote instead; see straightQuote.
const inchMark = "″"

// inchRange is "low–high″" with the mark once, after the higher end, or "n″" when both ends show
// the same.
func inchRange(low, high string) string {
	if low == high {
		return low + inchMark
	}
	return low + "–" + high + inchMark
}

// straightQuote writes inches as the plain-text part does: 35" for 35″, since a plain-text mail
// app may not have the double prime in its font.
func straightQuote(s string) string {
	return strings.ReplaceAll(s, inchMark, `"`)
}

var (
	inchRangeWords = regexp.MustCompile(`(\d+(?:\.\d+)?)–(\d+(?:\.\d+)?)″`)
	inchWords      = regexp.MustCompile(`(\d+(?:\.\d+)?)″`)
)

// spokenInches is what a screen reader should say for text holding inches: "2–9″" is "2 to 9
// inches", "1″" is "1 inch". The HTML part gives it as the accessible name of a value standing alone.
func spokenInches(s string) string {
	s = inchRangeWords.ReplaceAllString(s, "$1 to $2″")
	return inchWords.ReplaceAllStringFunc(s, func(m string) string {
		n := strings.TrimSuffix(m, inchMark)
		if n == "1" {
			return n + " inch"
		}
		return n + " inches"
	})
}

// hasInches is true when the text holds a value with the inch mark.
func hasInches(s string) bool {
	return inchWords.MatchString(s)
}

// inches shows snow in whole inches, a tenth under 1 inch, and 0 under a twentieth, so a cell stays
// narrow enough for a phone.
func inches(v float64) string {
	switch tenths := math.Round(v*10) / 10; {
	case tenths <= 0:
		return "0"
	case tenths < 1:
		return fmt.Sprintf("%.1f", tenths)
	}
	return fmt.Sprintf("%.0f", math.Round(v))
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
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	words, size := sizeWord(*low), num(*low)
	if *high != *low {
		size += " to " + num(*high)
		if w := sizeWord(*high); w != words {
			words += " to " + w
		}
	}
	return words + " (size " + size + ")"
}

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

// areasURL is the portal's Areas page, from the first area's portal link; "" when none has one.
func areasURL(list []AreaForecast) string {
	for _, ar := range list {
		u, err := url.Parse(httpURL(ar.Area.PortalURL))
		if err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host + "/areas"
		}
	}
	return ""
}

// discussionsOf returns each office's discussion once, cut at limit runes, in the order the areas first
// use them, with the names of the areas that share it. The first discussion seen for an office is the one shown.
func discussionsOf(sorted []AreaForecast, limit int) []discussionView {
	var out []discussionView
	index := map[string]int{}
	names := map[string][]string{}
	for _, ar := range sorted {
		d := ar.Forecast.Discussion
		if ar.Forecast.Failed || !hasDiscussion(d) {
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
		text, cut := paragraphs(wrapped(d.Text), limit)
		v := discussionView{Office: "Area forecast discussion from NWS " + office, Text: text}
		if cut != "" || d.Cut {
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

// hasDiscussion is false for a discussion with no words, so its area shows the note instead.
func hasDiscussion(d *Discussion) bool {
	return d != nil && strings.TrimSpace(clean(d.Text)) != ""
}

// wrapped joins the hard-wrapped lines of an NWS product into paragraphs: a blank line ends one.
// The product's own section marks, && and $$, are left out.
func wrapped(s string) string {
	var paras []string
	for _, p := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n") {
		if f := strings.Join(strings.Fields(p), " "); f != "" && f != "&&" && f != "$$" {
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

// townOf is the town forecast with at most limit runes of text; nil when no period has any.
func townOf(t *TownForecast, limit int) *townView {
	v := &townView{Title: "Town forecast"}
	if n := clean(t.Town); n != "" {
		v.Title = "Town forecast for " + n
		if t.DistanceKm > 0 {
			v.Title += fmt.Sprintf(" (%d km away)", t.DistanceKm)
		}
	}
	v.Issued = issuedLine(t.IssuedAt, t.TimeZone)
	cut, any := t.Cut, false
	for _, p := range t.Periods {
		whole := strings.Join(strings.Fields(clean(p.Text)), " ")
		if whole == "" {
			continue
		}
		any = true
		text, c := paragraphs(whole, limit)
		cut = cut || c != ""
		if len(text) == 0 {
			break
		}
		limit -= utf8.RuneCountInString(text[0])
		v.Periods = append(v.Periods, townPeriodView{Name: clean(p.Name), Text: text[0]})
	}
	if !any {
		return nil
	}
	if cut {
		v.Cut = "The town forecast continues at weather.gc.ca."
	}
	return v
}

// alertTitles is every different alert title on one line, for an email too big for more.
func alertTitles(alerts []alertView) string {
	var titles []string
	for _, a := range alerts {
		if !slices.Contains(titles, a.Title) {
			titles = append(titles, a.Title)
		}
	}
	return strings.Join(titles, "; ")
}

// alertOf is one alert with at most limit runes of text, and whether text was left out.
func alertOf(a Alert, limit int) (alertView, bool) {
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
	text, cut := paragraphs(wrapped(a.Text), limit)
	v.Text = text
	if !a.ExpiresAt.IsZero() {
		v.Expires = "Expires " + a.ExpiresAt.In(location(a.TimeZone)).Format("Mon Jan 2, 3:04 PM MST")
	}
	return v, cut != "" || a.Cut
}

// fullOf is the full forecast section and the runes of text it used, at most limit. When the key
// messages were quoted whole, the section they came from is not repeated.
func fullOf(av Avalanche, keyShownWhole bool, limit, regionalLimit int) (*fullView, int) {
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
	if rd := full.RegionalDiscussion; rd != nil && regionalLimit > 0 {
		paras, cut := paragraphs(rd.Text, regionalLimit)
		if len(paras) > 0 {
			rv := &regionalView{Title: clean(rd.Title), Paragraphs: paras, Cut: cut}
			if rd.Cut || rv.Cut != "" {
				rv.Cut = "The Regional Discussion continues on CAIC's site."
			}
			if !rd.IssuedAt.IsZero() {
				rv.Issued = "Issued " + rd.IssuedAt.In(location(rd.TimeZone)).Format(timeFormat)
			}
			v.Regional = rv
		}
	}
	if len(v.Days) == 0 && len(v.Sections) == 0 && v.CAICURL == "" && v.Regional == nil && v.Cut == "" {
		return nil, 0
	}
	return v, limit - left
}

// shareRegional replaces a Regional Discussion that an earlier area already shows with that area's name.
func shareRegional(rv *regionalView, area string, shown map[string]string) {
	key := strings.Join(rv.Paragraphs, "\n")
	if first, ok := shown[key]; ok {
		rv.Paragraphs, rv.Cut = []string{"The same text as under " + first + " above."}, ""
		return
	}
	shown[key] = area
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
		v.level = b.Level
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

// weatherLine is one day, such as "Today: 0.7–7.9″ of snow, gusts 20 to 35 mph from NW".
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
		low, high := fmt.Sprintf("%.1f", *d.SnowLowIn), fmt.Sprintf("%.1f", *d.SnowHighIn)
		parts = append(parts, inchRange(low, high)+" of snow")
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

// The plain-text part, in the HTML part's order. Each line here has the same words as the HTML part,
// but for the overview table, which is one line per area; links follow on their own line.
var textTemplate = texttemplate.Must(texttemplate.New("text").Funcs(texttemplate.FuncMap{
	"straight": straightQuote,
}).Parse(`Your Medi areas
{{.Count}}

` + overviewTitle + `
` + overviewKey + `
{{range $i, $r := .Rows}}{{if $i}}
{{end}}{{with $r}}
{{.Name}}
Danger today {{.Danger.Rating}}. Snow 24 h {{straight .Snow24h}}, 3 days {{straight .Snow3d}}, 7 days {{straight .Snow7d}}. Gust {{.Gust}}.{{if .Warning}} {{.Warning}}.{{end}}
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
{{- if .Note}}
{{.Note}}
{{- end}}
{{- range .Bands}}
{{.Rating}}, {{.Name}}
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
{{- if .Summary}}

Summary
{{.Summary}}
{{.SummaryNote}}
{{- end}}
{{- with .Video}}

What Chris Tomer says
{{.Text}}
{{.Note}}
{{- if .URL}}
Watch it on YouTube
{{.URL}}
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
{{end}}{{if .PortalURL}}
Open in Medi
{{.PortalURL}}
{{end}}{{end}}
{{- if .AreasURL}}
------------------------------------------------------------

See all areas on the map
{{.AreasURL}}
{{end}}
{{- if .HasFull}}
------------------------------------------------------------

Full forecasts
{{- if .FullLeftOut}}
{{.FullLeftOut}}
{{- end}}
{{range .Areas}}{{if .HasFull}}
{{.Name}}
{{- with .Full}}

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
{{- if .Regional}}

Regional Discussion{{if .Regional.Title}}: {{.Regional.Title}}{{end}}
{{- if .Regional.Issued}}
{{.Regional.Issued}}
{{- end}}
{{- range .Regional.Paragraphs}}
{{.}}
{{- end}}
{{- if .Regional.Cut}}
{{.Regional.Cut}}
{{- end}}
{{- if .CAICURL}}
Regional Discussion at CAIC
{{.CAICURL}}
{{- end}}
{{- else if .CAICURL}}

Regional Discussion
CAIC writes a longer Regional Discussion on its site.
Regional Discussion at CAIC
{{.CAICURL}}
{{- end}}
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
{{- if .AlertsCut}}
{{.AlertsCut}}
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
{{- if .Cut}}
{{.Cut}}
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
{{end}}
{{- end -}}
------------------------------------------------------------
{{if .OpenMeteo}}
Weather data by Open-Meteo.com, CC BY 4.0
` + openMeteoURL + `
` + ccByURL + `
{{end}}{{if .ECCC}}` + ecccCredit + `
` + ecccURL + `
{{end}}` + creditLine + `
`))

// The overview table's title and key, the same in both parts.
const (
	overviewTitle = "Overview, most snow in 7 days first"
	overviewKey   = "Snow in inches for the next 24 hours, 3 days and 7 days, lowest to highest model. Peak gust in mph over the next 24 hours."
)

// Colours and sizes follow design.md: ink on a white ground, quiet text, 1 px rules, the danger
// scale colours only next to a rating's number and word, nothing smaller than 14 px. Styles are
// inline because many email clients drop a style sheet. Nothing has a fixed width over 375 px, so
// the email fits a phone; max-width only keeps lines short on a wide screen. The overview is a real
// table with inline styles, which Gmail, Apple Mail and Outlook all keep, narrow enough for 320 px:
// the numbers are short and every cell can wrap.
var htmlTemplate = htmltemplate.Must(htmltemplate.New("html").Funcs(htmltemplate.FuncMap{
	"hasInches": hasInches,
	"spoken":    spokenInches,
}).Parse(`{{define "snow"}}{{if hasInches .}}<span role="img" aria-label="{{spoken .}}">{{.}}</span>{{else}}{{.}}{{end}}{{end}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>Your Medi areas</title>
</head>
<body style="margin:0;padding:0;background:#FFFFFF;color:#0A0A0A;font-family:'Sofia Sans',system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:16px;line-height:1.5;font-variant-numeric:tabular-nums">
<div style="max-width:600px;margin:0 auto;padding:16px">
<h1 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">Your Medi areas</h1>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.Count}}</p>
<h2 style="margin:24px 0 4px;font-size:20px;font-weight:750;line-height:1.25">` + overviewTitle + `</h2>
<p style="margin:0 0 8px;font-size:14px;color:#55575C">` + overviewKey + `</p>
<table width="100%" cellpadding="0" cellspacing="0" border="0" style="width:100%;border-collapse:collapse;font-size:14px;line-height:1.35">
<tr>
<th scope="col" style="padding:6px 4px;text-align:left;color:#55575C">Area</th>
<th scope="col" style="padding:6px 4px;text-align:right;color:#55575C">24 h</th>
<th scope="col" style="padding:6px 4px;text-align:right;color:#55575C">3 days</th>
<th scope="col" style="padding:6px 4px;text-align:right;color:#55575C">7 days</th>
<th scope="col" style="padding:6px 4px;text-align:right;color:#55575C">Gust</th>
</tr>
{{- range .Rows}}
<tr style="border-top:1px solid #D5D6DA">
<td style="padding:8px 4px;overflow-wrap:anywhere"><a href="{{.Link}}" style="color:#1747B5;font-weight:700">{{.Name}}</a><br>{{with .Danger}}{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:6px;vertical-align:-2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B6B8BE;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#55575C">{{.Rating}}</span>{{end}}{{end}}{{if .Warning}}<br><strong style="font-weight:800">{{.Warning}}</strong>{{end}}</td>
<td align="right" style="padding:8px 4px">{{template "snow" .Snow24h}}</td>
<td align="right" style="padding:8px 4px">{{template "snow" .Snow3d}}</td>
<td align="right" style="padding:8px 4px">{{template "snow" .Snow7d}}</td>
<td align="right" style="padding:8px 4px">{{.Gust}}</td>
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
{{- if .Note}}
<p style="margin:0;color:#55575C">{{.Note}}</p>
{{- end}}
{{- if .Bands}}
<p style="margin:0">{{range $i, $b := .Bands}}{{if $i}}<br>{{end}}{{with $b}}{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:8px;vertical-align:-2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B6B8BE;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#55575C">{{.Rating}}</span>{{end}}, {{.Name}}{{end}}{{end}}</p>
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
{{- if .Summary}}
<h3 style="margin:16px 0 8px;font-size:18px">Summary</h3>
<p style="margin:0;font-size:18px;font-weight:600;line-height:1.35">{{.Summary}}</p>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.SummaryNote}}</p>
{{- end}}
{{- with .Video}}
<h3 style="margin:16px 0 8px;font-size:18px">What Chris Tomer says</h3>
<p style="margin:0">{{.Text}}</p>
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.Note}}{{if .URL}} <a href="{{.URL}}" style="color:#1747B5">Watch it on YouTube</a>{{end}}</p>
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
{{- end}}
{{- if .PortalURL}}
<p style="margin:16px 0 0;font-size:14px"><a href="{{.PortalURL}}" style="color:#1747B5">Open in Medi</a></p>
{{- end}}
</div>
{{- end}}
{{- if .AreasURL}}
<div style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:16px">
<p style="margin:0"><a href="{{.AreasURL}}" style="color:#1747B5;font-weight:700">See all areas on the map</a></p>
</div>
{{- end}}
{{- if .HasFull}}
<div style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:24px">
<h2 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">Full forecasts</h2>
{{- if .FullLeftOut}}
<p style="margin:8px 0 0">{{.FullLeftOut}}</p>
{{- end}}
{{- range .Areas}}{{if .HasFull}}
<h3 style="margin:24px 0 0;font-size:20px;font-weight:750;line-height:1.25">{{.Name}}</h3>
{{- with .Full}}
<h4 style="margin:16px 0 8px;font-size:18px;font-weight:700">Full avalanche forecast</h4>
{{- if .Times}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Times}}</p>
{{- end}}
{{- if .Days}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">Danger by elevation</h4>
{{- range .Days}}
<p style="margin:8px 0 4px;font-weight:600">{{.Label}}</p>
{{- range .Bands}}
<p style="margin:0 0 4px">{{if .Colour}}<span aria-hidden="true" style="display:inline-block;width:14px;height:14px;margin-right:8px;vertical-align:-2px;background:{{.Colour}};{{if .Outline}}border:1px solid #B6B8BE;{{end}}"></span><strong style="font-weight:800">{{.Rating}}</strong>{{else}}<span style="color:#55575C">{{.Rating}}</span>{{end}}, {{.Name}}</p>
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
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Cut}}</p>
{{- end}}
{{- if .Regional}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">Regional Discussion{{if .Regional.Title}}: {{.Regional.Title}}{{end}}</h4>
{{- if .Regional.Issued}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Regional.Issued}}</p>
{{- end}}
{{- range .Regional.Paragraphs}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- if .Regional.Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Regional.Cut}}</p>
{{- end}}
{{- if .CAICURL}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.CAICURL}}" style="color:#1747B5">Regional Discussion at CAIC</a></p>
{{- end}}
{{- else if .CAICURL}}
<h4 style="margin:16px 0 4px;font-size:16px;font-weight:700">Regional Discussion</h4>
<p style="margin:0">CAIC writes a longer Regional Discussion on its site.</p>
<p style="margin:4px 0 0;font-size:14px"><a href="{{.CAICURL}}" style="color:#1747B5">Regional Discussion at CAIC</a></p>
{{- end}}
{{- end}}
{{- if .Alerts}}
<h4 style="margin:16px 0 8px;font-size:18px;font-weight:700">Alerts</h4>
{{- range .Alerts}}
<p style="margin:0 0 4px"><strong style="font-weight:800">{{.Title}}</strong></p>
{{- range .Text}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- if .Expires}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Expires}}</p>
{{- end}}
{{- end}}
{{- if .AlertsCut}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.AlertsCut}}</p>
{{- end}}
{{- end}}
{{- with .Town}}
<h4 style="margin:16px 0 8px;font-size:18px;font-weight:700">{{.Title}}</h4>
{{- if .Issued}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Issued}}</p>
{{- end}}
{{- range .Periods}}
<p style="margin:0 0 8px"><strong>{{.Name}}:</strong> {{.Text}}</p>
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Cut}}</p>
{{- end}}
{{- end}}
{{- if .TownNote}}
<h4 style="margin:16px 0 8px;font-size:18px;font-weight:700">Town forecast</h4>
<p style="margin:0;color:#55575C">{{.TownNote}}</p>
{{- end}}
{{- if .DiscussionNote}}
<h4 style="margin:16px 0 8px;font-size:18px;font-weight:700">Forecast discussion</h4>
<p style="margin:0;color:#55575C">{{.DiscussionNote}}</p>
{{- end}}
{{- end}}{{end}}
{{- range .Discussions}}
<h3 style="margin:24px 0 0;font-size:20px;font-weight:750;line-height:1.25">{{.Office}}</h3>
{{- if .Issued}}
<p style="margin:4px 0 0;font-size:14px;color:#55575C">{{.Issued}}</p>
{{- end}}
<p style="margin:4px 0 12px;font-size:14px;color:#55575C">{{.Areas}}</p>
{{- range .Text}}
<p style="margin:0 0 8px">{{.}}</p>
{{- end}}
{{- if .Cut}}
<p style="margin:0 0 8px;font-size:14px;color:#55575C">{{.Cut}}</p>
{{- end}}
{{- end}}
</div>
{{- end}}
<div style="border-top:1px solid #D5D6DA;margin-top:24px;padding-top:16px;font-size:14px;color:#55575C">
{{- if .OpenMeteo}}
<p style="margin:0 0 4px"><a href="` + openMeteoURL + `" style="color:#1747B5">Weather data by Open-Meteo.com</a>, <a href="` + ccByURL + `" style="color:#1747B5">CC BY 4.0</a></p>
{{- end}}
{{- if .ECCC}}
<p style="margin:0 0 4px"><a href="` + ecccURL + `" style="color:#1747B5">` + ecccCredit + `</a></p>
{{- end}}
<p style="margin:0">` + creditLine + `</p>
</div>
</div>
</body>
</html>
`))
