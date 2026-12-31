package caic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
)

const (
	// ObservationsPerPage is how many reported avalanches Medi asks for at a time.
	ObservationsPerPage = 100
	// ReportsPerPage is how many field reports Medi asks for at a time, of about 10 KB each.
	ReportsPerPage = 50
	// maxObservationsBytes caps a page of either: 80 KB for each is far more than one with a long comment.
	maxObservationsBytes = 8 << 20
)

// NewAPIClient returns a client for the reported avalanches and the field reports. GetRobots then reads that host's robots.txt.
func NewAPIClient(logger *slog.Logger, userAgent string) *Client {
	return NewClientWithBaseURL(logger, userAgent, APIBaseURL)
}

// ObservationsPath is the path and query of a page of reported avalanches, counted from 1.
func ObservationsPath(page int) string {
	return fmt.Sprintf("/api/v2/avalanche_observations?page=%d&per=%d", page, ObservationsPerPage)
}

// ReportsPath is the path and query of a page of field reports, counted from 1.
func ReportsPath(page int) string {
	return fmt.Sprintf("/api/v2/observation_reports?page=%d&per=%d", page, ReportsPerPage)
}

// AvalancheObservation is one avalanche reported to CAIC. The feed is unpublished and has no schema, so
// every value is a Text. An observer's name has no field here, so it is dropped as the answer is decoded.
type AvalancheObservation struct {
	ID Text `json:"id"`
	// ObservedAt is a time such as "2026-12-29T19:00:00Z". It can be wrong, even years ahead.
	ObservedAt Text `json:"observed_at"`
	// WaterYear is the year the winter ends in: 2027 for December 2026.
	WaterYear Text `json:"water_year"`
	Latitude  Text `json:"latitude"`
	Longitude Text `json:"longitude"`
	// DestructiveSize is such as "D2" and RelativeSize "R3".
	DestructiveSize Text `json:"destructive_size"`
	RelativeSize    Text `json:"relative_size"`
	// PrimaryTrigger and TypeCode are codes of the American Avalanche Association's guidelines (SWAG),
	// such as "AS" for a skier and "SS" for a soft slab.
	PrimaryTrigger Text `json:"primary_trigger"`
	TypeCode       Text `json:"type_code"`
	// ProblemType is a word such as "storm".
	ProblemType Text `json:"problem_type"`
	Aspect      Text `json:"aspect"`
	// Elevation is a band relative to treeline, with HTML entities: "&#62;TL", "TL" or "&#60;TL".
	Elevation Text `json:"elevation"`
	Area      Text `json:"area"`
	// Comments are a stranger's words, with HTML entities.
	Comments Text `json:"comments"`
	// IsIncident is "true" for an accident or a close call.
	IsIncident        Text `json:"is_incident"`
	ObservationReport struct {
		ID Text `json:"id"`
		// ExternalCanonicalReport is the address of the original report.
		ExternalCanonicalReport Text `json:"external_canonical_report"`
		// Status is "approved" once CAIC has checked the report.
		Status Text `json:"status"`
	} `json:"observation_report"`
}

// Text is a string, number or yes/no value as text. Anything else is empty, so an odd value costs only
// itself.
type Text string

// UnmarshalJSON never fails.
func (t *Text) UnmarshalJSON(data []byte) error {
	*t = ""
	var v any
	if json.Unmarshal(data, &v) != nil {
		return nil
	}
	switch v := v.(type) {
	case string:
		*t = Text(v)
	case float64, bool:
		*t = Text(data) // as written, so a long number keeps its digits
	}
	return nil
}

// ObservationPage is one page of reported avalanches, newest first. Skipped is how many could not be decoded.
type ObservationPage struct {
	Items   []AvalancheObservation
	Skipped int
}

// FieldReport is one report of what someone saw outdoors, with or without an avalanche. The feed also gives
// the observer's names and organization, CAIC's own comments, the route and photos: none has a field here,
// so all are dropped as the answer is decoded.
type FieldReport struct {
	ID Text `json:"id"`
	// ObservedAt is a time such as "2026-12-30T19:00:00.000Z".
	ObservedAt Text `json:"observed_at"`
	// Status is "approved" once CAIC has checked the report.
	Status    Text `json:"status"`
	Latitude  Text `json:"latitude"`
	Longitude Text `json:"longitude"`
	// IsAnonymousLocation is "true" when the place is not the exact one.
	IsAnonymousLocation Text `json:"is_anonymous_location"`
	BackcountryZone     struct {
		// Title is such as "Front Range".
		Title Text `json:"title"`
	} `json:"backcountry_zone"`
	Area Text `json:"area"`
	// Description is a stranger's words, often as HTML.
	Description Text `json:"description"`
	// SawAvalanche, TriggeredAvalanche and CaughtInAvalanche are "true", "false" or empty.
	SawAvalanche       Text `json:"saw_avalanche"`
	TriggeredAvalanche Text `json:"triggered_avalanche"`
	CaughtInAvalanche  Text `json:"caught_in_avalanche"`
	// AvalancheObservationsCount is how many avalanches the other feed has for this report.
	AvalancheObservationsCount Text `json:"avalanche_observations_count"`
	RelatedReportLinks         struct {
		// ExternalCanonicalReport is the address of the original report.
		ExternalCanonicalReport Text `json:"external_canonical_report"`
	} `json:"related_report_links"`
	SnowpackObservations []SnowpackObservation `json:"snowpack_observations"`
}

// SnowpackObservation is what a field report says about the snow at one place.
type SnowpackObservation struct {
	// Cracking and Collapsing are words such as "None", "Moderate" or "Rumbling".
	Cracking   Text `json:"cracking"`
	Collapsing Text `json:"collapsing"`
	WeakLayers Text `json:"weak_layers"`
	// Comments are a stranger's words, often as HTML.
	Comments Text `json:"comments"`
}

// ReportPage is one page of field reports, newest first. Skipped is how many could not be decoded.
type ReportPage struct {
	Items   []FieldReport
	Skipped int
}

// GetAvalancheObservations reads a page, counted from 1. One past the last is empty.
func (c *Client) GetAvalancheObservations(ctx context.Context, page int) (ObservationPage, error) {
	items, skipped, err := getList[AvalancheObservation](ctx, c, ObservationsPath(page))
	return ObservationPage{Items: items, Skipped: skipped}, err
}

// GetFieldReports reads a page, counted from 1. One past the last is empty.
func (c *Client) GetFieldReports(ctx context.Context, page int) (ReportPage, error) {
	items, skipped, err := getList[FieldReport](ctx, c, ReportsPath(page))
	return ReportPage{Items: items, Skipped: skipped}, err
}

// getList reads a JSON list, and counts the items that don't decode.
func getList[T any](ctx context.Context, c *Client, path string) (items []T, skipped int, err error) {
	var raw []json.RawMessage
	if err := c.get(ctx, path, maxObservationsBytes, &raw); err != nil {
		return nil, 0, err
	}
	if raw == nil {
		return nil, 0, errors.New("the answer is not a list")
	}
	for _, encoded := range raw {
		var item T
		if err := json.Unmarshal(encoded, &item); err != nil {
			skipped++
			continue
		}
		items = append(items, item)
	}
	return items, skipped, nil
}
