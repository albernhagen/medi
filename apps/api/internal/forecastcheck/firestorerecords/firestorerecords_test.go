package firestorerecords_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/firestorerest/firestoretest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/providers/openmeteo"
	"medi/internal/weather"
)

func ptr[T any](v T) *T { return &v }

func record() forecastcheck.Record {
	return forecastcheck.Record{
		Point:           openmeteo.RoundPoint(37.8986, -107.7123),
		IssueDate:       "2026-12-30",
		TimeZone:        "America/Denver",
		FetchedAt:       time.Date(2026, 12, 30, 12, 31, 0, 0, time.UTC),
		ElevationMeters: 3400,
		Models: map[string]forecastcheck.ModelDays{
			"GfsSeamless": {Water: map[int]float64{0: 0, 14: 0.5}, Snow: map[int]float64{0: 0, 14: 6.25}, Today: weather.DayWeather{
				GustMph: ptr(40.5), WindMph: ptr(12.0), WindFromDeg: ptr(270), LowF: ptr(-3.5), HighF: ptr(21.25), RainIn: ptr(0.0),
				FreezingLowFt: ptr(800.0), FreezingHighFt: ptr(4100.5)}},
			"IconSeamless": {Today: weather.DayWeather{LowF: ptr(5.0)}},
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
				"snowIn": {"mapValue": {"fields": {"0": {"doubleValue": 0}, "14": {"doubleValue": 6.25}}}},
				"today": {"mapValue": {"fields": {"gustMph": {"doubleValue": 40.5}, "windMph": {"doubleValue": 12},
					"windFromDeg": {"doubleValue": 270}, "lowF": {"doubleValue": -3.5}, "highF": {"doubleValue": 21.25},
					"rainIn": {"doubleValue": 0}, "freezingLowFt": {"doubleValue": 800}, "freezingHighFt": {"doubleValue": 4100.5}}}}}}},
			"IconSeamless": {"mapValue": {"fields": {
				"waterIn": {"mapValue": {"fields": {}}}, "snowIn": {"mapValue": {"fields": {}}},
				"today": {"mapValue": {"fields": {"lowF": {"doubleValue": 5}}}}}}},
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
				"snowIn": {"mapValue": {"fields": {"1": {"doubleValue": 3}}}},
				"today": {"mapValue": {"fields": {"rainIn": {"doubleValue": 7}, "windFromDeg": {"integerValue": "270"}}}}}}},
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

// The largest records the job can store, 20 to a read, must stay under the client's cap on one answer. The
// answer is laid out as Firestore sends it, indented by two spaces, and that is most of its size.
func TestWaterAheadReadsAFullBatchOfFullRecords(t *testing.T) {
	const long = 1.0 / 30000 // 0.00003333333333333333, about as long as a stored number gets
	models := map[string]forecastcheck.ModelDays{}
	for _, m := range weather.AllModels {
		days := forecastcheck.ModelDays{Water: map[int]float64{}, Snow: map[int]float64{}, Today: weather.DayWeather{
			GustMph: ptr(long), WindMph: ptr(long), WindFromDeg: ptr(359), LowF: ptr(-long), HighF: ptr(-long), RainIn: ptr(long),
			FreezingLowFt: ptr(long), FreezingHighFt: ptr(long)}}
		for day := range forecastcheck.MaxDaysAhead + 1 {
			days.Water[day], days.Snow[day] = long, long
		}
		models[m.ID] = days
	}
	stored := map[string]map[string]any{} // fields by document ID
	var answers []int                     // the size of each answer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			var doc struct{ Fields map[string]any }
			if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
				t.Error(err)
			}
			stored[path.Base(r.URL.Path)] = doc.Fields
			return
		}
		var request struct {
			Documents []string
			Mask      struct{ FieldPaths []string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		var found []any
		for _, name := range request.Documents {
			fields := map[string]any{}
			for _, f := range request.Mask.FieldPaths {
				fields[f] = stored[path.Base(name)][f]
			}
			found = append(found, map[string]any{"readTime": "2026-12-30T14:50:00.123456Z", "found": map[string]any{"name": name,
				"fields": fields, "createTime": "2026-12-30T14:50:00.123456Z", "updateTime": "2026-12-30T14:50:00.123456Z"}})
		}
		body, err := json.MarshalIndent(found, "", "  ")
		if err != nil {
			t.Error(err)
		}
		answers = append(answers, len(body))
		_, _ = w.Write(body)
	}))
	defer server.Close()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "a-project-id-of-thirty-letters", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorerecords.New(client, time.Now)
	var dates []string
	for day := range 20 {
		r := record()
		r.IssueDate, r.Models = time.Date(2026, 12, 1+day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), models
		if err := store.Put(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		dates = append(dates, r.IssueDate)
	}
	got, err := store.WaterAhead(context.Background(), 3790, -10771, dates, 1)
	if err != nil {
		t.Fatalf("%v; answers of %v bytes, the cap is %d", err, answers, firestorerest.MaxBodyBytes)
	}
	if len(answers) != 1 {
		t.Errorf("%d reads, want one for 20 records", len(answers))
	}
	t.Logf("one answer of %d bytes", answers[0])
	for _, d := range dates {
		if len(got[d]) != len(weather.AllModels) || got[d][weather.ModelGfsSeamless] != long {
			t.Errorf("%s = %v, want every model's water", d, got[d])
		}
	}
}

func TestDaysZeroReturnsOnlyTheIssueDatesOwnValues(t *testing.T) {
	docs := map[string]json.RawMessage{}
	largest := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			var doc struct{ Fields json.RawMessage }
			if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
				t.Error(err)
			}
			docs["forecastRecords/"+path.Base(r.URL.Path)] = doc.Fields
			return
		}
		answer := httptest.NewRecorder()
		firestoretest.AnswerRange(answer, r, docs)
		largest = max(largest, answer.Body.Len())
		w.WriteHeader(answer.Code)
		_, _ = w.Write(answer.Body.Bytes())
	}))
	defer server.Close()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: strings.TrimPrefix(server.URL, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	ctx, store := context.Background(), firestorerecords.New(client, time.Now)
	put := func(r forecastcheck.Record) {
		if err := store.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	put(record())
	elsewhere := record()
	elsewhere.Point = openmeteo.RoundPoint(37.90, -107.72)
	put(elsewhere)

	got, err := store.DaysZero(ctx, 3790, -10771, "2026-12-29", "2026-12-31")
	today := record().Models["GfsSeamless"].Today
	want := map[string]map[string]forecastcheck.DayZero{"2026-12-30": {
		"GfsSeamless":  {WaterIn: ptr(0.0), SnowIn: ptr(0.0), DayWeather: today},
		"IconSeamless": {DayWeather: weather.DayWeather{LowF: ptr(5.0)}},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}

	// The largest records the job can store: a page of them must stay under the client's cap.
	const long = 1.0 / 30000
	full := record()
	for _, m := range weather.AllModels {
		days := forecastcheck.ModelDays{Water: map[int]float64{}, Snow: map[int]float64{}, Today: today}
		for day := range forecastcheck.MaxDaysAhead + 1 {
			days.Water[day], days.Snow[day] = long, long
		}
		full.Models[m.ID] = days
	}
	for day := range 30 {
		full.IssueDate = time.Date(2027, 1, 1+day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		put(full)
	}
	got, err = store.DaysZero(ctx, 3790, -10771, "2027-01-01", "2027-01-30")
	if err != nil || len(got) != 30 || len(got["2027-01-30"]) != len(weather.AllModels) || largest > firestorerest.MaxBodyBytes/2 {
		t.Errorf("%d days, %v, the largest answer %d bytes", len(got), err, largest)
	}
}
