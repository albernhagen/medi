package videosummary

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
)

// limited counts each request like the real client, in a count that all its copies share.
type limited struct {
	*claude
	counter summary.CallCounter
	now     *time.Time
}

func (l limited) Summarize(ctx context.Context, r summary.Request) (summary.Result, error) {
	if _, err := l.counter.Take(ctx, l.now.UTC().Format(time.DateOnly), 40); err != nil {
		return summary.Result{}, err
	}
	return l.claude.Summarize(ctx, r)
}

// The day's requests are shared, and his next video comes out a few hours after the day's first run. Retries for
// the last video must leave enough for it.
func TestCover_RetriesOnALaterDayLeaveRequestsForTheNextVideo(t *testing.T) {
	ctx := context.Background()
	c, m, tr := &claude{text: "Zebra."}, &memory{m: map[string]Summary{}}, &fakeTranscripts{t: transcript(), found: true}
	now := published.Add(time.Hour)
	own, shared := &summarytest.Counter{}, &summarytest.Counter{}
	with := func(limit int) *Writer {
		return NewWriter(limited{c, summary.CallShare{Own: own, Shared: shared, Max: limit}, &now}, quiet())
	}
	saved := &savedAreas{print: "a"}
	for i := range MaxPerRun {
		saved.places = append(saved.places, Place{County: strings.Repeat("a", i+1), State: "Idaho", Country: "US"})
	}
	cover := func() Report {
		t.Helper()
		svc := NewService(tr, m, with(MaxDailyCalls), func() time.Time { return now })
		svc.RetryLateWith(with(MaxLateRetryCalls))
		r, err := svc.Cover(ctx, saved)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// On the video's own day the whole share is open to second tries.
	if first, second := cover(), cover(); first != (Report{Failed: MaxPerRun}) || second != (Report{Failed: 5, Skipped: 5}) {
		t.Errorf("the video's day = %+v, then %+v", first, second)
	}
	now = published.Add(20 * time.Hour)
	if r := cover(); r != (Report{Failed: MaxLateRetryCalls, Skipped: MaxPerRun - MaxLateRetryCalls}) {
		t.Errorf("the next day, before the next video = %+v", r)
	}
	now = published.Add(23 * time.Hour)
	if r := cover(); r.Failed != 0 {
		t.Errorf("3 hours later = %+v, want no more retries that day", r)
	}
	c.text, tr.t.Video.ID, tr.t.Video.PublishedAt = good, "aaaaaaaaaa2", published.Add(24*time.Hour)
	now = published.Add(25 * time.Hour)
	if r := cover(); r != (Report{Written: MaxPerRun}) {
		t.Errorf("the next video = %+v, want every county written", r)
	}
}

// The schema, the names used for a cut-off answer and the fields parse reads are written apart, and must agree.
func TestAnswerSchema_HoldsTheFieldsThatAreRead(t *testing.T) {
	type object struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Additional *bool                      `json:"additionalProperties"`
	}
	check := func(name string, raw json.RawMessage, fields []string) object {
		t.Helper()
		var o object
		if err := json.Unmarshal(raw, &o); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(o.Required, fields) || !slices.Equal(slices.Sorted(maps.Keys(o.Properties)), slices.Sorted(slices.Values(fields))) || o.Additional == nil || *o.Additional {
			t.Errorf("%s: required %v, properties %v, want %v and nothing else", name, o.Required, slices.Sorted(maps.Keys(o.Properties)), fields)
		}
		return o
	}
	req, err := NewRequest(transcript(), ouray)
	if err != nil {
		t.Fatal(err)
	}
	answer := check("answer", req.Schema, append([]string{"covered"}, textFields...))
	var storms struct {
		Items json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(answer.Properties["storms"], &storms); err != nil {
		t.Fatal(err)
	}
	check("storm", storms.Items, []string{"when", "what"})
	var example map[string]json.RawMessage
	if err := json.Unmarshal([]byte(exampleAnswer), &example); err != nil {
		t.Fatal(err)
	}
	for field := range example {
		if answer.Properties[field] == nil {
			t.Errorf("the prompt's example has %q, and the schema doesn't", field)
		}
	}
	if len(example) != len(answer.Properties) {
		t.Errorf("the example has %d fields, the schema %d", len(example), len(answer.Properties))
	}
}

// Half of the limit must hold an answer with every field at its word limit, so the other half is left for thinking.
func TestNewRequest_LeavesRoomForEveryFieldAtItsLimit(t *testing.T) {
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("Silverton ", n)) }
	storm := Storm{When: words(maxWhenWords), What: words(maxStormWords)}
	full, err := json.Marshal(map[string]any{"covered": true, "takeaway": words(maxTakeawayWords), "storms": slices.Repeat([]Storm{storm}, maxStorms),
		"amounts": words(maxAmountsWords), "dependsOn": words(maxDependsOnWords), "changed": words(maxChangedWords),
		"windAndTemperature": words(maxWindWords), "restOfState": words(maxRestWords)})
	if err != nil {
		t.Fatal(err)
	}
	req, err := NewRequest(transcript(), ouray)
	// English is about 4 characters a token; 2 is far on the safe side for numbers, quotation marks and JSON.
	if tokens := len(full) / 2; err != nil || tokens > req.MaxTokens/2 {
		t.Errorf("a full answer is up to %d tokens, over half of the limit of %d (%v)", tokens, req.MaxTokens, err)
	}
}
