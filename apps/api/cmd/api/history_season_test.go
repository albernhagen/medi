package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/history"
	"medi/internal/mockseason"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/timezone"
)

// seededSeason starts the made-up data stack's history anew and asks the route for the whole season of one area. Only
// the station is a stub: cmd/mockproviders tests the readings its stand-ins give.
func seededSeason(t *testing.T, area mockseason.Area) (string, map[string]any) {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC) }
	client, host := firestoreInMemory(t)
	transport := http.DefaultTransport
	http.DefaultTransport = refuseOtherHosts{host: host, next: transport, t: t}
	defer func() { http.DefaultTransport = transport }()
	tz, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	stores := mockseason.Stores{Avalanches: firestorehistory.New(client, now), Forecasts: firestorerecords.New(client, now), Summaries: firestoresummaries.New(client)}
	if err := mockseason.Seed(t.Context(), stores, now()); err != nil {
		t.Fatal(err)
	}
	app := newMeTestApp(t, authtest.Keys{})
	app.historyService = history.NewService(firestorehistory.New(client, now), firestorerecords.New(client, now), firestoresummaries.New(client),
		stubStationHistory{}, tz, slog.New(slog.DiscardHandler), now)
	w, body := getHistory(t, app, fmt.Sprintf("?latitude=%v&longitude=%v&from=2026-10-01&to=2026-12-31", area.Latitude, area.Longitude))
	if w.Code != http.StatusOK {
		t.Fatalf("%s: status = %d: %s", area.Name, w.Code, w.Body)
	}
	return w.Body.String(), body
}

func TestGetHistory_GivenTheMadeUpSeason_ThenEveryDayAndTheWholeStory(t *testing.T) {
	missing := map[string]bool{"2026-11-24": true, "2026-11-25": true, "2026-12-02": true}
	for i, area := range mockseason.Areas {
		first, body := seededSeason(t, area)
		if second, _ := seededSeason(t, area); second != first {
			t.Errorf("%s: a second start answers something else", area.Name)
		}
		canada := i == 1
		days := body["days"].([]any)
		if len(days) != 92 {
			t.Fatalf("%s: %d days, want 92", area.Name, len(days))
		}
		early := 0
		for _, d := range days {
			day := d.(map[string]any)
			date := day["date"].(string)
			weather := part(t, day, "weather")
			for _, value := range []string{"gustMph", "windFrom", "lowF", "highF", "freezingLowFeet", "waterInches", "snowInches"} {
				if weather[value] == nil {
					t.Errorf("%s %s has no %s", area.Name, date, value)
				}
			}
			if (day["avalanche"] == nil) != missing[date] || day["hasSummary"] == missing[date] {
				t.Errorf("%s %s: avalanche %v, summary %v", area.Name, date, day["avalanche"], day["hasSummary"])
			}
			if day["avalanche"] == nil {
				continue
			}
			upper := part(t, part(t, part(t, day, "avalanche"), "danger"), "upper")
			if upper["rating"] == "earlySeason" && upper["level"] == nil {
				early++
			}
		}
		if want := map[bool]int{true: 43}[canada]; early != want {
			t.Errorf("%s: %d early-season days, want %d", area.Name, early, want)
		}

		season := part(t, body, "season")
		var high []string
		for _, d := range season["highDays"].([]any) {
			high = append(high, d.(map[string]any)["date"].(string))
		}
		if fmt.Sprint(high) != "[2026-12-09 2026-12-10 2026-12-11]" {
			t.Errorf("%s: High on %v", area.Name, high)
		}
		slab := false
		for _, p := range season["problems"].([]any) {
			run := p.(map[string]any)
			slab = slab || run["name"] == "Persistent Slab" && run["firstDay"] == "2026-12-08" && run["currentDays"] == 24.0
		}
		if !slab {
			t.Errorf("%s: no persistent slab from December 8 to today: %v", area.Name, season["problems"])
		}
	}
}
