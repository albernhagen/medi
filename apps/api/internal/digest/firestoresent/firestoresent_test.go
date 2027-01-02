package firestoresent_test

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
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/digest/firestoresent"
	"medi/internal/firestorerest"
)

const collectionPath = "/v1/projects/demo-medi/databases/(default)/documents/digestSent"

// fakeFirestore is an in-memory stand-in for createDocument and delete on one collection. Create
// answers 409 ALREADY_EXISTS when the ID exists, as Firestore's does.
type fakeFirestore struct {
	mu       sync.Mutex
	docs     map[string]map[string]any // document ID: fields
	status   int                       // when set, every call answers it
	answer   string                    // body sent with status
	times    int                       // when set, status is answered only this many times
	requests []string                  // method and full URL of each call
}

func newFake(t *testing.T) (*fakeFirestore, *firestoresent.Log) {
	t.Helper()
	f := &fakeFirestore{docs: map[string]map[string]any{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC) }
	return f, firestoresent.New(client, now)
}

func (f *fakeFirestore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.String())
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.answer)
		if f.times > 0 {
			if f.times--; f.times == 0 {
				f.status = 0
			}
		}
		return
	}
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, collectionPath+"/"):
		fields, ok := f.docs[strings.TrimPrefix(r.URL.Path, collectionPath+"/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"fields": fields})
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, collectionPath+"/"):
		fields, ok := f.docs[strings.TrimPrefix(r.URL.Path, collectionPath+"/")]
		var body struct {
			Fields map[string]any `json:"fields"`
		}
		switch q := r.URL.Query(); {
		case json.NewDecoder(r.Body).Decode(&body) != nil || q.Get("updateMask.fieldPaths") != "areas" || q.Get("currentDocument.exists") != "true":
			w.WriteHeader(http.StatusBadRequest)
		case !ok:
			w.WriteHeader(http.StatusNotFound)
		default:
			fields["areas"] = body.Fields["areas"]
			_, _ = io.WriteString(w, `{}`)
		}
	case r.Method == http.MethodPost && r.URL.Path == collectionPath:
		id := r.URL.Query().Get("documentId")
		var body struct {
			Fields map[string]any `json:"fields"`
		}
		if id == "" || json.NewDecoder(r.Body).Decode(&body) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, ok := f.docs[id]; ok {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":409,"status":"ALREADY_EXISTS"}}`)
			return
		}
		f.docs[id] = body.Fields
		_, _ = io.WriteString(w, `{}`)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, collectionPath+"/"):
		delete(f.docs, strings.TrimPrefix(r.URL.Path, collectionPath+"/"))
		_, _ = io.WriteString(w, `{}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestClaimCreatesTheRecordOnce(t *testing.T) {
	f, log := newFake(t)
	ctx := context.Background()
	ok, err := log.Claim(ctx, "a@example.com", "2026-12-27")
	if err != nil || !ok {
		t.Fatalf("first claim = %v, %v; want true", ok, err)
	}
	ok, err = log.Claim(ctx, "a@example.com", "2026-12-27")
	if err != nil || ok {
		t.Fatalf("second claim = %v, %v; want false, no error", ok, err)
	}
	if ok, err := log.Claim(ctx, "a@example.com", "2026-12-28"); err != nil || !ok {
		t.Fatalf("next day's claim = %v, %v; want true", ok, err)
	}
	if ok, err := log.Claim(ctx, "b@example.com", "2026-12-27"); err != nil || !ok {
		t.Fatalf("another person's claim = %v, %v; want true", ok, err)
	}
	fields := f.docs[firestoresent.DocumentID("a@example.com", "2026-12-27")]
	day, _ := fields["day"].(map[string]any)
	at, _ := fields["claimedAt"].(map[string]any)
	if day["stringValue"] != "2026-12-27" || at["timestampValue"] != "2026-12-27T17:00:00Z" {
		t.Fatalf("fields %v", fields)
	}
	for _, req := range f.requests {
		if strings.Contains(req, "example.com") {
			t.Fatalf("a request carries the email: %s", req)
		}
	}
}

func TestClaimGivenManyAtOnce_ThenExactlyOneWins(t *testing.T) {
	_, log := newFake(t)
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			ok, err := log.Claim(context.Background(), "a@example.com", "2026-12-27")
			if err != nil {
				t.Errorf("Claim: %v", err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if n := won.Load(); n != 1 {
		t.Fatalf("%d claims won, want 1", n)
	}
}

func TestReleaseLetsALaterClaimWin(t *testing.T) {
	f, log := newFake(t)
	ctx := context.Background()
	if ok, err := log.Claim(ctx, "a@example.com", "2026-12-27"); err != nil || !ok {
		t.Fatalf("claim = %v, %v", ok, err)
	}
	if err := log.Release(ctx, "a@example.com", "2026-12-27"); err != nil {
		t.Fatal(err)
	}
	if len(f.docs) != 0 {
		t.Fatalf("records left after release: %v", f.docs)
	}
	if ok, err := log.Claim(ctx, "a@example.com", "2026-12-27"); err != nil || !ok {
		t.Fatalf("claim after release = %v, %v; want true", ok, err)
	}
	if err := log.Release(ctx, "nobody@example.com", "2026-12-27"); err != nil {
		t.Fatalf("releasing a missing record: %v", err)
	}
}

func TestSentReadsTheRecordWithoutChangingIt(t *testing.T) {
	fake, log := newFake(t)
	ctx := context.Background()
	if sent, err := log.Sent(ctx, "a@example.com", "2026-12-27"); err != nil || sent || len(fake.docs) != 0 {
		t.Fatalf("before the claim: %v, %v, %d records", sent, err, len(fake.docs))
	}
	if _, err := log.Claim(ctx, "a@example.com", "2026-12-27"); err != nil {
		t.Fatal(err)
	}
	if sent, err := log.Sent(ctx, "a@example.com", "2026-12-27"); err != nil || !sent {
		t.Fatalf("after the claim: %v, %v", sent, err)
	}
	if sent, err := log.Sent(ctx, "a@example.com", "2026-12-28"); err != nil || sent {
		t.Fatalf("the next day: %v, %v", sent, err)
	}
	fake.status = http.StatusServiceUnavailable
	if _, err := log.Sent(ctx, "a@example.com", "2026-12-27"); err == nil {
		t.Fatal("want an error when Firestore answers 503")
	}
	if _, err := log.Sent(ctx, "a@example.com", "today"); err == nil {
		t.Fatal("want an error for a bad day")
	}
}

func TestClaimAndReleaseReturnFirestoreErrors(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		answer string
	}{
		"server error": {http.StatusInternalServerError, ""},
		"forbidden":    {http.StatusForbidden, ""},
		"aborted":      {http.StatusConflict, `{"error":{"code":409,"status":"ABORTED"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			f, log := newFake(t)
			f.status, f.answer = c.status, c.answer
			ok, err := log.Claim(context.Background(), "a@example.com", "2026-12-27")
			var se *firestorerest.StatusError
			if ok || !errors.As(err, &se) || se.Status != c.status {
				t.Fatalf("claim = %v, %v; want a %d StatusError", ok, err, c.status)
			}
			if c.status == http.StatusConflict {
				return
			}
			if err := log.Release(context.Background(), "a@example.com", "2026-12-27"); !errors.As(err, &se) {
				t.Fatalf("release err = %v, want a StatusError", err)
			}
		})
	}
}

// Real Firestore answers 409 ABORTED to a create that meets another one still going on, so a claim
// asks again until it knows who won.
func TestGivenContention_WhenClaiming_ThenItAsksAgain(t *testing.T) {
	const contention = `{"error":{"code":409,"status":"ABORTED"}}`
	for name, taken := range map[string]bool{"free": false, "taken by the other run": true} {
		t.Run(name, func(t *testing.T) {
			f, log := newFake(t)
			if taken {
				if ok, err := log.Claim(context.Background(), "a@example.com", "2026-12-27"); err != nil || !ok {
					t.Fatalf("first claim = %v, %v", ok, err)
				}
			}
			f.requests, f.status, f.answer, f.times = nil, http.StatusConflict, contention, 2
			ok, err := log.Claim(context.Background(), "a@example.com", "2026-12-27")
			if err != nil || ok == taken {
				t.Fatalf("claim = %v, %v; want %v", ok, err, !taken)
			}
			if len(f.requests) != 3 {
				t.Fatalf("%d requests, want 3", len(f.requests))
			}
		})
	}
	t.Run("stops when the run's time is up", func(t *testing.T) {
		f, log := newFake(t)
		f.status, f.answer = http.StatusConflict, contention
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		if ok, err := log.Claim(ctx, "a@example.com", "2026-12-27"); ok || err == nil {
			t.Fatalf("claim = %v, %v; want an error", ok, err)
		}
	})
}

func TestClaimRefusesABadDay(t *testing.T) {
	f, log := newFake(t)
	for _, day := range []string{"", "2026-13-01", "../x", "2026-12-27/x"} {
		if _, err := log.Claim(context.Background(), "a@example.com", day); err == nil {
			t.Errorf("Claim(%q) gave no error", day)
		}
		if err := log.Release(context.Background(), "a@example.com", day); err == nil {
			t.Errorf("Release(%q) gave no error", day)
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("called Firestore with a bad day: %v", f.requests)
	}
}

func TestDocumentIDHidesTheEmail(t *testing.T) {
	id := firestoresent.DocumentID("a@example.com", "2026-12-27")
	if !strings.HasPrefix(id, "2026-12-27_") || len(id) != len("2026-12-27_")+64 || strings.Contains(id, "example") {
		t.Fatalf("id %q", id)
	}
	if !firestorerest.ValidDocumentID(id) {
		t.Fatalf("id %q is not a valid document ID", id)
	}
}

func TestRecordAddsWhatTheEmailCarriedAndAreasReadsIt(t *testing.T) {
	f, log := newFake(t)
	ctx := context.Background()
	const email, day = "a@example.com", "2026-12-27"
	carried := map[string]digest.SentArea{"A1": {Forecast: true, Danger: 3}, "A2": {}}
	if err := log.Record(ctx, email, day, carried); err == nil || len(f.docs) != 0 {
		t.Fatalf("with no claim: err %v, %d records; want an error and none", err, len(f.docs))
	}
	if got, err := log.Areas(ctx, email, day); err != nil || len(got) != 0 {
		t.Fatalf("with no claim: %v, %v", got, err)
	}
	if _, err := log.Claim(ctx, email, day); err != nil {
		t.Fatal(err)
	}
	if got, err := log.Areas(ctx, email, day); err != nil || len(got) != 0 {
		t.Fatalf("claimed and not sent yet: %v, %v", got, err)
	}
	if err := log.Record(ctx, email, day, carried); err != nil {
		t.Fatal(err)
	}
	if got, err := log.Areas(ctx, email, day); err != nil || !reflect.DeepEqual(got, carried) {
		t.Fatalf("after the send: %v, %v; want %v", got, err, carried)
	}
	if doc := f.docs[firestoresent.DocumentID(email, day)]; doc["claimedAt"] == nil || doc["day"] == nil {
		t.Errorf("the record lost the claim: %v", doc)
	}
	f.status = http.StatusServiceUnavailable
	if _, err := log.Areas(ctx, email, day); err == nil {
		t.Error("want an error when Firestore answers 503")
	}
	if log.Record(ctx, email, "today", nil) == nil {
		t.Error("want an error for a bad day")
	}
}
