package caiclog

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html/atom"

	"medi/internal/avalanchelog"
	"medi/internal/htmltext"
	"medi/internal/providers/caic"
)

const (
	// reportPrefix keeps the ID of a field report apart from the ID of an avalanche: both are stored under CAIC.
	reportPrefix = "report-"
	// maxSnowpack caps the snowpack observations read of one report.
	maxSnowpack        = 20
	maxWeakLayersBytes = 2_000
)

// reportID is the SourceID a field report is stored under, or "" when CAIC's ID can't be part of a document ID.
func reportID(t caic.Text) string {
	if id := reportPrefix + strings.TrimSpace(string(t)); id != reportPrefix && validID.MatchString(id) {
		return id
	}
	return ""
}

// FieldReports reads one page of field reports. The history Medi wants of them starts with the current season,
// on 1 October. An older one is left out of IDs too: in a new season the first pages still hold last season's,
// and those that are stored must not be taken for withdrawn.
func (s *Source) FieldReports(ctx context.Context, number int) (avalanchelog.Page, error) {
	list, err := s.client.GetFieldReports(ctx, number)
	if err != nil {
		return avalanchelog.Page{}, refusal(err)
	}
	now := s.now()
	first, _ := avalanchelog.SeasonDays(avalanchelog.SeasonOf(now.In(denver).Format(time.DateOnly)))
	page := avalanchelog.Page{Batch: avalanchelog.Batch{Unreadable: list.Skipped}, BeforeHistory: len(list.Items) > 0}
	for _, o := range list.Items {
		day, dated := observedOn(o.ObservedAt, now.Add(maxAhead))
		if dated && day < first {
			continue
		}
		// Only when every report is too old: one wrong year must not end the history.
		page.BeforeHistory = false
		id := reportID(o.ID)
		if id == "" {
			page.Unreadable++
			continue
		}
		if slices.Contains(page.IDs, id) {
			continue
		}
		page.IDs = append(page.IDs, id)
		if !dated {
			continue
		}
		if page.Oldest == "" || day < page.Oldest {
			page.Oldest = day
		}
		if r, ok := toFieldReport(id, day, o); ok {
			page.Reports = append(page.Reports, r)
		}
	}
	return page, nil
}

// toFieldReport maps one field report. False when CAIC has not approved it or it has no coordinates. Its
// avalanches come from the other feed, which gives their sizes and slopes.
func toFieldReport(id, day string, o caic.FieldReport) (avalanchelog.Report, bool) {
	lat, latOK := coordinate(o.Latitude, 90)
	lon, lonOK := coordinate(o.Longitude, 180)
	if !latOK || !lonOK || !strings.EqualFold(code(o.Status), "approved") {
		return avalanchelog.Report{}, false
	}
	avalanches, _ := strconv.Atoi(string(o.AvalancheObservationsCount))
	r := avalanchelog.Report{
		Source: avalanchelog.CAIC, SourceID: id, ReportID: id, URL: link(o.RelatedReportLinks.ExternalCanonicalReport),
		ObservedOn: day, Latitude: lat, Longitude: lon, ApproximateLocation: o.IsAnonymousLocation == "true",
		Title: fromHTML(string(o.Area), maxAreaBytes), Region: fromHTML(string(o.BackcountryZone.Title), maxAreaBytes),
		Activities: []string{}, Instability: []string{}, Avalanches: []avalanchelog.Avalanche{},
		SawAvalanche: o.SawAvalanche == "true" || o.TriggeredAvalanche == "true" || o.CaughtInAvalanche == "true" || avalanches > 0,
		Incident:     o.CaughtInAvalanche == "true",
	}
	if r.Region == "" {
		r.Region, r.Title = r.Title, ""
	}
	snowpack := o.SnowpackObservations[:min(len(o.SnowpackObservations), maxSnowpack)]
	texts, layers := []string{fromHTML(string(o.Description), maxTextBytes)}, []string{}
	for _, seen := range snowpack {
		texts = append(texts, fromHTML(string(seen.Comments), maxTextBytes))
		layers = append(layers, fromHTML(string(seen.WeakLayers), maxWeakLayersBytes))
	}
	r.Text = avalanchelog.CutText(joinOnce(texts, "\n\n"), maxTextBytes)
	r.WeakLayers = avalanchelog.CutText(joinOnce(layers, "\n"), maxWeakLayersBytes)
	r.Signs = signs(snowpack)
	return r, true
}

// joinOnce joins the texts, without the empty ones and the ones given twice.
func joinOnce(texts []string, separator string) string {
	var out []string
	for _, t := range texts {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return strings.Join(out, separator)
}

// unsaid are the words for a sign that say nothing about it.
var unsaid = map[string]bool{"": true, "unknown": true, "unsure": true, "not observed": true, "n/a": true}

// signs turns CAIC's words for cracking and collapsing into Medi's signs, one for each word, and keeps the word.
// The answer is "none" only when both were looked for and neither was seen.
func signs(snowpack []caic.SnowpackObservation) []avalanchelog.Sign {
	var out []avalanchelog.Sign
	looked := map[string]bool{}
	add := func(sign string, given caic.Text) {
		strength := fromHTML(string(given), maxCodeBytes)
		switch word := strings.ToLower(strength); {
		case unsaid[word]:
		case word == "none" || word == "no":
			looked[sign] = true
		case !slices.Contains(out, avalanchelog.Sign{Code: sign, Strength: strength}):
			out = append(out, avalanchelog.Sign{Code: sign, Strength: strength})
		}
	}
	for _, seen := range snowpack {
		add(avalanchelog.SignCracking, seen.Cracking)
		add(avalanchelog.SignCollapsing, seen.Collapsing)
	}
	if len(out) == 0 && looked[avalanchelog.SignCracking] && looked[avalanchelog.SignCollapsing] {
		out = append(out, avalanchelog.Sign{Code: avalanchelog.SignNone})
	}
	return out
}

// tagStart is a "<" and the name after it, if any.
var tagStart = regexp.MustCompile(`<(!--|/?[A-Za-z][A-Za-z0-9:]*)?`)

// fromHTML is the plain text of an observer's words, which CAIC gives as HTML or as plain text. A "<" that
// starts no HTML tag is the observer's own, as in "below <TL", and stays.
func fromHTML(s string, limit int) string {
	s = tagStart.ReplaceAllStringFunc(s, func(at string) string {
		name := strings.TrimPrefix(at[1:], "/")
		// A name with a colon is a tag Word leaves behind.
		if name == "!--" || strings.Contains(name, ":") || (name != "" && atom.Lookup([]byte(strings.ToLower(name))) != 0) {
			return at
		}
		return "&lt;" + at[1:]
	})
	return avalanchelog.CutText(htmltext.ToPlain(s), limit)
}
