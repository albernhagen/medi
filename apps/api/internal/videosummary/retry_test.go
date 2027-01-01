package videosummary

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/summary"
)

// counties gives each request's answer by its county, and keeps the order the counties were asked in.
func counties(c *claude, answers map[string]string) *[]string {
	asked := &[]string{}
	c.answer = func(r summary.Request) string {
		_, rest, _ := strings.Cut(r.Prompt, `"county":"`)
		county, _, _ := strings.Cut(rest, `"`)
		*asked = append(*asked, county)
		return answers[county]
	}
	return asked
}

// MEDI-980: a county refused twice was never asked about again for that video.
func TestCover_ARefusedCountyIsAskedAgainEvery3HoursUntilANewerVideo(t *testing.T) {
	ctx := context.Background()
	svc, c, m, tr, now := setup("")
	answers := map[string]string{"Ouray County": "Zebra.", "Mineral County": good}
	asked := counties(c, answers)
	saved := &savedAreas{print: "a", places: []Place{ouray, mineral}}
	// run is one hourly run: a new process, with no memory of the last.
	run := func(after time.Duration) (Report, int) {
		t.Helper()
		*now = now.Add(after)
		*asked = nil
		svc = NewService(tr, m, svc.writer, func() time.Time { return *now })
		r, err := svc.Cover(ctx, saved)
		if err != nil {
			t.Fatal(err)
		}
		return r, len(*asked)
	}
	for i, step := range []struct {
		after time.Duration
		want  Report
		asked int
	}{
		{0, Report{Written: 1, Failed: 1}, 2},
		{time.Hour, Report{Stored: 1, Failed: 1}, 1},
		{time.Hour, Report{Stored: 2}, 0},
		{time.Hour, Report{Unchanged: true}, 0},
		{time.Hour - time.Second, Report{Unchanged: true}, 0},
		{time.Second, Report{Stored: 1, Failed: 1}, 1}, // 3 hours after the second try
		{time.Hour, Report{Unchanged: true}, 0},
		{2*time.Hour - time.Second, Report{Unchanged: true}, 0},
		{time.Second, Report{Stored: 1, Failed: 1}, 1},
	} {
		if r, n := run(step.after); r != step.want || n != step.asked {
			t.Errorf("step %d = %+v with %d requests; want %+v with %d", i, r, n, step.want, step.asked)
		}
	}
	if saved.lookups != 5 {
		t.Errorf("the places were looked up %d times, want only in the 5 runs with something to do", saved.lookups)
	}

	answers["Ouray County"] = good
	if r, n := run(3 * time.Hour); r != (Report{Written: 1, Stored: 1}) || n != 1 {
		t.Errorf("a good answer at last = %+v with %d requests", r, n)
	}
	if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.empty() || s.Failures != 0 {
		t.Errorf("stored = %+v", s)
	}
	if r, n := run(3 * time.Hour); !r.Unchanged || n != 0 {
		t.Errorf("after it = %+v with %d requests", r, n)
	}
}

func TestCover_ANewerVideoEndsTheRetriesOfTheLastOne(t *testing.T) {
	ctx := context.Background()
	svc, c, m, tr, now := setup(good)
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: ouray, Format: CurrentFormat, Failures: 2, MadeAt: now.Add(-4 * time.Hour)})
	tr.t.Video.ID = "aaaaaaaaaa2"
	if r, err := svc.Cover(ctx, &savedAreas{print: "a", places: []Place{ouray}}); err != nil || r != (Report{Written: 1}) || c.calls != 1 {
		t.Errorf("Cover = %+v, %v, %d calls", r, err, c.calls)
	}
	if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.Failures != 2 {
		t.Errorf("the older video's county was asked about again: %+v", s)
	}
}

func TestCover_AsksForUntriedCountiesFirstThenTheLongestWaiting(t *testing.T) {
	ctx := context.Background()
	svc, c, m, _, now := setup("")
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: ouray, Format: CurrentFormat, Failures: 2, MadeAt: now.Add(-4 * time.Hour)})
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: mineral, Format: CurrentFormat, Failures: 1, MadeAt: now.Add(-time.Hour)})
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: idaho, Format: CurrentFormat, Failures: 3, MadeAt: now.Add(-5 * time.Hour)})
	asked := counties(c, map[string]string{"Ouray County": good, "Mineral County": good, "Blaine County": good, "San Juan County": good, "Summit County": good})
	saved := &savedAreas{print: "a", places: []Place{mineral, ouray, idaho, sanJuan, summit}}
	if r, err := svc.Cover(ctx, saved); err != nil || r != (Report{Written: 5}) {
		t.Fatalf("Cover = %+v, %v", r, err)
	}
	if want := []string{"San Juan County", "Summit County", "Blaine County", "Ouray County", "Mineral County"}; !slices.Equal(*asked, want) {
		t.Errorf("asked in the order %v, want %v", *asked, want)
	}
}

func TestCover_PastTheRunsLimitOnlyRefusedCountiesWait(t *testing.T) {
	ctx := context.Background()
	svc, _, m, _, now := setup(good)
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: ouray, Format: CurrentFormat, Failures: 2, MadeAt: now.Add(-4 * time.Hour)})
	saved := &savedAreas{print: "a", places: []Place{ouray}}
	for i := range MaxPerRun {
		saved.places = append(saved.places, Place{County: strings.Repeat("a", i+1), State: "Idaho", Country: "US"})
	}
	if r, err := svc.Cover(ctx, saved); err != nil || r != (Report{Written: MaxPerRun, Skipped: 1}) {
		t.Errorf("Cover = %+v, %v", r, err)
	}
	if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.Failures != 2 {
		t.Errorf("the refused county took an untried one's place: %+v", s)
	}
}

func TestGet_NeverAsksAgainAboutACountyRefusedTwice(t *testing.T) {
	ctx := context.Background()
	svc, c, m, _, now := setup(good)
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: ouray, Format: CurrentFormat, Failures: 2, MadeAt: now.Add(-4 * time.Hour)})
	if got, err := svc.Get(ctx, ouray); got.Found() || err != nil || c.calls != 0 {
		t.Errorf("Get = %+v, %v, %d calls; want the job to ask", got, err, c.calls)
	}
}
