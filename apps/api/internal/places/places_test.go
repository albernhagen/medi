package places

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeProvider counts calls and answers with its candidates or its error.
type fakeProvider struct {
	calls      int
	lastQuery  string
	lastLimit  int
	lastNear   [3]float64
	candidates []Candidate
	err        error
}

func (f *fakeProvider) Near(lat, lon, miles float64, limit int) ([]Candidate, error) {
	f.calls++
	f.lastNear, f.lastLimit = [3]float64{lat, lon, miles}, limit
	return f.candidates, f.err
}

func (f *fakeProvider) Search(query string, limit int) ([]Candidate, error) {
	f.calls++
	f.lastQuery, f.lastLimit = query, limit
	return f.candidates, f.err
}

var fixedNow = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func clockAt(t *time.Time) func() time.Time { return func() time.Time { return *t } }

func peak(name, cc string) Candidate {
	return Candidate{Name: name, OSMKey: "natural", OSMValue: "peak", County: "San Juan County", State: "Colorado", Country: "United States", CountryCode: cc, Latitude: 37.9, Longitude: -107.7}
}

func TestSearch_GivenAQuery_ThenAsksTheProviderWithTheNormalisedText(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Red Mountain", "US")}}
	now := fixedNow
	got, err := NewService(p, nil, nil, clockAt(&now)).Search("  Red   Mountain\tPass ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.lastQuery != "red mountain pass" || p.lastLimit != ProviderLimit {
		t.Errorf("provider asked %q limit %d, want %q limit %d", p.lastQuery, p.lastLimit, "red mountain pass", ProviderLimit)
	}
	want := Place{Name: "Red Mountain", Kind: KindPeak, Region: "San Juan County, Colorado, United States", Latitude: 37.9, Longitude: -107.7}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v, want [%+v]", got, want)
	}
}

func TestSearch_GivenAPlaceOutsideTheUSAndCanada_ThenLeftOut(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Pico", "MX"), peak("Rossland", "ca"), peak("Red", "US"), peak("Ben", "GB"), peak("Nowhere", "")}}
	now := fixedNow
	got, err := NewService(p, nil, nil, clockAt(&now)).Search("red", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Rossland" || got[1].Name != "Red" {
		t.Errorf("got %+v, want Rossland and Red only", got)
	}
}

func TestSearch_GivenMoreThan8_ThenAtMostLimitAndNever8Plus(t *testing.T) {
	var many []Candidate
	for i := 0; i < 15; i++ {
		many = append(many, peak("Peak", "US"))
	}
	p := &fakeProvider{candidates: many}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for _, tc := range []struct{ limit, want int }{{0, 8}, {-1, 8}, {3, 3}, {8, 8}, {50, 8}} {
		got, err := svc.Search("peak", tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want {
			t.Errorf("limit %d: got %d places, want %d", tc.limit, len(got), tc.want)
		}
	}
}

func TestSearch_GivenStreetsAndShopsFirst_ThenNaturalFeaturesAndTownsComeFirst(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{
		{Name: "Red Mountain Road", OSMKey: "highway", OSMValue: "residential", CountryCode: "US"},
		{Name: "Red Mountain Gear", OSMKey: "shop", OSMValue: "outdoor", CountryCode: "US"},
		{Name: "Red Mountain Mine", OSMKey: "historic", OSMValue: "mine", CountryCode: "US"},
		{Name: "Red Mountain", OSMKey: "natural", OSMValue: "peak", CountryCode: "US"},
		{Name: "Silverton", OSMKey: "place", OSMValue: "town", CountryCode: "US"},
	}}
	now := fixedNow
	got, err := NewService(p, nil, nil, clockAt(&now)).Search("red mountain", 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, pl := range got {
		names = append(names, pl.Name)
	}
	want := "Red Mountain,Silverton,Red Mountain Mine,Red Mountain Road,Red Mountain Gear"
	if strings.Join(names, ",") != want {
		t.Errorf("order = %v, want %s", names, want)
	}
}

func TestSearch_GivenACoordinatePair_ThenThatPointWithoutAnOutsideCall(t *testing.T) {
	p := &fakeProvider{}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for _, q := range []string{"39.11539, -107.6584", "39.11539 -107.6584", "39.11539,-107.6584", "+39.11539 , -107.6584"} {
		got, err := svc.Search(q, 0)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if len(got) != 1 || got[0].Latitude != 39.11539 || got[0].Longitude != -107.6584 || got[0].Name != "39.11539, -107.6584" || got[0].Kind != KindOther {
			t.Errorf("%q: got %+v", q, got)
		}
	}
	if p.calls != 0 {
		t.Errorf("provider called %d times, want 0", p.calls)
	}
}

func TestSearch_GivenNumbersOutOfRange_ThenSearchedAsText(t *testing.T) {
	p := &fakeProvider{}
	now := fixedNow
	if _, err := NewService(p, nil, nil, clockAt(&now)).Search("95, 200", 0); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 {
		t.Errorf("provider called %d times, want 1", p.calls)
	}
}

func TestSearch_GivenAQueryOutOfBounds_ThenErrInvalidQueryWithoutACall(t *testing.T) {
	p := &fakeProvider{}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for _, q := range []string{"", "a", "   a   ", strings.Repeat("b", 81), "\xff\xfe"} {
		if _, err := svc.Search(q, 0); !errors.Is(err, ErrInvalidQuery) {
			t.Errorf("%q: err = %v, want ErrInvalidQuery", q, err)
		}
	}
	for _, q := range []string{"ab", strings.Repeat("é", 80)} {
		if _, err := svc.Search(q, 0); err != nil {
			t.Errorf("%q: err = %v, want none", q, err)
		}
	}
	if p.calls != 2 {
		t.Errorf("provider called %d times, want 2", p.calls)
	}
}

func TestSearch_GivenTheSameNormalisedQueryWithin24Hours_ThenOneOutsideCall(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Red Mountain", "US")}}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for _, q := range []string{"Red Mountain", "red mountain", "  RED  mountain "} {
		if _, err := svc.Search(q, 0); err != nil {
			t.Fatal(err)
		}
	}
	now = fixedNow.Add(CacheTTL - time.Second)
	if _, err := svc.Search("red mountain", 2); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 {
		t.Fatalf("provider called %d times within 24 hours, want 1", p.calls)
	}
	now = fixedNow.Add(CacheTTL)
	if _, err := svc.Search("red mountain", 0); err != nil {
		t.Fatal(err)
	}
	if p.calls != 2 {
		t.Errorf("provider called %d times after 24 hours, want 2", p.calls)
	}
}

func TestSearch_GivenACachedAnswer_ThenACallerCannotChangeIt(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Red Mountain", "US")}}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	first, _ := svc.Search("red", 0)
	first[0].Name = "changed"
	second, _ := svc.Search("red", 0)
	if second[0].Name != "Red Mountain" {
		t.Errorf("cached name = %q, want Red Mountain", second[0].Name)
	}
}

func TestSearch_GivenTheProviderFails_ThenErrUnavailableRememberedBriefly(t *testing.T) {
	p := &fakeProvider{err: errors.New("dial tcp: timeout")}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	if _, err := svc.Search("red", 0); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if _, err := svc.Search("red", 0); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if p.calls != 1 {
		t.Errorf("provider called %d times within %s, want 1", p.calls, failureTTL)
	}
	now = fixedNow.Add(failureTTL)
	p.err = nil
	if _, err := svc.Search("red", 0); err != nil {
		t.Fatalf("after the failure expired: %v", err)
	}
}

func TestRank_GivenNoNameOrBadCoordinates_ThenLeftOut(t *testing.T) {
	got := rank([]Candidate{
		{Name: "  ", OSMKey: "natural", OSMValue: "peak", CountryCode: "US"},
		{Name: "Too far north", CountryCode: "CA", Latitude: 91},
		{Name: "Fine", CountryCode: "CA", Latitude: 50, Longitude: -120},
	})
	if len(got) != 1 || got[0].Name != "Fine" || got[0].Region != "" {
		t.Errorf("got %+v, want only Fine with no region", got)
	}
}

func TestKindOf(t *testing.T) {
	cases := map[[2]string]string{
		{"natural", "peak"}:            KindPeak,
		{"natural", "volcano"}:         KindPeak,
		{"natural", "saddle"}:          KindPass,
		{"mountain_pass", "yes"}:       KindPass,
		{"place", "town"}:              KindTown,
		{"place", "village"}:           KindTown,
		{"place", "city"}:              KindTown,
		{"landuse", "winter_sports"}:   KindSkiArea,
		{"leisure", "ski_resort"}:      KindSkiArea,
		{"highway", "trailhead"}:       KindTrailhead,
		{"natural", "water"}:           KindLake,
		{"water", "lake"}:              KindLake,
		{"landuse", "reservoir"}:       KindLake,
		{"highway", "residential"}:     KindOther,
		{"shop", "outdoor"}:            KindOther,
		{"natural", "glacier"}:         KindOther,
		{"boundary", "administrative"}: KindOther,
	}
	for in, want := range cases {
		if got := KindOf(in[0], in[1]); got != want {
			t.Errorf("KindOf(%s, %s) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestSearch_GivenTheDaysOutsideCallsAreSpent_ThenUnavailableWithoutACallUntilTheNextUTCDay(t *testing.T) {
	p := &fakeProvider{candidates: []Candidate{peak("Red Mountain", "US")}}
	now := fixedNow
	svc := NewService(p, nil, nil, clockAt(&now))
	for i := range MaxProviderCallsPerDay {
		if _, err := svc.Search(fmt.Sprintf("peak %d", i), 0); err != nil {
			t.Fatalf("query %d: %v", i, err)
		}
	}
	if _, err := svc.Search("one more new query", 0); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable once the day's calls are spent", err)
	}
	if p.calls != MaxProviderCallsPerDay {
		t.Fatalf("provider called %d times, want %d", p.calls, MaxProviderCallsPerDay)
	}
	// A cached answer still comes back at the cap.
	if _, err := svc.Search("peak 1999", 0); err != nil {
		t.Errorf("a cached query at the cap: %v", err)
	}
	now = time.Date(2026, 12, 30, 0, 0, 1, 0, time.UTC)
	if _, err := svc.Search("a new day's query", 0); err != nil {
		t.Errorf("after midnight UTC: %v", err)
	}
}
