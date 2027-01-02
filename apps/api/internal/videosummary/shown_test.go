package videosummary

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"medi/internal/videoforecast"
)

// MEDI-907. The order in which summaries are picked is tested through the route, in
// cmd/api/videosummary_kept_test.go.

func TestBorrowed_LeavesOutLinesThatNameTheOtherCounty(t *testing.T) {
	ctx := context.Background()
	_, _, m, tr, _ := setup("")
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa1", Place: mineral, Format: CurrentFormat, Content: Content{
		Takeaway: "Snow for the San Juans.", Storms: []Storm{{"Jan 2", "One."}, {"Jan 4", "Best in mineral county."}},
		Amounts: "Mineral County: 8 inches.", Changed: "Slower."}})
	got, err := NewReader(tr, m).Get(ctx, ouray)
	if want := (Content{Takeaway: "Snow for the San Juans.", Changed: "Slower."}); err != nil || !reflect.DeepEqual(got.Content, want) {
		t.Errorf("Get = %+v, %v; want %+v", got, err, want)
	}
	// The county it was written for still has every line.
	if got, err := NewReader(tr, m).Get(ctx, mineral); err != nil || got.Amounts == "" || len(got.Storms) != 2 {
		t.Errorf("its own county = %+v, %v", got, err)
	}
	// A county in no region borrows nothing, and is lent nothing.
	if got, err := NewReader(tr, m).Get(ctx, Place{County: "Montrose County", State: "Colorado", Country: "US"}); err != nil || got.Found() {
		t.Errorf("a county in no region = %+v, %v", got, err)
	}
}

func TestPick_LooksBackOnlySoFar(t *testing.T) {
	ctx := context.Background()
	_, _, m, tr, _ := setup("")
	at := func(back int) videoforecast.Video {
		return videoforecast.Video{ID: string(rune('a'+back/26)) + string(rune('a'+back%26)) + "aaaaaaaaa", PublishedAt: published.AddDate(0, 0, -back)}
	}
	for back := 1; back <= maxVideos+1; back++ {
		tr.earlier = append(tr.earlier, at(back))
	}
	put := func(back int, p Place) {
		m.m = map[string]Summary{}
		_ = m.Put(ctx, Summary{VideoID: at(back).ID, Place: p, Format: CurrentFormat, Content: Content{Takeaway: "Old."}})
	}
	for name, tc := range map[string]struct {
		back  int
		place Place
		found bool
	}{
		"its own, in the second read":     {findAtOnce + 1, ouray, true},
		"its own, the last one looked at": {maxVideos - 1, ouray, true},
		"its own, one further":            {maxVideos, ouray, false},
		"the region's last one":           {maxRegionVideos, mineral, true},
		"the region's, one further":       {maxRegionVideos + 1, mineral, false},
	} {
		put(tc.back, tc.place)
		got, err := NewReader(tr, m).Get(ctx, ouray)
		if err != nil || got.Found() != tc.found || got.Newest.ID != "aaaaaaaaaa1" || tc.found && got.Video != at(tc.back) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestGet_AFailedReadHasNoVideoAndMakesNoRequest(t *testing.T) {
	ctx := context.Background()
	svc, c, m, tr, _ := setup(good)
	m.fail = errors.New("down")
	if got, err := svc.Get(ctx, ouray); err == nil || got.Newest.ID != "" || c.calls != 0 {
		t.Errorf("the summaries: %+v, %v, %d requests", got, err, c.calls)
	}
	m.fail, tr.err = nil, errors.New("down")
	if got, err := svc.Get(ctx, ouray); err == nil || got.Newest.ID != "" || c.calls != 0 {
		t.Errorf("the videos: %+v, %v, %d requests", got, err, c.calls)
	}
}

func TestReadCoverage(t *testing.T) {
	ctx := context.Background()
	_, _, m, tr, _ := setup("")
	for _, s := range []Summary{
		{Place: ouray, Format: CurrentFormat, Content: wanted()},
		{Place: summit, Format: 2, Content: Content{Takeaway: "An earlier format."}},
		{Place: sanJuan, Format: CurrentFormat, Failures: 2, Refusal: "takeaway: no words", Earlier: Content{Takeaway: "Kept."}},
		{Place: mineral, Format: CurrentFormat, Failures: 1, Refusal: "takeaway: no words"},
		{Place: idaho, Format: CurrentFormat},
	} {
		s.VideoID = "aaaaaaaaaa1"
		_ = m.Put(ctx, s)
	}
	_ = m.Put(ctx, Summary{VideoID: "aaaaaaaaaa0", Place: ouray, Format: CurrentFormat, Content: wanted()})
	want := Coverage{PublishedAt: published, Written: 2, Refused: map[string]int{"takeaway: no words": 2}}
	if got, err := ReadCoverage(ctx, tr, m); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ReadCoverage = %+v, %v; want %+v", got, err, want)
	}
	if got, err := ReadCoverage(ctx, &fakeTranscripts{}, m); err != nil || !reflect.DeepEqual(got, Coverage{}) || got.PublishedAt != (time.Time{}) {
		t.Errorf("with no video: %+v, %v", got, err)
	}
}

// MEDI-783: the alert about a new video shows that video's text or nothing.
func TestForVideo_GivesTheCountysTextOrItsRegionsAndNeverAnotherVideos(t *testing.T) {
	ctx := context.Background()
	_, _, m, tr, _ := setup("")
	video, made := tr.t.Video, published.Add(time.Hour)
	older := videoforecast.Video{ID: "aaaaaaaaaa0", PublishedAt: published.AddDate(0, 0, -1)}
	_ = m.Put(ctx, Summary{VideoID: older.ID, Place: ouray, Format: CurrentFormat, Content: Content{Takeaway: "Old."}})
	if got, found, err := ForVideo(ctx, m, video, ouray); err != nil || found {
		t.Errorf("only an older video's: %+v, %v, %v", got, found, err)
	}
	// Ouray's answer is refused and its neighbor's is written.
	_ = m.Put(ctx, Summary{VideoID: video.ID, Place: ouray, Format: CurrentFormat, Failures: 1})
	_ = m.Put(ctx, Summary{VideoID: video.ID, Place: mineral, Format: CurrentFormat, MadeAt: made,
		Content: Content{Takeaway: "Snow for the San Juans.", Changed: "More for Mineral County."}})
	got, found, err := ForVideo(ctx, m, video, ouray)
	page, perr := NewReader(tr, m).Get(ctx, ouray)
	if err != nil || perr != nil || !found || !got.MadeAt.Equal(made) || !reflect.DeepEqual(got.Content, page.Content) ||
		!reflect.DeepEqual(got.Content, Content{Takeaway: "Snow for the San Juans."}) {
		t.Errorf("borrowed: %+v, %v, %v; the page has %+v", got, found, err, page.Content)
	}
	_ = m.Put(ctx, Summary{VideoID: video.ID, Place: ouray, Format: CurrentFormat, Failures: 1, Earlier: Content{Takeaway: "Kept."}})
	if got, found, err := ForVideo(ctx, m, video, ouray); err != nil || !found || got.Takeaway != "Kept." {
		t.Errorf("its own in an earlier format: %+v, %v, %v", got, found, err)
	}
	m.fail = errors.New("down")
	if _, found, err := ForVideo(ctx, m, video, ouray); err == nil || found {
		t.Errorf("a failed read: %v, %v", found, err)
	}
}
