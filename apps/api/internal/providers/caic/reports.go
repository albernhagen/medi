package caic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// ReportsPerPage is how many field reports Medi asks for at a time. Each is about 10 KB.
	ReportsPerPage = 50
	// maxReportsBytes caps a page of them.
	maxReportsBytes = 4 << 20
)

// ReportsPath is the path and query of a page of field reports, counted from 1.
func ReportsPath(page int) string {
	return fmt.Sprintf("/api/v2/observation_reports?page=%d&per=%d", page, ReportsPerPage)
}

// FieldReport is one report of what somebody saw outdoors, with or without an avalanche (MEDI-763). Like the
// avalanches' feed, this one has no schema, so every value is a Text.
//
// The feed also gives the observer's names and organization, the route, CAIC's own comments and photos. None of
// them may get a field here: that is what keeps them from being stored, logged or returned.
type FieldReport struct {
	ID Text `json:"id"`
	// ObservedAt is a time such as "2026-12-30T19:00:00.000Z".
	ObservedAt Text `json:"observed_at"`
	// Status is "approved" once CAIC has checked the report.
	Status    Text `json:"status"`
	Latitude  Text `json:"latitude"`
	Longitude Text `json:"longitude"`
	// IsAnonymousLocation is "true" when the place is hidden on purpose, so the coordinates are only near it.
	IsAnonymousLocation Text `json:"is_anonymous_location"`
	BackcountryZone     struct {
		// Title is such as "Front Range".
		Title Text `json:"title"`
	} `json:"backcountry_zone"`
	Area Text `json:"area"`
	// Description is the observer's words, as HTML or as plain text.
	Description Text `json:"description"`
	// The three below are "true", "false" or empty.
	SawAvalanche       Text `json:"saw_avalanche"`
	TriggeredAvalanche Text `json:"triggered_avalanche"`
	CaughtInAvalanche  Text `json:"caught_in_avalanche"`
	// AvalancheObservationsCount is how many avalanches the report has in the avalanches' feed.
	AvalancheObservationsCount Text `json:"avalanche_observations_count"`
	RelatedReportLinks         struct {
		// ExternalCanonicalReport is the address of the original report.
		ExternalCanonicalReport Text `json:"external_canonical_report"`
	} `json:"related_report_links"`
	SnowpackObservations []SnowpackObservation `json:"snowpack_observations"`
}

// SnowpackObservation is what an observer said about the snow at one place.
type SnowpackObservation struct {
	// Cracking and Collapsing are words for how strong it was: "None", "Moderate" or "Rumbling", among others.
	Cracking   Text  `json:"cracking"`
	Collapsing Text  `json:"collapsing"`
	WeakLayers Words `json:"weak_layers"`
	// Comments are the observer's words, as HTML or as plain text.
	Comments Text `json:"comments"`
}

// Words is a text, or a list of texts as one, separated by commas. Anything else is empty.
type Words string

// UnmarshalJSON never fails.
func (w *Words) UnmarshalJSON(data []byte) error {
	list := []Text{}
	if json.Unmarshal(data, &list) != nil {
		var one Text
		_ = one.UnmarshalJSON(data)
		*w = Words(one)
		return nil
	}
	var words []string
	for _, t := range list {
		if t != "" {
			words = append(words, string(t))
		}
	}
	*w = Words(strings.Join(words, ", "))
	return nil
}

// FieldReportPage is one page of field reports, newest first. Skipped is how many could not be decoded.
type FieldReportPage struct {
	Items   []FieldReport
	Skipped int
}

// GetFieldReports reads a page, counted from 1. One past the last is empty.
func (c *Client) GetFieldReports(ctx context.Context, page int) (FieldReportPage, error) {
	items, skipped, err := getList[FieldReport](ctx, c, ReportsPath(page), maxReportsBytes)
	return FieldReportPage{Items: items, Skipped: skipped}, err
}
