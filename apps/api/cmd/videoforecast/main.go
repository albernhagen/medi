// Command videoforecast stores a transcript of Chris Tomer's newest "Mountain Weather Update" video
// (MEDI-420, ADR-0146). It finds the video with the YouTube Data API, asks Gemini for the transcript
// and the numbers shown on screen, and stores them in Firestore (videoTranscripts/{videoId}). Nobody
// sees them yet; MEDI-408 will.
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
// MEDI_APP_USERAGENT. Exit codes: 0 when stored, already stored, no matching video, the day's limit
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

	"medi/internal/config"
	"medi/internal/firestorerest"
	"medi/internal/providers/gemini"
	"medi/internal/providers/youtube"
	"medi/internal/videoforecast"
	"medi/internal/videoforecast/firestorevideos"
)

// timeout bounds one run. The Gemini request alone may take up to 5 minutes.
const timeout = 8 * time.Minute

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

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, open))
}

const usage = `usage: videoforecast -project <demo-<id> or the real project id>
needs MEDI_GEMINI_APIKEY (unset: off), MEDI_YOUTUBE_APIKEY and MEDI_APP_USERAGENT; a demo- project needs FIRESTORE_EMULATOR_HOST`

// run is the whole command; it returns the exit code. It checks every setting before it builds
// anything, so a bad command makes no request.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, openService func(settings) (refresher, error)) int {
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
	service, err := openService(s)
	if err != nil {
		fmt.Fprintf(stderr, "videoforecast: %v. Nothing was done.\n", err)
		return 2
	}
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()

	result, err := service.Refresh(ctx)
	if err != nil {
		attrs := []any{"video", result.Video.ID, "error", err}
		var status *videoforecast.StatusError
		if errors.As(err, &status) {
			attrs = append(attrs, "service", status.Service, "status", status.Status)
		}
		logger.Error("video transcript not stored; the last stored one stays", attrs...)
		fmt.Fprintf(stdout, "No transcript stored for %s: %v\n", describe(result.Video), err)
		return 1
	}
	if result.Outcome == videoforecast.LimitReached {
		// The newest video isn't stored, so earlier runs today used up the requests and failed.
		logger.Warn("video transcript not stored: today's Gemini requests are used up, so earlier runs today failed",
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
func open(s settings) (refresher, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return build(s, cfg, endpoints{})
}

// endpoints replaces the outside addresses in tests; empty means the real ones.
type endpoints struct {
	metadata  string
	firestore string
	youtube   string
	gemini    string
}

func build(s settings, cfg *config.Config, e endpoints) (refresher, error) {
	opts := firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore, BaseURL: e.firestore}
	if s.real {
		opts.EmulatorHost = ""
		opts.Tokens = firestorerest.NewMetadataTokens(nil, e.metadata, nil)
	}
	client, err := firestorerest.New(opts)
	if err != nil {
		return nil, err
	}
	transcriber, err := gemini.NewClient(s.logger, gemini.Options{
		APIKey: cfg.Gemini.APIKey, Model: cfg.Gemini.Model, UserAgent: cfg.App.UserAgent, BaseURL: e.gemini,
	})
	if err != nil {
		return nil, err
	}
	uploads := youtube.NewClient(cfg.YouTube.APIKey, cfg.App.UserAgent, e.youtube)
	return videoforecast.NewService(uploads, transcriber, firestorevideos.New(client), time.Now), nil
}
