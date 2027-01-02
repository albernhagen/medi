package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
)

func TestHandleGetAvalancheMap_GivenAnyOtherAccount_ThenNoFieldReportShowsThatCAICHasThem(t *testing.T) {
	for _, caics := range []int{3, 600} {
		for _, include := range []string{"&include=reports", "&include=onlyReports"} {
			app := newMapTestApp(t, caics)
			mine := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap+include, ""))
			if mine.FieldReports == nil || mine.FieldReports.Count < caics || mine.FieldReports.Grouped != (caics > 500) || len(mine.Sources) != 2 {
				t.Fatalf("the reader's field reports: %+v", mine.FieldReports)
			}
			got := callAs(app, "friend@example.com", http.MethodGet, westernMap+include, "")
			// The same answer, byte for byte, as from a log that never heard of CAIC.
			app.avalancheLog = newTestAvalancheLog(avcanlogtest.Samples{Now: activityNow}, app.logger)
			want := callAs(app, "friend@example.com", http.MethodGet, westernMap+include, "")
			if got.Body.String() != want.Body.String() || mapBody(t, got).FieldReports.Count == 0 || strings.Contains(got.Body.String(), "caic") {
				t.Errorf("%d of CAIC's, %s: got %s, want %s", caics, include, got.Body, want.Body)
			}
		}
	}
}

func TestHandleGetAvalancheMap_GivenItIncludesReports_ThenEachOnceWithItsSignsAndPlace(t *testing.T) {
	app := newMapTestApp(t, 1)
	if body := callAs(app, "owner@example.com", http.MethodGet, westernMap, "").Body.String(); strings.Contains(body, "fieldReport") {
		t.Errorf("not asked for: %s", body)
	}
	body := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap+"&include=reports", ""))
	if body.FieldReports == nil || body.FieldReports.Grouped || body.FieldReports.Count != len(body.FieldReports.Reports) || len(body.FieldReports.Groups) != 0 {
		t.Fatalf("field reports = %+v", body.FieldReports)
	}
	listed := map[string]MapFieldReportResponse{}
	for _, r := range body.FieldReports.Reports {
		listed[r.ID] = r
	}
	if got, want := listed["report-0"], toMapFieldReport(avalanchelog.MapReport{Source: "caic", ReportID: "report-0", ObservedOn: "2026-12-20",
		Latitude: 39.5, Longitude: -106, Signs: []avalanchelog.Sign{{Code: avalanchelog.SignCollapsing}},
		Detail: avalanchelog.Detail{URL: "https://example.invalid/caic", Text: "<b>Whumpf</b>", ApproximateLocation: true}}); got != want ||
		!got.Collapsing || got.Cracking || got.NoSigns || !got.ApproximateLocation {
		t.Errorf("got %+v, want %+v", got, want)
	}
	signs := false
	for _, a := range body.Avalanches {
		if _, twice := listed[a.ReportID]; twice {
			t.Errorf("%s is an avalanche and a field report", a.ID)
		}
		if a.Source == "avcan" && (a.FieldReport == nil || a.FieldReport.ID != a.ReportID || a.FieldReport.Date != a.Date) {
			t.Errorf("%s has the field report %+v", a.ID, a.FieldReport)
		}
		signs = signs || (a.FieldReport != nil && (a.FieldReport.Cracking || a.FieldReport.Collapsing))
	}
	if !signs {
		t.Error("no avalanche's field report noted cracking or collapsing")
	}
	only := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap+"&include=onlyReports", ""))
	if len(only.Avalanches) != 0 || only.FieldReports.Count <= body.FieldReports.Count {
		t.Errorf("only reports: %d avalanches, %d field reports of %d", len(only.Avalanches), only.FieldReports.Count, body.FieldReports.Count)
	}
}

// caicFieldReport is a made-up field report of CAIC's, as its adapter stores it.
func caicFieldReport(i int) avalanchelog.Report {
	id := fmt.Sprint("report-", i)
	return avalanchelog.Report{Source: avalanchelog.CAIC, SourceID: id, ReportID: id, ObservedOn: "2026-12-20", URL: "https://example.invalid/caic",
		Latitude: 39.5, Longitude: -106, ApproximateLocation: true, Text: "<b>Whumpf</b>", Signs: []avalanchelog.Sign{{Code: avalanchelog.SignCollapsing}}}
}
