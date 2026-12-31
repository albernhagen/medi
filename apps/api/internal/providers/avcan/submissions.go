package avcan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

const (
	// maxSubmissionsBytes caps the public reports body: 7 days for all of Canada was 270 KB on 2026-12-26.
	maxSubmissionsBytes = 8 << 20
	// maxSubmissions caps how many reports one answer may hold (172 for 7 days on 2026-12-26).
	maxSubmissions = 5000
)

// Submission is one public report from Avalanche Canada's Mountain Information Network
// (GET /min/submissions). The answer also carries the poster's userID and username: this struct
// has no field for them, so they are dropped as the answer is decoded and never stored, logged or
// returned. Photos and the caught and incident counts are left out too.
type Submission struct {
	SubmissionID string `json:"submissionID"`
	Title        string `json:"title"`
	// Date is the day of the observation, such as "2026-12-24".
	Date string `json:"date"`
	// SubmissionDatetime is when it was posted, in UTC. Kept as text so one odd value drops only
	// its own report.
	SubmissionDatetime Text     `json:"submissionDatetime"`
	Activities         []string `json:"activities"`
	Location           struct {
		Latitude  Text `json:"latitude"`
		Longitude Text `json:"longitude"`
	} `json:"location"`
	Region string `json:"region"`
	// SawAvalanche is "yes" or "no".
	SawAvalanche string `json:"sawAvalanche"`
	// Instability is a list of codes such as "whumpfing"; sometimes absent.
	Instability []string `json:"instability"`
	// Comments is plain text with line breaks; sometimes absent.
	Comments   string                `json:"comments"`
	Avalanches []SubmissionAvalanche `json:"avalanches"`
}

// SubmissionAvalanche is one avalanche a report saw. The API's when and date are left out.
type SubmissionAvalanche struct {
	// StartedBy is the trigger, such as ["natural"].
	StartedBy Codes `json:"startedBy"`
	// Aspect is the compass points it ran on, such as ["N", "NE"].
	Aspect Codes `json:"aspect"`
	// Elevation is a band code, such as "belowTreeline".
	Elevation string `json:"elevation"`
	// Size is the destructive size, such as "1" or "2.5".
	Size Text `json:"size"`
	// Problem is a problem code, such as "stormSlab".
	Problem string `json:"problem"`
}

// Codes reads a list of codes. A single text counts as a list of one, and null as none.
type Codes []string

func (c *Codes) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*c = nil
		if one != "" {
			*c = Codes{one}
		}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*c = many
	return nil
}

// GetSubmissions fetches every public report in Canada from fromDate (YYYY-MM-DD) on. One item
// that doesn't decode is skipped; an answer that isn't the expected shape is an error.
func (c *Client) GetSubmissions(fromDate string) ([]Submission, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse base URL: %w", err)
	}
	// /min/en/submissions answered with nothing for the same dates on 2026-12-26: don't use it.
	u.Path = "/min/submissions"
	q := u.Query()
	q.Set("fromdate", fromDate)
	u.RawQuery = q.Encode()

	body, err := c.get(context.Background(), u.String(), maxSubmissionsBytes, "public reports")
	if err != nil {
		return nil, err
	}
	var raw struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		c.logger.Error("failed to decode avalanche canada public reports", "error", err)
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	if raw.Items == nil {
		return nil, fmt.Errorf("response has no items list")
	}
	if len(raw.Items) > maxSubmissions {
		return nil, fmt.Errorf("response has more than %d reports", maxSubmissions)
	}
	out := make([]Submission, 0, len(raw.Items))
	skipped := 0
	for _, item := range raw.Items {
		var s Submission
		if err := json.Unmarshal(item, &s); err != nil {
			skipped++
			continue
		}
		out = append(out, s)
	}
	if skipped > 0 {
		// Only the count: an item's text is a stranger's and may hold their name.
		c.logger.Warn("skipped avalanche canada public reports that did not decode", "skipped", skipped)
	}
	return out, nil
}
