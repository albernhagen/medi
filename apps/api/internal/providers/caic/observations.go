package caic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
)

// APIBaseURL is the host of CAIC's avalanche observations (MEDI-691, ADR-0318). It needs no key, and CAIC
// doesn't document it.
const APIBaseURL = "https://api.avalanche.state.co.us"

const (
	observationsPath = "/api/v2/avalanche_observations"
	// ObservationsPerPage is how many observations one page holds: the most Medi asks for.
	ObservationsPerPage = 100
	// maxObservationsBytes caps one page.
	maxObservationsBytes = 8 << 20
)

// Observation is one avalanche someone reported to CAIC. The answer also names people and holds photos: this
// struct has no field for them, so they are dropped as the answer is decoded.
type Observation struct {
	ID Text `json:"id"`
	// ObservedAt is a UTC time, such as "2026-12-29T19:00:00Z".
	ObservedAt      Text `json:"observed_at"`
	Latitude        Text `json:"latitude"`
	Longitude       Text `json:"longitude"`
	DestructiveSize Text `json:"destructive_size"` // such as "D2"
	RelativeSize    Text `json:"relative_size"`    // such as "R3"
	PrimaryTrigger  Text `json:"primary_trigger"`  // a SWAG code, such as "AS"
	TypeCode        Text `json:"type_code"`        // a SWAG code, such as "SS"
	ProblemType     Text `json:"problem_type"`     // such as "storm"
	Aspect          Text `json:"aspect"`
	// Elevation is ">TL", "TL" or "<TL", with its sign as an HTML entity.
	Elevation  Text `json:"elevation"`
	Area       Text `json:"area"`
	Comments   Text `json:"comments"`
	IsIncident bool `json:"is_incident"`
	// Report is the field report the avalanche is part of; nil when it has none.
	Report *ObservationReport `json:"observation_report"`
}

// ObservationReport is the field report an avalanche is part of.
type ObservationReport struct {
	Status Text `json:"status"` // such as "approved"
	// Link is the report's own page.
	Link Text `json:"external_canonical_report"`
}

// Text reads a JSON string or number as text. Null is empty.
type Text string

func (t *Text) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*t = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*t = Text(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*t = Text(n.String())
	return nil
}

// ObservationPage is one page of observations. Skipped is how many of its items did not decode.
type ObservationPage struct {
	Items   []Observation
	Skipped int
}

// NewAPIClient returns a client for APIBaseURL: GetRobots and GetObservations.
func NewAPIClient(logger *slog.Logger, userAgent string) *Client {
	return NewClientWithBaseURL(logger, userAgent, APIBaseURL)
}

// ObservationsRequest is a page's path and query, as robots.txt rules see it.
func ObservationsRequest(page int) string {
	return observationsPath + "?page=" + strconv.Itoa(page) + "&per=" + strconv.Itoa(ObservationsPerPage)
}

// GetObservations reads one page, counted from 1, newest first by ObservedAt. A non-200 answer is a
// *StatusError. One item that doesn't decode is skipped; an answer that isn't a list is an error.
func (c *Client) GetObservations(ctx context.Context, page int) (ObservationPage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+ObservationsRequest(page), nil)
	if err != nil {
		return ObservationPage{}, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ObservationPage{}, fmt.Errorf("failed to fetch CAIC observations: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return ObservationPage{}, &StatusError{StatusCode: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxObservationsBytes+1))
	if err != nil {
		return ObservationPage{}, fmt.Errorf("failed to read CAIC observations: %w", err)
	}
	if len(body) > maxObservationsBytes {
		return ObservationPage{}, fmt.Errorf("CAIC observations answer is over %d bytes", maxObservationsBytes)
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return ObservationPage{}, fmt.Errorf("failed to decode CAIC observations: %w", err)
	}
	if raw == nil {
		return ObservationPage{}, fmt.Errorf("CAIC observations answer has no list")
	}
	out := ObservationPage{Items: make([]Observation, 0, len(raw))}
	for _, item := range raw {
		var o Observation
		if err := json.Unmarshal(item, &o); err != nil {
			out.Skipped++
			continue
		}
		out.Items = append(out.Items, o)
	}
	if out.Skipped > 0 {
		// Only the count: an item's text is a stranger's and may hold their name.
		c.logger.Warn("skipped CAIC observations that did not decode", "skipped", out.Skipped)
	}
	return out, nil
}
