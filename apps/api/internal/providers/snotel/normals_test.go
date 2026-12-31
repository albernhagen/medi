package snotel

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// data_red_mountain_normals.json is the live answer for station 713 on 2026-12-30 (MEDI-473).

func TestGetDailyDataWithNormals_AsksForCentralTendenciesAndReadsThem(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data_red_mountain_normals.json", &query, &path))
	data, err := c.GetDailyDataWithNormals("713:CO:SNTL", []string{WaterEquivalentElement}, "2026-12-27", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	want := "beginDate=2026-12-27&centralTendencyType=ALL&duration=DAILY&elements=WTEQ&endDate=2026-12-29&periodRef=END&stationTriplets=713%3ACO%3ASNTL"
	if path != "/data" || query != want {
		t.Errorf("request = %s?%s", path, query)
	}
	el := data[0].Data[0]
	if el.TimingCentralTendencies == nil || el.TimingCentralTendencies.MedianPeak == nil {
		t.Fatalf("timing = %+v", el.TimingCentralTendencies)
	}
	if p := el.TimingCentralTendencies.MedianPeak; p.Month != 4 || p.Day != 25 || p.Value == nil || *p.Value != 25 {
		t.Errorf("median peak = %+v", p)
	}
	last := el.Values[2]
	if last.Date != "2026-12-29" || *last.Value != 11.8 || last.Median == nil || *last.Median != 9.5 || *last.Average != 9.3 {
		t.Errorf("last value = %+v", last)
	}
}

func TestGetDailyDataWithNormals_AbsentNormalsAreNil(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"stationTriplet":"1:CO:SNTL","data":[{"stationElement":{"elementCode":"WTEQ"},"values":[{"date":"2026-12-29","value":3.1}]}]}]`))
	})
	data, err := c.GetDailyDataWithNormals("1:CO:SNTL", []string{WaterEquivalentElement}, "2026-12-27", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	el := data[0].Data[0]
	if el.TimingCentralTendencies != nil || el.Values[0].Median != nil || el.Values[0].Average != nil {
		t.Errorf("element = %+v, want no normals", el)
	}
}

func TestGetDailyRecord_AsksForTheRangeWithoutNormals(t *testing.T) {
	var query, path string
	c := newTestClient(t, serveFile(t, "data_red_mountain_normals.json", &query, &path))
	if _, err := c.GetDailyRecord("713:CO:SNTL", WaterEquivalentElement, RecordBegin, "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	want := "beginDate=1979-10-01&duration=DAILY&elements=WTEQ&endDate=2026-12-30&periodRef=END&stationTriplets=713%3ACO%3ASNTL"
	if path != "/data" || query != want {
		t.Errorf("request = %s?%s", path, query)
	}
}

// recordBody is a valid answer of about size bytes.
func recordBody(size int) []byte {
	head := `[{"stationTriplet":"713:CO:SNTL","data":[{"stationElement":{"elementCode":"WTEQ"},"values":[`
	var b strings.Builder
	b.WriteString(head)
	for i := 0; b.Len() < size; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"date":"2000-01-01","value":%d.5}`, i%40)
	}
	b.WriteString("]}]}]")
	return []byte(b.String())
}

func TestGetDailyRecord_TakesAnAnswerOver1MBAndRefusesOneOver4MB(t *testing.T) {
	body := recordBody(1_100_000)
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	if _, err := c.GetDailyRecord("713:CO:SNTL", WaterEquivalentElement, RecordBegin, "2026-12-30"); err != nil {
		t.Errorf("a 1.1 MB record: %v", err)
	}
	if _, err := c.GetDailyData("713:CO:SNTL", []string{WaterEquivalentElement}, RecordBegin, "2026-12-30"); err == nil {
		t.Error("GetDailyData took a 1.1 MB answer: its 1 MB cap changed")
	}
	big := recordBody(4<<20 + 10)
	c = newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(big) })
	if _, err := c.GetDailyRecord("713:CO:SNTL", WaterEquivalentElement, RecordBegin, "2026-12-30"); err == nil {
		t.Error("took an answer over 4 MB")
	}
}

func TestGetDailyRecordAndNormals_RefuseABadTripletOrElementWithoutARequest(t *testing.T) {
	c := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("made a request") })
	if _, err := c.GetDailyRecord("713:CO:SCAN", WaterEquivalentElement, RecordBegin, "2026-12-30"); !errors.Is(err, ErrInvalidTriplet) {
		t.Errorf("record triplet: err = %v", err)
	}
	if _, err := c.GetDailyRecord("713:CO:SNTL", "WTEQ&x=1", RecordBegin, "2026-12-30"); !errors.Is(err, ErrInvalidElement) {
		t.Errorf("record element: err = %v", err)
	}
	if _, err := c.GetDailyDataWithNormals("x", []string{WaterEquivalentElement}, "a", "b"); !errors.Is(err, ErrInvalidTriplet) {
		t.Errorf("normals triplet: err = %v", err)
	}
}
