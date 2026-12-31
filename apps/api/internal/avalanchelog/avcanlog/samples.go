package avcanlog

import (
	"embed"
	"fmt"
	"strings"
	"time"

	"medi/internal/providers/avcan"
)

// samples is not in a testdata folder because .dockerignore keeps those out of the image, which needs them
// for the local stack.
//
//go:embed samples/*.json
var samples embed.FS

// SampleDay is the day the samples count as today. Samples moves every date by the days since then.
var SampleDay = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

// Samples answers from the samples folder, in both of Avalanche Canada's shapes, as if they had been
// posted in the last weeks before Now. It never calls a host.
type Samples struct{ Now func() time.Time }

var _ Client = Samples{}

// GetSubmissions returns the samples dated from one day to another. An empty toDate has no end.
func (s Samples) GetSubmissions(fromDate, toDate string) (avcan.SubmissionList, error) {
	days := int(s.Now().UTC().Truncate(24*time.Hour).Sub(SampleDay).Hours() / 24)
	out := avcan.SubmissionList{Items: []avcan.Submission{}}
	for _, file := range []string{"current_shape.json", "older_shape.json"} {
		body, err := samples.ReadFile("samples/" + file)
		if err != nil {
			return avcan.SubmissionList{}, err
		}
		list, err := avcan.DecodeSubmissions(body)
		if err != nil {
			return avcan.SubmissionList{}, fmt.Errorf("%s: %w", file, err)
		}
		for _, sub := range list.Items {
			sub.Date = moved(sub.Date, days)
			sub.Datetime = avcan.Text(moved(string(sub.Datetime), days))
			sub.SubmissionDatetime = avcan.Text(moved(string(sub.SubmissionDatetime), days))
			date, _, _ := strings.Cut(sub.Date+string(sub.Datetime), "T")
			if date >= fromDate && (toDate == "" || date <= toDate) {
				out.Items = append(out.Items, sub)
			}
		}
	}
	return out, nil
}

// moved adds days to a date, or to an instant and keeps its time of day.
func moved(value string, days int) string {
	date, clock, hasClock := strings.Cut(value, "T")
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return value
	}
	date = d.AddDate(0, 0, days).Format(time.DateOnly)
	if hasClock {
		return date + "T" + clock
	}
	return date
}
