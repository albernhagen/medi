// Package savedday reads one day's avalanche danger at a point from the forecasts avalanchehistory saved each
// morning (MEDI-885). It is avalanche.KeepToday's adapter: on the evening a center replaces its forecast with
// tomorrow's, today's danger is in what Medi saved. A center can also update today's forecast after the
// morning's runs, so it asks the source through Published for the issues it didn't save.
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
	// ListCap is the most calls to Published in one process in one UTC day. One answers every zone of a US
	// center whose zones were published together, and is kept for an hour.
	ListCap = 500
	// maxLists is how many of Published's answers are kept.
	maxLists = 64
	// maxSteps is the most calls one look-up makes for a Canadian zone: one for the forecast just before the one
	// that replaced today's, and more when the evening's was reissued or today's had ended by then.
	maxSteps = 4
	// blockedFor is how long a source that refused a call (403 or 429) is not asked again, for any center or day.
	blockedFor = time.Hour
	// maxCached is how many points' answers are kept.
	maxCached = 1024
	// foundTTL, noneTTL and failedTTL are how long each answer is kept. Records are never changed, and a day
	// with none can get one only from a later run.
	foundTTL  = time.Hour
	noneTTL   = 15 * time.Minute
	failedTTL = time.Minute
)

var (
	// errDailyCap means the process has made DailyCap look-ups today.
	errDailyCap = errors.New("reached the daily cap of saved avalanche danger look-ups")
	// errListCap means the process has made ListCap calls to Published today.
	errListCap = errors.New("reached the daily cap of calls for updated avalanche forecasts")
)

// Store reads the saved forecasts and zone maps. avalanchehistory/firestorehistory implements it.
type Store interface {
	// Tiles returns the zone map tiles of one country that hold a point, for each day that has one.
	Tiles(ctx context.Context, country string, latitude, longitude float64, from, to string) ([]avalanchehistory.MapTile, error)
	// ZoneDays returns every issue of one zone's forecast with a valid day in the range.
	ZoneDays(ctx context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error)
}

// Published asks a source what a center issued, since a center can update today's forecast after Medi's
// morning runs. avalanchehistory/sources.Published implements it.
type Published interface {
	// Issues returns one record for each zone of the center's forecasts around the local day that starts at
	// day, up to the ones in force just before the time before. For Canada it is only the ones in force then,
	// so a zone has no record when it had no forecast at that time. Each call makes one call to the source. An
	// error that is avalanchehistory.ErrBlocked means the source refused it.
	Issues(ctx context.Context, country, centerID string, day, before time.Time) ([]avalanchehistory.Record, error)
}

// Reader answers for a point and a day.
type Reader struct {
	store     Store
	published Published
	now       func() time.Time
	cache     *ttlcache.Cache[*avalanche.SavedDay]
	lists     *ttlcache.Cache[[]avalanchehistory.Record]

	// mu guards the counts of one UTC day and blockedUntil.
	mu       sync.Mutex
	countDay string
	count    int
	listed   int
	// blockedUntil is when a source that refused a call may be asked again, by country: each has one source.
	blockedUntil map[string]time.Time
}

var _ avalanche.SavedDays = (*Reader)(nil)

// New returns a Reader over a Store and the sources.
func New(store Store, published Published, now func() time.Time) *Reader {
	return &Reader{store: store, published: published, now: now, blockedUntil: map[string]time.Time{},
		cache: ttlcache.New[*avalanche.SavedDay](maxCached), lists: ttlcache.New[[]avalanchehistory.Record](maxLists)}
}

// DangerOn implements avalanche.SavedDays.
func (r *Reader) DangerOn(country string, latitude, longitude float64, day, replacedAt time.Time) (*avalanche.SavedDay, error) {
	key := fmt.Sprintf("%s/%v/%v/%s/%d", country, latitude, longitude, day.Format(time.DateOnly), replacedAt.Unix())
	return r.cache.Load(key, r.now(),
		func() (*avalanche.SavedDay, error) {
			if err := r.spend(); err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
			defer cancel()
			before := replacedAt
			if before.IsZero() {
				before = r.now()
			}
			return r.read(ctx, country, latitude, longitude, day, before)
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
	return r.spendFrom(&r.count, DailyCap, errDailyCap)
}

// spendFrom adds one to a count of the UTC day, or returns used when the count has reached limit.
func (r *Reader) spendFrom(count *int, limit int, used error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if today := r.now().UTC().Format(time.DateOnly); today != r.countDay {
		r.countDay, r.count, r.listed = today, 0, 0
	}
	if *count >= limit {
		return used
	}
	*count++
	return nil
}

// read looks for a forecast whose first day is the day, then for the day before's, whose second day it is. Each
// is looked up in the zone that held the point that morning: Colorado and Avalanche Canada regroup their zones
// from day to day, so tonight's zone can have been another area's this morning.
func (r *Reader) read(ctx context.Context, country string, latitude, longitude float64, day, before time.Time) (*avalanche.SavedDay, error) {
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
			saved, err := r.store.ZoneDays(ctx, country, zone.CenterID, zone.ZoneID, first, first)
			if err != nil {
				return nil, fmt.Errorf("read the forecasts for %s: %w", first, err)
			}
			newest := r.newestUS
			if country == "CA" {
				newest = r.newestCanada
			}
			found, err := newest(ctx, zone, saved, day, before)
			if err != nil {
				return nil, fmt.Errorf("ask %s for updates to the forecast for %s: %w", zone.CenterID, date, err)
			}
			if found != nil {
				return found, nil
			}
		}
	}
	return nil, nil
}

// newestUS is the day's danger in a US zone's last issue from before the forecast that replaced it. avalanche.org
// lists every issue around the day, and they count beside the saved ones.
func (r *Reader) newestUS(ctx context.Context, zone avalanchehistory.MapZone, saved []avalanchehistory.Record, day, before time.Time) (*avalanche.SavedDay, error) {
	listed, err := r.issues(ctx, "US", zone.CenterID, day, before)
	if err != nil {
		return nil, err
	}
	// The source's first: of two with one issue time, last keeps the one it still shows.
	records := slices.DeleteFunc(append(ofZone(listed, zone.ZoneID), saved...), func(record avalanchehistory.Record) bool {
		return !record.IssuedAt.Before(before)
	})
	return last(records, day), nil
}

// newestCanada is the day's danger in a Canadian zone's last issue from before the forecast that replaced it.
// Avalanche Canada answers only with the forecasts in force at one time, so this steps back from before: past an
// evening forecast that was reissued, and over a gap between the end of today's forecast and the next one. A
// saved forecast only says when today's ended. Its rating is not shown unless the source gives it too: it can
// have been raised since.
func (r *Reader) newestCanada(ctx context.Context, zone avalanchehistory.MapZone, saved []avalanchehistory.Record, day, before time.Time) (*avalanche.SavedDay, error) {
	for range maxSteps {
		listed, err := r.issues(ctx, "CA", zone.CenterID, day, before)
		if err != nil {
			return nil, err
		}
		inForce := ofZone(listed, zone.ZoneID)
		if found := last(inForce, day); found != nil {
			return found, nil
		}
		var earlier time.Time
		for _, record := range inForce {
			earlier = latestBefore(before, earlier, record.IssuedAt)
		}
		if len(inForce) == 0 {
			for _, record := range saved {
				earlier = latestBefore(before, earlier, record.ValidUntil)
			}
		}
		// A forecast replaced or ended before the day began was never in force on it.
		if !earlier.After(day) {
			return nil, nil
		}
		before = earlier
	}
	return nil, nil
}

// latestBefore is the later of a and b, leaving out b when it isn't before limit.
func latestBefore(limit, a, b time.Time) time.Time {
	if b.Before(limit) && b.After(a) {
		return b
	}
	return a
}

// ofZone is the records of one zone, in a new slice.
func ofZone(records []avalanchehistory.Record, zoneID string) []avalanchehistory.Record {
	var out []avalanchehistory.Record
	for _, record := range records {
		if record.ZoneID == zoneID {
			out = append(out, record)
		}
	}
	return out
}

// issues is Published's answer, kept so that a center's zones share one call. A source that refused a call is
// not asked again until blockedFor has passed.
func (r *Reader) issues(ctx context.Context, country, centerID string, day, before time.Time) ([]avalanchehistory.Record, error) {
	key := fmt.Sprintf("%s/%s/%s/%d", country, centerID, day.Format(time.DateOnly), before.Unix())
	return r.lists.Load(key, r.now(),
		func() ([]avalanchehistory.Record, error) {
			if until := r.blocked(country); r.now().Before(until) {
				return nil, fmt.Errorf("%w; not asked again until %s", avalanchehistory.ErrBlocked, until.UTC().Format(time.RFC3339))
			}
			if err := r.spendFrom(&r.listed, ListCap, errListCap); err != nil {
				return nil, err
			}
			records, err := r.published.Issues(ctx, country, centerID, day, before)
			if errors.Is(err, avalanchehistory.ErrBlocked) {
				r.block(country)
			}
			return records, err
		},
		func(_ []avalanchehistory.Record, err error) time.Duration {
			if err != nil {
				return failedTTL
			}
			return foundTTL
		})
}

// blocked is when a country's source may be asked again; zero when it hasn't refused a call.
func (r *Reader) blocked(country string) time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.blockedUntil[country]
}

// block notes that a country's source refused a call.
func (r *Reader) block(country string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.blockedUntil[country] = r.now().Add(blockedFor)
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
