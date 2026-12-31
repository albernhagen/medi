package firestorefactors_test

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
	"medi/internal/waterfactor"
	"medi/internal/waterfactor/firestorefactors"
)

type call struct {
	method, path, query string
	body                []byte
}

// server answers each call with the next status and body.
func newStore(t *testing.T, answers []string, statuses []int, calls *[]call) *firestorefactors.Store {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		i := len(*calls)
		*calls = append(*calls, call{r.Method, r.URL.Path, r.URL.RawQuery, body})
		if i >= len(statuses) {
			t.Errorf("unexpected call %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(statuses[i])
		_, _ = io.WriteString(w, answers[i])
	}))
	t.Cleanup(server.Close)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	return firestorefactors.New(client)
}

func factors() waterfactor.Factors {
	return waterfactor.Factors{
		Point:   waterfactor.Point{LatE2: 3790, LonE2: -10771},
		Station: "713:CO:SNTL", Network: "SNOTEL", From: "2026-10-31", To: "2026-12-29",
		Models: []waterfactor.ModelFactor{
			{Model: "gfs_seamless", Factor: 1.375, Days: 55, MeasuredInches: 12, ForecastInches: 8},
		},
		ComputedAt: time.Date(2026, 12, 30, 15, 0, 0, 0, time.UTC),
	}
}

func TestApplyReplacesAndDeletesInOneCommit(t *testing.T) {
	var calls []call
	store := newStore(t, []string{`{}`}, []int{http.StatusOK}, &calls)
	err := store.Apply(context.Background(), []waterfactor.Factors{factors()}, []waterfactor.Point{{LatE2: 5130, LonE2: -11752}})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].method != http.MethodPost || !strings.HasSuffix(calls[0].path, "/documents:commit") {
		t.Fatalf("calls = %+v", calls)
	}
	var got, want any
	if err := json.Unmarshal(calls[0].body, &got); err != nil {
		t.Fatal(err)
	}
	// No updateMask: the whole document is replaced, so a model that no longer qualifies is gone.
	if err := json.Unmarshal([]byte(`{"writes": [
		{"update": {"name": "projects/demo-medi/databases/(default)/documents/waterFactors/3790_-10771", "fields": {
			"latitude": {"doubleValue": 37.9}, "longitude": {"doubleValue": -107.71},
			"station": {"stringValue": "713:CO:SNTL"}, "network": {"stringValue": "SNOTEL"},
			"from": {"stringValue": "2026-10-31"}, "to": {"stringValue": "2026-12-29"},
			"computedAt": {"timestampValue": "2026-12-30T15:00:00Z"},
			"models": {"mapValue": {"fields": {"gfs_seamless": {"mapValue": {"fields": {
				"factor": {"doubleValue": 1.375}, "days": {"integerValue": "55"},
				"measuredIn": {"doubleValue": 12}, "forecastIn": {"doubleValue": 8}}}}}}}
		}}},
		{"delete": "projects/demo-medi/databases/(default)/documents/waterFactors/5130_-11752"}
	]}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %s", calls[0].body)
	}
}

func TestApplyFails(t *testing.T) {
	var calls []call
	err := newStore(t, []string{`{}`}, []int{http.StatusServiceUnavailable}, &calls).
		Apply(context.Background(), []waterfactor.Factors{factors()}, nil)
	var status *firestorerest.StatusError
	if !errors.As(err, &status) || status.Status != http.StatusServiceUnavailable {
		t.Errorf("err = %v, want status 503", err)
	}
	bad := factors()
	bad.To = "../x"
	calls = nil
	if err := newStore(t, nil, nil, &calls).Apply(context.Background(), []waterfactor.Factors{bad}, nil); err == nil || len(calls) != 0 {
		t.Errorf("err = %v after %d calls, want a refusal before any call", err, len(calls))
	}
	if err := newStore(t, nil, nil, &calls).Apply(context.Background(), nil, nil); err != nil || len(calls) != 0 {
		t.Errorf("nothing to do: err = %v after %d calls", err, len(calls))
	}
}

func TestPointsReadsEveryPage(t *testing.T) {
	var calls []call
	prefix := "projects/demo-medi/databases/(default)/documents/waterFactors/"
	store := newStore(t, []string{
		`{"documents": [{"name": "` + prefix + `3790_-10771"}], "nextPageToken": "next"}`,
		`{"documents": [{"name": "` + prefix + `5130_-11752"}]}`,
	}, []int{http.StatusOK, http.StatusOK}, &calls)
	got, err := store.Points(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []waterfactor.Point{{LatE2: 3790, LonE2: -10771}, {LatE2: 5130, LonE2: -11752}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("points = %+v", got)
	}
	if len(calls) != 2 || !strings.HasSuffix(calls[0].path, "/documents/waterFactors") ||
		!strings.Contains(calls[1].query, "pageToken=next") {
		t.Errorf("calls = %+v", calls)
	}
}

func TestPointsFails(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
	}{
		"refused":      {http.StatusForbidden, `{}`},
		"not json":     {http.StatusOK, `<html>`},
		"not a point":  {http.StatusOK, `{"documents": [{"name": "x/waterFactors/hello"}]}`},
		"out of range": {http.StatusOK, `{"documents": [{"name": "x/waterFactors/9999_0"}]}`},
	}
	for name, tc := range cases {
		var calls []call
		if _, err := newStore(t, []string{tc.body}, []int{tc.status}, &calls).Points(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestLocationsReadsEachStation(t *testing.T) {
	var calls []call
	store := newStore(t, []string{
		`{"documents": [{"name": "x/waterFactors/3790_-10771", "fields": {"station": {"stringValue": "713:CO:SNTL"}}}], "nextPageToken": "next"}`,
		`{"documents": [{"name": "x/waterFactors/5130_-11752", "fields": {"station": {"stringValue": "BC:2A06P"}}}]}`,
	}, []int{http.StatusOK, http.StatusOK}, &calls)
	got, err := store.Locations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []waterfactor.Location{
		{Point: waterfactor.Point{LatE2: 3790, LonE2: -10771}, Station: "713:CO:SNTL"},
		{Point: waterfactor.Point{LatE2: 5130, LonE2: -11752}, Station: "BC:2A06P"},
	}
	if !reflect.DeepEqual(got, want) || !strings.Contains(calls[0].query, "mask.fieldPaths=station") {
		t.Errorf("locations = %+v, query %q", got, calls[0].query)
	}
	calls = nil
	noStation := newStore(t, []string{`{"documents": [{"name": "x/waterFactors/3790_-10771"}]}`}, []int{http.StatusOK}, &calls)
	if got, err := noStation.Locations(context.Background()); err == nil {
		t.Errorf("a document with no station gave %+v and no error", got)
	}
}
