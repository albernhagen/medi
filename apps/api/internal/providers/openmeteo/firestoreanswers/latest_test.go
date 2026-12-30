package firestoreanswers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
)

// latestStore answers the query with queryAnswer and each get from a real saved document.
func latestStore(t *testing.T, queryAnswer string, saved map[string]openmeteo.StoredAnswer) (*firestoreanswers.Store, *string) {
	t.Helper()
	fake := &fakeFirestore{docs: map[string]json.RawMessage{}}
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/documents:runQuery") {
			body, _ := io.ReadAll(r.Body)
			query = string(body)
			_, _ = w.Write([]byte(queryAnswer))
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	store := firestoreanswers.New(client)
	for k, a := range saved {
		if err := store.Put(context.Background(), k, a); err != nil {
			t.Fatal(err)
		}
	}
	return store, &query
}

func found(key string, at time.Time) string {
	k, _ := json.Marshal(key)
	return fmt.Sprintf(`{"document":{"fields":{"key":{"stringValue":%s},"fetchedAt":{"timestampValue":%q}}}}`, k, at.Format(time.RFC3339Nano))
}

func TestLatestForecast_GivenTwoElevations_ThenTheNewestAnswer(t *testing.T) {
	point := openmeteo.RoundPoint(39.11, -107.65)
	low, high := point.ForecastKeyPrefix()+"elev=3000", point.ForecastKeyPrefix()+"elev=3500"
	answers := "[" + found(high, fetched) + "," + found(low, fetched.Add(-time.Hour)) + `,{"readTime":"2026-12-30T00:00:00Z"}]`
	store, query := latestStore(t, answers, map[string]openmeteo.StoredAnswer{
		low:  {Body: []byte("low"), FetchedAt: fetched.Add(-time.Hour)},
		high: {Body: []byte("high"), FetchedAt: fetched},
	})
	got, err := store.LatestForecast(context.Background(), point, fetched.Add(-24*time.Hour))
	if err != nil || got == nil || string(got.Body) != "high" || !got.FetchedAt.Equal(fetched) {
		t.Fatalf("got %+v, %v; want the newest answer", got, err)
	}
	for _, want := range []string{`"v1|forecast|lat=3911|lon=-10765|"`, `"v1|forecast|lat=3911|lon=-10765}"`} {
		if !strings.Contains(*query, want) {
			t.Errorf("query lacks %s: %s", want, *query)
		}
	}
	// Too old: as good as gone.
	if got, err := store.LatestForecast(context.Background(), point, fetched); got != nil || err != nil {
		t.Errorf("got %+v, %v; want nil for answers no newer than since", got, err)
	}
}

func TestLatestForecast_GivenAsManyAnswersAsItReads_ThenAnErrorAndNotAnOlderAnswer(t *testing.T) {
	point := openmeteo.RoundPoint(39.11, -107.65)
	key := point.ForecastKeyPrefix() + "elev=3000"
	saved := map[string]openmeteo.StoredAnswer{key: {Body: []byte("x"), FetchedAt: fetched}}
	for n, wantErr := range map[int]bool{99: false, 100: true} {
		answers := "[" + strings.TrimSuffix(strings.Repeat(found(key, fetched)+",", n), ",") + "]"
		store, _ := latestStore(t, answers, saved)
		if _, err := store.LatestForecast(context.Background(), point, time.Time{}); (err != nil) != wantErr {
			t.Errorf("%d answers: err = %v, want an error: %v", n, err, wantErr)
		}
	}
}

func TestLatestForecast_GivenNoneOrABadAnswer(t *testing.T) {
	point := openmeteo.RoundPoint(39.11, -107.65)
	store, _ := latestStore(t, `[{"readTime":"2026-12-30T00:00:00Z"}]`, nil)
	if got, err := store.LatestForecast(context.Background(), point, time.Time{}); got != nil || err != nil {
		t.Errorf("got %+v, %v; want nil and nil", got, err)
	}
	for _, answer := range []string{"not json", `[{"error":{"code":500}}]`, `[{"document":{"fields":{}}}]`,
		`[{"document":{"fields":{"key":{"stringValue":"k"},"fetchedAt":{"timestampValue":"yesterday"}}}}]`} {
		store, _ := latestStore(t, answer, nil)
		if _, err := store.LatestForecast(context.Background(), point, time.Time{}); err == nil {
			t.Errorf("answer %q: want an error", answer)
		}
	}
}
