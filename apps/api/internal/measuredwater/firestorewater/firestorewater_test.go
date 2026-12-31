package firestorewater_test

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

	"medi/internal/firestorerest"
	"medi/internal/measuredwater"
	"medi/internal/measuredwater/firestorewater"
)

const documents = "/v1/projects/demo-medi/databases/(default)/documents"

// fakeFirestore stands in for commit (update writes), GET and PATCH. Documents are keyed by their path
// under the database's documents.
type fakeFirestore struct {
	mu      sync.Mutex
	docs    map[string]map[string]any
	status  int
	commits int
}

func newFake(t *testing.T) (*fakeFirestore, *firestorewater.Store) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]any{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, firestorewater.New(client, func() time.Time { return time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC) })
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status != 0 {
		w.WriteHeader(f.status)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == documents+":commit":
		f.commits++
		var body struct {
			Writes []struct {
				Update struct {
					Name   string         `json:"name"`
					Fields map[string]any `json:"fields"`
				} `json:"update"`
			} `json:"writes"`
			Transaction string `json:"transaction"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Transaction != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, wr := range body.Writes {
			_, path, _ := strings.Cut(wr.Update.Name, "/documents/")
			f.docs[path] = wr.Update.Fields
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodGet:
		if _, ok := f.docs[strings.TrimPrefix(r.URL.Path, documents+"/")]; !ok {
			w.WriteHeader(http.StatusNotFound)
		}
	case r.Method == http.MethodPatch:
		var body struct {
			Fields map[string]any `json:"fields"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.docs[strings.TrimPrefix(r.URL.Path, documents+"/")] = body.Fields
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func ptr(v float64) *float64 { return &v }

func TestPut_WritesOneDocumentPerStationAndDateAndARerunOverwrites(t *testing.T) {
	f, store := newFake(t)
	day := measuredwater.Day{Triplet: "713:CO:SNTL", Network: "SNOTEL", Date: "2026-12-29", PRECGainIn: ptr(0.4), WTEQGainIn: ptr(0.7), WaterIn: ptr(0.7)}
	missing := measuredwater.Day{Triplet: "713:CO:SNTL", Date: "2026-12-28"}
	ctx := context.Background()
	if err := store.Put(ctx, []measuredwater.Day{day, missing}); err != nil {
		t.Fatal(err)
	}
	day.WaterIn = ptr(0.8)
	if err := store.Put(ctx, []measuredwater.Day{day}); err != nil {
		t.Fatal(err)
	}
	if len(f.docs) != 2 {
		t.Fatalf("docs = %v", f.docs)
	}
	got := f.docs["measuredWater/713:CO:SNTL_2026-12-29"]
	if got["triplet"].(map[string]any)["stringValue"] != "713:CO:SNTL" || got["date"].(map[string]any)["stringValue"] != "2026-12-29" ||
		got["waterIn"].(map[string]any)["doubleValue"] != 0.8 || got["precGainIn"].(map[string]any)["doubleValue"] != 0.4 ||
		got["wteqGainIn"].(map[string]any)["doubleValue"] != 0.7 {
		t.Errorf("doc = %v", got)
	}
	gone := f.docs["measuredWater/713:CO:SNTL_2026-12-28"]
	if v, ok := gone["waterIn"].(map[string]any)["nullValue"]; !ok || v != nil {
		t.Errorf("a missing day was not stored as null: %v", gone)
	}
}

func TestPut_GivenABCStation_ThenItsDocumentNamesTheNetwork(t *testing.T) {
	f, store := newFake(t)
	day := measuredwater.Day{Triplet: "BC:2A06P", Network: "BC snow station", Date: "2026-12-29", WaterIn: ptr(0.3)}
	if err := store.Put(context.Background(), []measuredwater.Day{day}); err != nil {
		t.Fatal(err)
	}
	got := f.docs["measuredWater/BC:2A06P_2026-12-29"]
	if got == nil || got["network"].(map[string]any)["stringValue"] != "BC snow station" {
		t.Errorf("docs = %v", f.docs)
	}
}

func TestPut_SplitsLargeWritesIntoSeveralCommits(t *testing.T) {
	f, store := newFake(t)
	days := make([]measuredwater.Day, 450)
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range days {
		days[i] = measuredwater.Day{Triplet: "713:CO:SNTL", Date: start.AddDate(0, 0, i).Format(time.DateOnly)}
	}
	if err := store.Put(context.Background(), days); err != nil {
		t.Fatal(err)
	}
	if f.commits != 3 || len(f.docs) != 450 {
		t.Errorf("commits = %d, docs = %d", f.commits, len(f.docs))
	}
}

func TestPut_RefusesABadDateAndReportsFirestoreErrors(t *testing.T) {
	f, store := newFake(t)
	if err := store.Put(context.Background(), []measuredwater.Day{{Triplet: "713:CO:SNTL", Date: "../x"}}); err == nil {
		t.Error("a bad date was written")
	}
	f.status = http.StatusServiceUnavailable
	err := store.Put(context.Background(), []measuredwater.Day{{Triplet: "713:CO:SNTL", Date: "2026-12-29"}})
	var se *firestorerest.StatusError
	if !errors.As(err, &se) || se.Status != http.StatusServiceUnavailable {
		t.Errorf("err = %v", err)
	}
}

func TestRunLog_MarksADayDone(t *testing.T) {
	_, store := newFake(t)
	ctx := context.Background()
	if done, err := store.Done(ctx, "2026-12-30"); err != nil || done {
		t.Fatalf("before: done %v, err %v", done, err)
	}
	if err := store.MarkDone(ctx, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if done, err := store.Done(ctx, "2026-12-30"); err != nil || !done {
		t.Errorf("after: done %v, err %v", done, err)
	}
	if _, err := store.Done(ctx, "today"); err == nil {
		t.Error("a bad day was read")
	}
}

func TestWater_LeavesOutMissingDaysAndFailsOnAnUnreadableOne(t *testing.T) {
	const name = "projects/demo-medi/databases/(default)/documents/measuredWater/713:CO:SNTL_"
	answer := `[{"found": {"name": "` + name + `2026-12-27", "fields": {"waterIn": {"doubleValue": 0}}}},
		{"found": {"name": "` + name + `2026-12-28", "fields": {"waterIn": {"nullValue": null}}}},
		{"missing": "` + name + `2026-12-29"}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != documents+":batchGet" {
			t.Errorf("called %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorewater.New(client, nil)
	dates := []string{"2026-12-27", "2026-12-28", "2026-12-29"}
	got, err := store.Water(context.Background(), "713:CO:SNTL", dates)
	if v, has := got["2026-12-27"]; err != nil || len(got) != 1 || !has || v != 0 {
		t.Errorf("water = %v, %v; want a dry day of 0 and no key for the missing ones", got, err)
	}
	answer = strings.Replace(answer, `"doubleValue": 0`, `"doubleValue": "x"`, 1)
	if got, err := store.Water(context.Background(), "713:CO:SNTL", dates); err == nil {
		t.Errorf("an unreadable value gave %v and no error", got)
	}
	if _, err := store.Water(context.Background(), "713:CO:SNTL", []string{"../x"}); err == nil {
		t.Error("a bad date gave no error")
	}
}
