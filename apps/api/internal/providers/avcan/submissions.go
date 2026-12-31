package avcan

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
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
// returned. Photos and the incident count are left out too.
//
// Reports from about 2016 to 2024 come in an older shape: no date and no avalanches, but a datetime and
// observations. Decoding fills the fields below from it, so callers see one shape.
type Submission struct {
	SubmissionID string `json:"submissionID"`
	Title        string `json:"title"`
	// Date is the day of the observation, such as "2026-12-24". Empty in the older shape.
	Date string `json:"date"`
	// Datetime is when the observation was made, in UTC, such as "2024-01-09T07:00:00.000Z". Only the
	// older shape has it.
	Datetime LooseText `json:"datetime"`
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
	// Caught is how many people the report's avalanches caught, or empty when it isn't given.
	Caught LooseText `json:"caught"`
}

// UnmarshalJSON decodes either shape.
func (s *Submission) UnmarshalJSON(data []byte) error {
	type current Submission // without this method
	raw := struct {
		*current
		Observations json.RawMessage `json:"observations"`
	}{current: (*current)(s)}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.readObservations(raw.Observations)
	return nil
}

// readObservations fills the text and the avalanches from the older shape's observations. What it
// can't read it leaves blank, so an odd observation never drops the report.
func (s *Submission) readObservations(data json.RawMessage) {
	var observations struct {
		Quick     json.RawMessage `json:"quick"`
		Avalanche json.RawMessage `json:"avalanche"`
	}
	if json.Unmarshal(data, &observations) != nil {
		return
	}
	var quick struct {
		Comment LooseText `json:"comment"`
	}
	if s.Comments == "" && json.Unmarshal(observations.Quick, &quick) == nil {
		s.Comments = string(quick.Comment)
	}
	if len(s.Avalanches) > 0 {
		return
	}
	var seen []map[string]json.RawMessage
	if json.Unmarshal(observations.Avalanche, &seen) != nil {
		var one map[string]json.RawMessage
		if json.Unmarshal(observations.Avalanche, &one) != nil {
			return
		}
		seen = append(seen, one)
	}
	for _, fields := range seen {
		if len(fields) > 0 {
			s.Avalanches = append(s.Avalanches, olderAvalanche(fields))
		}
	}
	if len(s.Avalanches) > 0 && s.SawAvalanche == "" {
		s.SawAvalanche = "yes"
	}
}

// olderAvalanche reads one observations.avalanche. Medi has no recorded sample of one: each value is
// looked for under the current shape's name and the older form's, and is blank under any other.
func olderAvalanche(fields map[string]json.RawMessage) SubmissionAvalanche {
	list := func(names ...string) Codes {
		for _, name := range names {
			var codes Codes
			if json.Unmarshal(fields[name], &codes) == nil && len(codes) > 0 {
				return codes
			}
		}
		return nil
	}
	text := func(names ...string) string {
		for _, name := range names {
			var one LooseText
			if json.Unmarshal(fields[name], &one) == nil && one != "" {
				return string(one)
			}
		}
		return strings.Join(list(names...), ", ")
	}
	return SubmissionAvalanche{
		StartedBy: list("startedBy", "triggerType"),
		Aspect:    list("aspect", "startZoneAspect"),
		Elevation: text("elevation", "startZoneElevationBand"),
		Size:      Text(text("size", "avalancheSize")),
		Problem:   text("problem", "avalancheCharacter"),
	}
}

// LooseText is Text that reads anything but a string or a number as empty, for fields that must never
// drop their report.
type LooseText string

func (t *LooseText) UnmarshalJSON(data []byte) error {
	var text Text
	if text.UnmarshalJSON(data) != nil {
		text = ""
	}
	*t = LooseText(text)
	return nil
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

// Submissions is one answer: the reports that decoded, and how many did not.
type Submissions struct {
	Items   []Submission
	Skipped int
}

// GetSubmissions fetches the public reports in Canada from one day to another (YYYY-MM-DD). An empty
// toDate asks for everything from fromDate on. Avalanche Canada answers 400 to a range over 31 days. One
// item that doesn't decode is skipped and counted; an answer that isn't the expected shape is an error.
func (c *Client) GetSubmissions(fromDate, toDate string) (Submissions, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return Submissions{}, fmt.Errorf("failed to parse base URL: %w", err)
	}
	// /min/en/submissions answered with nothing for the same dates on 2026-12-26: don't use it.
	u.Path = "/min/submissions"
	q := u.Query()
	q.Set("fromdate", fromDate)
	if toDate != "" {
		q.Set("todate", toDate)
	}
	u.RawQuery = q.Encode()

	body, err := c.get(u.String(), maxSubmissionsBytes, "public reports")
	if err != nil {
		return Submissions{}, err
	}
	out, err := DecodeSubmissions(body)
	if err != nil {
		c.logger.Error("failed to decode avalanche canada public reports", "error", err)
		return Submissions{}, err
	}
	if out.Skipped > 0 {
		// Only the count: an item's text is a stranger's and may hold their name.
		c.logger.Warn("skipped avalanche canada public reports that did not decode", "skipped", out.Skipped)
	}
	return out, nil
}

// DecodeSubmissions reads one answer's body, item by item.
func DecodeSubmissions(body []byte) (Submissions, error) {
	var raw struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Submissions{}, fmt.Errorf("failed to decode response: %w", err)
	}
	if raw.Items == nil {
		return Submissions{}, errors.New("response has no items list")
	}
	if len(raw.Items) > maxSubmissions {
		return Submissions{}, fmt.Errorf("response has more than %d reports", maxSubmissions)
	}
	out := Submissions{Items: make([]Submission, 0, len(raw.Items))}
	for _, item := range raw.Items {
		var s Submission
		if err := json.Unmarshal(item, &s); err != nil {
			out.Skipped++
			continue
		}
		out.Items = append(out.Items, s)
	}
	return out, nil
}
