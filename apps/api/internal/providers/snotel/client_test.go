package snotel

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The fixtures follow the shapes checked live on 2026-12-27 (MEDI-191). Station coordinates are set so the
// distances match the ones seen then: 713 is 0.5 miles from (37.8989, -107.7128) and 672 is 3.5 miles from
// (47.42, -121.41).

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test")
	c.baseURL = srv.URL
	return c
}

func serveFile(t *testing.T, name string, gotQuery *string, gotPath *string) http.HandlerFunc {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		*gotPath = r.URL.Path
		*gotQuery = r.URL.RawQuery
		if r.Header.Get("User-Agent") != "medi-test" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write(body)
	}
}

func TestGetSnowDepthStations_AsksForActiveSnotelSnowDepthStations(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "stations.json", &query, &path))
	stations, err := c.GetSnowDepthStations()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/stations" || query != "activeOnly=true&elements=SNWD&stationTriplets=%2A%3A%2A%3ASNTL" {
		t.Errorf("request = %s?%s", path, query)
	}
	if len(stations) != 2 {
		t.Fatalf("got %d stations", len(stations))
	}
	s := stations[0]
	if s.StationTriplet != "713:CO:SNTL" || s.StationID != "713" || s.Name != "Red Mountain Pass" ||
		s.Elevation != 11060 || s.Latitude != 37.89168 || s.Longitude != -107.71389 || s.DataTimeZone != -8 {
		t.Errorf("station = %+v", s)
	}
}

func TestGetDailySnowDepth_AsksForDailySnowDepthInTheRange(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data.json", &query, &path))
	data, err := c.GetDailySnowDepth("713:CO:SNTL", "2026-12-14", "2026-12-27")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/data" ||
		query != "beginDate=2026-12-14&duration=DAILY&elements=SNWD&endDate=2026-12-27&periodRef=END&stationTriplets=713%3ACO%3ASNTL" {
		t.Errorf("request = %s?%s", path, query)
	}
	if len(data) != 1 || len(data[0].Data) != 1 {
		t.Fatalf("data = %+v", data)
	}
	el := data[0].Data[0]
	if el.StationElement.ElementCode != "SNWD" || el.StationElement.StoredUnitCode != "in" || len(el.Values) != 13 {
		t.Errorf("element = %+v", el)
	}
	if v := el.Values[0]; v.Date != "2026-12-14" || v.Value == nil || *v.Value != 40 {
		t.Errorf("first value = %+v", v)
	}
}

func TestGetDailySnowDepth_RefusesAnotherNetworkWithoutARequest(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("made a request") })
	for _, triplet := range []string{"713:CO:SCAN", "713:CO:SNTL&x=1", "", "*:*:SNTL"} {
		if _, err := c.GetDailySnowDepth(triplet, "2026-12-14", "2026-12-27"); !errors.Is(err, ErrInvalidTriplet) {
			t.Errorf("%q: err = %v, want ErrInvalidTriplet", triplet, err)
		}
	}
}

func TestGet_ErrorStatusAndBadJSONFail(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"500":      func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusInternalServerError) },
		"bad json": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := newTestClient(t, handler).GetSnowDepthStations(); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestGet_TooLargeBodyFails(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[" + strings.Repeat(" ", maxDataBytes) + "]"))
	})
	if _, err := c.GetDailySnowDepth("713:CO:SNTL", "2026-12-14", "2026-12-27"); err == nil {
		t.Error("want an error for a body over the cap")
	}
}

func TestHTTPSOnly_RefusesARedirectToHTTP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	if httpsOnly(req, nil) == nil {
		t.Error("want an error for http")
	}
	req = httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	if err := httpsOnly(req, nil); err != nil {
		t.Errorf("https: %v", err)
	}
}

func TestGetDailyData_AsksForEveryElementInOneRequest(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data_red_mountain_measurements.json", &query, &path))
	data, err := c.GetDailyData("713:CO:SNTL", []string{SnowDepthElement, WaterEquivalentElement, AirTempObservedElement}, "2026-12-17", "2026-12-27")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/data" ||
		query != "beginDate=2026-12-17&duration=DAILY&elements=SNWD%2CWTEQ%2CTOBS&endDate=2026-12-27&periodRef=END&stationTriplets=713%3ACO%3ASNTL" {
		t.Errorf("request = %s?%s", path, query)
	}
	if len(data) != 1 || len(data[0].Data) != 3 {
		t.Fatalf("data = %+v", data)
	}
	units := map[string]string{}
	for _, el := range data[0].Data {
		units[el.StationElement.ElementCode] = el.StationElement.StoredUnitCode
		if len(el.Values) != 10 || el.Values[9].Date != "2026-12-26" {
			t.Errorf("%s values = %+v", el.StationElement.ElementCode, el.Values)
		}
	}
	if units["SNWD"] != "in" || units["WTEQ"] != "in" || units["TOBS"] != "degF" {
		t.Errorf("units = %v", units)
	}
}

func TestGetDailyData_AsksForTheDaysMeasuredPrecipitation(t *testing.T) {
	var query string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`[{"stationTriplet":"713:CO:SNTL","data":[{"stationElement":{"elementCode":"PRCP","storedUnitCode":"in"},"values":[{"date":"2026-12-26","value":0.4}]}]}]`))
	})
	data, err := c.GetDailyData("713:CO:SNTL", []string{PrecipIncrementElement}, "2026-12-26", "2026-12-26")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "elements=PRCP") {
		t.Errorf("query = %s", query)
	}
	if len(data) != 1 || len(data[0].Data) != 1 || *data[0].Data[0].Values[0].Value != 0.4 {
		t.Errorf("data = %+v", data)
	}
}

func TestGetDailyData_RefusesAnUnknownElementWithoutARequest(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("made a request") })
	for _, elements := range [][]string{nil, {"PRES"}, {"SNWD", "SNWD&x=1"}} {
		if _, err := c.GetDailyData("713:CO:SNTL", elements, "2026-12-17", "2026-12-27"); !errors.Is(err, ErrInvalidElement) {
			t.Errorf("%q: err = %v, want ErrInvalidElement", elements, err)
		}
	}
}

func TestGetSnowDepthStations_ReadsTheRecordedListNearRedMountainPass(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "stations_red_mountain.json", &query, &path))
	stations, err := c.GetSnowDepthStations()
	if err != nil {
		t.Fatal(err)
	}
	if len(stations) != 6 || stations[0].StationTriplet != "713:CO:SNTL" || stations[0].Elevation != 11060 {
		t.Errorf("stations = %+v", stations)
	}
}

// TestGetDailyData_ReadsARecordedLiveAnswer decodes an answer recorded from the real AWDB API on 2026-12-29
// (713:CO:SNTL, SNWD, WTEQ and TOBS, 2026-12-19 to 2026-12-29). The other sample's values are made up to
// cover edge cases; this one pins the live shape: one entry per station with one data entry per element.
func TestGetDailyData_ReadsARecordedLiveAnswer(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data_red_mountain_live.json", &query, &path))
	data, err := c.GetDailyData("713:CO:SNTL", []string{SnowDepthElement, WaterEquivalentElement, AirTempObservedElement}, "2026-12-19", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 || data[0].StationTriplet != "713:CO:SNTL" || len(data[0].Data) != 3 {
		t.Fatalf("data = %+v", data)
	}
	last := map[string]Value{}
	for _, el := range data[0].Data {
		if len(el.Values) == 0 {
			t.Fatalf("%s has no values", el.StationElement.ElementCode)
		}
		last[el.StationElement.ElementCode] = el.Values[len(el.Values)-1]
	}
	for code, want := range map[string]float64{"SNWD": 43, "WTEQ": 11.9, "TOBS": 11.1} {
		got := last[code]
		if got.Date != "2026-12-28" || got.Value == nil || *got.Value != want {
			t.Errorf("%s newest = %+v, want %v on 2026-12-28", code, got, want)
		}
	}
}

// TestGetDailyData_AsksForTheDaysHighAndLow uses the recorded live answer's depth and water, with high and low
// temperatures made up in the same shape: the build sandbox can't reach AWDB to record them (MEDI-682).
func TestGetDailyData_AsksForTheDaysHighAndLow(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data_red_mountain_history.json", &query, &path))
	data, err := c.GetDailyData("713:CO:SNTL", []string{SnowDepthElement, WaterEquivalentElement, AirTempMaxElement, AirTempMinElement},
		"2026-12-19", "2026-12-28")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "elements=SNWD%2CWTEQ%2CTMAX%2CTMIN") {
		t.Errorf("query = %s", query)
	}
	if len(data) != 1 || len(data[0].Data) != 4 {
		t.Fatalf("data = %+v", data)
	}
	if high := data[0].Data[2]; high.StationElement.ElementCode != "TMAX" || *high.Values[0].Value != 28.4 || high.Values[7].Value != nil {
		t.Errorf("highs = %+v, want 28.4 first and a null on the eighth day", high)
	}
}
