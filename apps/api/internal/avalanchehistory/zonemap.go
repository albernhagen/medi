package avalanchehistory

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// The day's zone map (MEDI-683, ADR-0290). Colorado and Avalanche Canada regroup their zones from day to day,
// so which zone a point was in on a past day can only be told from that day's outlines. Each run stores them
// once a day, cut into tiles of one degree, so that a point's season is one small document a day.

// Outline is a zone's polygons. In each polygon the first ring is the edge and any others are holes; points
// are longitude, latitude.
type Outline = [][][][2]float64

// MapZone is one zone's outline.
type MapZone struct {
	CenterID string  `json:"center"`
	ZoneID   string  `json:"zone"`
	Outline  Outline `json:"outline"`
}

// MapTile is the part of one country's zone map between two whole degrees of latitude and two of longitude,
// on one day.
type MapTile struct {
	Country string
	// South and West are the tile's lower edges, in whole degrees.
	South, West int
	// Day is YYYY-MM-DD.
	Day string
	// Zones are in the source's order: where two overlap, the first one counts, as in the live forecast.
	Zones []MapZone
}

// tileMargin is how far, in degrees, a tile's outlines reach past its edges, so that cutting never decides
// whether a point of the tile is inside a zone.
const tileMargin = 0.01

// maxZoneDegrees is the longest side a zone may have. The recorded ones are under 6; a longer one is a bad
// outline, which would fill the store with tiles.
const maxZoneDegrees = 30

// TileID names the tile that holds a point on a day, such as US_37_-108_2026-12-07. One tile's days sort by day.
func TileID(country string, latitude, longitude float64, day string) string {
	return tileID(country, int(math.Floor(latitude)), int(math.Floor(longitude)), day)
}

func tileID(country string, south, west int, day string) string {
	return fmt.Sprintf("%s_%d_%d_%s", country, south, west, day)
}

// ID names the tile.
func (t MapTile) ID() string { return tileID(t.Country, t.South, t.West, t.Day) }

// Find returns the first zone that holds a point of the tile.
func (t MapTile) Find(latitude, longitude float64) (MapZone, bool) {
	for _, zone := range t.Zones {
		if holds(zone.Outline, latitude, longitude) {
			return zone, true
		}
	}
	return MapZone{}, false
}

// holds reports whether a point is inside an outline.
func holds(outline Outline, latitude, longitude float64) bool {
	for _, polygon := range outline {
		inside := false
		for _, ring := range polygon {
			if inRing(latitude, longitude, ring) {
				inside = !inside
			}
		}
		if inside {
			return true
		}
	}
	return false
}

// inRing reports whether a point is inside a ring, by counting the edges a line east of it crosses.
func inRing(latitude, longitude float64, ring [][2]float64) bool {
	inside := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		a, b := ring[i], ring[j]
		if (a[1] > latitude) != (b[1] > latitude) && longitude < (b[0]-a[0])*(latitude-a[1])/(b[1]-a[1])+a[0] {
			inside = !inside
		}
	}
	return inside
}

// tilesOf cuts zones into tiles, in ID order.
func tilesOf(country, day string, zones []MapZone) []MapTile {
	tiles := map[string]*MapTile{}
	for _, zone := range zones {
		south, west, north, east := bounds(zone.Outline)
		if north-south > maxZoneDegrees || east-west > maxZoneDegrees {
			continue
		}
		for lat := int(math.Floor(south)); float64(lat) <= north; lat++ {
			for lon := int(math.Floor(west)); float64(lon) <= east; lon++ {
				outline := cut(zone.Outline, float64(lat), float64(lon))
				if len(outline) == 0 {
					continue
				}
				id := tileID(country, lat, lon, day)
				if tiles[id] == nil {
					tiles[id] = &MapTile{Country: country, South: lat, West: lon, Day: day}
				}
				tiles[id].Zones = append(tiles[id].Zones, MapZone{CenterID: zone.CenterID, ZoneID: zone.ZoneID, Outline: outline})
			}
		}
	}
	out := make([]MapTile, 0, len(tiles))
	for _, tile := range tiles {
		out = append(out, *tile)
	}
	slices.SortFunc(out, func(a, b MapTile) int { return cmp.Compare(a.ID(), b.ID()) })
	return out
}

// bounds returns the outline's edges.
func bounds(outline Outline) (south, west, north, east float64) {
	south, west, north, east = 90, 180, -90, -180
	for _, polygon := range outline {
		for _, ring := range polygon {
			for _, p := range ring {
				south, north = min(south, p[1]), max(north, p[1])
				west, east = min(west, p[0]), max(east, p[0])
			}
		}
	}
	return south, west, north, east
}

// cut keeps the part of an outline in the tile with these lower edges, and tileMargin round it.
func cut(outline Outline, south, west float64) Outline {
	var out Outline
	for _, polygon := range outline {
		var rings [][][2]float64
		for i, ring := range polygon {
			for _, side := range []struct {
				axis  int
				limit float64
				sign  float64
			}{{1, south - tileMargin, 1}, {1, south + 1 + tileMargin, -1}, {0, west - tileMargin, 1}, {0, west + 1 + tileMargin, -1}} {
				ring = cutSide(ring, side.axis, side.limit, side.sign)
			}
			if len(ring) >= 3 {
				rings = append(rings, ring)
			} else if i == 0 {
				break
			}
		}
		if len(rings) > 0 {
			out = append(out, rings)
		}
	}
	return out
}

// cutSide cuts a ring along one line (the Sutherland-Hodgman method), keeping the points whose coordinate on
// the axis is above the limit when sign is 1, and below it when sign is -1.
func cutSide(ring [][2]float64, axis int, limit, sign float64) [][2]float64 {
	var out [][2]float64
	keeps := func(p [2]float64) bool { return sign*(p[axis]-limit) >= 0 }
	for i, p := range ring {
		before := ring[(i+len(ring)-1)%len(ring)]
		if keeps(p) != keeps(before) {
			at := (limit - before[axis]) / (p[axis] - before[axis])
			var crossing [2]float64
			for k := range crossing {
				// 1e-7 degrees is about 1 cm.
				crossing[k] = math.Round((before[k]+at*(p[k]-before[k]))*1e7) / 1e7
			}
			out = append(out, crossing)
		}
		if keeps(p) {
			out = append(out, p)
		}
	}
	return out
}
