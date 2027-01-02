package avalanchelog

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// What MapQuery.Include asks for.
const (
	// IncludeReports adds the field reports. One that has an avalanche listed one by one is given with that
	// avalanche and not as a field report.
	IncludeReports = "reports"
	// OnlyReports gives every field report and no avalanche, for a map that draws none.
	OnlyReports = "onlyReports"
)

// maxReportText cuts a field report's text on the map, in bytes. The link has the rest.
const maxReportText = 500

// MapReports are the field reports of a map answer: one by one, or cells when they are more than MaxFeatures.
type MapReports struct {
	Grouped bool
	// Count is how many there are, grouped or not.
	Count int
	// Listed are newest first, and empty when Grouped.
	Listed []MapReport
	// Cells are as in MapAnswer, and empty when not Grouped.
	Cells []Cell
}

// MapReport is one field report on the map.
type MapReport struct {
	Source     string
	ReportID   string
	ObservedOn string
	Latitude   float64
	Longitude  float64
	Signs      []Sign
	Detail
}

// reportKey names a field report.
type reportKey struct{ source, id string }

// isFieldReport reports whether a record counts as a field report. CAIC publishes avalanches as records of
// their own; its field reports have their own ID as their ReportID. Every report of another source is one.
func isFieldReport(source, sourceID, reportID string) bool {
	return source != CAIC || reportID == sourceID
}

func (m match) isFieldReport() bool {
	return isFieldReport(m.source, m.entry.SourceID, m.entry.ReportID)
}

// report names the field report that tells of an avalanche: the avalanche's own record, or the one its source
// says it belongs to.
func (m match) report() reportKey {
	return reportKey{m.source, cmp.Or(m.entry.ReportID, m.entry.SourceID)}
}

// unstable reports whether cracking or collapsing was seen.
func unstable(signs []Sign) bool {
	return slices.ContainsFunc(signs, func(s Sign) bool { return s.Code == SignCracking || s.Code == SignCollapsing })
}

// signs are the signs of instability of a stored report. Those of a Source come from its codes, because it
// stores none.
func (s *Service) signs(source string, instability []string, stored []Sign) []Sign {
	for _, one := range s.sources {
		if one.Info().ID == source {
			return one.Signs(instability)
		}
	}
	return stored
}

// notOnAvalanches returns the field reports without those that have an avalanche among the found ones.
func notOnAvalanches(reports, avalanches []match) []match {
	shown := map[reportKey]bool{}
	for _, m := range avalanches {
		shown[m.report()] = true
	}
	return slices.DeleteFunc(reports, func(m match) bool { return shown[m.report()] })
}

// detailsOf reads the details of the avalanches and field reports an answer lists, and of the field reports
// those avalanches belong to. That is at most one read of the store for each, so 3 * MaxFeatures in all.
func (s *Service) detailsOf(ctx context.Context, found matched, access Access) (map[reportKey]Detail, error) {
	ids := map[string][]string{}
	for _, m := range slices.Concat(found.avalanches, found.reports) {
		ids[m.source] = append(ids[m.source], m.entry.SourceID)
	}
	for _, m := range found.avalanches {
		if _, ok := found.linked[m.report()]; ok {
			ids[m.source] = append(ids[m.source], m.entry.ReportID)
		}
	}
	out := map[reportKey]Detail{}
	for source, of := range ids {
		details, err := s.store.Details(ctx, source, of, access)
		if err != nil {
			return nil, fmt.Errorf("avalanche map reports: %w", err)
		}
		for id, detail := range details {
			out[reportKey{source, id}] = detail
		}
	}
	return out, nil
}

// mapReport is a field report as the map gives it, or nil for one that was hidden or is still being stored.
func (s *Service) mapReport(source string, e SeasonEntry, details map[reportKey]Detail) *MapReport {
	detail, ok := details[reportKey{source, e.SourceID}]
	if !ok {
		return nil
	}
	detail.Text = shorten(detail.Text, maxReportText)
	return &MapReport{Source: source, ReportID: e.SourceID, ObservedOn: e.ObservedOn, Latitude: e.Latitude, Longitude: e.Longitude,
		Signs: s.signs(source, e.Instability, e.Signs), Detail: detail}
}

// withReports gives each listed avalanche its field report.
func (s *Service) withReports(features []Feature, found matched, details map[reportKey]Detail) {
	byRecord := map[reportKey]match{}
	for _, m := range found.avalanches {
		byRecord[reportKey{m.source, m.entry.SourceID}] = m
	}
	for i, f := range features {
		m := byRecord[reportKey{f.Source, f.ReportID}]
		if entry, ok := found.linked[m.report()]; ok {
			features[i].Report = s.mapReport(m.source, entry, details)
		} else if m.anew && m.isFieldReport() {
			features[i].Report = s.mapReport(m.source, m.entry, details)
		}
	}
}

// mapReports are the field reports of an answer. An avalanche stored before it had a ReportID is known by the
// address it shares with its field report, unless that is only the source's page, and takes it from the list.
// That needs both to be listed: in a group, such a report is counted beside its avalanche.
func (s *Service) mapReports(box Box, found matched, features []Feature, credits []Credit, details map[reportKey]Detail) *MapReports {
	out := &MapReports{Grouped: len(found.reports) > MaxFeatures, Count: len(found.reports), Listed: []MapReport{}}
	if out.Grouped {
		out.Cells = group(box, found.reports, func(c *Cell, m match) {
			if unstable(s.signs(m.source, m.entry.Instability, m.entry.Signs)) {
				c.Unstable++
			}
		})
		return out
	}
	alone := map[reportKey][]int{}
	for i, f := range features {
		if f.Report == nil && !slices.ContainsFunc(credits, func(c Credit) bool { return c.ID == f.Source && c.URL == f.URL }) {
			alone[reportKey{f.Source, f.URL}] = append(alone[reportKey{f.Source, f.URL}], i)
		}
	}
	slices.SortFunc(found.reports, newestMatch)
	for _, m := range found.reports {
		r := s.mapReport(m.source, m.entry, details)
		if r == nil {
			continue
		}
		if of := alone[reportKey{r.Source, r.URL}]; len(of) > 0 {
			for _, i := range of {
				features[i].Report = r
			}
			continue
		}
		out.Listed = append(out.Listed, *r)
	}
	out.Count = len(out.Listed)
	return out
}

// shorten cuts a text with an ellipsis.
func shorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return CutText(text, limit) + "…"
}

// newestMatch orders by day, newest first, then by record.
func newestMatch(a, b match) int {
	return cmp.Or(strings.Compare(b.entry.ObservedOn, a.entry.ObservedOn),
		strings.Compare(a.source+" "+a.entry.SourceID, b.source+" "+b.entry.SourceID), a.number-b.number)
}
