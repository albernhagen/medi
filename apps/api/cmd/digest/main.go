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
// Before each send it claims a sent record in Firestore for the person and today's date in
// America/Denver, and skips anyone already claimed, so overlapping runs never email anyone twice
// (MEDI-172, ADR-0090). It sends at most -send-cap emails a run.
//
// It waits for each area's avalanche forecast for the day (MEDI-173): a person whose forecast is not
// out gets nothing until the cutoff, MEDI_DIGEST_SCHEDULE_END (default 07:30, America/Denver, the
// scheduler's last run), and from then on gets the digest with a note. It looks forecasts up on
// avalanche.org and Avalanche Canada with MEDI_APP_USERAGENT as its User-Agent.
//
// It prints how many emails it sent. A failure for one person is logged and the rest still get
// theirs; the exit code is 1 when any failed or the run stopped at the send cap.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/digest/authaccounts"
	"medi/internal/digest/firestoresent"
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
// calls per run (a few seconds each, uncached; maxPoints and digestOpenMeteoCap bound them). It is
// under the prod job's 10 minutes, so a slow run ends by itself and gives its claim back.
const timeout = 9 * time.Minute

// settings is what the command was told, after its checks.
type settings struct {
	// portal is the portal's origin for the area links (MEDI_PUBLIC_URL).
	portal    string
	project   string
	firestore string // FIRESTORE_EMULATOR_HOST
	auth      string // FIREBASE_AUTH_EMULATOR_HOST
	smtp      string
	from      string
	sendCap   int
	cutoff    time.Duration // MEDI_DIGEST_SCHEDULE_END, as time after midnight in Denver
	logger    *slog.Logger
	// caicOwner and regional give CAIC's Regional Discussion to the owner's email only (MEDI-177).
	caicOwner string
	regional  digest.RegionalDiscussions
}

// runner is what the command needs from digest.Service.
type runner interface {
	Run(ctx context.Context) (digest.Report, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, newService))
}

const usage = `usage: digest -project demo-<id> [-smtp 127.0.0.1:1025] [-from "Medi <digest@medi.local>"] [-send-cap 25]
needs FIRESTORE_EMULATOR_HOST, FIREBASE_AUTH_EMULATOR_HOST and MEDI_APP_USERAGENT; MEDI_DIGEST_SCHEDULE_END (HH:MM, default 07:30) is the cutoff`

// run is the whole command; it returns the exit code. It checks every setting before it builds
// anything, so a bad command sends nothing.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(settings) (runner, error)) int {
	flags := flag.NewFlagSet("digest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the demo- Firebase project on the emulators (required)")
	smtpAddr := flags.String("smtp", "127.0.0.1:1025", "Mailpit's SMTP address; only a local one is allowed")
	from := flags.String("from", "Medi <digest@medi.local>", "the sender address")
	sendCap := flags.Int("send-cap", digest.DefaultSendCap, fmt.Sprintf("the most emails one run sends, 1 to %d", digest.MaxRecipients))
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	cutoffText := strings.TrimSpace(getenv("MEDI_DIGEST_SCHEDULE_END"))
	if cutoffText == "" {
		cutoffText = "07:30"
	}
	zone := strings.TrimSpace(getenv("MEDI_DIGEST_SCHEDULE_TIMEZONE"))
	cutoff, cutoffErr := time.Parse("15:04", cutoffText)
	portal, portalErr := portalOrigin(getenv("MEDI_PUBLIC_URL"))
	s := settings{
		project:   strings.TrimSpace(*project),
		firestore: strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")),
		auth:      strings.TrimSpace(getenv("FIREBASE_AUTH_EMULATOR_HOST")),
		portal:    portal,
		smtp:      strings.TrimSpace(*smtpAddr),
		from:      strings.TrimSpace(*from),
		sendCap:   *sendCap,
		cutoff:    time.Duration(cutoff.Hour())*time.Hour + time.Duration(cutoff.Minute())*time.Minute,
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
	case s.sendCap < 1 || s.sendCap > digest.MaxRecipients:
		fmt.Fprintf(stderr, "digest: -send-cap must be 1 to %d. Nothing was sent.\n", digest.MaxRecipients)
		return 2
	case s.firestore == "" || s.auth == "":
		fmt.Fprintln(stderr, "digest: set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) and FIREBASE_AUTH_EMULATOR_HOST (127.0.0.1:9099). Nothing was sent.")
		return 2
	case strings.TrimSpace(getenv("MEDI_APP_USERAGENT")) == "":
		fmt.Fprintln(stderr, "digest: set MEDI_APP_USERAGENT, the User-Agent for the forecast sources (a contact URL, never a personal email). Nothing was sent.")
		return 2
	case cutoffErr == nil && cutoff.Hour() == 0 && cutoff.Minute() == 0:
		fmt.Fprintln(stderr, "digest: MEDI_DIGEST_SCHEDULE_END can't be 00:00; it is the time of day the wait for the avalanche forecast ends. Nothing was sent.")
		return 2
	case zone != "" && zone != digest.Zone:
		fmt.Fprintf(stderr, "digest: MEDI_DIGEST_SCHEDULE_TIMEZONE %q must be %s: the digest's day and cutoff are read there, so in another zone the last run could come before the cutoff. Nothing was sent.\n", zone, digest.Zone)
		return 2
	case cutoffErr != nil:
		fmt.Fprintf(stderr, "digest: MEDI_DIGEST_SCHEDULE_END %q is not HH:MM. Nothing was sent.\n", cutoffText)
		return 2
	case portalErr != nil:
		fmt.Fprintf(stderr, "digest: %v. Nothing was sent.\n", portalErr)
		return 2
	}

	service, err := open(s)
	if err != nil {
		fmt.Fprintf(stderr, "digest: %v. Nothing was sent.\n", err)
		return 2
	}
	// Cloud Run and compose stop a job with SIGTERM: finish or fail the send that is going on, and
	// release the claim if it failed, instead of dying with the person marked as sent.
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()
	report, err := service.Run(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "digest: %v\n", err)
	}
	fmt.Fprintf(stdout, "Sent %d of %d invited in project %s to %s; %d had no saved areas, %d already had today's, %d waiting for the avalanche forecast, %d failed.\n",
		report.Sent, report.Invited, s.project, s.smtp, report.NoAreas, report.AlreadySent, report.Waiting, report.Failed)
	if report.Late > 0 {
		fmt.Fprintf(stdout, "%d sent past the cutoff without an avalanche forecast, with a note.\n", report.Late)
	}
	if report.CapReached {
		fmt.Fprintf(stdout, "Stopped at the send cap of %d; the next run sends to the rest.\n", s.sendCap)
	}
	if err != nil || report.Failed > 0 || report.CapReached {
		return 1
	}
	return 0
}

// newService wires the real adapters: the invite list, saved areas, sent records and stored summaries
// from the Firestore emulator, account lookups from the Auth emulator, forecasts from the live
// sources and mail to Mailpit.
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
	cond, av, caic, err := openForecasts(s, firestoresummaries.New(client))
	if err != nil {
		return nil, err
	}
	s.caicOwner, s.regional = caic.owner, caic.reader
	return wire(s, client, cond, av, mailer)
}

// openForecasts builds the weather, avalanche and location services the way the API does. The avalanche
// service also answers whether today's forecast is out, so both share its cache.
func openForecasts(s settings, store summary.Store) (digest.Conditions, digest.AvalancheSource, caicSetup, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, caicSetup{}, err
	}
	budget := openmeteo.NewDailyBudget(min(cfg.OpenMeteo.DailyCap, digestOpenMeteoCap), time.Now, s.logger)
	weatherSvc, err := weather.NewWeatherService(cfg, s.logger, budget)
	if err != nil {
		return nil, nil, caicSetup{}, err
	}
	townSvc, err := weather.NewTownForecastService(cfg, s.logger)
	if err != nil {
		return nil, nil, caicSetup{}, err
	}
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, nil, caicSetup{}, err
	}
	avalancheSvc := avalanche.NewAvalancheService(s.logger, cfg.App.UserAgent, tzSvc)
	builder := summary.NewBuilder(summary.Sources{
		Forecast:     weatherSvc,
		Discussion:   weatherSvc,
		Avalanche:    avalancheSvc,
		TownForecast: townSvc,
		Observations: avalanche.NewReportsService(s.logger, cfg.App.UserAgent, tzSvc),
	}, time.Now)
	return &forecasts{
		locate: location.NewLocationService(s.logger, cfg.App.UserAgent, tzSvc, budget).GetForecastPoint,
		build:  builder.Build,
		store:  store,
		now:    time.Now,
		logger: s.logger,
	}, avalancheLookup{avalancheSvc}, openCAIC(s, cfg.CAIC.OwnerEmail, cfg.App.UserAgent), nil
}

// wire builds the digest service over a Firestore client, the forecast sources and a mailer.
func wire(s settings, client *firestorerest.Client, cond digest.Conditions, av digest.AvalancheSource, mailer digest.Mailer) (runner, error) {
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	accounts, err := authaccounts.New(authaccounts.Options{ProjectID: s.project, EmulatorHost: s.auth})
	if err != nil {
		return nil, err
	}
	return digest.NewService(invites, accounts, savedAreas{store: firestoreareas.New(client), portal: s.portal}, cond, firestoresent.New(client, time.Now),
		mailer, s.logger, digest.Options{SendCap: s.sendCap, Avalanche: av, Cutoff: s.cutoff, CAICOwner: s.caicOwner, Regional: s.regional}), nil
}

// portalOrigin reads MEDI_PUBLIC_URL, the site's address the email links to. Unset means the local
// portal, which is right only because this command runs only against a demo- project; a value that
// is not an http or https URL is an error, so an email never carries a dead link.
func portalOrigin(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "http://localhost:3000", nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("MEDI_PUBLIC_URL %q is not an http or https address", v)
	}
	return u.Scheme + "://" + u.Host, nil
}
