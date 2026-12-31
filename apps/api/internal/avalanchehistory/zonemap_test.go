package avalanchehistory

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"medi/internal/providers/nac"
)

// The stored tiles must give a point the zone the live forecast's lookup gives it, on the recorded map layer.
func TestTiles_GivenTheRecordedMapLayer_ThenAPointIsInTheZoneTheLiveLookupFinds(t *testing.T) {
	data, err := os.ReadFile("../avalanche/testdata/nac_map_layer_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var layer nac.MapLayerResponse
	if err := json.Unmarshal(data, &layer); err != nil {
		t.Fatal(err)
	}
	var zones []MapZone
	for _, f := range layer.Features {
		zone := MapZone{CenterID: f.Properties.CenterId, ZoneID: strconv.Itoa(f.Id)}
		for _, ring := range f.Geometry.Coordinates() {
			zone.Outline = append(zone.Outline, [][][2]float64{ring})
		}
		zones = append(zones, zone)
	}
	tiles, largest := map[string]MapTile{}, 0
	for _, tile := range tilesOf("US", "2026-12-07", zones) {
		tiles[tile.ID()] = tile
		stored, err := json.Marshal(tile.Zones)
		if err != nil {
			t.Fatal(err)
		}
		largest = max(largest, len(stored))
	}
	// 25 of these are one page of the Firestore adapter, which must stay under 1 MB.
	if largest > 40_000 || len(tiles) > 300 {
		t.Errorf("%d tiles, the largest %d bytes", len(tiles), largest)
	}

	inside := 0
	check := func(lat, lon float64) {
		want := ""
		if f := nac.FindZone(lat, lon, &layer); f != nil {
			want = strconv.Itoa(f.Id)
			inside++
		}
		if got, _ := tiles[TileID("US", lat, lon, "2026-12-07")].Find(lat, lon); got.ZoneID != want {
			t.Errorf("%v, %v is in zone %q, want %q", lat, lon, got.ZoneID, want)
		}
	}
	// Whole degrees are the tiles' own edges.
	for lat := 35.0; lat <= 49; lat += 0.125 {
		for lon := -124.0; lon <= -104; lon += 0.125 {
			check(lat, lon)
		}
	}
	if inside < 1000 {
		t.Errorf("only %d points were in a zone", inside)
	}
}

func TestTiles_GivenAnOutlineOverHalfTheGlobe_ThenItIsLeftOut(t *testing.T) {
	zones := []MapZone{{ZoneID: "bad", Outline: Outline{{{{-170, -80}, {1e9, -80}, {1e9, 80}}}}}, {ZoneID: "good", Outline: Outline{{{{-107.9, 37.1}, {-107.1, 37.1}, {-107.1, 37.9}}}}}}
	if tiles := tilesOf("US", "2026-12-07", zones); len(tiles) != 1 || tiles[0].Zones[0].ZoneID != "good" {
		t.Errorf("tiles = %+v", tiles)
	}
}

func TestFind_GivenAHole_ThenAPointInItIsOutside(t *testing.T) {
	ring := func(r float64) [][2]float64 {
		return [][2]float64{{-117.5 - r, 51.5 - r}, {-117.5 + r, 51.5 - r}, {-117.5 + r, 51.5 + r}, {-117.5 - r, 51.5 + r}, {-117.5 - r, 51.5 - r}}
	}
	tile := tilesOf("CA", "2026-12-07", []MapZone{{ZoneID: "around", Outline: Outline{{ring(0.4), ring(0.1)}}}})[0]
	if _, ok := tile.Find(51.5, -117.5); ok {
		t.Error("the hole's middle is in the zone")
	}
	if zone, ok := tile.Find(51.5, -117.2); !ok || zone.ZoneID != "around" {
		t.Errorf("beside the hole = %+v, %v", zone, ok)
	}
}
