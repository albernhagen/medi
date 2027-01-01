// Package snowmap serves pictures of snow depth and snow water over an area, and both numbers at a point, from
// NOAA's daily snow analysis (MEDI-809, ADR-0348). NOAA is asked only for what is not in memory: every answer
// is kept for as long as the analysis it came from is the newest one.
package snowmap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"medi/internal/ttlcache"
)

// Layer is one of the analysis's maps.
type Layer string

const (
	Depth Layer = "depth"
	Water Layer = "water"
)

const (
	// SourceName and SourceURL credit the data and link to NOAA's own page about it.
	SourceName = "NOAA National Weather Service, National Operational Hydrologic Remote Sensing Center"
	SourceURL  = "https://www.nohrsc.noaa.gov/nsa/"

	// MinZoom and MaxZoom are the zooms served. At MaxZoom a tile already shows every 1 km cell of the
	// analysis, so a map enlarges it when it is zoomed in further.
	MinZoom = 4
	MaxZoom = 7
	// TilePixels is the width and height of a tile's picture.
	TilePixels = 1024

	// validFor is how long an analysis's valid time is reused before NOAA is asked for it again, and
	// validRetry how long after a failed check.
	validFor   = time.Hour
	validRetry = 15 * time.Second
	// maxTileBytes is how much memory the pictures may take. The API has 512 MB.
	maxTileBytes = 32 << 20
	// maxPoints is how many point answers are kept, each for at most pointFor.
	maxPoints = 2000
	pointFor  = 24 * time.Hour
	// fetchTimeout bounds one answer from the source, with its wait for a turn and its retry.
	fetchTimeout = 12 * time.Second
)

var (
	// ErrInvalidTile means there is no such tile: an unknown layer, or a zoom or number out of range.
	ErrInvalidTile = errors.New("no such tile")
	// ErrInvalidPoint means the latitude or longitude is out of range.
	ErrInvalidPoint = errors.New("latitude must be -90 to 90 and longitude -180 to 180")
)

// Tile is one square of a standard web map: at zoom z the world is 2^z tiles wide and high, and x and y count
// from its north-west corner.
type Tile struct {
	Layer   Layer
	Z, X, Y int
}

func (t Tile) check() error {
	if t.Layer != Depth && t.Layer != Water {
		return fmt.Errorf("%w: the layer must be depth or water", ErrInvalidTile)
	}
	if t.Z < MinZoom || t.Z > MaxZoom {
		return fmt.Errorf("%w: the zoom must be %d to %d", ErrInvalidTile, MinZoom, MaxZoom)
	}
	if last := 1<<t.Z - 1; t.X < 0 || t.X > last || t.Y < 0 || t.Y > last {
		return fmt.Errorf("%w: x and y must be 0 to %d at zoom %d", ErrInvalidTile, last, t.Z)
	}
	return nil
}

// Bounds are the tile's edges in metres of the web map projection, EPSG:3857.
func (t Tile) Bounds() (west, south, east, north float64) {
	const edge = 20037508.342789244 // half the world's width
	size := 2 * edge / float64(int(1)<<t.Z)
	west, north = -edge+float64(t.X)*size, edge-float64(t.Y)*size
	return west, north - size, west + size, north
}

// Source is the analysis, as the service needs it. Every call may fail; a failure is never a picture or a number.
type Source interface {
	// Tile returns the picture of a tile, a PNG of TilePixels by TilePixels that is transparent where there is
	// no data.
	Tile(ctx context.Context, t Tile) ([]byte, error)
	// Inches returns a layer's value at a point, or nil when the analysis has no data there.
	Inches(ctx context.Context, layer Layer, latitude, longitude float64) (*float64, error)
	// ValidAt returns the time the layer's newest analysis is for.
	ValidAt(ctx context.Context, layer Layer) (time.Time, error)
}

// Point is the analysis at one place. Each layer has a valid time of its own.
type Point struct {
	// DepthIn and WaterIn are inches of snow and of the water in it; nil when the analysis has no value.
	DepthIn, WaterIn           *float64
	DepthValidAt, WaterValidAt time.Time
}

// Service answers from memory, or from the source.
type Service struct {
	source Source
	logger *slog.Logger
	now    func() time.Time

	valid *ttlcache.Cache[time.Time]
	mu    sync.Mutex
	// last is each layer's last known valid time, used while NOAA can't be asked for a newer one.
	last map[Layer]time.Time

	tiles *tileCache
	// fetches keeps nothing. It makes one call for callers that wait for the same tile.
	fetches *ttlcache.Cache[[]byte]
	points  *ttlcache.Cache[Point]
}

// NewService returns a service with empty caches.
func NewService(source Source, logger *slog.Logger, now func() time.Time) *Service {
	return &Service{
		source: source, logger: logger.With("component", "snowmap"), now: now,
		valid: ttlcache.New[time.Time](2), last: map[Layer]time.Time{},
		tiles: newTileCache(maxTileBytes), fetches: ttlcache.New[[]byte](1), points: ttlcache.New[Point](maxPoints),
	}
}

// Tile returns a tile's PNG. An ErrInvalidTile makes no call.
func (s *Service) Tile(t Tile) ([]byte, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	validAt, err := s.validAt(t.Layer)
	if err != nil {
		return nil, err
	}
	key := tileKey{t, validAt.Unix()}
	if picture, ok := s.tiles.get(key); ok {
		return picture, nil
	}
	return s.fetches.Load(fmt.Sprint(key), s.now(), func() ([]byte, error) {
		// Another caller's fetch may have ended since the look above.
		if picture, ok := s.tiles.get(key); ok {
			return picture, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		picture, err := s.source.Tile(ctx, t)
		if err != nil {
			return nil, err
		}
		s.tiles.put(key, picture)
		return picture, nil
	}, func([]byte, error) time.Duration { return 0 })
}

// Point returns the analysis at a point, rounded to a thousandth of a degree (about 100 m; the analysis has a
// value a kilometre), so that close points share an answer. An ErrInvalidPoint makes no call.
func (s *Service) Point(latitude, longitude float64) (Point, error) {
	if !(math.Abs(latitude) <= 90) || !(math.Abs(longitude) <= 180) { // also false for NaN
		return Point{}, ErrInvalidPoint
	}
	latitude, longitude = math.Round(latitude*1000)/1000, math.Round(longitude*1000)/1000
	depthAt, err := s.validAt(Depth)
	if err != nil {
		return Point{}, err
	}
	waterAt, err := s.validAt(Water)
	if err != nil {
		return Point{}, err
	}
	key := fmt.Sprintf("%.3f,%.3f,%d,%d", latitude, longitude, depthAt.Unix(), waterAt.Unix())
	return s.points.Load(key, s.now(), func() (Point, error) {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		depth, err := s.source.Inches(ctx, Depth, latitude, longitude)
		if err != nil {
			return Point{}, err
		}
		water, err := s.source.Inches(ctx, Water, latitude, longitude)
		if err != nil {
			return Point{}, err
		}
		if depth != nil && water != nil && *water > *depth {
			// Snow can't hold more water than its depth, so the water layer's unit may have changed.
			s.logger.Warn("NOAA's snow water is more than its snow depth: left out",
				"latitude", latitude, "longitude", longitude, "depth_in", *depth, "water_in", *water)
			water = nil
		}
		return Point{DepthIn: depth, WaterIn: water, DepthValidAt: depthAt, WaterValidAt: waterAt}, nil
	}, func(_ Point, err error) time.Duration {
		if err != nil {
			return 0
		}
		return pointFor
	})
}

// validAt returns the valid time of a layer's analysis, asked for at most once in validFor. When asking fails,
// the last known one stands in, so that what is in memory can still be served.
func (s *Service) validAt(layer Layer) (time.Time, error) {
	failed := false
	return s.valid.Load(string(layer), s.now(), func() (time.Time, error) {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		at, err := s.source.ValidAt(ctx, layer)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err == nil {
			s.last[layer] = at
			return at, nil
		}
		failed = true
		if last, ok := s.last[layer]; ok {
			s.logger.Warn("could not ask for the snow analysis's valid time: keeping the last one",
				"layer", layer, "valid_at", last, "error", err)
			return last, nil
		}
		return time.Time{}, err
	}, func(time.Time, error) time.Duration {
		if failed {
			return validRetry
		}
		return validFor
	})
}
