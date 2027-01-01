// Package savedday reads one day's avalanche danger at a point from the forecasts avalanchehistory saved each
// morning (MEDI-885). It is avalanche.KeepToday's adapter: on the evening a center replaces its forecast with
// tomorrow's, today's danger is only in what Medi saved. It reads Firestore through Store and never calls an
// avalanche center.
package savedday

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/ttlcache"
)

const (
	// readTimeout bounds one look-up. The Areas page waits for it, and goes without today's danger after it.
	readTimeout = 3 * time.Second
	// DailyCap is the most look-ups that read Firestore in one process in one UTC day. Each is at most 4
	// queries, so this is about 20,000 document reads, or a cent.
	DailyCap = 5_000
	// maxCached is how many points' answers are kept.
	maxCached = 1024
	// foundTTL, noneTTL and failedTTL are how long each answer is kept. Records are never changed, and a day
	// with none can get one only from a later run.
	foundTTL  = time.Hour
	noneTTL   = 15 * time.Minute
	failedTTL = time.Minute
)

// errDailyCap means the process has made DailyCap look-ups today.
var errDailyCap = errors.New("reached the daily cap of saved avalanche danger look-ups")

// Store reads the saved forecasts and zone maps. avalanchehistory/firestorehistory implements it.
type Store interface {
	// Tiles returns the zone map tiles of one country that hold a point, for each day that has one.
	Tiles(ctx context.Context, country string, latitude, longitude float64, from, to string) ([]avalanchehistory.MapTile, error)
	// ZoneDays returns every issue of one zone's forecast with a valid day in the range.
	ZoneDays(ctx context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error)
}

// Reader answers for a point and a day.
type Reader struct {
	store Store
	now   func() time.Time
	cache *ttlcache.Cache[*avalanche.SavedDay]

	// mu guards the count of look-ups in one UTC day.
	mu       sync.Mutex
	countDay string
	count    int
}

var _ avalanche.SavedDays = (*Reader)(nil)

// New returns a Reader over a Store.
func New(store Store, now func() time.Time) *Reader {
	return &Reader{store: store, now: now, cache: ttlcache.New[*avalanche.SavedDay](maxCached)}
}

// DangerOn implements avalanche.SavedDays.
func (r *Reader) DangerOn(country string, latitude, longitude float64, day time.Time) (*avalanche.SavedDay, error) {
	key := fmt.Sprintf("%s/%v/%v/%s", country, latitude, longitude, day.Format(time.DateOnly))
	return r.cache.Load(key, r.now(),
		func() (*avalanche.SavedDay, error) {
			if err := r.spend(); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
			defer cancel()
			return r.read(ctx, country, latitude, longitude, day)
		},
		func(saved *avalanche.SavedDay, err error) time.Duration {
			switch {
			case err != nil:
				return failedTTL
			case saved == nil:
				return noneTTL
			}
			return foundTTL
		})
}

// spend counts one look-up, or returns errDailyCap when the day's are used up.
func (r *Reader) spend() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if today := r.now().UTC().Format(time.DateOnly); today != r.countDay {
		r.countDay, r.count = today, 0
	}
	if r.count >= DailyCap {
		return errDailyCap
	}
	r.count++
	return nil
}

// read looks for a forecast whose first day is the day, then for the day before's, whose second day it is. Each
// is looked up in the zone that held the point that morning: Colorado and Avalanche Canada regroup their zones
// from day to day, so tonight's zone can have been another area's this morning.
func (r *Reader) read(ctx context.Context, country string, latitude, longitude float64, day time.Time) (*avalanche.SavedDay, error) {
	date := day.Format(time.DateOnly)
	for _, first := range []string{date, day.AddDate(0, 0, -1).Format(time.DateOnly)} {
		tiles, err := r.store.Tiles(ctx, country, latitude, longitude, first, first)
		if err != nil {
			return nil, fmt.Errorf("read the zone map of %s: %w", first, err)
		}
		for _, tile := range tiles {
			zone, ok := tile.Find(latitude, longitude)
			if !ok {
				continue
			}
			records, err := r.store.ZoneDays(ctx, country, zone.CenterID, zone.ZoneID, first, first)
			if err != nil {
				return nil, fmt.Errorf("read the forecasts for %s: %w", first, err)
			}
			if saved := last(records, day); saved != nil {
				return saved, nil
			}
		}
	}
	return nil, nil
}

// last is the day's danger from the last issue that rates it and was in force on it. An older forecast's
// outlook for the day is not today's danger: the center has since replaced it with one Medi didn't save.
func last(records []avalanchehistory.Record, day time.Time) *avalanche.SavedDay {
	date := day.Format(time.DateOnly)
	var out *avalanche.SavedDay
	var issued time.Time
	for _, record := range records {
		i := slices.IndexFunc(record.Danger, func(d avalanchehistory.DangerDay) bool { return d.Date == date })
		inForce := record.ValidUntil.After(day) || record.ValidUntil.IsZero() && record.ValidDay == date
		if i < 0 || !inForce || out != nil && !record.IssuedAt.After(issued) {
			continue
		}
		issued, out = record.IssuedAt, &avalanche.SavedDay{Danger: rating(record.Danger[i]), ExpiresAt: record.ValidUntil}
	}
	return out
}

func rating(d avalanchehistory.DangerDay) avalanche.DangerRating {
	out := avalanche.DangerRating{Date: d.Date}
	out.Upper, out.UpperDetail = avalanche.StoredBand(d.Upper.Level, d.Upper.Given)
	out.Middle, out.MiddleDetail = avalanche.StoredBand(d.Middle.Level, d.Middle.Given)
	out.Lower, out.LowerDetail = avalanche.StoredBand(d.Lower.Level, d.Lower.Given)
	return out
}
