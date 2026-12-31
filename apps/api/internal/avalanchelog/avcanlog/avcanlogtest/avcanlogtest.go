// Package avcanlogtest is made-up public reports in both of Avalanche Canada's shapes (MEDI-690). The tests, the
// made-up-data stack's stand-in for api.avalanche.ca (cmd/mockproviders) and cmd/mockseed use it. No product
// command may import it: the product has no made-up data in it (ADR-0285), and TestNoProductCommandHoldsTheSamples
// checks that.
package avcanlogtest

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/providers/avcan"
)

//go:embed testdata/*.json
var samples embed.FS

// SampleDay is the day the samples count as today. Answer moves every date by the days since then.
var SampleDay = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

// Answer is the body GET /min/submissions would answer with: the samples dated from one day to another, both
// included, as if they had been posted in the last weeks before now. An empty toDate has no end.
func Answer(now time.Time, fromDate, toDate string) ([]byte, error) {
	days := int(now.UTC().Truncate(24*time.Hour).Sub(SampleDay).Hours() / 24)
	items := []map[string]any{}
	for _, file := range []string{"current_shape.json", "older_shape.json"} {
		body, err := samples.ReadFile("testdata/" + file)
		if err != nil {
			return nil, err
		}
		var list struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, item := range list.Items {
			move(item, days)
			avalanches, _ := item["avalanches"].([]any)
			for _, a := range avalanches {
				if fields, ok := a.(map[string]any); ok {
					move(fields, days)
				}
			}
			typed, _ := item["date"].(string)
			older, _ := item["datetime"].(string)
			date, _, _ := strings.Cut(typed+older, "T")
			if date >= fromDate && (toDate == "" || date <= toDate) {
				items = append(items, item)
			}
		}
	}
	return json.Marshal(map[string]any{"items": items})
}

// move adds days to the dates of a report or an avalanche, and keeps their times of day.
func move(fields map[string]any, days int) {
	for _, name := range []string{"date", "datetime", "submissionDatetime"} {
		value, _ := fields[name].(string)
		date, clock, hasClock := strings.Cut(value, "T")
		d, err := time.Parse(time.DateOnly, date)
		if err != nil {
			continue
		}
		moved := d.AddDate(0, 0, days).Format(time.DateOnly)
		if hasClock {
			moved += "T" + clock
		}
		fields[name] = moved
	}
}

// Samples is Answer behind the adapter's port. It never calls a host.
type Samples struct{ Now func() time.Time }

var _ avcanlog.Client = Samples{}

// GetSubmissions returns the samples dated from one day to another. An empty toDate has no end.
func (s Samples) GetSubmissions(fromDate, toDate string) (avcan.SubmissionList, error) {
	body, err := Answer(s.Now(), fromDate, toDate)
	if err != nil {
		return avcan.SubmissionList{}, err
	}
	return avcan.DecodeSubmissions(body)
}
