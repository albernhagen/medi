package firestorevideosummaries_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
)

func newStore(t *testing.T, h http.HandlerFunc) *firestorevideosummaries.Store {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(srv.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestorevideosummaries.New(client)
}

func TestPutThenGet(t *testing.T) {
	docs := map[string]string{}
	store := newStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			raw, _ := io.ReadAll(r.Body)
			docs[r.URL.Path] = string(raw)
		}
		doc, ok := docs[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, doc)
	})
	ctx := context.Background()
	place := videosummary.Place{County: "San Juan County", State: "Colorado", Country: "US"}
	key := videosummary.Key("aaaaaaaaaa1", place)
	if _, found, err := store.Get(ctx, key); found || err != nil {
		t.Fatalf("Get before Put = %v, %v", found, err)
	}
	for _, text := range []string{"Invented snow.", ""} {
		want := videosummary.Summary{VideoID: "aaaaaaaaaa1", Place: place, Text: text, MadeAt: time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)}
		if err := store.Put(ctx, want); err != nil {
			t.Fatal(err)
		}
		if got, found, err := store.Get(ctx, key); err != nil || !found || got != want {
			t.Errorf("Get = %+v, %v, %v; want %+v", got, found, err, want)
		}
	}
	if _, ok := docs["/v1/projects/demo-medi/databases/(default)/documents/videoSummaries/"+key]; !ok {
		t.Errorf("docs = %v", docs)
	}
}

func TestBadAnswersAndKeysAreErrors(t *testing.T) {
	ctx := context.Background()
	for name, answer := range map[string]string{"not JSON": "x", "a missing field": `{"fields":{"videoId":{"stringValue":"a"}}}`} {
		store := newStore(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) })
		if _, _, err := store.Get(ctx, "k"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	down := newStore(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if _, _, err := down.Get(ctx, "k"); err == nil {
		t.Error("Get on a refusal: no error")
	}
	if err := down.Put(ctx, videosummary.Summary{VideoID: "aaaaaaaaaa1"}); err == nil {
		t.Error("Put on a refusal: no error")
	}
	if _, _, err := down.Get(ctx, "a/b"); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("Get(a/b) = %v", err)
	}
	if err := down.Put(ctx, videosummary.Summary{VideoID: "../x"}); err != firestorevideosummaries.ErrBadKey {
		t.Errorf("Put(../x) = %v", err)
	}
}
