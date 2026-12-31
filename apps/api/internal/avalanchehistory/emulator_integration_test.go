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
	for _, want := range []avalanchehistory.Report{{Stored: 6, Calls: 5}, {AlreadyStored: 6, Calls: 4}} {
		if got, err := service.Run(ctx); err != nil || got != want {
			t.Fatalf("report = %+v, err = %v; want %+v", got, err, want)
		}
	}

	records, err := sources.NewCanada(sources.Recorded{}).Forecasts(ctx)
	if err != nil {
		t.Fatal(err)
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
