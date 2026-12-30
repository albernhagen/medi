package snowpack

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"medi/internal/providers/snotel"
)

// Nearby stations: the station table's list of SNOTEL stations near a point, each with its latest
// readings (MEDI-285).
const (
	// NearbyMaxDistanceMiles is the furthest a nearby station may be from the point, in a straight line.
	NearbyMaxDistanceMiles = 15.0
	// MaxNearbyStations is how many stations, nearest first, are asked for readings.
	MaxNearbyStations = 3
	// MaxReadingAgeDays is how old, in days before the station's today, its latest reading may be.
	// An older station is left out.
	MaxReadingAgeDays = 3
	// readingDays is how many days of values are asked for, today included: enough for the 7-day rise from
	// a reading MaxReadingAgeDays old.
	readingDays = 7 + MaxReadingAgeDays + 1
	// ReadingsTTL is how long one station's readings are reused.
	ReadingsTTL = time.Hour
)

// readingElements are the elements asked for, in one call per station.
var readingElements = []string{snotel.SnowDepthElement, snotel.WaterEquivalentElement, snotel.AirTempObservedElement}

// StationReadings is one station's latest daily readings. Every value is nil when the station sent none for
// Date: never 0.
type StationReadings struct {
	Station Station
	// Date is the day, on the station's calendar, the values are from: the newest with a depth, or else the
	// newest with any value.
	Date string
	// DepthIn is the snow depth in inches (element SNWD).
	DepthIn *float64
	// NewSnow24hIn, NewSnow3dIn and NewSnow7dIn are the rise in depth from 1, 3 and 7 days before Date, in
	// inches, never below 0. Nil when either day has no depth.
	NewSnow24hIn *float64
	NewSnow3dIn  *float64
	NewSnow7dIn  *float64
	// WaterIn is the snow water equivalent in inches (element WTEQ).
	WaterIn *float64
	// AirTempF is the observed air temperature in degrees F (element TOBS).
	AirTempF *float64
	// FetchedAt is when the readings came from the provider.
	FetchedAt time.Time
}

// stationReadings is one cached station answer. found is false when no element had a value in the window.
type stationReadings struct {
	readings  StationReadings
	found     bool
	fetchedAt time.Time
}

// NearbyStations is the answer for one point: the stations that have readings, the ones in range whose
// readings could not be fetched this time, and the sources asked.
type NearbyStations struct {
	// Stations are the stations with a recent reading, nearest first.
	Stations []StationReadings
	// Unavailable are the stations in range whose source call failed, nearest first. They are named so a
	// caller can tell "the source failed for this station" from "this station has no recent reading".
	Unavailable []Station
	// Sources are the sources asked, SNOTEL first, each marked failed when its station list or readings
	// could not be fetched. British Columbia's is listed only for a point near the province.
	Sources []SourceStatus
}

func (s *service) GetNearbyStations(latitude, longitude float64) (NearbyStations, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return NearbyStations{}, err
	}
	now := s.now()
	snotelSource := SourceStatus{Network: NetworkSNOTEL, Name: SourceName, URL: SourceURL}
	stations, err := s.stationList(now)
	var firstErr error
	if err != nil {
		if s.bc == nil || !inBCArea(latitude, longitude) {
			return NearbyStations{}, err
		}
		// Near British Columbia the province's stations may still answer.
		snotelSource.Failed = true
		firstErr = err
	}
	near := nearest(latitude, longitude, stations, NearbyMaxDistanceMiles, MaxNearbyStations)
	sources := []SourceStatus{snotelSource}
	bcIndex := -1
	if s.bc != nil && inBCArea(latitude, longitude) {
		bcSource := SourceStatus{Network: NetworkBC, Name: BCSourceName, URL: BCSourceURL, Attribution: BCAttribution}
		raw, err := s.bc.Stations()
		if err != nil {
			s.logger.Error("failed to get the British Columbia station list", "error", err)
			bcSource.Failed = true
			if firstErr == nil {
				firstErr = fmt.Errorf("failed to get the British Columbia station list: %w", err)
			}
		} else {
			near = append(near, nearest(latitude, longitude, mapNetworkStations(raw), NearbyMaxDistanceMiles, MaxNearbyStations)...)
			sort.SliceStable(near, func(i, j int) bool { return near[i].DistanceMiles < near[j].DistanceMiles })
			if len(near) > MaxNearbyStations {
				near = near[:MaxNearbyStations]
			}
		}
		bcIndex = len(sources)
		sources = append(sources, bcSource)
	}

	// The stations are asked at the same time, so a slow source holds the request for one call's timeout,
	// not one per station. len(near) is at most MaxNearbyStations. British Columbia's stations share one
	// answer for the whole network, asked once.
	type answer struct {
		readings *StationReadings
		err      error
	}
	answers := make([]answer, len(near))
	var bcReadings NetworkReadings
	var bcErr error
	var wg sync.WaitGroup
	askBC := false
	for i, st := range near {
		if st.Network == NetworkBC {
			askBC = true
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			// readingsAt logs a failure itself.
			got, err := s.readingsAt(st, now)
			answers[i] = answer{readings: got, err: err}
		}()
	}
	if askBC {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bcReadings, bcErr = s.bc.Readings()
		}()
	}
	wg.Wait()
	if bcErr != nil {
		s.logger.Error("failed to get British Columbia station readings", "error", bcErr)
		sources[bcIndex].Failed = true
		bcErr = fmt.Errorf("failed to get British Columbia station readings: %w", bcErr)
	}
	for i, st := range near {
		if st.Network != NetworkBC {
			continue
		}
		if bcErr != nil {
			answers[i] = answer{err: bcErr}
			continue
		}
		if r, found := mapHourly(bcReadings.Stations[st.ID], now); found {
			r.Station = st
			r.FetchedAt = bcReadings.FetchedAt
			answers[i] = answer{readings: &r}
		}
	}

	out := NearbyStations{Stations: []StationReadings{}, Unavailable: []Station{}, Sources: sources}
	for i, a := range answers {
		switch {
		case a.err != nil:
			out.Unavailable = append(out.Unavailable, near[i])
			if firstErr == nil {
				firstErr = a.err
			}
		case a.readings != nil:
			out.Stations = append(out.Stations, *a.readings)
		}
	}
	sourceFailed := false
	for _, src := range sources {
		sourceFailed = sourceFailed || src.Failed
	}
	if len(out.Stations) == 0 && (sourceFailed || (len(near) > 0 && len(out.Unavailable) == len(near))) {
		return NearbyStations{}, firstErr
	}
	return out, nil
}

// readingsAt returns the station's latest readings, from the cache or the provider. It returns nil, with no
// error, when the station has no value within MaxReadingAgeDays of its today.
func (s *service) readingsAt(st Station, now time.Time) (*StationReadings, error) {
	end := now.In(st.timeZone)
	endDate := end.Format(dateLayout)
	beginDate := end.AddDate(0, 0, -(readingDays - 1)).Format(dateLayout)
	key := st.Triplet + "|" + endDate
	got, err := s.readings.Load(key, now, func() (stationReadings, error) {
		data, err := s.provider.GetDailyData(st.Triplet, readingElements, beginDate, endDate)
		if err != nil {
			s.logger.Error("failed to get SNOTEL readings", "station", st.Triplet, "error", err)
			return stationReadings{}, fmt.Errorf("failed to get readings for station %s: %w", st.Triplet, err)
		}
		r, found := mapReadings(st.Triplet, data, end)
		return stationReadings{readings: r, found: found, fetchedAt: now}, nil
	}, func(_ stationReadings, err error) time.Duration {
		if err != nil {
			return retryTTL
		}
		return ReadingsTTL
	})
	if err != nil {
		return nil, err
	}
	if !got.found {
		return nil, nil
	}
	r := got.readings
	r.Station = st
	r.FetchedAt = got.fetchedAt
	return &r, nil
}

// mapReadings picks the newest day with a depth, or else the newest day with any value, at most
// MaxReadingAgeDays before end's date, and reads every element on that day. found is false when there is no such day. Depth and water below 0 are dropped
// as missing, like a value that is not a finite number.
func mapReadings(triplet string, data []snotel.StationData, end time.Time) (StationReadings, bool) {
	byElement := map[string]map[string]float64{}
	latest, latestDepth := "", ""
	endDate := end.Format(dateLayout)
	for _, sd := range data {
		if sd.StationTriplet != triplet {
			continue
		}
		for _, el := range sd.Data {
			code := el.StationElement.ElementCode
			if code != snotel.SnowDepthElement && code != snotel.WaterEquivalentElement && code != snotel.AirTempObservedElement {
				continue
			}
			for _, v := range el.Values {
				if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) {
					continue
				}
				if *v.Value < 0 && code != snotel.AirTempObservedElement {
					continue
				}
				day, err := time.Parse(dateLayout, v.Date)
				if err != nil || v.Date > endDate {
					continue
				}
				date := day.Format(dateLayout)
				if byElement[code] == nil {
					byElement[code] = map[string]float64{}
				}
				byElement[code][date] = *v.Value
				if date > latest {
					latest = date
				}
				if code == snotel.SnowDepthElement && date > latestDepth {
					latestDepth = date
				}
			}
		}
	}
	oldest := end.AddDate(0, 0, -MaxReadingAgeDays).Format(dateLayout)
	if latestDepth >= oldest {
		latest = latestDepth
	}
	if latest == "" || latest < oldest {
		return StationReadings{}, false
	}
	value := func(code, date string) *float64 {
		if v, ok := byElement[code][date]; ok {
			return &v
		}
		return nil
	}
	day, _ := time.Parse(dateLayout, latest)
	depth := value(snotel.SnowDepthElement, latest)
	rise := func(days int) *float64 {
		before := value(snotel.SnowDepthElement, day.AddDate(0, 0, -days).Format(dateLayout))
		if depth == nil || before == nil {
			return nil
		}
		r := math.Round(math.Max(0, *depth-*before)*10) / 10
		return &r
	}
	return StationReadings{
		Date:         latest,
		DepthIn:      depth,
		NewSnow24hIn: rise(1),
		NewSnow3dIn:  rise(3),
		NewSnow7dIn:  rise(7),
		WaterIn:      value(snotel.WaterEquivalentElement, latest),
		AirTempF:     value(snotel.AirTempObservedElement, latest),
	}, true
}
