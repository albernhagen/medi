package videosummary

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/summary"
)

// MEDI-772: Red Mountain Pass had no block in the email of 2026-12-31, while two other Colorado counties
// had one from the same video. Every transcript and answer here is invented.
var (
	ouray   = Place{County: "Ouray County", State: "Colorado", Country: "US"}
	mineral = Place{County: "Mineral County", State: "Colorado", Country: "US"}
	// In another region of the state than the two above, which share the San Juans, and than summit.
	pitkin = Place{County: "Pitkin County", State: "Colorado", Country: "US"}
	idaho  = Place{County: "Blaine County", State: "Idaho", Country: "US"}
)

const (
	// The takeaway holds an amount he never says; the lines are his.
	refusedWithLines = `{"covered": true, "takeaway": "Expect 99 inches of zebra snow.", "amounts": "San Juans: 8 to 14 inches on Jan 1.", "changed": "Slower than the day before."}`
	refusedAlone     = `{"covered": true, "takeaway": "Expect 99 inches of zebra snow."}`
	notCovered       = `{"covered": false}`
)

// inTurn gives the answers one after the other, and the last one from then on. An error is an answer too.
func inTurn(c *claude, answers ...any) *[]summary.Request {
	asked := &[]summary.Request{}
	c.answer = func(r summary.Request) string {
		a := answers[min(len(*asked), len(answers)-1)]
		*asked = append(*asked, r)
		c.err, _ = a.(error)
		text, _ := a.(string)
		return text
	}
	return asked
}

func TestCover_RecoversFromARefusedTakeaway(t *testing.T) {
	lines := Content{Amounts: "San Juans: 8 to 14 inches on Jan 1.", Changed: "Slower than the day before."}
	for name, tc := range map[string]struct {
		answers []any
		want    Content
		report  Report
		wantErr error
	}{
		"the second answer is good":                  {[]any{refusedWithLines, good}, wanted(), Report{Written: 1}, nil},
		"no takeaway at all, then a good one":        {[]any{`{"covered": true}`, good}, wanted(), Report{Written: 1}, nil},
		"both takeaways refused, the lines are kept": {[]any{refusedAlone, refusedWithLines}, lines, Report{Written: 1}, nil},
		"only the first answer had good lines":       {[]any{refusedWithLines, refusedAlone}, lines, Report{Written: 1}, nil},
		"the second answer is no JSON":               {[]any{refusedWithLines, "Sorry."}, lines, Report{Written: 1}, nil},
		"the second answer says not covered":         {[]any{refusedWithLines, notCovered}, lines, Report{Written: 1}, nil},
		"the day's limit stops the second request":   {[]any{refusedWithLines, summary.ErrLimitReached}, lines, Report{Written: 1}, nil},
		"nothing passed":                             {[]any{refusedAlone}, Content{}, Report{Failed: 1}, nil},
		"nothing passed, then not covered":           {[]any{refusedAlone, notCovered}, Content{}, Report{Failed: 1}, nil},
		"nothing passed, then the limit":             {[]any{refusedAlone, summary.ErrLimitReached}, Content{}, Report{Skipped: 1}, summary.ErrLimitReached},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			svc, c, m, tr, _ := setup("")
			asked := inTurn(c, tc.answers...)
			r, err := svc.Cover(ctx, &savedAreas{print: "a", places: []Place{ouray}})
			if r != tc.report || !errors.Is(err, tc.wantErr) || len(*asked) != 2 {
				t.Fatalf("Cover = %+v, %v, %d requests; want %+v, %v, 2", r, err, len(*asked), tc.report, tc.wantErr)
			}
			// The email reads the same, and never an amount he didn't say.
			shown, err := NewReader(tr, m).Get(ctx, ouray)
			switch {
			case err != nil:
				t.Fatal(err)
			case reflect.DeepEqual(tc.want, Content{}):
				if shown.Found() {
					t.Errorf("shown = %+v, want nothing", shown)
				}
				if s := m.m[Key("aaaaaaaaaa1", ouray)]; tc.report.Failed == 1 && s.Failures != 1 {
					t.Errorf("stored = %+v, want one failure counted, so it is asked again", s)
				}
			case !reflect.DeepEqual(shown.Content, tc.want):
				t.Errorf("shown = %+v, want %+v", shown, tc.want)
			}
		})
	}
}

func TestSecondRequest_NamesTheRuleAndNothingElse(t *testing.T) {
	for answer, rule := range map[string]string{
		refusedAlone:                               "an amount that is not in the transcript",
		takeawayOnly(`He says "zebra snow".`):      "a quoted phrase that is not in the transcript",
		takeawayOnly("<b>Zebra 99</b>"):            "markup or a link",
		takeawayOnly(strings.Repeat("zebra ", 31)): "a first sentence over 30 words",
		takeawayOnly(""):                           "no words",
		`{"covered": true, "takeaway": 99}`:        "not the type asked for",
	} {
		svc, c, _, _, _ := setup("")
		asked := inTurn(c, answer, good)
		if got, err := svc.Get(context.Background(), ouray); err != nil || !got.Found() || len(*asked) != 2 {
			t.Fatalf("%s: Get = %+v, %v, %d requests", rule, got, err, len(*asked))
		}
		first, second := (*asked)[0], (*asked)[1]
		note, ok := strings.CutPrefix(second.System, SystemPrompt)
		if first.System != SystemPrompt || !ok || !strings.Contains(note, rule) || second.Prompt != first.Prompt {
			t.Errorf("%s: the second request adds %q", rule, note)
		}
		if strings.Contains(note, "99") || strings.Contains(strings.ToLower(note), "zebra") {
			t.Errorf("%s: the refused text is in the instructions: %q", rule, note)
		}
	}
}

func TestNotCovered(t *testing.T) {
	ctx := context.Background()
	// answers says not covered for Ouray County and is good for every other.
	answers := func(r summary.Request) string {
		if strings.Contains(r.Prompt, "Ouray County") {
			return notCovered
		}
		return good
	}
	for name, places := range map[string][]Place{
		"another county of the state came first": {summit, ouray},
		"another county of the state came later": {ouray, summit},
	} {
		t.Run(name+": asked again next run, then left alone", func(t *testing.T) {
			svc, c, m, _, now := setup("")
			c.answer = answers
			saved := &savedAreas{print: "a", places: places}
			for run, want := range []Report{{Written: 1, Failed: 1}, {Stored: 1, Failed: 1}, {Stored: 2}, {Unchanged: true}} {
				svc = NewService(svc.transcripts, m, svc.writer, func() time.Time { return *now })
				if r, err := svc.Cover(ctx, saved); err != nil || r != want {
					t.Errorf("run %d = %+v, %v; want %+v", run, r, err, want)
				}
			}
			if c.calls != 3 {
				t.Errorf("calls = %d, want 3", c.calls)
			}
		})
		t.Run(name+": a good answer in the next run is shown", func(t *testing.T) {
			svc, c, m, _, now := setup("")
			c.answer = answers
			saved := &savedAreas{print: "a", places: places}
			_, _ = svc.Cover(ctx, saved)
			c.answer, c.text = nil, good
			svc = NewService(svc.transcripts, m, svc.writer, func() time.Time { return *now })
			if r, err := svc.Cover(ctx, saved); err != nil || r != (Report{Written: 1, Stored: 1}) {
				t.Errorf("Cover = %+v, %v", r, err)
			}
			if got, err := svc.Get(ctx, ouray); err != nil || !got.Found() {
				t.Errorf("Get = %+v, %v", got, err)
			}
		})
	}
	// A county gets two tries (ADR-0298), so a failed one must still count when a later answer is doubted.
	type run struct {
		ouray, summit string
		places        []Place
	}
	both := []Place{ouray, summit}
	for name, runs := range map[string][]run{
		"in the run that asked": {{refusedAlone, refusedAlone, both}, {notCovered, good, both}},
		"in a later run":        {{refusedAlone, "", []Place{ouray}}, {notCovered, "", []Place{ouray}}, {good, good, both}},
	} {
		t.Run("doubted "+name+" after a failed try: given up on", func(t *testing.T) {
			svc, c, m, _, now := setup("")
			asked := 0
			cover := func(r run) {
				c.answer = func(q summary.Request) string {
					if strings.Contains(q.Prompt, "Ouray County") {
						asked++
						return r.ouray
					}
					return r.summit
				}
				svc = NewService(svc.transcripts, m, svc.writer, func() time.Time { return *now })
				if _, err := svc.Cover(ctx, &savedAreas{print: "a", places: r.places, missing: 1}); err != nil {
					t.Fatal(err)
				}
			}
			for _, r := range runs {
				cover(r)
			}
			if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.Failures != 2 {
				t.Errorf("stored = %+v, want 2 failures", s)
			}
			cover(run{good, good, both})
			if asked != 3 { // two in the failed try, one not covered
				t.Errorf("Ouray County was asked about %d times, want 3", asked)
			}
		})
	}
	t.Run("believed when only another state, an old format or an empty answer is stored", func(t *testing.T) {
		svc, c, m, _, _ := setup(notCovered)
		_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: idaho, Content: wanted(), Format: CurrentFormat})
		_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: summit, Content: wanted()})
		_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: pitkin, Format: CurrentFormat})
		saved := &savedAreas{print: "a", places: []Place{ouray}}
		if r, err := svc.Cover(ctx, saved); err != nil || r != (Report{Written: 1}) {
			t.Errorf("first = %+v, %v", r, err)
		}
		if r, err := svc.Cover(ctx, saved); err != nil || !r.Unchanged || c.calls != 1 {
			t.Errorf("second = %+v, %v, %d calls", r, err, c.calls)
		}
	})
	t.Run("an opened page doubts it too", func(t *testing.T) {
		svc, _, m, _, _ := setup(notCovered)
		// In the same state, but not the same region, whose summary would show without a request.
		_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: summit, Content: Content{Changed: "Slower."}, Format: CurrentFormat})
		if got, err := svc.Get(ctx, ouray); got.Found() || !errors.Is(err, ErrBadAnswer) {
			t.Errorf("Get = %+v, %v", got, err)
		}
		if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.Failures != 1 {
			t.Errorf("stored = %+v, want one failure counted", s)
		}
	})
}

// logHandler writes the log the test below reads, without each line's time: the time can hold "99".
func logHandler(w io.Writer) slog.Handler {
	return slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		// A logged field named "time" that holds text is not the line's time, so it stays.
		if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
			return slog.Attr{}
		}
		return a
	}})
}

func TestCover_LogsEachCountysOutcomeAndRuleWithoutAnyText(t *testing.T) {
	const quoted = `{"covered": true, "takeaway": "Snow.", "amounts": "He says \"zebra snow\" for Friday."}`
	for name, tc := range map[string]struct {
		answers []any
		stored  *Summary
		want    []string
	}{
		"written": {answers: []any{good}, want: []string{"outcome=written"}},
		"a second try": {answers: []any{refusedWithLines, good},
			want: []string{"outcome=written", "first answer: takeaway: an amount that is not in the transcript"}},
		"a line dropped": {answers: []any{quoted},
			want: []string{`outcome="written, fields dropped"`, "amounts: a quoted phrase that is not in the transcript"}},
		"the takeaway dropped": {answers: []any{refusedWithLines},
			want: []string{`outcome="written, fields dropped"`, "first answer: takeaway: an amount", "; takeaway: an amount"}},
		"the second request failed": {answers: []any{refusedWithLines, summary.ErrLimitReached},
			want: []string{`outcome="written, fields dropped"`, summary.ErrLimitReached.Error()}},
		"refused":     {answers: []any{refusedAlone}, want: []string{"outcome=refused", "takeaway: an amount that is not in the transcript"}},
		"not JSON":    {answers: []any{"Zebra."}, want: []string{"outcome=refused", "not the JSON asked for"}},
		"not covered": {answers: []any{notCovered}, want: []string{`outcome="not covered"`}},
		"doubted": {answers: []any{notCovered}, stored: &Summary{Place: summit, Content: wanted()},
			want: []string{"outcome=refused", "another county in the state has a summary"}},
		"stored before":  {stored: &Summary{Place: ouray, Content: wanted()}, want: []string{`outcome="written before"`}},
		"empty before":   {stored: &Summary{Place: ouray}, want: []string{`outcome="not covered before"`}},
		"refused before": {stored: &Summary{Place: ouray, Failures: maxFailures, MadeAt: published}, want: []string{`outcome="refused before"`}},
	} {
		t.Run(name, func(t *testing.T) {
			var log strings.Builder
			_, c, m, tr, now := setup("")
			inTurn(c, tc.answers...)
			if tc.stored != nil {
				tc.stored.VideoID, tc.stored.Format = "aaaaaaaaaa1", CurrentFormat
				_ = m.Put(context.Background(), *tc.stored)
			}
			svc := NewService(tr, m, NewWriter(always(c), slog.New(logHandler(&log))), func() time.Time { return *now })
			if _, err := svc.Cover(context.Background(), &savedAreas{places: []Place{ouray}}); err != nil {
				t.Fatal(err)
			}
			out := log.String()
			for _, want := range append(tc.want, `county="Ouray County"`, "state=Colorado", "video=aaaaaaaaaa1") {
				if !strings.Contains(out, want) {
					t.Errorf("the log lacks %q: %s", want, out)
				}
			}
			for _, text := range []string{"zebra", "Zebra", "99", "San Juans", "Slower", "coin", "8 to 14"} {
				if strings.Contains(out, text) {
					t.Errorf("the log holds %q: %s", text, out)
				}
			}
		})
	}
}
