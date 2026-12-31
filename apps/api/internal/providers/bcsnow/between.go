package bcsnow

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"medi/internal/benchmark"
)

// maxRangeDays bounds the days WaterBetween returns: ten years.
const maxRangeDays = 3660

var _ benchmark.StationWater = (*Client)(nil)

// WaterBetween returns one station's snow water and gauge reading for each UTC day from from to to
// (YYYY-MM-DD, both included, at most maxRangeDays), oldest first, for scoring forecasts against
// (MEDI-366, ADR-0215). A value that is blank, not a number, implausible or not in the files is nil, never 0.
//
// Days from the current-season file's first day on come from SW.csv and PC.csv, and earlier ones from
// SW_DailyArchive.csv and PC_Archive.csv, so each day has one source. A value is the day's last reading, except
// that the snow water archive has one reading a day, usually at 16:00 UTC. Today's is the last one so far.
//
// The archives are downloaded only for a range that starts before this season. PC_Archive.csv is about 71 MB
// and took 41 seconds, so a first call can take minutes: don't make one while a person waits.
//
// It fails when a file it needs fails or has no column for the station. The one exception is an archive that
// was read before: when its daily refresh fails, the last good copy is served, with a warning in the log and
// no error, however old it is. Days added to the archive since are nil. That also holds for up to a day after
// the files start again on October 1: a copy fetched before then can lack the season that just ended.
func (c *Client) WaterBetween(stationID, from, to string) ([]benchmark.DailyWater, error) {
	first, err := time.Parse(dateLayout, from)
	if err != nil {
		return nil, fmt.Errorf("bad first day %q: %w", from, err)
	}
	last, err := time.Parse(dateLayout, to)
	if err != nil {
		return nil, fmt.Errorf("bad last day %q: %w", to, err)
	}
	if last.Before(first) {
		return nil, fmt.Errorf("the last day %s is before the first day %s", to, from)
	}
	if last.After(first.AddDate(0, 0, maxRangeDays-1)) {
		return nil, fmt.Errorf("%s to %s is more than %d days", from, to, maxRangeDays)
	}

	var water, precip map[string]float64
	var waterErr, precipErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		water, waterErr = c.valuesBetween(SnowWater, waterArchive, stationID, first, last)
	}()
	go func() {
		defer wg.Done()
		precip, precipErr = c.valuesBetween(Precipitation, precipArchive, stationID, first, last)
	}()
	wg.Wait()
	if err := errors.Join(waterErr, precipErr); err != nil {
		return nil, err
	}

	out := []benchmark.DailyWater{}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		day := benchmark.DailyWater{Date: d.Format(dateLayout)}
		if v, ok := water[day.Date]; ok {
			day.WaterIn = &v
		}
		if v, ok := precip[day.Date]; ok {
			day.PrecipIn = &v
		}
		out = append(out, day)
	}
	return out, nil
}

// valuesBetween returns one station's values by date from first to last, in inches: from the archive before
// the season file's first day, from the season file after.
func (c *Client) valuesBetween(season File, archive dailyFile, stationID string, first, last time.Time) (map[string]float64, error) {
	from, to := first.Format(dateLayout), last.Format(dateLayout)
	t, err := c.load(season)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	// A season file with no row yet leaves every day to the archive.
	if t.firstDate == "" || from < t.firstDate {
		a, err := c.loadArchive(archive)
		if err != nil {
			return nil, err
		}
		if !a.columns[stationID] {
			return nil, noColumn(stationID, archive.name)
		}
		for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
			date := d.Format(dateLayout)
			if t.firstDate != "" && date >= t.firstDate {
				break
			}
			if mm, ok := a.stations[stationID].at(dayNumber(d)); ok {
				out[date] = units[archive.values].convert(mm)
			}
		}
	}
	if t.firstDate != "" && to >= t.firstDate {
		if !t.columns[stationID] {
			return nil, noColumn(stationID, string(season)+".csv")
		}
		for _, v := range t.daily[stationID] {
			// A row dated after the fetch is a mistake in the file.
			if v.date >= from && v.date <= to && v.date <= t.lastDate {
				out[v.date] = v.value
			}
		}
	}
	return out, nil
}

func noColumn(stationID, file string) error {
	return fmt.Errorf("station %s has no column in %s", stationID, file)
}
