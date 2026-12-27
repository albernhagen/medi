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
