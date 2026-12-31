package snowpack

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Saved snow water (MEDI-496, ADR-0204). Alberta publishes only each station's last 5 days, so the nightly
// digest command saves each day's reading and the season answer fills this season's line, and later the past
// seasons, from the saved days. These are the water standing in the snow, apart from measuredwater's daily
// gains.
const (
	// SavedNetworkAB names Alberta's stations in the store.
	SavedNetworkAB = "AB"
	// MaxStationsSaved is the most stations one run asks, one call each.
	MaxStationsSaved = 20
	// savedDaysBack is how many days before today a run saves. The source's 5 days of readings, up to now,
	// start part way through the fifth day before today.
	savedDaysBack = 5
	// saveWorkers stations are read at a time, each with at most saveStationTimeout, so MaxStationsSaved
	// stations fit the step's 30 seconds and slow ones never keep the later ones from their turn.
	saveWorkers        = 4
	saveStationTimeout = 6 * time.Second
	// firstSavedSeason is 2026-27, the first season with saved days.
	firstSavedSeason = 2027
	// savedReadTimeout bounds reading the saved days for one answer.
	savedReadTimeout = 5 * time.Second
	mmPerInch        = 25.4
)

// DailyReading is the last snow water reading of one station's day.
type DailyReading struct {
	// Date is the day in the station's time zone, YYYY-MM-DD.
	Date    string
	WaterMM float64
	ReadAt  time.Time
}

// RecentReadings is a network that publishes only its stations' last days. absnow.Client implements it.
type RecentReadings interface {
	Stations() ([]NetworkStation, error)
	// RecentReadings returns the last reading of each day the station's file has one for, oldest first. A day
	// without a reading has no entry. It makes one call.
	RecentReadings(ctx context.Context, stationID string) ([]DailyReading, error)
}

// StationWaterStore keeps daily readings. firestorestationwater implements it.
type StationWaterStore interface {
	// Range returns the station's saved days from one date to another, both included, oldest first, in one
	// query. The dates are at most a season apart.
	Range(ctx context.Context, network, stationID, from, to string) ([]DailyReading, error)
	// Put saves each reading, replacing the day's earlier one.
	Put(ctx context.Context, network, stationID string, readings []DailyReading) error
}

// SaveReport counts what one run did. Failed stations could not be read or saved; Left is how many were past
// MaxStationsSaved.
type SaveReport struct {
	Stations, DaysSaved, Failed, Left int
}

// SaveRecentWater saves the last days of every Alberta station: a day with no reading is left alone, and a
// saved day is replaced only by a newer reading, or by a corrected value for the same reading. A station that
// fails is logged and the rest go on; err is set only when there is no station list.
func SaveRecentWater(ctx context.Context, source RecentReadings, store StationWaterStore, now time.Time, logger *slog.Logger) (SaveReport, error) {
	stations, err := source.Stations()
	if err != nil {
		return SaveReport{}, fmt.Errorf("get the station list: %w", err)
	}
	var report SaveReport
	if len(stations) > MaxStationsSaved {
		report.Left = len(stations) - MaxStationsSaved
		stations = stations[:MaxStationsSaved]
	}
	report.Stations = len(stations)
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		slots = make(chan struct{}, saveWorkers)
	)
	for _, st := range stations {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			sctx, cancel := context.WithTimeout(ctx, saveStationTimeout)
			defer cancel()
			n, err := saveStation(sctx, source, store, st.ID, now)
			mu.Lock()
			defer mu.Unlock()
			report.DaysSaved += n
			if err != nil {
				report.Failed++
				logger.Warn("snow water: a station's days were not saved", "station", st.ID, "error", err)
			}
		})
	}
	wg.Wait()
	return report, nil
}

// saveStation saves one Alberta station's new readings and returns how many days it wrote.
func saveStation(ctx context.Context, source RecentReadings, store StationWaterStore, id string, now time.Time) (int, error) {
	readings, err := source.RecentReadings(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("read the station: %w", err)
	}
	today := now.In(abDayZone)
	from, to := today.AddDate(0, 0, -savedDaysBack).Format(dateLayout), today.Format(dateLayout)
	saved, err := store.Range(ctx, SavedNetworkAB, id, from, to)
	if err != nil {
		return 0, fmt.Errorf("read the saved days: %w", err)
	}
	byDate := make(map[string]DailyReading, len(saved))
	for _, s := range saved {
		byDate[s.Date] = s
	}
	var fresh []DailyReading
	for _, r := range readings {
		if r.Date < from || r.Date > to {
			continue
		}
		if s, ok := byDate[r.Date]; ok &&
			(r.ReadAt.Before(s.ReadAt) || (r.ReadAt.Equal(s.ReadAt) && r.WaterMM == s.WaterMM)) {
			continue
		}
		fresh = append(fresh, r)
	}
	if len(fresh) == 0 {
		return 0, nil
	}
	if err := store.Put(ctx, SavedNetworkAB, id, fresh); err != nil {
		return 0, fmt.Errorf("save the days: %w", err)
	}
	return len(fresh), nil
}

// readSavedSeasons returns the station's saved days from the first saved season through the season last, one
// query a season. A season before current counts only when complete, with at least MinSeasonValues days.
func readSavedSeasons(store StationWaterStore, network, stationID string, current, last int) ([]WaterValue, error) {
	ctx, cancel := context.WithTimeout(context.Background(), savedReadTimeout)
	defer cancel()
	var out []WaterValue
	for season := firstSavedSeason; season <= last; season++ {
		start := seasonStart(season)
		end := seasonStart(season+1).AddDate(0, 0, -1)
		days, err := store.Range(ctx, network, stationID, start.Format(dateLayout), end.Format(dateLayout))
		if err != nil {
			return nil, fmt.Errorf("read the saved days of season %d: %w", season, err)
		}
		if season < current && len(days) < MinSeasonValues {
			continue
		}
		for _, d := range days {
			out = append(out, WaterValue{Date: d.Date, WaterIn: d.WaterMM / mmPerInch})
		}
	}
	return out, nil
}
