// Package caiclog is the adapter from CAIC's avalanche observations to avalanchelog.PagedSource (MEDI-691,
// ADR-0318). It turns the codes of the Colorado Avalanche Information Center into Medi's. It knows nothing of
// who may see the reports: the API decides that when it serves them.
package caiclog

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/providers/caic"
)

const (
	// PageURL is CAIC's site, for the credit and for a report without a usable link of its own.
	PageURL = "https://avalanche.state.co.us/"
	// linkHost is the only host, with its subdomains, a report may link to.
	linkHost = "avalanche.state.co.us"
	// maxAhead is how far in the future an observation may be dated. CAIC has records years ahead.
	maxAhead = 24 * time.Hour
)

// Client reads CAIC's observations. caic.Client satisfies it.
type Client interface {
	GetRobots() (*caic.RobotsResponse, error)
	GetObservations(ctx context.Context, page int) (caic.ObservationPage, error)
}

// Source is CAIC's avalanche observations.
type Source struct {
	client    Client
	userAgent string
	now       func() time.Time
	denver    *time.Location
	logger    *slog.Logger
}

var _ avalanchelog.PagedSource = (*Source)(nil)

// New returns the source over a client. userAgent picks the robots.txt group that applies.
func New(client Client, userAgent string, now func() time.Time, logger *slog.Logger) (*Source, error) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		return nil, err
	}
	return &Source{client: client, userAgent: userAgent, now: now, denver: denver, logger: logger.With("component", "caic-avalanches")}, nil
}

// Info names the source.
func (s *Source) Info() avalanchelog.Info {
	return avalanchelog.Info{ID: avalanchelog.Colorado, Name: "Colorado Avalanche Information Center", URL: PageURL}
}

// Allowed reads robots.txt. A 401, 403 or 429, or a rule against the observations, is ErrBlocked. Any other
// 4xx means there are no rules; a 5xx or no answer is a failure.
func (s *Source) Allowed(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	resp, err := s.client.GetRobots()
	if err != nil {
		return err
	}
	switch code := resp.StatusCode; {
	case refused(code):
		return fmt.Errorf("%w: robots.txt answered HTTP %d", avalanchelog.ErrBlocked, code)
	case code == http.StatusOK:
		if !avalanche.RobotsAllow(resp.Body, s.userAgent, caic.ObservationsRequest(1)) {
			return fmt.Errorf("%w: robots.txt disallows the observations", avalanchelog.ErrBlocked)
		}
		return nil
	case code >= 400 && code < 500:
		return nil
	default:
		return fmt.Errorf("robots.txt answered HTTP %d", code)
	}
}

func refused(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

// Page reads one page. It leaves out each record that is not approved, has no position, is dated more than
// a day ahead, or is from before avalanchelog.PagesUntil.
func (s *Source) Page(ctx context.Context, number int) (avalanchelog.Page, error) {
	answer, err := s.client.GetObservations(ctx, number)
	if err != nil {
		var status *caic.StatusError
		if errors.As(err, &status) && refused(status.StatusCode) {
			return avalanchelog.Page{}, fmt.Errorf("%w: %w", avalanchelog.ErrBlocked, err)
		}
		return avalanchelog.Page{}, err
	}
	page := avalanchelog.Page{Unreadable: answer.Skipped}
	seen := map[string]bool{}
	dropped := 0
	for _, o := range answer.Items {
		id := strings.TrimSpace(string(o.ID))
		at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(o.ObservedAt)))
		// The ID becomes part of a document ID.
		if err != nil || !avalanchelog.ValidSourceID(id) {
			page.Unreadable++
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		page.IDs = append(page.IDs, id)
		observedOn := at.In(s.denver).Format(time.DateOnly)
		if page.Oldest == "" || observedOn < page.Oldest {
			page.Oldest = observedOn
		}
		page.Newest = max(page.Newest, observedOn)
		if r, ok := toReport(id, observedOn, o); ok && !at.After(s.now().Add(maxAhead)) && observedOn >= avalanchelog.PagesUntil {
			page.Reports = append(page.Reports, r)
		} else {
			dropped++
		}
	}
	if dropped > 0 {
		s.logger.Info("left out CAIC records that are not approved, have no position or have an impossible date", "page", number, "count", dropped)
	}
	return page, nil
}

// toReport maps one record. False when it has no position or its field report is not approved.
func toReport(id, observedOn string, o caic.Observation) (avalanchelog.Report, bool) {
	lat, latOK := avalanchelog.Coordinate(string(o.Latitude), 90)
	lon, lonOK := avalanchelog.Coordinate(string(o.Longitude), 180)
	if !latOK || !lonOK || lat == 0 && lon == 0 || o.Report == nil || !strings.EqualFold(string(o.Report.Status), "approved") {
		return avalanchelog.Report{}, false
	}
	return avalanchelog.Report{
		Source: avalanchelog.Colorado, SourceID: id, URL: link(string(o.Report.Link)), ObservedOn: observedOn,
		Latitude: lat, Longitude: lon,
		Region:     text(o.Area, avalanchelog.MaxTitleBytes),
		Text:       text(o.Comments, avalanchelog.MaxTextBytes),
		Activities: []string{}, Instability: []string{},
		SawAvalanche: true, Incident: o.IsIncident,
		Avalanches: []avalanchelog.Avalanche{toAvalanche(o)},
	}, true
}

// text is a value as plain text: CAIC writes characters such as < as HTML entities. The result can hold a
// literal tag, so it is shown as text, never as HTML.
func text(t caic.Text, limit int) string {
	return avalanchelog.CutText(html.UnescapeString(string(t)), limit)
}

// link is the report's own page, or CAIC's site when the address is not a web page of CAIC's.
func link(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil {
		return PageURL
	}
	if host := strings.ToLower(u.Hostname()); host != linkHost && !strings.HasSuffix(host, "."+linkHost) {
		return PageURL
	}
	return u.String()
}

// triggers are the codes of SWAG, the American guidelines for avalanche observations. Codes for natural
// causes that are not here also start with N.
var triggers = map[string]string{
	"AS": avalanchelog.TriggerPerson, // skier
	"AR": avalanchelog.TriggerPerson, // snowboarder
	"AI": avalanchelog.TriggerPerson, // snowshoer
	"AF": avalanchelog.TriggerPerson, // person on foot
	"AM": avalanchelog.TriggerPerson, // snowmobile
	"AA": avalanchelog.TriggerExplosive,
	"AB": avalanchelog.TriggerExplosive,
	"AE": avalanchelog.TriggerExplosive,
	"AH": avalanchelog.TriggerExplosive,
	"AL": avalanchelog.TriggerExplosive,
	"AP": avalanchelog.TriggerExplosive,
	"AX": avalanchelog.TriggerExplosive,
	"AC": avalanchelog.TriggerOther, // a cornice, broken off by a person or an explosive
	"AK": avalanchelog.TriggerOther, // snowcat
	"AO": avalanchelog.TriggerOther,
	"AV": avalanchelog.TriggerOther, // vehicle
	"AW": avalanchelog.TriggerOther, // wildlife
	"N":  avalanchelog.TriggerNatural,
	"NC": avalanchelog.TriggerNatural, // cornice fall
	"NE": avalanchelog.TriggerNatural, // earthquake
	"NI": avalanchelog.TriggerNatural, // ice fall
	"NL": avalanchelog.TriggerNatural, // loose snow avalanche
	"NO": avalanchelog.TriggerNatural,
	"NR": avalanchelog.TriggerNatural, // rock fall
	"NS": avalanchelog.TriggerNatural, // slab avalanche
}

// trigger maps a code. A code may end in how it was released, such as "ASu" (by accident) or "AS-r" (from
// afar), so only its first two characters count.
func trigger(code string) string {
	code = strings.ToUpper(code)
	if known, ok := triggers[strings.TrimRight(code[:min(len(code), 2)], "-")]; ok {
		return known
	}
	return avalanchelog.TriggerUnknown
}

var types = map[string]string{
	"SS": avalanchelog.TypeSlab, "HS": avalanchelog.TypeSlab, "WS": avalanchelog.TypeSlab,
	"L": avalanchelog.TypeLoose, "WL": avalanchelog.TypeLoose,
	"C": avalanchelog.TypeCornice, "G": avalanchelog.TypeGlide,
}

// problems has "storm", the one code seen on 2026-12-30, and the likely spellings of the others, by
// avalanchelog.PlainCode.
var problems = map[string]string{
	"storm": avalanchelog.ProblemStormSlab, "stormslab": avalanchelog.ProblemStormSlab,
	"wind": avalanchelog.ProblemWindSlab, "windslab": avalanchelog.ProblemWindSlab,
	"persistent": avalanchelog.ProblemPersistentSlab, "persistentslab": avalanchelog.ProblemPersistentSlab,
	"deeppersistent": avalanchelog.ProblemDeepPersistentSlab, "deeppersistentslab": avalanchelog.ProblemDeepPersistentSlab,
	"wet": avalanchelog.ProblemWetSlab, "wetslab": avalanchelog.ProblemWetSlab,
	"loosedry": avalanchelog.ProblemLooseDry, "dryloose": avalanchelog.ProblemLooseDry,
	"loosewet": avalanchelog.ProblemLooseWet, "wetloose": avalanchelog.ProblemLooseWet,
	"cornice": avalanchelog.ProblemCornice, "cornicefall": avalanchelog.ProblemCornice,
	"glide": avalanchelog.ProblemGlide, "glideslab": avalanchelog.ProblemGlide, "glideavalanche": avalanchelog.ProblemGlide,
}

var elevations = map[string]string{
	">TL": avalanchelog.AboveTreeline, "TL": avalanchelog.NearTreeline, "<TL": avalanchelog.BelowTreeline,
}

// toAvalanche maps the codes. A code that isn't in the tables is unknown; Given keeps it.
func toAvalanche(o caic.Observation) avalanchelog.Avalanche {
	given := avalanchelog.Given{
		Size: text(o.DestructiveSize, avalanchelog.MaxGivenBytes), Aspect: text(o.Aspect, avalanchelog.MaxGivenBytes),
		Elevation: text(o.Elevation, avalanchelog.MaxGivenBytes), Trigger: text(o.PrimaryTrigger, avalanchelog.MaxGivenBytes),
		Problem: text(o.ProblemType, avalanchelog.MaxGivenBytes),
	}
	a := avalanchelog.Avalanche{
		DestructiveSize: size(given.Size, "D"), RelativeSize: size(text(o.RelativeSize, avalanchelog.MaxGivenBytes), "R"),
		Trigger: trigger(given.Trigger), Type: types[strings.ToUpper(text(o.TypeCode, avalanchelog.MaxGivenBytes))],
		Problem: problems[avalanchelog.PlainCode(given.Problem)], Aspects: []string{}, Elevations: []string{}, Given: given,
	}
	for _, name := range avalanchelog.Aspects {
		if strings.EqualFold(given.Aspect, name) {
			a.Aspects = append(a.Aspects, name)
		}
	}
	if band, ok := elevations[strings.ToUpper(strings.ReplaceAll(given.Elevation, " ", ""))]; ok {
		a.Elevations = append(a.Elevations, band)
	}
	return a
}

// size reads a code such as "D2" or "R3"; nil when it isn't one from 1 to 5.
func size(code, prefix string) *float64 {
	digits, ok := strings.CutPrefix(strings.ToUpper(code), prefix)
	if !ok {
		return nil
	}
	n, err := strconv.ParseFloat(digits, 64)
	if err != nil || !(n >= 1 && n <= 5) {
		return nil
	}
	return &n
}
