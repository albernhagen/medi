// Package adminstatus is the state of Medi's daily jobs and daily caps, for the owner's Admin page
// (MEDI-609, ADR-0258): when each job last finished and whether it worked, and how much of each cap
// today has used. It also carries the spots the owner may add to the official places (MEDI-848,
// internal/placecandidates), and how far the summaries of Chris Tomer's newest video are (MEDI-907,
// internal/videosummary).
//
// It only reads records other parts of Medi write. It takes nothing from any cap and calls no data
// source. Each line is read on its own, so one failed read makes only that line unknown.
package adminstatus

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"medi/internal/placecandidates"
	"medi/internal/videosummary"
)

// Job is one daily job. Its value is also the ID of the job's record.
type Job string

const (
	// MorningEmail is cmd/digest.
	MorningEmail Job = "morning_email"
	// ForecastCheck is cmd/forecastcheck.
	ForecastCheck Job = "forecast_check"
	// TomerVideo is cmd/videoforecast.
	TomerVideo Job = "tomer_video"
)

// Jobs are the jobs the page lists, in its order.
var Jobs = []Job{MorningEmail, ForecastCheck, TomerVideo}

const (
	// LateAfter is how long after its last finish a job is late: a day and two hours to spare.
	LateAfter = 26 * time.Hour
	// ReadTimeout bounds every read of one Read, which run at the same time.
	ReadTimeout = 5 * time.Second
	// RecordTimeout bounds the one write a job makes when it ends. Each job stops itself at least 30
	// seconds before Cloud Run would, so there is always room for it.
	RecordTimeout = 5 * time.Second
)

// Run is how a job's last run ended. It holds no error text, person or place.
type Run struct {
	FinishedAt time.Time
	Worked     bool
}

// RunRecorder keeps each job's last run.
type RunRecorder interface {
	// Record replaces the job's last run.
	Record(ctx context.Context, job Job, run Run) error
}

// RunReader reads each job's last run.
type RunReader interface {
	// Last returns the job's last run, or nil when none is recorded yet.
	Last(ctx context.Context, job Job) (*Run, error)
}

// Counter reads one daily count.
type Counter interface {
	// Count returns what is counted on day (YYYY-MM-DD, UTC): 0 when nothing is yet.
	Count(ctx context.Context, day string) (int, error)
}

// CapName is one daily cap on the page.
type CapName string

const (
	// OpenMeteoSite is the API's own Open-Meteo calls.
	OpenMeteoSite CapName = "open_meteo_site"
	// OpenMeteoEmail is the morning email's Open-Meteo calls.
	OpenMeteoEmail CapName = "open_meteo_email"
	// Claude is every Claude request.
	Claude CapName = "claude"
	// WelcomeEmails are the emails to newly invited people.
	WelcomeEmails CapName = "welcome_emails"
)

// CandidateLister lists the spots two or more users saved as custom places.
type CandidateLister interface {
	// List returns the candidates, never nil without an error.
	List(ctx context.Context) ([]placecandidates.Candidate, error)
}

// VideoReader reads how many counties have a summary of Chris Tomer's newest video.
type VideoReader func(ctx context.Context) (videosummary.Coverage, error)

// Cap is one daily cap and where its use is counted.
type Cap struct {
	Name  CapName
	Limit int
	// Cost is what one more use takes from the cap; 0 means 1. The cap is reached when that no longer
	// fits, because Medi refuses it from then on: an Open-Meteo forecast takes 8, so its count stops a
	// little under the limit.
	Cost    int
	Counter Counter
}

// JobState is what the page says of a job.
type JobState string

const (
	// Worked means the last run did what it should.
	Worked JobState = "worked"
	// Failed means the last run ended with a failure.
	Failed JobState = "failed"
	// NoRecord means no run is recorded yet, which is not a failure.
	NoRecord JobState = "no_record"
	// Unknown means the record could not be read.
	Unknown JobState = "unknown"
)

// JobStatus is one job's line.
type JobStatus struct {
	Job   Job
	State JobState
	// FinishedAt is when the last run ended; zero unless State is Worked or Failed.
	FinishedAt time.Time
	// Late is true when that is more than LateAfter ago.
	Late bool
}

// CapStatus is one cap's line.
type CapStatus struct {
	Name  CapName
	Limit int
	// Known is false when the count could not be read; Used and Reached then say nothing.
	Known   bool
	Used    int
	Reached bool
}

// Status is everything the page shows.
type Status struct {
	Jobs []JobStatus
	Caps []CapStatus
	// DayEndsAt is the next midnight UTC, when every count starts again at 0.
	DayEndsAt time.Time
	// Candidates are the candidate official places, set only by ReadForPage. Nil when they were not
	// asked for or could not be read; empty when there are none.
	Candidates []placecandidates.Candidate
	// Video is how far the newest video's summaries are, set only by ReadForPage. Nil when it was not asked for or
	// could not be read.
	Video *videosummary.Coverage
}

// Service reads the status.
type Service struct {
	runs       RunReader
	caps       []Cap
	candidates CandidateLister
	video      VideoReader
	now        func() time.Time
	logger     *slog.Logger
}

// NewService returns a Service over the jobs' records, these caps, the candidate places and the newest video's
// summaries.
func NewService(runs RunReader, caps []Cap, candidates CandidateLister, video VideoReader, now func() time.Time, logger *slog.Logger) *Service {
	return &Service{runs: runs, caps: caps, candidates: candidates, video: video, now: now, logger: logger}
}

// Read reads every job and cap line at the same time. A line whose read fails is logged and comes back
// unknown; the rest stand. It reads nothing about any user.
func (s *Service) Read(ctx context.Context) Status {
	return s.read(ctx, false)
}

// ReadForPage is Read with the candidate places and the newest video's summaries, read at the same time.
func (s *Service) ReadForPage(ctx context.Context) Status {
	return s.read(ctx, true)
}

func (s *Service) read(ctx context.Context, forPage bool) Status {
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	now := s.now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := Status{Jobs: make([]JobStatus, len(Jobs)), Caps: make([]CapStatus, len(s.caps)), DayEndsAt: day.AddDate(0, 0, 1)}
	var reads sync.WaitGroup
	for i, job := range Jobs {
		reads.Go(func() { out.Jobs[i] = s.jobLine(ctx, job, now) })
	}
	for i, c := range s.caps {
		reads.Go(func() { out.Caps[i] = s.capLine(ctx, c, day.Format(time.DateOnly)) })
	}
	if forPage {
		reads.Go(func() { out.Candidates = s.listCandidates(ctx) })
		reads.Go(func() { out.Video = s.videoCoverage(ctx) })
	}
	reads.Wait()
	return out
}

func (s *Service) listCandidates(ctx context.Context) []placecandidates.Candidate {
	list, err := s.candidates.List(ctx)
	if err != nil {
		s.logger.Warn("admin status: the candidate places could not be read", "error", err)
		return nil
	}
	return list
}

func (s *Service) videoCoverage(ctx context.Context) *videosummary.Coverage {
	got, err := s.video(ctx)
	if err != nil {
		s.logger.Warn("admin status: the newest video's summaries could not be read", "error", err)
		return nil
	}
	return &got
}

func (s *Service) jobLine(ctx context.Context, job Job, now time.Time) JobStatus {
	run, err := s.runs.Last(ctx, job)
	switch {
	case err != nil:
		s.logger.Warn("admin status: a job's last run could not be read", "job", string(job), "error", err)
		return JobStatus{Job: job, State: Unknown}
	case run == nil:
		return JobStatus{Job: job, State: NoRecord}
	}
	state := Failed
	if run.Worked {
		state = Worked
	}
	return JobStatus{Job: job, State: state, FinishedAt: run.FinishedAt, Late: now.Sub(run.FinishedAt) > LateAfter}
}

func (s *Service) capLine(ctx context.Context, c Cap, day string) CapStatus {
	used, err := c.Counter.Count(ctx, day)
	if err != nil {
		s.logger.Warn("admin status: a day's count could not be read", "cap", string(c.Name), "error", err)
		return CapStatus{Name: c.Name, Limit: c.Limit}
	}
	return CapStatus{Name: c.Name, Limit: c.Limit, Known: true, Used: used, Reached: used+max(c.Cost, 1) > c.Limit}
}

// RecordFinish records how a job's run ended, as the last thing the job does. A record that can't be
// written is logged and nothing else: the job's own result never depends on it. A run that was stopped
// or ran out of time still records its end, so the write does not use ctx's own end.
func RecordFinish(ctx context.Context, runs RunRecorder, job Job, run Run, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RecordTimeout)
	defer cancel()
	if err := runs.Record(ctx, job, run); err != nil {
		logger.Warn("the Admin page's record of this run was not written; the run's own result stands", "job", string(job), "error", err)
	}
}
