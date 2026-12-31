package snowpack

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"medi/internal/providers/snotel"
)

// Map stations: every snow station around a point, for the Maps tab (MEDI-810). The station table's rules
// (stations.go) apply to each station; the range and the number of stations are larger, and SNOTEL's readings
// come from one call for all of them.
const (
	// MapMaxDistanceMiles is the furthest a map station may be from the point, in a straight line.
	MapMaxDistanceMiles = 50.0
	// MaxMapStations is the most stations one answer has. It is also the most SNOTEL stations asked for.
	MaxMapStations = snotel.MaxMapTriplets
	// mapReadingDays is how many days of values are asked for: today, the MaxReadingAgeDays a reading may be
	// old, and the day before that for the 24-hour rise.
	mapReadingDays = MaxReadingAgeDays + 2
	// MaxMapCallsPerDay caps the map's SNOTEL readings calls of one API process in a UTC day, across every
	// user (R-MEDI-810). Past it, SNOTEL is marked failed on the map until the next UTC day.
	MaxMapCallsPerDay = 1000
	// maxCachedMapAnswers bounds the map's cache, one entry per set of stations and day.
	maxCachedMapAnswers = 200
)

// mapElements are the elements the map asks for.
var mapElements = []string{snotel.SnowDepthElement, snotel.WaterEquivalentElement}

var errMapDailyCap = errors.New("reached the daily cap of SNOTEL readings calls for the map")

// bcMapArea is British Columbia's extent plus more than MapMaxDistanceMiles: bcArea, for the map's range.
var bcMapArea = struct{ minLat, maxLat, minLon, maxLon float64 }{47.4, 60.9, -140.8, -112.8}

// MapStations is the map's answer for one point.
type MapStations struct {
	// Stations are the stations with a recent reading, nearest first, at most MaxMapStations. NewSnow3dIn,
	// NewSnow7dIn and AirTempF are not part of a map answer: the map does not ask for them.
	Stations []StationReadings
	// Sources are the sources asked, SNOTEL first, each marked failed when its station list or readings
	// could not be fetched. British Columbia's is listed only for a point near the province.
	Sources []SourceStatus
}

func (s *service) GetMapStations(latitude, longitude float64) (MapStations, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return MapStations{}, err
	}
	now := s.now()
	snotelSource := SourceStatus{Network: NetworkSNOTEL, Name: SourceName, URL: SourceURL}
	askBC := s.bc != nil && latitude >= bcMapArea.minLat && latitude <= bcMapArea.maxLat &&
		longitude >= bcMapArea.minLon && longitude <= bcMapArea.maxLon

	stations, listErr := s.stationList(now)
	if listErr != nil && !askBC {
		return MapStations{}, listErr
	}
	// A triplet the client refuses would fail the whole batch, so such a station is left out first.
	valid := slices.DeleteFunc(slices.Clone(stations), func(st Station) bool { return !snotel.ValidTriplet(st.Triplet) })
	near := nearest(latitude, longitude, valid, MapMaxDistanceMiles, MaxMapStations)
	firstErr := listErr

	var bcSource *SourceStatus
	var bcNear []Station
	if askBC {
		bcSource = &SourceStatus{Network: NetworkBC, Name: BCSourceName, URL: BCSourceURL, Attribution: BCAttribution}
		raw, err := s.bc.Stations()
		if err != nil {
			s.logger.Error("failed to get the British Columbia station list", "error", err)
			bcSource.Failed = true
			if firstErr == nil {
				firstErr = fmt.Errorf("failed to get the British Columbia station list: %w", err)
			}
		} else {
			bcNear = nearest(latitude, longitude, mapNetworkStations(raw), MapMaxDistanceMiles, math.MaxInt)
		}
	}

	// The two sources are asked at the same time.
	var snotelReadings map[string]StationReadings
	var bcReadings NetworkReadings
	var snotelErr, bcErr error
	var wg sync.WaitGroup
	if len(near) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snotelReadings, snotelErr = s.mapReadingsAt(near, now)
		}()
	}
	if len(bcNear) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bcReadings, bcErr = s.bc.Readings()
		}()
	}
	wg.Wait()

	var found []StationReadings
	if snotelErr != nil && firstErr == nil {
		firstErr = snotelErr
	}
	for _, st := range near {
		if r, ok := snotelReadings[st.Triplet]; ok {
			r.Station = st
			found = append(found, r)
		}
	}
	if bcErr != nil {
		s.logger.Error("failed to get British Columbia station readings", "error", bcErr)
		bcSource.Failed = true
		if firstErr == nil {
			firstErr = fmt.Errorf("failed to get British Columbia station readings: %w", bcErr)
		}
	} else {
		for _, st := range bcNear {
			if r, ok := mapHourly(bcReadings.Stations[st.ID], now); ok {
				r.Station = st
				r.FetchedAt = bcReadings.FetchedAt
				r.NewSnow3dIn, r.NewSnow7dIn, r.AirTempF = nil, nil, nil
				found = append(found, r)
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Station.DistanceMiles < found[j].Station.DistanceMiles })

	// As for the station table: with nothing to show, the answer is an error when SNOTEL's list failed, or
	// when the readings of every station in range failed.
	everyStationFailed := len(near)+len(bcNear) > 0 && (len(near) == 0 || snotelErr != nil) && (len(bcNear) == 0 || bcErr != nil)
	if len(found) == 0 && (listErr != nil || everyStationFailed) {
		return MapStations{}, firstErr
	}
	snotelSource.Failed = listErr != nil || snotelErr != nil
	out := MapStations{Stations: []StationReadings{}, Sources: []SourceStatus{snotelSource}}
	if bcSource != nil {
		out.Sources = append(out.Sources, *bcSource)
	}
	out.Stations = append(out.Stations, found[:min(len(found), MaxMapStations)]...)
	return out, nil
}

// mapReadingsAt returns the latest readings of the SNOTEL stations, keyed by triplet, from the cache or one
// call for all of them. A station with no value within MaxReadingAgeDays of its today has no entry. The
// answer is shared by every point with the same stations in range, and kept for ReadingsTTL.
func (s *service) mapReadingsAt(stations []Station, now time.Time) (map[string]StationReadings, error) {
	// Sorted, so the same stations seen from another point make the same key.
	sorted := slices.Clone(stations)
	slices.SortFunc(sorted, func(a, b Station) int { return strings.Compare(a.Triplet, b.Triplet) })
	triplets := make([]string, len(sorted))
	keys := make([]string, len(sorted))
	// Stations can be in different time zones, so one request spans from the earliest first day to the latest
	// today.
	begin, end := "", ""
	for i, st := range sorted {
		day := now.In(st.timeZone)
		today := day.Format(dateLayout)
		triplets[i], keys[i] = st.Triplet, st.Triplet+"|"+today
		if from := day.AddDate(0, 0, -(mapReadingDays - 1)).Format(dateLayout); begin == "" || from < begin {
			begin = from
		}
		end = max(end, today)
	}
	return s.mapAnswers.Load(strings.Join(keys, ","), now, func() (map[string]StationReadings, error) {
		if !s.mapCalls.spend(now) {
			s.logger.Warn("not asking SNOTEL for map readings", "error", errMapDailyCap)
			return nil, errMapDailyCap
		}
		data, err := s.provider.GetDailyDataForMap(triplets, mapElements, begin, end)
		if err != nil {
			s.logger.Error("failed to get SNOTEL readings for the map", "stations", len(triplets), "error", err)
			return nil, fmt.Errorf("failed to get readings for %d stations: %w", len(triplets), err)
		}
		out := map[string]StationReadings{}
		for _, st := range sorted {
			if r, found := mapReadings(st.Triplet, data, now.In(st.timeZone)); found {
				r.NewSnow3dIn, r.NewSnow7dIn = nil, nil
				r.FetchedAt = now
				out[st.Triplet] = r
			}
		}
		return out, nil
	}, func(_ map[string]StationReadings, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return ReadingsTTL
	})
}

// dayCount counts calls in a UTC day, up to limit.
type dayCount struct {
	mu    sync.Mutex
	limit int
	day   string
	used  int
}

// spend takes one call of now's UTC day, or reports false when the day's calls are used up.
func (d *dayCount) spend(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.UTC().Format(dateLayout); day != d.day {
		d.day, d.used = day, 0
	}
	if d.used >= d.limit {
		return false
	}
	d.used++
	return true
}
