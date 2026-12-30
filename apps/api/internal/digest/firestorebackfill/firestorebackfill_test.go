package firestorebackfill_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/digest/backfill"
	"medi/internal/digest/firestorebackfill"
	"medi/internal/firestorerest"
)

const documents = "/v1/projects/demo-medi/databases/(default)/documents/"

// fakeFirestore stands in for GET and PATCH on single documents.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]map[string]any
	status int
}

func newFake(t *testing.T) (*fakeFirestore, *firestorebackfill.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]any{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorebackfill.New(client, func() time.Time { return time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC) })
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, documents)
	switch r.Method {
	case http.MethodGet:
		doc, ok := f.docs[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(doc)
	case http.MethodPatch:
		var doc map[string]any
		_ = json.NewDecoder(r.Body).Decode(&doc)
		f.docs[path] = doc
		_ = json.NewEncoder(w).Encode(doc)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func ptr(v float64) *float64 { return &v }

func history() backfill.History {
	return backfill.History{
		Key: "3790_-10771", Latitude: 37.9, Longitude: -107.71, ElevationMeters: 3048,
		Dates:     []string{"2026-12-28", "2026-12-29"},
		WaterIn:   map[string]map[int][]*float64{"gfs_seamless": {1: {nil, ptr(0.4)}}},
		FetchedAt: time.Date(2026, 12, 30, 12, 59, 0, 0, time.UTC),
	}
}

func TestSave_ThenHasIsTrueAndTheDocumentHoldsTheWater(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if has, err := store.Has(ctx, "3790_-10771"); err != nil || has {
		t.Fatalf("before: has = %v, err = %v", has, err)
	}
	if err := store.Save(ctx, history()); err != nil {
		t.Fatal(err)
	}
	if has, err := store.Has(ctx, "3790_-10771"); err != nil || !has {
		t.Errorf("after: has = %v, err = %v", has, err)
	}
	raw, _ := json.Marshal(f.docs["forecastBackfill/3790_-10771"])
	got := string(raw)
	for _, want := range []string{
		`"from":{"stringValue":"2026-12-28"}`, `"to":{"stringValue":"2026-12-29"}`,
		`"values":[{"nullValue":null},{"doubleValue":0.4}]`, `"elevationM":{"doubleValue":3048}`,
		`"recordedAt":{"timestampValue":"2026-12-30T13:00:00Z"}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("document lacks %s: %s", want, got)
		}
	}
}

func TestSave_GivenValuesThatDontMatchTheDates_ThenNothingIsWritten(t *testing.T) {
	f, store := newFake(t)
	h := history()
	h.WaterIn["gfs_seamless"][2] = []*float64{ptr(1)}
	if err := store.Save(context.Background(), h); err == nil {
		t.Error("want an error")
	}
	if len(f.docs) != 0 {
		t.Errorf("docs = %v", f.docs)
	}
}

func TestStore_GivenFirestoreFails_ThenItSaysSo(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusInternalServerError
	var status *firestorerest.StatusError
	if _, err := store.Has(context.Background(), "3790_-10771"); !errors.As(err, &status) {
		t.Errorf("has err = %v", err)
	}
	if err := store.Save(context.Background(), history()); !errors.As(err, &status) {
		t.Errorf("save err = %v", err)
	}
	if _, err := store.Has(context.Background(), "a/b"); err == nil {
		t.Error("a key with a slash should be refused")
	}
}
