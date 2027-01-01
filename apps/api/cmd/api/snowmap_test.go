package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/docs"
	"medi/internal/snowmap"

	"github.com/gin-gonic/gin"
)

// snowSource stands in for NOAA behind the real service, and counts its calls.
type snowSource struct {
	picture      []byte
	depth, water *float64
	err          error
	calls        int
}

func (s *snowSource) Tile(context.Context, snowmap.Tile) ([]byte, error) {
	s.calls++
	return s.picture, s.err
}

func (s *snowSource) Inches(_ context.Context, layer snowmap.Layer, _, _ float64) (*float64, error) {
	s.calls++
	if layer == snowmap.Water {
		return s.water, s.err
	}
	return s.depth, s.err
}

func (s *snowSource) ValidAt(_ context.Context, layer snowmap.Layer) (time.Time, error) {
	s.calls++
	hour := 6
	if layer == snowmap.Water {
		hour = 12
	}
	return time.Date(2026, 12, 31, hour, 0, 0, 0, time.UTC), s.err
}

func getSnowMap(source snowmap.Source, paths ...string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	quiet := slog.New(slog.DiscardHandler)
	app := &App{router: gin.New(), logger: quiet, snowMap: snowmap.NewService(source, quiet, time.Now)}
	app.router.GET("/snow/map/:layer/:z/:x/:y", app.handleGetSnowMapTile)
	app.router.GET("/snow/map/point", app.handleGetSnowMapPoint)
	var w *httptest.ResponseRecorder
	for _, path := range paths {
		w = httptest.NewRecorder()
		app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/snow/map/"+path, nil))
	}
	return w
}

func TestHandleGetSnowMapTile_GivenATile_ThenNOAAsPNGAndOneCallForTwoRequests(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"depth/7/25/49", "water/4/3/6"} {
		source := &snowSource{picture: picture.Bytes()}
		w := getSnowMap(source, path, path)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), picture.Bytes()) {
			t.Errorf("%s: status %d, type %q, %d bytes", path, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
		if got := w.Header().Get("Cache-Control"); got != "private, max-age=3600" {
			t.Errorf("%s: Cache-Control = %q", path, got)
		}
		if source.calls != 2 {
			t.Errorf("%s: %d calls for two requests, want the valid time and the tile once", path, source.calls)
		}
	}
}

func TestHandleGetSnowMap_GivenABadRequest_Then400AndNoCall(t *testing.T) {
	source := &snowSource{}
	for _, path := range []string{
		"ice/5/1/1", "depth/3/1/1", "depth/8/1/1", "water/4/16/1", "water/4/1/-1", "depth/five/1/1", "depth/5/1/1.png",
		"point", "point?latitude=37.9", "point?latitude=91&longitude=1", "point?latitude=NaN&longitude=1", "point?latitude=x&longitude=1",
	} {
		if w := getSnowMap(source, path); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%s: status %d: %s", path, w.Code, w.Body)
		}
	}
	if source.calls != 0 {
		t.Errorf("the source was called %d times", source.calls)
	}
}

func TestHandleGetSnowMap_GivenNOAAFails_Then502WithoutItsText(t *testing.T) {
	for _, path := range []string{"depth/7/25/49", "point?latitude=37.9&longitude=-107.7"} {
		w := getSnowMap(&snowSource{err: errors.New("status 500 <html>")}, path)
		if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), `"source_failed"`) || strings.Contains(w.Body.String(), "html") {
			t.Errorf("%s: status %d: %s", path, w.Code, w.Body)
		}
		if got := w.Header().Get("Cache-Control"); got != "" {
			t.Errorf("%s: a failure has Cache-Control %q", path, got)
		}
	}
}

func TestHandleGetSnowMapPoint_GivenSnow_ThenInchesTimesAndCredit(t *testing.T) {
	depth, water := 0.87/0.0254, 298/25.4 // Red Mountain Pass on 2026-12-31
	w := getSnowMap(&snowSource{depth: &depth, water: &water}, "point?latitude=37.8989&longitude=-107.7128")
	want := `{"depthInches":34.25,"waterInches":11.73,"depthValidAt":"2026-12-31T06:00:00Z","waterValidAt":"2026-12-31T12:00:00Z",` +
		`"units":{"snow":"in"},"source":{"name":"NOAA National Weather Service, National Operational Hydrologic Remote Sensing Center",` +
		`"url":"https://www.nohrsc.noaa.gov/nsa/"}}`
	if w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("status %d\n got %s\nwant %s", w.Code, w.Body, want)
	}
}

func TestHandleGetSnowMapPoint_GivenNoData_ThenNullNotZero(t *testing.T) {
	w := getSnowMap(&snowSource{}, "point?latitude=54.9&longitude=-130")
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"depthInches", "waterInches"} {
		if v, has := body[k]; !has || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, has)
		}
	}
}

func TestSwagger_ListsTheSnowMapRoutes(t *testing.T) {
	doc := docs.SwaggerInfo.ReadDoc()
	for _, want := range []string{`"/snow/map/{layer}/{z}/{x}/{y}"`, `"/snow/map/point"`, `"main.SnowMapPointResponse"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("swagger has no %s", want)
		}
	}
}
