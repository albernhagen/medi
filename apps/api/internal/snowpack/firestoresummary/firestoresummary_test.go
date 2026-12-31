package firestoresummary_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestoresummary"
)

const prefix = "/v1/projects/demo-medi/databases/(default)/documents/"

// fakeFirestore answers a document's GET and PATCH, keeping each body as sent.
type fakeFirestore struct {
	mu     sync.Mutex
	docs   map[string]string
	status int
}

func newFake(t *testing.T) (*fakeFirestore, *firestoresummary.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]string{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestoresummary.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := strings.CutPrefix(r.URL.Path, prefix)
	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case !ok || r.URL.RawQuery != "": // a mask would keep old fields
		w.WriteHeader(http.StatusBadRequest)
	case r.Method == http.MethodPatch:
		body, _ := io.ReadAll(r.Body)
		f.docs[id] = string(body)
		_, _ = w.Write(body)
	case f.docs[id] == "":
		w.WriteHeader(http.StatusNotFound)
	default:
		_, _ = io.WriteString(w, f.docs[id])
	}
}

func ptr[T any](v T) *T { return &v }

func saved(water float64) snowpack.SavedSummary {
	return snowpack.SavedSummary{
		Summary: snowpack.SnowpackSummary{
			Station: snowpack.Station{ID: "2A06P", Triplet: "713:CO:SNTL", Network: snowpack.NetworkBC, Name: "Mount Revelstoke",
				ElevationFt: 6070, Latitude: 51.04, Longitude: -118.15, DistanceMiles: 4.2, URL: "https://example.gov.bc.ca/"},
			Date: "2026-12-29", WaterIn: water, NormalIn: 21.6, PercentOfNormal: ptr(68), PercentReason: "a reason",
			Peak: &snowpack.UsualPeak{WaterIn: 49.5, Month: 5, Day: 2}, PercentOfPeak: ptr(29),
			Normal:    snowpack.NormalInfo{Kind: "median", Period: "all years on record", Years: ptr(32)},
			Source:    snowpack.Credit{Name: "Province of British Columbia", URL: "https://example.gov.bc.ca/", Attribution: "OGL-BC"},
			FetchedAt: time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC),
		},
		ExpiresAt: time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC),
	}
}

func TestStore_GivenASavedSummary_ThenEveryFieldComesBackAndANewerOneReplacesIt(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if got, err := store.Get(ctx, 51.0412, -118.1501); got != nil || err != nil {
		t.Fatalf("nothing saved: got %+v, %v", got, err)
	}
	for _, water := range []float64{14.6, 0} { // no snow is a reading too
		want := saved(water)
		if err := store.Put(ctx, 51.0412, -118.1501, want); err != nil {
			t.Fatal(err)
		}
		got, err := store.Get(ctx, 51.0412, -118.1501)
		if err != nil || !reflect.DeepEqual(got, &want) {
			t.Errorf("got %+v, %v\nwant %+v", got, err, want)
		}
	}
	if _, ok := f.docs["snowpackSummaries/51.0412_-118.1501"]; !ok || len(f.docs) != 1 {
		t.Errorf("documents = %v", f.docs)
	}
	if got, err := store.Get(ctx, 51.05, -118.1501); got != nil || err != nil {
		t.Errorf("another point = %+v, %v; want none", got, err)
	}
}

func TestStore_GivenEveryValueThatCanBeMissing_ThenItComesBackMissing(t *testing.T) {
	_, store := newFake(t)
	want := saved(0.4)
	want.Summary.PercentOfNormal, want.Summary.PercentOfPeak, want.Summary.Peak, want.Summary.Normal.Years = nil, nil, nil, nil
	if err := store.Put(context.Background(), 1, 2, want); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(context.Background(), 1, 2); err != nil || !reflect.DeepEqual(got, &want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

func TestStore_GivenABadDocumentOrFirestoreFails_ThenAnError(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	doc := func(summary string) string {
		raw, _ := json.Marshal(map[string]any{"fields": map[string]any{
			"summary": map[string]any{"stringValue": summary}, "expiresAt": map[string]any{"timestampValue": "2027-01-02T08:00:00Z"},
		}})
		return string(raw)
	}
	for name, body := range map[string]string{
		"not JSON":         `<html>`,
		"no fields":        `{"fields":{}}`,
		"summary not JSON": doc(`<html>`),
		"no water":         doc(`{"date":"2026-12-29","station":{"name":"Mount Revelstoke"},"normalIn":9.5}`),
		"no station":       doc(`{"date":"2026-12-29","waterIn":1,"normalIn":9.5}`),
	} {
		f.docs["snowpackSummaries/1.0000_2.0000"] = body
		if got, err := store.Get(ctx, 1, 2); err == nil {
			t.Errorf("%s: got %+v, want an error", name, got)
		}
	}
	f.status = http.StatusServiceUnavailable
	_, readErr := store.Get(ctx, 1, 2)
	for _, err := range []error{readErr, store.Put(ctx, 1, 2, saved(1))} {
		var se *firestorerest.StatusError
		if !errors.As(err, &se) || se.Status != http.StatusServiceUnavailable {
			t.Errorf("err = %v, want Firestore's 503", err)
		}
	}
}
