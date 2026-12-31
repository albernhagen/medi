package alertcheck

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"
	"unicode"

	"medi/internal/alerts"
	"medi/internal/avalanche"
	"medi/internal/digest"
)

// morningTitle is the title of the phone's morning summary.
const morningTitle = "Morning summary: danger and 24-hour snow"

const (
	// maxNameRunes cuts a center's or a warning's name, which comes from outside. An area's own is at most 60
	// characters.
	maxNameRunes = 100
	// maxBodyBytes caps a notification's text as JSON. A push server takes 4,096 bytes in all.
	maxBodyBytes = 3000
)

// areaAlerts is what one message tells about one area.
type areaAlerts struct {
	Name string
	// Lines are the avalanche alerts' sentences, which come from Center.
	Lines  []string
	Center string
	// Weather are the snow's and the weather warnings' sentences.
	Weather []string
	URL     string
	// Credits are the credit lines of what Weather tells.
	Credits []Credit
}

// newAreaAlerts writes the events as sentences, each once.
func newAreaAlerts(name, center, url string, events []Event) areaAlerts {
	out := areaAlerts{Name: clean(name), Center: clean(center), URL: url}
	for _, e := range events {
		lines := &out.Lines
		if e.Type == alerts.Snow || e.Type == alerts.WeatherWarning {
			lines = &out.Weather
		}
		if !slices.Contains(*lines, e.Text) {
			*lines = append(*lines, e.Text)
		}
		out.Credits = addCredit(out.Credits, e.Credit)
	}
	if len(out.Lines) == 0 {
		out.Center = ""
	}
	return out
}

// addCredit adds a credit line unless it is empty or there already.
func addCredit(list []Credit, c Credit) []Credit {
	if c.Text == "" || slices.Contains(list, c) {
		return list
	}
	return append(list, c)
}

// sentences are everything told of the area, in order.
func (a areaAlerts) sentences() []string {
	out := slices.Clone(a.Lines)
	if a.Center != "" {
		out = append(out, "From "+a.Center+".")
	}
	return append(out, a.Weather...)
}

// phoneText is the body of the area's notification; its title is the area's name.
func (a areaAlerts) phoneText() string {
	return fitted(a.sentences())
}

// writeEmail is one email about every area in list.
func writeEmail(to string, list []areaAlerts, portal string) (digest.Message, error) {
	subject := "Medi alert: " + list[0].Name
	if len(list) > 1 {
		subject = fmt.Sprintf("Medi alerts: %d areas", len(list))
	}
	choose := ""
	if portal != "" {
		choose = portal + "/notifications"
	}
	var credits []Credit
	var text strings.Builder
	for _, a := range list {
		text.WriteString(a.Name + "\n" + strings.Join(a.sentences(), "\n") + "\n")
		for _, c := range a.Credits {
			credits = addCredit(credits, c)
		}
		if a.URL != "" {
			text.WriteString("Forecast in Medi\n" + a.URL + "\n")
		}
		text.WriteString("\n")
	}
	if choose != "" {
		text.WriteString("Choose what Medi sends you\n" + choose + "\n")
	}
	for _, c := range credits {
		text.WriteString("\n" + c.Text + "\n" + c.URL + "\n")
	}
	var html strings.Builder
	if err := emailHTML.Execute(&html, map[string]any{"Title": subject, "Areas": list, "Choose": choose, "Credits": credits}); err != nil {
		return digest.Message{}, fmt.Errorf("write the alert email: %w", err)
	}
	return digest.Message{To: to, Subject: subject, Body: text.String(), HTML: html.String()}, nil
}

// emailHTML follows the daily email's look (design.md): white ground, ink text, 1 px rules and no danger
// colour, since every rating is in words.
var emailHTML = template.Must(template.New("alert").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>{{.Title}}</title>
</head>
<body style="margin:0;padding:0;background:#FFFFFF;color:#0A0A0A;font-family:'Sofia Sans',system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:16px;line-height:1.5;font-variant-numeric:tabular-nums">
<div style="max-width:600px;margin:0 auto;padding:16px;overflow-wrap:anywhere">
{{- range .Areas}}
<h2 style="margin:0 0 4px;font-size:20px;font-weight:750;line-height:1.25">{{.Name}}</h2>
{{- range .Lines}}
<p style="margin:0">{{.}}</p>
{{- end}}
{{- if .Center}}
<p style="margin:4px 0 0;font-size:14px;color:#55575C">From {{.Center}}.</p>
{{- end}}
{{- range .Weather}}
<p style="margin:0">{{.}}</p>
{{- end}}
{{- if .URL}}
<p style="margin:4px 0 0"><a href="{{.URL}}" style="color:#1747B5;font-weight:700">Forecast in Medi</a></p>
{{- end}}
<hr style="border:0;border-top:1px solid #D5D6DA;margin:16px 0">
{{- end}}
{{- if .Choose}}
<p style="margin:0;font-size:14px"><a href="{{.Choose}}" style="color:#1747B5">Choose what Medi sends you</a></p>
{{- end}}
{{- range .Credits}}
<p style="margin:4px 0 0;font-size:14px"><a href="{{.URL}}" style="color:#1747B5">{{.Text}}</a></p>
{{- end}}
</div>
</body>
</html>
`))

// morningArea is one area of the phone's morning summary.
type morningArea struct {
	name string
	// today is the day's highest danger, DangerNone when there is no rating.
	today avalanche.DangerLevel
	// unread is true when the forecast could not be read; notOut when it is not out yet, past the cutoff.
	unread, notOut bool
	// quiet is true when it is quiet hours in the area's time zone, so the summary leaves its forecast out.
	quiet bool
	// snow is nil when Medi has no saved forecast for the area.
	snow *SnowRange
}

// text is the area's sentence, such as "Red Mountain Pass 3 Considerable, 2 to 9 in."
func (a morningArea) text() string {
	out := clean(a.name)
	switch {
	case a.quiet:
		out += ": left out, still quiet hours there"
	case a.today.Rated():
		out += " " + dangerWords(a.today)
	case a.unread:
		out += ": avalanche forecast could not be read"
	case a.notOut:
		out += ": avalanche forecast not out yet"
	default:
		out += ": no danger rating today"
	}
	if snow := a.snow.words(); snow != "" {
		out += ", " + snow
	}
	return out + "."
}

// words is the range in whole inches, such as "2 to 9 in", or "" for none and for less than half an inch.
func (s *SnowRange) words() string {
	if s == nil {
		return ""
	}
	if math.Round(s.HighIn) < 1 {
		return ""
	}
	return wholeInches(s.LowIn, s.HighIn)
}

// morningText is the summary's body.
func morningText(list []morningArea) string {
	sentences := make([]string, len(list))
	for i, a := range list {
		sentences[i] = a.text()
	}
	return fitted(sentences)
}

// fitted joins the parts. When not every one fits in a notification it ends with how many are left.
func fitted(parts []string) string {
	text := ""
	for i, part := range parts {
		next := strings.TrimSpace(text + " " + part)
		if raw, err := json.Marshal(next); err != nil || len(raw) > maxBodyBytes {
			return strings.TrimSpace(fmt.Sprintf("%s And %d more in Medi.", text, len(parts)-i))
		}
		text = next
	}
	return text
}

// clean drops control characters, trims spaces and cuts a long name.
func clean(s string) string {
	runes := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)))
	if len(runes) > maxNameRunes {
		runes = append(runes[:maxNameRunes-1], '…')
	}
	return string(runes)
}
