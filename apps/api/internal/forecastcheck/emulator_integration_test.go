//go:build integration

package forecastcheck_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
)

type fetcher []byte

func (f fetcher) GetForecastRaw(float64, float64, float64, int, string) ([]byte, error) {
	return f, nil
}

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/forecastcheck/
//
// It checks what a fake can't: the query over every user's areas, the query by key prefix, and that the
// job finds an answer the forecast cache saved.
func TestEmulator_GivenTwoPeoplesAreasAtOnePoint_ThenOneRecordThatARerunReplaces(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	ctx := context.Background()
	// A project of its own, so other tests' areas don't count.
	client, err := firestorerest.New(firestorerest.Options{ProjectID: fmt.Sprintf("demo-fc-%d", time.Now().UnixNano()%1e9), EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	store := firestoreareas.New(client)
	for user, points := range map[string][]areas.Area{
		"one": {{Name: "Red", Latitude: 37.8986, Longitude: -107.7123}, {Name: "No forecast", Latitude: 40, Longitude: -106}},
		"two": {{Name: "Red too", Latitude: 37.9012, Longitude: -107.7088}},
	} {
		for _, a := range points {
			a.CreatedAt = time.Now()
			if _, err := store.Create(ctx, user, a, areas.MaxAreas, false); err != nil {
				t.Fatal(err)
			}
		}
	}

	raw, err := os.ReadFile("../weather/testdata/openmeteo_forecast_response.json")
	if err != nil {
		t.Fatal(err)
	}
	answers := firestoreanswers.New(client)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Date(2026, 2, 19, 12, 30, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	fetch := func(elevation float64) {
		t.Helper()
		cache := openmeteo.NewCachingClient(fetcher(raw), openmeteo.NewDailyBudget(1000, clock, logger), openmeteo.CacheOptions{Now: clock, Store: answers}, logger)
		if _, err := cache.GetForecast(37.8986, -107.7123, elevation, 16, "America/Denver"); err != nil {
			t.Fatal(err)
		}
	}
	fetch(3400)

	service := forecastcheck.NewService(store, answers, firestorerecords.New(client, clock), logger, clock)
	want := forecastcheck.Report{Points: 2, Written: 1, NoAnswer: 1}
	if report, err := service.Run(ctx); err != nil || report != want {
		t.Fatalf("report = %+v, err = %v; want %+v", report, err, want)
	}
	now = now.Add(time.Hour)
	fetch(3500)
	if report, err := service.Run(ctx); err != nil || report != want {
		t.Fatalf("rerun: report = %+v, err = %v; want %+v", report, err, want)
	}

	// The next morning nobody has asked for a new forecast: the answer in reach is the day before's.
	saved := now
	now = now.Add(23 * time.Hour)
	if report, err := service.Run(ctx); err != nil || report != (forecastcheck.Report{Points: 2, Kept: 1, NoAnswer: 1}) {
		t.Fatalf("next day: report = %+v, err = %v", report, err)
	}

	status, body, err := client.Do(ctx, http.MethodGet, client.URL(firestorerecords.Collection), nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("list: %d, %v", status, err)
	}
	var list struct {
		Documents []struct {
			Name   string
			Fields struct {
				FetchedAt struct{ TimestampValue time.Time }
				Models    struct {
					MapValue struct {
						Fields map[string]struct {
							MapValue struct {
								Fields map[string]struct {
									MapValue struct{ Fields map[string]any }
								}
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Documents) != 1 || list.Documents[0].Name != client.Name(firestorerecords.Collection, "3790_-10771_2026-02-19") {
		t.Fatalf("documents = %+v, want one", list.Documents)
	}
	doc := list.Documents[0].Fields
	if !doc.FetchedAt.TimestampValue.Equal(saved) {
		t.Errorf("fetchedAt = %v, want the newer answer's %v", doc.FetchedAt.TimestampValue, saved)
	}
	models := doc.Models.MapValue.Fields
	if n := len(models["GfsSeamless"].MapValue.Fields["waterIn"].MapValue.Fields); n != 15 {
		t.Errorf("GFS has %d days of water, want 15", n)
	}
	if n := len(models["GemSeamless"].MapValue.Fields["snowIn"].MapValue.Fields); n != 10 {
		t.Errorf("GEM has %d days of snow, want 10", n)
	}
	// What GET /history reads: the issue date's own values, picked out of each model's map.
	history, err := firestorerecords.New(client, clock).DaysZero(ctx, 3790, -10771, "2026-02-01", "2026-02-28")
	if gfs := history["2026-02-19"]["GfsSeamless"]; err != nil || len(history) != 1 || gfs.WaterIn == nil || gfs.SnowIn == nil || gfs.GustMph == nil {
		t.Errorf("days zero = %+v, %v", history, err)
	}
	// GFS has every value for the issue date; GEM sends no freezing level.
	for model, want := range map[string]int{"GfsSeamless": 8, "GemSeamless": 6} {
		if today := models[model].MapValue.Fields["today"].MapValue.Fields; len(today) != want {
			t.Errorf("%s today = %v, want %d values", model, today, want)
		}
	}

	req, _ := http.NewRequest(http.MethodGet, "http://"+host+"/v1/"+list.Documents[0].Name, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("a client without admin rights got %d, want 403", resp.StatusCode)
	}
}
