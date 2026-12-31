// Package avcanlog collects Avalanche Canada's public reports (the Mountain Information Network) for
// avalanchelog, and is the one place that maps their codes to Medi's (MEDI-690, ADR-0271).
package avcanlog

import (
	"context"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"medi/internal/avalanchelog"
	"medi/internal/providers/avcan"
)

// Source is Avalanche Canada's Mountain Information Network. The page is also the link for each report:
// the public address of a single one isn't known.
var Source = avalanchelog.Source{
	ID:   "avcan",
	Name: "Avalanche Canada Mountain Information Network",
	URL:  "https://avalanche.ca/min",
}

const (
	// The longest texts and lists kept. A longer one is cut: a report is a stranger's and has no limit of
	// its own. The web portal refuses a title over 1,000 or a comment over 20,000 characters.
	maxTitleRunes = 1000
	maxTextRunes  = 20_000
	maxCodeRunes  = 100
	maxCodes      = 20
	maxAvalanches = 50
	// maxPeople is the most people one report may say were caught.
	maxPeople = 1000
)

// Provider fetches the public reports from one day to another; an empty toDate means up to now.
type Provider interface {
	GetSubmissions(fromDate, toDate string) (avcan.Submissions, error)
}

// Collector is the avalanchelog.Collector for Avalanche Canada.
type Collector struct {
	provider Provider
	now      func() time.Time
}

var _ avalanchelog.Collector = (*Collector)(nil)

// New returns a Collector on the live site or, when sample is true, on the samples, which make no
// outside request.
func New(logger *slog.Logger, userAgent string, sample bool, now func() time.Time) *Collector {
	if sample {
		logger.Warn("avalanche reports are samples, not Avalanche Canada's: local use only")
		return NewWithProvider(samples{now: now}, now)
	}
	return NewWithProvider(avcan.NewClient(logger, userAgent), now)
}

// NewWithProvider returns a Collector on any provider. Tests pass fakes.
func NewWithProvider(provider Provider, now func() time.Time) *Collector {
	return &Collector{provider: provider, now: now}
}

// Source names the source.
func (c *Collector) Source() avalanchelog.Source { return Source }

// Collect fetches the days and maps each report. One with no usable id, position or date counts as
// unreadable.
func (c *Collector) Collect(_ context.Context, from, to string) (avalanchelog.Collection, error) {
	got, err := c.provider.GetSubmissions(from, to)
	if err != nil {
		return avalanchelog.Collection{}, err
	}
	out := avalanchelog.Collection{Unreadable: got.Skipped}
	today := c.now().UTC().Format(time.DateOnly)
	for _, sub := range got.Items {
		if r, ok := toReport(sub, today); ok {
			out.Reports = append(out.Reports, r)
		} else {
			out.Unreadable++
		}
	}
	return out, nil
}

// usableID is an id that can be part of a stored record's key.
var usableID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,199}$`)

func toReport(sub avcan.Submission, today string) (avalanchelog.Report, bool) {
	id := strings.TrimSpace(sub.SubmissionID)
	lat, latOK := degrees(sub.Location.Latitude, 90)
	lon, lonOK := degrees(sub.Location.Longitude, 180)
	submitted := parseTime(string(sub.SubmissionDatetime))
	date := reportDate(sub, submitted, today)
	if !usableID.MatchString(id) || !latOK || !lonOK || date == "" {
		return avalanchelog.Report{}, false
	}
	r := avalanchelog.Report{
		Source:       Source.ID,
		SourceID:     id,
		URL:          Source.URL,
		Date:         date,
		SubmittedAt:  submitted,
		Latitude:     lat,
		Longitude:    lon,
		Title:        cut(sub.Title, maxTitleRunes),
		Region:       cut(sub.Region, maxTitleRunes),
		Text:         cut(strings.ReplaceAll(sub.Comments, "\r\n", "\n"), maxTextRunes),
		Activities:   codes(sub.Activities),
		Instability:  codes(sub.Instability),
		SawAvalanche: strings.EqualFold(strings.TrimSpace(sub.SawAvalanche), "yes"),
		Avalanches:   []avalanchelog.Avalanche{},
	}
	if n, err := strconv.Atoi(strings.TrimSpace(string(sub.Caught))); err == nil && n >= 0 && n <= maxPeople {
		r.Caught = &n
	}
	for _, a := range sub.Avalanches[:min(len(sub.Avalanches), maxAvalanches)] {
		r.Avalanches = append(r.Avalanches, toAvalanche(a))
	}
	return r, true
}

func toAvalanche(a avcan.SubmissionAvalanche) avalanchelog.Avalanche {
	problem := problems[key(a.Problem)]
	return avalanchelog.Avalanche{
		Size:    size(string(a.Size)),
		Trigger: trigger(a.StartedBy),
		Type:    problem.kind,
		Aspects: aspects(a.Aspect),
		Band:    band(a.Elevation),
		Problem: problem.code,
		Given: avalanchelog.Given{
			Size:    cut(string(a.Size), maxCodeRunes),
			Aspect:  strings.Join(codes(a.Aspect), ", "),
			Band:    cut(a.Elevation, maxCodeRunes),
			Trigger: strings.Join(codes(a.StartedBy), ", "),
			Problem: cut(a.Problem, maxCodeRunes),
		},
	}
}

// problems maps an avalanche problem to Medi's code and the avalanche type it means.
var problems = map[string]struct{ code, kind string }{
	"stormslab":          {"storm_slab", "slab"},
	"windslab":           {"wind_slab", "slab"},
	"persistentslab":     {"persistent_slab", "slab"},
	"deeppersistentslab": {"deep_persistent_slab", "slab"},
	"wetslab":            {"wet_slab", "slab"},
	"loosedry":           {"loose_dry", "loose"},
	"dryloose":           {"loose_dry", "loose"},
	"loosewet":           {"loose_wet", "loose"},
	"wetloose":           {"loose_wet", "loose"},
	"cornice":            {"cornice", "cornice"},
	"cornicefall":        {"cornice", "cornice"},
	"glide":              {"glide", "glide"},
	"glideslab":          {"glide", "glide"},
}

var triggers = map[string]avalanchelog.Trigger{
	"natural":     avalanchelog.TriggerNatural,
	"skier":       avalanchelog.TriggerPerson,
	"snowboarder": avalanchelog.TriggerPerson,
	"snowmobile":  avalanchelog.TriggerPerson,
	"snowmobiler": avalanchelog.TriggerPerson,
	"sledder":     avalanchelog.TriggerPerson,
	"snowbike":    avalanchelog.TriggerPerson,
	"snowbiker":   avalanchelog.TriggerPerson,
	"snowshoer":   avalanchelog.TriggerPerson,
	"climber":     avalanchelog.TriggerPerson,
	"iceclimber":  avalanchelog.TriggerPerson,
	"hiker":       avalanchelog.TriggerPerson,
	"person":      avalanchelog.TriggerPerson,
	"human":       avalanchelog.TriggerPerson,
	"explosive":   avalanchelog.TriggerExplosive,
	"explosives":  avalanchelog.TriggerExplosive,
	"other":       avalanchelog.TriggerOther,
	"cornice":     avalanchelog.TriggerOther,
	"cornicefall": avalanchelog.TriggerOther,
	"helicopter":  avalanchelog.TriggerOther,
	"vehicle":     avalanchelog.TriggerOther,
}

// trigger is the first of person, explosive, natural and other that the codes name, else unknown.
func trigger(in []string) avalanchelog.Trigger {
	var found []avalanchelog.Trigger
	for _, c := range in {
		found = append(found, triggers[key(c)])
	}
	for _, t := range []avalanchelog.Trigger{
		avalanchelog.TriggerPerson, avalanchelog.TriggerExplosive, avalanchelog.TriggerNatural, avalanchelog.TriggerOther,
	} {
		if slices.Contains(found, t) {
			return t
		}
	}
	return avalanchelog.TriggerUnknown
}

var bands = map[string]avalanchelog.Band{
	"belowtreeline": avalanchelog.BandBelow,
	"treeline":      avalanchelog.BandNear,
	"neartreeline":  avalanchelog.BandNear,
	"alpine":        avalanchelog.BandAbove,
	"abovetreeline": avalanchelog.BandAbove,
}

// band is empty for an unknown code and for a text that names more than one band.
func band(code string) avalanchelog.Band { return bands[key(code)] }

var compass = map[string]string{
	"n": "N", "ne": "NE", "e": "E", "se": "SE", "s": "S", "sw": "SW", "w": "W", "nw": "NW",
	"north": "N", "northeast": "NE", "east": "E", "southeast": "SE",
	"south": "S", "southwest": "SW", "west": "W", "northwest": "NW",
}

func aspects(in []string) []string {
	out := []string{}
	for _, c := range in {
		if a := compass[key(c)]; a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// size is a destructive size from 1 to 5, or 0 when the text isn't one.
func size(text string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || !(n >= 1 && n <= 5) {
		return 0
	}
	return n
}

// key is a code with only its letters, lower case: "Below treeline" and "belowTreeline" are the same.
func key(code string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, code)
}

// codes trims each code and drops the blank ones. Never nil.
func codes(in []string) []string {
	out := []string{}
	for _, c := range in {
		if c = cut(c, maxCodeRunes); c != "" && len(out) < maxCodes {
			out = append(out, c)
		}
	}
	return out
}

// cut trims text and keeps at most limit characters, as valid UTF-8.
func cut(text string, limit int) string {
	runes := []rune(strings.TrimSpace(strings.ToValidUTF8(text, "�")))
	return strings.TrimSpace(string(runes[:min(len(runes), limit)]))
}

func degrees(text avcan.Text, limit float64) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(string(text)), 64)
	return n, err == nil && math.Abs(n) <= limit // false for NaN
}

func parseTime(text string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(text))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// reportDate is the observation's day: the day given, else the day of the older shape's datetime, else
// the day it was posted. One that is odd or after today (UTC, which no Canadian day is ahead of) isn't
// used: a stranger types it, and a wrong one must not stay on top as the newest. "" when none is usable.
func reportDate(sub avcan.Submission, submitted time.Time, today string) string {
	var days []string
	if d, err := time.Parse(time.DateOnly, strings.TrimSpace(sub.Date)); err == nil {
		days = append(days, d.Format(time.DateOnly))
	}
	if t := parseTime(string(sub.Datetime)); !t.IsZero() {
		// The older shape writes a day as midnight in the mountains: 07:00 UTC is midnight in Calgary.
		if mountain, err := time.LoadLocation("America/Edmonton"); err == nil {
			t = t.In(mountain)
		}
		days = append(days, t.Format(time.DateOnly))
	}
	if !submitted.IsZero() {
		days = append(days, submitted.Format(time.DateOnly))
	}
	for _, day := range days {
		if day <= today {
			return day
		}
	}
	return ""
}
