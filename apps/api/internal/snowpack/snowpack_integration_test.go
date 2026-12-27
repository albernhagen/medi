//go:build integration

package snowpack

import (
	"errors"
	"log/slog"
	"os"
	"testing"
)

// TestService_Integration asks the real AWDB REST API for the points the ticket checked live.
func TestService_Integration(t *testing.T) {
	s := NewService(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")

	got, err := s.GetSnowDepth(37.8989, -107.7128)
	if err != nil {
		t.Fatalf("Red Mountain Pass: %v", err)
	}
	t.Logf("Red Mountain Pass: station %s %s at %.1f mi, latest %+v", got.Station.ID, got.Station.Name, got.Station.DistanceMiles, got.Latest)
	if len(got.Days) != Days {
		t.Errorf("got %d days, want %d", len(got.Days), Days)
	}
	if got.Station.DistanceMiles > MaxDistanceMiles {
		t.Errorf("station is %.1f miles away", got.Station.DistanceMiles)
	}

	if _, err := s.GetSnowDepth(44.2706, -71.3033); !errors.Is(err, ErrNoStation) {
		t.Errorf("Mount Washington: err = %v, want ErrNoStation", err)
	}
}
