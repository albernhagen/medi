// Command forecastcheck stores a daily record of what each weather model forecast for every saved area
// (MEDI-343, ADR-0167), in Firestore's forecastRecords. It reads only the forecasts Medi already saved
// (openMeteoAnswers) and calls nothing but Firestore. Running it again on the same day replaces the
// day's records. It ends by recording when it finished and whether it worked, for the owner's Admin page
// (jobRuns, MEDI-609); a failure there changes nothing else.
//
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 forecastcheck -project demo-medi
//
// A demo- project uses the Firestore emulator and needs FIRESTORE_EMULATOR_HOST. Any other project is
// the real one, as the Cloud Run job runs it (`/app/forecastcheck -project <id>`): Google's Firestore
// with the service account's token from the metadata server; it refuses an emulator setting.
//
// Exit codes: 0 when every point was recorded or had no saved forecast; 1 when a point failed or the run
// stopped early; 2 for a bad setting.
package main

import (
	"context"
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
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/providers/openmeteo/firestoreanswers"
)

// timeout bounds one run, inside the job's 5 minutes (infra/prod/forecastcheck.tf).
const timeout = 4 * time.Minute

const usage = "usage: forecastcheck -project <demo-<id> or the real project id>; a demo- project needs FIRESTORE_EMULATOR_HOST"

// projectID is the form of a Google Cloud project ID.
var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, firestorerest.New))
}

// run is the whole command; it returns the exit code. connect is firestorerest.New but in tests.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, connect func(firestorerest.Options) (*firestorerest.Client, error)) int {
	flags := flag.NewFlagSet("forecastcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase project: demo-<id> on the emulator, or the real one (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	opts, problem := options(*project, strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")))
	if problem != "" {
		fmt.Fprintf(stderr, "forecastcheck: %s. Nothing was done.\n%s\n", problem, usage)
		return 2
	}
	client, err := connect(opts)
	if err != nil {
		fmt.Fprintf(stderr, "forecastcheck: %v. Nothing was done.\n", err)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()

	service := forecastcheck.NewService(firestoreareas.New(client), firestoreanswers.New(client),
		firestorerecords.New(client, time.Now), logger, time.Now)
	report, err := service.Run(ctx)
	if err != nil {
		logger.Error("forecast records: the run stopped early", "error", err)
	}
	fmt.Fprintf(stdout, "Forecast records: %d points, %d written, %d kept, %d with no saved forecast, %d failed.\n",
		report.Points, report.Written, report.Kept, report.NoAnswer, report.Failed)
	worked := err == nil && report.Failed == 0
	adminstatus.RecordFinish(ctx, firestorestatus.NewRuns(client), adminstatus.ForecastCheck,
		adminstatus.Run{FinishedAt: time.Now(), Worked: worked}, logger)
	if !worked {
		return 1
	}
	return 0
}

// options picks the emulator for a demo- project and Google's Firestore for any other, or says what is
// wrong with the settings.
func options(project, emulator string) (opts firestorerest.Options, problem string) {
	demo := strings.HasPrefix(project, "demo-")
	switch {
	case project == "":
		return opts, "-project is required"
	case demo && emulator == "":
		return opts, "set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) for a demo- project"
	case !demo && emulator != "":
		return opts, "FIRESTORE_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project"
	case !projectID.MatchString(project):
		return opts, "-project is neither a demo- project nor a Google Cloud project ID"
	}
	opts = firestorerest.Options{ProjectID: project, EmulatorHost: emulator}
	if !demo {
		opts.Tokens = firestorerest.NewMetadataTokens(nil, "", nil)
	}
	return opts, ""
}
