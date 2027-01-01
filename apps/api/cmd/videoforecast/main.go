// Command videoforecast stores a transcript of Chris Tomer's newest "Mountain Weather Update" video
// (MEDI-420, ADR-0146). It finds the video with the YouTube Data API, asks Gemini for the transcript
// and stores it in Firestore (videoTranscripts/{videoId}). Then it has Claude summarize the newest video
// for each county with a saved area (videoSummaries/, MEDI-408, ADR-0189), for the forecast page and the
// daily email. Without MEDI_ANTHROPIC_APIKEY it skips the summaries. It ends by recording when it finished
// and whether it worked (jobRuns, MEDI-609), for the owner's Admin page.
//
// It is safe to run many times a day: it stops before any Gemini request when the newest video is
// already stored, and it sends at most 3 Gemini requests a UTC day in all, counted in Firestore
// (geminiCalls/{YYYY-MM-DD}). An error or a cut-off answer stores nothing, so the last stored
// transcript stays.
//
//	MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 MEDI_GEMINI_APIKEY=... MEDI_YOUTUBE_APIKEY=... \
//	videoforecast -project demo-medi
//
// A demo- project uses the Firestore emulator and needs FIRESTORE_EMULATOR_HOST. Any other project is
// the real one, as a Cloud Run job runs it (`/app/videoforecast -project <id>`): Google's Firestore
// with the service account's token from the metadata server; it refuses an emulator setting.
//
// Settings: MEDI_GEMINI_APIKEY (unset: the feature is off, and the command logs that and exits 0),
// MEDI_GEMINI_MODEL (default gemini-3.8-flash), MEDI_YOUTUBE_APIKEY (required with the Gemini key) and
// MEDI_APP_USERAGENT; for the summaries, MEDI_ANTHROPIC_APIKEY, MEDI_ANTHROPIC_MODEL and
// MEDI_ANTHROPIC_DAILYCAP. Exit codes: 0 when stored, already stored, no matching video, a day's limit
// reached or off; 1 when a step failed; 2 for a bad setting, named but never printed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"medi/internal/adminstatus"
	"medi/internal/adminstatus/firestorestatus"
	"medi/internal/areas/firestoreareas"
	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/providers/anthropic"
	"medi/internal/providers/gemini"
	"medi/internal/providers/openstreetmap"
	"medi/internal/providers/youtube"
	"medi/internal/summary"
	"medi/internal/summary/firestorecalls"
	"medi/internal/videoforecast"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
)

// timeout bounds one run, inside the job's own 10 minutes. The Gemini request alone may take up to 5
// minutes; summaries there is no time for are written by the next run.
const timeout = 9*time.Minute + 30*time.Second

// projectID is the form of a Google Cloud project ID.
var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// settings is what the command was told, after its checks.
type settings struct {
	project   string
	real      bool
	firestore string // FIRESTORE_EMULATOR_HOST; demo- only
	logger    *slog.Logger
}

// refresher is what the command needs from videoforecast.Service.
type refresher interface {
	Refresh(ctx context.Context) (videoforecast.Result, error)
}

// tasks are the command's two steps, and the record of how they ended.
type tasks struct {
	transcripts refresher
	// summaries writes the newest video's missing summaries. Nil without a Claude key.
	summaries func(ctx context.Context) (videosummary.Report, error)
	// record keeps whether the run worked, for the owner's Admin page (MEDI-609). Nil in some tests.
	record func(ctx context.Context, worked bool)
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, open))
}

const usage = `usage: videoforecast -project <demo-<id> or the real project id>
needs MEDI_GEMINI_APIKEY (unset: off), MEDI_YOUTUBE_APIKEY and MEDI_APP_USERAGENT; a demo- project needs FIRESTORE_EMULATOR_HOST`

// run is the whole command; it returns the exit code. It checks every setting before it builds
// anything, so a bad command makes no request.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, openTasks func(settings) (tasks, error)) int {
	flags := flag.NewFlagSet("videoforecast", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase project: demo-<id> on the emulator, or the real one (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if strings.TrimSpace(getenv("MEDI_GEMINI_APIKEY")) == "" {
		logger.Info("Chris Tomer video transcripts are off: MEDI_GEMINI_APIKEY is not set")
		fmt.Fprintln(stdout, "Video transcripts are off: MEDI_GEMINI_APIKEY is not set. Nothing was done.")
		return 0
	}
	s := settings{
		project:   strings.TrimSpace(*project),
		firestore: strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")),
		logger:    logger,
	}
	s.real = s.project != "" && !strings.HasPrefix(s.project, "demo-")
	if problem := settingsProblem(s, getenv); problem != "" {
		fmt.Fprintf(stderr, "videoforecast: %s. Nothing was done.\n", problem)
		if s.project == "" {
			fmt.Fprintln(stderr, usage)
		}
		return 2
	}
	work, err := openTasks(s)
	if err != nil {
		fmt.Fprintf(stderr, "videoforecast: %v. Nothing was done.\n", err)
		return 2
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()

	code, worked := perform(ctx, work, logger, stdout)
	if work.record != nil {
		work.record(ctx, worked)
	}
	return code
}

// perform runs both steps. It returns the exit code and whether the run worked, for the Admin page. The
// two differ only when the day's Gemini requests are used up: that exits 0, so it sends no second alert,
// but the newest video is still not stored.
func perform(ctx context.Context, work tasks, logger *slog.Logger, stdout io.Writer) (code int, worked bool) {
	result, err := work.transcripts.Refresh(ctx)
	if err != nil {
		attrs := []any{"video", result.Video.ID, "error", err}
		var status *videoforecast.StatusError
		if errors.As(err, &status) {
			attrs = append(attrs, "service", status.Service, "status", status.Status)
		}
		logger.Error("video transcript not stored; the last stored one stays", attrs...)
		fmt.Fprintf(stdout, "No transcript stored for %s: %v\n", describe(result.Video), err)
		// The last stored video may still lack summaries, and those need no transcript step.
		summarize(ctx, work, logger, stdout)
		return 1, false
	}
	if result.Outcome == videoforecast.LimitReached {
		// The newest video isn't stored. Most likely earlier runs today used up the requests and failed.
		logger.Warn("video transcript not stored: today's Gemini requests are used up; earlier runs today may have failed",
			"video", result.Video.ID, "limit", videoforecast.MaxAttemptsPerDay)
	} else {
		logger.Info("video transcript run", "outcome", string(result.Outcome), "video", result.Video.ID)
	}
	switch result.Outcome {
	case videoforecast.Stored:
		fmt.Fprintf(stdout, "Stored the transcript of %s.\n", describe(result.Video))
	case videoforecast.AlreadyStored:
		fmt.Fprintf(stdout, "The newest video, %s, is already stored. No Gemini request was made.\n", describe(result.Video))
	case videoforecast.NoVideo:
		fmt.Fprintf(stdout, "None of the channel's %d newest uploads is a Mountain Weather Update.\n", videoforecast.UploadsToRead)
	case videoforecast.LimitReached:
		fmt.Fprintf(stdout, "Not stored: today's %d Gemini requests are used up; %s is tried again tomorrow (UTC).\n", videoforecast.MaxAttemptsPerDay, describe(result.Video))
	}
	code = summarize(ctx, work, logger, stdout)
	return code, code == 0 && result.Outcome != videoforecast.LimitReached
}

// summarize runs the summary step and returns the exit code. The transcript stays stored whatever happens.
func summarize(ctx context.Context, work tasks, logger *slog.Logger, stdout io.Writer) int {
	if work.summaries == nil {
		logger.Info("video summaries are off: MEDI_ANTHROPIC_APIKEY is not set")
		return 0
	}
	report, err := work.summaries(ctx)
	attrs := []any{"written", report.Written, "already_stored", report.Stored, "unusable", report.Failed, "left", report.Skipped, "unchanged", report.Unchanged}
	switch {
	case errors.Is(err, summary.ErrLimitReached):
		logger.Warn("video summaries stopped: a limit on Claude requests was reached", append(attrs, "error", err)...)
	case err != nil:
		logger.Error("video summaries stopped; the next run writes the rest", append(attrs, "error", err)...)
		fmt.Fprintf(stdout, "Wrote %d video summaries, then stopped: %v\n", report.Written, err)
		return 1
	default:
		logger.Info("video summaries run", attrs...)
	}
	fmt.Fprintf(stdout, "Video summaries: %d written, %d already stored, %d answers not usable, %d left for the next run.\n",
		report.Written, report.Stored, report.Failed, report.Skipped)
	return 0
}

func describe(v videoforecast.Video) string {
	if v.ID == "" {
		return "the newest video"
	}
	return fmt.Sprintf("%q (%s, published %s)", v.Title, v.ID, v.PublishedAt.Format(time.RFC3339))
}

// settingsProblem returns what is wrong with the settings, naming the setting but never its value,
// or "".
func settingsProblem(s settings, getenv func(string) string) string {
	switch {
	case s.project == "":
		return "-project is required"
	case !s.real && s.firestore == "":
		return "set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) for a demo- project"
	case s.real && !projectID.MatchString(s.project):
		return "-project is neither a demo- project nor a Google Cloud project ID"
	case s.real && s.firestore != "":
		return "FIRESTORE_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project"
	case strings.TrimSpace(getenv("MEDI_YOUTUBE_APIKEY")) == "":
		return "set MEDI_YOUTUBE_APIKEY, a Google Cloud API key for the YouTube Data API; the Gemini key does not work there"
	case strings.TrimSpace(getenv("MEDI_APP_USERAGENT")) == "":
		return "set MEDI_APP_USERAGENT, the User-Agent for outside calls (a contact URL, never a personal email)"
	}
	return ""
}

// open builds the service from the shared settings (config.Load checks them) and the project's mode.
func open(s settings) (tasks, error) {
	cfg, err := config.Load()
	if err != nil {
		return tasks{}, err
	}
	return build(s, cfg, endpoints{})
}

// endpoints replaces the outside addresses in tests; empty means the real ones.
type endpoints struct {
	metadata  string
	firestore string
	youtube   string
	gemini    string
	claude    string
}

func build(s settings, cfg *config.Config, e endpoints) (tasks, error) {
	opts := firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore, BaseURL: e.firestore}
	if s.real {
		opts.EmulatorHost = ""
		opts.Tokens = firestorerest.NewMetadataTokens(nil, e.metadata, nil)
	}
	client, err := firestorerest.New(opts)
	if err != nil {
		return tasks{}, err
	}
	transcriber, err := gemini.NewClient(s.logger, gemini.Options{
		APIKey: cfg.Gemini.APIKey, Model: cfg.Gemini.Model, UserAgent: cfg.App.UserAgent, BaseURL: e.gemini,
	})
	if err != nil {
		return tasks{}, err
	}
	uploads := youtube.NewClient(cfg.YouTube.APIKey, cfg.App.UserAgent, e.youtube)
	videos := firestorevideos.New(client)
	work := tasks{
		transcripts: videoforecast.NewService(uploads, transcriber, videos, time.Now),
		record: func(ctx context.Context, worked bool) {
			adminstatus.RecordFinish(ctx, firestorestatus.NewRuns(client), adminstatus.TomerVideo,
				adminstatus.Run{FinishedAt: time.Now(), Worked: worked}, s.logger)
		},
	}
	claudeWith := func(maxCalls int) *anthropic.Client {
		return anthropic.NewClient(s.logger, anthropic.Options{
			APIKey: cfg.Anthropic.APIKey, Model: cfg.Anthropic.Model, DailyCap: cfg.Anthropic.DailyCap,
			Counter: summary.CallShare{
				Own:    firestorecalls.NewIn(client, firestorevideosummaries.CallCollection),
				Shared: firestorecalls.New(client),
				Max:    maxCalls,
			},
			UserAgent: cfg.App.UserAgent, BaseURL: e.claude,
		})
	}
	if claude := claudeWith(videosummary.MaxDailyCalls); claude.Configured() {
		// The client logs the point of a failed lookup, so it gets no logger: savedPlaces logs the reason.
		places := openstreetmap.NewClient(slog.New(slog.DiscardHandler), cfg.App.UserAgent)
		saved := &savedPlaces{areas: firestoreareas.New(client), lookup: places.Lookup,
			pause: lookupPause, logger: s.logger}
		service := videosummary.NewService(videos, firestorevideosummaries.New(client), videosummary.NewWriter(claude, s.logger), time.Now)
		// Both count in the same daily count; this one stops at a lower number.
		service.RetryLateWith(videosummary.NewWriter(claudeWith(videosummary.MaxLateRetryCalls), s.logger))
		work.summaries = func(ctx context.Context) (videosummary.Report, error) {
			return service.Cover(ctx, saved)
		}
	}
	return work, nil
}
