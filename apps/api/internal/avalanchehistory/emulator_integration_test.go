//go:build integration

package avalanchehistory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchehistory/sources"
	"medi/internal/firestorerest"
)

// This test needs the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchehistory/
//
// It checks what a fake can't: that Firestore takes the documents, refuses a second create, and that
// firestore.rules deny a client. It reads recorded samples, so it calls neither source.
func TestEmulator_StoresTheSamplesOnceAndDeniesClients(t *testing.T) {
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	ctx := context.Background()
	client, err := firestorerest.New(firestorerest.Options{ProjectID: fmt.Sprintf("demo-ah-%d", time.Now().UnixNano()%1e9), EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	store := firestorehistory.New(client, time.Now)
	service := avalanchehistory.NewService(sources.NewCanada(sources.Recorded{}), sources.NewUS(sources.Recorded{}), store,
		slog.New(slog.DiscardHandler), avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return sources.SampleTime }})
	for _, want := range []avalanchehistory.Report{{Stored: 6, TilesStored: 23, Calls: 6}, {AlreadyStored: 6, Calls: 5}} {
		if got, err := service.Run(ctx); err != nil || got != want {
			t.Fatalf("report = %+v, err = %v; want %+v", got, err, want)
		}
	}

	records, err := sources.NewCanada(sources.Recorded{}).Forecasts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	read, err := store.ZoneDays(ctx, "CA", records[0].CenterID, records[0].ZoneID, records[0].ValidDay, records[0].ValidDay)
	if err != nil || len(read) != 1 || read[0].BottomLine != records[0].BottomLine {
		t.Errorf("the first record reads back as %+v, %v", read, err)
	}
	// A point on Rogers Pass, inside Glacier's zone.
	tiles, err := store.Tiles(ctx, "CA", 51.3, -117.52, "2026-12-01", "2026-12-31")
	if err != nil || len(tiles) != 1 {
		t.Fatalf("tiles = %+v, %v", tiles, err)
	}
	if zone, ok := tiles[0].Find(51.3, -117.52); !ok || zone.CenterID != "parks-glacier" {
		t.Errorf("the zone = %s %s, %v", zone.CenterID, zone.ZoneID, ok)
	}

	changed := records[0]
	changed.BottomLine = "rewritten"
	if created, err := store.Create(ctx, changed); err != nil || created {
		t.Errorf("a second create: created = %v, err = %v", created, err)
	}
	docs, err := client.GetDocuments(ctx, firestorehistory.Collection, []string{changed.ID()}, "bottomLine")
	if err != nil || len(docs) != 1 || strings.Contains(string(docs[changed.ID()]), "rewritten") {
		t.Errorf("the first record changed: %s, %v", docs[changed.ID()], err)
	}

	target := "http://" + host + "/v1/" + client.Name(firestorehistory.Collection, changed.ID())
	body, err := json.Marshal(map[string]any{"fields": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		req, err := http.NewRequest(method, target, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("a client's %s got %d, want 403", method, resp.StatusCode)
		}
	}
}
