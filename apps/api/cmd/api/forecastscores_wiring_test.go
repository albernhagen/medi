package main

import (
	"testing"

	"medi/internal/snowpack"
)

type wiringNoSNOTEL struct{}

func (wiringNoSNOTEL) GetSnowDepth(_, _ float64) (*snowpack.SnowDepth, error) {
	return nil, snowpack.ErrNoStation
}

type wiringBC struct{ dailyCalls int }

func (b *wiringBC) Stations() ([]snowpack.NetworkStation, error) {
	return []snowpack.NetworkStation{{ID: "2A99P", Name: "Glacier Ridge", ElevationFt: 6200, Latitude: 51.33, Longitude: -117.48}}, nil
}

func (b *wiringBC) DailyWater(string) ([]snowpack.DailyWater, error) {
	b.dailyCalls++
	w0, w1 := 10.0, 10.5
	return []snowpack.DailyWater{{Date: "2026-12-27", WaterIn: &w0}, {Date: "2026-12-28", WaterIn: &w1}}, nil
}

// The API's scores must reach British Columbia's stations: an area at Rogers Pass with no SNOTEL station in
// range is scored against the BC station, and its measured water comes from the same BC source.
func TestNewForecastScoreSources_GivenACanadianAreaWithNoSNOTEL_ThenTheBCStationAndItsWaterAreUsed(t *testing.T) {
	bc := &wiringBC{}
	stations, measured := newForecastScoreSources(wiringNoSNOTEL{}, bc, nil)

	st, err := stations.NearestStation(51.30, -117.52)
	if err != nil {
		t.Fatalf("NearestStation error = %v, want the BC station", err)
	}
	if st.Network != snowpack.NetworkBC || st.ID != "2A99P" {
		t.Fatalf("station = %s %q, want BC 2A99P", st.Network, st.ID)
	}
	water, err := measured.DailyWater(st, "2026-12-27", "2026-12-28")
	if err != nil {
		t.Fatalf("DailyWater error = %v", err)
	}
	if bc.dailyCalls != 1 {
		t.Fatalf("BC daily water calls = %d, want 1", bc.dailyCalls)
	}
	if got := water["2026-12-28"]; got != 0.5 {
		t.Fatalf("water on 2026-12-28 = %v, want 0.5", got)
	}
}
