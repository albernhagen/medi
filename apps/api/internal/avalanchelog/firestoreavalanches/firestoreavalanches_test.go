package firestoreavalanches_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/firestoreavalanches"
	"medi/internal/firestorerest"
)

const documents = "projects/demo-medi/databases/(default)/documents"

type doc struct {
	Name   string          `json:"name"`
	Fields json.RawMessage `json:"fields"`
}

func (d doc) date() string {
	var fields struct {
		Date struct{ StringValue string }
	}
	_ = json.Unmarshal(d.Fields, &fields)
	return fields.Date.StringValue
}

// fakeFirestore stands in for the calls the store makes: a document GET, commit, a transaction's
// batchGet, and a runQuery by date, newest first, with a cursor.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]doc
	status  int
	padding int // bytes added to each document a query answers with
	limits  []int
	writes  []int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoreavalanches.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]doc{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoreavalanches.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == http.MethodGet:
		d, ok := f.docs[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer(d)
	case path == documents+":beginTransaction":
		answer(map[string]string{"transaction": "tx"})
	case path == documents+":rollback":
		answer(map[string]string{})
	case path == documents+":batchGet":
		var body struct{ Documents []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if d, ok := f.docs[body.Documents[0]]; ok {
			answer([]any{map[string]any{"found": d}})
		} else {
			answer([]any{map[string]any{"missing": body.Documents[0]}})
		}
	case path == documents+":commit":
		var body struct{ Writes []struct{ Update doc } }
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.writes = append(f.writes, len(body.Writes))
		for _, wr := range body.Writes {
			f.docs[wr.Update.Name] = wr.Update
		}
		answer(map[string]any{})
	case strings.HasSuffix(path, ":runQuery"):
		type val struct{ StringValue, ReferenceValue string }
		var body struct {
			StructuredQuery struct {
				From  []struct{ CollectionID string }
				Where struct {
					CompositeFilter struct {
						Filters []struct{ FieldFilter struct{ Value val } }
					}
				}
				StartAt *struct{ Values []val }
				Limit   int
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		q := body.StructuredQuery
		f.limits = append(f.limits, q.Limit)
		prefix := strings.TrimSuffix(path, ":runQuery") + "/" + q.From[0].CollectionID + "/"
		from, to := q.Where.CompositeFilter.Filters[0].FieldFilter.Value.StringValue, q.Where.CompositeFilter.Filters[1].FieldFilter.Value.StringValue
		var found []doc
		for name, d := range f.docs {
			after := q.StartAt == nil || cmp.Or(strings.Compare(d.date(), q.StartAt.Values[0].StringValue), strings.Compare(name, q.StartAt.Values[1].ReferenceValue)) < 0
			if strings.HasPrefix(name, prefix) && d.date() >= from && d.date() <= to && after {
				found = append(found, d)
			}
		}
		slices.SortFunc(found, func(a, b doc) int {
			return cmp.Or(strings.Compare(b.date(), a.date()), strings.Compare(b.Name, a.Name))
		})
		entries := []map[string]any{{"readTime": "2026-12-30T13:00:00Z"}}
		for _, d := range found[:min(len(found), q.Limit)] {
			entries = append(entries, map[string]any{"document": d, "padding": strings.Repeat("x", f.padding)})
		}
		answer(entries)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestStore(t *testing.T) {
	avalanchelogtest.RunStore(t, func(t *testing.T) avalanchelog.Store {
		_, store := newFake(t)
		return store
	})
}

func TestPut_WritesOneDocumentAReportWithReadableFields(t *testing.T) {
	f, store := newFake(t)
	if err := store.Put(context.Background(), []avalanchelog.Report{avalanchelogtest.Report("avcan", "abc", "2026-12-24")}); err != nil {
		t.Fatal(err)
	}
	fields := string(f.docs[documents+"/avalancheSources/avcan/reports/abc"].Fields)
	for _, want := range []string{`"source":{"stringValue":"avcan"}`, `"date":{"stringValue":"2026-12-24"}`, `"size":{"doubleValue":2.5}`, `"sawAvalanche":{"booleanValue":true}`} {
		if !strings.Contains(fields, want) {
			t.Errorf("the document has no %s: %s", want, fields)
		}
	}
	var many []avalanchelog.Report
	for i := range 250 {
		many = append(many, avalanchelogtest.Report("avcan", strings.Repeat("a", i+1), "2026-12-24"))
	}
	f.writes = nil
	if err := store.Put(context.Background(), many); err != nil || !slices.Equal(f.writes, []int{100, 100, 50}) {
		t.Errorf("writes = %v, %v; want batches of 100", f.writes, err)
	}
}

func TestReports_GivenAnAnswerOverTheCap_ThenAsksForFewerAtOnce(t *testing.T) {
	f, store := newFake(t)
	var all []avalanchelog.Report
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		all = append(all, avalanchelogtest.Report("avcan", id, "2026-12-24"))
	}
	if err := store.Put(context.Background(), all); err != nil {
		t.Fatal(err)
	}
	f.padding = 100_000 // 12 documents are over 1 MB, 9 are not
	got, err := store.Reports(context.Background(), "avcan", "2026-12-01", "2026-12-31")
	if err != nil || len(got) != 12 {
		t.Fatalf("got %d reports, %v; want 12", len(got), err)
	}
	if !slices.Equal(f.limits, []int{150, 37, 9, 9}) {
		t.Errorf("limits = %v", f.limits)
	}
}

func TestStore_ReportsFirestoreErrorsAndRefusesABadID(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if err := store.Put(ctx, []avalanchelog.Report{avalanchelogtest.Report("avcan", "a/b", "2026-12-24")}); err == nil || len(f.docs) != 0 {
		t.Errorf("a report whose id holds a slash was written: %v", err)
	}
	f.status = http.StatusServiceUnavailable
	_, stateErr := store.State(ctx, "avcan")
	_, reportsErr := store.Reports(ctx, "avcan", "2026-12-01", "2026-12-31")
	_, _, claimErr := store.Claim(ctx, "avcan", time.Now(), time.Now(), func(avalanchelog.State) bool { return true })
	for _, err := range []error{stateErr, reportsErr, claimErr, store.SaveState(ctx, "avcan", avalanchelog.State{}),
		store.Put(ctx, []avalanchelog.Report{avalanchelogtest.Report("avcan", "a", "2026-12-24")})} {
		var se *firestorerest.StatusError
		if !errors.As(err, &se) || se.Status != http.StatusServiceUnavailable {
			t.Errorf("err = %v, want Firestore's 503", err)
		}
	}
}
