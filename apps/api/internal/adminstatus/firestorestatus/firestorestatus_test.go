package firestorestatus_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/adminstatus/firestorestatus"
	"medi/internal/firestorerest"
)

const docs = "projects/demo-medi/databases/(default)/documents/"

// fakeFirestore keeps each document's fields by name, and answers status to everything when it is set.
type fakeFirestore struct {
	fields map[string]string
	status int
}

func start(t *testing.T) (*fakeFirestore, *firestorerest.Client) {
	t.Helper()
	f := &fakeFirestore{fields: map[string]string{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return f, client
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case r.Method == http.MethodPatch:
		var body struct{ Fields json.RawMessage }
		_ = json.Unmarshal(raw, &body)
		f.fields[strings.TrimPrefix(r.URL.Path, "/v1/")] = string(body.Fields)
		_, _ = io.WriteString(w, `{}`)
	case strings.HasSuffix(r.URL.Path, ":batchGet"):
		var body struct{ Documents []string }
		_ = json.Unmarshal(raw, &body)
		if fields, ok := f.fields[body.Documents[0]]; ok {
			_, _ = io.WriteString(w, `[{"found":{"name":"`+body.Documents[0]+`","fields":`+fields+`}}]`)
			return
		}
		_, _ = io.WriteString(w, `[{"missing":"`+body.Documents[0]+`"}]`)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func TestRuns_GivenARecordedRun_ThenLastReadsItAndTheNextRunReplacesIt(t *testing.T) {
	f, client := start(t)
	runs := firestorestatus.NewRuns(client)
	ctx := context.Background()
	if run, err := runs.Last(ctx, adminstatus.MorningEmail); run != nil || err != nil {
		t.Fatalf("before any run: %v, %v", run, err)
	}
	first := adminstatus.Run{FinishedAt: time.Date(2026, 12, 31, 12, 30, 5, 123000000, time.UTC), Worked: true}
	for _, want := range []adminstatus.Run{first, {FinishedAt: first.FinishedAt.Add(time.Hour)}} {
		if err := runs.Record(ctx, adminstatus.MorningEmail, want); err != nil {
			t.Fatal(err)
		}
		if got, err := runs.Last(ctx, adminstatus.MorningEmail); err != nil || got == nil || *got != want {
			t.Errorf("last = %v, %v; want %v", got, err, want)
		}
	}
	if len(f.fields) != 1 || f.fields[docs+"jobRuns/morning_email"] == "" {
		t.Errorf("documents = %v, want one", f.fields)
	}
}

func TestCount_GivenTheDaysDocument_ThenReadsItsCount(t *testing.T) {
	f, client := start(t)
	f.fields[docs+"claudeCalls/2026-12-31"] = `{"count":{"integerValue":"7"}}`
	counts := firestorestatus.NewCounts(client, "claudeCalls")
	if n, err := counts.Count(context.Background(), "2026-12-31"); n != 7 || err != nil {
		t.Errorf("today = %d, %v; want 7", n, err)
	}
	if n, err := counts.Count(context.Background(), "2027-01-01"); n != 0 || err != nil {
		t.Errorf("a new day = %d, %v; want 0", n, err)
	}
}

func TestReads_GivenABadDocumentOrFirestoreDown_ThenAreErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		run, count string
		status     int
	}{
		"empty documents": {run: `{}`, count: `{}`},
		"no worked":       {run: `{"finishedAt":{"timestampValue":"2026-12-31T12:30:00Z"}}`, count: `{"count":{"integerValue":"-1"}}`},
		"no time":         {run: `{"worked":{"booleanValue":true}}`, count: `{"count":{"integerValue":"x"}}`},
		"not a time":      {run: `{"finishedAt":{"timestampValue":"x"},"worked":{"booleanValue":true}}`, count: `{"count":{"stringValue":"7"}}`},
		"Firestore down":  {status: http.StatusServiceUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			f, client := start(t)
			f.status = tc.status
			f.fields[docs+"jobRuns/tomer_video"] = tc.run
			f.fields[docs+"claudeCalls/2026-12-31"] = tc.count
			if run, err := firestorestatus.NewRuns(client).Last(context.Background(), adminstatus.TomerVideo); err == nil {
				t.Errorf("last = %v, want an error", run)
			}
			if n, err := firestorestatus.NewCounts(client, "claudeCalls").Count(context.Background(), "2026-12-31"); err == nil {
				t.Errorf("count = %d, want an error", n)
			}
		})
	}
	f, client := start(t)
	f.status = http.StatusForbidden
	if err := firestorestatus.NewRuns(client).Record(context.Background(), adminstatus.TomerVideo, adminstatus.Run{}); err == nil {
		t.Error("a refused write is not an error")
	}
}
