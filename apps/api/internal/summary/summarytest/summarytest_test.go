package summarytest

import (
	"context"
	"errors"
	"testing"

	"medi/internal/summary"
)

func TestFakeReturnsItsResultAndRecordsRequests(t *testing.T) {
	f := &Fake{Result: summary.Result{Text: "Fresh snow up high.", InputTokens: 10, OutputTokens: 5}}
	got, err := f.Summarize(context.Background(), summary.Request{System: "s", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if got != f.Result {
		t.Errorf("Result = %+v, want %+v", got, f.Result)
	}
	reqs := f.Requests()
	if len(reqs) != 1 || reqs[0].Prompt != "p" || reqs[0].System != "s" {
		t.Errorf("Requests = %+v", reqs)
	}
}

func TestCounterStopsAtTheLimitPerDay(t *testing.T) {
	c := &Counter{}
	ctx := context.Background()
	for want := 1; want <= 2; want++ {
		if n, err := c.Take(ctx, "2026-12-27", 2); err != nil || n != want {
			t.Fatalf("Take = %d, %v; want %d, nil", n, err, want)
		}
	}
	if n, err := c.Take(ctx, "2026-12-27", 2); !errors.Is(err, summary.ErrLimitReached) || n != 2 {
		t.Errorf("at the limit: Take = %d, %v; want 2, ErrLimitReached", n, err)
	}
	if n, err := c.Take(ctx, "2026-12-28", 2); err != nil || n != 1 {
		t.Errorf("next day: Take = %d, %v; want 1, nil", n, err)
	}
}

func TestCounterReturnsItsErrorAndCountsNothing(t *testing.T) {
	boom := errors.New("firestore down")
	c := &Counter{Err: boom}
	if _, err := c.Take(context.Background(), "2026-12-27", 2); !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
	if n := c.Count("2026-12-27"); n != 0 {
		t.Errorf("count = %d, want 0", n)
	}
}

func TestFakeReturnsItsError(t *testing.T) {
	f := &Fake{Err: summary.ErrNotConfigured}
	if _, err := f.Summarize(context.Background(), summary.Request{}); !errors.Is(err, summary.ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}

func TestCallShareStopsAtItsOwnCapAndAtTheSharedOne(t *testing.T) {
	own, shared := &Counter{}, &Counter{}
	calls := summary.CallShare{Own: own, Shared: shared, Max: 15}
	for range 15 {
		if _, err := calls.Take(context.Background(), "2026-12-30", 40); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := calls.Take(context.Background(), "2026-12-30", 40); !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("past the own cap: %v", err)
	}
	if n, err := shared.Take(context.Background(), "2026-12-30", 40); err != nil || n != 16 {
		t.Errorf("shared count = %d, %v; want every call counted", n, err)
	}
	full := summary.CallShare{Own: &Counter{}, Shared: shared, Max: 15}
	if _, err := full.Take(context.Background(), "2026-12-30", 16); !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("shared cap: %v", err)
	}
}
