package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The Areas map's two hosts, for a browser that uses this proxy. The browser asks from Medi's page, so both
// allow any origin, as the real ones do.

// mapStyle is OpenFreeMap: a style that is one plain colour, and fonts with no letters in them.
func (a *answers) mapStyle(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.URL.Path == "/styles/liberty":
		w.Header().Set("Access-Control-Allow-Origin", "*")
		writeJSON(w, map[string]any{
			"version": 8, "name": "Made-up map", "sources": map[string]any{},
			"glyphs": "https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf",
			"layers": []any{map[string]any{"id": "background", "type": "background", "paint": map[string]string{"background-color": "#e8ece4"}}},
		})
	case strings.HasPrefix(r.URL.Path, "/fonts/") && strings.HasSuffix(r.URL.Path, ".pbf"):
		// An empty message is a valid font range with no glyphs.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	default:
		return false
	}
	return true
}

var terrainPath = regexp.MustCompile(`^/terrarium/([0-9]{1,2})/([0-9]{1,7})/([0-9]{1,7})\.png$`)

// terrainTile is a 256-pixel tile of made-up hills. Its height is red*256 + green + blue/256 - 32768 metres.
func (a *answers) terrainTile(w http.ResponseWriter, r *http.Request) bool {
	m := terrainPath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		return false
	}
	z, _ := strconv.Atoi(m[1])
	x, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	const side = 256
	across := math.Exp2(float64(z)) * side
	tile := image.NewNRGBA(image.Rect(0, 0, side, side))
	for row := range side {
		for column := range side {
			// The place on the world map, 0 to 1 each way, so neighbouring tiles meet.
			east, south := float64(x*side+column)/across, float64(y*side+row)/across
			height := 2000 + 700*math.Sin(east*2400)*math.Cos(south*2100) + 250*math.Sin(east*9000+south*7000)
			v := height + 32768
			tile.SetNRGBA(column, row, color.NRGBA{R: uint8(int(v) >> 8), G: uint8(int(v) & 255), B: uint8((v - math.Floor(v)) * 256), A: 255})
		}
	}
	var body bytes.Buffer
	if err := png.Encode(&body, tile); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(body.Bytes())
	return true
}
