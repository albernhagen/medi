package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"medi/internal/providers/anthropic"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

type stubVideoSummaries struct {
	shown videosummary.Shown
	err   error
	asked []videosummary.Place
}

func (s *stubVideoSummaries) Get(_ context.Context, p videosummary.Place) (videosummary.Shown, error) {
	s.asked = append(s.asked, p)
	return s.shown, s.err
}

func TestGetAreaVideoSummary(t *testing.T) {
	shown := videosummary.Shown{Content: videosummary.Content{Takeaway: "Invented snow.", Storms: []videosummary.Storm{{When: "Jan 1", What: "One."}},
		Amounts: "An inch.", DependsOn: "The track.", Changed: "Slower.", WindAndTemperature: "Colder.", RestOfState: "Less up north."}, Video: videoforecast.Video{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update", PublishedAt: time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC)}}
	point := testPoint()
	point.Location = types.LocationInfo{County: "San Juan County", State: "Colorado", CountryCode: "us"}
	noState := testPoint()
	noState.Location = types.LocationInfo{CountryCode: "us"}
	for name, tc := range map[string]struct {
		svc   *stubVideoSummaries
		loc   *stubLocationService
		shows bool
		asked int
		code  int // 200 when 0
	}{
		"a summary":       {svc: &stubVideoSummaries{shown: shown}, loc: &stubLocationService{fp: point}, shows: true, asked: 1},
		"nothing to show": {svc: &stubVideoSummaries{}, loc: &stubLocationService{fp: point}, asked: 1},
		"no new summary":  {svc: &stubVideoSummaries{shown: videosummary.Shown{Newest: shown.Video}, err: errors.New("down")}, loc: &stubLocationService{fp: point}, asked: 1},
		"a failed read":   {svc: &stubVideoSummaries{err: errors.New("down")}, loc: &stubLocationService{fp: point}, asked: 1, code: http.StatusServiceUnavailable},
		"no state":        {svc: &stubVideoSummaries{shown: shown}, loc: &stubLocationService{fp: noState}},
		"a failed lookup": {svc: &stubVideoSummaries{shown: shown}, loc: &stubLocationService{err: errors.New("down")}, code: http.StatusServiceUnavailable},
		"no service":      {loc: &stubLocationService{fp: point}},
	} {
		t.Run(name, func(t *testing.T) {
			app, id := newGlanceTestApp(t, tc.loc, &stubTodayService{}, &stubAvalancheService{})
			if tc.svc != nil {
				app.videoSummaries = tc.svc
			}
			w := areasRequest(app, http.MethodGet, "/areas/"+id+"/video-summary", tokenFor("uid-1"), "")
			if tc.code != 0 {
				if w.Code != tc.code || errorCodeOf(w) != "video_summary_unavailable" || strings.Contains(w.Body.String(), "down") {
					t.Errorf("code = %d, body = %s", w.Code, w.Body)
				}
				return
			}
			var body AreaVideoSummaryResponse
			if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil || body.AreaID != id {
				t.Fatalf("code = %d, body = %s", w.Code, w.Body)
			}
			if !tc.shows && (body.Summary != "" || !strings.Contains(w.Body.String(), `"video":null`)) {
				t.Errorf("body = %s, want nothing to show", w.Body)
			}
			if tc.shows && (body.Summary != "Invented snow." || body.Video == nil || body.Video.URL != "https://www.youtube.com/watch?v=aaaaaaaaaa1") {
				t.Errorf("body = %s", w.Body)
			}
			if tc.svc != nil && len(tc.svc.asked) != tc.asked {
				t.Errorf("asked %v", tc.svc.asked)
			}
		})
	}
	noTakeaway := &stubVideoSummaries{shown: videosummary.Shown{Content: videosummary.Content{Changed: "Slower."}, Video: shown.Video}}
	bare := &stubVideoSummaries{shown: videosummary.Shown{Content: videosummary.Content{Takeaway: "Invented snow."}, Video: shown.Video}}
	for name, tc := range map[string]struct {
		svc  *stubVideoSummaries
		want string
	}{
		"every line":      {&stubVideoSummaries{shown: shown}, `"summary":"Invented snow.","storms":[{"when":"Jan 1","what":"One."}],"amounts":"An inch.","dependsOn":"The track.","changed":"Slower.","windAndTemperature":"Colder.","restOfState":"Less up north.","state":"Colorado"}`},
		"only a takeaway": {bare, `"summary":"Invented snow."}`},
		"no takeaway":     {noTakeaway, `"publishedAt":"2026-12-30T16:00:00Z"},"changed":"Slower."}`},
	} {
		t.Run(name, func(t *testing.T) {
			app, id := newGlanceTestApp(t, &stubLocationService{fp: point}, &stubTodayService{}, &stubAvalancheService{})
			app.videoSummaries = tc.svc
			if w := areasRequest(app, http.MethodGet, "/areas/"+id+"/video-summary", tokenFor("uid-1"), ""); !strings.HasSuffix(strings.TrimSpace(w.Body.String()), tc.want) {
				t.Errorf("body = %s, want it to end %s", w.Body, tc.want)
			}
		})
	}
	svc := &stubVideoSummaries{shown: shown}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: point}, &stubTodayService{}, &stubAvalancheService{})
	app.videoSummaries = svc
	if w := areasRequest(app, http.MethodGet, "/areas/"+id+"/video-summary", tokenFor("uid-2"), ""); w.Code != http.StatusNotFound || len(svc.asked) != 0 {
		t.Errorf("another user's area: %d, asked %v", w.Code, svc.asked)
	}
}

// deadlineVideoSummaries records how long the route gave the service.
type deadlineVideoSummaries struct{ left time.Duration }

func (s *deadlineVideoSummaries) Get(ctx context.Context, _ videosummary.Place) (videosummary.Shown, error) {
	if deadline, ok := ctx.Deadline(); ok {
		s.left = time.Until(deadline)
	}
	return videosummary.Shown{}, nil
}

// A video summary's answer may be longer than an area summary's, so each try may take longer. The route's limit must
// still hold a try and its retry, or the retry is counted against the day's cap and then cut off.
func TestVideoSummaryRouteAllowsATryAndItsRetry(t *testing.T) {
	// The API service's request timeout in infra/prod/services.tf.
	const cloudRunTimeout = 120 * time.Second
	point := testPoint()
	point.Location = types.LocationInfo{County: "San Juan County", State: "Colorado", CountryCode: "us"}
	app, id := newGlanceTestApp(t, &stubLocationService{fp: point}, &stubTodayService{}, &stubAvalancheService{})
	svc := &deadlineVideoSummaries{}
	app.videoSummaries = svc
	areasRequest(app, http.MethodGet, "/areas/"+id+"/video-summary", tokenFor("uid-1"), "")
	if need := anthropic.LongestRequest(videosummary.MaxOutputTokens); svc.left <= need || svc.left >= cloudRunTimeout {
		t.Errorf("the route allows %v, want more than the %v of a try and its retry and under %v", svc.left, need, cloudRunTimeout)
	}
}
