package avalanche

import "math"

const (
	// simplifyToleranceMeters is how far simplification may leave a dropped vertex from the new outline.
	// Rounding adds at most about 8 m, so no vertex ends up more than about 160 m away (MEDI-284).
	simplifyToleranceMeters = 150.0
	// coordinateScale rounds coordinates to 4 decimal places, about 11 m of latitude.
	coordinateScale = 1e4
	// metersPerDegreeLat is the length of one degree of latitude, near enough for map outlines.
	metersPerDegreeLat = 111_320.0
)

// simplifyPolygons simplifies every ring of every polygon. See simplifyRing. A polygon whose
// outline is malformed is dropped with its holes.
func simplifyPolygons(polygons [][][][2]float64) [][][][2]float64 {
	out := make([][][][2]float64, 0, len(polygons))
	for _, poly := range polygons {
		rings := make([][][2]float64, 0, len(poly))
		for i, ring := range poly {
			r := simplifyRing(ring)
			if len(r) == 0 {
				if i == 0 {
					break
				}
				continue
			}
			rings = append(rings, r)
		}
		if len(rings) > 0 {
			out = append(out, rings)
		}
	}
	return out
}

// simplifyRing drops vertices with the Douglas-Peucker method: every dropped vertex is within
// simplifyToleranceMeters of the line that replaces it. Coordinates are then rounded to 4 decimal
// places. A ring that would keep fewer than 4 points, the least a closed GeoJSON ring has, keeps
// all its points, rounded, or as they were when rounding would still leave fewer than 4. Only a
// ring of fewer than 4 points to begin with is dropped, so a polygon never loses its outline
// while keeping its holes.
func simplifyRing(ring [][2]float64) [][2]float64 {
	if len(ring) < 4 {
		return nil
	}
	if out := roundRing(douglasPeucker(ring, simplifyToleranceMeters)); len(out) >= 4 {
		return out
	}
	if out := roundRing(ring); len(out) >= 4 {
		return out
	}
	return append([][2]float64(nil), ring...)
}

// roundRing rounds each point, drops a point equal to the one before it, and closes the ring.
func roundRing(ring [][2]float64) [][2]float64 {
	out := make([][2]float64, 0, len(ring))
	for _, p := range ring {
		r := [2]float64{roundCoord(p[0]), roundCoord(p[1])}
		if len(out) > 0 && out[len(out)-1] == r {
			continue
		}
		out = append(out, r)
	}
	if len(out) > 0 && out[0] != out[len(out)-1] {
		out = append(out, out[0])
	}
	return out
}

func roundCoord(v float64) float64 {
	return math.Round(v*coordinateScale) / coordinateScale
}

// douglasPeucker keeps the first and last points and every point needed so that no dropped point
// is more than tolerance metres from the kept line. Points are [longitude, latitude].
func douglasPeucker(points [][2]float64, tolerance float64) [][2]float64 {
	n := len(points)
	if n < 3 {
		return append([][2]float64(nil), points...)
	}
	// A flat projection around the ring's middle latitude: zones span a degree or two, so a
	// degree of longitude changes length by a few percent at most across one.
	var latSum float64
	for _, p := range points {
		latSum += p[1]
	}
	lonScale := metersPerDegreeLat * math.Cos(latSum/float64(n)*math.Pi/180)
	xy := make([][2]float64, n)
	for i, p := range points {
		xy[i] = [2]float64{p[0] * lonScale, p[1] * metersPerDegreeLat}
	}

	keep := make([]bool, n)
	keep[0], keep[n-1] = true, true
	stack := [][2]int{{0, n - 1}}
	for len(stack) > 0 {
		span := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		first, last := span[0], span[1]
		farthest, farDist := -1, tolerance
		for i := first + 1; i < last; i++ {
			if d := segmentDistance(xy[i], xy[first], xy[last]); d > farDist {
				farthest, farDist = i, d
			}
		}
		if farthest < 0 {
			continue
		}
		keep[farthest] = true
		stack = append(stack, [2]int{first, farthest}, [2]int{farthest, last})
	}

	out := make([][2]float64, 0, n)
	for i, p := range points {
		if keep[i] {
			out = append(out, p)
		}
	}
	return out
}

// segmentDistance is the distance from p to the segment a-b, in the same flat units.
func segmentDistance(p, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	lenSq := dx*dx + dy*dy
	t := 0.0
	if lenSq > 0 {
		t = ((p[0]-a[0])*dx + (p[1]-a[1])*dy) / lenSq
		t = max(0, min(1, t))
	}
	return math.Hypot(p[0]-(a[0]+t*dx), p[1]-(a[1]+t*dy))
}
