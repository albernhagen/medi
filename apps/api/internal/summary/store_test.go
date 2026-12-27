package summary_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
)

func TestStoreContract_InMemoryFake(t *testing.T) {
	summarytest.StoreContract(t, func(*testing.T) summary.Store { return &summarytest.Store{} })
}

func newTestService(store summary.Store, fake *summarytest.Fake, now *time.Time) *summary.Service {
	clock := func() time.Time { return *now }
	return summary.NewService(store, summary.NewWriter(fake, clock), clock, 0)
}

func TestServiceGet_GivenNoShareKey_ThenAnErrorWithoutACall(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	now := summarytest.ContractNow
	svc := newTestService(&summarytest.Store{}, fake, &now)
	for _, b := range []*summary.Bundle{nil, summarytest.Bundle("")} {
		if _, err := svc.Get(context.Background(), b); !errors.Is(err, summary.ErrNoShareKey) {
			t.Errorf("err = %v, want ErrNoShareKey", err)
		}
	}
	if n := len(fake.Requests()); n != 0 {
		t.Errorf("calls = %d, want 0", n)
	}
}

func TestServiceGet_GivenTheStoreCannotBeRead_ThenAnErrorWithoutACall(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	now := summarytest.ContractNow
	svc := newTestService(&summarytest.Store{Err: errors.New("firestore answered 503")}, fake, &now)
	if _, err := svc.Get(context.Background(), summarytest.Bundle("sk1-a")); err == nil {
		t.Error("err = nil, want the store's error")
	}
	if n := len(fake.Requests()); n != 0 {
		t.Errorf("calls = %d, want 0: without the store Medi can't tell whether a call is needed", n)
	}
}

// failingPut reads like a store but refuses every write.
type failingPut struct{ summarytest.Store }

func (*failingPut) Put(context.Context, summary.Stored) error {
	return errors.New("firestore answered 503")
}

func TestServiceGet_GivenTheStoreRefusesTheWrite_ThenTheNewSummaryWithErrNotStored(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	now := summarytest.ContractNow
	svc := newTestService(&failingPut{}, fake, &now)
	a, err := svc.Get(context.Background(), summarytest.Bundle("sk1-a"))
	if !errors.Is(err, summary.ErrNotStored) {
		t.Errorf("err = %v, want ErrNotStored", err)
	}
	if a.Status != summary.StatusNew || a.Conditions == nil || !a.MadeAt.Equal(now) {
		t.Errorf("answer = %+v, want the new summary", a)
	}
}

func TestServiceGet_GivenNothingStoredAndTheCapIsReached_ThenNoneWithTheCause(t *testing.T) {
	fake := &summarytest.Fake{Err: summary.ErrLimitReached}
	now := summarytest.ContractNow
	store := &summarytest.Store{}
	a, err := newTestService(store, fake, &now).Get(context.Background(), summarytest.Bundle("sk1-a"))
	if err != nil || a.Status != summary.StatusNone || a.Conditions != nil || !errors.Is(a.Cause, summary.ErrLimitReached) {
		t.Errorf("answer = %+v, %v; want none with ErrLimitReached", a, err)
	}
	if store.Puts() != 0 {
		t.Errorf("puts = %d, want 0", store.Puts())
	}
}

func TestServiceGet_GivenAStoredSummary_ThenTheSafetyCheckRunsAgainOnTodaysRatings(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	now := summarytest.ContractNow
	svc := newTestService(&summarytest.Store{}, fake, &now)
	if _, err := svc.Get(context.Background(), summarytest.Bundle("sk1-a")); err != nil {
		t.Fatal(err)
	}
	// Same forecast, new bundle: a listed problem now covers W near treeline. The stored summary is
	// served (inside the minimum age) without its W near ride suggestion.
	b := summarytest.Bundle("sk1-a")
	b.Hash = "sha256:problem"
	b.Avalanche.Problems = []summary.Problem{{Rank: 1, Name: "Wind Slab", Locations: []string{"west middle"}}}
	a, err := svc.Get(context.Background(), b)
	if err != nil || a.Status != summary.StatusStored {
		t.Fatalf("answer = %+v, %v; want stored", a, err)
	}
	if len(a.Conditions.Ride) != 0 || len(a.Conditions.Avoid) != 1 {
		t.Errorf("conditions = %+v, want no ride and the one avoid item", a.Conditions)
	}
	if n := len(fake.Requests()); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

func TestServiceGet_GivenTheContextEndsWhileWaitingForTheKey_ThenItsError(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	blocking := summarizerFunc(func(ctx context.Context, _ summary.Request) (summary.Result, error) {
		close(started)
		<-release
		return summary.Result{}, summary.ErrUnavailable
	})
	now := summarytest.ContractNow
	clock := func() time.Time { return now }
	svc := summary.NewService(&summarytest.Store{}, summary.NewWriter(blocking, clock), clock, 0)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = svc.Get(context.Background(), summarytest.Bundle("sk1-a"))
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := svc.Get(ctx, summarytest.Bundle("sk1-a")); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	close(release)
	<-done
}

type summarizerFunc func(context.Context, summary.Request) (summary.Result, error)

func (f summarizerFunc) Summarize(ctx context.Context, r summary.Request) (summary.Result, error) {
	return f(ctx, r)
}

func TestForecastOf_GivenTheSameForecastInAnotherZone_ThenNotEqual(t *testing.T) {
	a := summarytest.Bundle("sk1-a")
	b := summarytest.Bundle("sk1-a")
	b.Avalanche.ZoneID = "18"
	if summary.ForecastOf(a).Equal(summary.ForecastOf(b)) {
		t.Error("refs for different zones are equal")
	}
	if !summary.ForecastOf(a).Equal(summary.ForecastOf(summarytest.Bundle("sk1-b"))) {
		t.Error("refs for the same forecast differ")
	}
}

func TestServiceGet_GivenAnExpiredForecastAndNothingStored_ThenOutOfDateWithoutACall(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	b := summarytest.Bundle("sk1-a")
	now := *b.Avalanche.ExpiresAt
	store := &summarytest.Store{}
	svc := newTestService(store, fake, &now)
	for range 2 {
		a, err := svc.Get(context.Background(), b)
		if err != nil || a.Status != summary.StatusOutOfDate || a.Conditions != nil {
			t.Fatalf("answer = %+v, %v; want out of date", a, err)
		}
	}
	if n := len(fake.Requests()); n != 0 || store.Puts() != 0 {
		t.Errorf("calls = %d, puts = %d; want none: the summary would be out of date at once", n, store.Puts())
	}
}

// Where no avalanche forecast exists, the summary covers the weather only and has no ride items.
func TestServiceGet_GivenNoAvalancheForecast_ThenOneSummaryWithoutRidesIsReused(t *testing.T) {
	fake := &summarytest.Fake{Result: summary.Result{Text: summarytest.ValidAnswer}}
	now := summarytest.ContractNow
	svc := newTestService(&summarytest.Store{}, fake, &now)
	b := summarytest.Bundle("sk1-a")
	b.Avalanche = summary.AvalancheSection{Missing: summary.MissingNoZone}
	for _, want := range []summary.Status{summary.StatusNew, summary.StatusStored} {
		a, err := svc.Get(context.Background(), b)
		if err != nil || a.Status != want || a.Conditions == nil || len(a.Conditions.Ride) != 0 {
			t.Fatalf("answer = %+v, %v; want %s without ride items", a, err, want)
		}
	}
	if n := len(fake.Requests()); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

// storedFor puts one summary for b in a new store, made at madeAt.
func storedFor(t *testing.T, b *summary.Bundle, madeAt time.Time) *summarytest.Store {
	t.Helper()
	c, err := summary.ParseConditions(summarytest.ValidAnswer)
	if err != nil {
		t.Fatal(err)
	}
	store := &summarytest.Store{}
	err = store.Put(context.Background(), summary.Stored{
		ShareKey: b.ShareKey, Conditions: c, InputHash: b.Hash, MadeAt: madeAt, Forecast: summary.ForecastOf(b),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestLatest_GivenAStoredSummaryForTheSameForecast_ThenItIsFound(t *testing.T) {
	b := summarytest.Bundle("sk1-a")
	now := summarytest.ContractNow
	store := storedFor(t, b, now.Add(-2*time.Hour))
	c, madeAt, found, err := summary.Latest(context.Background(), store, b, now, 24*time.Hour)
	if err != nil || !found || c.Summary == "" || !madeAt.Equal(now.Add(-2*time.Hour)) {
		t.Fatalf("got %+v, %v, %v, %v; want the stored summary", c, madeAt, found, err)
	}
	if store.Puts() != 1 {
		t.Errorf("puts = %d, want only the setup's one", store.Puts())
	}
}

func TestLatest_GivenNoUsableSummary_ThenNotFound(t *testing.T) {
	now := summarytest.ContractNow
	b := summarytest.Bundle("sk1-a")
	tests := map[string]struct {
		store summary.Store
		b     *summary.Bundle
		now   time.Time
	}{
		"nothing stored": {store: &summarytest.Store{}, b: b, now: now},
		"too old":        {store: storedFor(t, b, now.Add(-24*time.Hour)), b: b, now: now},
		"forecast replaced": {store: storedFor(t, b, now.Add(-time.Hour)), b: func() *summary.Bundle {
			nb := summarytest.Bundle("sk1-a")
			later := nb.Avalanche.PublishedAt.Add(time.Hour)
			nb.Avalanche.PublishedAt = &later
			return nb
		}(), now: now},
		"forecast expired": {store: storedFor(t, b, b.Avalanche.ExpiresAt.Add(-time.Hour)), b: b, now: *b.Avalanche.ExpiresAt},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, _, found, err := summary.Latest(context.Background(), tc.store, tc.b, tc.now, 24*time.Hour)
			if err != nil || found {
				t.Fatalf("found = %v, err = %v; want not found and no error", found, err)
			}
		})
	}
}

func TestLatest_GivenTheStoreFailsOrNoShareKey_ThenAnError(t *testing.T) {
	now := summarytest.ContractNow
	if _, _, _, err := summary.Latest(context.Background(), &summarytest.Store{}, summarytest.Bundle(""), now, time.Hour); !errors.Is(err, summary.ErrNoShareKey) {
		t.Errorf("err = %v, want ErrNoShareKey", err)
	}
	bad := &summarytest.Store{Err: errors.New("firestore answered 503")}
	if _, _, _, err := summary.Latest(context.Background(), bad, summarytest.Bundle("sk1-a"), now, time.Hour); err == nil {
		t.Error("err = nil, want the store's error")
	}
}
