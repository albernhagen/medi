package firestorerecords_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/providers/openmeteo"
)

func record() forecastcheck.Record {
	return forecastcheck.Record{
		Point:           openmeteo.RoundPoint(37.8986, -107.7123),
		IssueDate:       "2026-12-30",
		TimeZone:        "America/Denver",
		FetchedAt:       time.Date(2026, 12, 30, 12, 31, 0, 0, time.UTC),
		ElevationMeters: 3400,
		Models: map[string]forecastcheck.ModelDays{
			"GfsSeamless":  {Water: map[int]float64{0: 0, 14: 0.5}, Snow: map[int]float64{0: 0, 14: 6.25}},
			"NcepNbmConus": {Water: map[int]float64{1: 0.25}},
		},
	}
}

func newStore(t *testing.T, status int, got *[]*http.Request, bodies *[][]byte) *firestorerecords.Store {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*got, *bodies = append(*got, r), append(*bodies, body)
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestorerecords.New(client, func() time.Time { return time.Date(2026, 12, 30, 14, 50, 0, 0, time.UTC) })
}

func TestPutReplacesTheWholeDocument(t *testing.T) {
	var requests []*http.Request
	var bodies [][]byte
	if err := newStore(t, http.StatusOK, &requests, &bodies).Put(context.Background(), record()); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].Method != http.MethodPatch ||
		!strings.HasSuffix(requests[0].URL.Path, "/documents/forecastRecords/3790_-10771_2026-12-30") {
		t.Fatalf("requests = %+v", requests)
	}
	// An updateMask would keep the days of an earlier run that this one no longer has.
	if requests[0].URL.RawQuery != "" {
		t.Errorf("query = %q, want none", requests[0].URL.RawQuery)
	}
	var got, want any
	if err := json.Unmarshal(bodies[0], &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"fields": {
		"latitude": {"doubleValue": 37.9}, "longitude": {"doubleValue": -107.71},
		"issueDate": {"stringValue": "2026-12-30"}, "timeZone": {"stringValue": "America/Denver"},
		"fetchedAt": {"timestampValue": "2026-12-30T12:31:00Z"}, "recordedAt": {"timestampValue": "2026-12-30T14:50:00Z"},
		"elevationM": {"doubleValue": 3400},
		"models": {"mapValue": {"fields": {
			"GfsSeamless": {"mapValue": {"fields": {
				"waterIn": {"mapValue": {"fields": {"0": {"doubleValue": 0}, "14": {"doubleValue": 0.5}}}},
				"snowIn": {"mapValue": {"fields": {"0": {"doubleValue": 0}, "14": {"doubleValue": 6.25}}}}}}},
			"NcepNbmConus": {"mapValue": {"fields": {
				"waterIn": {"mapValue": {"fields": {"1": {"doubleValue": 0.25}}}},
				"snowIn": {"mapValue": {"fields": {}}}}}}
		}}}
	}}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %s", bodies[0])
	}
}

func TestCreateLeavesADocumentThatExistsAlone(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		created bool
		wantErr bool
	}{
		{"none yet", http.StatusOK, `{}`, true, false},
		{"one exists", http.StatusConflict, `{"error":{"code":409,"status":"ALREADY_EXISTS"}}`, false, false},
		// Nothing was stored, so this must not read as "one exists".
		{"contention", http.StatusConflict, `{"error":{"code":409,"status":"ABORTED"}}`, false, true},
		{"refused", http.StatusForbidden, `{}`, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/documents/forecastRecords") ||
					r.URL.Query().Get("documentId") != "3790_-10771_2026-12-30" {
					t.Errorf("%s %s", r.Method, r.URL)
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
			if err != nil {
				t.Fatal(err)
			}
			created, err := firestorerecords.New(client, time.Now).Create(context.Background(), record())
			if created != tc.created || (err != nil) != tc.wantErr {
				t.Errorf("created = %v, err = %v", created, err)
			}
		})
	}
}

func TestPutFails(t *testing.T) {
	var requests []*http.Request
	var bodies [][]byte
	err := newStore(t, http.StatusForbidden, &requests, &bodies).Put(context.Background(), record())
	var status *firestorerest.StatusError
	if !errors.As(err, &status) || status.Status != http.StatusForbidden {
		t.Errorf("err = %v, want status 403", err)
	}
	bad := record()
	bad.IssueDate = "../x"
	if err := newStore(t, http.StatusOK, &requests, &bodies).Put(context.Background(), bad); err == nil || len(requests) != 1 {
		t.Errorf("err = %v after %d requests, want a refusal before any request", err, len(requests))
	}
}

func TestWaterAheadReadsOneLeadByIssueDateAndModel(t *testing.T) {
	const name = "projects/demo-medi/databases/(default)/documents/forecastRecords/3790_-10771_"
	answer := `[{"found": {"name": "` + name + `2026-12-28", "fields": {"models": {"mapValue": {"fields": {
			"GfsSeamless": {"mapValue": {"fields": {
				"waterIn": {"mapValue": {"fields": {"0": {"doubleValue": 9}, "1": {"doubleValue": 0.25}}}},
				"snowIn": {"mapValue": {"fields": {"1": {"doubleValue": 3}}}}}}},
			"NcepNbmConus": {"mapValue": {"fields": {"waterIn": {"mapValue": {"fields": {"0": {"doubleValue": 9}}}}}}}
		}}}}}},
		{"missing": "` + name + `2026-12-29"}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, answer)
	}))
	defer server.Close()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorerecords.New(client, time.Now)
	dates := []string{"2026-12-28", "2026-12-29"}
	got, err := store.WaterAhead(context.Background(), 3790, -10771, dates, 1)
	if want := map[string]map[string]float64{"2026-12-28": {"GfsSeamless": 0.25}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("water = %v, %v; want %v", got, err, want)
	}
	answer = strings.Replace(answer, `"doubleValue": 0.25`, `"doubleValue": []`, 1)
	if got, err := store.WaterAhead(context.Background(), 3790, -10771, dates, 1); err == nil {
		t.Errorf("an unreadable value gave %v and no error", got)
	}
}
