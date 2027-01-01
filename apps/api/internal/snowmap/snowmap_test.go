package snowmap

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// fakeSource counts its calls. Each answers after wait.
type fakeSource struct {
	picture      []byte
	values       map[Layer]*float64
	valid        map[Layer]time.Time
	tileErr      error
	valueErr     error
	validErr     error
	wait         time.Duration
	tiles        int
	points       int
	validTimes   int
	lastLatitude float64
}

func (f *fakeSource) Tile(context.Context, Tile) ([]byte, error) {
	f.tiles++
	time.Sleep(f.wait)
	return f.picture, f.tileErr
}

func (f *fakeSource) Inches(_ context.Context, layer Layer, latitude, _ float64) (*float64, error) {
	f.points++
	f.lastLatitude = latitude
	return f.values[layer], f.valueErr
}

func (f *fakeSource) ValidAt(_ context.Context, layer Layer) (time.Time, error) {
	f.validTimes++
	return f.valid[layer], f.validErr
}

func inches(v float64) *float64 { return &v }

var (
	morning = time.Date(2026, 12, 31, 6, 0, 0, 0, time.UTC)
	noon    = morning.Add(6 * time.Hour)
	tile    = Tile{Layer: Depth, Z: 7, X: 25, Y: 49}
)

func newFake() *fakeSource {
	return &fakeSource{
		picture: []byte("png"), values: map[Layer]*float64{Depth: inches(34.25), Water: inches(11.73)},
		valid: map[Layer]time.Time{Depth: morning, Water: noon},
	}
}

// serviceAt returns a service whose clock is *now.
func serviceAt(source Source, now *time.Time) *Service {
	return NewService(source, slog.New(slog.DiscardHandler), func() time.Time { return *now })
}

func TestTile_GivenNoSuchTile_ThenAnErrorAndNoCall(t *testing.T) {
	source, now := newFake(), noon
	s := serviceAt(source, &now)
	for _, bad := range []Tile{
		{"ice", 5, 1, 1}, {"", 5, 1, 1}, {Depth, 3, 1, 1}, {Depth, 8, 1, 1}, {Depth, -1, 0, 0},
		{Depth, 4, 16, 1}, {Depth, 4, 1, 16}, {Water, 7, 128, 1}, {Water, 7, -1, 1}, {Water, 7, 1, -1},
	} {
		if _, err := s.Tile(bad); !errors.Is(err, ErrInvalidTile) {
			t.Errorf("%+v: err = %v, want ErrInvalidTile", bad, err)
		}
	}
	if source.tiles != 0 || source.validTimes != 0 {
		t.Errorf("the source was called %d times", source.tiles+source.validTimes)
	}
	for _, good := range []Tile{{Depth, 4, 0, 0}, {Depth, 4, 15, 15}, {Water, 7, 127, 127}} {
		if _, err := s.Tile(good); err != nil {
			t.Errorf("%+v: %v", good, err)
		}
	}
}

func TestBounds_CoverTheWorldAndTheRightPlace(t *testing.T) {
	const edge = 20037508.342789244
	if w, _, _, n := (Tile{Z: 4}).Bounds(); w != -edge || n != edge {
		t.Errorf("the first tile starts at %v, %v", w, n)
	}
	if _, s, e, _ := (Tile{Z: 4, X: 15, Y: 15}).Bounds(); math.Abs(s+edge) > 1e-6 || math.Abs(e-edge) > 1e-6 {
		t.Errorf("the last tile ends at %v, %v", s, e)
	}
	// Red Mountain Pass, in metres of EPSG:3857, is in tile 25, 49 at zoom 7.
	x, y := -11990534.0, 4564955.0
	if w, s, e, n := tile.Bounds(); x < w || x > e || y < s || y > n {
		t.Errorf("Red Mountain Pass is not in %v, %v, %v, %v", w, s, e, n)
	}
}

func TestTile_AsksOnceForEachAnalysis(t *testing.T) {
	source, now := newFake(), noon
	s := serviceAt(source, &now)
	get := func() {
		t.Helper()
		if got, err := s.Tile(tile); err != nil || string(got) != "png" {
			t.Fatalf("got %q, err %v", got, err)
		}
	}
	get()
	now = now.Add(validFor - time.Second)
	get()
	if source.tiles != 1 || source.validTimes != 1 {
		t.Errorf("within the hour: %d tiles and %d valid times asked, want 1 and 1", source.tiles, source.validTimes)
	}
	now = now.Add(48 * time.Hour)
	get()
	if source.tiles != 1 || source.validTimes != 2 {
		t.Errorf("same analysis: %d tiles and %d valid times asked, want 1 and 2", source.tiles, source.validTimes)
	}
	source.valid[Depth] = noon
	now = now.Add(validFor)
	get()
	if source.tiles != 2 {
		t.Errorf("new analysis: %d tiles asked, want 2", source.tiles)
	}
	if _, err := s.Tile(Tile{Water, tile.Z, tile.X, tile.Y}); err != nil || source.tiles != 3 {
		t.Errorf("the other layer: %d tiles asked, err %v; want 3", source.tiles, err)
	}
}

func TestTile_GivenAFailure_ThenItIsNotKept(t *testing.T) {
	source, now := newFake(), noon
	source.tileErr = errors.New("status 500")
	s := serviceAt(source, &now)
	if got, err := s.Tile(tile); !errors.Is(err, source.tileErr) || got != nil {
		t.Errorf("got %q, err %v", got, err)
	}
	source.tileErr = nil
	if got, err := s.Tile(tile); err != nil || string(got) != "png" || source.tiles != 2 {
		t.Errorf("got %q, err %v after %d calls; want the picture from a second call", got, err, source.tiles)
	}
}

func TestTile_GivenCallersTogether_ThenOneCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source := newFake()
		source.wait = time.Second
		s := NewService(source, slog.New(slog.DiscardHandler), time.Now)
		answered := make(chan string, 5)
		for range 5 {
			go func() {
				got, _ := s.Tile(tile)
				answered <- string(got)
			}()
		}
		for range 5 {
			if got := <-answered; got != "png" {
				t.Errorf("a caller got %q", got)
			}
		}
		if source.tiles != 1 {
			t.Errorf("%d calls, want 1", source.tiles)
		}
	})
}

func TestTile_GivenTheValidTimeCantBeRead(t *testing.T) {
	source, now := newFake(), noon
	down := errors.New("down")
	source.validErr = down
	s := serviceAt(source, &now)
	if _, err := s.Tile(tile); !errors.Is(err, down) || source.tiles != 0 {
		t.Fatalf("never known: err %v, %d tiles asked; want the error and none", err, source.tiles)
	}
	source.validErr = nil
	now = now.Add(validRetry)
	if _, err := s.Tile(tile); err != nil {
		t.Fatalf("after validRetry: %v", err)
	}
	source.validErr = down
	now = now.Add(validFor)
	if got, err := s.Tile(tile); err != nil || string(got) != "png" || source.tiles != 1 {
		t.Errorf("known before: got %q, err %v, %d tiles asked; want the kept picture", got, err, source.tiles)
	}
	asked := source.validTimes
	source.validErr, source.valid[Depth] = nil, noon
	now = now.Add(validRetry)
	if _, err := s.Tile(tile); err != nil || source.validTimes != asked+1 || source.tiles != 2 {
		t.Errorf("NOAA is back: err %v, %d tiles asked; want the new analysis's", err, source.tiles)
	}
}

func TestPoint_AnswersBothLayersWithTheirTimesFromMemoryTheSecondTime(t *testing.T) {
	source, now := newFake(), noon
	s := serviceAt(source, &now)
	for _, latitude := range []float64{37.8989, 37.89912} { // the same thousandth of a degree
		got, err := s.Point(latitude, -107.7128)
		if err != nil || *got.DepthIn != 34.25 || *got.WaterIn != 11.73 || got.DepthValidAt != morning || got.WaterValidAt != noon {
			t.Errorf("got %+v, err %v", got, err)
		}
	}
	if source.points != 2 || source.lastLatitude != 37.899 {
		t.Errorf("%d values asked, at %v; want one a layer, at 37.899", source.points, source.lastLatitude)
	}
	source.valid[Water] = noon.Add(6 * time.Hour)
	now = now.Add(validFor)
	if _, err := s.Point(37.8989, -107.7128); err != nil || source.points != 4 {
		t.Errorf("new analysis: %d values asked, err %v; want 4", source.points, err)
	}
}

func TestPoint_KeepsMissingValuesAndLeavesOutWaterDeeperThanSnow(t *testing.T) {
	for name, tc := range map[string]struct{ depth, water, want *float64 }{
		"no data":              {nil, nil, nil},
		"no snow":              {inches(0), inches(0), inches(0)},
		"no water value":       {inches(5), nil, nil},
		"water as deep":        {inches(5), inches(5), inches(5)},
		"water more than snow": {inches(5), inches(5.1), nil},
	} {
		source, now := newFake(), noon
		source.values = map[Layer]*float64{Depth: tc.depth, Water: tc.water}
		got, err := serviceAt(source, &now).Point(37.9, -107.7)
		if err != nil || got.DepthIn != tc.depth {
			t.Errorf("%s: depth %v, err %v", name, got.DepthIn, err)
		}
		if (got.WaterIn == nil) != (tc.want == nil) || got.WaterIn != nil && *got.WaterIn != *tc.want {
			t.Errorf("%s: water %v, want %v", name, got.WaterIn, tc.want)
		}
	}
}

func TestPoint_Errors(t *testing.T) {
	source, now := newFake(), noon
	s := serviceAt(source, &now)
	for _, at := range [][2]float64{{91, 0}, {-91, 0}, {0, 181}, {0, -181}, {math.NaN(), 0}, {0, math.NaN()}} {
		if _, err := s.Point(at[0], at[1]); !errors.Is(err, ErrInvalidPoint) {
			t.Errorf("%v: err = %v, want ErrInvalidPoint", at, err)
		}
	}
	if source.points+source.validTimes != 0 {
		t.Error("the source was called for a point that doesn't exist")
	}
	source.valueErr = errors.New("status 500")
	if got, err := s.Point(37.9, -107.7); !errors.Is(err, source.valueErr) || got != (Point{}) {
		t.Errorf("got %+v, err %v; want the error, not missing values", got, err)
	}
	source.valueErr = nil
	if _, err := s.Point(37.9, -107.7); err != nil {
		t.Errorf("the failure was kept: %v", err)
	}
}

func TestTileCache_StaysUnderItsSizeAndDropsTheLeastRecentlyUsed(t *testing.T) {
	c := newTileCache(10)
	key := func(x int) tileKey { return tileKey{tile: Tile{X: x}} }
	c.put(key(1), make([]byte, 4))
	c.put(key(1), make([]byte, 4)) // again: counted once
	c.put(key(2), make([]byte, 4))
	c.get(key(1))
	c.put(key(3), make([]byte, 4))
	c.put(key(4), make([]byte, 11)) // never fits
	for x, want := range map[int]bool{1: true, 2: false, 3: true, 4: false} {
		if _, ok := c.get(key(x)); ok != want {
			t.Errorf("tile %d kept = %v, want %v", x, ok, want)
		}
	}
	if c.bytes != 8 || c.order.Len() != 2 {
		t.Errorf("%d bytes in %d tiles, want 8 in 2", c.bytes, c.order.Len())
	}
}
