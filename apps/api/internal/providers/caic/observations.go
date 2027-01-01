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
	// maxObservationsBytes caps a page of them: 80 KB for each is far more than one with a long comment.
	maxObservationsBytes = 8 << 20
)

// NewAPIClient returns a client for the reported avalanches and the field reports. GetRobots then reads that
// host's robots.txt.
func NewAPIClient(logger *slog.Logger, userAgent string) *Client {
	return NewClientWithBaseURL(logger, userAgent, APIBaseURL)
}

// ObservationsPath is the path and query of a page of reported avalanches, counted from 1.
func ObservationsPath(page int) string {
	return fmt.Sprintf("/api/v2/avalanche_observations?page=%d&per=%d", page, ObservationsPerPage)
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

// GetAvalancheObservations reads a page, counted from 1. One past the last is empty.
func (c *Client) GetAvalancheObservations(ctx context.Context, page int) (ObservationPage, error) {
	items, skipped, err := getList[AvalancheObservation](ctx, c, ObservationsPath(page), maxObservationsBytes)
	return ObservationPage{Items: items, Skipped: skipped}, err
}

// getList reads a list, and counts the items that could not be decoded.
func getList[T any](ctx context.Context, c *Client, path string, maxBytes int64) (items []T, skipped int, err error) {
	var raw []json.RawMessage
	if err := c.get(ctx, path, maxBytes, &raw); err != nil {
		return nil, 0, err
	}
	if raw == nil {
		return nil, 0, errors.New("the answer is not a list")
	}
	for _, entry := range raw {
		var item T
		if err := json.Unmarshal(entry, &item); err != nil {
			skipped++
			continue
		}
		items = append(items, item)
	}
	return items, skipped, nil
}
