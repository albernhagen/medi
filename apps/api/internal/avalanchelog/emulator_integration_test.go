//go:build integration

package avalanchelog_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/avcanlog/avcanlogtest"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/firestorerest"
)

// These tests need the Firestore emulator from compose.yaml:
//
//	docker compose up -d firebase-emulators
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/
//
// They read the samples, so they never call Avalanche Canada.

// emulatorClient uses a new project each time, so every test starts with an empty database.
func emulatorClient(t *testing.T) (*firestorerest.Client, string) {
	t.Helper()
	host := os.Getenv("FIRESTORE_EMULATOR_HOST")
	if host == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST is not set")
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: fmt.Sprintf("demo-al-%d", time.Now().UnixNano()%1e12), EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	return client, host
}

func TestEmulator_StoreContract(t *testing.T) {
	avalanchelogtest.RunStoreContract(t, func(t *testing.T) avalanchelog.Store {
		client, _ := emulatorClient(t)
		return firestorelog.New(client)
	})
}

func TestEmulator_ServesTheSamplesAndDeniesClients(t *testing.T) {
	client, host := emulatorClient(t)
	now := func() time.Time { return avalanchelogtest.At }
	store, logger := firestorelog.New(client), slog.New(slog.DiscardHandler)
	avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{Now: now, Logger: logger,
		Sources: []avalanchelog.Source{avcanlog.New(avcanlogtest.Samples{Now: now}, now)}}).CollectNow(t.Context())
	service := avalanchelog.NewService(store, []avalanchelog.Publisher{avcanlog.Publisher()}, avalanchelog.Options{Now: now, Logger: logger})
	found, err := service.Near(context.Background(), 51.3014, -117.52, 30, avalanchelog.Access{})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Reports) != 4 || avalanchelog.Summarise(found.Reports).Avalanches != 3 || found.Credits[0].Status != avalanchelog.StatusOK {
		t.Errorf("found %d reports, %+v", len(found.Reports), found.Credits)
	}

	for _, name := range []string{
		client.Name(firestorelog.ReportCollection, "avcan_"+found.Reports[0].SourceID),
		client.Name(firestorelog.StateCollection, "avcan"),
		client.Name(firestorelog.SeasonCollection, "avcan_2026"),
		client.Name(firestorelog.SeasonCollection, "caic_2026"),
	} {
		for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
			req, err := http.NewRequest(method, "http://"+host+"/v1/"+name, strings.NewReader(`{"fields":{}}`))
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("a client's %s of %s got %d, want 403", method, name, resp.StatusCode)
			}
		}
	}
}
