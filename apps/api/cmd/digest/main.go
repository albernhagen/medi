// Command digest sends the daily email (MEDI-170, ADR-0081): one email to each invited user with
// at least one saved area. Each area shows its avalanche danger and key messages, the stored AI
// summary and key weather, as HTML with a plain-text part (MEDI-174). This version runs only against
// the local stack: the Firestore and Auth emulators for the data and Mailpit for the mail. The
// forecasts come from the same live sources as the API, so it reads the API's settings too.
//
//	MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
//	FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
//	  digest -project demo-medi
//
// It prints how many emails it sent. A failure for one person is logged and the rest still get
// theirs; the exit code is 1 when any failed.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/digest/authaccounts"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/timezone"
	"medi/internal/weather"
)

// timeout bounds one run, every call included. Each person costs one Auth lookup, one areas read
// and one send, each with its own shorter timeout; each saved point costs one round of forecast
// calls per run (a few seconds each, uncached), spent from the same Open-Meteo daily budget as the
// API.
const timeout = 15 * time.Minute

// settings is what the command was told, after its checks.
type settings struct {
	project   string
	firestore string // FIRESTORE_EMULATOR_HOST
	auth      string // FIREBASE_AUTH_EMULATOR_HOST
	smtp      string
	from      string
	logger    *slog.Logger
}

// runner is what the command needs from digest.Service.
type runner interface {
	Run(ctx context.Context) (digest.Report, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, newService))
}

const usage = `usage: digest -project demo-<id> [-smtp 127.0.0.1:1025] [-from "Medi <digest@medi.local>"]
needs FIRESTORE_EMULATOR_HOST and FIREBASE_AUTH_EMULATOR_HOST`

// run is the whole command; it returns the exit code. It checks every setting before it builds
// anything, so a bad command sends nothing.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(settings) (runner, error)) int {
	flags := flag.NewFlagSet("digest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the demo- Firebase project on the emulators (required)")
	smtpAddr := flags.String("smtp", "127.0.0.1:1025", "Mailpit's SMTP address; only a local one is allowed")
	from := flags.String("from", "Medi <digest@medi.local>", "the sender address")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	s := settings{
		project:   strings.TrimSpace(*project),
		firestore: strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")),
		auth:      strings.TrimSpace(getenv("FIREBASE_AUTH_EMULATOR_HOST")),
		smtp:      strings.TrimSpace(*smtpAddr),
		from:      strings.TrimSpace(*from),
		logger:    slog.New(slog.NewTextHandler(stderr, nil)),
	}
	switch {
	case s.project == "":
		fmt.Fprintln(stderr, "digest: -project is required. Nothing was sent.")
		fmt.Fprintln(stderr, usage)
		return 2
	case !strings.HasPrefix(s.project, "demo-"):
		fmt.Fprintf(stderr, "digest: %q is not a demo- project; this version only runs against the local emulators. Nothing was sent.\n", s.project)
		return 2
	case s.firestore == "" || s.auth == "":
		fmt.Fprintln(stderr, "digest: set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) and FIREBASE_AUTH_EMULATOR_HOST (127.0.0.1:9099). Nothing was sent.")
		return 2
	}

	service, err := open(s)
	if err != nil {
		fmt.Fprintf(stderr, "digest: %v. Nothing was sent.\n", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	report, err := service.Run(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "digest: %v\n", err)
	}
	fmt.Fprintf(stdout, "Sent %d of %d invited in project %s to %s; %d had no saved areas, %d failed.\n",
		report.Sent, report.Invited, s.project, s.smtp, report.NoAreas, report.Failed)
	if err != nil || report.Failed > 0 {
		return 1
	}
	return 0
}

// newService wires the real adapters: the invite list, saved areas and stored summaries from the
// Firestore emulator, account lookups from the Auth emulator, forecasts from the live sources and
// mail to Mailpit.
func newService(s settings) (runner, error) {
	// The mailer first: it refuses a non-local SMTP host before any setting is read or call made.
	mailer, err := smtpmail.New(s.smtp, s.from, time.Now)
	if err != nil {
		return nil, err
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	cond, err := openForecasts(s, firestoresummaries.New(client))
	if err != nil {
		return nil, err
	}
	return wire(s, client, cond, mailer)
}

// openForecasts builds the weather, avalanche and location services the way the API does.
func openForecasts(s settings, store summary.Store) (digest.Conditions, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	budget := openmeteo.NewDailyBudget(cfg.OpenMeteo.DailyCap, time.Now, s.logger)
	weatherSvc, err := weather.NewWeatherService(cfg, s.logger, budget)
	if err != nil {
		return nil, err
	}
	townSvc, err := weather.NewTownForecastService(cfg, s.logger)
	if err != nil {
		return nil, err
	}
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, err
	}
	builder := summary.NewBuilder(summary.Sources{
		Forecast:     weatherSvc,
		Discussion:   weatherSvc,
		Avalanche:    avalanche.NewAvalancheService(s.logger, cfg.App.UserAgent, tzSvc),
		TownForecast: townSvc,
		Observations: avalanche.NewReportsService(s.logger, cfg.App.UserAgent, tzSvc),
	}, time.Now)
	return &forecasts{
		locate: location.NewLocationService(s.logger, cfg.App.UserAgent, tzSvc, budget).GetForecastPoint,
		build:  builder.Build,
		store:  store,
		now:    time.Now,
		logger: s.logger,
	}, nil
}

// wire builds the digest service over a Firestore client, a forecast source and a mailer.
func wire(s settings, client *firestorerest.Client, cond digest.Conditions, mailer digest.Mailer) (runner, error) {
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	accounts, err := authaccounts.New(authaccounts.Options{ProjectID: s.project, EmulatorHost: s.auth})
	if err != nil {
		return nil, err
	}
	return digest.NewService(invites, accounts, savedAreas{firestoreareas.New(client)}, cond, mailer, s.logger), nil
}
