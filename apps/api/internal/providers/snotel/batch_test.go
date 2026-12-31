package snotel

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestGetWaterStations_AsksForActiveSnotelWaterAndPrecipitationStations(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "stations.json", &query, &path))
	stations, err := c.GetWaterStations()
	if err != nil {
		t.Fatal(err)
	}
	if path != "/stations" || query != "activeOnly=true&elements=WTEQ%2CPREC&stationTriplets=%2A%3A%2A%3ASNTL" {
		t.Errorf("request = %s?%s", path, query)
	}
	if len(stations) != 2 {
		t.Fatalf("got %d stations", len(stations))
	}
}

func TestGetDailyDataBatch_AsksForEveryStationInOneRequest(t *testing.T) {
	var got url.Values
	var path string
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		path, got = r.URL.Path, r.URL.Query()
		_, _ = w.Write([]byte(`[{"stationTriplet":"713:CO:SNTL","data":[{"stationElement":{"elementCode":"PREC"},"values":[{"date":"2026-12-28","value":10.2}]}]}]`))
	})
	data, err := c.GetDailyDataBatch([]string{"713:CO:SNTL", "672:WA:SNTL"}, []string{WaterEquivalentElement, PrecipitationElement}, "2026-12-21", "2026-12-28")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || path != "/data" {
		t.Fatalf("calls = %d, path = %s", calls, path)
	}
	if got.Get("stationTriplets") != "713:CO:SNTL,672:WA:SNTL" || got.Get("elements") != "WTEQ,PREC" ||
		got.Get("duration") != "DAILY" || got.Get("beginDate") != "2026-12-21" || got.Get("endDate") != "2026-12-28" ||
		got.Get("periodRef") != "END" {
		t.Errorf("query = %v", got)
	}
	if len(data) != 1 || data[0].Data[0].Values[0].Value == nil || *data[0].Data[0].Values[0].Value != 10.2 {
		t.Errorf("data = %+v", data)
	}
}

func TestGetDailyDataBatch_RefusesBadInputWithoutARequest(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})
	tooMany := make([]string, MaxBatchTriplets+1)
	for i := range tooMany {
		tooMany[i] = "713:CO:SNTL"
	}
	cases := []struct {
		name     string
		triplets []string
		elements []string
		want     error
	}{
		{"no stations", nil, []string{PrecipitationElement}, ErrBatchSize},
		{"too many stations", tooMany, []string{PrecipitationElement}, ErrBatchSize},
		{"not SNOTEL", []string{"713:CO:SNTL", "1234:CO:SCAN"}, []string{PrecipitationElement}, ErrInvalidTriplet},
		{"injected", []string{"713:CO:SNTL&elements=X"}, []string{PrecipitationElement}, ErrInvalidTriplet},
		{"bad element", []string{"713:CO:SNTL"}, []string{"PRES"}, ErrInvalidElement},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.GetDailyDataBatch(tc.triplets, tc.elements, "2026-12-21", "2026-12-28")
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestGetDailyDataBatch_RefusesAnOversizedOrMalformedBody(t *testing.T) {
	big := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("[" + strings.Repeat(" ", maxBatchBytes) + "]"))
	})
	if _, err := big.GetDailyDataBatch([]string{"713:CO:SNTL"}, []string{PrecipitationElement}, "2026-12-21", "2026-12-28"); err == nil {
		t.Error("an oversized body was accepted")
	}
	bad := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"not":"a list"`))
	})
	if _, err := bad.GetDailyDataBatch([]string{"713:CO:SNTL"}, []string{PrecipitationElement}, "2026-12-21", "2026-12-28"); err == nil {
		t.Error("a malformed body was accepted")
	}
}

func TestGetDailyDataForMap_AsksFor60StationsInOneRequestAndNoMore(t *testing.T) {
	var got url.Values
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		got = r.URL.Query()
		_, _ = w.Write([]byte(`[]`))
	})
	triplets := make([]string, MaxMapTriplets)
	for i := range triplets {
		triplets[i] = strconv.Itoa(i+1) + ":CO:SNTL"
	}
	elements := []string{SnowDepthElement, WaterEquivalentElement}
	if _, err := c.GetDailyDataForMap(triplets, elements, "2026-12-23", "2026-12-27"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || got.Get("stationTriplets") != strings.Join(triplets, ",") || got.Get("elements") != "SNWD,WTEQ" ||
		got.Get("beginDate") != "2026-12-23" || got.Get("endDate") != "2026-12-27" {
		t.Errorf("calls = %d, query = %v", calls, got)
	}
	for name, bad := range map[string][]string{"none": nil, "61": append(triplets, "61:CO:SNTL")} {
		if _, err := c.GetDailyDataForMap(bad, elements, "2026-12-23", "2026-12-27"); !errors.Is(err, ErrBatchSize) {
			t.Errorf("%s: err = %v, want ErrBatchSize", name, err)
		}
	}
	if calls != 1 {
		t.Errorf("calls = %d, want the bad batches to make none", calls)
	}
}
