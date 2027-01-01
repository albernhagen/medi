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
	"medi/internal/htmltext"
	"medi/internal/weather"
)

// morningTitle is the title of the phone's morning summary.
const morningTitle = "Morning summary: danger and 24-hour snow"

const (
	// maxNameRunes cuts a center's name, which comes from outside. An area's own is at most 60 characters.
	maxNameRunes = 100
	// maxPhoneBytes caps a notification's text as JSON. A push server takes 4,096 bytes in all.
	maxPhoneBytes = 3000
)

// Credit is a source's credit line and its link.
type Credit struct{ Text, URL string }

var (
	openMeteoCredit = Credit{"Weather data by Open-Meteo.com, CC BY 4.0", "https://open-meteo.com/"}
	ecccCredit      = Credit{weather.ECCCCredit, weather.ECCCLicenceURL}
)

// areaAlerts is what one message tells about one area.
type areaAlerts struct {
	Name string
	// Lines are the avalanche events' sentences and Center is who wrote the forecast they come from, empty
	// without any.
	Lines  []string
	Center string
	// Weather are the snow and weather warning sentences. Each warning names its own source.
	Weather []string
	Credits []Credit
	URL     string
}

// newAreaAlerts writes the events as sentences, each once.
func newAreaAlerts(name, center, url string, events []Event) areaAlerts {
	out := areaAlerts{Name: clean(name), URL: url}
	for _, e := range events {
		lines := &out.Weather
		if e.Type != alerts.Snow && e.Type != alerts.WeatherWarning {
			lines, out.Center = &out.Lines, clean(center)
		}
		if e.Credit != (Credit{}) {
			out.Credits = append(out.Credits, e.Credit)
		}
		if !slices.Contains(*lines, e.Text) {
			*lines = append(*lines, e.Text)
		}
		if e.Quote != "" {
			*lines = append(*lines, e.Quote)
		}
	}
	return out
}

// phoneText is the body of the area's notification; its title is the area's name.
func (a areaAlerts) phoneText() string {
	lines := slices.Clone(a.Lines)
	if a.Center != "" {
		lines = append(lines, "From "+a.Center+".")
	}
	return fitted(append(lines, a.Weather...))
}

// fitted joins the sentences for a notification. When they do not all fit it says how many are left.
func fitted(sentences []string) string {
	text := ""
	for i, sentence := range sentences {
		next := strings.TrimSpace(text + " " + sentence)
		if raw, err := json.Marshal(next); err != nil || len(raw) > maxPhoneBytes {
			return strings.TrimSpace(fmt.Sprintf("%s And %d more in Medi.", text, len(sentences)-i))
		}
		text = next
	}
	return text
}

// videoTitle heads the message about a new video.
const videoTitle = "Chris Tomer's new video"

// videoNote says who wrote the summary, as the daily email does.
const videoNote = "Summarized by AI from his video."

// videoText is what one message tells about the new video.
type videoText struct {
	// Published says when he published it.
	Published string
	Parts     []videoPart
}

// videoPart is one county's summary with the person's areas in it.
type videoPart struct {
	Areas             []string
	Takeaway, Changed string
	// URL is the first area's page, which has the whole summary.
	URL string
}

// Names is the areas as one line.
func (p videoPart) Names() string { return strings.Join(p.Areas, ", ") }

// Rest stands in for a summary with neither line.
func (p videoPart) Rest() string {
	if p.Takeaway+p.Changed != "" {
		return ""
	}
	return "What he says is on the area's page."
}

// phoneText is the body of the notification.
func (v videoText) phoneText() string {
	var lines []string
	for _, p := range v.Parts {
		line := p.Names() + ":"
		for _, s := range []string{p.Takeaway, labelled("What changed: ", p.Changed), p.Rest()} {
			if s != "" {
				line += " " + s
			}
		}
		lines = append(lines, line)
	}
	return fitted(append(lines, videoNote))
}

// labelled is text after its label, or "" without text.
func labelled(label, text string) string {
	if text == "" {
		return ""
	}
	return label + text
}

// subjectOf names what the email is about: list, the video or both.
func subjectOf(list []areaAlerts, video *videoText) string {
	var about []string
	switch len(list) {
	case 0:
	case 1:
		about = append(about, list[0].Name)
	default:
		about = append(about, fmt.Sprintf("%d areas", len(list)))
	}
	if video != nil {
		about = append(about, videoTitle)
	}
	if len(list) > 1 || len(about) > 1 {
		return "Medi alerts: " + strings.Join(about, " and ")
	}
	return "Medi alert: " + about[0]
}

// writeEmail is one email about every area in list, and the new video unless it is nil.
func writeEmail(to string, list []areaAlerts, video *videoText, portal string) (digest.Message, error) {
	subject := subjectOf(list, video)
	choose := ""
	if portal != "" {
		choose = portal + "/notifications"
	}
	var text strings.Builder
	for _, a := range list {
		text.WriteString(a.Name + "\n")
		for _, line := range a.Lines {
			text.WriteString(line + "\n")
		}
		if a.Center != "" {
			text.WriteString("From " + a.Center + ".\n")
		}
		for _, line := range a.Weather {
			text.WriteString(line + "\n")
		}
		if a.URL != "" {
			text.WriteString("Forecast in Medi\n" + a.URL + "\n")
		}
		text.WriteString("\n")
	}
	if video != nil {
		text.WriteString(videoTitle + "\n" + video.Published + " " + videoNote + "\n\n")
		for _, p := range video.Parts {
			for _, line := range []string{p.Names(), p.Takeaway, labelled("What changed: ", p.Changed), p.Rest()} {
				if line != "" {
					text.WriteString(line + "\n")
				}
			}
			if p.URL != "" {
				text.WriteString("Forecast in Medi\n" + p.URL + "\n")
			}
			text.WriteString("\n")
		}
	}
	if choose != "" {
		text.WriteString("Choose what Medi sends you\n" + choose + "\n")
	}
	var credits []Credit
	for _, a := range list {
		for _, c := range a.Credits {
			if !slices.Contains(credits, c) {
				credits = append(credits, c)
				text.WriteString(c.Text + "\n" + c.URL + "\n")
			}
		}
	}
	var html strings.Builder
	if err := emailHTML.Execute(&html, map[string]any{"Title": subject, "Areas": list, "Video": video, "VideoTitle": videoTitle, "VideoNote": videoNote, "Choose": choose, "Credits": credits}); err != nil {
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
{{- if .Video}}
<h2 style="margin:0 0 4px;font-size:20px;font-weight:750;line-height:1.25">{{.VideoTitle}}</h2>
<p style="margin:0;font-size:14px;color:#55575C">{{.Video.Published}} {{.VideoNote}}</p>
{{- range .Video.Parts}}
<h3 style="margin:16px 0 4px;font-size:18px">{{.Names}}</h3>
{{- if .Takeaway}}
<p style="margin:0;font-weight:600">{{.Takeaway}}</p>
{{- end}}
{{- if .Changed}}
<p style="margin:8px 0 0"><strong style="font-weight:700">What changed</strong><br>{{.Changed}}</p>
{{- end}}
{{- if .Rest}}
<p style="margin:0">{{.Rest}}</p>
{{- end}}
{{- if .URL}}
<p style="margin:4px 0 0"><a href="{{.URL}}" style="color:#1747B5;font-weight:700">Forecast in Medi</a></p>
{{- end}}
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

// words is the likely range in whole inches, or "" for none and for less than half an inch.
func (s *SnowRange) words() string {
	if s == nil || math.Round(s.HighIn) < 1 {
		return ""
	}
	return wholeInches(s.LowIn, s.HighIn)
}

// wholeInches is a range such as "2 to 9 in", or "9 in" when both ends round to it.
func wholeInches(low, high float64) string {
	low, high = math.Round(low), math.Round(high)
	if low == high {
		return fmt.Sprintf("%.0f in", high)
	}
	return fmt.Sprintf("%.0f to %.0f in", low, high)
}

// morningText is the summary's body.
func morningText(list []morningArea) string {
	sentences := make([]string, len(list))
	for i, a := range list {
		sentences[i] = a.text()
	}
	return fitted(sentences)
}

// clean drops control characters, trims spaces and cuts a long name.
func clean(s string) string {
	return cut(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)), maxNameRunes)
}

// oneLine puts text of several lines on one, without control or invisible characters.
func oneLine(s string) string { return strings.Join(strings.Fields(htmltext.Clean(s)), " ") }

// cut shortens text to most runes.
func cut(s string, most int) string {
	runes := []rune(s)
	if len(runes) <= most {
		return s
	}
	return string(runes[:most-1]) + "…"
}
