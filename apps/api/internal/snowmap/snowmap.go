// Package snowmap serves pictures of snow depth and snow water over an area, and both numbers at a point, from
// NOAA's daily snow analysis (MEDI-809, ADR-0348). NOAA is asked only for what is not in memory: every answer
// is kept for as long as the analysis it came from is the newest one NOAA has confirmed in the last day.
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
	// maxUnconfirmed is how long after the source last gave a valid time it still stands in when asking
	// fails. After that, nothing is served until the source gives one again.
	maxUnconfirmed = 24 * time.Hour
	// staleWait is how long an answer waits for a check when a time can stand in. The source normally answers
	// in about 0.3 s, and Cloud Run gives almost no CPU to a check that no request is waiting for.
	staleWait = time.Second
	// maxTileBytes is how much memory the pictures may take. The API has 512 MB.
	maxTileBytes = 32 << 20
	// maxPoints is how many point answers are kept, each for at most pointFor.
	maxPoints = 2000
	pointFor  = 24 * time.Hour
	// fetchTimeout bounds one whole answer: the wait for the valid time, and the source's calls with their waits
	// for a turn and their retries. A check of the valid time has the same bound.
	fetchTimeout = 12 * time.Second
)

var (
	// ErrInvalidTile means there is no such tile: an unknown layer, or a zoom or number out of range.
	ErrInvalidTile = errors.New("no such tile")
	// ErrInvalidPoint means the latitude or longitude is out of range.
	ErrInvalidPoint = errors.New("latitude must be -90 to 90 and longitude -180 to 180")
	// ErrDailyCap is what a Source returns when the day's calls are used up; none is made until the next UTC day.
	ErrDailyCap = errors.New("reached the daily cap of calls to NOAA's snow service")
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

	mu    sync.Mutex // guards what valid points to
	valid map[Layer]*validTime

	tiles  *tileCache
	points *ttlcache.Cache[Point]
	// fetches and pointFetches keep nothing. Each makes one answer for callers that wait for the same tile or
	// point, so the first caller's deadline bounds them all.
	fetches      *ttlcache.Cache[[]byte]
	pointFetches *ttlcache.Cache[Point]
}

// validTime is what is known of a layer's newest analysis.
type validTime struct {
	// at is the analysis's time, and confirmed when the source last gave it. Both are zero when it never has.
	at, confirmed time.Time
	// next is when to ask again, and err why the last check failed.
	next time.Time
	err  error
	// checking is closed when the check in flight ends. It is nil when there is none.
	checking chan struct{}
}

// usable reports whether at may still be served.
func (v *validTime) usable(now time.Time) bool {
	return !v.confirmed.IsZero() && now.Sub(v.confirmed) < maxUnconfirmed
}

// NewService returns a service with empty caches.
func NewService(source Source, logger *slog.Logger, now func() time.Time) *Service {
	return &Service{
		source: source, logger: logger.With("component", "snowmap"), now: now,
		valid: map[Layer]*validTime{Depth: {}, Water: {}},
		tiles: newTileCache(maxTileBytes), points: ttlcache.New[Point](maxPoints),
		fetches: ttlcache.New[[]byte](1), pointFetches: ttlcache.New[Point](1),
	}
}

// Tile returns a tile's PNG. An ErrInvalidTile makes no call.
func (s *Service) Tile(t Tile) ([]byte, error) {
	if err := t.check(); err != nil {
		return nil, err
	}
	return s.fetches.Load(fmt.Sprint(t), s.now(), func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		validAt, err := s.validAt(ctx, t.Layer)
		if err != nil {
			return nil, err
		}
		key := tileKey{t, validAt.Unix()}
		if picture, ok := s.tiles.get(key); ok {
			return picture, nil
		}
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
	place := fmt.Sprintf("%.3f,%.3f", latitude, longitude)
	return s.pointFetches.Load(place, s.now(), func() (Point, error) {
		ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()
		depthAt, err := s.validAt(ctx, Depth)
		if err != nil {
			return Point{}, err
		}
		waterAt, err := s.validAt(ctx, Water)
		if err != nil {
			return Point{}, err
		}
		key := fmt.Sprintf("%s,%d,%d", place, depthAt.Unix(), waterAt.Unix())
		return s.points.Load(key, s.now(), func() (Point, error) {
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
	}, func(Point, error) time.Duration { return 0 })
}

// validAt returns the valid time of a layer's analysis, asked for at most once in validFor. The last one the
// source gave stands in when asking fails or takes over staleWait, until it is maxUnconfirmed old. ctx bounds
// the wait when there is none to stand in.
func (s *Service) validAt(ctx context.Context, layer Layer) (time.Time, error) {
	s.mu.Lock()
	v := s.valid[layer]
	started := v.checking == nil && !s.now().Before(v.next)
	if started {
		v.checking = make(chan struct{})
		go s.check(layer, v.checking)
	}
	done, kept := v.checking, v.usable(s.now())
	// While checks fail, only the caller that started one waits for it, and the others are answered at once.
	if done != nil && (!kept || started || v.err == nil) {
		s.mu.Unlock()
		wait := ctx
		if kept {
			var cancel context.CancelFunc
			wait, cancel = context.WithTimeout(ctx, staleWait)
			defer cancel()
		}
		select {
		case <-done:
		case <-wait.Done():
		}
		s.mu.Lock()
	}
	defer s.mu.Unlock()
	switch {
	case v.usable(s.now()):
		return v.at, nil
	case v.err != nil:
		return time.Time{}, fmt.Errorf("the analysis's valid time is not known: %w", v.err)
	default:
		return time.Time{}, errors.New("the analysis's valid time is not known: no answer yet")
	}
}

// check asks the source for a layer's valid time, then closes done. It is not tied to the caller that started
// it, who may stop waiting.
func (s *Service) check(layer Layer, done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	at, err := s.source.ValidAt(ctx, layer)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer close(done)
	v, now := s.valid[layer], s.now()
	v.checking, v.err = nil, err
	if err != nil {
		v.next = now.Add(validRetry)
		s.logger.Warn("could not ask for the snow analysis's valid time",
			"layer", layer, "last_valid_at", v.at, "last_confirmed", v.confirmed, "error", err)
		return
	}
	v.at, v.confirmed, v.next = at, now, now.Add(validFor)
}
