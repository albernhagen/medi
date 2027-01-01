// Package caiclogtest is made-up avalanches and field reports in the shape of CAIC's feeds (MEDI-691, MEDI-763). The tests and the
// made-up-data stack's stand-in for api.avalanche.state.co.us (cmd/mockproviders) use it. No product command
// may import it (ADR-0285); TestNoProductCommandHoldsTheSamples checks that. The records have the real feed's
// field names and codes. Never add a real one: this repository is public.
package caiclogtest

import (
	"embed"
	"encoding/json"
	"time"
)

//go:embed testdata
var samples embed.FS

// SampleDay is the day the samples count as today. Answer moves every date by the days since then.
var SampleDay = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

// Answer is the first page of the feed, newest first: two usable avalanches of the last three days near
// Berthoud Pass, and one each dated too far ahead, without coordinates and not approved.
func Answer(now time.Time) ([]byte, error) { return moved("testdata/observations.json", now) }

// Reports is the first page of the field reports, newest first: three usable ones of the last four days near
// Berthoud Pass, and one each dated too far ahead, not approved and without coordinates. The newest usable one is
// the report of an avalanche in Answer. Each has the private fields of the real feed, with made-up values.
func Reports(now time.Time) ([]byte, error) { return moved("testdata/reports.json", now) }

// moved reads a file and moves every date by the days since SampleDay.
func moved(file string, now time.Time) ([]byte, error) {
	body, err := samples.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var items []map[string]any
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, err
	}
	days := int(now.UTC().Truncate(24*time.Hour).Sub(SampleDay).Hours() / 24)
	for _, item := range items {
		text, _ := item["observed_at"].(string)
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return nil, err
		}
		item["observed_at"] = at.AddDate(0, 0, days).Format(time.RFC3339)
	}
	return json.Marshal(items)
}
