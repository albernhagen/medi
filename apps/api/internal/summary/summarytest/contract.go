package summarytest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/summary"
)

// ContractNow is the fixed clock the contract suite starts from: 06:00 in Denver.
var ContractNow = time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)

// ValidAnswer is a model answer that passes the check, with one ride and one avoid item.
const ValidAnswer = `{"summary": "Low danger near treeline today. Light wind.", ` +
	`"ride": [{"aspect": "W", "band": "near", "reason": "Rated Low with no listed problem."}], ` +
	`"avoid": [{"aspect": "N", "band": "above", "reason": "Rated Moderate above treeline."}], ` +
	`"watch": ["Wind later in the day."], "gaps": []}`

// Bundle is a small bundle for key with a current avalanche forecast at ContractNow: published an
// hour before, expiring 10 hours after, Low near and below treeline, Moderate above, no problems.
func Bundle(key string) *summary.Bundle {
	published := ContractNow.Add(-time.Hour)
	expires := ContractNow.Add(10 * time.Hour)
	low := summary.Band{Level: 1, Name: "low", State: "rated"}
	return &summary.Bundle{
		Version:  summary.BundleVersion,
		ShareKey: key,
		Hash:     "sha256:first",
		Region:   summary.RegionUS,
		TimeZone: "America/Denver",
		Days:     []string{"2026-12-27", "2026-12-28", "2026-12-29"},
		Avalanche: summary.AvalancheSection{
			Source: "avalanche.org", CenterID: "CAIC", ZoneID: "17", Kind: "forecast",
			PublishedAt: &published, ExpiresAt: &expires,
			DangerRatings: []summary.DangerDay{{
				Date: "2026-12-27", ValidDay: "current",
				Upper: summary.Band{Level: 2, Name: "moderate", State: "rated"}, Middle: low, Lower: low,
			}},
			Problems: []summary.Problem{},
		},
	}
}

// StoreContract runs the tests every summary.Store must pass, on the store alone and under
// summary.Service. newStore returns the store to test; every test uses share keys no other run
// shares, so a real database can be reused.
func StoreContract(t *testing.T, newStore func(t *testing.T) summary.Store) {
	t.Run("Get of a key never stored finds nothing", func(t *testing.T) {
		_, found, err := newStore(t).Get(context.Background(), NewKey(t))
		if err != nil || found {
			t.Errorf("Get = found %v, %v; want not found, nil", found, err)
		}
	})

	t.Run("Put then Get returns the same summary", func(t *testing.T) {
		store := newStore(t)
		want := sampleStored(NewKey(t))
		if err := store.Put(context.Background(), want); err != nil {
			t.Fatal(err)
		}
		got, found, err := store.Get(context.Background(), want.ShareKey)
		if err != nil || !found {
			t.Fatalf("Get = found %v, %v", found, err)
		}
		checkStored(t, got, want)
	})

	t.Run("Put replaces the stored summary and leaves other keys alone", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		first, other := sampleStored(NewKey(t)), sampleStored(NewKey(t))
		for _, s := range []summary.Stored{first, other} {
			if err := store.Put(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		second := first
		second.Conditions = summary.Conditions{Summary: "Second.", Ride: []summary.Suggestion{}, Avoid: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{"No forecast."}}
		second.InputHash = "sha256:second"
		second.MadeAt = first.MadeAt.Add(4 * time.Hour)
		second.Forecast = summary.ForecastRef{Missing: summary.MissingNoForecast}
		if err := store.Put(ctx, second); err != nil {
			t.Fatal(err)
		}
		got, _, err := store.Get(ctx, first.ShareKey)
		if err != nil {
			t.Fatal(err)
		}
		checkStored(t, got, second)
		got, _, err = store.Get(ctx, other.ShareKey)
		if err != nil {
			t.Fatal(err)
		}
		checkStored(t, got, other)
	})

	t.Run("a key that is not a document ID is an error", func(t *testing.T) {
		store := newStore(t)
		for _, key := range []string{"", "a/b", ".."} {
			if _, _, err := store.Get(context.Background(), key); err == nil {
				t.Errorf("Get(%q) err = nil", key)
			}
			if err := store.Put(context.Background(), sampleStored(key)); err == nil {
				t.Errorf("Put(%q) err = nil", key)
			}
		}
	})

	t.Run("two areas with the same share key at once get one call and the same summary", func(t *testing.T) {
		gate := &gatedSummarizer{started: make(chan struct{}, 2), release: make(chan struct{})}
		svc, _ := newService(newStore(t), gate)
		key := NewKey(t)
		answers := make([]summary.Answer, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range 2 {
			wg.Go(func() { answers[i], errs[i] = svc.Get(context.Background(), Bundle(key)) })
		}
		<-gate.started
		close(gate.release)
		wg.Wait()
		if n := gate.calls.Load(); n != 1 {
			t.Errorf("calls = %d, want 1", n)
		}
		for i := range 2 {
			if errs[i] != nil || answers[i].Conditions == nil {
				t.Fatalf("answer %d = %+v, %v", i, answers[i], errs[i])
			}
		}
		if !reflect.DeepEqual(*answers[0].Conditions, *answers[1].Conditions) || !answers[0].MadeAt.Equal(answers[1].MadeAt) {
			t.Errorf("answers differ: %+v and %+v", answers[0], answers[1])
		}
	})

	t.Run("the input hash and the minimum age decide when to call", func(t *testing.T) {
		fake := &Fake{Result: summary.Result{Text: ValidAnswer}}
		svc, clock := newService(newStore(t), fake)
		key := NewKey(t)
		get := func(hash string, want summary.Status, wantCalls int) {
			t.Helper()
			b := Bundle(key)
			b.Hash = hash
			a, err := svc.Get(context.Background(), b)
			if err != nil || a.Status != want || a.Conditions == nil {
				t.Fatalf("hash %s: answer = %+v, %v; want %s", hash, a, err, want)
			}
			if n := len(fake.Requests()); n != wantCalls {
				t.Fatalf("hash %s: calls = %d, want %d", hash, n, wantCalls)
			}
		}
		get("sha256:first", summary.StatusNew, 1)
		clock.add(5 * time.Hour)
		get("sha256:first", summary.StatusStored, 1) // unchanged, however old
		get("sha256:second", summary.StatusNew, 2)   // changed and older than 3 hours
		clock.add(2 * time.Hour)
		get("sha256:third", summary.StatusStored, 2) // changed but 2 hours old
		clock.add(time.Hour)
		get("sha256:third", summary.StatusNew, 3) // 3 hours old now
	})

	t.Run("when the call fails or the cap refuses it, the stored summary comes back unchanged with its time", func(t *testing.T) {
		for _, cause := range []error{summary.ErrLimitReached, summary.ErrUnavailable, summary.ErrInvalidOutput} {
			t.Run(cause.Error(), func(t *testing.T) {
				store := newStore(t)
				fake := &Fake{Result: summary.Result{Text: ValidAnswer}}
				svc, clock := newService(store, fake)
				key := NewKey(t)
				first, err := svc.Get(context.Background(), Bundle(key))
				if err != nil {
					t.Fatal(err)
				}
				before, _, _ := store.Get(context.Background(), key)
				clock.add(4 * time.Hour)
				fake.Err = cause
				b := Bundle(key)
				b.Hash = "sha256:changed"
				a, err := svc.Get(context.Background(), b)
				if err != nil || a.Status != summary.StatusLast || !errors.Is(a.Cause, cause) {
					t.Fatalf("answer = %+v, %v; want last with %v", a, err, cause)
				}
				if a.Conditions == nil || !reflect.DeepEqual(*a.Conditions, *first.Conditions) || !a.MadeAt.Equal(first.MadeAt) {
					t.Errorf("answer = %+v, want the first summary made at %s", a, first.MadeAt)
				}
				after, _, _ := store.Get(context.Background(), key)
				checkStored(t, after, before)
			})
		}
	})

	t.Run("once the forecast behind the stored summary is replaced or expired, no summary is served", func(t *testing.T) {
		for name, tc := range map[string]struct {
			change func(b *summary.Bundle, clock *testClock)
			calls  int
		}{
			"replaced": {func(b *summary.Bundle, _ *testClock) {
				p := ContractNow.Add(30 * time.Minute)
				b.Avalanche.PublishedAt = &p
			}, 2},
			// The center has not published the next forecast: a call would be wasted.
			"expired": {func(_ *summary.Bundle, clock *testClock) { clock.add(11 * time.Hour) }, 1},
			"gone": {func(b *summary.Bundle, _ *testClock) {
				b.Avalanche = summary.AvalancheSection{Missing: summary.MissingSourceFailed}
			}, 2},
		} {
			t.Run(name, func(t *testing.T) {
				fake := &Fake{Result: summary.Result{Text: ValidAnswer}}
				svc, clock := newService(newStore(t), fake)
				key := NewKey(t)
				if _, err := svc.Get(context.Background(), Bundle(key)); err != nil {
					t.Fatal(err)
				}
				fake.Err = summary.ErrLimitReached
				b := Bundle(key) // same hash, inside the minimum age
				tc.change(b, clock)
				a, err := svc.Get(context.Background(), b)
				if err != nil || a.Status != summary.StatusOutOfDate || a.Conditions != nil || !a.MadeAt.IsZero() {
					t.Errorf("answer = %+v, %v; want out of date with no summary", a, err)
				}
				if n := len(fake.Requests()); n != tc.calls {
					t.Errorf("calls = %d, want %d", n, tc.calls)
				}
			})
		}
	})
}

// NewKey returns a share key no other run shares.
func NewKey(t *testing.T) string {
	t.Helper()
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "sk1-test-" + hex.EncodeToString(b)
}

func sampleStored(key string) summary.Stored {
	published := ContractNow.Add(-time.Hour)
	expires := ContractNow.Add(10 * time.Hour)
	return summary.Stored{
		ShareKey: key,
		Conditions: summary.Conditions{
			Summary: "Low danger near treeline today.",
			Ride:    []summary.Suggestion{{Aspect: "W", Band: "near", Reason: "Rated Low."}},
			Avoid:   []summary.Suggestion{{Aspect: "N", Band: "above", Reason: "Rated Moderate."}},
			Watch:   []string{"Wind later."},
			Gaps:    []string{},
		},
		InputHash: "sha256:first",
		MadeAt:    ContractNow,
		Forecast: summary.ForecastRef{
			Source: "avalanche.org", CenterID: "CAIC", ZoneID: "17", Kind: "forecast",
			PublishedAt: &published, ExpiresAt: &expires,
		},
	}
}

func checkStored(t *testing.T, got, want summary.Stored) {
	t.Helper()
	if got.ShareKey != want.ShareKey || got.InputHash != want.InputHash || !got.MadeAt.Equal(want.MadeAt) ||
		!got.Forecast.Equal(want.Forecast) || !reflect.DeepEqual(got.Conditions, want.Conditions) {
		t.Errorf("stored = %+v, want %+v", got, want)
	}
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newService(store summary.Store, s summary.Summarizer) (*summary.Service, *testClock) {
	clock := &testClock{t: ContractNow}
	return summary.NewService(store, summary.NewWriter(s, clock.now), clock.now, summary.DefaultMinAge), clock
}

// gatedSummarizer holds every call until release is closed, and counts them.
type gatedSummarizer struct {
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
}

func (g *gatedSummarizer) Summarize(ctx context.Context, _ summary.Request) (summary.Result, error) {
	g.calls.Add(1)
	g.started <- struct{}{}
	select {
	case <-g.release:
	case <-ctx.Done():
		return summary.Result{}, ctx.Err()
	}
	return summary.Result{Text: ValidAnswer}, nil
}
