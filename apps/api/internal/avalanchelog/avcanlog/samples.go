package avcanlog

import (
	_ "embed"
	"fmt"
	"strings"
	"time"

	"medi/internal/providers/avcan"
)

// Two answers in Avalanche Canada's two shapes, with invented reports and people.
var (
	//go:embed testdata/current.json
	currentSample []byte
	//go:embed testdata/older.json
	olderSample []byte
)

// sampleDay is the newest day in the current sample. The samples move forward so that it is today.
var sampleDay = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

// samples is the Provider for the local stack: the samples, moved to end today, with no
// outside request.
type samples struct{ now func() time.Time }

func (s samples) GetSubmissions(fromDate, toDate string) (avcan.Submissions, error) {
	days := int(s.now().UTC().Truncate(24*time.Hour).Sub(sampleDay).Hours() / 24)
	var out avcan.Submissions
	for _, body := range [][]byte{currentSample, olderSample} {
		got, err := avcan.DecodeSubmissions(body)
		if err != nil {
			return avcan.Submissions{}, fmt.Errorf("avalanche samples: %w", err)
		}
		for _, sub := range got.Items {
			sub.Date = moved(sub.Date, time.DateOnly, days)
			sub.Datetime = avcan.LooseText(moved(string(sub.Datetime), time.RFC3339Nano, days))
			sub.SubmissionDatetime = avcan.Text(moved(string(sub.SubmissionDatetime), time.RFC3339Nano, days))
			day, _, _ := strings.Cut(sub.Date+string(sub.Datetime), "T")
			if day >= fromDate && (toDate == "" || day <= toDate) {
				out.Items = append(out.Items, sub)
			}
		}
	}
	return out, nil
}

// moved is a date or time in the layout some days later; other text stays as it is.
func moved(text, layout string, days int) string {
	t, err := time.Parse(layout, text)
	if err != nil {
		return text
	}
	return t.AddDate(0, 0, days).Format(layout)
}
