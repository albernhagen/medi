package snowpack

import (
	"errors"
	"fmt"
	"sort"
)

// GetStationReadings: see Service.
func (s *service) GetStationReadings(st Station) (*StationReadings, error) {
	now := s.now()
	switch {
	case st.Network == NetworkSNOTEL:
		st.timeZone = st.TimeZone()
		return s.readingsAt(st, now)
	case st.Network == NetworkBC && s.bc != nil:
		all, err := s.bc.Readings()
		if err != nil {
			s.logger.Error("failed to get British Columbia station readings", "error", err)
			return nil, fmt.Errorf("failed to get British Columbia station readings: %w", err)
		}
		r, ok := mapHourly(all.Stations[st.ID], now)
		if !ok {
			return nil, nil
		}
		r.Station, r.FetchedAt = st, all.FetchedAt
		return &r, nil
	}
	return nil, nil
}

// StationsAround returns every station within miles of the point, nearest first, at most MapMaxDistanceMiles:
// the stations of GetNearbyStations, which come with more readings, and the rest from GetMapStations
// (MEDI-833). When only one of the two fails, the other's stations come back with every source marked failed,
// because some of its readings are missing. When both fail it returns the error.
func StationsAround(s Service, latitude, longitude, miles float64) (NearbyStations, error) {
	near, nearErr := s.GetNearbyStations(latitude, longitude)
	if errors.Is(nearErr, ErrInvalidLatitude) || errors.Is(nearErr, ErrInvalidLongitude) {
		return NearbyStations{}, nearErr
	}
	around, aroundErr := s.GetMapStations(latitude, longitude)
	if nearErr != nil && aroundErr != nil {
		return NearbyStations{}, aroundErr
	}

	out := NearbyStations{Stations: []StationReadings{}, Unavailable: []Station{}}
	seen := map[string]bool{}
	for _, r := range append(append([]StationReadings{}, near.Stations...), around.Stations...) {
		if key := stationKey(r.Station); !seen[key] && r.Station.DistanceMiles <= miles {
			seen[key] = true
			out.Stations = append(out.Stations, r)
		}
	}
	sort.SliceStable(out.Stations, func(i, j int) bool {
		return out.Stations[i].Station.DistanceMiles < out.Stations[j].Station.DistanceMiles
	})
	for _, st := range near.Unavailable {
		if !seen[stationKey(st)] && st.DistanceMiles <= miles {
			out.Unavailable = append(out.Unavailable, st)
		}
	}
	at := map[string]int{}
	for _, src := range append(append([]SourceStatus{}, around.Sources...), near.Sources...) {
		src.Failed = src.Failed || nearErr != nil || aroundErr != nil
		if i, ok := at[src.Network]; ok {
			out.Sources[i].Failed = out.Sources[i].Failed || src.Failed
			continue
		}
		at[src.Network] = len(out.Sources)
		out.Sources = append(out.Sources, src)
	}
	return out, nil
}
