package config

import (
	"reflect"
	"testing"

	"github.com/spf13/viper"

	"medi/internal/benchmark"
	"medi/internal/snowpack"
	"medi/internal/timezone"
)

// The committed config.yaml lists the four starting sites with their stations (MEDI-367).
func TestConfigFile_ListsTheBenchmarkSites(t *testing.T) {
	viper.Reset()
	t.Setenv("MEDI_APP_USERAGENT", "medi (https://example.org/contact)")
	t.Chdir("../..")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	sites := cfg.Benchmark.Sites
	if err := benchmark.CheckSites(sites); err != nil {
		t.Fatal(err)
	}
	snotel := func(id string) benchmark.Station {
		return benchmark.Station{Network: snowpack.NetworkSNOTEL, ID: id}
	}
	want := []struct {
		name     string
		stations []benchmark.Station
	}{
		{"Red Mountain Pass, CO", []benchmark.Station{snotel("713:CO:SNTL")}},
		{"Alta, UT", []benchmark.Station{snotel("1308:UT:SNTL"), snotel("766:UT:SNTL")}},
		{"Jackson Hole, WY", []benchmark.Station{snotel("689:WY:SNTL"), snotel("1082:WY:SNTL")}},
		{"Rogers Pass, BC", []benchmark.Station{{Network: snowpack.NetworkBC, ID: benchmark.RogersPassStationID}}},
	}
	if len(sites) != len(want) {
		t.Fatalf("%d sites, want %d", len(sites), len(want))
	}
	zones, err := timezone.NewService()
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range sites {
		if s.Name != want[i].name || !reflect.DeepEqual(s.Stations, want[i].stations) {
			t.Errorf("site %d = %+v, want %+v", i, s, want[i])
		}
		// The same zone the forecast page would use for the point.
		if zone, err := zones.GetTimezone(s.Latitude, s.Longitude); err != nil || zone != s.TimeZone {
			t.Errorf("%s: time zone %q, want %q (%v)", s.ID, s.TimeZone, zone, err)
		}
	}
}
