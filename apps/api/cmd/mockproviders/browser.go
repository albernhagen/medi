package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
)

// What a browser or its push server is asked for: the map's background and phone notifications.

// push takes a notification and lists it in /_mock/log. The body is encrypted for the device, so only its size
// is kept.
func (p *proxy) push(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		badRequest(w, err)
		return
	}
	p.mu.Lock()
	p.pushed = append(p.pushed, pushed{At: p.now().UTC(), Path: r.URL.Path, Bytes: len(body)})
	if len(p.pushed) > maxListed {
		p.pushed = p.pushed[1:]
	}
	p.mu.Unlock()
	w.WriteHeader(http.StatusCreated)
}

// mapStyle is a blank map: a plain background with no towns or roads. Medi draws its zones and pins on it.
func (p *proxy) mapStyle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, map[string]any{
		"version": 8, "name": "Made up for testing", "sources": map[string]any{},
		"layers": []map[string]any{{"id": "background", "type": "background", "paint": map[string]string{"background-color": "#e8e8e8"}}},
	})
}

// flatTile is a terrain tile at sea level everywhere, in the terrarium encoding.
var flatTile = func() []byte {
	tile := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	draw.Draw(tile, tile.Bounds(), image.NewUniform(color.NRGBA{R: 128, A: 255}), image.Point{}, draw.Src)
	var out bytes.Buffer
	if err := png.Encode(&out, tile); err != nil {
		panic(err) // a fixed image into memory: it can't fail
	}
	return out.Bytes()
}()

func (p *proxy) terrainTile(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(flatTile)
}
