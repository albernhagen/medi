package firestorevideos_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/videoforecast"
	"medi/internal/videoforecast/firestorevideos"
)

const root = "/v1/projects/demo-medi/databases/(default)/documents"

// fakeFirestore stands in for the Firestore REST calls the adapter makes.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]map[string]any // path under documents/: fields
	counts  map[string]int            // resource name: count
	queries []string
	status  int
}

func newFake(t *testing.T) (*fakeFirestore, *firestorevideos.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]any{}, counts: map[string]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(srv.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorevideos.New(client)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Fields    map[string]any `json:"fields"`
		Documents []string       `json:"documents"`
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
	_ = json.Unmarshal(raw, &body)
	path := strings.TrimPrefix(r.URL.Path, root)
	switch {
	case strings.HasSuffix(path, ":beginTransaction"):
		_, _ = w.Write([]byte(`{"transaction":"tx1"}`))
	case strings.HasSuffix(path, ":rollback"):
	case strings.HasSuffix(path, ":batchGet"):
		name := body.Documents[0]
		n, ok := f.counts[name]
		if !ok {
			_ = json.NewEncoder(w).Encode([]map[string]any{{"missing": name}})
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"found": map[string]any{"name": name,
			"fields": map[string]any{"count": map[string]any{"integerValue": itoa(n)}}}}})
	case strings.HasSuffix(path, ":commit"):
		for _, wr := range body.Writes {
			f.counts[wr.Update.Name] = atoi(wr.Update.Fields.Count.IntegerValue)
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodGet:
		f.queries = append(f.queries, r.URL.RawQuery)
		if _, ok := f.docs[path]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"fields":{"videoId":{"stringValue":"x"}}}`))
	case r.Method == http.MethodPatch:
		f.docs[path] = body.Fields
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func atoi(s string) int {
	var n int
	_ = json.Unmarshal([]byte(s), &n)
	return n
}

func TestPutThenHas(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	if ok, err := store.Has(ctx, "aaaaaaaaaa1"); err != nil || ok {
		t.Fatalf("Has before Put = %v, %v", ok, err)
	}
	published := time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC)
	err := store.Put(ctx, videoforecast.Transcript{
		Video: videoforecast.Video{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update (invented)", PublishedAt: published},
		Text:  "00:00 Invented text.",
		Model: "gemini-test", StoredAt: published.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	fields := f.docs["/videoTranscripts/aaaaaaaaaa1"]
	raw, _ := json.Marshal(fields)
	for _, want := range []string{`"transcript":{"stringValue":"00:00 Invented text."}`, `"publishedAt":{"timestampValue":"2026-12-30T13:00:00Z"}`,
		`"videoId":{"stringValue":"aaaaaaaaaa1"}`, `"model":{"stringValue":"gemini-test"}`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("document %s lacks %s", raw, want)
		}
	}
	if ok, err := store.Has(ctx, "aaaaaaaaaa1"); err != nil || !ok {
		t.Fatalf("Has after Put = %v, %v", ok, err)
	}
	if f.queries[0] != "mask.fieldPaths=videoId" {
		t.Errorf("Has reads %q, want the videoId field only", f.queries[0])
	}
}

func TestBadIDsAreRefused(t *testing.T) {
	_, store := newFake(t)
	if _, err := store.Has(context.Background(), "../x"); !errors.Is(err, firestorevideos.ErrBadID) {
		t.Errorf("Has err = %v", err)
	}
	if err := store.Put(context.Background(), videoforecast.Transcript{}); !errors.Is(err, firestorevideos.ErrBadID) {
		t.Errorf("Put err = %v", err)
	}
}

func TestTakeAttemptStopsAtTheLimit(t *testing.T) {
	f, store := newFake(t)
	ctx := context.Background()
	for want := 1; want <= 3; want++ {
		if n, err := store.TakeAttempt(ctx, "2026-12-30", 3); err != nil || n != want {
			t.Fatalf("take %d = %d, %v", want, n, err)
		}
	}
	if _, err := store.TakeAttempt(ctx, "2026-12-30", 3); !errors.Is(err, videoforecast.ErrLimitReached) {
		t.Fatalf("fourth take err = %v, want limit reached", err)
	}
	if n, err := store.TakeAttempt(ctx, "2026-12-31", 3); err != nil || n != 1 {
		t.Errorf("next day = %d, %v", n, err)
	}
	if f.counts["projects/demo-medi/databases/(default)/documents/geminiCalls/2026-12-30"] != 3 {
		t.Errorf("counts = %v", f.counts)
	}
	if _, err := store.TakeAttempt(ctx, "not a day", 3); err == nil {
		t.Error("want an error for a bad day")
	}
}

func TestFirestoreErrorsAreErrors(t *testing.T) {
	f, store := newFake(t)
	f.status = http.StatusInternalServerError
	if _, err := store.Has(context.Background(), "aaaaaaaaaa1"); err == nil {
		t.Error("Has: want an error")
	}
	if _, err := store.TakeAttempt(context.Background(), "2026-12-30", 3); err == nil {
		t.Error("TakeAttempt: want an error")
	}
}

func TestNewest(t *testing.T) {
	const doc = `[{"document":{"name":"n","fields":{"videoId":{"stringValue":"aaaaaaaaaa1"},"title":{"stringValue":"Invented"},` +
		`"publishedAt":{"timestampValue":"2026-12-30T16:00:00Z"},"transcript":{"stringValue":"00:00 Invented."},` +
		`"model":{"stringValue":"gemini-test"},"storedAt":{"timestampValue":"2026-12-30T17:00:00Z"}}}}]`
	for name, tc := range map[string]struct {
		answer    string
		status    int
		found, ok bool
	}{
		"the newest":     {answer: doc, status: 200, found: true, ok: true},
		"none stored":    {answer: `[{"readTime":"2026-12-30T17:00:00Z"}]`, status: 200, ok: true},
		"no transcript":  {answer: strings.Replace(doc, "00:00 Invented.", "", 1), status: 200},
		"a bad video ID": {answer: strings.Replace(doc, "aaaaaaaaaa1", "../x", 1), status: 200},
		"an error entry": {answer: `[{"error":{"code":9}}]`, status: 200},
		"refused":        {answer: `{}`, status: 403},
	} {
		t.Run(name, func(t *testing.T) {
			var asked string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				asked = r.URL.Path + string(raw)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.answer)
			}))
			defer srv.Close()
			client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(srv.URL, "http://")})
			if err != nil {
				t.Fatal(err)
			}
			got, found, err := firestorevideos.New(client).Newest(context.Background())
			if (err == nil) != tc.ok || found != tc.found {
				t.Fatalf("Newest = %+v, %v, %v", got, found, err)
			}
			if found && (got.Video.ID != "aaaaaaaaaa1" || got.Text != "00:00 Invented." || got.Video.PublishedAt.Hour() != 16) {
				t.Errorf("Newest = %+v", got)
			}
			if !strings.Contains(asked, ":runQuery") || !strings.Contains(asked, `"DESCENDING"`) || !strings.Contains(asked, "publishedAt") {
				t.Errorf("asked %s", asked)
			}
		})
	}
}

func TestRecent(t *testing.T) {
	doc := func(id, published string) string {
		return `{"document":{"fields":{"videoId":{"stringValue":"` + id + `"},"title":{"stringValue":"Invented"},"publishedAt":{"timestampValue":"` + published + `"}}}}`
	}
	for name, tc := range map[string]struct {
		answer string
		status int
		want   []string
		ok     bool
	}{
		"two, and two that can't be read": {"[" + doc("aaaaaaaaaa2", "2026-12-31T16:00:00Z") + "," + doc("../x", "2026-12-30T16:00:00Z") + "," + doc("aaaaaaaaaa0", "soon") + "," +
			doc("aaaaaaaaaa1", "2026-12-29T16:00:00Z") + "]", 200, []string{"aaaaaaaaaa2", "aaaaaaaaaa1"}, true},
		"none stored":    {`[{"readTime":"2026-12-30T17:00:00Z"}]`, 200, nil, true},
		"an error entry": {`[{"error":{"code":9}}]`, 200, nil, false},
		"not JSON":       {"x", 200, nil, false},
		"refused":        {`{}`, 403, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			var asked string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				asked = r.URL.Path + string(raw)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.answer)
			}))
			defer srv.Close()
			client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(srv.URL, "http://")})
			if err != nil {
				t.Fatal(err)
			}
			got, err := firestorevideos.New(client).Recent(context.Background(), 20)
			var ids []string
			for _, v := range got {
				ids = append(ids, v.ID)
			}
			if (err == nil) != tc.ok || !slices.Equal(ids, tc.want) {
				t.Errorf("Recent = %+v, %v; want %v", got, err, tc.want)
			}
			if !strings.Contains(asked, ":runQuery") || !strings.Contains(asked, `"DESCENDING"`) || !strings.Contains(asked, `"limit":20`) || strings.Contains(asked, `"transcript"`) {
				t.Errorf("asked %s", asked)
			}
		})
	}
}
