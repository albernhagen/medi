package avalanche

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/providers/avcan"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// reportsNow is 2026-12-26 at noon UTC: the fixture's reports from 2026-12-19 on are in range.
var reportsNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

// fixtureProvider answers with the recorded public reports.
type fixtureProvider struct {
	t     *testing.T
	err   error
	calls atomic.Int32
	from  string
}

func (f *fixtureProvider) GetSubmissions(from, to string) (avcan.Submissions, error) {
	f.calls.Add(1)
	if to == "" {
		f.from = from
	}
	if f.err != nil {
		return avcan.Submissions{}, f.err
	}
	body, err := os.ReadFile("testdata/avcan_submissions_response.json")
	if err != nil {
		f.t.Fatal(err)
	}
	return avcan.DecodeSubmissions(body)
}

// newReportsTestService is the reports service on a store in memory that is collected from p.
func newReportsTestService(t *testing.T, p *fixtureProvider, tz TimezoneProvider, clock *fakeClock) ReportsService {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	store := avalanchelog.NewMemoryStore()
	if err := store.SaveState(context.Background(), "avcan", avalanchelog.State{BackfilledTo: avalanchelog.BackfillStart}); err != nil {
		t.Fatal(err)
	}
	log := avalanchelog.NewService(logger, store, clock.now, avcanlog.NewWithProvider(p, clock.now))
	t.Cleanup(log.Wait)
	return NewReportsService(logger, log, tz, clock.now)
}

func TestGetPublicReports_GivenACanadianPoint_ThenListsNearbyReportsNewestFirst(t *testing.T) {
	p := &fixtureProvider{t: t}
	svc := newReportsTestService(t, p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	got, err := svc.GetPublicReports(rogersLat, rogersLon)
	if err != nil {
		t.Fatal(err)
	}
	if p.from != "2026-12-19" {
		t.Errorf("asked from %q, want 2026-12-19", p.from)
	}
	// Banff is about 140 km away and the 2026-12-10 report is too old.
	if got.Total != 2 || len(got.Reports) != 2 {
		t.Fatalf("total=%d reports=%d, want 2 and 2", got.Total, len(got.Reports))
	}
	first, second := got.Reports[0], got.Reports[1]
	if first.Date != "2026-12-24" || second.Date != "2026-12-22" {
		t.Errorf("dates = %s, %s; want newest first", first.Date, second.Date)
	}
	if first.Title != "Tree skiing near the pass" || first.Region != "Selkirks" || !first.SawAvalanche ||
		first.DistanceMiles > 0.2 || first.Comments != "Cold and clear.\nOne loud whumpf at treeline.\n\nNo cracking below." {
		t.Errorf("first = %+v", first)
	}
	if len(first.Instability) != 2 || first.Instability[1] != "shootingCracks" {
		t.Errorf("instability = %v", first.Instability)
	}
	want := ReportedAvalanche{Size: "1", Aspect: "W, NW", Elevation: "belowTreeline", Trigger: "natural", Problem: "stormSlab"}
	if len(first.Avalanches) != 1 || first.Avalanches[0] != want {
		t.Errorf("avalanches = %+v", first.Avalanches)
	}
	if second.SawAvalanche || second.DistanceMiles < 10 || second.DistanceMiles > 13 {
		t.Errorf("second = %+v, want no avalanche about 11.5 miles away", second)
	}
	if second.Instability == nil || second.Activities[1] != "iceClimbing" || second.Avalanches == nil {
		t.Errorf("second lists = %+v", second)
	}
}

func TestGetPublicReports_GivenNoReportsNearby_ThenAnEmptyList(t *testing.T) {
	p := &fixtureProvider{t: t}
	svc := newReportsTestService(t, p, fakeTimezone("America/Edmonton"), &fakeClock{t: reportsNow})
	// Calgary: Banff is about 100 km away.
	got, err := svc.GetPublicReports(51.05, -114.07)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 0 || got.Reports == nil || len(got.Reports) != 0 {
		t.Errorf("got %+v, want an empty list", got)
	}
}

func TestGetPublicReports_GivenAPointOutsideCanada_ThenNoCall(t *testing.T) {
	for name, tz := range map[string]TimezoneProvider{
		"US point":        fakeTimezone("America/Denver"),
		"unknown zone":    brokenTimezone{},
		"no zone service": nil,
	} {
		p := &fixtureProvider{t: t}
		svc := newReportsTestService(t, p, tz, &fakeClock{t: reportsNow})
		got, err := svc.GetPublicReports(39.6, -106.0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Total != 0 || len(got.Reports) != 0 || p.calls.Load() != 0 {
			t.Errorf("%s: got %+v after %d calls, want an empty list and no call", name, got, p.calls.Load())
		}
	}
}

func TestGetPublicReports_GivenTwoPointsWithin30Minutes_ThenOneFetch(t *testing.T) {
	p := &fixtureProvider{t: t}
	clock := &fakeClock{t: reportsNow}
	svc := newReportsTestService(t, p, fakeTimezone("America/Vancouver"), clock)
	for _, step := range []struct {
		after time.Duration
		want  int32
	}{{0, 1}, {29 * time.Minute, 1}, {31 * time.Minute, 2}} {
		clock.t = reportsNow.Add(step.after)
		if _, err := svc.GetPublicReports(rogersLat, rogersLon); err != nil {
			t.Fatal(err)
		}
		if n := p.calls.Load(); n != step.want {
			t.Errorf("calls after %s = %d, want %d", step.after, n, step.want)
		}
	}
	// Avalanche Canada fails: the stored reports still show.
	p.err = errors.New("down")
	clock.t = reportsNow.Add(2 * time.Hour)
	if got, err := svc.GetPublicReports(rogersLat, rogersLon); err != nil || got.Total != 2 {
		t.Errorf("got %+v, %v; want the 2 stored reports", got, err)
	}
}

func TestGetPublicReports_GivenTheSourceFails_ThenErrSourceFailed(t *testing.T) {
	p := &fixtureProvider{t: t, err: errors.New("down")}
	svc := newReportsTestService(t, p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	if _, err := svc.GetPublicReports(rogersLat, rogersLon); !errors.Is(err, ErrSourceFailed) {
		t.Errorf("err = %v, want ErrSourceFailed", err)
	}
}

func TestGetPublicReports_GivenAnOutageTheStoredReportsCantStandInFor_ThenErrSourceFailed(t *testing.T) {
	const calgaryLat, calgaryLon = 51.05, -114.07 // no report is within 50 km
	for _, tc := range []struct {
		name     string
		lat, lon float64
		outage   time.Duration
		want     int // the reports served; -1 is ErrSourceFailed
	}{
		{"reports nearby, 6 hours", rogersLat, rogersLon, 6 * time.Hour, 2},
		{"reports nearby, over 6 hours", rogersLat, rogersLon, 6*time.Hour + time.Minute, -1},
		{"none nearby, an hour", calgaryLat, calgaryLon, time.Hour, -1},
		{"longer than the days asked for", rogersLat, rogersLon, (ReportsDays + 1) * 24 * time.Hour, -1},
	} {
		p := &fixtureProvider{t: t}
		clock := &fakeClock{t: reportsNow}
		svc := newReportsTestService(t, p, fakeTimezone("America/Vancouver"), clock)
		if _, err := svc.GetPublicReports(tc.lat, tc.lon); err != nil {
			t.Fatalf("%s: before the outage: %v", tc.name, err)
		}
		p.err = errors.New("down")
		clock.t = reportsNow.Add(tc.outage)
		got, err := svc.GetPublicReports(tc.lat, tc.lon)
		if tc.want < 0 {
			if !errors.Is(err, ErrSourceFailed) {
				t.Errorf("%s: got %+v, %v; want ErrSourceFailed", tc.name, got, err)
			}
		} else if err != nil || got.Total != tc.want {
			t.Errorf("%s: got %+v, %v; want %d reports", tc.name, got, err, tc.want)
		}
	}
}

func TestGetPublicReports_GivenBadCoordinates_ThenAnInputError(t *testing.T) {
	svc := newReportsTestService(t, &fixtureProvider{t: t}, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	if _, err := svc.GetPublicReports(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("err = %v, want ErrInvalidLatitude", err)
	}
	if _, err := svc.GetPublicReports(0, -181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("err = %v, want ErrInvalidLongitude", err)
	}
}

// stubLog answers with fixed reports.
type stubLog struct{ activity avalanchelog.Activity }

func (l stubLog) Near(context.Context, float64, float64, int) (*avalanchelog.Activity, error) {
	return &l.activity, nil
}

func TestGetPublicReports_KeepsTheNewest20OfAvalancheCanadaAndCountsThemAll(t *testing.T) {
	var log stubLog
	log.activity.Reports = append(log.activity.Reports, avalanchelog.Nearby{Report: avalanchelog.Report{Source: "other", SourceID: "x"}})
	for i := range 25 {
		log.activity.Reports = append(log.activity.Reports,
			avalanchelog.Nearby{Report: avalanchelog.Report{Source: "avcan", SourceID: fmt.Sprintf("id-%02d", i)}})
	}
	got, err := NewReportsService(slog.New(slog.DiscardHandler), log, fakeTimezone("America/Vancouver"), (&fakeClock{t: reportsNow}).now).GetPublicReports(rogersLat, rogersLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 25 || len(got.Reports) != MaxReportsShown || got.Reports[0].ID != "id-00" {
		t.Errorf("total=%d shown=%d, want 25 and %d from id-00", got.Total, len(got.Reports), MaxReportsShown)
	}
}
