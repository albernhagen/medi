package alertjob

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/auth/firestoreinvites/invitestest"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/digest/firestoresent"
	"medi/internal/firestorerest"
	"medi/internal/providers/openstreetmap"
	"medi/internal/videoforecast"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
	"medi/internal/weather"
)

var ouray = videosummary.Place{County: "Ouray County", State: "Colorado", Country: "US"}

func placeIn(county string) *openstreetmap.LookupAPIResponse {
	var out openstreetmap.LookupAPIResponse
	out.Address.County, out.Address.State, out.Address.CountryCode = county, "Colorado", "us"
	return &out
}

// TestFollowUps_EndToEnd_CallNoForecastOrClaudeHost runs the check as the commands wire it, over what the daily
// email and the video job store: both follow-ups go out in one email, once, and no request goes to any host but
// the fake Firestore and Resend.
func TestFollowUps_EndToEnd_CallNoForecastOrClaudeHost(t *testing.T) {
	watch := &watched{next: http.DefaultTransport, hosts: map[string]int{}}
	http.DefaultTransport = watch
	t.Cleanup(func() { http.DefaultTransport = watch.next })
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 16, 10, 0, 0, time.UTC) // 09:10 in Denver
	clock := func() time.Time { return now }
	b := &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{Invited: func() []string { return []string{"friend@example.com"} }}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	// Never changed, so both follow-ups are on by email.
	b.docs["users/uid-1/areas/A1"] = map[string]any{"name": str("Red Mountain Pass"), "latitude": map[string]any{"doubleValue": 37.8989},
		"longitude": map[string]any{"doubleValue": -107.7128}, "createdAt": map[string]any{"timestampValue": "2026-12-01T00:00:00Z"}}
	// What the daily email's run stores.
	b.docs["digestSent/"+firestoresent.DocumentID("friend@example.com", "2026-12-30")] = map[string]any{"day": str("2026-12-30")}
	if err := firestoresent.New(client, clock).Carried(ctx, "friend@example.com", "2026-12-30", []digest.SentArea{{ID: "A1", Danger: 2}}); err != nil {
		t.Fatal(err)
	}
	// What the video job stores.
	video := videoforecast.Video{ID: "abcdefghijk", Title: "Mountain Weather Update", PublishedAt: now.Add(-24 * time.Minute)}
	if err := firestorevideos.New(client).Put(ctx, videoforecast.Transcript{Video: video, Text: "invented", Model: "m", StoredAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := firestorevideosummaries.New(client).Put(ctx, videosummary.Summary{VideoID: video.ID, Place: ouray, Format: videosummary.CurrentFormat,
		MadeAt: now, Content: videosummary.Content{Takeaway: "A big storm lands Friday."}}); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	mailer, _, err := NewMailers(client, "re_key", "Medi <digest@medi.example>", clock, logger, "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	forecast := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Name: "CAIC"}, Kind: avalanche.KindForecast,
		PublishedTime: now.Add(-2 * time.Hour), ExpiresTime: now.Add(22 * time.Hour),
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 3, Middle: 3, Lower: 2}}}
	check := New(Options{Client: client, Invites: invites, Accounts: accounts{}, Zones: denver{}, Mailer: mailer,
		Weather:   func(float64, float64) ([]weather.WeatherAlert, error) { return nil, nil },
		Avalanche: func(float64, float64) (*avalanche.AvalancheForecast, error) { return forecast, nil },
		Lookup:    func(float64, float64) (*openstreetmap.LookupAPIResponse, error) { return placeIn("Ouray County"), nil },
		Portal:    "https://medi.example", Now: clock, Logger: logger})
	if report, err := check.Run(ctx); err != nil || report != (alertcheck.Report{Emails: 1}) {
		t.Fatalf("report %+v, err %v", report, err)
	}
	text, _ := b.emails[0]["text"].(string)
	for _, want := range []string{"Today's avalanche forecast is out, published Wed Dec 30, 7:10 AM MST.", "Up from 2 Moderate in your email.",
		"Published Wed Dec 30, 8:46 AM MST.", "Red Mountain Pass\nA big storm lands Friday."} {
		if !strings.Contains(text, want) {
			t.Errorf("the email lacks %q:\n%s", want, text)
		}
	}
	if again, err := check.Run(ctx); err != nil || again != (alertcheck.Report{}) {
		t.Errorf("a second check: %+v, %v", again, err)
	}
	if len(watch.hosts) != 1 || watch.hosts[host] == 0 {
		t.Errorf("hosts called: %v, want only the fake Firestore and Resend at %s", watch.hosts, host)
	}
}

type savedTranscript struct {
	video videoforecast.Video
	found bool
}

func (s savedTranscript) Newest(context.Context) (videoforecast.Transcript, bool, error) {
	return videoforecast.Transcript{Video: s.video}, s.found, nil
}

func (s savedTranscript) Recent(context.Context, int) ([]videoforecast.Video, error) {
	return []videoforecast.Video{s.video}, nil
}

type savedSummaries []videosummary.Summary

func (s savedSummaries) OfVideo(context.Context, string) ([]videosummary.Summary, error) {
	return s, nil
}

func TestNewest_GivenStoredSummaries_ThenOnlyThoseTheSiteShowsCount(t *testing.T) {
	now := fixedClock()
	stored := func(county string, change func(*videosummary.Summary)) videosummary.Summary {
		s := videosummary.Summary{VideoID: "abcdefghijk", Place: videosummary.Place{County: county, State: "Colorado", Country: "US"},
			Format: videosummary.CurrentFormat, MadeAt: now, Content: videosummary.Content{Takeaway: "Snow."}}
		change(&s)
		return s
	}
	list := savedSummaries{
		stored("Ouray", func(s *videosummary.Summary) { s.Changed = "Later." }),
		stored("Grand", func(s *videosummary.Summary) { s.Content, s.MadeAt = videosummary.Content{}, now.Add(-time.Minute) }),
		stored("Eagle", func(s *videosummary.Summary) { s.Content, s.Failures = videosummary.Content{}, 1 }),
		stored("Pitkin", func(s *videosummary.Summary) { s.Format, s.MadeAt = 0, now.Add(-time.Hour) }),
	}
	read := savedVideos{transcripts: savedTranscript{videoforecast.Video{ID: "abcdefghijk", PublishedAt: now.Add(-time.Hour)}, true}, summaries: list, now: fixedClock}
	got, err := read.Newest(context.Background())
	if err != nil || got == nil || !got.StartedAt.Equal(now.Add(-time.Minute)) || len(got.Summaries) != 2 {
		t.Fatalf("%+v, %v; want Ouray and Grand, started with Grand", got, err)
	}
	if s := got.Summaries[videosummary.Key("abcdefghijk", list[0].Place)]; s != (alertcheck.VideoSummary{Takeaway: "Snow.", Changed: "Later."}) {
		t.Errorf("Ouray: %+v", s)
	}
	if s := got.Summaries[videosummary.Key("abcdefghijk", list[1].Place)]; !s.Nothing {
		t.Errorf("Grand: %+v", s)
	}
	for name, saved := range map[string]savedTranscript{"none": {}, "one too old to tell as new": {videoforecast.Video{PublishedAt: now.Add(-49 * time.Hour)}, true}} {
		read.transcripts = saved
		if got, err := read.Newest(context.Background()); got != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestPlace_GivenRepeatedPointsAndFailures_ThenEachPointIsAskedOnceAndNoneAfterThreeFailures(t *testing.T) {
	calls := 0
	read := savedVideos{places: map[[2]float64]placeAnswer{}, video: videoforecast.Video{ID: "abcdefghijk"},
		lookup: func(lat, _ float64) (*openstreetmap.LookupAPIResponse, error) {
			calls++
			switch {
			case lat < 38:
				return placeIn("Ouray County"), nil
			case lat < 39:
				return &openstreetmap.LookupAPIResponse{}, nil // no state
			}
			return nil, errors.New(`Get "https://nominatim.openstreetmap.org/reverse?lat=39.1&lon=-107.7": timeout`)
		}}
	ctx := context.Background()
	for range 2 {
		if got, err := read.Place(ctx, 37.9, -107.7); err != nil || got != videosummary.Key("abcdefghijk", ouray) {
			t.Errorf("Ouray: %q, %v", got, err)
		}
		if got, err := read.Place(ctx, 38.5, -107.7); err != nil || got != "" {
			t.Errorf("no state: %q, %v", got, err)
		}
	}
	for _, lat := range []float64{39.1, 39.1, 39.2, 39.3, 39.4, 39.5} {
		if _, err := read.Place(ctx, lat, -107.7); err == nil || strings.Contains(err.Error(), "39.") {
			t.Errorf("%v: err %v, want one without the point", lat, err)
		}
	}
	if calls != 2+maxFailedReads {
		t.Errorf("%d lookups, want %d", calls, 2+maxFailedReads)
	}
	// A point it no longer asks about is told apart from one whose lookup failed.
	if _, err := read.Place(ctx, 39.5, -107.7); !errors.Is(err, alertcheck.ErrNotAsked) {
		t.Errorf("after the failures: %v", err)
	}
	if _, err := read.Place(ctx, 39.1, -107.7); err == nil || errors.Is(err, alertcheck.ErrNotAsked) {
		t.Errorf("a point that failed: %v", err)
	}
}

func TestPlace_GivenTheCapOrAnEndedContext_ThenNotAsked(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	read := savedVideos{places: map[[2]float64]placeAnswer{}, asked: maxLookups,
		lookup: func(float64, float64) (*openstreetmap.LookupAPIResponse, error) {
			cancel() // the time is up while the lookup is still waiting
			<-release
			return placeIn("Ouray County"), nil
		}}
	if _, err := read.Place(ctx, 37.9, -107.7); !errors.Is(err, alertcheck.ErrNotAsked) {
		t.Errorf("at the cap: %v", err)
	}
	read.asked = 0
	for _, when := range []string{"during the lookup", "before it"} {
		if _, err := read.Place(ctx, 37.9, -107.7); !errors.Is(err, alertcheck.ErrNotAsked) {
			t.Errorf("ended %s: %v", when, err)
		}
	}
	if read.asked != 1 || len(read.places) != 0 {
		t.Errorf("%d lookups, kept %v", read.asked, read.places)
	}
}
