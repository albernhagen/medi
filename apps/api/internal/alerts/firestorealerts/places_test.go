package firestorealerts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videosummary"
)

func TestPlaces_GivenAnAnswer_ThenACompleteOneStaysAndAnotherLastsAnHour(t *testing.T) {
	docs, status := map[string]string{}, http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		switch _, ok := docs[r.URL.Path]; {
		case r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			docs[r.URL.Path] = string(body)
		case !ok:
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, docs[r.URL.Path])
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)
	places, ctx := NewPlaces(client, func() time.Time { return now }), context.Background()
	want := func(when string, place videosummary.Place, found bool) {
		t.Helper()
		if got, ok, err := places.Place(ctx, 37.9, -107.7); err != nil || ok != found || got != place {
			t.Errorf("%s: %+v, %v, %v; want %+v, %v", when, got, ok, err, place, found)
		}
	}
	want("before any lookup", videosummary.Place{}, false)

	noCountry := videosummary.Place{County: "Ouray County", State: "Colorado"}
	if err := places.Keep(ctx, 37.9, -107.7, noCountry); err != nil {
		t.Fatal(err)
	}
	now = now.Add(askAgainAfter - time.Second)
	want("just under an hour later", noCountry, true)
	now = now.Add(time.Second)
	want("an hour later", videosummary.Place{}, false)

	complete := videosummary.Place{State: "Alaska", Country: "US"} // a place can have no county
	if err := places.Keep(ctx, 37.9, -107.7, complete); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(1, 0, 0)
	want("a year later", complete, true)
	for path, doc := range docs {
		var stored struct{ Fields map[string]any }
		if err := json.Unmarshal([]byte(doc), &stored); err != nil || len(stored.Fields) != 4 || strings.Contains(path+doc, "37.9") {
			t.Errorf("stored %s at %s, %v; want four fields and no coordinates", doc, path, err)
		}
	}

	status = http.StatusForbidden
	if err := places.Keep(ctx, 37.9, -107.7, complete); err == nil {
		t.Error("a write Firestore refused gave no error")
	}
	if _, _, err := places.Place(ctx, 37.9, -107.7); err == nil {
		t.Error("a read Firestore refused gave no error")
	}
}
