package firestorehistory_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/firestorerest"
)

const id = "US_CAIC_2720_2026-12-07_20261206T233000Z"

func record() avalanchehistory.Record {
	issued := time.Date(2026, 12, 6, 23, 30, 0, 0, time.UTC)
	return avalanchehistory.Record{
		Country: "US", CenterID: "CAIC", CenterName: "Colorado", ZoneID: "2720", ZoneName: "Battlement Mesa", ProductID: "186689",
		ValidDay: "2026-12-07", TimeZone: "America/Denver", IssuedAt: issued, ValidFrom: issued,
		SourceURL: "https://avalanche.state.co.us/", BottomLine: "<p>x</p>",
		Danger: []avalanchehistory.DangerDay{{Date: "2026-12-07", Overall: 2, Upper: avalanchehistory.Band{Level: 2, Given: "2"},
			Middle: avalanchehistory.Band{Given: "-1"}, Lower: avalanchehistory.Band{Given: "earlyseason"}}},
		Problems: []avalanchehistory.Problem{{Type: "4", Name: "Persistent Slab", Rank: 1, Likelihood: "possible",
			Sizes: []string{"1.0", "2.0"}, Locations: []string{"west middle"}}},
	}
}

func store(t *testing.T, handler http.HandlerFunc) *firestorehistory.Store {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestorehistory.New(client, func() time.Time { return time.Date(2026, 12, 7, 12, 31, 0, 0, time.UTC) })
}

func TestCreate_WritesEveryField(t *testing.T) {
	var got, want any
	s := store(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/documents/avalancheForecasts") || r.URL.Query().Get("documentId") != id {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
	})
	if created, err := s.Create(context.Background(), record()); err != nil || !created {
		t.Fatalf("created = %v, err = %v", created, err)
	}
	if err := json.Unmarshal([]byte(`{"fields": {
		"country": {"stringValue": "US"}, "centerId": {"stringValue": "CAIC"}, "centerName": {"stringValue": "Colorado"},
		"zoneId": {"stringValue": "2720"}, "zoneName": {"stringValue": "Battlement Mesa"}, "productId": {"stringValue": "186689"},
		"validDay": {"stringValue": "2026-12-07"}, "timeZone": {"stringValue": "America/Denver"},
		"issuedAt": {"timestampValue": "2026-12-06T23:30:00Z"}, "validFrom": {"timestampValue": "2026-12-06T23:30:00Z"},
		"validUntil": {"nullValue": null}, "recordedAt": {"timestampValue": "2026-12-07T12:31:00Z"},
		"sourceUrl": {"stringValue": "https://avalanche.state.co.us/"}, "bottomLine": {"stringValue": "<p>x</p>"},
		"danger": {"arrayValue": {"values": [{"mapValue": {"fields": {
			"date": {"stringValue": "2026-12-07"}, "overall": {"integerValue": "2"},
			"upper": {"mapValue": {"fields": {"level": {"integerValue": "2"}, "given": {"stringValue": "2"}}}},
			"middle": {"mapValue": {"fields": {"level": {"integerValue": "0"}, "given": {"stringValue": "-1"}}}},
			"lower": {"mapValue": {"fields": {"level": {"integerValue": "0"}, "given": {"stringValue": "earlyseason"}}}}
		}}}]}},
		"problems": {"arrayValue": {"values": [{"mapValue": {"fields": {
			"type": {"stringValue": "4"}, "name": {"stringValue": "Persistent Slab"}, "rank": {"integerValue": "1"},
			"likelihood": {"stringValue": "possible"},
			"sizes": {"arrayValue": {"values": [{"stringValue": "1.0"}, {"stringValue": "2.0"}]}},
			"locations": {"arrayValue": {"values": [{"stringValue": "west middle"}]}}
		}}}]}}
	}}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v\nwant   %v", got, want)
	}
}

func TestCreate_LeavesADocumentThatExistsAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr bool
	}{
		"one exists": {http.StatusConflict, `{"error":{"status":"ALREADY_EXISTS"}}`, false},
		// Nothing was stored, so this must not read as "one exists".
		"contention": {http.StatusConflict, `{"error":{"status":"ABORTED"}}`, true},
		"refused":    {http.StatusForbidden, `{}`, true},
	} {
		s := store(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		})
		if created, err := s.Create(context.Background(), record()); created || (err != nil) != tc.wantErr {
			t.Errorf("%s: created = %v, err = %v", name, created, err)
		}
	}
}

func TestStored_SaysWhichRecordsExist(t *testing.T) {
	const name = "projects/demo-medi/databases/(default)/documents/avalancheForecasts/"
	status := http.StatusOK
	s := store(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `[{"found": {"name": "`+name+id+`", "fields": {}}}, {"missing": "`+name+`other"}]`)
	})
	got, err := s.Stored(context.Background(), []string{id, "other"})
	if want := map[string]bool{id: true}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("stored = %v, %v; want %v", got, err, want)
	}
	status = http.StatusForbidden
	if _, err := s.Stored(context.Background(), []string{id}); err == nil {
		t.Error("a refused read: want an error")
	}
}

func TestProgress_IsReadBackAsSaved(t *testing.T) {
	var saved []byte
	s := store(t, func(w http.ResponseWriter, r *http.Request) {
		const path = "/documents/avalancheBackfills/CA"
		if r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, path) {
			saved, _ = io.ReadAll(r.Body)
			return
		}
		name := `"projects/demo-medi/databases/(default)` + path + `"`
		if saved == nil {
			_, _ = io.WriteString(w, `[{"missing": `+name+`}]`)
			return
		}
		_, _ = io.WriteString(w, `[{"found": {"name": `+name+`, `+string(saved[1:len(saved)-1])+`}}]`)
	})
	ctx := context.Background()
	if got, err := s.Progress(ctx, "CA"); err != nil || got != (avalanchehistory.Progress{}) {
		t.Errorf("before the first run: %v, %v", got, err)
	}
	want := avalanchehistory.Progress{NextDay: time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC), LastDay: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)}
	if err := s.SaveProgress(ctx, "CA", want); err != nil {
		t.Fatal(err)
	}
	if body := `{"fields":{"lastDay":{"stringValue":"2026-12-30"},"nextDay":{"stringValue":"2026-10-11"},"updatedAt":{"timestampValue":"2026-12-07T12:31:00Z"}}}`; string(saved) != body {
		t.Errorf("saved %s, want %s", saved, body)
	}
	if got, err := s.Progress(ctx, "CA"); err != nil || got != want {
		t.Errorf("progress = %v, %v; want %v", got, err, want)
	}
	// A document that can't be read must not start the backfill again.
	saved = []byte(`{"fields":{"nextDay":{"stringValue":"2026-10-11"}}}`)
	if got, err := s.Progress(ctx, "CA"); err == nil {
		t.Errorf("a document with no last day gave %v, want an error", got)
	}
}

func TestProgress_GivenARefusal_ThenAnError(t *testing.T) {
	s := store(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	if _, err := s.Progress(context.Background(), "CA"); err == nil {
		t.Error("a refused read: want an error")
	}
	if err := s.SaveProgress(context.Background(), "CA", avalanchehistory.Progress{}); err == nil {
		t.Error("a refused write: want an error")
	}
}
