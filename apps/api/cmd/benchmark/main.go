// Command benchmark records what every weather model and ensemble forecast for a few fixed places (MEDI-367,
// ADR-0237), once a day and for good, in Firestore's forecastRecords. config.yaml lists the places. Each one
// costs one Open-Meteo forecast call, one upper-air call and one ensemble call, counted in a daily total in
// Firestore; a fresh saved answer is reused instead. Running it again on the same day fetches and writes
// nothing for a place that already has its record.
//
//	MEDI_APP_ENVIRONMENT=local FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 benchmark -project demo-medi
//
// A demo- project uses the Firestore emulator and needs FIRESTORE_EMULATOR_HOST. Any other project is
// the real one, for a Cloud Run job (`/app/benchmark -project <id>`): Google's Firestore with the service
// account's token from the metadata server; it refuses an emulator setting. It needs MEDI_APP_USERAGENT.
//
// Exit codes: 0 when every place has today's whole record; 1 when a place failed or lacks an ensemble, or
// the run stopped early; 2 for a bad setting.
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

	"medi/internal/benchmark"
	"medi/internal/benchmark/firestorebenchmark"
	"medi/internal/benchmark/sources"
	"medi/internal/config"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
)

const (
	// timeout bounds one run: 6 places at most, three calls each.
	timeout = 4 * time.Minute
	// openMeteoCap is the most weighted Open-Meteo calls all runs may spend in a UTC day. Today's 4 places
	// count 284, and benchmark.MaxSites of them 426. With the API's 8,000 and the digest's 1,500 it stays under
	// the free tier's 10,000.
	openMeteoCap = 450
)

const usage = "usage: benchmark -project <demo-<id> or the real project id>; a demo- project needs FIRESTORE_EMULATOR_HOST"

// projectID is the form of a Google Cloud project ID.
var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// openMeteo is the raw Open-Meteo client.
type openMeteo interface {
	snowFetcher
	openmeteo.EnsembleFetcher
}

// snowFetcher makes the two calls snow is worked out from: the forecast and the upper air.
type snowFetcher interface {
	openmeteo.ForecastFetcher
	openmeteo.UpperAirFetcher
}

// parts are what tests replace.
type parts struct {
	loadConfig func() (*config.Config, error)
	connect    func(firestorerest.Options) (*firestorerest.Client, error)
	openMeteo  func(logger *slog.Logger, userAgent string) openMeteo
	now        func() time.Time
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, parts{
		loadConfig: config.Load,
		connect:    firestorerest.New,
		openMeteo:  func(l *slog.Logger, userAgent string) openMeteo { return openmeteo.NewClient(l, userAgent) },
		now:        time.Now,
	}))
}

// run is the whole command; it returns the exit code.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, p parts) int {
	flags := flag.NewFlagSet("benchmark", flag.ContinueOnError)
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
		fmt.Fprintf(stderr, "benchmark: %s. Nothing was done.\n%s\n", problem, usage)
		return 2
	}
	cfg, err := p.loadConfig()
	if err == nil {
		err = benchmark.CheckSites(cfg.Benchmark.Sites)
	}
	if err != nil {
		fmt.Fprintf(stderr, "benchmark: %v. Nothing was done.\n", err)
		return 2
	}
	client, err := p.connect(opts)
	if err != nil {
		fmt.Fprintf(stderr, "benchmark: %v. Nothing was done.\n", err)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, nil))
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()

	recorder := benchmark.NewRecorder(openForecasts(cfg, client, logger, p), firestorebenchmark.New(client, p.now), logger, p.now)
	report, err := recorder.Run(ctx, cfg.Benchmark.Sites)
	if err != nil {
		logger.Error("benchmark forecasts: the run stopped early", "error", err)
	}
	fmt.Fprintf(stdout, "Benchmark forecasts: %d sites, %d written, %d already recorded, %d without all ensembles, %d failed.\n",
		report.Sites, report.Written, report.Kept, report.Partial, report.Failed)
	if err != nil || report.Partial > 0 || report.Failed > 0 {
		return 1
	}
	return 0
}

// withoutConditions hides the client's conditions call, which a record has no use for. It keeps the upper
// air, so a record's snow is worked out as the forecast page's is (ADR-0278).
type withoutConditions struct{ snowFetcher }

// openForecasts puts the shared saved answers and the command's daily total in front of Open-Meteo. An
// answer older than the cache time is never used: a record must hold today's forecast.
func openForecasts(cfg *config.Config, client *firestorerest.Client, logger *slog.Logger, p parts) *sources.OpenMeteo {
	budget := openmeteo.NewDailyBudget(min(cfg.OpenMeteo.DailyCap, openMeteoCap), p.now, logger).
		WithSharedTotal(firestoreopenmeteo.NewBenchmark(client))
	raw := p.openMeteo(logger, cfg.App.UserAgent)
	options := func(ttl time.Duration) openmeteo.CacheOptions {
		return openmeteo.CacheOptions{TTL: ttl, StaleTTL: ttl, Now: p.now, Store: firestoreanswers.New(client)}
	}
	return sources.New(
		openmeteo.NewCachingClient(withoutConditions{raw}, budget, options(cfg.OpenMeteo.CacheTTL), logger),
		openmeteo.NewEnsembleCachingClient(raw, budget, options(cfg.OpenMeteo.EnsembleCacheTTL), logger),
	)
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
