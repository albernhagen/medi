package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/caiclog/caicfeedtest"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/invites"
)

// westernMap holds the made-up avalanches of both sources, for a month.
const westernMap = "/avalanche/map?west=-125&south=36&east=-101&north=52&from=2026-11-26&to=2026-12-26"

func mapBody(t *testing.T, w *httptest.ResponseRecorder) AvalancheMapResponse {
	t.Helper()
	var body AvalancheMapResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
		t.Fatalf("status = %d, %v: %s", w.Code, err, w.Body)
	}
	return body
}

// newMapTestApp serves Avalanche Canada's made-up reports and some CAIC avalanches. The owner reads CAIC's.
func newMapTestApp(t *testing.T, caics int) *App {
	t.Helper()
	people := &memoryInvites{emails: []string{"owner@example.com", "friend@example.com"}}
	app, _ := newCAICTestApp(t, people, "owner@example.com")
	store := memorylog.New()
	size := 4.0
	for i := range caics {
		_ = store.Save(t.Context(), []avalanchelog.Report{{Source: avalanchelog.CAIC, SourceID: fmt.Sprint("c", i), ObservedOn: "2026-12-20",
			Latitude: 39.5, Longitude: -106, Avalanches: []avalanchelog.Avalanche{{DestructiveSize: &size, Trigger: avalanchelog.TriggerNatural}}}})
	}
	_ = store.UpdateState(t.Context(), avalanchelog.CAIC, func(avalanchelog.State) (avalanchelog.State, bool) {
		return avalanchelog.State{CollectedAt: activityNow()}, true
	})
	app.avalancheLog = newAvalancheLog(avalancheFeeds{canada: avcanlogtest.Samples{Now: activityNow}, colorado: caicfeedtest.New(t).Client()},
		caicfeedtest.UserAgent, app.logger, store, activityNow)
	return app
}

func TestHandleGetAvalancheMap_GivenTheSamples_ThenEachAvalancheThePatternAndTheCredit(t *testing.T) {
	app := newMapTestApp(t, 0)
	w := callAs(app, "friend@example.com", http.MethodGet, westernMap, "")
	body := mapBody(t, w)
	if body.Grouped || len(body.Avalanches) == 0 || body.Summary.Avalanches != len(body.Avalanches) || len(body.Summary.Rose) == 0 || !strings.Contains(w.Body.String(), `"groups":[]`) {
		t.Fatalf("body = %s", w.Body)
	}
	// The map counts avalanches, so a count of reports would always be 0.
	if strings.Contains(w.Body.String(), `"reports`) {
		t.Errorf("the map's answer counts reports: %s", w.Body)
	}
	var found bool
	for _, a := range body.Avalanches {
		if a.Date == "2026-12-25" && a.Problem == "stormSlab" {
			found = true
			if a.Source != "avcan" || a.ID != a.ReportID+".1" || a.URL != "https://avalanche.ca/min" || *a.Size != 2.5 || a.Trigger != "person" || a.Type != "slab" ||
				strings.Join(a.Aspects, " ") != "N NE" || strings.Join(a.Elevations, " ") != "aboveTreeline" || a.Text == "" || a.Latitude == 0 || a.Longitude == 0 {
				t.Errorf("avalanche = %+v", a)
			}
		}
	}
	months := 0
	for _, m := range body.Summary.Months {
		months += m.Count
	}
	if !found || months != body.Summary.Avalanches {
		t.Errorf("found %v, %d avalanches by month: %s", found, months, w.Body)
	}
	if len(body.Sources) != 1 || body.Sources[0].ID != "avcan" || body.Sources[0].CollectedAt == nil {
		t.Errorf("sources = %+v", body.Sources)
	}

	filtered := mapBody(t, callAs(app, "friend@example.com", http.MethodGet, westernMap+"&size=2.5&trigger=person&aspect=NE&elevation=aboveTreeline&month=12", ""))
	if len(filtered.Avalanches) != 1 || filtered.Avalanches[0].Date != "2026-12-25" || filtered.Summary.Avalanches != 1 {
		t.Errorf("filtered = %+v", filtered)
	}
}

func TestHandleGetAvalancheMap_GivenAnyOtherAccount_ThenNothingShowsThatCAICHasRecords(t *testing.T) {
	for _, caics := range []int{3, 600} {
		app := newMapTestApp(t, caics)
		reader := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap, ""))
		if len(reader.Sources) != 2 || reader.Sources[1].ID != "caic" || *reader.Summary.LargestSize != 4 || reader.Summary.Avalanches <= caics ||
			reader.Grouped != (caics > 500) || (len(reader.Groups) > 0) != (caics > 500) {
			t.Fatalf("the reader's: %d avalanches, sources %+v", reader.Summary.Avalanches, reader.Sources)
		}
		got := callAs(app, "friend@example.com", http.MethodGet, westernMap, "")
		// The same answer, byte for byte, as from a log that never heard of CAIC.
		app.avalancheLog = newTestAvalancheLog(avcanlogtest.Samples{Now: activityNow}, app.logger)
		if want := callAs(app, "friend@example.com", http.MethodGet, westernMap, ""); got.Body.String() != want.Body.String() || len(mapBody(t, got).Avalanches) == 0 {
			t.Errorf("got %s, want %s", got.Body, want.Body)
		}
		if header := got.Header().Get("Cache-Control"); header != "private, no-store" {
			t.Errorf("Cache-Control = %q", header)
		}
	}
	// A reader who is no longer one, within the time an answer is kept.
	app := newMapTestApp(t, 3)
	callAs(app, "owner@example.com", http.MethodGet, westernMap, "")
	app.invitesService = invites.NewService(invites.Options{Store: &memoryInvites{}, Logger: app.logger})
	if body := mapBody(t, callAs(app, "owner@example.com", http.MethodGet, westernMap, "")); len(body.Sources) != 1 {
		t.Errorf("sources = %+v", body.Sources)
	}
}

func TestHandleGetAvalancheMap_GivenAWrongRequest_Then400WithAPlainReason(t *testing.T) {
	app := newMapTestApp(t, 0)
	const box, days = "west=-125&south=36&east=-101&north=52", "&from=2026-11-26&to=2026-12-26"
	for query, want := range map[string]string{
		"": "west, south, east and north must be numbers",
		"west=a&south=36&east=-101&north=52" + days:    "west, south, east and north must be numbers",
		"west=NaN&south=36&east=-101&north=52" + days:  "west and east -180 to 180",
		"west=-101&south=36&east=-125&north=52" + days: "west less than east",
		"west=-180&south=36&east=-50&north=52" + days:  "too large",
		box:                                    "from and to must be days",
		box + "&from=2026-12-26&to=2026-11-26": "from must not be after to",
		box + days + "&size=big":               "size must be 1 to 5",
		box + days + "&size=0":                 "size must be 1 to 5",
		box + days + "&month=0":                "month must be 1 to 12",
		box + days + "&month=june":             "month must be 1 to 12",
		box + days + "&trigger=AS":             "trigger must be natural",
		box + days + "&aspect=north":           "aspect must be N",
		box + days + "&elevation=up":           "elevation must be belowTreeline",
	} {
		w := callAs(app, "friend@example.com", http.MethodGet, "/avalanche/map?"+query, "")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%q: %d %s, want %q", query, w.Code, w.Body, want)
		}
	}
	app.avalancheLog = stubAvalancheLog{err: errors.New("firestore answered 503")}
	w := callAs(app, "friend@example.com", http.MethodGet, westernMap, "")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"store_unavailable"`) || strings.Contains(w.Body.String(), "firestore") {
		t.Errorf("a broken store: %d %s", w.Code, w.Body)
	}
}
