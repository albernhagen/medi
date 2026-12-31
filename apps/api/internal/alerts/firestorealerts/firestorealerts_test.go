package firestorealerts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/firestorerest"
)

var key = alertcheck.Key{Person: "friend@example.com", UserID: "uid-1", Area: "A1", Alert: alerts.Danger, Route: alertcheck.ByPhone, Event: "2026-12-30/4"}

// newLog is a Log over an in-memory stand-in for one Firestore collection.
func newLog(t *testing.T) (*Log, map[string]string) {
	t.Helper()
	var mu sync.Mutex
	docs := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, id, _ := strings.Cut(r.URL.Path, "/documents/alertSent")
		id = strings.TrimPrefix(id, "/")
		switch {
		case strings.HasSuffix(r.URL.Path, ":batchGet"):
			var asked struct{ Documents []string }
			_ = json.NewDecoder(r.Body).Decode(&asked)
			name := asked.Documents[0]
			if doc, ok := docs[name[strings.LastIndex(name, "/")+1:]]; ok {
				_, _ = io.WriteString(w, `[{"found":{"name":"`+name+`",`+strings.TrimPrefix(doc, "{")+`}]`)
				return
			}
			_, _ = io.WriteString(w, `[{"missing":"`+name+`"}]`)
		case r.Method == http.MethodPost:
			id = r.URL.Query().Get("documentId")
			if _, ok := docs[id]; ok {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":{"status":"ALREADY_EXISTS"}}`)
				return
			}
			body, _ := io.ReadAll(r.Body)
			docs[id] = string(body)
		case r.Method == http.MethodGet:
			if _, ok := docs[id]; !ok {
				w.WriteHeader(http.StatusNotFound)
			}
		case r.Method == http.MethodDelete:
			delete(docs, id)
		}
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return New(client, func() time.Time { return time.Date(2026, 12, 30, 13, 0, 0, 0, time.UTC) }), docs
}

func TestClaim_GivenManyAtOnce_ThenOneWinsUntilItIsGivenBack(t *testing.T) {
	log, docs := newLog(t)
	ctx := context.Background()
	if sent, err := log.Sent(ctx, key); err != nil || sent {
		t.Fatalf("sent before the claim = %v, %v", sent, err)
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			ok, err := log.Claim(ctx, key, 0)
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d claims won, want 1", won.Load())
	}
	if sent, err := log.Sent(ctx, key); err != nil || !sent {
		t.Errorf("sent after the claim = %v, %v", sent, err)
	}
	var stored struct{ Fields map[string]map[string]string }
	if err := json.Unmarshal([]byte(docs[DocumentID(key)]), &stored); err != nil {
		t.Fatal(err)
	}
	if len(stored.Fields) != 3 || stored.Fields["alert"]["stringValue"] != "danger" || stored.Fields["route"]["stringValue"] != "phone" ||
		stored.Fields["claimedAt"]["timestampValue"] != "2026-12-30T13:00:00Z" {
		t.Errorf("stored %v", stored.Fields)
	}
	if err := log.Release(ctx, key); err != nil {
		t.Fatal(err)
	}
	if ok, err := log.Claim(ctx, key, 0); err != nil || !ok {
		t.Errorf("after a release: %v, %v", ok, err)
	}
}

func TestInches_GivenASnowClaim_ThenItsInchesAndNeverZeroForAnotherRecord(t *testing.T) {
	log, _ := newLog(t)
	ctx := context.Background()
	snow := key
	snow.Alert, snow.Event = alerts.Snow, "2026-12-30/1"
	if inches, sent, err := log.Inches(ctx, snow); inches != 0 || sent || err != nil {
		t.Errorf("before the claim: %v, %v, %v", inches, sent, err)
	}
	if ok, err := log.Claim(ctx, snow, 6.4); err != nil || !ok {
		t.Fatalf("claim: %v, %v", ok, err)
	}
	if inches, sent, err := log.Inches(ctx, snow); inches != 6.4 || !sent || err != nil {
		t.Errorf("after the claim: %v, %v, %v", inches, sent, err)
	}
	if _, err := log.Claim(ctx, key, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := log.Inches(ctx, key); err == nil {
		t.Error("a record without inches: want an error")
	}
}

func TestDocumentID_GivenAnyPartChanges_ThenAnotherIDWithNoAddressInIt(t *testing.T) {
	seen := map[string]bool{DocumentID(key): true}
	for _, change := range []func(*alertcheck.Key){
		func(k *alertcheck.Key) { k.Person = "other@example.com" }, func(k *alertcheck.Key) { k.UserID = "uid-2" },
		func(k *alertcheck.Key) { k.Area = "A2" }, func(k *alertcheck.Key) { k.Alert = alerts.NewForecast },
		func(k *alertcheck.Key) { k.Route = alertcheck.ByEmail }, func(k *alertcheck.Key) { k.Event = "2026-12-30/5" },
	} {
		k := key
		change(&k)
		seen[DocumentID(k)] = true
	}
	if len(seen) != 7 {
		t.Errorf("%d different IDs, want 7", len(seen))
	}
	for id := range seen {
		if len(id) != 64 || strings.Contains(id, "example") {
			t.Errorf("ID %q", id)
		}
	}
}
