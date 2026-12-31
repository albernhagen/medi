package weather

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"medi/internal/config"
	"medi/internal/providers/nws"
	"medi/internal/timezone"
	"medi/internal/ttlcache"
)

const (
	// MaxCachedAlertPoints bounds the NWS alert cache, one entry per point.
	MaxCachedAlertPoints = 1000

	ecccIssuer = "Environment Canada"
	nwsIssuer  = "National Weather Service"
)

// WeatherAlert is one weather alert that covers a point, from Environment Canada or the National Weather
// Service (NWS). Name and Text are the source's own words.
type WeatherAlert struct {
	// ID is the source's own id for this message. An update is a new message with a new id; Replaces links
	// them.
	ID string
	// Replaces are the ids of the earlier messages this one updates, so a caller that already told someone
	// about one of them need not do so again. Environment Canada gives none.
	Replaces []string
	// Event is the event NWS's codes name. Empty when there are none, and from Environment Canada.
	Event NWSEvent
	// Type is warning, watch, advisory or statement. From NWS only warnings and watches are kept.
	Type string
	Name string
	Text string
	// Status is "issued" for a new alert and "continued" for an updated one.
	Status string
	// Severity is extreme, severe, moderate or minor; empty when the source gives none, as Environment
	// Canada does.
	Severity string
	// Kind names the kind of event the same way in every message about it, whatever its colour, such as
	// "snowfall warning". Only Environment Canada's alerts have it: they give no Replaces.
	Kind string
	// Colour is Environment Canada's level: yellow, orange or red; empty when it gives none, and from NWS.
	Colour string
	// Areas are the names of the alert's areas: from Environment Canada only those that hold the point, from
	// NWS every area the message covers.
	Areas       []string
	PublishedAt *time.Time
	// StartsAt is when the event starts, which may be later than now; nil when the source gives none.
	StartsAt *time.Time
	// ExpiresAt is when this message stops being valid. The source may send a newer one before the event ends.
	ExpiresAt *time.Time
	// EventEndsAt is when the event is expected to end; nil when the source gives no end.
	EventEndsAt *time.Time
	// Issuer is who wrote it, such as "NWS Grand Junction CO".
	Issuer string
	// URL is the source's page for the point, which lists the alerts in force there.
	URL string
	// Avalanche marks an avalanche warning or watch. The avalanche forecast shows the same one from the
	// avalanche center, so a caller that shows both must drop this one.
	Avalanche bool
}

// NWSEvent is a warning's event, as far as the codes in one message tell.
type NWSEvent struct {
	// Number is NWS's own, such as "KGJT.WS.W.0012" (office, kind, warning, number). It is the same in every
	// message about the event, and the numbers start again each year.
	Number string
	// New marks the event's first message.
	New bool
	// Over marks a message that only ends the event: cancelled, expired or replaced by another kind. NWS can send
	// one before the event's end time.
	Over bool
	// Since is when the earliest message known about the event was sent: this one when New, else also those it
	// replaces. nil when there is no Number or no readable time.
	Since *time.Time
}

// Level is how bad the source says the event is, so that two messages from one source about it can be compared:
// NWS's severity from 1 (minor) to 4 (extreme), or Environment Canada's colour from 1 (yellow) to 3 (red). 0
// means the source gives none.
func (a WeatherAlert) Level() int {
	if a.Colour != "" {
		return slices.Index(colours, a.Colour) + 1
	}
	return len(severities) - severityRank(a.Severity)
}

// AlertProvider is the National Weather Service's active alerts.
type AlertProvider interface {
	GetActiveAlerts(latitude, longitude float64) (*nws.AlertsAPIResponse, error)
}

// USAlertService returns the National Weather Service's warnings and watches for a US point.
// CanadianAlertService has the Canadian ones, in the same type.
type USAlertService interface {
	// GetAlerts returns the warnings and watches in force at the point, warnings first; an empty list means
	// NWS answered and has none. It returns ErrNotCovered outside the US, ErrInvalidLatitude or
	// ErrInvalidLongitude for coordinates out of range, and any other error when they could not be read.
	GetAlerts(latitude, longitude float64) ([]WeatherAlert, error)
}

type usAlertService struct {
	provider AlertProvider
	tz       timezone.Service
	logger   *slog.Logger
	now      func() time.Time
	// alerts holds NWS's answer per point, to 4 decimals (about 11 m).
	alerts *ttlcache.Cache[*nws.AlertsAPIResponse]
}

// NewUSAlertService builds the service on the real NWS client.
func NewUSAlertService(cfg *config.Config, logger *slog.Logger) (USAlertService, error) {
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, fmt.Errorf("failed to create timezone service: %w", err)
	}
	return NewUSAlertServiceWithProvider(nws.NewClient(logger, cfg.App.UserAgent), tzSvc, logger, time.Now), nil
}

// NewUSAlertServiceWithProvider builds the service on any provider and clock, for tests.
func NewUSAlertServiceWithProvider(provider AlertProvider, tz timezone.Service, logger *slog.Logger, now func() time.Time) USAlertService {
	return &usAlertService{
		provider: provider,
		tz:       tz,
		logger:   logger.With("component", "us-alert-service"),
		now:      now,
		alerts:   ttlcache.New[*nws.AlertsAPIResponse](MaxCachedAlertPoints),
	}
}

func (s *usAlertService) GetAlerts(latitude, longitude float64) ([]WeatherAlert, error) {
	if err := validateCoordinates(latitude, longitude); err != nil {
		return nil, err
	}
	// Outside the US an empty answer would mean "not covered", not "no warnings", so NWS is never asked.
	zone, err := s.tz.GetTimezone(latitude, longitude)
	if err != nil || !timezone.IsUS(zone) {
		return nil, ErrNotCovered
	}
	now := s.now()
	resp, err := s.alerts.Load(fmt.Sprintf("%.4f,%.4f", latitude, longitude), now,
		func() (*nws.AlertsAPIResponse, error) { return s.fetch(latitude, longitude) },
		func(_ *nws.AlertsAPIResponse, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return AlertCacheTTL
		})
	if err != nil {
		return nil, err
	}
	// Mapped on every answer, so a cached alert goes as soon as it ends.
	return mapNWSAlerts(latitude, longitude, resp, now), nil
}

func (s *usAlertService) fetch(latitude, longitude float64) (*nws.AlertsAPIResponse, error) {
	resp, err := s.provider.GetActiveAlerts(latitude, longitude)
	if err == nil && resp == nil {
		err = errors.New("the answer was empty")
	}
	if err != nil {
		s.logger.Error("failed to get NWS alerts", "latitude", latitude, "longitude", longitude, "error", err)
		return nil, fmt.Errorf("failed to get NWS alerts: %w", err)
	}
	return resp, nil
}

// mapNWSAlerts keeps the warnings and watches in force: real ones (not tests), not cancelled, not ended, and
// not replaced by a newer message in the same answer. One that starts later is kept. The order doesn't
// depend on NWS's: warnings first, then the most severe, then by id.
func mapNWSAlerts(latitude, longitude float64, resp *nws.AlertsAPIResponse, now time.Time) []WeatherAlert {
	// Ids already listed, or replaced by another message. A cancellation replaces the alert it cancels, and
	// so does an update to an alert type that isn't kept, such as a warning lowered to an advisory.
	gone := map[string]bool{}
	for _, f := range resp.Features {
		if !isActual(f.Properties) {
			continue
		}
		for _, r := range f.Properties.References {
			gone[r.Identifier] = true
		}
	}
	alerts := []WeatherAlert{}
	for _, f := range resp.Features {
		p := f.Properties
		kind := nwsAlertType(p.Event)
		if kind == "" || !isActual(p) || strings.EqualFold(p.MessageType, "Cancel") || gone[p.ID] {
			continue
		}
		a := WeatherAlert{
			ID:          p.ID,
			Event:       nwsEvent(p),
			Type:        kind,
			Name:        p.Event,
			Text:        nwsAlertText(p),
			Status:      "issued",
			Severity:    nwsSeverity(p.Severity),
			PublishedAt: timePtr(p.Sent),
			StartsAt:    timePtr(p.Onset),
			ExpiresAt:   timePtr(p.Expires),
			EventEndsAt: timePtr(p.Ends),
			Issuer:      p.SenderName,
			URL:         nwsPointURL(latitude, longitude),
			Avalanche:   strings.HasPrefix(strings.ToLower(p.Event), "avalanche "),
		}
		// The message often expires before the event ends, so the event's end decides when there is one. An
		// alert with no readable end is kept: dropping it could hide a warning.
		end := a.EventEndsAt
		if end == nil {
			end = a.ExpiresAt
		}
		if end != nil && !now.Before(*end) {
			continue
		}
		if strings.EqualFold(p.MessageType, "Update") {
			a.Status = "continued"
		}
		if a.Issuer == "" {
			a.Issuer = nwsIssuer
		}
		for _, r := range p.References {
			if r.Identifier != "" {
				a.Replaces = append(a.Replaces, r.Identifier)
			}
		}
		for _, area := range strings.Split(p.AreaDesc, ";") {
			a.Areas = appendArea(a.Areas, strings.TrimSpace(area))
		}
		gone[p.ID] = true
		alerts = append(alerts, a)
	}
	slices.SortFunc(alerts, func(a, b WeatherAlert) int {
		return cmp.Or(severityRank(a.Severity)-severityRank(b.Severity), strings.Compare(a.ID, b.ID))
	})
	sortByAlertType(alerts)
	return alerts
}

// vtecWarning matches the VTEC code of a warning: what the message does to the event, and the event's number.
var vtecWarning = regexp.MustCompile(`^/[OTEX]\.(NEW|CON|EXT|EXA|EXB|ROU|COR|CAN|EXP|UPG)\.([A-Z]{4}\.[A-Z]{2}\.W\.[0-9]{4})\.`)

// nwsEvent is the warning's event in the message's VTEC codes: the first that goes on, or else the first that is
// over. It is empty when no code can be read.
func nwsEvent(p nws.AlertProperties) NWSEvent {
	var e NWSEvent
	for _, code := range p.Parameters.VTEC {
		m := vtecWarning.FindStringSubmatch(code)
		if m == nil {
			continue
		}
		over := m[1] == "CAN" || m[1] == "EXP" || m[1] == "UPG"
		if !over || e.Number == "" {
			e = NWSEvent{Number: m[2], New: m[1] == "NEW", Over: over}
		}
		if !over {
			break
		}
	}
	if e.Number == "" {
		return e
	}
	e.Since = timePtr(p.Sent)
	if e.New {
		return e // what it replaces is another event, such as the watch before it
	}
	for _, r := range p.References {
		if sent := timePtr(r.Sent); sent != nil && (e.Since == nil || sent.Before(*e.Since)) {
			e.Since = sent
		}
	}
	return e
}

// isActual is false for NWS's test and exercise messages. A message with no status counts as real.
func isActual(p nws.AlertProperties) bool {
	return p.Status == "" || strings.EqualFold(p.Status, "Actual")
}

// nwsAlertType is warning or watch, from the last word of NWS's event name; empty for anything else, such
// as an advisory or a statement.
func nwsAlertType(event string) string {
	words := strings.Fields(strings.ToLower(event))
	if len(words) == 0 {
		return ""
	}
	if last := words[len(words)-1]; last == "warning" || last == "watch" {
		return last
	}
	return ""
}

// nwsAlertText is what is expected, then what to do about it.
func nwsAlertText(p nws.AlertProperties) string {
	if p.Description == "" || p.Instruction == "" {
		return p.Description + p.Instruction
	}
	return p.Description + "\n\n" + p.Instruction
}

// severities are the known severities, worst first.
var severities = []string{"extreme", "severe", "moderate", "minor"}

func nwsSeverity(s string) string {
	if s = strings.ToLower(s); slices.Contains(severities, s) {
		return s
	}
	return ""
}

// severityRank orders severities worst first, an unknown one last.
func severityRank(s string) int {
	if i := slices.Index(severities, s); i >= 0 {
		return i
	}
	return len(severities)
}

// nwsPointURL is the point's forecast page on weather.gov, which lists its alerts with their text. The
// alert's own address answers JSON, not a page.
func nwsPointURL(latitude, longitude float64) string {
	return fmt.Sprintf("https://forecast.weather.gov/MapClick.php?lat=%.4f&lon=%.4f", latitude, longitude)
}

// alertTypes is the order alerts are listed in.
var alertTypes = []string{"warning", "watch", "advisory", "statement"}

// sortByAlertType puts warnings first and an unknown type last, keeping the order within a type.
func sortByAlertType(alerts []WeatherAlert) {
	rank := func(a WeatherAlert) int {
		if i := slices.Index(alertTypes, strings.ToLower(a.Type)); i >= 0 {
			return i
		}
		return len(alertTypes)
	}
	slices.SortStableFunc(alerts, func(a, b WeatherAlert) int { return rank(a) - rank(b) })
}
