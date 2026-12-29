package nac

import (
	"encoding/json"
	"testing"
)

func TestMapLayerGeometry_GivenPolygon_ThenPolygonsHoldsOnePolygon(t *testing.T) {
	var g MapLayerGeometry
	raw := `{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]],[[0.2,0.2],[0.3,0.2],[0.3,0.3],[0.2,0.2]]]}`
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatal(err)
	}
	polys := g.Polygons()
	if len(polys) != 1 || len(polys[0]) != 2 {
		t.Fatalf("Polygons() = %v, want one polygon with an outline and a hole", polys)
	}
	if len(g.Coordinates()) != 2 {
		t.Errorf("Coordinates() has %d rings, want 2", len(g.Coordinates()))
	}
}

func TestMapLayerGeometry_GivenMultiPolygon_ThenPolygonsKeepsEachPolygonApart(t *testing.T) {
	var g MapLayerGeometry
	raw := `{"type":"MultiPolygon","coordinates":[[[[0,0],[1,0],[1,1],[0,0]]],[[[5,5],[6,5],[6,6],[5,5]]]]}`
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatal(err)
	}
	polys := g.Polygons()
	if len(polys) != 2 || len(polys[0]) != 1 || len(polys[1]) != 1 {
		t.Fatalf("Polygons() = %v, want two polygons of one ring each", polys)
	}
	if polys[1][0][0] != [2]float64{5, 5} {
		t.Errorf("second polygon starts at %v, want [5 5]", polys[1][0][0])
	}
}

func TestMapLayerProperties_ReadsCenterNameAndTimezone(t *testing.T) {
	var p MapLayerProperties
	if err := json.Unmarshal([]byte(`{"center":"Bridgeport Avalanche Center","timezone":"America/Los_Angeles"}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Center != "Bridgeport Avalanche Center" || p.Timezone != "America/Los_Angeles" {
		t.Errorf("properties = %+v", p)
	}
}
