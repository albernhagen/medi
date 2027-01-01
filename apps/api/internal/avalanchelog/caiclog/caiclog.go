// Package caiclog is the Colorado Avalanche Information Center's adapter for avalanchelog.PagedSource
// (MEDI-691, ADR-0327): it reads the avalanches reported to CAIC, and the field reports with and without one
// (MEDI-763, ADR-0339), from its unpublished feed and turns CAIC's codes into Medi's. This is the only place
// that knows both.
//
// It knows nothing about who may read the reports. avalanchelog.Access decides that when they are served.
package caiclog

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the America/Denver zone, also where the system has no zone files

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/providers/caic"
)

const (
	// PageURL is CAIC's site, for the credit and for a report without a usable address.
	PageURL = caic.BaseURL + "/"

	// firstWaterYear is the oldest winter Medi wants, October 2010 to September 2011.
	firstWaterYear = 2011
	// maxAhead is how far in the future an observation may be dated.
	maxAhead = 24 * time.Hour

	maxTextBytes = 20_000
	maxAreaBytes = 1_000
	maxURLBytes  = 2_000
	maxCodeBytes = 100
)

// A box a little over avalanchelog.RadiusKm around Colorado, which is 37 to 41 north and 102.04 to 109.05
// west. 50 km is 0.45 degrees of latitude, and 0.6 of longitude along the northern edge.
const (
	south, north = 36.5, 41.5
	west, east   = -109.7, -101.4
)

// Client reads CAIC's feed. caic.Client satisfies it. Each method gives a refusal as its status: the two that
// read a page as a *caic.StatusError.
type Client interface {
	GetRobots() (*caic.RobotsResponse, error)
	GetAvalancheObservations(ctx context.Context, page int) (caic.ObservationPage, error)
	GetFieldReports(ctx context.Context, page int) (caic.ReportPage, error)
}

// Source is the avalanches and field reports CAIC has.
type Source struct {
	client    Client
	userAgent string
	now       func() time.Time
}

var _ avalanchelog.PagedSource = (*Source)(nil)

// New returns the source over a client. userAgent picks the robots.txt rules that apply.
func New(client Client, userAgent string, now func() time.Time) *Source {
	return &Source{client: client, userAgent: userAgent, now: now}
}

// Info names the source.
func (s *Source) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: avalanchelog.CAIC, Name: "Colorado Avalanche Information Center", URL: PageURL}
}

// Covers reports whether some of a box is in or near Colorado.
func (s *Source) Covers(box avalanchelog.Box) bool { return Covers(box) }

// Covers reports whether some of a box is in or near Colorado, where an answer may leave out CAIC's reports.
func Covers(box avalanchelog.Box) bool {
	return box.MaxLatitude >= south && box.MinLatitude <= north && box.MaxLongitude >= west && box.MinLongitude <= east
}

// Feeds are the avalanches, of every winter Medi wants, and the field reports, of the current one.
func (s *Source) Feeds() []avalanchelog.Feed {
	return []avalanchelog.Feed{
		{ID: avalanchelog.CAIC, RecentPages: 5, OlderPages: 5, Page: s.Page},
		{ID: ReportsFeed, RecentPages: 3, OlderPages: 3, Page: s.ReportPage},
	}
}

// Allowed reads robots.txt, which must allow both feeds. A 401, 403 or 429 is a refusal. Any other 4xx means there are no rules, and a
// 5xx or no answer is a failure (RFC 9309).
func (s *Source) Allowed(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	robots, err := s.client.GetRobots()
	switch {
	case err != nil:
		return err
	case refused(robots.StatusCode):
		return fmt.Errorf("%w: robots.txt answered HTTP %d", avalanchelog.ErrBlocked, robots.StatusCode)
	case robots.StatusCode == http.StatusOK && !s.robotsAllow(robots.Body):
		return fmt.Errorf("%w: robots.txt disallows it", avalanchelog.ErrBlocked)
	case robots.StatusCode == http.StatusOK, robots.StatusCode >= 400 && robots.StatusCode < 500:
		return nil
	default:
		return fmt.Errorf("robots.txt answered HTTP %d", robots.StatusCode)
	}
}

func (s *Source) robotsAllow(robots string) bool {
	return avalanche.RobotsAllows(robots, s.userAgent, caic.ObservationsPath(1)) && avalanche.RobotsAllows(robots, s.userAgent, caic.ReportsPath(1))
}

func refused(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

// refusal marks an error of the client as ErrBlocked when CAIC refused the request.
func refusal(err error) error {
	var status *caic.StatusError
	if errors.As(err, &status) && refused(status.StatusCode) {
		return fmt.Errorf("%w: %w", avalanchelog.ErrBlocked, err)
	}
	return err
}

// observedDay is the day of an observation in Colorado: an evening there is the next day in UTC. False when it
// has no usable time or is dated too far ahead.
func (s *Source) observedDay(at caic.Text) (string, bool) {
	observed, err := time.Parse(time.RFC3339, strings.TrimSpace(string(at)))
	if err != nil || observed.After(s.now().Add(maxAhead)) {
		return "", false
	}
	return observed.In(denver).Format(time.DateOnly), true
}

// Page reads one page of avalanches.
func (s *Source) Page(ctx context.Context, number int) (avalanchelog.Page, error) {
	list, err := s.client.GetAvalancheObservations(ctx, number)
	if err != nil {
		return avalanchelog.Page{}, refusal(err)
	}
	page := avalanchelog.Page{Batch: avalanchelog.Batch{Unreadable: list.Skipped}, BeforeHistory: len(list.Items) > 0}
	for _, o := range list.Items {
		// Only when every report is too old: one wrong year must not end the history.
		if year, err := strconv.Atoi(string(o.WaterYear)); err != nil || year >= firstWaterYear {
			page.BeforeHistory = false
		}
		id := strings.TrimSpace(string(o.ID))
		// The ID becomes part of a document ID.
		if !validID.MatchString(id) {
			page.Unreadable++
			continue
		}
		if slices.Contains(page.IDs, id) {
			continue
		}
		page.IDs = append(page.IDs, id)
		day, ok := s.observedDay(o.ObservedAt)
		if !ok {
			continue
		}
		if page.Oldest == "" || day < page.Oldest {
			page.Oldest = day
		}
		if r, ok := toReport(id, day, o); ok {
			page.Reports = append(page.Reports, r)
		}
	}
	return page, nil
}

var denver = func() *time.Location {
	zone, err := time.LoadLocation("America/Denver")
	if err != nil {
		panic(err) // time/tzdata is embedded, so this can't happen
	}
	return zone
}()

// toReport maps one avalanche. False when CAIC has not approved it or it has no coordinates.
func toReport(id, day string, o caic.AvalancheObservation) (avalanchelog.Report, bool) {
	lat, latOK := coordinate(o.Latitude, 90)
	lon, lonOK := coordinate(o.Longitude, 180)
	if !latOK || !lonOK || !strings.EqualFold(code(o.ObservationReport.Status), "approved") {
		return avalanchelog.Report{}, false
	}
	return avalanchelog.Report{
		Source: avalanchelog.CAIC, SourceID: id, URL: link(o.ObservationReport.ExternalCanonicalReport),
		ObservedOn: day, Latitude: lat, Longitude: lon,
		Region: plainText(o.Area, maxAreaBytes), Text: plainText(o.Comments, maxTextBytes),
		Activities: []string{}, Instability: []string{},
		SawAvalanche: true, Incident: o.IsIncident == "true",
		Avalanches:  []avalanchelog.Avalanche{toAvalanche(o)},
		FieldReport: fieldReportID(o.ObservationReport.ID),
	}, true
}

// plainText decodes the HTML entities and cuts the text. The result can hold "<" and is never HTML.
func plainText(t caic.Text, limit int) string {
	return avalanchelog.CutText(html.UnescapeString(string(t)), limit)
}

func code(t caic.Text) string { return plainText(t, maxCodeBytes) }

func coordinate(t caic.Text, limit float64) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(string(t)), 64)
	return f, err == nil && !math.IsNaN(f) && math.Abs(f) <= limit
}

// link is the original report's address when it is an https one, or CAIC's site.
func link(t caic.Text) string {
	raw := strings.TrimSpace(string(t))
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxURLBytes || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return PageURL
	}
	return u.String()
}

// triggers are the SWAG trigger codes.
var triggers = map[string]string{
	// Natural with no more said, cornice fall, earthquake, ice fall, loose avalanche, slab, rock fall, other.
	"N": avalanchelog.TriggerNatural, "NC": avalanchelog.TriggerNatural, "NE": avalanchelog.TriggerNatural,
	"NI": avalanchelog.TriggerNatural, "NL": avalanchelog.TriggerNatural, "NS": avalanchelog.TriggerNatural,
	"NR": avalanchelog.TriggerNatural, "NO": avalanchelog.TriggerNatural,
	// Skier, snowboarder, snowshoer, on foot, snowmobile.
	"AS": avalanchelog.TriggerPerson, "AR": avalanchelog.TriggerPerson, "AI": avalanchelog.TriggerPerson,
	"AF": avalanchelog.TriggerPerson, "AM": avalanchelog.TriggerPerson,
	// Artillery, thrown by hand, avalauncher, above the snow, from a helicopter, placed before, gas exploder.
	"AA": avalanchelog.TriggerExplosive, "AE": avalanchelog.TriggerExplosive, "AL": avalanchelog.TriggerExplosive,
	"AB": avalanchelog.TriggerExplosive, "AH": avalanchelog.TriggerExplosive, "AP": avalanchelog.TriggerExplosive,
	"AX": avalanchelog.TriggerExplosive,
	// Artificial with no more said, a cornice people or explosives broke, snowcat, vehicle, wildlife, other.
	"A": avalanchelog.TriggerOther, "AC": avalanchelog.TriggerOther, "AK": avalanchelog.TriggerOther,
	"AV": avalanchelog.TriggerOther, "AW": avalanchelog.TriggerOther, "AO": avalanchelog.TriggerOther,
}

// triggerCode is a SWAG code, with or without a small letter that says how: controlled, unintentional,
// remote or sympathetic ("ASu", "AS-r").
var triggerCode = regexp.MustCompile(`^([A-Z]{1,2})[- ]?[cury]?$`)

func toTrigger(given string) string {
	if m := triggerCode.FindStringSubmatch(given); m != nil && triggers[m[1]] != "" {
		return triggers[m[1]]
	}
	return avalanchelog.TriggerUnknown
}

// types are the SWAG type codes Medi has a word for.
var types = map[string]string{
	"SS": avalanchelog.TypeSlab, "HS": avalanchelog.TypeSlab, "WS": avalanchelog.TypeSlab,
	"L": avalanchelog.TypeLoose, "WL": avalanchelog.TypeLoose,
	"C": avalanchelog.TypeCornice, "G": avalanchelog.TypeGlide,
}

// problems are by their letters only. "storm" was seen in the feed; the others are the likely spellings.
var problems = map[string]string{
	"storm": avalanchelog.ProblemStormSlab, "stormslab": avalanchelog.ProblemStormSlab,
	"wind": avalanchelog.ProblemWindSlab, "windslab": avalanchelog.ProblemWindSlab,
	"persistent": avalanchelog.ProblemPersistentSlab, "persistentslab": avalanchelog.ProblemPersistentSlab,
	"deeppersistent": avalanchelog.ProblemDeepPersistentSlab, "deeppersistentslab": avalanchelog.ProblemDeepPersistentSlab,
	"wetslab":  avalanchelog.ProblemWetSlab,
	"loosedry": avalanchelog.ProblemLooseDry, "dryloose": avalanchelog.ProblemLooseDry,
	"loosewet": avalanchelog.ProblemLooseWet, "wetloose": avalanchelog.ProblemLooseWet,
	"cornice": avalanchelog.ProblemCornice, "cornicefall": avalanchelog.ProblemCornice,
	"glide": avalanchelog.ProblemGlide, "glideavalanche": avalanchelog.ProblemGlide,
}

var bands = map[string]string{
	"<TL": avalanchelog.BelowTreeline, "TL": avalanchelog.NearTreeline, ">TL": avalanchelog.AboveTreeline,
}

// toAvalanche maps the codes. One that isn't known is left empty or unknown; Given keeps it.
func toAvalanche(o caic.AvalancheObservation) avalanchelog.Avalanche {
	size, relative := code(o.DestructiveSize), code(o.RelativeSize)
	a := avalanchelog.Avalanche{
		DestructiveSize: number(size, "D"), RelativeSize: number(relative, "R"),
		Type: types[code(o.TypeCode)], Aspects: []string{}, Elevations: []string{},
		Given: avalanchelog.Given{Size: avalanchelog.CutText(size+" "+relative, maxCodeBytes), Aspect: code(o.Aspect),
			Elevation: code(o.Elevation), Trigger: code(o.PrimaryTrigger), Problem: code(o.ProblemType)},
	}
	a.Trigger = toTrigger(a.Given.Trigger)
	a.Problem = problems[strings.Map(func(r rune) rune {
		if r < 'a' || r > 'z' {
			return -1
		}
		return r
	}, strings.ToLower(a.Given.Problem))]
	if slices.Contains(avalanchelog.Aspects, a.Given.Aspect) {
		a.Aspects = append(a.Aspects, a.Given.Aspect)
	}
	if band, ok := bands[a.Given.Elevation]; ok {
		a.Elevations = append(a.Elevations, band)
	}
	return a
}

// number reads the size in a code such as "D2" or "R1.5"; nil when it isn't 1 to 5.
func number(code, prefix string) *float64 {
	digits, ok := strings.CutPrefix(code, prefix)
	n, err := strconv.ParseFloat(digits, 64)
	if !ok || err != nil || n < 1 || n > 5 {
		return nil
	}
	return &n
}
