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
	// ReadingAt is when the values on Date were read: for SNOTEL the midnight that ends Date at the station,
	// because the client asks AWDB for each day's closing value (periodRef=END); for a British
	// Columbia station the hour of the reading Date comes from. Zero when that is not known.
	ReadingAt time.Time
	// DepthIn is the snow depth in inches (element SNWD).
	DepthIn *float64
	// DepthLeftOut is true when DepthIn is nil because the station's newest depth can't be right. Only British
	// Columbia's stations set it (MEDI-934).
	DepthLeftOut bool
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
	return s.nearbyStations(latitude, longitude, true)
}

func (s *service) GetNearbySNOTELStations(latitude, longitude float64) (NearbyStations, error) {
	return s.nearbyStations(latitude, longitude, false)
}

// nearbyStations answers GetNearbyStations; withBC false leaves British Columbia's stations out, so they never
// take a SNOTEL station's place in the nearest MaxNearbyStations.
func (s *service) nearbyStations(latitude, longitude float64, withBC bool) (NearbyStations, error) {
	if err := checkPoint(latitude, longitude); err != nil {
		return NearbyStations{}, err
	}
	now := s.now()
	snotelSource := SourceStatus{Network: NetworkSNOTEL, Name: SourceName, URL: SourceURL}
	askBC := withBC && s.bc != nil && inBCArea(latitude, longitude)
	stations, err := s.stationList(now)
	var firstErr error
	if err != nil {
		if !askBC {
			return NearbyStations{}, err
		}
		// Near British Columbia the province's stations may still answer.
		snotelSource.Failed = true
		firstErr = err
	}
	near := nearest(latitude, longitude, stations, NearbyMaxDistanceMiles, MaxNearbyStations)
	sources := []SourceStatus{snotelSource}

	// British Columbia's stations in range, all of them: the nearest MaxNearbyStations are picked after the
	// ones with no recent reading are left out. Their readings are one cached answer for the whole network.
	var bcNear []Station
	if askBC {
		bcSource := SourceStatus{Network: NetworkBC, Name: BCSourceName, URL: BCSourceURL, Attribution: BCAttribution}
		raw, err := s.bc.Stations()
		if err != nil {
			s.logger.Error("failed to get the British Columbia station list", "error", err)
			bcSource.Failed = true
			if firstErr == nil {
				firstErr = fmt.Errorf("failed to get the British Columbia station list: %w", err)
			}
		} else {
			bcNear = nearest(latitude, longitude, mapNetworkStations(raw), NearbyMaxDistanceMiles, math.MaxInt)
		}
		sources = append(sources, bcSource)
	}

	// The stations are asked at the same time, so a slow source holds the request for one call's timeout,
	// not one per station. len(near) is at most MaxNearbyStations.
	type answer struct {
		readings *StationReadings
		err      error
	}
	answers := make([]answer, len(near))
	var bcReadings NetworkReadings
	var bcErr error
	var wg sync.WaitGroup
	for i, st := range near {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// readingsAt logs a failure itself.
			got, err := s.readingsAt(st, now)
			answers[i] = answer{readings: got, err: err}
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
	var unavailable []Station
	snotelErrs := 0
	for i, a := range answers {
		switch {
		case a.err != nil:
			snotelErrs++
			unavailable = append(unavailable, near[i])
			if firstErr == nil {
				firstErr = a.err
			}
		case a.readings != nil:
			found = append(found, *a.readings)
		}
	}
	if bcErr != nil {
		s.logger.Error("failed to get British Columbia station readings", "error", bcErr)
		sources[len(sources)-1].Failed = true
		if firstErr == nil {
			firstErr = fmt.Errorf("failed to get British Columbia station readings: %w", bcErr)
		}
		unavailable = append(unavailable, bcNear[:min(len(bcNear), MaxNearbyStations)]...)
	} else {
		for _, st := range bcNear {
			if r, ok := mapHourly(bcReadings.Stations[st.ID], now); ok {
				r.Station = st
				r.FetchedAt = bcReadings.FetchedAt
				found = append(found, r)
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Station.DistanceMiles < found[j].Station.DistanceMiles })
	sort.SliceStable(unavailable, func(i, j int) bool { return unavailable[i].DistanceMiles < unavailable[j].DistanceMiles })

	out := NearbyStations{Stations: []StationReadings{}, Unavailable: []Station{}, Sources: sources}
	out.Stations = append(out.Stations, found[:min(len(found), MaxNearbyStations)]...)
	out.Unavailable = append(out.Unavailable, unavailable[:min(len(unavailable), MaxNearbyStations)]...)
	// With nothing to show, the answer is an error when SNOTEL's list failed, or when every station in range
	// failed. British Columbia's list failing alone is not: SNOTEL answered, and a US point inside bcArea
	// often has no British Columbia station in range. The source is still marked failed.
	everyStationFailed := len(near)+len(bcNear) > 0 && snotelErrs == len(near) && (len(bcNear) == 0 || bcErr != nil)
	if len(out.Stations) == 0 && (snotelSource.Failed || everyStationFailed) {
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
		ReadingAt:    snotelReadingAt(day, end),
		DepthIn:      depth,
		NewSnow24hIn: rise(1),
		NewSnow3dIn:  rise(3),
		NewSnow7dIn:  rise(7),
		WaterIn:      value(snotel.WaterEquivalentElement, latest),
		AirTempF:     value(snotel.AirTempObservedElement, latest),
	}, true
}

// snotelReadingAt is when a SNOTEL value dated day was read: the midnight that ends the day at the station, in
// whose time zone readAt, the time of the answer, is given. A value dated today can't be the day's closing one
// yet, so its time is not known: zero.
func snotelReadingAt(day, readAt time.Time) time.Time {
	at := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, readAt.Location())
	if at.After(readAt) {
		return time.Time{}
	}
	return at
}
