package summarytest

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/summary"
)

// ContractNow is the fixed clock the contract suite starts from: 06:00 in Denver.
var ContractNow = time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)

// ValidAnswer is a model answer that passes the check, with one ride item.
const ValidAnswer = `{"summary": "Low danger near treeline today. Light wind.", ` +
	`"ride": [{"aspects": ["W"], "bands": ["near"], "reason": "Rated Low with no listed problem."}], ` +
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
		second.Conditions = summary.Conditions{Summary: "Second.", Ride: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{"No forecast."}}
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

	t.Run("a dated copy never kept is not found, without an error", func(t *testing.T) {
		store := newStore(t)
		// The latest summary is not a dated copy.
		latest := sampleStored(NewKey(t))
		if err := store.Put(context.Background(), latest); err != nil {
			t.Fatal(err)
		}
		if _, found, err := store.GetDated(context.Background(), latest.ShareKey, "2026-12-27"); err != nil || found {
			t.Errorf("GetDated = found %v, %v; want not found, nil", found, err)
		}
	})

	t.Run("PutDated replaces that date's copy and leaves other dates, other keys and the latest alone", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		latest := sampleStored(NewKey(t))
		if err := store.Put(ctx, latest); err != nil {
			t.Fatal(err)
		}
		first := sampleDated(latest.ShareKey, "2026-12-27")
		nextDay := sampleDated(latest.ShareKey, "2026-12-28")
		nextDay.Conditions.Summary = "The next day."
		otherKey := sampleDated(NewKey(t), "2026-12-27")
		for _, c := range []summary.DatedCopy{first, nextDay, otherKey} {
			if err := store.PutDated(ctx, NewPoint(t), c); err != nil {
				t.Fatal(err)
			}
		}
		for _, c := range []summary.DatedCopy{first, nextDay, otherKey} {
			checkDated(t, store, c)
		}
		second := first
		second.Conditions = summary.Conditions{Summary: "Second.", Ride: []summary.Suggestion{}, Avoid: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{}}
		second.InputHash = "sha256:second"
		second.MadeAt = first.MadeAt.Add(7 * time.Hour)
		if err := store.PutDated(ctx, NewPoint(t), second); err != nil {
			t.Fatal(err)
		}
		for _, c := range []summary.DatedCopy{second, nextDay, otherKey} {
			checkDated(t, store, c)
		}
		got, _, err := store.Get(ctx, latest.ShareKey)
		if err != nil {
			t.Fatal(err)
		}
		checkStored(t, got, latest)
	})

	t.Run("DatedDays lists a point's days with a copy under any share key", func(t *testing.T) {
		store := newStore(t)
		ctx := context.Background()
		at, elsewhere := NewPoint(t), NewPoint(t)
		// The avalanche zone, and so the share key, changed on the 28th, and again during that day.
		for _, date := range []string{"2026-12-27", "2026-12-28", "2026-12-28"} {
			if err := store.PutDated(ctx, at, sampleDated(NewKey(t), date)); err != nil {
				t.Fatal(err)
			}
		}
		if err := store.PutDated(ctx, elsewhere, sampleDated(NewKey(t), "2026-12-29")); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			from, to string
			want     []string
		}{
			{"2026-12-26", "2026-12-29", []string{"2026-12-27", "2026-12-28"}}, {"2026-12-28", "2026-12-29", []string{"2026-12-28"}},
			{"2026-12-26", "2026-12-27", []string{"2026-12-27"}}, {"2026-12-29", "2026-12-29", nil},
		} {
			if days, err := store.DatedDays(ctx, at, c.from, c.to); err != nil || !slices.Equal(days, c.want) {
				t.Errorf("DatedDays %s to %s = %v, %v; want %v", c.from, c.to, days, err, c.want)
			}
		}
		for _, bad := range []string{"", "2026/12/27", "2026-12-32"} {
			if _, err := store.DatedDays(ctx, at, bad, "2026-12-29"); err == nil {
				t.Errorf("DatedDays from %q err = nil", bad)
			}
		}
	})

	t.Run("a share key or date that can't be in a document ID is an error", func(t *testing.T) {
		store := newStore(t)
		for _, c := range BadDatedIDs {
			if _, found, err := store.GetDated(context.Background(), c.Key, c.Date); err == nil || found {
				t.Errorf("GetDated(%.20q, %q) = found %v, %v; want an error", c.Key, c.Date, found, err)
			}
			if err := store.PutDated(context.Background(), NewPoint(t), sampleDated(c.Key, c.Date)); err == nil {
				t.Errorf("PutDated(%.20q, %q) err = nil", c.Key, c.Date)
			}
		}
	})

	t.Run("each new summary is also kept under its own local date", func(t *testing.T) {
		store := newStore(t)
		fake := &Fake{Result: summary.Result{Text: ValidAnswer}}
		svc, clock := newService(store, fake)
		key, at := NewKey(t), NewPoint(t)
		get := func(hash string, calls int, days ...string) summary.DatedCopy {
			t.Helper()
			b := Bundle(key)
			b.Point = at
			expires := ContractNow.Add(72 * time.Hour)
			b.Avalanche.ExpiresAt = &expires
			b.Avalanche.Problems = []summary.Problem{{Rank: 1, Name: "Wind Slab", Locations: []string{"north upper"}}}
			b.Avalanche.DangerRatings[0].Date = days[0]
			b.Hash, b.Days = hash, days
			a, err := svc.Get(context.Background(), b)
			if err != nil || a.Status != summary.StatusNew || len(a.Conditions.Avoid) != 1 {
				t.Fatalf("answer = %+v, %v; want a new summary with one avoid item", a, err)
			}
			if n := len(fake.Requests()); n != calls {
				t.Fatalf("calls = %d, want %d: a dated copy costs none", n, calls)
			}
			return summary.DatedCopy{ShareKey: key, Date: days[0], Conditions: *a.Conditions, InputHash: hash, MadeAt: a.MadeAt}
		}
		get("sha256:morning", 1, "2026-12-27", "2026-12-28", "2026-12-29")
		clock.add(17*time.Hour + 30*time.Minute) // 23:30 in Denver, already 2026-12-28 in UTC
		night := get("sha256:night", 2, "2026-12-27", "2026-12-28", "2026-12-29")
		checkDated(t, store, night)
		if _, found, err := store.GetDated(context.Background(), key, "2026-12-28"); err != nil || found {
			t.Errorf("GetDated of the UTC date = found %v, %v; want not found", found, err)
		}
		clock.add(time.Hour) // 00:30 the next day in Denver
		nextDay := get("sha256:nextday", 3, "2026-12-28", "2026-12-29", "2026-12-30")
		checkDated(t, store, nextDay)
		checkDated(t, store, night)
		if days, err := store.DatedDays(context.Background(), at, "2026-12-26", "2026-12-30"); err != nil || !slices.Equal(days, []string{"2026-12-27", "2026-12-28"}) {
			t.Errorf("DatedDays = %v, %v; want both days", days, err)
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
		get("sha256:first", summary.StatusStored, 1)  // unchanged, however old
		get("sha256:second", summary.StatusStored, 1) // changed but 5 hours old
		clock.add(time.Hour)
		get("sha256:second", summary.StatusNew, 2) // 6 hours old now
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
				clock.add(7 * time.Hour)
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

// NewPoint returns a forecast point no other test uses.
func NewPoint(t *testing.T) summary.Point {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return summary.Point{Latitude: float64(int(binary.BigEndian.Uint32(b)%18000)-9000) / 100,
		Longitude: float64(int(binary.BigEndian.Uint32(b[4:])%36000)-18000) / 100}
}

// BadDatedIDs are share keys and dates every store refuses, one of the two bad in each.
var BadDatedIDs = []struct{ Key, Date string }{
	{"", "2026-12-27"}, {"a/b", "2026-12-27"}, {"..", "2026-12-27"},
	{strings.Repeat("k", 1495), "2026-12-27"}, // a document ID alone, too long with the date
	{"sk1-a", ""}, {"sk1-a", "2026/12/27"}, {"sk1-a", "2026-12-32"}, {"sk1-a", "2026-12-27T06:00:00Z"},
}

func sampleDated(key, date string) summary.DatedCopy {
	s := sampleStored(key)
	s.Conditions.Avoid = []summary.Suggestion{{Title: "Wind Slab", Places: []summary.Place{{Aspects: []string{"N"}, Bands: []string{"above"}}}, Reason: "Size 1."}}
	return summary.DatedCopy{ShareKey: key, Date: date, Conditions: s.Conditions, InputHash: s.InputHash, MadeAt: s.MadeAt}
}

// checkDated reads want's key and date back and compares every field.
func checkDated(t *testing.T, store summary.Store, want summary.DatedCopy) {
	t.Helper()
	got, found, err := store.GetDated(context.Background(), want.ShareKey, want.Date)
	if err != nil || !found {
		t.Fatalf("GetDated(%s) = found %v, %v", want.Date, found, err)
	}
	if got.ShareKey != want.ShareKey || got.Date != want.Date || got.InputHash != want.InputHash ||
		!got.MadeAt.Equal(want.MadeAt) || !reflect.DeepEqual(got.Conditions, want.Conditions) {
		t.Errorf("dated copy = %+v, want %+v", got, want)
	}
}

func sampleStored(key string) summary.Stored {
	published := ContractNow.Add(-time.Hour)
	expires := ContractNow.Add(10 * time.Hour)
	return summary.Stored{
		ShareKey: key,
		Conditions: summary.Conditions{
			Summary: "Low danger near treeline today.",
			Ride:    []summary.Suggestion{{Places: []summary.Place{{Aspects: []string{"W"}, Bands: []string{"near"}}}, Reason: "Rated Low."}},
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
