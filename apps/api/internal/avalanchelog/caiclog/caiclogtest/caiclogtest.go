// Package caiclogtest is invented avalanches in the shape of CAIC's answer (MEDI-691). The tests and the
// made-up-data stack's stand-in for api.avalanche.state.co.us (cmd/mockproviders) use it. No product command
// may import it (ADR-0285): TestNoProductCommandHoldsTheSamples in avcanlogtest checks that.
package caiclogtest

import (
	_ "embed"
	"encoding/json"
	"time"
)

//go:embed testdata/observations.json
var observations []byte

// SampleDay is the day the samples count as today. Answer moves every date by the days since then.
var SampleDay = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

// Answer is the body of one page, newest first, as if the avalanches had been seen in the weeks before now.
func Answer(now time.Time, page, per int) ([]byte, error) {
	var items []map[string]any
	if err := json.Unmarshal(observations, &items); err != nil {
		return nil, err
	}
	days := int(now.UTC().Truncate(24*time.Hour).Sub(SampleDay).Hours() / 24)
	for _, item := range items {
		at, err := time.Parse(time.RFC3339, item["observed_at"].(string))
		if err != nil {
			return nil, err
		}
		item["observed_at"] = at.AddDate(0, 0, days).Format(time.RFC3339)
	}
	from := min((max(page, 1)-1)*per, len(items))
	return json.Marshal(items[from:min(from+per, len(items))])
}
