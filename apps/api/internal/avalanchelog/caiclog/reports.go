package caiclog

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/htmltext"
	"medi/internal/providers/caic"
)

const (
	// ReportsFeed is the ID of the field reports' state. Their documents have the source caic, as the
	// avalanches do.
	ReportsFeed = "caicReports"

	// maxWeakLayersBytes is for the weak layers of all of a report's snowpack observations.
	maxWeakLayersBytes = 1_000
)

// fieldReportID is a field report's SourceID; empty for an ID that can't be used. An avalanche's own ID has no
// underscore, so the two can't be the same.
func fieldReportID(id caic.Text) string {
	trimmed := strings.TrimSpace(string(id))
	if !validID.MatchString(trimmed) {
		return ""
	}
	return "report_" + trimmed
}

// ReportPage reads one page of field reports. One from before the season is left out of the page: what Medi
// stored of an earlier season stays as it is.
func (s *Source) ReportPage(ctx context.Context, number int) (avalanchelog.Page, error) {
	list, err := s.client.GetFieldReports(ctx, number)
	if err != nil {
		return avalanchelog.Page{}, refusal(err)
	}
	page := avalanchelog.Page{Batch: avalanchelog.Batch{Unreadable: list.Skipped}}
	from := seasonStart(s.now())
	older := 0
	for _, o := range list.Items {
		id := fieldReportID(o.ID)
		if id == "" {
			page.Unreadable++
			continue
		}
		day, ok := s.observedDay(o.ObservedAt)
		if ok && day < from {
			older++
			if _, usable := toFieldReport(id, day, o); usable {
				page.UsableBeforeHistory = true
			}
			continue
		}
		if slices.Contains(page.IDs, id) {
			continue
		}
		page.IDs = append(page.IDs, id)
		if !ok {
			continue
		}
		if page.Oldest == "" || day < page.Oldest {
			page.Oldest = day
		}
		if r, ok := toFieldReport(id, day, o); ok {
			page.Reports = append(page.Reports, r)
		}
	}
	page.BeforeHistory = older > 0 && len(page.IDs) == 0
	return page, nil
}

// seasonStart is the 1 October before a time, in Colorado.
func seasonStart(now time.Time) string {
	now = now.In(denver)
	year := now.Year()
	if now.Month() < time.October {
		year--
	}
	return time.Date(year, time.October, 1, 0, 0, 0, 0, denver).Format(time.DateOnly)
}

// toFieldReport maps one report. False when CAIC has not approved it or it has no coordinates.
func toFieldReport(id, day string, o caic.FieldReport) (avalanchelog.Report, bool) {
	lat, latOK := coordinate(o.Latitude, 90)
	lon, lonOK := coordinate(o.Longitude, 180)
	if !latOK || !lonOK || !strings.EqualFold(code(o.Status), "approved") {
		return avalanchelog.Report{}, false
	}
	avalanches, _ := strconv.Atoi(string(o.AvalancheObservationsCount))
	area := fromHTML(o.Area, maxAreaBytes)
	region := fromHTML(o.BackcountryZone.Title, maxAreaBytes)
	if region == "" {
		region = area
	}
	words, weakLayers := []string{fromHTML(o.Description, maxTextBytes)}, []string{}
	for _, snow := range o.SnowpackObservations {
		words = append(words, fromHTML(snow.Comments, maxTextBytes))
		weakLayers = append(weakLayers, fromHTML(snow.WeakLayers, maxWeakLayersBytes))
	}
	return avalanchelog.Report{
		Source: avalanchelog.CAIC, SourceID: id, URL: link(o.RelatedReportLinks.ExternalCanonicalReport),
		ObservedOn: day, Latitude: lat, Longitude: lon, Approximate: o.IsAnonymousLocation == "true",
		Title: area, Region: region, Text: joinWords(words, "\n\n", maxTextBytes),
		Activities: []string{}, Instability: []string{},
		Signs: toSigns(o.SnowpackObservations), WeakLayers: joinWords(weakLayers, "\n", maxWeakLayersBytes),
		// Nobody sets off or is caught by an avalanche they didn't see.
		SawAvalanche: o.SawAvalanche == "true" || o.TriggeredAvalanche == "true" || o.CaughtInAvalanche == "true" || avalanches > 0,
		Avalanches:   []avalanchelog.Avalanche{},
	}, true
}

// fromHTML is a stranger's HTML as plain text, cut.
func fromHTML(t caic.Text, limit int) string {
	return avalanchelog.CutText(htmltext.ToText(string(t)), limit)
}

// joinWords joins the texts that say something, each once.
func joinWords(texts []string, between string, limit int) string {
	var said []string
	for _, text := range texts {
		if text != "" && !slices.Contains(said, text) {
			said = append(said, text)
		}
	}
	return avalanchelog.CutText(strings.Join(said, between), limit)
}

// Words for cracking and collapsing that aren't a strength, in lower case. "None" was seen in the feed; the
// others are the likely spellings.
var (
	noSign  = map[string]bool{"none": true, "no": true, "false": true}
	notSaid = map[string]bool{"": true, "unknown": true, "n/a": true, "not observed": true}
)

// toSigns gives each sign any of the snowpack observations has, with CAIC's words for how strong it was. It is
// none only when one of them says none for both and no other has a sign.
func toSigns(snowpack []caic.SnowpackObservation) []avalanchelog.Sign {
	var cracking, collapsing []string
	none := false
	for _, o := range snowpack {
		crack, collapse := code(o.Cracking), code(o.Collapsing)
		none = none || noSign[strings.ToLower(crack)] && noSign[strings.ToLower(collapse)]
		cracking, collapsing = append(cracking, strength(crack)), append(collapsing, strength(collapse))
	}
	var out []avalanchelog.Sign
	if words := joinWords(cracking, ", ", maxCodeBytes); words != "" {
		out = append(out, avalanchelog.Sign{Code: avalanchelog.SignCracking, Strength: words})
	}
	if words := joinWords(collapsing, ", ", maxCodeBytes); words != "" {
		out = append(out, avalanchelog.Sign{Code: avalanchelog.SignCollapsing, Strength: words})
	}
	if len(out) == 0 && none {
		out = append(out, avalanchelog.Sign{Code: avalanchelog.SignNone})
	}
	return out
}

// strength is the word when it says there was a sign, or empty.
func strength(word string) string {
	if lower := strings.ToLower(word); noSign[lower] || notSaid[lower] {
		return ""
	}
	return word
}
