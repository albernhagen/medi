//go:build integration

package snotel

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"medi/internal/livetest"
)

func TestMain(m *testing.M) { livetest.Main(m) }

// TestClient_Integration makes real calls to the AWDB REST API: the station list, then Red Mountain Pass's
// last 14 days of snow depth.
func TestClient_Integration(t *testing.T) {
	client := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")

	stations, err := client.GetSnowDepthStations()
	if err != nil {
		t.Fatalf("GetSnowDepthStations: %v", err)
	}
	if len(stations) < 500 {
		t.Errorf("got %d stations, want several hundred", len(stations))
	}
	var found bool
	for _, s := range stations {
		if s.StationTriplet == "713:CO:SNTL" {
			found = true
			t.Logf("713: %s, %.0f ft, %.5f,%.5f, time zone %.1f", s.Name, s.Elevation, s.Latitude, s.Longitude, s.DataTimeZone)
		}
	}
	if !found {
		t.Error("713:CO:SNTL (Red Mountain Pass) is not in the list")
	}

	end := time.Now().UTC()
	data, err := client.GetDailySnowDepth("713:CO:SNTL", end.AddDate(0, 0, -13).Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		t.Fatalf("GetDailySnowDepth: %v", err)
	}
	if len(data) != 1 || data[0].StationTriplet != "713:CO:SNTL" {
		t.Fatalf("data = %+v", data)
	}
	for _, el := range data[0].Data {
		t.Logf("%s in %s: %d values", el.StationElement.ElementCode, el.StationElement.StoredUnitCode, len(el.Values))
	}
}

// TestClient_Integration_DailyData asks for Red Mountain Pass's last 11 days of depth, water and
// observed, highest and lowest air temperature in one call, and logs the answer so the recorded sample can be refreshed.
func TestClient_Integration_DailyData(t *testing.T) {
	client := NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
	end := time.Now().UTC()
	data, err := client.GetDailyData("713:CO:SNTL", []string{SnowDepthElement, WaterEquivalentElement, AirTempObservedElement,
		AirTempMaxElement, AirTempMinElement},
		end.AddDate(0, 0, -10).Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		t.Fatalf("GetDailyData: %v", err)
	}
	if len(data) != 1 || data[0].StationTriplet != "713:CO:SNTL" {
		t.Fatalf("data = %+v", data)
	}
	for _, el := range data[0].Data {
		t.Logf("%s in %s: %d values", el.StationElement.ElementCode, el.StationElement.StoredUnitCode, len(el.Values))
	}
}
