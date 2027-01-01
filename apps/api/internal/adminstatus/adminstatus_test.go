package adminstatus

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/placecandidates"
	"medi/internal/videosummary"
)

var now = time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)

type fakeRuns struct {
	runs map[Job]*Run
	errs map[Job]error
}

func (f fakeRuns) Last(_ context.Context, job Job) (*Run, error) { return f.runs[job], f.errs[job] }

type fakeCounter struct {
	count int
	err   error
	days  *[]string
}

func (f fakeCounter) Count(_ context.Context, day string) (int, error) {
	if f.days != nil {
		*f.days = append(*f.days, day)
	}
	return f.count, f.err
}

func read(runs RunReader, caps ...Cap) Status {
	return NewService(runs, caps, nil, nil, func() time.Time { return now }, slog.New(slog.DiscardHandler)).Read(context.Background())
}

type fakeCandidates struct {
	list []placecandidates.Candidate
	err  error
}

func (f fakeCandidates) List(context.Context) ([]placecandidates.Candidate, error) {
	return f.list, f.err
}

func TestReadForPage_GivenAListOrAFailure_ThenTheOtherLinesStand(t *testing.T) {
	one := []placecandidates.Candidate{{Name: "Bowl", Users: 2}}
	for name, tc := range map[string]struct {
		candidates fakeCandidates
		want       []placecandidates.Candidate
	}{
		"one row":         {fakeCandidates{list: one}, one},
		"none":            {fakeCandidates{list: []placecandidates.Candidate{}}, []placecandidates.Candidate{}},
		"the read failed": {fakeCandidates{err: errors.New("down")}, nil},
	} {
		s := NewService(fakeRuns{}, []Cap{{Name: Claude, Limit: 40, Counter: fakeCounter{count: 2}}}, tc.candidates, noVideo,
			func() time.Time { return now }, slog.New(slog.DiscardHandler))
		got := s.ReadForPage(context.Background())
		if !reflect.DeepEqual(got.Candidates, tc.want) || len(got.Jobs) != 3 || !got.Caps[0].Known {
			t.Errorf("%s: status = %+v, want candidates %#v", name, got, tc.want)
		}
		// Claude's tool calls Read, which asks for no user's data.
		if plain := s.Read(context.Background()); plain.Candidates != nil {
			t.Errorf("%s: Read answered candidates %+v", name, plain.Candidates)
		}
	}
}

func noVideo(context.Context) (videosummary.Coverage, error) { return videosummary.Coverage{}, nil }

func TestReadForPage_GivenTheNewestVideosSummariesOrAFailure_ThenTheyShowAndTheOtherLinesStand(t *testing.T) {
	stored := videosummary.Coverage{PublishedAt: now, Written: 3, Refused: map[string]int{"takeaway: no words": 1}}
	for name, tc := range map[string]struct {
		err  error
		want *videosummary.Coverage
	}{"read": {want: &stored}, "the read failed": {err: errors.New("down")}} {
		s := NewService(fakeRuns{}, nil, fakeCandidates{}, func(context.Context) (videosummary.Coverage, error) { return stored, tc.err },
			func() time.Time { return now }, slog.New(slog.DiscardHandler))
		if got := s.ReadForPage(context.Background()); !reflect.DeepEqual(got.Video, tc.want) || len(got.Jobs) != 3 {
			t.Errorf("%s: status = %+v, want %+v", name, got, tc.want)
		}
		if plain := s.Read(context.Background()); plain.Video != nil {
			t.Errorf("%s: Read answered %+v", name, plain.Video)
		}
	}
}

func TestRead_GivenEachKindOfLastRun_ThenSaysHowItEndedAndWhetherItIsLate(t *testing.T) {
	ago := func(d time.Duration, worked bool) *Run { return &Run{FinishedAt: now.Add(-d), Worked: worked} }
	for name, tc := range map[string]struct {
		run   *Run
		err   error
		state JobState
		late  bool
	}{
		"worked today":             {run: ago(3*time.Hour, true), state: Worked},
		"failed today":             {run: ago(3*time.Hour, false), state: Failed},
		"exactly 26 hours ago":     {run: ago(26*time.Hour, true), state: Worked},
		"over 26 hours ago":        {run: ago(26*time.Hour+time.Second, true), state: Worked, late: true},
		"failed over 26 hours ago": {run: ago(27*time.Hour, false), state: Failed, late: true},
		"no record":                {state: NoRecord},
		"the read failed":          {err: errors.New("firestore answered 503"), state: Unknown},
	} {
		t.Run(name, func(t *testing.T) {
			got := read(fakeRuns{runs: map[Job]*Run{MorningEmail: tc.run}, errs: map[Job]error{MorningEmail: tc.err}}).Jobs
			want := JobStatus{Job: MorningEmail, State: tc.state, Late: tc.late}
			if tc.run != nil {
				want.FinishedAt = tc.run.FinishedAt
			}
			if len(got) != 3 || got[0] != want {
				t.Errorf("jobs = %+v, want %+v first", got, want)
			}
			// The other two lines stand whatever this one is.
			if got[1] != (JobStatus{Job: ForecastCheck, State: NoRecord}) || got[2] != (JobStatus{Job: TomerVideo, State: NoRecord}) {
				t.Errorf("other jobs = %+v", got[1:])
			}
		})
	}
}

func TestRead_GivenADaysCount_ThenSaysTheUseAndWhetherTheCapIsReached(t *testing.T) {
	for name, tc := range map[string]struct {
		limit, cost, used int
		reached           bool
	}{
		"nothing yet":                 {limit: 40},
		"one left":                    {limit: 40, used: 39},
		"at the cap":                  {limit: 40, used: 40, reached: true},
		"over a cap that was lowered": {limit: 20, used: 30, reached: true},
		"room for one more forecast":  {limit: 8000, cost: 8, used: 7992},
		"no room for a forecast":      {limit: 8000, cost: 8, used: 7993, reached: true},
	} {
		t.Run(name, func(t *testing.T) {
			var days []string
			got := read(fakeRuns{}, Cap{Name: Claude, Limit: tc.limit, Cost: tc.cost, Counter: fakeCounter{count: tc.used, days: &days}})
			if want := (CapStatus{Name: Claude, Limit: tc.limit, Known: true, Used: tc.used, Reached: tc.reached}); got.Caps[0] != want {
				t.Errorf("cap = %+v, want %+v", got.Caps[0], want)
			}
			if len(days) != 1 || days[0] != "2026-12-31" || !got.DayEndsAt.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("days read %v, day ends %v", days, got.DayEndsAt)
			}
		})
	}
}

func TestRead_GivenOneCountFails_ThenOnlyThatLineIsUnknown(t *testing.T) {
	got := read(fakeRuns{}, Cap{Name: Claude, Limit: 40, Counter: fakeCounter{err: errors.New("down")}},
		Cap{Name: WelcomeEmails, Limit: 20, Counter: fakeCounter{count: 2}}).Caps
	if got[0] != (CapStatus{Name: Claude, Limit: 40}) || got[1] != (CapStatus{Name: WelcomeEmails, Limit: 20, Known: true, Used: 2}) {
		t.Errorf("caps = %+v", got)
	}
}

type fakeRecorder struct {
	err  error
	job  Job
	run  Run
	done error // ctx's own error at the write
	till bool  // ctx had a deadline
}

func (f *fakeRecorder) Record(ctx context.Context, job Job, run Run) error {
	f.job, f.run, f.done = job, run, ctx.Err()
	_, f.till = ctx.Deadline()
	return f.err
}

func TestRecordFinish_GivenAStoppedRun_ThenStillWritesWithItsOwnTimeLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := &fakeRecorder{}
	RecordFinish(ctx, r, TomerVideo, Run{FinishedAt: now, Worked: true}, slog.New(slog.DiscardHandler))
	if r.job != TomerVideo || r.run != (Run{FinishedAt: now, Worked: true}) || r.done != nil || !r.till {
		t.Errorf("recorded %+v", r)
	}
}

func TestRecordFinish_GivenTheWriteFails_ThenOnlyLogsIt(t *testing.T) {
	var logs bytes.Buffer
	RecordFinish(context.Background(), &fakeRecorder{err: errors.New("firestore answered 503")}, MorningEmail, Run{}, slog.New(slog.NewTextHandler(&logs, nil)))
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), "job=morning_email") {
		t.Errorf("logs = %q", logs.String())
	}
}
