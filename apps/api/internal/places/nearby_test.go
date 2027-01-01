package places

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// heights stands in for the elevation source: the heights by latitude, or its error.
type heights struct {
	feet map[float64]float64
	err  error
}

func (h heights) ElevationFeet(latitude, _ float64) (float64, error) {
	feet, ok := h.feet[latitude]
	if h.err != nil || !ok {
		return 0, errors.New("no height")
	}
	return feet, nil
}

const pointLat, pointLon = 37.8986, -107.7123

// north is a candidate this many miles north of the asked point.
func north(name, key, value string, miles float64) Candidate {
	return Candidate{Name: name, OSMKey: key, OSMValue: value, CountryCode: "US", Latitude: pointLat + miles/69.09, Longitude: pointLon}
}

func nearbyOf(t *testing.T, candidates ...Candidate) []NearbyPlace {
	t.Helper()
	got, err := NewService(&fakeProvider{candidates: candidates}, nil, nil, func() time.Time { return fixedNow }).Nearby(pointLat, pointLon)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func nearbyNames(found []NearbyPlace) []string {
	names := []string{}
	for _, p := range found {
		names = append(names, p.Name)
	}
	return names
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNearby_GivenPlacesInAndOutOfRange_ThenThe5NearestPeaksPassesAndSkiAreas(t *testing.T) {
	abroad := north("Pico", "natural", "peak", 1)
	abroad.CountryCode = "MX"
	got := nearbyOf(t,
		north("Too far", "natural", "peak", 10.2),
		north("Six", "natural", "peak", 6),
		north("Ski hill", "landuse", "winter_sports", 5),
		north("Four", "natural", "saddle", 4),
		north("Three", "mountain_pass", "yes", 3),
		north("Two", "natural", "volcano", 2),
		north("One", "natural", "peak", 1),
		north("A town", "place", "town", 0.5),
		north(" ", "natural", "peak", 0.5),
		north("The point itself", "natural", "peak", 0.05),
		abroad,
	)
	if want := []string{"One", "Two", "Three", "Four", "Ski hill"}; !sameNames(nearbyNames(got), want) {
		t.Fatalf("places = %v, want %v", nearbyNames(got), want)
	}
	if got[2].Kind != KindPass || got[4].Kind != KindSkiArea || got[2].DistanceMiles != 3 || got[2].BearingDegrees != 0 {
		t.Errorf("places = %+v, want kinds, 3 miles and due north", got)
	}
}

func TestNearby_GivenOnePlaceTwice_ThenOnlyItsNearestPoint(t *testing.T) {
	got := nearbyOf(t, north("Ophir Pass", "natural", "saddle", 2), north("ophir pass", "mountain_pass", "yes", 1.9))
	if len(got) != 1 || got[0].DistanceMiles != 1.9 {
		t.Errorf("places = %+v, want the one at 1.9 miles", got)
	}
}

func TestBearing_GivenTheFourDirections_ThenDegreesClockwiseFromNorth(t *testing.T) {
	for _, tc := range []struct {
		lat, lon float64
		want     int
	}{{38, -107, 0}, {37, -106.9, 90}, {36, -107, 180}, {37, -107.1, 270}, {38, -107.000001, 0}} {
		if got := bearing(37, -107, tc.lat, tc.lon); got != tc.want {
			t.Errorf("bearing to %v,%v = %d, want %d", tc.lat, tc.lon, got, tc.want)
		}
	}
}

func TestNearby_GivenElevations_ThenKnownOnesInFeetAndTheRestUnknown(t *testing.T) {
	peak, noData, silent := north("Peak", "natural", "peak", 1), north("No data", "natural", "peak", 2), north("Silent", "natural", "peak", 3)
	p := &fakeProvider{candidates: []Candidate{peak, noData, silent}}
	got, err := NewService(p, heights{feet: map[float64]float64{peak.Latitude: 12890, noData.Latitude: -1000000}}, nil, func() time.Time { return fixedNow }).Nearby(pointLat, pointLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ElevationFeet == nil || *got[0].ElevationFeet != 12890 || got[1].ElevationFeet != nil || got[2].ElevationFeet != nil {
		t.Errorf("places = %+v, want 12890 ft, then two unknown", got)
	}
}

func TestNearby_GivenAnUnknownElevation_ThenAskedAgainAfterAnHour_ElseAfterADay(t *testing.T) {
	peak := north("Peak", "natural", "peak", 1)
	for _, tc := range []struct {
		name string
		h    heights
		kept time.Duration
	}{
		{"known", heights{feet: map[float64]float64{peak.Latitude: 12890}}, CacheTTL},
		{"unknown", heights{err: errors.New("down")}, time.Hour},
	} {
		p := &fakeProvider{candidates: []Candidate{peak}}
		now := fixedNow
		svc := NewService(p, tc.h, nil, clockAt(&now))
		for _, step := range []struct {
			after time.Duration
			calls int
		}{{0, 1}, {tc.kept - time.Second, 1}, {tc.kept + time.Second, 2}} {
			now = fixedNow.Add(step.after)
			// 3 m away: the same rounded point, so the same cached answer.
			if _, err := svc.Nearby(pointLat+0.00003, pointLon); err != nil {
				t.Fatal(err)
			}
			if p.calls != step.calls {
				t.Errorf("%s, %s later: %d outside calls, want %d", tc.name, step.after, p.calls, step.calls)
			}
		}
	}
}

func TestNearby_GivenThePointIsAsked_ThenTheProviderGets10MilesAndTheRoundedPoint(t *testing.T) {
	p := &fakeProvider{}
	if _, err := NewService(p, nil, nil, func() time.Time { return fixedNow }).Nearby(37.898612, -107.712311); err != nil {
		t.Fatal(err)
	}
	if p.lastNear != [3]float64{37.8986, -107.7123, 10} || p.lastLimit != ProviderLimit {
		t.Errorf("asked for %v, limit %d", p.lastNear, p.lastLimit)
	}
}

func TestNearby_GivenABadPoint_ThenErrInvalidPointWithoutACall(t *testing.T) {
	p := &fakeProvider{}
	if _, err := NewService(p, nil, nil, func() time.Time { return fixedNow }).Nearby(91, 0); !errors.Is(err, ErrInvalidPoint) {
		t.Errorf("err = %v, want ErrInvalidPoint", err)
	}
	if p.calls != 0 {
		t.Errorf("provider called %d times, want 0", p.calls)
	}
}

func TestNearby_GivenTheProviderFailsOrTheDaysCallsAreSpent_ThenErrUnavailable(t *testing.T) {
	down := &fakeProvider{err: errors.New("down")}
	if _, err := NewService(down, nil, nil, func() time.Time { return fixedNow }).Nearby(pointLat, pointLon); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable", err)
	}
	p := &fakeProvider{}
	svc := NewService(p, nil, nil, func() time.Time { return fixedNow })
	svc.nearbyCalls.day, svc.nearbyCalls.calls = fixedNow.Format(time.DateOnly), MaxNearbyCallsPerDay
	if _, err := svc.Nearby(pointLat, pointLon); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable once the day's calls are spent", err)
	}
	if p.calls != 0 {
		t.Errorf("provider called %d times, want 0", p.calls)
	}
}

func TestNearby_GivenNewPointsSpendItsDailyCap_ThenSearchStillAnswersAndNearbyComesBackTheNextUTCDay(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Red Mountain", "US")}}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for i := range MaxNearbyCallsPerDay {
		if _, err := svc.Nearby(pointLat+float64(i)/pointScale, pointLon); err != nil {
			t.Fatalf("point %d: %v", i, err)
		}
	}
	if _, err := svc.Nearby(pointLat-1, pointLon); !errors.Is(err, ErrUnavailable) || p.calls != MaxNearbyCallsPerDay {
		t.Fatalf("err = %v after %d outside calls, want ErrUnavailable after %d", err, p.calls, MaxNearbyCallsPerDay)
	}
	for i := range MaxProviderCallsPerDay {
		if _, err := svc.Search(fmt.Sprintf("peak %d", i), 0); err != nil {
			t.Fatalf("search %d with the nearby calls spent: %v, want all of Search's own calls", i, err)
		}
	}
	now = now.Add(24 * time.Hour)
	if _, err := svc.Nearby(pointLat-1, pointLon); err != nil {
		t.Errorf("the next UTC day: %v", err)
	}
}

func TestNearby_GivenTheDaysSearchCallsAreSpent_ThenNearbyStillAnswers(t *testing.T) {
	svc := NewService(&fakeProvider{}, nil, nil, func() time.Time { return fixedNow })
	svc.searchCalls.day, svc.searchCalls.calls = fixedNow.Format(time.DateOnly), MaxProviderCallsPerDay
	if _, err := svc.Nearby(pointLat, pointLon); err != nil {
		t.Errorf("err = %v, want an answer from Nearby's own calls", err)
	}
}

func TestNearby_GivenOneElevationLookupLeftToday_ThenTheNearestGetsItAndTheRestAreKeptWithoutOne(t *testing.T) {
	one, two := north("One", "natural", "peak", 1), north("Two", "natural", "peak", 2)
	h := heights{feet: map[float64]float64{one.Latitude: 12890, two.Latitude: 13000}}
	svc := NewService(&fakeProvider{candidates: []Candidate{two, one}}, h, nil, func() time.Time { return fixedNow })
	svc.elevationCalls.day, svc.elevationCalls.calls = fixedNow.Format(time.DateOnly), MaxElevationCallsPerDay-1
	got, err := svc.Nearby(pointLat, pointLon)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ElevationFeet == nil || *got[0].ElevationFeet != 12890 || got[1].ElevationFeet != nil {
		t.Errorf("places = %+v, want both, and an elevation for the nearest only", got)
	}
}
