package avalanche

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"medi/internal/providers/avcan"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// reportsNow is 2026-12-26 at noon UTC: the fixture's reports from 2026-12-19 on are in range.
var reportsNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func loadSubmissions(t *testing.T) []avcan.Submission {
	t.Helper()
	body, err := os.ReadFile("testdata/avcan_submissions_response.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct{ Items []json.RawMessage }
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	var out []avcan.Submission
	for _, item := range raw.Items {
		var s avcan.Submission
		if json.Unmarshal(item, &s) == nil {
			out = append(out, s)
		}
	}
	return out
}

type fakeReports struct {
	list  []avcan.Submission
	err   error
	calls atomic.Int32
	from  string
	// gate, when set, holds each call until it is closed.
	gate chan struct{}
}

func (f *fakeReports) GetSubmissions(from string) ([]avcan.Submission, error) {
	f.calls.Add(1)
	f.from = from
	if f.gate != nil {
		<-f.gate
	}
	return f.list, f.err
}

func newReportsTestService(p CanadaReportsProvider, tz TimezoneProvider, clock *fakeClock) ReportsService {
	return NewReportsServiceWithProviders(slog.New(slog.DiscardHandler), p, tz, clock.now)
}

func TestGetPublicReports_GivenACanadianPoint_ThenListsNearbyReportsNewestFirst(t *testing.T) {
	p := &fakeReports{list: loadSubmissions(t)}
	svc := newReportsTestService(p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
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
	p := &fakeReports{list: loadSubmissions(t)}
	svc := newReportsTestService(p, fakeTimezone("America/Edmonton"), &fakeClock{t: reportsNow})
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
		p := &fakeReports{list: loadSubmissions(t)}
		svc := newReportsTestService(p, tz, &fakeClock{t: reportsNow})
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
	p := &fakeReports{list: loadSubmissions(t)}
	clock := &fakeClock{t: reportsNow}
	svc := newReportsTestService(p, fakeTimezone("America/Vancouver"), clock)
	if _, err := svc.GetPublicReports(rogersLat, rogersLon); err != nil {
		t.Fatal(err)
	}
	clock.t = reportsNow.Add(29 * time.Minute)
	if _, err := svc.GetPublicReports(50.12, -122.95); err != nil {
		t.Fatal(err)
	}
	if n := p.calls.Load(); n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
	clock.t = reportsNow.Add(31 * time.Minute)
	if _, err := svc.GetPublicReports(rogersLat, rogersLon); err != nil {
		t.Fatal(err)
	}
	if n := p.calls.Load(); n != 2 {
		t.Errorf("calls after 31 minutes = %d, want 2", n)
	}
}

func TestGetPublicReports_GivenSimultaneousRequests_ThenOneFetch(t *testing.T) {
	p := &fakeReports{list: loadSubmissions(t), gate: make(chan struct{})}
	svc := newReportsTestService(p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Go(func() {
			_, err := svc.GetPublicReports(rogersLat, rogersLon)
			errs <- err
		})
	}
	// Let the first call start, then wait so the others queue behind it, before it finishes.
	for p.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(p.gate)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := p.calls.Load(); n != 1 {
		t.Errorf("calls = %d, want 1", n)
	}
}

func TestGetPublicReports_GivenTheSourceFails_ThenErrSourceFailed(t *testing.T) {
	p := &fakeReports{err: errors.New("down")}
	svc := newReportsTestService(p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	if _, err := svc.GetPublicReports(rogersLat, rogersLon); !errors.Is(err, ErrSourceFailed) {
		t.Errorf("err = %v, want ErrSourceFailed", err)
	}
}

func TestGetPublicReports_GivenBadCoordinates_ThenAnInputError(t *testing.T) {
	svc := newReportsTestService(&fakeReports{}, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow})
	if _, err := svc.GetPublicReports(91, 0); !errors.Is(err, ErrInvalidLatitude) {
		t.Errorf("err = %v, want ErrInvalidLatitude", err)
	}
	if _, err := svc.GetPublicReports(0, -181); !errors.Is(err, ErrInvalidLongitude) {
		t.Errorf("err = %v, want ErrInvalidLongitude", err)
	}
}

func TestNearbyReports_KeepsTheNewest20AndCountsThemAll(t *testing.T) {
	var all []avcan.Submission
	for i := range 25 {
		var s avcan.Submission
		s.SubmissionID = fmt.Sprintf("id-%02d", i)
		s.Date = fmt.Sprintf("2026-12-%02d", 1+i)
		s.Location.Latitude, s.Location.Longitude = "51.3", "-117.52"
		all = append(all, s)
	}
	got := nearbyReports(all, rogersLat, rogersLon, "2026-12-01", "2026-12-26")
	if got.Total != 25 || len(got.Reports) != MaxReportsShown {
		t.Fatalf("total=%d shown=%d, want 25 and %d", got.Total, len(got.Reports), MaxReportsShown)
	}
	if got.Reports[0].Date != "2026-12-25" || got.Reports[19].Date != "2026-12-06" {
		t.Errorf("first=%s last=%s", got.Reports[0].Date, got.Reports[19].Date)
	}
}

func TestNearbyReports_GivenNoDate_ThenThePostedDayIsUsed(t *testing.T) {
	var s avcan.Submission
	s.SubmissionDatetime = "2026-12-25T03:00:00Z"
	s.Location.Latitude, s.Location.Longitude = "51.3", "-117.52"
	got := nearbyReports([]avcan.Submission{s}, rogersLat, rogersLon, "2026-12-19", "2026-12-26")
	if len(got.Reports) != 1 || got.Reports[0].Date != "2026-12-25" {
		t.Errorf("got %+v", got.Reports)
	}
}

func TestGetPublicReports_GivenAReportDatedAfterToday_ThenItsPostingDayIsUsedOrItIsLeftOut(t *testing.T) {
	report := func(id, date, posted string) avcan.Submission {
		s := avcan.Submission{SubmissionID: id, Date: date, SubmissionDatetime: avcan.Text(posted)}
		s.Location.Latitude, s.Location.Longitude = avcan.Text(ftoa(rogersLat)), avcan.Text(ftoa(rogersLon))
		return s
	}
	p := &fakeReports{list: []avcan.Submission{
		report("mistyped", "2099-01-01", "2026-12-24T20:00:00.000Z"),
		report("no-posting-day", "2099-01-01", ""),
		report("both-ahead", "2099-01-01", "2099-01-01T20:00:00.000Z"),
		report("today", "2026-12-26", "2026-12-26T10:00:00.000Z"),
	}}
	got, err := newReportsTestService(p, fakeTimezone("America/Vancouver"), &fakeClock{t: reportsNow}).
		GetPublicReports(rogersLat, rogersLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || got.Reports[0].ID != "today" || got.Reports[1].ID != "mistyped" || got.Reports[1].Date != "2026-12-24" {
		t.Errorf("reports = %+v, want today's first, then the mistyped one on its posting day", got.Reports)
	}
}
