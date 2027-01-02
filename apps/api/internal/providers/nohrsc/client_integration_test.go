//go:build integration

package nohrsc

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"medi/internal/livetest"
	"medi/internal/snowmap"
)

func TestMain(m *testing.M) { livetest.Main(m) }

// TestClient_Integration makes 6 real calls: a tile, a value and the valid time of each layer.
func TestClient_Integration(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	for _, layer := range []snowmap.Layer{snowmap.Depth, snowmap.Water} {
		at, err := c.ValidAt(context.Background(), layer)
		if err != nil || time.Since(at) > 7*24*time.Hour {
			t.Errorf("%s: valid at %v, err %v", layer, at, err)
		}
		picture, err := c.Tile(context.Background(), snowmap.Tile{Layer: layer, Z: 7, X: 25, Y: 49})
		if err != nil {
			t.Errorf("%s tile: %v", layer, err)
		}
		inches, err := c.Inches(context.Background(), layer, 37.8989, -107.7128)
		if err != nil || inches == nil {
			t.Fatalf("%s at Red Mountain Pass: %v, err %v", layer, inches, err)
		}
		t.Logf("%s: valid at %s, a tile of %d bytes, %.1f in at Red Mountain Pass", layer, at, len(picture), *inches)
	}
}
