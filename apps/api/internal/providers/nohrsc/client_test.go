package nohrsc

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/snowmap"
)

// The numbers and shapes in these samples were read from the live service on 2026-12-31 (MEDI-809). The
// pictures are blank ones of the right size.

// transport answers requests without a network.
type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

func answer(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

// clientOf returns a client whose requests get the answers in turn, the last one again and again, and the
// queries it sent, with the path under "path".
func clientOf(answers ...*http.Response) (*Client, *[]url.Values) {
	sent := &[]url.Values{}
	bodies := make([]string, len(answers))
	for i, a := range answers {
		body, _ := io.ReadAll(a.Body)
		bodies[i] = string(body)
	}
	c := newClient(&http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		q.Set("path", strings.TrimPrefix(r.URL.String()[:strings.Index(r.URL.String(), "?")], baseURL))
		i := min(len(*sent), len(answers)-1)
		*sent = append(*sent, q)
		return answer(answers[i].StatusCode, bodies[i]), nil
	})}, baseURL, slog.New(slog.DiscardHandler), time.Now)
	return c, sent
}

func blankPNG(t *testing.T, size int) string {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func value(v string) *http.Response {
	return answer(200, `{"results":[{"layerId":3,"layerName":"Image","value":"`+v+`","attributes":{"Service Pixel Value":"`+v+`"}}]}`)
}

const htmlError = "<html><body>Error: Error exporting map</body></html>"

var tile = snowmap.Tile{Layer: snowmap.Depth, Z: 4, X: 3, Y: 6}

func TestTile_AsksForATransparentPNGOfTheTilesBox(t *testing.T) {
	picture := blankPNG(t, snowmap.TilePixels)
	for layer, want := range map[snowmap.Layer]string{snowmap.Depth: "show:3", snowmap.Water: "show:7"} {
		c, sent := clientOf(answer(200, picture))
		got, err := c.Tile(context.Background(), snowmap.Tile{Layer: layer, Z: 4, X: 3, Y: 6})
		if err != nil || string(got) != picture {
			t.Fatalf("%s: %d bytes, err %v; want the service's PNG", layer, len(got), err)
		}
		for name, value := range map[string]string{
			"path": "/export", "layers": want, "format": "png32", "transparent": "true", "size": "1024,1024",
			"bboxSR": "3857", "imageSR": "3857", "f": "image",
			"bbox": "-12523442.714243,2504688.542849,-10018754.171395,5009377.085697",
		} {
			if (*sent)[0].Get(name) != value {
				t.Errorf("%s: %s = %q, want %q", layer, name, (*sent)[0].Get(name), value)
			}
		}
	}
}

func TestTile_GivenOneFailure_ThenTheSecondAnswer(t *testing.T) {
	picture := blankPNG(t, snowmap.TilePixels)
	for name, bad := range map[string]*http.Response{
		"status 500 with HTML":  answer(500, htmlError),
		"HTML with status 200":  answer(200, htmlError),
		"JSON with status 200":  answer(200, `{"error":{"code":500,"message":"Error exporting map"}}`),
		"a PNG of another size": answer(200, blankPNG(t, 256)),
	} {
		c, sent := clientOf(bad, answer(200, picture))
		if got, err := c.Tile(context.Background(), tile); err != nil || string(got) != picture || len(*sent) != 2 {
			t.Errorf("%s: %d bytes after %d requests, err %v", name, len(got), len(*sent), err)
		}
	}
}

func TestTile_GivenTwoFailures_ThenAnErrorAndNoThirdRequest(t *testing.T) {
	for name, bad := range map[string]*http.Response{"status 500": answer(500, htmlError), "not a PNG": answer(200, htmlError)} {
		c, sent := clientOf(bad)
		if got, err := c.Tile(context.Background(), tile); err == nil || got != nil || len(*sent) != 2 {
			t.Errorf("%s: %d bytes after %d requests, err %v; want an error after 2", name, len(got), len(*sent), err)
		}
	}
}

func TestInches_ConvertsEachLayersUnit(t *testing.T) {
	for _, station := range []struct {
		name         string
		depth, water string
		depthIn      float64
		waterIn      float64
	}{
		{"Red Mountain Pass", "0.87", "298", 34.25, 11.73},
		{"Berthoud Summit", "0.47", "126", 18.50, 4.96},
		{"Tower", "0.84", "252", 33.07, 9.92},
		{"Paradise, Washington", "1.91", "581", 75.20, 22.87},
		{"Denver", "0", "0", 0, 0},
	} {
		for layer, want := range map[snowmap.Layer]struct {
			sent, layers string
			inches       float64
		}{snowmap.Depth: {station.depth, "all:3", station.depthIn}, snowmap.Water: {station.water, "all:7", station.waterIn}} {
			c, sent := clientOf(value(want.sent))
			got, err := c.Inches(context.Background(), layer, 37.8989, -107.7128)
			if err != nil || got == nil || math.Abs(*got-want.inches) > 0.005 {
				t.Errorf("%s, %s: got %v, err %v; want %v in", station.name, layer, got, err, want.inches)
			}
			q := (*sent)[0]
			if q.Get("path") != "/identify" || q.Get("geometry") != "-107.712800,37.898900" || q.Get("layers") != want.layers || q.Get("sr") != "4326" {
				t.Errorf("%s: asked %v", layer, q)
			}
		}
	}
}

func TestInches_GivenNoData_ThenNilAndNoError(t *testing.T) {
	for name, a := range map[string]*http.Response{
		"-99999": value("-99999"), "float minimum": value("-3.4028235e+38"), "NoData": value("NoData"), "NaN": value("NaN"),
		"no result": answer(200, `{"results":[]}`),
	} {
		c, sent := clientOf(a)
		if got, err := c.Inches(context.Background(), snowmap.Depth, 54.9, -130); got != nil || err != nil || len(*sent) != 1 {
			t.Errorf("%s: got %v, err %v, %d requests; want nil, nil and 1", name, got, err, len(*sent))
		}
	}
}

func TestInches_GivenAnAnswerItCantRead_ThenAnErrorNotNoData(t *testing.T) {
	for name, a := range map[string]*http.Response{
		"HTML": answer(200, htmlError), "an error with status 200": answer(200, `{"error":{"code":400,"message":"Invalid"}}`),
		"no results field": answer(200, `{}`), "another field": answer(200, `{"results":[{"attributes":{"Pixel":"1"}}]}`),
		"words": value("deep"), "status 500": answer(500, htmlError),
	} {
		c, sent := clientOf(a)
		got, err := c.Inches(context.Background(), snowmap.Depth, 37.8989, -107.7128)
		if got != nil || err == nil || len(*sent) != 2 {
			t.Errorf("%s: got %v, err %v, %d requests; want an error after 2", name, got, err, len(*sent))
		}
		if err != nil && strings.Contains(err.Error(), "107.7") {
			t.Errorf("%s: the error holds the point: %v", name, err)
		}
	}
}

func TestValidAt_ReadsEachLayersFootprint(t *testing.T) {
	want := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	for layer, path := range map[snowmap.Layer]string{snowmap.Depth: "/2/query", snowmap.Water: "/6/query"} {
		c, sent := clientOf(answer(200, `{"features":[{"attributes":{"idp_validtime":1798696800000}},{"attributes":{"idp_validtime":1798718400000}}]}`))
		got, err := c.ValidAt(context.Background(), layer)
		if err != nil || !got.Equal(want) {
			t.Errorf("%s: got %v, err %v; want the newest, %v", layer, got, err, want)
		}
		if q := (*sent)[0]; q.Get("path") != path || q.Get("where") != "1=1" || q.Get("outFields") != "idp_validtime" {
			t.Errorf("%s: asked %v", layer, q)
		}
	}
	c, _ := clientOf(answer(200, `{"features":[{"attributes":{"idp_validtime":null}}]}`))
	if got, err := c.ValidAt(context.Background(), snowmap.Depth); err == nil {
		t.Errorf("no time: got %v, want an error", got)
	}
}

func TestClient_MakesAtMostTwoRequestsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running, most, calls atomic.Int32
		c := newClient(&http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			if n := running.Add(1); n > most.Load() {
				most.Store(n)
			}
			time.Sleep(time.Second)
			running.Add(-1)
			return value("1"), nil
		})}, baseURL, slog.New(slog.DiscardHandler), time.Now)
		for range 6 {
			go func() { _, _ = c.Inches(context.Background(), snowmap.Depth, 40, -105) }()
		}
		time.Sleep(10 * time.Second)
		if calls.Load() != 6 || most.Load() != MaxAtOnce {
			t.Errorf("%d requests, %d at once; want 6 and %d", calls.Load(), most.Load(), MaxAtOnce)
		}

		// A caller whose time is up stops waiting for a turn, and makes no request.
		go func() { _, _ = c.Inches(context.Background(), snowmap.Depth, 40, -105) }()
		go func() { _, _ = c.Inches(context.Background(), snowmap.Depth, 40, -105) }()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		if _, err := c.Inches(ctx, snowmap.Depth, 40, -105); !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 8 {
			t.Errorf("err %v after %d requests; want the deadline after 8", err, calls.Load())
		}
		time.Sleep(10 * time.Second)
	})
}

func TestClient_StopsAtTheDailyCapUntilTheNextUTCDay(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	c, sent := clientOf(value("1"))
	c.now = func() time.Time { return now }
	ask := func() error {
		_, err := c.Inches(context.Background(), snowmap.Depth, 40, -105)
		return err
	}
	for range DailyCallCap {
		if err := ask(); err != nil {
			t.Fatal(err)
		}
	}
	if err := ask(); !errors.Is(err, snowmap.ErrDailyCap) || len(*sent) != DailyCallCap {
		t.Errorf("err %v after %d requests, want ErrDailyCap after %d", err, len(*sent), DailyCallCap)
	}
	now = now.Add(time.Minute)
	if err := ask(); err != nil {
		t.Errorf("the next day: %v", err)
	}
}

func TestNewClient_HasATimeoutAndRefusesARedirectOffHTTPS(t *testing.T) {
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test")
	if c.httpClient.Timeout != Timeout {
		t.Errorf("timeout = %v, want %v", c.httpClient.Timeout, Timeout)
	}
	off := &http.Request{URL: &url.URL{Scheme: "http", Host: "mapservices.weather.noaa.gov"}}
	if c.httpClient.CheckRedirect(off, nil) == nil {
		t.Error("a redirect to http was followed")
	}
}
