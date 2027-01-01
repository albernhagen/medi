package avalanche

import (
	"errors"
	"math"
)

// ErrInvalidBox means a Box is outside the map, or has no area.
var ErrInvalidBox = errors.New("the box needs south below north, from -90 to 90, and west below east, from -180 to 180")

// Box is a box on the map, in degrees.
type Box struct{ South, West, North, East float64 }

// Check returns ErrInvalidBox for a box that is none.
func (b Box) Check() error {
	if b.South >= -90 && b.South < b.North && b.North <= 90 && b.West >= -180 && b.West < b.East && b.East <= 180 {
		return nil
	}
	return ErrInvalidBox
}

// minOverlap is the smallest shared area that counts, in square degrees: about 12 square meters. It is there
// for rounding, and for zones that only touch the box.
const minOverlap = 1e-9

// Overlaps reports whether some of the zone is in the box.
func (z ZoneOutline) Overlaps(b Box) bool {
	for _, polygon := range z.Polygons {
		shared := 0.0
		for i, ring := range polygon {
			// The first ring is the edge, the others are holes.
			if area := b.areaInside(ring); i == 0 {
				shared = area
			} else {
				shared -= area
			}
		}
		if shared > minOverlap {
			return true
		}
	}
	return false
}

// Middle is the middle of the box round the zone: roughly where it is. CAIC gives all its zones one name, so a
// list without outlines needs it to tell them apart.
func (z ZoneOutline) Middle() (latitude, longitude float64) {
	box := Box{South: 90, West: 180, North: -90, East: -180}
	for _, polygon := range z.Polygons {
		for _, p := range polygon[0] {
			box = Box{South: min(box.South, p[1]), West: min(box.West, p[0]), North: max(box.North, p[1]), East: max(box.East, p[0])}
		}
	}
	return math.Round((box.South+box.North)*50) / 100, math.Round((box.West+box.East)*50) / 100
}

// areaInside is the area of the part of a ring that is in the box: the ring is cut off at each side in turn.
func (b Box) areaInside(ring [][2]float64) float64 {
	for _, side := range []struct {
		axis        int
		limit, sign float64
	}{{0, b.West, 1}, {0, b.East, -1}, {1, b.South, 1}, {1, b.North, -1}} {
		in := func(p [2]float64) bool { return (p[side.axis]-side.limit)*side.sign >= 0 }
		var kept [][2]float64
		for i, p := range ring {
			last := ring[(i+len(ring)-1)%len(ring)]
			if in(p) != in(last) {
				t := (side.limit - last[side.axis]) / (p[side.axis] - last[side.axis])
				kept = append(kept, [2]float64{last[0] + t*(p[0]-last[0]), last[1] + t*(p[1]-last[1])})
			}
			if in(p) {
				kept = append(kept, p)
			}
		}
		ring = kept
	}
	twice := 0.0
	for i := 2; i < len(ring); i++ {
		// Measured from the first point, so the numbers stay small.
		ax, ay := ring[i-1][0]-ring[0][0], ring[i-1][1]-ring[0][1]
		bx, by := ring[i][0]-ring[0][0], ring[i][1]-ring[0][1]
		twice += ax*by - ay*bx
	}
	return math.Abs(twice) / 2
}
