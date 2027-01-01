//go:build integration

package snowpack

import (
	"errors"
	"log/slog"
	"os"
	"testing"

	"medi/internal/livetest"
)

func TestMain(m *testing.M) { livetest.Main(m) }

// TestService_Integration asks the real AWDB REST API for the points the ticket checked live.
func TestService_Integration(t *testing.T) {
	s := NewService(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test", nil)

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

// TestService_Integration_NearbyStations asks the real AWDB REST API for the stations near Red Mountain Pass.
func TestService_Integration_NearbyStations(t *testing.T) {
	s := NewService(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test", nil)

	res, err := s.GetNearbyStations(37.8989, -107.7128)
	got := res.Stations
	if err != nil {
		t.Fatalf("Red Mountain Pass: %v", err)
	}
	if len(got) == 0 || got[0].Station.ID != "713" {
		t.Fatalf("got %+v, want 713 first", got)
	}
	if got[0].DepthIn == nil {
		t.Errorf("713 has no depth on %s: the live answer's shape may have changed", got[0].Date)
	}
	if len(res.Unavailable) != 0 {
		t.Errorf("unavailable = %+v", res.Unavailable)
	}
	if len(got) > MaxNearbyStations {
		t.Errorf("got %d stations", len(got))
	}
	for _, r := range got {
		t.Logf("%s %s at %.1f mi on %s: depth %v, 24h %v, 3d %v, 7d %v, water %v, air %v", r.Station.ID, r.Station.Name,
			r.Station.DistanceMiles, r.Date, deref(r.DepthIn), deref(r.NewSnow24hIn), deref(r.NewSnow3dIn), deref(r.NewSnow7dIn),
			deref(r.WaterIn), deref(r.AirTempF))
		if r.Station.DistanceMiles > NearbyMaxDistanceMiles {
			t.Errorf("%s is %.1f miles away", r.Station.ID, r.Station.DistanceMiles)
		}
	}

	if got, err := s.GetNearbyStations(44.2706, -71.3033); err != nil || len(got.Stations) != 0 {
		t.Errorf("Mount Washington: got %+v, err %v; want an empty list", got, err)
	}
}

// TestHistoryService_Integration asks the real AWDB REST API for a past week's days at Red Mountain Pass.
func TestHistoryService_Integration(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	s := NewHistoryService(NewService(logger, "medi-integration-test", nil), nil, nil, nil, logger, "medi-integration-test")

	got, err := s.GetStationHistory(37.8989, -107.7128, "2026-12-01", "2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "713" || len(got.Days) != 7 {
		t.Fatalf("station %s, %d days; want 713 and 7", got.Station.ID, len(got.Days))
	}
	for _, d := range got.Days {
		t.Logf("%s: depth %v, new %v, water %v, low %v, high %v", d.Date, deref(d.DepthIn), deref(d.NewSnowIn),
			deref(d.WaterIn), deref(d.LowF), deref(d.HighF))
		if d.DepthIn == nil || d.WaterIn == nil || d.LowF == nil || d.HighF == nil {
			t.Errorf("%s has a missing value: the live answer's shape may have changed", d.Date)
		}
	}
}
