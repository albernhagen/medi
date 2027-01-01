package firestoreopenmeteo_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

const doc = "projects/demo-medi/databases/(default)/documents/digestOpenMeteoCalls/"

// fakeFirestore answers the transaction calls with counts in memory, one transaction at a time.
type fakeFirestore struct {
	mu     sync.Mutex
	counts map[string]int
	status int
}

func newTotal(t *testing.T) (*fakeFirestore, *firestoreopenmeteo.Total) {
	t.Helper()
	f := &fakeFirestore{counts: map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreopenmeteo.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body struct {
		Documents []string `json:"documents"`
		Writes    []struct {
			Update struct {
				Name   string `json:"name"`
				Fields struct {
					Count struct {
						IntegerValue string `json:"integerValue"`
					} `json:"count"`
				} `json:"fields"`
			} `json:"update"`
		} `json:"writes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch r.URL.Path[strings.LastIndex(r.URL.Path, ":")+1:] {
	case "beginTransaction":
		_, _ = w.Write([]byte(`{"transaction":"tx"}`))
	case "batchGet":
		name := body.Documents[0]
		entry := map[string]any{"missing": name}
		if n, ok := f.counts[name]; ok {
			entry = map[string]any{"found": map[string]any{"name": name, "fields": map[string]any{
				"count": map[string]any{"integerValue": strconv.Itoa(n)},
			}}}
		}
		_ = json.NewEncoder(w).Encode([]any{entry})
	case "commit":
		for _, wr := range body.Writes {
			n, _ := strconv.Atoi(wr.Update.Fields.Count.IntegerValue)
			f.counts[wr.Update.Name] = n
		}
		_, _ = w.Write([]byte(`{}`))
	case "rollback":
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestSpend_GivenTheDaysTotal_ThenItStopsAtTheLimit(t *testing.T) {
	f, total := newTotal(t)
	ctx := context.Background()
	if err := total.Spend(ctx, "2026-12-27", 1499.2, 1500); err != nil {
		t.Fatal(err)
	}
	if got := f.counts[doc+"2026-12-27"]; got != 1500 {
		t.Fatalf("stored %d, want 1500: a part call counts as a whole one", got)
	}
	err := total.Spend(ctx, "2026-12-27", 1, 1500)
	if !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Fatalf("err %v, want openmeteo.ErrDailyLimit", err)
	}
	if err := total.Spend(ctx, "2026-12-28", 10, 1500); err != nil {
		t.Fatalf("a new day: %v", err)
	}
}

func TestSpend_GivenFirestoreFails_ThenTheBudgetMakesNoCall(t *testing.T) {
	f, total := newTotal(t)
	f.status = http.StatusServiceUnavailable
	clock := func() time.Time { return time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC) }
	budget := openmeteo.NewDailyBudget(1500, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(total)
	err := budget.Spend(10)
	if err == nil || errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Fatalf("err %v, want a failure that is not the cap", err)
	}
	f.status = 0
	// Two runs, each starting at 0 in memory, share the day's total.
	if err := budget.Spend(1000); err != nil {
		t.Fatal(err)
	}
	next := openmeteo.NewDailyBudget(1500, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(total)
	if err := next.Spend(600); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Fatalf("second run: err %v, want openmeteo.ErrDailyLimit", err)
	}
}

func TestNewAPI_GivenARestart_ThenTheDaysCountIsKeptInItsOwnCollectionAndStopsAt8000(t *testing.T) {
	f := &fakeFirestore{counts: map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC) }
	before := openmeteo.NewDailyBudget(8000, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(firestoreopenmeteo.NewAPI(client))
	if err := before.Spend(7990); err != nil {
		t.Fatal(err)
	}
	const apiDoc = "projects/demo-medi/databases/(default)/documents/apiOpenMeteoCalls/2026-12-29"
	if got := f.counts[apiDoc]; got != 7990 {
		t.Fatalf("stored %d under %s, want 7990", got, apiDoc)
	}

	// The API restarts: a new budget starts at 0 in memory, and the stored count still stops it.
	after := openmeteo.NewDailyBudget(8000, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(firestoreopenmeteo.NewAPI(client))
	if err := after.Spend(14.29); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Fatalf("err %v, want openmeteo.ErrDailyLimit past 8000", err)
	}
	if err := after.Spend(10); err != nil {
		t.Fatalf("a call that fits: %v", err)
	}
	if _, ok := f.counts[doc+"2026-12-29"]; ok {
		t.Error("the API's calls were counted in the digest's collection")
	}
}

func TestNewBackfill_GivenANewRun_ThenTheSharesCountIsKeptAndTheDigestsTotalCountsItToo(t *testing.T) {
	f := &fakeFirestore{counts: map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC) }
	share := func() *openmeteo.DailyBudget {
		digest := openmeteo.NewDailyBudget(1500, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(firestoreopenmeteo.New(client))
		return digest.Share(300, "backfill").WithSharedTotal(firestoreopenmeteo.NewBackfill(client))
	}
	if err := share().Spend(290); err != nil {
		t.Fatal(err)
	}
	const backfillDoc = "projects/demo-medi/databases/(default)/documents/backfillOpenMeteoCalls/2026-12-29"
	if f.counts[backfillDoc] != 290 || f.counts[doc+"2026-12-29"] != 290 {
		t.Fatalf("counts = %v, want 290 in both collections", f.counts)
	}

	// The next digest run starts at 0 in memory; the stored share still stops it.
	if err := share().Spend(21.26); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("err %v, want openmeteo.ErrDailyLimit past the share's 300", err)
	}
	if f.counts[doc+"2026-12-29"] != 290 {
		t.Errorf("a refused call was counted in the digest's total: %v", f.counts)
	}
}

func TestNewMCP_GivenTheAPIRestarts_ThenClaudesShareIsStillUsedUpAndThePagesCanSpend(t *testing.T) {
	f := &fakeFirestore{counts: map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC) }
	start := func() (api, share *openmeteo.DailyBudget) {
		api = openmeteo.NewDailyBudget(8000, clock, slog.New(slog.DiscardHandler)).WithSharedTotal(firestoreopenmeteo.NewAPI(client))
		return api, weather.MCPShare(api, firestoreopenmeteo.NewMCP(client))
	}
	_, share := start()
	if err := share.Spend(1995); err != nil {
		t.Fatal(err)
	}
	const documents = "projects/demo-medi/databases/(default)/documents/"
	if f.counts[documents+"mcpOpenMeteoCalls/2026-12-29"] != 1995 || f.counts[documents+"apiOpenMeteoCalls/2026-12-29"] != 1995 {
		t.Fatalf("counts = %v, want 1995 in both collections", f.counts)
	}
	api, share := start()
	if err := share.Spend(8); !errors.Is(err, openmeteo.ErrDailyLimit) {
		t.Errorf("after a restart: %v, want the daily limit past 2000", err)
	}
	if err := api.Spend(8); err != nil {
		t.Errorf("a page: %v", err)
	}
}

// The benchmark's first refused call ends its day: a smaller call that would fit is refused too (MEDI-367).
func TestBenchmarkRefusalEndsTheDay(t *testing.T) {
	const name = "projects/demo-medi/databases/(default)/documents/benchmarkOpenMeteoCalls/2026-12-30"
	f := &fakeFirestore{counts: map[string]int{name: 440}}
	server := httptest.NewServer(f)
	defer server.Close()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	total := firestoreopenmeteo.NewBenchmark(client)
	for _, cost := range []float64{59.5, 9, 1} {
		if err := total.Spend(context.Background(), "2026-12-30", cost, 450); !errors.Is(err, openmeteo.ErrDailyLimit) {
			t.Errorf("a call of %v: %v, want the daily limit", cost, err)
		}
	}
	if f.counts[name] != 450 {
		t.Errorf("count = %d, want 450", f.counts[name])
	}
	if err := total.Spend(context.Background(), "2026-12-31", 9, 450); err != nil {
		t.Errorf("the next day: %v", err)
	}
}
