package firestoresends_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"medi/internal/digest"
	"medi/internal/digest/firestoresends"
	"medi/internal/firestorerest"
)

const root = "projects/demo-medi/databases/(default)/documents/"

// fakeFirestore is an in-memory stand-in for the Firestore REST calls the adapter makes. A commit
// fails with 409 when a document its transaction read has been written since, as Firestore's does.
type fakeFirestore struct {
	mu       sync.Mutex
	counts   map[string]int            // resource name: count
	versions map[string]int            // resource name: writes so far
	txs      map[string]map[string]int // transaction: name read: version seen
	nextTx   int
	status   int    // when set, every call answers it
	answer   string // when set, every batchGet answers it
	commits  int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoresends.Counter) {
	t.Helper()
	return newFakeIn(t, firestoresends.Collection)
}

func newFakeIn(t *testing.T, collection string) (*fakeFirestore, *firestoresends.Counter) {
	t.Helper()
	f := &fakeFirestore{counts: map[string]int{}, versions: map[string]int{}, txs: map[string]map[string]int{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoresends.NewIn(client, collection)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	var body struct {
		Transaction string   `json:"transaction"`
		Documents   []string `json:"documents"`
		Writes      []struct {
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
	switch action := r.URL.Path[strings.LastIndex(r.URL.Path, ":")+1:]; action {
	case "beginTransaction":
		f.nextTx++
		id := fmt.Sprint("tx", f.nextTx)
		f.txs[id] = map[string]int{}
		_ = json.NewEncoder(w).Encode(map[string]string{"transaction": id})
	case "batchGet":
		reads, ok := f.txs[body.Transaction]
		if !ok || len(body.Documents) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.answer != "" {
			_, _ = w.Write([]byte(f.answer))
			return
		}
		name := body.Documents[0]
		reads[name] = f.versions[name]
		entry := map[string]any{"missing": name}
		if n, ok := f.counts[name]; ok {
			entry = map[string]any{"found": map[string]any{"name": name, "fields": map[string]any{
				"count": map[string]any{"integerValue": strconv.Itoa(n)},
			}}}
		}
		_ = json.NewEncoder(w).Encode([]any{entry})
	case "commit":
		reads, ok := f.txs[body.Transaction]
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		delete(f.txs, body.Transaction)
		for name, seen := range reads {
			if f.versions[name] != seen {
				w.WriteHeader(http.StatusConflict)
				return
			}
		}
		for _, wr := range body.Writes {
			n, err := strconv.Atoi(wr.Update.Fields.Count.IntegerValue)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.counts[wr.Update.Name] = n
			f.versions[wr.Update.Name]++
		}
		f.commits++
		_, _ = w.Write([]byte(`{}`))
	case "rollback":
		delete(f.txs, body.Transaction)
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestTake_GivenANewDay_ThenItCountsFromOneUpToTheCap(t *testing.T) {
	f, counter := newFake(t)
	ctx := context.Background()
	for want := 1; want <= 3; want++ {
		n, err := counter.Take(ctx, "2026-12-27", 3)
		if err != nil || n != want {
			t.Fatalf("Take = %d, %v; want %d, nil", n, err, want)
		}
	}
	n, err := counter.Take(ctx, "2026-12-27", 3)
	if !errors.Is(err, digest.ErrDailyLimit) || n != 3 {
		t.Errorf("at the cap: Take = %d, %v; want 3, ErrLimitReached", n, err)
	}
	if got := f.counts[root+"digestSends/2026-12-27"]; got != 3 {
		t.Errorf("stored count = %d, want 3", got)
	}
	if f.commits != 3 {
		t.Errorf("commits = %d, want 3: the refused call writes nothing", f.commits)
	}
}

func TestAdd_GivenAnotherCollection_ThenItAddsUpToTheCapThere(t *testing.T) {
	f, counter := newFakeIn(t, "digestOpenMeteoCalls")
	ctx := context.Background()
	if n, err := counter.Add(ctx, "2026-12-27", 70, 100); err != nil || n != 70 {
		t.Fatalf("Add = %d, %v; want 70, nil", n, err)
	}
	if _, err := counter.Add(ctx, "2026-12-27", 40, 100); !errors.Is(err, digest.ErrDailyLimit) {
		t.Fatalf("past the cap: err = %v, want ErrDailyLimit", err)
	}
	if n, err := counter.Add(ctx, "2026-12-27", 30, 100); err != nil || n != 100 {
		t.Fatalf("up to the cap: Add = %d, %v; want 100, nil", n, err)
	}
	if got := f.counts[root+"digestOpenMeteoCalls/2026-12-27"]; got != 100 {
		t.Errorf("stored count = %d, want 100", got)
	}
	if _, ok := f.counts[root+"digestSends/2026-12-27"]; ok {
		t.Error("wrote to digestSends")
	}
	if _, err := counter.Add(ctx, "2026-12-27", 0, 100); err == nil {
		t.Error("accepted adding 0")
	}
}

func TestTake_GivenTheUTCDayChanges_ThenANewCountStarts(t *testing.T) {
	_, counter := newFake(t)
	ctx := context.Background()
	if _, err := counter.Take(ctx, "2026-12-27", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := counter.Take(ctx, "2026-12-27", 1); !errors.Is(err, digest.ErrDailyLimit) {
		t.Fatalf("err = %v, want ErrLimitReached", err)
	}
	if n, err := counter.Take(ctx, "2026-12-28", 1); err != nil || n != 1 {
		t.Errorf("next day: Take = %d, %v; want 1, nil", n, err)
	}
}

func TestTake_GivenManyCallsAtOnce_ThenTheCapIsNeverPassed(t *testing.T) {
	f, counter := newFake(t)
	const limit = 3
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			_, err := counter.Take(context.Background(), "2026-12-27", limit)
			switch {
			case err == nil:
				allowed.Add(1)
			case errors.Is(err, digest.ErrDailyLimit), errors.Is(err, firestorerest.ErrAborted):
			default:
				t.Errorf("Take: %v", err)
			}
		})
	}
	wg.Wait()
	if n := allowed.Load(); n > limit {
		t.Errorf("allowed = %d, more than %d", n, limit)
	}
	if got := f.counts[root+"digestSends/2026-12-27"]; int(allowed.Load()) != got {
		t.Errorf("stored count = %d, allowed = %d", got, allowed.Load())
	}
}

func TestTake_GivenFirestoreFails_ThenAnErrorThatIsNotTheLimit(t *testing.T) {
	f, counter := newFake(t)
	f.status = http.StatusServiceUnavailable
	_, err := counter.Take(context.Background(), "2026-12-27", 3)
	if err == nil || errors.Is(err, digest.ErrDailyLimit) {
		t.Errorf("err = %v, want a Firestore error", err)
	}
}

func TestTake_GivenABadDocument_ThenAnErrorAndNoWrite(t *testing.T) {
	for name, answer := range map[string]string{
		"no count":     `[{"found":{"name":"x","fields":{}}}]`,
		"not a number": `[{"found":{"name":"x","fields":{"count":{"integerValue":"many"}}}}]`,
		"negative":     `[{"found":{"name":"x","fields":{"count":{"integerValue":"-1"}}}}]`,
		"empty":        `[]`,
		"not JSON":     `nope`,
	} {
		t.Run(name, func(t *testing.T) {
			f, counter := newFake(t)
			f.answer = answer
			if _, err := counter.Take(context.Background(), "2026-12-27", 3); err == nil || errors.Is(err, digest.ErrDailyLimit) {
				t.Errorf("err = %v, want an error that is not the limit", err)
			}
			if f.commits != 0 {
				t.Errorf("commits = %d, want 0", f.commits)
			}
		})
	}
}

func TestTake_GivenADayThatIsNotADate_ThenAnErrorWithoutACall(t *testing.T) {
	f, counter := newFake(t)
	for _, day := range []string{"", "2026-12-27/x", "../x", "today"} {
		if _, err := counter.Take(context.Background(), day, 3); err == nil {
			t.Errorf("day %q: err = nil", day)
		}
	}
	if f.nextTx != 0 {
		t.Errorf("transactions = %d, want 0", f.nextTx)
	}
}
