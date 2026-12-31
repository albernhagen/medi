// Package avcanlog is the Avalanche Canada adapter for avalanchelog.Source (MEDI-690, ADR-0287): it reads
// the Mountain Information Network's public reports and turns Avalanche Canada's codes into Medi's. This is
// the only place that knows both.
package avcanlog

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/providers/avcan"
)

const (
	// PageURL is the Mountain Information Network's public page. A single report's address isn't known.
	PageURL = "https://avalanche.ca/min"

	maxCodeBytes  = 100
	maxCodes      = 20
	maxAvalanches = 20
)

// Client reads the public reports. avcan.Client satisfies it, and so does Samples.
type Client interface {
	GetSubmissions(fromDate, toDate string) (avcan.SubmissionList, error)
}

// Source is Avalanche Canada's public reports.
type Source struct {
	client Client
	now    func() time.Time
}

var _ avalanchelog.Source = (*Source)(nil)

// New returns the source over a client.
func New(client Client, now func() time.Time) *Source { return &Source{client: client, now: now} }

// Info names the source.
func (s *Source) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: avalanchelog.AvalancheCanada, Name: "Avalanche Canada Mountain Information Network", URL: PageURL}
}

// Collect reads the reports from one day to another.
func (s *Source) Collect(ctx context.Context, from, to string) (avalanchelog.Batch, error) {
	if err := ctx.Err(); err != nil {
		return avalanchelog.Batch{}, err
	}
	list, err := s.client.GetSubmissions(from, to)
	if err != nil {
		return avalanchelog.Batch{}, err
	}
	today := s.now().UTC().Format(time.DateOnly)
	batch := avalanchelog.Batch{Unreadable: list.Skipped}
	seen := map[string]bool{}
	for _, sub := range list.Items {
		id := strings.TrimSpace(sub.SubmissionID)
		// The ID becomes part of a document ID and an address.
		if !avalanchelog.ValidSourceID(id) {
			batch.Unreadable++
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		batch.IDs = append(batch.IDs, id)
		if r, ok := toReport(id, sub, today); ok {
			batch.Reports = append(batch.Reports, r)
		}
	}
	return batch, nil
}

// toReport maps one report of either shape. False when it has no usable position or day.
func toReport(id string, sub avcan.Submission, today string) (avalanchelog.Report, bool) {
	lat, latOK := avalanchelog.Coordinate(string(sub.Location.Latitude), 90)
	lon, lonOK := avalanchelog.Coordinate(string(sub.Location.Longitude), 180)
	posted, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(sub.SubmissionDatetime)))
	observed := observedOn(sub, posted, today)
	if !latOK || !lonOK || observed == "" {
		return avalanchelog.Report{}, false
	}
	r := avalanchelog.Report{
		Source: avalanchelog.AvalancheCanada, SourceID: id, URL: PageURL,
		ObservedOn: observed, PostedAt: posted.UTC(), Latitude: lat, Longitude: lon,
		Title: avalanchelog.CutText(sub.Title, avalanchelog.MaxTitleBytes), Region: avalanchelog.CutText(sub.Region, avalanchelog.MaxTitleBytes), Text: avalanchelog.CutText(sub.Comments, avalanchelog.MaxTextBytes),
		Activities: codes(sub.Activities), Instability: codes(sub.Instability),
		SawAvalanche: strings.EqualFold(strings.TrimSpace(sub.SawAvalanche), "yes"),
		Avalanches:   []avalanchelog.Avalanche{},
	}
	if sub.Caught.Given {
		caught := sub.Caught.N
		r.Caught = &caught
	}
	for _, a := range sub.Avalanches[:min(len(sub.Avalanches), maxAvalanches)] {
		r.Avalanches = append(r.Avalanches, toAvalanche([]string{string(a.Size)}, a.StartedBy, a.Aspect,
			[]string{a.Elevation}, []string{a.Problem}))
	}
	if quick := sub.Observations.Quick; quick != nil && r.Text == "" {
		r.Text = avalanchelog.CutText(string(quick.Comment), avalanchelog.MaxTextBytes)
	}
	if a := sub.Observations.Avalanche; a != nil {
		r.SawAvalanche = true
		r.Avalanches = append(r.Avalanches, toAvalanche(a.Size, a.Trigger, a.Aspect, a.Elevation, a.Character))
		if comment := avalanchelog.CutText(string(a.Comment), avalanchelog.MaxTextBytes); comment != "" && comment != r.Text {
			r.Text = avalanchelog.CutText(strings.TrimSpace(r.Text+"\n\n"+comment), avalanchelog.MaxTextBytes)
		}
	}
	return r, true
}

// observedOn is the observation's day, or the day it was posted when that is missing, odd or after today: a
// stranger types the day, and a wrong one must not stay on top as the newest. "" when neither is usable.
func observedOn(sub avcan.Submission, posted time.Time, today string) string {
	if d, err := time.Parse(time.DateOnly, strings.TrimSpace(sub.Date)); err == nil {
		if day := d.Format(time.DateOnly); day <= today {
			return day
		}
	}
	// The older shape gives a day as its midnight in the poster's time zone. That is 06:00 to 08:00 UTC in
	// Alberta and British Columbia, so 6 hours back is still the same day.
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(sub.Datetime))); err == nil {
		if day := t.UTC().Add(-6 * time.Hour).Format(time.DateOnly); day <= today {
			return day
		}
	}
	if posted.IsZero() {
		return ""
	}
	if day := posted.UTC().Format(time.DateOnly); day <= today {
		return day
	}
	return ""
}

// codes trims each code and drops the blank ones. Never nil, so an answer has a list.
func codes(in []string) []string {
	out := []string{}
	for _, c := range in {
		if c = avalanchelog.CutText(c, maxCodeBytes); c != "" && len(out) < maxCodes {
			out = append(out, c)
		}
	}
	return out
}

// given joins an avalanche's codes of one kind. The longest real one, all eight aspects, is 26 bytes, so the
// cut keeps a whole report far under firestorerest.MaxBodyBytes.
func given(codes []string) string {
	return avalanchelog.CutText(strings.Join(codes, ", "), avalanchelog.MaxGivenBytes)
}

// triggers are Avalanche Canada's codes in both shapes, and the likely spellings of the same things.
var triggers = map[string]string{
	"natural": avalanchelog.TriggerNatural,
	"skier":   avalanchelog.TriggerPerson, "skiers": avalanchelog.TriggerPerson, "snowboarder": avalanchelog.TriggerPerson,
	"snowmobile": avalanchelog.TriggerPerson, "snowmobiler": avalanchelog.TriggerPerson, "snowbike": avalanchelog.TriggerPerson,
	"snowbiker": avalanchelog.TriggerPerson, "snowshoer": avalanchelog.TriggerPerson, "climber": avalanchelog.TriggerPerson,
	"hiker": avalanchelog.TriggerPerson, "person": avalanchelog.TriggerPerson, "human": avalanchelog.TriggerPerson,
	"explosive": avalanchelog.TriggerExplosive, "explosives": avalanchelog.TriggerExplosive,
	"other": avalanchelog.TriggerOther, "vehicle": avalanchelog.TriggerOther, "othervehicle": avalanchelog.TriggerOther,
	"helicopter": avalanchelog.TriggerOther,
}

// triggerOrder picks one trigger when a report names several: a person before anything else.
var triggerOrder = []string{avalanchelog.TriggerPerson, avalanchelog.TriggerExplosive, avalanchelog.TriggerNatural, avalanchelog.TriggerOther}

// elevations are the band codes of the current shape and the short ones of the older shape.
var elevations = map[string]string{
	"belowtreeline": avalanchelog.BelowTreeline, "btl": avalanchelog.BelowTreeline,
	"treeline": avalanchelog.NearTreeline, "tln": avalanchelog.NearTreeline,
	"alpine": avalanchelog.AboveTreeline, "alp": avalanchelog.AboveTreeline,
}

type problem struct{ problem, kind string }

var problems = map[string]problem{
	"stormslab":          {avalanchelog.ProblemStormSlab, avalanchelog.TypeSlab},
	"windslab":           {avalanchelog.ProblemWindSlab, avalanchelog.TypeSlab},
	"persistentslab":     {avalanchelog.ProblemPersistentSlab, avalanchelog.TypeSlab},
	"deeppersistentslab": {avalanchelog.ProblemDeepPersistentSlab, avalanchelog.TypeSlab},
	"wetslab":            {avalanchelog.ProblemWetSlab, avalanchelog.TypeSlab},
	"loosedry":           {avalanchelog.ProblemLooseDry, avalanchelog.TypeLoose},
	"dryloose":           {avalanchelog.ProblemLooseDry, avalanchelog.TypeLoose},
	"loosewet":           {avalanchelog.ProblemLooseWet, avalanchelog.TypeLoose},
	"wetloose":           {avalanchelog.ProblemLooseWet, avalanchelog.TypeLoose},
	"cornice":            {avalanchelog.ProblemCornice, avalanchelog.TypeCornice},
	"cornices":           {avalanchelog.ProblemCornice, avalanchelog.TypeCornice},
	"corniceonly":        {avalanchelog.ProblemCornice, avalanchelog.TypeCornice},
	"cornicewithslab":    {avalanchelog.ProblemCornice, avalanchelog.TypeCornice},
	"glide":              {avalanchelog.ProblemGlide, avalanchelog.TypeGlide},
	"glideslab":          {avalanchelog.ProblemGlide, avalanchelog.TypeGlide},
}

// toAvalanche maps one avalanche's codes. A code that isn't in the tables is unknown; Given keeps it.
func toAvalanche(size, trigger, aspect, elevation, character []string) avalanchelog.Avalanche {
	size, trigger, aspect, elevation, character = codes(size), codes(trigger), codes(aspect), codes(elevation), codes(character)
	a := avalanchelog.Avalanche{
		Trigger: avalanchelog.TriggerUnknown, Aspects: []string{}, Elevations: []string{},
		Given: avalanchelog.Given{
			Size: given(size), Trigger: given(trigger), Aspect: given(aspect), Elevation: given(elevation), Problem: given(character),
		},
	}
	if len(size) > 0 {
		if n, err := strconv.ParseFloat(size[0], 64); err == nil && n > 0 && n <= 5 {
			a.DestructiveSize = &n
		}
	}
	for _, want := range triggerOrder {
		if slices.ContainsFunc(trigger, func(c string) bool { return triggers[avalanchelog.PlainCode(c)] == want }) {
			a.Trigger = want
			break
		}
	}
	for _, name := range avalanchelog.Aspects {
		if slices.ContainsFunc(aspect, func(c string) bool { return strings.EqualFold(c, name) }) {
			a.Aspects = append(a.Aspects, name)
		}
	}
	for _, band := range []string{avalanchelog.BelowTreeline, avalanchelog.NearTreeline, avalanchelog.AboveTreeline} {
		if slices.ContainsFunc(elevation, func(c string) bool { return elevations[avalanchelog.PlainCode(c)] == band }) {
			a.Elevations = append(a.Elevations, band)
		}
	}
	for _, c := range character {
		if p, ok := problems[avalanchelog.PlainCode(c)]; ok {
			a.Problem, a.Type = p.problem, p.kind
			break
		}
	}
	return a
}
