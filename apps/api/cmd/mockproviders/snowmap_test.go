package main

import (
	"bytes"
	"errors"
	"image/png"
	"math"
	"testing"
	"time"

	"medi/internal/providers/nohrsc"
	"medi/internal/snowmap"
)

func snowMap() *snowmap.Service {
	return snowmap.NewService(nohrsc.NewClient(quiet, userAgent), quiet, time.Now)
}

func TestTheSnowMapHasTilesAndNumbers(t *testing.T) {
	mustNotMissAny(t)
	s := snowMap()
	for _, layer := range []snowmap.Layer{snowmap.Depth, snowmap.Water} {
		for name, tc := range map[string]struct {
			tile   snowmap.Tile
			snow   bool
			ground bool
		}{
			"Colorado":     {snowmap.Tile{Layer: layer, Z: 7, X: 25, Y: 49}, true, false},
			"western US":   {snowmap.Tile{Layer: layer, Z: 4, X: 3, Y: 6}, true, true},
			"Yukon border": {snowmap.Tile{Layer: layer, Z: 7, X: 20, Y: 35}, false, true},
		} {
			body, err := s.Tile(tc.tile)
			if err != nil {
				t.Errorf("%s, %s: %v", layer, name, err)
				continue
			}
			picture, err := png.Decode(bytes.NewReader(body))
			if err != nil {
				t.Errorf("%s, %s: %v", layer, name, err)
				continue
			}
			var snow, clear bool
			for y := 0; y < snowmap.TilePixels; y += 16 {
				for x := 0; x < snowmap.TilePixels; x += 16 {
					_, _, _, alpha := picture.At(x, y).RGBA()
					snow, clear = snow || alpha > 0, clear || alpha == 0
				}
			}
			if snow != tc.snow || clear != tc.ground {
				t.Errorf("%s, %s: has snow %v and clear ground %v; want %v and %v", layer, name, snow, clear, tc.snow, tc.ground)
			}
		}
	}

	for _, area := range seeded {
		got, err := s.Point(area.lat, area.lon)
		if err != nil || got.DepthIn == nil || got.WaterIn == nil {
			t.Errorf("%s: %+v, err %v", area.name, got, err)
			continue
		}
		if *got.DepthIn <= 0 || math.Abs(*got.WaterIn / *got.DepthIn - snowWaterShare) > 0.02 {
			t.Errorf("%s: %.1f in of snow with %.1f in of water", area.name, *got.DepthIn, *got.WaterIn)
		}
		if age := time.Since(got.DepthValidAt); age < 0 || age > 7*time.Hour {
			t.Errorf("%s: the analysis is %v old", area.name, age)
		}
	}
	if got, err := s.Point(33.45, -112.07); err != nil || got.DepthIn == nil || *got.DepthIn != 0 || *got.WaterIn != 0 {
		t.Errorf("Phoenix: %+v, err %v; want no snow", got, err)
	}
	if got, err := s.Point(60.7, -135.1); err != nil || got.DepthIn != nil || got.WaterIn != nil {
		t.Errorf("Whitehorse: %+v, err %v; want no data", got, err)
	}
}

func TestGivenNOAAFailing_ThenTheSnowMapFails(t *testing.T) {
	const host = "mapservices.weather.noaa.gov"
	post(t, "/_mock/fail?host="+host+"&status=500", 200)
	defer post(t, "/_mock/fail?host="+host+"&status=0", 200)
	if _, err := snowMap().Tile(snowmap.Tile{Layer: snowmap.Depth, Z: 7, X: 25, Y: 49}); err == nil || errors.Is(err, snowmap.ErrInvalidTile) {
		t.Errorf("err = %v, want NOAA's failure", err)
	}
}
