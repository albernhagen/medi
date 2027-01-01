package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// snowService is the path of NOAA's daily snow analysis, an ArcGIS map service.
const snowService = "/raster/rest/services/snow/NOHRSC_Snow_Analysis/MapServer"

// The service's numbers for its layers: each map has a picture, and a footprint with the time it is for.
const (
	snowDepthLayer, snowDepthFootprint = 3, 2
	snowWaterLayer, snowWaterFootprint = 7, 6
)

// snowWaterShare is the made-up inches of water in an inch of snow.
const snowWaterShare = 0.3

// madeUpSnow is the snow depth in metres at a point: deeper to the north, in bands, and none in the south. ok is
// false outside the real analysis's grid.
func madeUpSnow(lat, lon float64) (metres float64, ok bool) {
	if lat < 24 || lat > 54 || lon < -130 || lon > -60 {
		return 0, false
	}
	return 2 * math.Min(1, math.Max(0, (lat-35)/12)) * (0.7 + 0.3*math.Sin(lat*4)*math.Cos(lon*3)), true
}

// snowColors are NOAA's colours for snow depth, each from a depth in inches up. Water has them too here, from
// the depth it was made from; the real service has other steps for it.
var snowColors = []struct {
	from  float64
	color color.NRGBA
}{
	{0.39, color.NRGBA{0xab, 0xc1, 0xbf, 255}}, {2, color.NRGBA{0x66, 0xc1, 0xc4, 255}}, {3.9, color.NRGBA{0x63, 0xa9, 0xcb, 255}},
	{9.8, color.NRGBA{0x50, 0x79, 0xc8, 255}}, {20, color.NRGBA{0x3c, 0x3f, 0xc2, 255}}, {39, color.NRGBA{0x57, 0x20, 0xc3, 255}},
	{59, color.NRGBA{0x7d, 0x01, 0xbb, 255}},
}

// snowPicture draws the made-up snow in the asked box, in blocks of 4 pixels, transparent where there is none.
func (p *proxy) snowPicture(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for name, want := range map[string]string{"bboxSR": "3857", "imageSR": "3857", "format": "png32", "transparent": "true", "f": "image"} {
		if q.Get(name) != want {
			p.unknown(w, r, name+" "+q.Get(name))
			return
		}
	}
	if layer := q.Get("layers"); layer != fmt.Sprintf("show:%d", snowDepthLayer) && layer != fmt.Sprintf("show:%d", snowWaterLayer) {
		p.unknown(w, r, "layers "+layer)
		return
	}
	box, err := numberList(q.Get("bbox"), 4)
	if err != nil {
		badRequest(w, err)
		return
	}
	size, err := numberList(q.Get("size"), 2)
	if err != nil || size[0] < 1 || size[1] < 1 || size[0] > 2048 || size[1] > 2048 {
		badRequest(w, fmt.Errorf("size %q is not two numbers up to 2048", q.Get("size")))
		return
	}
	palette := color.Palette{color.NRGBA{}}
	for _, step := range snowColors {
		palette = append(palette, step.color)
	}
	const block = 4
	picture := image.NewPaletted(image.Rect(0, 0, int(size[0]), int(size[1])), palette)
	for y := range picture.Rect.Max.Y {
		for x := range picture.Rect.Max.X {
			if x%block != 0 || y%block != 0 {
				picture.SetColorIndex(x, y, picture.ColorIndexAt(x-x%block, y-y%block))
				continue
			}
			metres, _ := madeUpSnow(unproject(box[0]+(box[2]-box[0])*float64(x)/size[0], box[3]-(box[3]-box[1])*float64(y)/size[1]))
			for i, step := range snowColors {
				if metres*100/cmPerInch >= step.from {
					picture.SetColorIndex(x, y, uint8(i+1))
				}
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(out.Bytes())
}

// unproject turns metres of the web map projection into degrees.
func unproject(x, y float64) (lat, lon float64) {
	const radius = 6378137
	return math.Atan(math.Sinh(y/radius)) * 180 / math.Pi, x / radius * 180 / math.Pi
}

// snowValue answers the made-up snow at a point: depth in metres or water in millimetres, as the real service.
func (p *proxy) snowValue(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at, err := numberList(q.Get("geometry"), 2)
	if err != nil {
		badRequest(w, err)
		return
	}
	value := "-99999"
	metres, ok := madeUpSnow(at[1], at[0])
	switch layer := q.Get("layers"); layer {
	case fmt.Sprintf("all:%d", snowDepthLayer):
		if ok {
			value = strconv.FormatFloat(metres, 'f', 2, 64)
		}
	case fmt.Sprintf("all:%d", snowWaterLayer):
		if ok {
			value = strconv.FormatFloat(metres*1000*snowWaterShare, 'f', 0, 64)
		}
	default:
		p.unknown(w, r, "layers "+layer)
		return
	}
	writeJSON(w, map[string]any{"results": []any{map[string]any{"attributes": map[string]string{"Service Pixel Value": value}}}})
}

// snowValidTime dates the analysis at the last 00:00, 06:00, 12:00 or 18:00 UTC.
func (p *proxy) snowValidTime(w http.ResponseWriter, r *http.Request) {
	if layer := r.PathValue("layer"); layer != strconv.Itoa(snowDepthFootprint) && layer != strconv.Itoa(snowWaterFootprint) {
		p.unknown(w, r, "layer "+layer)
		return
	}
	at := p.now().UTC().Truncate(6 * time.Hour)
	writeJSON(w, map[string]any{"features": []any{map[string]any{"attributes": map[string]any{"idp_validtime": at.UnixMilli()}}}})
}

// numberList reads want numbers with commas between them.
func numberList(text string, want int) ([]float64, error) {
	parts := strings.Split(text, ",")
	if len(parts) != want {
		return nil, fmt.Errorf("%q is not %d numbers", text, want)
	}
	out := make([]float64, want)
	for i, part := range parts {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("%q is not a number", part)
		}
		out[i] = v
	}
	return out, nil
}
