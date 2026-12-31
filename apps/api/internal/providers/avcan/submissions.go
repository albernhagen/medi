package avcan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
)

const (
	// maxSubmissionsBytes caps the public reports body: 7 days for all of Canada was 270 KB on 2026-12-26.
	maxSubmissionsBytes = 8 << 20
	// maxSubmissions caps how many reports one answer may hold (172 for 7 days on 2026-12-26).
	maxSubmissions = 5000
)

// Submission is one public report from Avalanche Canada's Mountain Information Network
// (GET /min/submissions), in either of the two shapes the API answers with. The older one (seen for 2016
// to 2024) has Datetime and Observations and no Date or Avalanches. The answer also carries the poster's
// userID and username: this struct has no field for them, so they are dropped as the answer is decoded
// and never stored, logged or returned. Photos are left out too.
type Submission struct {
	SubmissionID string `json:"submissionID"`
	Title        string `json:"title"`
	// Date is the day of the observation, such as "2026-12-24".
	Date string `json:"date"`
	// SubmissionDatetime is when it was posted, in UTC. Kept as text so one odd value drops only
	// its own report.
	SubmissionDatetime Text  `json:"submissionDatetime"`
	Activities         Codes `json:"activities"`
	Location           struct {
		Latitude  Text `json:"latitude"`
		Longitude Text `json:"longitude"`
	} `json:"location"`
	Region string `json:"region"`
	// SawAvalanche is "yes" or "no".
	SawAvalanche string `json:"sawAvalanche"`
	// Instability is a list of codes such as "whumpfing"; sometimes absent.
	Instability Codes `json:"instability"`
	// Comments is plain text with line breaks; sometimes absent.
	Comments   string                `json:"comments"`
	Avalanches []SubmissionAvalanche `json:"avalanches"`
	// Caught is how many people avalanches caught, over the whole report.
	Caught Count `json:"caught"`
	// Datetime is the older shape's time of the observation, such as "2024-01-09T07:00:00.000Z".
	Datetime     Text         `json:"datetime"`
	Observations Observations `json:"observations"`
}

// Observations are the older shape's forms. Only these two are read.
type Observations struct {
	Quick     *OlderQuick     `json:"quick"`
	Avalanche *OlderAvalanche `json:"avalanche"`
}

// OlderQuick is the older shape's quick report.
type OlderQuick struct {
	Comment Loose `json:"comment"`
}

// OlderAvalanche is the older shape's one avalanche. No answer with it was at hand: the names are those of
// the network's older report form, so a name that differs leaves its value empty.
type OlderAvalanche struct {
	Comment   Loose `json:"comment"`
	Size      Codes `json:"avalancheSize"`
	Character Codes `json:"avalancheCharacter"`
	Trigger   Codes `json:"triggerType"`
	Aspect    Codes `json:"startZoneAspect"`
	Elevation Codes `json:"startZoneElevationBand"`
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

// Codes reads a list of codes. A single text counts as a list of one, an object of yes and no values
// ({"Natural": true}) as the names marked yes, and anything else as none, so an odd list never costs the
// report.
type Codes []string

func (c *Codes) UnmarshalJSON(data []byte) error {
	*c = nil
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	switch v := decoded.(type) {
	case string:
		if v != "" {
			*c = Codes{v}
		}
	case []any:
		for _, item := range v {
			if code, ok := item.(string); ok {
				*c = append(*c, code)
			}
		}
	case map[string]any:
		for name, on := range v {
			if on == true {
				*c = append(*c, name)
			}
		}
		slices.Sort(*c)
	}
	return nil
}

// Loose is a text, or empty when the value is anything else.
type Loose string

func (l *Loose) UnmarshalJSON(data []byte) error {
	var s string
	if json.Unmarshal(data, &s) != nil {
		s = ""
	}
	*l = Loose(s)
	return nil
}

// Count is a whole number of people. Given is false when the value is missing, negative or not a number.
type Count struct {
	N     int
	Given bool
}

func (c *Count) UnmarshalJSON(data []byte) error {
	*c = Count{}
	var n *int
	if json.Unmarshal(data, &n) == nil && n != nil && *n >= 0 {
		*c = Count{N: *n, Given: true}
	}
	return nil
}

// SubmissionList is one answer. Skipped is how many of its items did not decode.
type SubmissionList struct {
	Items   []Submission
	Skipped int
}

// GetSubmissions fetches every public report in Canada from fromDate to toDate (YYYY-MM-DD). An empty
// toDate asks for all from fromDate on. The API refuses more than 31 days. One item that doesn't decode is
// skipped; an answer that isn't the expected shape is an error.
func (c *Client) GetSubmissions(fromDate, toDate string) (SubmissionList, error) {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return SubmissionList{}, fmt.Errorf("failed to parse base URL: %w", err)
	}
	// /min/en/submissions answered with nothing for the same dates on 2026-12-26: don't use it.
	u.Path = "/min/submissions"
	q := u.Query()
	q.Set("fromdate", fromDate)
	if toDate != "" {
		q.Set("todate", toDate)
	}
	u.RawQuery = q.Encode()

	body, err := c.get(context.Background(), u.String(), maxSubmissionsBytes, "public reports")
	if err != nil {
		return SubmissionList{}, err
	}
	list, err := DecodeSubmissions(body)
	if err != nil {
		c.logger.Error("failed to decode avalanche canada public reports", "error", err)
		return SubmissionList{}, err
	}
	if list.Skipped > 0 {
		// Only the count: an item's text is a stranger's and may hold their name.
		c.logger.Warn("skipped avalanche canada public reports that did not decode", "skipped", list.Skipped)
	}
	return list, nil
}

// DecodeSubmissions reads an answer's {"items": [...]}.
func DecodeSubmissions(body []byte) (SubmissionList, error) {
	var raw struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return SubmissionList{}, fmt.Errorf("failed to decode response: %w", err)
	}
	if raw.Items == nil {
		return SubmissionList{}, fmt.Errorf("response has no items list")
	}
	if len(raw.Items) > maxSubmissions {
		return SubmissionList{}, fmt.Errorf("response has more than %d reports", maxSubmissions)
	}
	list := SubmissionList{Items: make([]Submission, 0, len(raw.Items))}
	for _, item := range raw.Items {
		var s Submission
		if err := json.Unmarshal(item, &s); err != nil {
			list.Skipped++
			continue
		}
		list.Items = append(list.Items, s)
	}
	return list, nil
}
