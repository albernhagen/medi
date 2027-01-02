package videosummary

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/videoforecast"
)

// limited counts each request like the real client, in a count that all its copies share.
type limited struct {
	*claude
	counter summary.CallCounter
	now     *time.Time
}

func (l limited) Summarize(ctx context.Context, r summary.Request) (summary.Result, error) {
	if _, err := l.counter.Take(ctx, l.now.UTC().Format(time.DateOnly), 40); err != nil {
		return summary.Result{}, err
	}
	return l.claude.Summarize(ctx, r)
}

// prod is the job and the page over one store and one count of the day's requests, as they run in the cloud.
type prod struct {
	*claude
	*memory
	tr     *fakeTranscripts
	now    time.Time
	saved  *savedAreas
	shared *summarytest.Counter
	own    *summarytest.Counter
}

// newProd saves one area in each of the counties, which are in no region, and has the last video come out on Dec 31.
func newProd(counties int, answer string) *prod {
	w := &prod{claude: &claude{text: answer}, memory: &memory{m: map[string]Summary{}}, tr: &fakeTranscripts{t: transcript(), found: true},
		now: time.Date(2027, 1, 1, 12, 5, 0, 0, time.UTC), saved: &savedAreas{print: "a"}, shared: &summarytest.Counter{}, own: &summarytest.Counter{}}
	w.tr.t.Video.PublishedAt = time.Date(2026, 12, 31, 17, 6, 0, 0, time.UTC)
	for i := range counties {
		w.saved.places = append(w.saved.places, Place{County: fmt.Sprintf("Invented %d", i), State: "Idaho", Country: "US"})
	}
	return w
}

// service is a new process.
func (w *prod) service() *Service {
	with := func(maxCalls int) summary.Summarizer {
		return limited{w.claude, Share(w.own, w.shared, maxCalls), &w.now}
	}
	return NewService(w.tr, w.memory, NewWriter(with, quiet()), func() time.Time { return w.now })
}

func (w *prod) cover() (Report, error) { return w.service().Cover(context.Background(), w.saved) }

// used is how many requests were made today.
func (w *prod) used() int { return w.shared.Count(w.now.UTC().Format(time.DateOnly)) }

// newVideo has his next video come out.
func (w *prod) newVideo(at time.Time) {
	w.tr.earlier = append([]videoforecast.Video{w.tr.t.Video}, w.tr.earlier...)
	w.tr.t.Video = videoforecast.Video{ID: "aaaaaaaaaa2", PublishedAt: at}
}

// MEDI-989: on 2027-01-01 the last video's refused answers used up the day's requests before the new one came out.
func TestCover_ANewVideoIsWrittenThoughTheLastOneUsedItsShareOfTheDay(t *testing.T) {
	for name, opened := range map[string]int{"the job alone": 0, "opened pages too": 30} {
		t.Run(name, func(t *testing.T) {
			w := newProd(8, refusedAlone)
			for range 4 { // 12:05Z to 15:05Z
				if _, err := w.cover(); err != nil && !errors.Is(err, summary.ErrLimitReached) {
					t.Fatal(err)
				}
				for i := range opened {
					_, _ = w.service().Get(context.Background(), Place{County: fmt.Sprintf("Opened %d", i), State: "Idaho", Country: "US"})
				}
				w.now = w.now.Add(time.Hour)
			}
			if w.used() != MaxDailyCalls-8 {
				t.Errorf("the last video used %d requests, want all but the 8 the new one needs", w.used())
			}
			w.newVideo(time.Date(2027, 1, 1, 15, 59, 0, 0, time.UTC))
			w.text = good
			if r, err := w.cover(); err != nil || r != (Report{Written: 8}) {
				t.Errorf("the new video = %+v, %v; want all 8 counties written", r, err)
			}
			if w.used() != MaxDailyCalls {
				t.Errorf("%d requests, want %d", w.used(), MaxDailyCalls)
			}
		})
	}
}

// First tries for a video from an earlier day, and rewrites after CurrentFormat rises, leave as much as retries do.
func TestCover_FirstTriesAndRewritesOfAnEarlierVideoLeaveRequestsToo(t *testing.T) {
	for name, format := range map[string]int{"first tries": 0, "rewrites": CurrentFormat - 1} {
		t.Run(name, func(t *testing.T) {
			w := newProd(14, good)
			if format > 0 {
				for _, p := range w.saved.places {
					_ = w.Put(context.Background(), Summary{VideoID: w.tr.t.Video.ID, Place: p, Format: format, Content: Content{Takeaway: "Old."}})
				}
			}
			r, err := w.cover()
			if !errors.Is(err, summary.ErrLimitReached) || r != (Report{Written: 10, Skipped: 4}) || w.used() != 10 {
				t.Errorf("before the new video = %+v, %v, %d requests; want 14 of 24 left", r, err, w.used())
			}
			// At 15:00 in Denver the job has run for the last time that day.
			w.now = time.Date(2027, 1, 1, 21, 59, 0, 0, time.UTC)
			if r, _ := w.cover(); r.Written != 0 {
				t.Errorf("before the last run is over = %+v", r)
			}
			w.now = time.Date(2027, 1, 1, 22, 0, 0, 0, time.UTC)
			if r, err := w.cover(); err != nil || r != (Report{Written: 4, Stored: 10}) {
				t.Errorf("after it = %+v, %v", r, err)
			}
		})
	}
}

// The new UTC day starts in the evening in Denver, after that day's last run. Its own runs are still to come.
func TestLastRunPassed(t *testing.T) {
	for at, want := range map[string]bool{
		"2027-01-02T00:30:00Z": false, "2027-01-01T21:59:59Z": false, "2027-01-01T22:00:00Z": true, "2027-01-01T23:59:00Z": true,
		"2027-07-01T20:59:59Z": false, "2027-07-01T21:00:00Z": true,
	} {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := lastRunPassed(now); got != want {
			t.Errorf("lastRunPassed(%s) = %v", at, got)
		}
	}
}

func TestLastRunOver_IsTheHourAfterTheLastRunInTheJobsSchedule(t *testing.T) {
	raw, err := os.ReadFile("../../../../infra/prod/video-forecast.tf")
	if err != nil {
		t.Fatal(err)
	}
	schedule := regexp.MustCompile(`schedule\s+= "\d+ \d+-(\d+) \* \* \*"\s+time_zone\s+= "([^"]+)"`).FindSubmatch(raw)
	if schedule == nil {
		t.Fatal("no hourly schedule with a last hour: set lastRunOver by the new one")
	}
	if last, _ := strconv.Atoi(string(schedule[1])); last+1 != lastRunOver || string(schedule[2]) != zone {
		t.Errorf("the last run starts in hour %s in %s, and lastRunOver is %d in %s", schedule[1], schedule[2], lastRunOver, zone)
	}
}

// Medi's own area summaries need the rest of the shared 40, the email's above all.
func TestCover_LeavesRequestsForTheAreaSummaries(t *testing.T) {
	w := newProd(30, refusedAlone)
	w.now = w.tr.t.Video.PublishedAt.Add(time.Hour)
	for range 3 {
		_, _ = w.cover()
		w.now = w.now.Add(time.Hour)
	}
	if left := 40 - w.used(); left != 16 {
		t.Errorf("%d of the 40 left for area summaries, want 16", left)
	}
}

func TestGet_LeavesTheNewVideosRequestsToTheJob(t *testing.T) {
	ctx := context.Background()
	today := time.Date(2027, 1, 1, 15, 59, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		progress Progress
		used     int
		old      bool
		now      time.Time
		asks     bool
	}{
		"the job has not got to the new video":     {used: 0},
		"its first pass is not done":               {progress: Progress{Asks: 8, Waiting: 3}, used: MaxDailyCalls - 3},
		"its first pass is not done, one is spare": {progress: Progress{Asks: 8, Waiting: 3}, used: MaxDailyCalls - 4, asks: true},
		"its first pass is done":                   {progress: Progress{Asks: 8}, used: MaxDailyCalls - 1, asks: true},
		"the last video":                           {progress: Progress{Asks: 8}, used: MaxDailyCalls - 8, old: true},
		"the last video, one is spare":             {progress: Progress{Asks: 8}, used: MaxDailyCalls - 9, old: true, asks: true},
		"after the day's last run":                 {used: MaxDailyCalls - 1, now: time.Date(2027, 1, 1, 22, 0, 0, 0, time.UTC), asks: true},
		"the day's requests are used up":           {progress: Progress{Asks: 8}, used: MaxDailyCalls},
	} {
		t.Run(name, func(t *testing.T) {
			w := newProd(0, good)
			w.now = today.Add(time.Hour)
			if !tc.now.IsZero() {
				w.now = tc.now
			}
			if !tc.old {
				w.newVideo(today)
			}
			w.runs = map[string]Progress{w.tr.t.Video.ID: tc.progress}
			for range tc.used {
				_, _ = w.own.Take(ctx, "2027-01-01", 40)
			}
			got, err := w.service().Get(ctx, ouray)
			if got.Found() != tc.asks || w.calls > 1 || (w.calls == 1) != tc.asks || !tc.asks && !errors.Is(err, summary.ErrLimitReached) {
				t.Errorf("Get = %+v, %v, %d requests; want asked %v", got, err, w.calls, tc.asks)
			}
		})
	}
}

func TestCover_RecordsHowFarTheVideoIs(t *testing.T) {
	w := newProd(3, good)
	w.now = w.tr.t.Video.PublishedAt.Add(time.Hour)
	id := w.tr.t.Video.ID
	var during Progress
	w.answer = func(summary.Request) string {
		if w.calls == 1 {
			during = w.runs[id]
			return good
		}
		w.err = summary.ErrUnavailable
		return ""
	}
	if _, err := w.cover(); err == nil {
		t.Fatal("no error")
	}
	if want := (Progress{Asks: 3, Waiting: 3}); during != want {
		t.Errorf("at the first request = %+v, want %+v", during, want)
	}
	if want := (Progress{Asks: 3, Waiting: 2}); w.runs[id] != want {
		t.Errorf("after an outage = %+v, want %+v", w.runs[id], want)
	}
	w.answer, w.err = nil, nil
	// A point whose lookup fails still needs its request.
	w.saved.places, w.saved.missing = w.saved.places[:2], 1
	if _, err := w.cover(); err != nil || w.runs[id] != (Progress{Asks: 3, Waiting: 1}) {
		t.Errorf("with a failed lookup = %+v, %v", w.runs[id], err)
	}
	w.saved.missing = 0
	if _, err := w.cover(); err != nil || w.runs[id].Areas == "" || w.runs[id].Asks != 2 {
		t.Errorf("in the end = %+v, %v", w.runs[id], err)
	}
	// A mark from before ADR-0982 has no numbers, so the next run works them out once.
	w.runs[id] = Progress{Areas: w.runs[id].Areas}
	if r, err := w.cover(); err != nil || r.Unchanged || w.runs[id].Asks != 2 {
		t.Errorf("over an old mark = %+v, %v, %+v", r, err, w.runs[id])
	}
}

func TestCover_EveryCountyIsAskedOnceBeforeAnyIsAskedTwice(t *testing.T) {
	svc, c, _, _, _ := setup("")
	asked := counties(c, map[string]string{"Ouray County": refusedWithLines, "Summit County": good, "Pitkin County": refusedAlone, "Blaine County": good})
	saved := &savedAreas{print: "a", places: []Place{ouray, summit, pitkin, idaho}}
	if r, err := svc.Cover(context.Background(), saved); err != nil || r != (Report{Written: 3, Failed: 1}) {
		t.Errorf("Cover = %+v, %v", r, err)
	}
	if want := []string{"Ouray County", "Summit County", "Pitkin County", "Blaine County", "Ouray County", "Pitkin County"}; !slices.Equal(*asked, want) {
		t.Errorf("asked in the order %v, want %v", *asked, want)
	}
}

// What passed in a first answer is paid for, so it is kept when nothing more can be asked.
func TestCover_KeepsTheFirstAnswersLinesWhenItStops(t *testing.T) {
	for name, cause := range map[string]error{"an outage": summary.ErrUnavailable, "the limit": summary.ErrLimitReached} {
		t.Run(name, func(t *testing.T) {
			svc, c, m, _, _ := setup("")
			inTurn(c, refusedWithLines, refusedAlone, cause)
			r, err := svc.Cover(context.Background(), &savedAreas{print: "a", places: []Place{ouray, summit, pitkin, idaho}})
			if !errors.Is(err, cause) || r != (Report{Written: 1, Skipped: 3}) || c.calls != 3 {
				t.Errorf("Cover = %+v, %v, %d requests", r, err, c.calls)
			}
			if s := m.m[Key("aaaaaaaaaa1", ouray)]; s.Changed != "Slower than the day before." {
				t.Errorf("stored = %+v", s)
			}
		})
	}
}

func TestCover_OneRequestForTheCountiesOfARegion(t *testing.T) {
	ctx := context.Background()
	id := transcript().Video.ID
	both := &savedAreas{print: "a", places: []Place{ouray, mineral, ouray}}
	t.Run("the answer shows for each", func(t *testing.T) {
		svc, c, m, tr, _ := setup(good)
		if r, err := svc.Cover(ctx, both); err != nil || r != (Report{Written: 2}) || c.calls != 1 {
			t.Fatalf("Cover = %+v, %v, %d requests", r, err, c.calls)
		}
		for _, p := range both.places {
			if got, err := NewReader(tr, m).Get(ctx, p); err != nil || got.Takeaway != wanted().Takeaway || m.m[Key(id, p)].empty() {
				t.Errorf("%s: %+v, %v", p.County, got, err)
			}
		}
		if r, err := svc.Cover(ctx, both); err != nil || !r.Unchanged {
			t.Errorf("next = %+v, %v", r, err)
		}
	})
	t.Run("a county saved later takes the stored answer", func(t *testing.T) {
		svc, c, m, _, _ := setup(good)
		_, _ = svc.Cover(ctx, &savedAreas{print: "a", places: []Place{ouray}})
		if r, err := svc.Cover(ctx, &savedAreas{print: "b", places: []Place{ouray, mineral}}); err != nil || r != (Report{Written: 1, Stored: 1}) || c.calls != 1 {
			t.Errorf("Cover = %+v, %v, %d requests", r, err, c.calls)
		}
		if m.m[Key(id, mineral)].empty() {
			t.Error("nothing stored for the later county")
		}
	})
	t.Run("a refused answer counts for each, and so does not covered", func(t *testing.T) {
		svc, c, m, _, now := setup(refusedAlone)
		for range 3 {
			if _, err := svc.Cover(ctx, both); err != nil {
				t.Fatal(err)
			}
		}
		if a, b := m.m[Key(id, ouray)], m.m[Key(id, mineral)]; a.Failures != 2 || b.Failures != 2 || c.calls != 4 {
			t.Errorf("stored = %+v, %+v after %d requests; want 2 tries of 2 requests for both", a, b, c.calls)
		}
		// A county saved now isn't asked about before the region is due.
		three := &savedAreas{print: "b", places: []Place{ouray, mineral, sanJuan}}
		if r, err := svc.Cover(ctx, three); err != nil || r != (Report{Stored: 3}) || c.calls != 4 {
			t.Errorf("with a third county = %+v, %v, %d requests", r, err, c.calls)
		}
		*now, c.text = now.Add(retryWait), notCovered
		if r, err := svc.Cover(ctx, three); err != nil || r != (Report{Written: 3}) || c.calls != 5 {
			t.Errorf("3 hours later = %+v, %v, %d requests", r, err, c.calls)
		}
	})
	t.Run("a line that names one county is not for the other", func(t *testing.T) {
		svc, c, m, _, _ := setup(`{"covered": true, "takeaway": "Snow for the San Juans.", "changed": "Slower in Ouray County."}`)
		if r, err := svc.Cover(ctx, both); err != nil || r != (Report{Written: 2}) || c.calls != 1 {
			t.Fatalf("Cover = %+v, %v, %d requests", r, err, c.calls)
		}
		if a, b := m.m[Key(id, ouray)], m.m[Key(id, mineral)]; a.Changed == "" || b.Changed != "" || b.Takeaway == "" {
			t.Errorf("stored = %+v, %+v", a, b)
		}
	})
	t.Run("when every line names it, the other is asked about next run", func(t *testing.T) {
		svc, c, m, _, _ := setup("")
		asked := counties(c, map[string]string{"Ouray County": takeawayOnly("Snow for Ouray County."), "Mineral County": good})
		if r, err := svc.Cover(ctx, both); err != nil || r != (Report{Written: 1, Failed: 1}) {
			t.Fatalf("Cover = %+v, %v", r, err)
		}
		if s := m.m[Key(id, mineral)]; !s.empty() || s.Failures != 1 || !strings.Contains(s.Refusal, "names another county") {
			t.Errorf("stored = %+v", s)
		}
		if r, err := svc.Cover(ctx, both); err != nil || r != (Report{Written: 1, Stored: 1}) || !slices.Equal(*asked, []string{"Ouray County", "Mineral County"}) {
			t.Errorf("next = %+v, %v, asked %v", r, err, *asked)
		}
	})
	t.Run("counties with no region stay apart", func(t *testing.T) {
		svc, c, _, _, _ := setup(good)
		none := func(county string) Place { return Place{County: county, State: "Colorado", Country: "US"} }
		if r, err := svc.Cover(ctx, &savedAreas{places: []Place{none("Denver County"), none("Invented County")}}); err != nil || r != (Report{Written: 2}) || c.calls != 2 {
			t.Errorf("Cover = %+v, %v, %d requests", r, err, c.calls)
		}
	})
}

// others is the shared count as the daily email and the area pages take from it.
func (w *prod) others() summary.CallCounter {
	return ForOthers(w.shared, w.tr, w.memory, func() time.Time { return w.now }, quiet())
}

// spend has the area summaries take every request of the shared 40 they are given.
func (w *prod) spend() {
	for range 40 {
		_, _ = w.others().Take(context.Background(), w.now.UTC().Format(time.DateOnly), 40)
	}
}

// The area summaries spend the shared 40 too, before and after the job's work on the last video.
func TestCover_TheNewVideosPassIsKeptInTheSharedCountToo(t *testing.T) {
	for name, first := range map[string]bool{"area summaries after the last video's tries": false, "area summaries before them": true} {
		t.Run(name, func(t *testing.T) {
			w := newProd(8, refusedAlone)
			w.runs = map[string]Progress{w.tr.t.Video.ID: {Asks: 8}} // as its own day left it
			if first {
				w.spend()
			}
			for range 4 {
				_, _ = w.cover()
				w.now = w.now.Add(time.Hour)
			}
			w.spend()
			if w.used() != 32 {
				t.Fatalf("%d requests before the new video, want all but the 8 it needs", w.used())
			}
			w.newVideo(time.Date(2027, 1, 1, 15, 59, 0, 0, time.UTC))
			w.text = good
			if r, err := w.cover(); err != nil || r != (Report{Written: 8}) || w.used() != 40 {
				t.Errorf("the new video = %+v, %v, %d requests; want all 8 counties written", r, err, w.used())
			}
		})
	}
}

func TestForOthers_KeepsWhatTheNewVideoStillNeeds(t *testing.T) {
	morning, today := time.Date(2027, 1, 1, 12, 5, 0, 0, time.UTC), time.Date(2027, 1, 1, 15, 59, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		last, new Progress
		published bool // the new video is out
		now       time.Time
		broken    bool
		kept      int
	}{
		"before the new video, a pass":                  {last: Progress{Asks: 8}, kept: 8},
		"its first pass is not done":                    {last: Progress{Asks: 8}, published: true, new: Progress{Asks: 9, Waiting: 3}, kept: 3},
		"its first pass is done":                        {last: Progress{Asks: 8}, published: true, new: Progress{Asks: 9}},
		"not counted yet: as the one before":            {last: Progress{Asks: 8}, published: true, kept: 8},
		"more regions than the video's part":            {last: Progress{Asks: 30}, kept: MaxDailyCalls},
		"nothing counted":                               {},
		"after the day's last run":                      {last: Progress{Asks: 8}, now: time.Date(2027, 1, 1, 22, 0, 0, 0, time.UTC)},
		"no video for over a week":                      {last: Progress{Asks: 8}, now: morning.Add(MaxAge)},
		"a video that can't be read stops nothing else": {last: Progress{Asks: 8}, broken: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newProd(0, good)
			w.runs = map[string]Progress{w.tr.t.Video.ID: tc.last}
			if tc.published {
				w.newVideo(today)
				w.runs[w.tr.t.Video.ID] = tc.new
				w.now = today.Add(time.Hour)
			}
			if !tc.now.IsZero() {
				w.now = tc.now
			}
			if tc.broken {
				w.tr.err = errors.New("invented failure")
			}
			w.spend()
			if got := 40 - w.used(); got != tc.kept {
				t.Errorf("%d requests kept, want %d", got, tc.kept)
			}
		})
	}
}

// With more counties than a day's requests, the job's scheduled runs, 12:05Z to 21:05Z in winter, leave some out of a
// video. Those go first for the next one.
func TestCover_TheCountiesLeftOutOfAVideoGoFirstForTheNext(t *testing.T) {
	w := newProd(26, good)
	w.tr.t.Video.PublishedAt = time.Date(2027, 1, 1, 15, 59, 0, 0, time.UTC)
	day := func(d int) {
		for hour := 12; hour <= 21; hour++ {
			w.now = time.Date(2027, 1, d, hour, 5, 0, 0, time.UTC)
			if w.now.Before(w.tr.t.Video.PublishedAt) {
				continue
			}
			if _, err := w.cover(); err != nil && !errors.Is(err, summary.ErrLimitReached) {
				t.Fatal(err)
			}
		}
	}
	written := func(i int) bool { return !w.m[Key(w.tr.t.Video.ID, w.saved.places[i])].empty() }
	day(1)
	day(2)
	if !written(0) || written(24) || written(25) {
		t.Fatal("want the last two counties left out of the first video")
	}
	w.newVideo(time.Date(2027, 1, 3, 15, 59, 0, 0, time.UTC))
	day(3)
	if !written(24) || !written(25) || !written(0) || written(22) || written(23) {
		t.Error("want the two left out written first, and two others left out this time")
	}
}

// timed is a store that, like Firestore's, does nothing once its context has ended.
type timed struct{ *memory }

func (s timed) Put(ctx context.Context, v Summary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.memory.Put(ctx, v)
}

func (s timed) PutProgress(ctx context.Context, id string, p Progress) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.memory.PutProgress(ctx, id, p)
}

// A run that runs out of time still stores what its refused first answers paid for.
func TestCover_StoresTheFirstAnswersWhenTheRunRunsOutOfTime(t *testing.T) {
	// Ouray's and Summit's first answers are refused. The time runs out in the third request, Pitkin's first, or in the
	// fifth, Ouray's second.
	for name, tc := range map[string]struct{ during, waiting int }{"in the first requests": {3, 2}, "in a second request": {5, 0}} {
		t.Run(name, func(t *testing.T) {
			_, c, m, tr, now := setup("")
			svc := NewService(tr, timed{m}, NewWriter(always(c), quiet()), func() time.Time { return *now })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			answers := []string{refusedWithLines, refusedAlone, good, good}
			asked := 0
			c.answer = func(summary.Request) string {
				asked++
				if asked >= tc.during {
					cancel()
					c.err = context.Canceled
					return ""
				}
				return answers[asked-1]
			}
			saved := &savedAreas{print: "a", places: []Place{ouray, summit, pitkin, idaho}}
			if _, err := svc.Cover(ctx, saved); !errors.Is(err, context.Canceled) {
				t.Errorf("Cover = %v", err)
			}
			id := tr.t.Video.ID
			if s := m.m[Key(id, ouray)]; s.Changed != "Slower than the day before." {
				t.Errorf("the lines that passed = %+v", s)
			}
			if s := m.m[Key(id, summit)]; s.Failures != 1 || s.Refusal == "" {
				t.Errorf("the refused try = %+v", s)
			}
			if got := m.runs[id]; got.Waiting != tc.waiting {
				t.Errorf("progress = %+v, want %d waiting", got, tc.waiting)
			}
		})
	}
}
