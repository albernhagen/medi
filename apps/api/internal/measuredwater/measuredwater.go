// Package measuredwater records the water measured each day at the SNOTEL station near each saved area
// (MEDI-344, ADR-0148), so forecasts can later be scored against it. SNOTEL stations are the USDA's
// automatic snow stations in the western US and Alaska. Each station has a gauge (PREC, the season's
// precipitation so far) and a snow pillow (WTEQ, the water held in the snowpack). A date's value is its
// end-of-day reading, so a day's gain is that date's value minus the previous date's. The water measured for
// a day is the larger of the two gains, floored at 0; a day with neither gain is missing, never 0.
//
// British Columbia's Automated Snow Weather Stations are a second network (MEDI-373, ADR-0178): an area near
// the province also gets its nearest British Columbia station, under the same distance and elevation rule,
// with its days dated in UTC as the province's daily water is.
//
// The package owns its ports: Provider (the AWDB REST API, snotel.Client), BCProvider (British Columbia's
// files, bcsnow.Client), Elevations (the ADR-0061 elevation lookup) and Store (Firestore, firestorewater). It
// imports no network or database code.
package measuredwater

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"time"

	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

const (
	// MaxDistanceMiles is the furthest a station may be from an area, in a straight line.
	MaxDistanceMiles = 15.0
	// MaxElevationDiffFeet is the most a station's elevation may differ from the area's.
	MaxElevationDiffFeet = 1500.0
	// DefaultMaxCalls is the most AWDB calls one run makes, the station list included.
	DefaultMaxCalls = 10
	// Days is how many dates, ending yesterday on the station's calendar, one run writes. Reruns rewrite
	// them, so a reading AWDB fills in late is picked up.
	Days = 7
	// DefaultLookupBudget is how long one run may spend finding the areas' elevations before it goes on
	// with the stations matched so far.
	DefaultLookupBudget = 20 * time.Second
	// MaxAreas bounds the areas one run looks at: 25 areas for each of 10 people.
	MaxAreas = 250

	// BCPrefix starts a British Columbia station's Triplet, such as BC:2A06P, so its documents can't share a
	// name with a SNOTEL station's.
	BCPrefix = "BC:"

	dateLayout    = "2006-01-02"
	earthRadiusMi = 3958.7613
)

// elements are the daily elements asked for, in every batched call.
var elements = []string{snotel.WaterEquivalentElement, snotel.PrecipitationElement}

// Provider is the AWDB REST API. snotel.Client implements it.
type Provider interface {
	// GetWaterStations returns every active SNOTEL station that reports water or precipitation.
	GetWaterStations() ([]snotel.Station, error)
	// GetDailyDataBatch returns up to snotel.MaxBatchTriplets stations' daily values in one call.
	GetDailyDataBatch(triplets []string, elements []string, begin, end string) ([]snotel.StationData, error)
}

// BCProvider is British Columbia's snow station files. bcsnow.Client implements it; it caches the files and
// caps its own calls a day, so asking for many stations downloads each file once.
type BCProvider interface {
	Stations() ([]snowpack.NetworkStation, error)
	DailyWater(stationID string) ([]snowpack.DailyWater, error)
}

// Elevations gives a point's elevation in feet: USGS, then Open-Meteo's model within the shared daily
// budget (ADR-0061).
type Elevations interface {
	ElevationFeet(ctx context.Context, latitude, longitude float64) (float64, error)
}

// Store keeps the measured days. Put overwrites a day that is already stored for the same station and date.
// A run never hands Put a day with no reading, so a stored reading is never replaced by a missing one.
type Store interface {
	Put(ctx context.Context, days []Day) error
}

// Area is a saved area's point. ElevationFt, when above 0, is the point's known elevation, so it needs no
// lookup; a saved area has 0.
type Area struct {
	Latitude    float64
	Longitude   float64
	ElevationFt float64
}

// BenchmarkSites are fixed points recorded every night whether or not anyone saved an area there, so scores
// can be checked at known places (MEDI-351, MEDI-373). Their elevations are known, so they cost no lookup.
var BenchmarkSites = []Area{
	// Rogers Pass, British Columbia: the highway summit, 1,330 m.
	{Latitude: 51.3009, Longitude: -117.5195, ElevationFt: 4364},
}

// Day is one station's measured water for one date, in inches. A nil gain had no reading on the date or the
// previous date. WaterIn is nil when both gains are nil: missing, never 0.
type Day struct {
	Triplet string
	// Network is snowpack.NetworkSNOTEL or snowpack.NetworkBC.
	Network string
	Date    string
	// WTEQGainIn is the pillow gain: WTEQ(date) minus WTEQ(previous date). It can be below 0 (melt).
	WTEQGainIn *float64
	// PRECGainIn is the gauge gain: PREC(date) minus PREC(previous date). It can be below 0 (a reset).
	PRECGainIn *float64
	// WaterIn is the larger known gain, floored at 0.
	WaterIn *float64
}

// Options tunes a Service. The zero value is valid.
type Options struct {
	// MaxCalls is the most AWDB calls one run makes; 0 means DefaultMaxCalls.
	MaxCalls int
	// BatchSize is how many stations one data call asks for; 0 or more than snotel.MaxBatchTriplets means
	// snotel.MaxBatchTriplets.
	BatchSize int
	// LookupBudget is how long one run may spend finding elevations; 0 means DefaultLookupBudget.
	LookupBudget time.Duration
	// BC is British Columbia's source; nil leaves British Columbia's stations out.
	BC BCProvider
	// Now gives the run's time; nil means time.Now.
	Now func() time.Time
}

// Report says what one run did.
type Report struct {
	// Areas is how many distinct points were looked at.
	Areas int
	// Unmatched is how many had no station in range.
	Unmatched int
	// NoElevation is how many got no station because their elevation could not be found.
	NoElevation int
	// NotLookedUp is how many were left for the next run because the elevation lookups used up their time.
	NotLookedUp int
	// PeopleLeftOut is how many people's saved areas could not be read, so their areas are not in Areas.
	PeopleLeftOut int
	// Stations is how many distinct stations the areas matched.
	Stations int
	// Calls is how many AWDB calls the run made.
	Calls int
	// Written is how many station days were stored. A date with no reading is not stored, so an outage
	// at the station never replaces an earlier reading with a missing one.
	Written int
	// Skipped is how many stations got nothing stored: their call failed, was over the cap, or the store
	// failed.
	Skipped int
	// CapReached is true when the run stopped calling AWDB at MaxCalls with stations left.
	CapReached bool
	// BCStations is how many of Stations are British Columbia's.
	BCStations int
	// BCListFailed is true when British Columbia's station list was needed and could not be read, so areas
	// near the province got no British Columbia station.
	BCListFailed bool
}

// Complete is true when every person's areas were read, every area was looked up and every matched station
// was stored. An area with no station in range still counts as complete: asking again won't find one.
func (r Report) Complete() bool {
	return r.Skipped == 0 && r.NoElevation == 0 && r.NotLookedUp == 0 && r.PeopleLeftOut == 0 && !r.CapReached && !r.BCListFailed
}

// Service runs one night's recording.
type Service struct {
	provider   Provider
	bc         BCProvider
	elevations Elevations
	store      Store
	logger     *slog.Logger
	maxCalls   int
	batchSize  int
	lookup     time.Duration
	now        func() time.Time
}

// NewService returns a Service over its ports.
func NewService(provider Provider, elevations Elevations, store Store, logger *slog.Logger, opts Options) *Service {
	if opts.MaxCalls <= 0 {
		opts.MaxCalls = DefaultMaxCalls
	}
	if opts.BatchSize <= 0 || opts.BatchSize > snotel.MaxBatchTriplets {
		opts.BatchSize = snotel.MaxBatchTriplets
	}
	if opts.LookupBudget <= 0 {
		opts.LookupBudget = DefaultLookupBudget
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{provider: provider, bc: opts.BC, elevations: elevations, store: store, logger: logger.With("component", "measured-water"),
		maxCalls: opts.MaxCalls, batchSize: opts.BatchSize, lookup: opts.LookupBudget, now: opts.Now}
}

// station is a SNOTEL or British Columbia station a run can match. bcID is a British Columbia station's own
// id, empty for SNOTEL.
type station struct {
	triplet     string
	bcID        string
	elevationFt float64
	latitude    float64
	longitude   float64
	zone        *time.Location
}

// ErrNoStations means the station list could not be read, so nothing was recorded.
var ErrNoStations = errors.New("the SNOTEL station list could not be read")

// Run matches each area to its station, fetches the stations' days in batched calls, and stores them. It
// returns an error only when nothing could be done: the station list failed, or ctx ended. A failed call or
// store is logged, its stations are skipped, and the run goes on. At MaxCalls it logs the stations left and
// stops calling AWDB, with no error. The elevation lookups have their own time budget: when it is used up,
// the areas left wait for the next run and the stations matched so far are still fetched and stored, so slow
// lookups can't keep a run from recording anything.
func (s *Service) Run(ctx context.Context, areas []Area) (report Report, err error) {
	areas = uniqueAreas(areas)
	if len(areas) > MaxAreas {
		s.logger.Warn("measured water: more areas than one run looks at; the rest are left out", "areas", len(areas), "max", MaxAreas)
		areas = areas[:MaxAreas]
	}
	report = Report{Areas: len(areas)}
	if len(areas) == 0 {
		return report, nil
	}
	report.Calls++
	raw, err := s.provider.GetWaterStations()
	if err != nil {
		s.logger.Error("measured water: failed to get the SNOTEL station list", "error", err)
		return report, fmt.Errorf("%w: %w", ErrNoStations, err)
	}
	stations := mapStations(raw)
	if len(stations) == 0 {
		s.logger.Error("measured water: the SNOTEL station list was empty")
		return report, ErrNoStations
	}

	matched := map[string]station{}
	bcMatched := map[string]station{}
	bc := bcList{provider: s.bc}
	lookups, stopLookups := context.WithTimeout(ctx, s.lookup)
	defer stopLookups()
	outOfTime := func(left int) {
		report.NotLookedUp = left
		s.logger.Warn("measured water: the elevation lookups used up their time; the areas left wait for the next run",
			"left", left, "budget", s.lookup.String())
	}
	for i, a := range areas {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if lookups.Err() != nil {
			outOfTime(len(areas) - i)
			break
		}
		elev, err := a.ElevationFt, error(nil)
		if elev <= 0 {
			elev, err = s.elevations.ElevationFeet(lookups, a.Latitude, a.Longitude)
		}
		if err != nil {
			if ctx.Err() == nil && lookups.Err() != nil {
				// The budget ended during this lookup: it waits for the next run with the rest.
				outOfTime(len(areas) - i)
				break
			}
			report.NoElevation++
			s.logger.Warn("measured water: no elevation for an area; it gets no station this run", "error", err)
			continue
		}
		st, ok := nearest(a.Latitude, a.Longitude, elev, stations)
		bcSt, bcOK := s.nearestBC(&bc, a, elev, &report)
		if !ok && !bcOK {
			report.Unmatched++
			s.logger.Info("measured water: no station within 15 miles and 1,500 ft of an area",
				"latitude", round(a.Latitude, 2), "longitude", round(a.Longitude, 2), "elevation_ft", math.Round(elev))
			continue
		}
		if ok {
			matched[st.triplet] = st
		}
		if bcOK {
			bcMatched[bcSt.triplet] = bcSt
		}
	}
	// British Columbia's stations are recorded after SNOTEL's on every path that ends without an error, AWDB's
	// call cap included: they spend none of AWDB's calls.
	defer func() {
		if err == nil {
			s.recordBC(ctx, bcMatched, &report)
		}
	}()
	triplets := make([]string, 0, len(matched))
	for t := range matched {
		triplets = append(triplets, t)
	}
	sort.Strings(triplets)
	report.Stations = len(triplets) + len(bcMatched)
	report.BCStations = len(bcMatched)

	now := s.now()
	for i := 0; i < len(triplets); i += s.batchSize {
		batch := triplets[i:min(i+s.batchSize, len(triplets))]
		if err := ctx.Err(); err != nil {
			report.Skipped += len(triplets) - i
			return report, err
		}
		if report.Calls >= s.maxCalls {
			report.CapReached = true
			report.Skipped += len(triplets) - i
			s.logger.Warn("measured water: reached the AWDB call cap; skipping the stations left",
				"max_calls", s.maxCalls, "skipped", triplets[i:])
			break
		}
		begin, end := window(batch, matched, now)
		report.Calls++
		data, err := s.provider.GetDailyDataBatch(batch, elements, begin, end)
		if err != nil {
			report.Skipped += len(batch)
			s.logger.Error("measured water: an AWDB call failed; skipping its stations", "stations", batch, "error", err)
			continue
		}
		var days []Day
		stored := 0
		for _, t := range batch {
			got, ok := mapDays(t, data, stationEnd(matched[t], now))
			if !ok {
				report.Skipped++
				s.logger.Warn("measured water: AWDB sent nothing for a station; skipping it", "station", t)
				continue
			}
			// A date with no reading is not written: it would replace a reading stored on an earlier run
			// with a missing one when the station has an outage or fills its data in late.
			known := withReadings(got)
			if len(known) == 0 {
				s.logger.Warn("measured water: a station had no readings for the last days; nothing is stored for it", "station", t)
				continue
			}
			stored++
			for i := range known {
				known[i].Network = snowpack.NetworkSNOTEL
			}
			days = append(days, known...)
		}
		if len(days) == 0 {
			continue
		}
		if err := s.store.Put(ctx, days); err != nil {
			report.Skipped += stored
			s.logger.Error("measured water: failed to store the stations' days", "stations", batch, "error", err)
			continue
		}
		report.Written += len(days)
	}
	return report, nil
}

// bcList is British Columbia's station list, read at most once a run and only for an area near the province.
type bcList struct {
	provider BCProvider
	read     bool
	stations []station
}

// nearestBC returns the nearest British Columbia station within MaxDistanceMiles and MaxElevationDiffFeet of
// an area near the province. A failed list is logged once and marks the run incomplete.
func (s *Service) nearestBC(list *bcList, a Area, elevationFt float64, report *Report) (station, bool) {
	if list.provider == nil || !snowpack.InBCArea(a.Latitude, a.Longitude) {
		return station{}, false
	}
	if !list.read {
		list.read = true
		raw, err := list.provider.Stations()
		if err != nil {
			report.BCListFailed = true
			s.logger.Error("measured water: failed to get the British Columbia station list", "error", err)
		}
		list.stations = mapBCStations(raw)
	}
	return nearest(a.Latitude, a.Longitude, elevationFt, list.stations)
}

// mapBCStations keeps British Columbia stations with a valid id, elevation and position. Their days are UTC
// days, the days the province's daily water is dated in.
func mapBCStations(raw []snowpack.NetworkStation) []station {
	out := make([]station, 0, len(raw))
	for _, r := range raw {
		if r.ID == "" || math.IsNaN(r.ElevationFt) || math.IsInf(r.ElevationFt, 0) || r.ElevationFt <= 0 ||
			math.IsNaN(r.Latitude) || r.Latitude < -90 || r.Latitude > 90 ||
			math.IsNaN(r.Longitude) || r.Longitude < -180 || r.Longitude > 180 ||
			(r.Latitude == 0 && r.Longitude == 0) {
			continue
		}
		out = append(out, station{triplet: BCPrefix + r.ID, bcID: r.ID, elevationFt: r.ElevationFt,
			latitude: r.Latitude, longitude: r.Longitude, zone: time.UTC})
	}
	return out
}

// recordBC stores the matched British Columbia stations' days, in one write. A station whose read failed is
// skipped and the run goes on.
func (s *Service) recordBC(ctx context.Context, matched map[string]station, report *Report) {
	if len(matched) == 0 {
		return
	}
	triplets := make([]string, 0, len(matched))
	for t := range matched {
		triplets = append(triplets, t)
	}
	sort.Strings(triplets)
	end := stationEnd(station{zone: time.UTC}, s.now())
	var days []Day
	stored := 0
	for i, t := range triplets {
		if ctx.Err() != nil {
			report.Skipped += len(triplets) - i
			return
		}
		st := matched[t]
		raw, err := s.bc.DailyWater(st.bcID)
		if err != nil {
			report.Skipped++
			s.logger.Error("measured water: failed to read a British Columbia station; skipping it", "station", t, "error", err)
			continue
		}
		known := withReadings(bcDays(t, raw, end))
		if len(known) == 0 {
			s.logger.Warn("measured water: a station had no readings for the last days; nothing is stored for it", "station", t)
			continue
		}
		stored++
		days = append(days, known...)
	}
	if len(days) == 0 {
		return
	}
	if err := s.store.Put(ctx, days); err != nil {
		report.Skipped += stored
		s.logger.Error("measured water: failed to store the British Columbia stations' days", "error", err)
		return
	}
	report.Written += len(days)
}

// bcDays returns the station's Days dates ending on end's date, oldest first, from British Columbia's daily
// readings, with the same rule as SNOTEL's: PrecipIn is the gauge, WaterIn the pillow. A value that is
// missing, not a finite number or below 0 is a missing reading.
func bcDays(triplet string, raw []snowpack.DailyWater, end time.Time) []Day {
	type reading struct{ prec, wteq *float64 }
	byDate := map[string]reading{}
	clean := func(v *float64) *float64 {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
			return nil
		}
		c := *v
		return &c
	}
	for _, d := range raw {
		byDate[d.Date] = reading{prec: clean(d.PrecipIn), wteq: clean(d.WaterIn)}
	}
	days := make([]Day, Days)
	for i := range days {
		d := end.AddDate(0, 0, i-(Days-1))
		date, before := d.Format(dateLayout), d.AddDate(0, 0, -1).Format(dateLayout)
		prec, wteq, water := Gains(byDate[before].prec, byDate[date].prec, byDate[before].wteq, byDate[date].wteq)
		days[i] = Day{Triplet: triplet, Network: snowpack.NetworkBC, Date: date, PRECGainIn: prec, WTEQGainIn: wteq, WaterIn: water}
	}
	return days
}

// Gains is the rule for one date: the gauge and pillow gains from the date's and the previous date's
// readings, and the measured water. A nil reading is missing.
func Gains(precBefore, prec, wteqBefore, wteq *float64) (precGain, wteqGain, water *float64) {
	diff := func(before, after *float64) *float64 {
		if before == nil || after == nil {
			return nil
		}
		d := round(*after-*before, 2)
		return &d
	}
	precGain, wteqGain = diff(precBefore, prec), diff(wteqBefore, wteq)
	switch {
	case precGain != nil && wteqGain != nil:
		w := math.Max(0, math.Max(*precGain, *wteqGain))
		water = &w
	case precGain != nil:
		w := math.Max(0, *precGain)
		water = &w
	case wteqGain != nil:
		w := math.Max(0, *wteqGain)
		water = &w
	}
	return precGain, wteqGain, water
}

// stationEnd is the newest date a run writes for a station: yesterday on its calendar, the last whole day.
func stationEnd(st station, now time.Time) time.Time {
	return now.In(st.zone).AddDate(0, 0, -1)
}

// window is the dates one batched call asks for: from the day before the oldest date any station writes, to
// the newest. Stations can be in different time zones.
func window(batch []string, stations map[string]station, now time.Time) (begin, end string) {
	for _, t := range batch {
		e := stationEnd(stations[t], now)
		b := e.AddDate(0, 0, -Days).Format(dateLayout)
		if begin == "" || b < begin {
			begin = b
		}
		if es := e.Format(dateLayout); es > end {
			end = es
		}
	}
	return begin, end
}

// mapDays returns the station's Days dates ending on end's date, oldest first. ok is false when the answer
// has no entry for the station. A value that is missing, not a finite number or below 0 is a missing reading.
func mapDays(triplet string, data []snotel.StationData, end time.Time) ([]Day, bool) {
	readings := map[string]map[string]float64{}
	found := false
	for _, sd := range data {
		if sd.StationTriplet != triplet {
			continue
		}
		found = true
		for _, el := range sd.Data {
			code := el.StationElement.ElementCode
			if code != snotel.WaterEquivalentElement && code != snotel.PrecipitationElement {
				continue
			}
			for _, v := range el.Values {
				if v.Value == nil || math.IsNaN(*v.Value) || math.IsInf(*v.Value, 0) || *v.Value < 0 {
					continue
				}
				day, err := time.Parse(dateLayout, v.Date)
				if err != nil {
					continue
				}
				if readings[code] == nil {
					readings[code] = map[string]float64{}
				}
				readings[code][day.Format(dateLayout)] = *v.Value
			}
		}
	}
	if !found {
		return nil, false
	}
	value := func(code, date string) *float64 {
		if v, ok := readings[code][date]; ok {
			return &v
		}
		return nil
	}
	days := make([]Day, Days)
	for i := range days {
		d := end.AddDate(0, 0, i-(Days-1))
		date, before := d.Format(dateLayout), d.AddDate(0, 0, -1).Format(dateLayout)
		prec, wteq, water := Gains(value(snotel.PrecipitationElement, before), value(snotel.PrecipitationElement, date),
			value(snotel.WaterEquivalentElement, before), value(snotel.WaterEquivalentElement, date))
		days[i] = Day{Triplet: triplet, Date: date, PRECGainIn: prec, WTEQGainIn: wteq, WaterIn: water}
	}
	return days, true
}

// withReadings keeps the days that have at least one gain.
func withReadings(days []Day) []Day {
	out := make([]Day, 0, len(days))
	for _, d := range days {
		if d.PRECGainIn != nil || d.WTEQGainIn != nil {
			out = append(out, d)
		}
	}
	return out
}

// mapStations keeps SNOTEL stations with a valid id, elevation and position. A triplet the client would refuse
// is dropped here, so it can't fail a whole batch.
func mapStations(raw []snotel.Station) []station {
	out := make([]station, 0, len(raw))
	for _, r := range raw {
		if !snotel.ValidTriplet(r.StationTriplet) || r.NetworkCode != "SNTL" ||
			math.IsNaN(r.Elevation) || math.IsInf(r.Elevation, 0) ||
			math.IsNaN(r.Latitude) || r.Latitude < -90 || r.Latitude > 90 ||
			math.IsNaN(r.Longitude) || r.Longitude < -180 || r.Longitude > 180 ||
			(r.Latitude == 0 && r.Longitude == 0) {
			continue
		}
		offset := r.DataTimeZone
		if math.IsNaN(offset) || offset < -14 || offset > 14 {
			offset = 0
		}
		out = append(out, station{
			triplet: r.StationTriplet, elevationFt: r.Elevation, latitude: r.Latitude, longitude: r.Longitude,
			zone: time.FixedZone(fmt.Sprintf("UTC%+.1f", offset), int(offset*3600)),
		})
	}
	return out
}

// nearest returns the nearest station within MaxDistanceMiles and MaxElevationDiffFeet of the point.
func nearest(latitude, longitude, elevationFt float64, stations []station) (station, bool) {
	best, bestMiles := station{}, math.Inf(1)
	for _, st := range stations {
		if math.Abs(st.elevationFt-elevationFt) > MaxElevationDiffFeet {
			continue
		}
		d := distanceMiles(latitude, longitude, st.latitude, st.longitude)
		if d <= MaxDistanceMiles && d < bestMiles {
			best, bestMiles = st, d
		}
	}
	return best, !math.IsInf(bestMiles, 1)
}

func uniqueAreas(areas []Area) []Area {
	seen := map[Area]bool{}
	out := make([]Area, 0, len(areas))
	for _, a := range areas {
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

func distanceMiles(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusMi * math.Asin(math.Min(1, math.Sqrt(a)))
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}
