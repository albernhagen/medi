// Command digest sends the daily email (MEDI-170, ADR-0081): one email to each invited user with
// at least one saved area whose daily email is on (MEDI-586). It opens with a table of the areas, then each area's avalanche danger,
// bottom line, AI summary and key weather, then the full forecast text, as HTML with a
// plain-text part (MEDI-174, MEDI-305). The forecasts come from the
// same live sources as the API, in this process, so it reads the API's settings too; it never calls
// the API.
//
// The project decides where it runs (MEDI-204, ADR-0103), and nothing can mix the two:
//
//   - A demo- project runs against the local stack: the Firestore and Auth emulators for the data and
//     Mailpit for the mail. It needs both emulator settings and refuses MEDI_RESEND_APIKEY.
//
//     MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
//     FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
//     digest -project demo-medi
//
//   - Any other project is the real one, as the Cloud Run job runs it: `/app/digest -project <id>`.
//     It reads Firestore and Firebase Auth with the runtime service account's token from the metadata
//     server and sends through Resend, at most 50 a UTC day (MEDI-203). It refuses an emulator setting,
//     -smtp and -from, and needs MEDI_AUTH_PROJECTID (the same project), MEDI_RESEND_APIKEY,
//     MEDI_DIGEST_FROM and an https MEDI_PUBLIC_URL. It stops after 3 failed sends in a row.
//
// Each person gets the email at the send time of their account, in its time zone, 06:00 in Denver unless they
// chose another (MEDI-780, ADR-0965), or from the next run up to 6 hours after it. A run with nobody due reads
// the people and ends: it asks no forecast source and skips the steps below that follow the emails. From 07:00
// to 08:00 in Denver it takes those steps also with nobody due, so the history they collect misses no day.
//
// Before each send it claims a sent record in Firestore for the person and today's date in
// their time zone, and skips anyone already claimed, so overlapping runs never email anyone twice
// (MEDI-172, ADR-0090). It sends at most -send-cap emails a run. Each person's email is in the units of their
// account, inches or metric (MEDI-900).
//
// It can wait for each area's avalanche forecast for the day (MEDI-173): a person whose forecast is not
// out gets nothing until the wait-until time of their account, by default the send time itself, and from then
// on gets the digest with a note. It looks forecasts up on
// avalanche.org and Avalanche Canada with MEDI_APP_USERAGENT as its User-Agent.
//
// Right before each send it makes the AI summary of an area that has no usable stored one (MEDI-782,
// ADR-0313), at most 20 Claude requests a UTC day for all runs, inside the 40 everything shares. Without
// MEDI_ANTHROPIC_APIKEY it shows only stored summaries. A summary that can't be made never stops an email.
//
// After the emails it records the water measured on the 7 days to yesterday at the SNOTEL station near each saved
// area, once a day, in at most -awdb-cap AWDB calls (MEDI-344, ADR-0148). That step's failures are logged
// and never change the exit code. Then it saves the snow water of the last days at every Alberta station, for
// the season chart, in one call a station and 30 seconds at most (MEDI-496, ADR-0204), on the same terms.
// Then it saves every zone's avalanche forecast as issued, in at most 150 calls and 3 minutes (MEDI-674,
// ADR-0246), also on the same terms, and fills in up to 10 of the season's earlier Canadian days, one call
// each, and then the earlier US weeks, in at most 40 calls a run, until none is left (MEDI-680, ADR-0286;
// MEDI-679, ADR-0320). With -avalanche-samples, demo- projects only, that step
// reads recorded answers and calls neither avalanche.org nor Avalanche Canada.
//
// Right after the emails it runs the alert check that cmd/alerts runs (MEDI-587, ADR-0323), for a minute at
// most, on the same terms: avalanche alerts by email and phone, and the phone's morning summary when
// MEDI_PUSH_PRIVATEKEY is set. It calls neither Open-Meteo nor Claude. MEDI_DIGEST_ALERTS=off leaves this step
// out, as in prod, where a job of its own runs the check every 30 minutes (MEDI-590, ADR-0337).
//
// Last, it records when it finished and whether it worked, for the owner's Admin page (MEDI-609, ADR-0258);
// that record never changes the exit code either.
//
// It prints how many emails it sent. A failure for one person is logged and the rest still get
// theirs; the exit code is 1 when any failed or the run stopped early. A bad setting sends nothing,
// exits 2 and names the setting, never its value.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"google.golang.org/api/option"

	"medi/internal/adminstatus"
	"medi/internal/adminstatus/firestorestatus"
	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanche"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/digest/authaccounts"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/digest/firestoresends"
	"medi/internal/digest/firestoresent"
	"medi/internal/digest/resendmail"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/history"
	"medi/internal/location"
	"medi/internal/measuredwater"
	"medi/internal/measuredwater/firestorewater"
	"medi/internal/morningemail/firestoremorningemail"
	"medi/internal/providers/absnow"
	"medi/internal/providers/avcan"
	"medi/internal/providers/bcsnow"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestorestationwater"
	"medi/internal/summary"
	"medi/internal/summary/firestorecalls"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/units/firestoreunits"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
	"medi/internal/weather"
)

// timeout bounds one run, every call included. Each person costs one Auth lookup, one areas read
// and one send, each with its own shorter timeout; each saved point costs one round of forecast
// calls per run (a few seconds each when no saved answer is fresh; maxPoints and
// openmeteo.DigestDailyCap bound them). New summaries take at most summaryBudget of it. It is
// under the prod job's 10 minutes, so a slow run ends by itself and gives its claim back.
const timeout = 9 * time.Minute

// maxFailedSends stops a real run after this many sends in a row fail, so a failing provider can't
// use up the day's 50 Resend sends.
const maxFailedSends = 3

// settings is what the command was told, after its checks.
type settings struct {
	// portal is the portal's origin for the area links (MEDI_PUBLIC_URL).
	portal  string
	project string
	// real is true for a project that is not demo-: Google's Firestore and Auth, and Resend.
	real      bool
	firestore string // FIRESTORE_EMULATOR_HOST; demo- only
	auth      string // FIREBASE_AUTH_EMULATOR_HOST; demo- only
	smtp      string // Mailpit; demo- only
	from      string // -from for demo-, MEDI_DIGEST_FROM for real
	resendKey string // MEDI_RESEND_APIKEY; real only; never printed
	pushKey   string // MEDI_PUSH_PRIVATEKEY, for the alert check; never printed
	// alertsOff leaves out the alert check, because another job runs it (MEDI_DIGEST_ALERTS=off).
	alertsOff bool
	sendCap   int
	// awdbCap is the most AWDB (SNOTEL) calls the measured water step makes a run.
	awdbCap int
	// avalancheSamples makes the avalanche history step read recorded answers; demo- only.
	avalancheSamples bool
	// userAgent is MEDI_APP_USERAGENT, sent to AWDB and the avalanche history's sources.
	userAgent string
	// cutoff is MEDI_DIGEST_SCHEDULE_END, as time after midnight in Denver: when the alert check's morning
	// summary for the phone stops waiting. The emails go by each person's own time (MEDI-780).
	cutoff time.Duration
	logger *slog.Logger
}

// mailerName says in the printed report where the mail went.
func (s settings) mailerName() string {
	if s.real {
		return "Resend"
	}
	return s.smtp
}

// projectID is the form of a Google Cloud project ID.
var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// runner is what the command needs from digest.Service.
type runner interface {
	Run(ctx context.Context) (digest.Report, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, newService))
}

const usage = `usage: digest -project demo-<id> [-smtp 127.0.0.1:1025] [-from "Medi <digest@medi.local>"] [-send-cap 25] [-awdb-cap 10] [-avalanche-samples]
       digest -project <real project id> [-send-cap 25] [-awdb-cap 10]
a demo- project needs FIRESTORE_EMULATOR_HOST and FIREBASE_AUTH_EMULATOR_HOST; a real one needs MEDI_AUTH_PROJECTID,
MEDI_RESEND_APIKEY, MEDI_DIGEST_FROM and MEDI_PUBLIC_URL; both need MEDI_APP_USERAGENT. MEDI_DIGEST_SCHEDULE_END
(HH:MM, default 07:30) is when the phone's morning summary stops waiting for a forecast. MEDI_DIGEST_ALERTS=off leaves out the alert check`

// run is the whole command; it returns the exit code. It checks every setting before it builds
// anything, so a bad command sends nothing.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(settings) (runner, error)) int {
	flags := flag.NewFlagSet("digest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase project: demo-<id> on the emulators, or the real one (required)")
	smtpAddr := flags.String("smtp", "127.0.0.1:1025", "Mailpit's SMTP address, demo- projects only; only a local one is allowed")
	from := flags.String("from", "Medi <digest@medi.local>", "the sender address, demo- projects only (a real project reads MEDI_DIGEST_FROM)")
	sendCap := flags.Int("send-cap", digest.DefaultSendCap, fmt.Sprintf("the most emails one run sends, 1 to %d", digest.MaxRecipients))
	awdbCap := flags.Int("awdb-cap", measuredwater.DefaultMaxCalls, fmt.Sprintf("the most SNOTEL (AWDB) calls the measured water step makes a run, 1 to %d", maxAWDBCalls))
	avalancheSamples := flags.Bool("avalanche-samples", false, "save the avalanche history from recorded answers, demo- projects only; without it the step calls avalanche.org and Avalanche Canada")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	cutoffText := strings.TrimSpace(getenv("MEDI_DIGEST_SCHEDULE_END"))
	if cutoffText == "" {
		cutoffText = "07:30"
	}
	zone := strings.TrimSpace(getenv("MEDI_DIGEST_SCHEDULE_TIMEZONE"))
	cutoff, cutoffErr := time.Parse("15:04", cutoffText)
	alertCheck := strings.TrimSpace(getenv("MEDI_DIGEST_ALERTS"))
	projectName := strings.TrimSpace(*project)
	real := projectName != "" && !strings.HasPrefix(projectName, "demo-")
	portal, portalErr := portalOrigin(getenv("MEDI_PUBLIC_URL"), real)
	s := settings{
		project:          projectName,
		real:             real,
		firestore:        strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")),
		auth:             strings.TrimSpace(getenv("FIREBASE_AUTH_EMULATOR_HOST")),
		portal:           portal,
		smtp:             strings.TrimSpace(*smtpAddr),
		from:             strings.TrimSpace(*from),
		sendCap:          *sendCap,
		awdbCap:          *awdbCap,
		avalancheSamples: *avalancheSamples,
		userAgent:        strings.TrimSpace(getenv("MEDI_APP_USERAGENT")),
		pushKey:          strings.TrimSpace(getenv("MEDI_PUSH_PRIVATEKEY")),
		alertsOff:        alertCheck == "off",
		cutoff:           time.Duration(cutoff.Hour())*time.Hour + time.Duration(cutoff.Minute())*time.Minute,
		logger:           slog.New(slog.NewTextHandler(stderr, nil)),
	}
	if real {
		s.smtp = ""
		s.from = strings.TrimSpace(getenv("MEDI_DIGEST_FROM"))
		s.resendKey = strings.TrimSpace(getenv("MEDI_RESEND_APIKEY"))
	}
	if s.project == "" {
		fmt.Fprintln(stderr, "digest: -project is required. Nothing was sent.")
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if problem := modeProblem(s, given, getenv); problem != "" {
		fmt.Fprintf(stderr, "digest: %s. Nothing was sent.\n", problem)
		return 2
	}
	switch {
	case s.sendCap < 1 || s.sendCap > digest.MaxRecipients:
		fmt.Fprintf(stderr, "digest: -send-cap must be 1 to %d. Nothing was sent.\n", digest.MaxRecipients)
		return 2
	case s.awdbCap < 1 || s.awdbCap > maxAWDBCalls:
		fmt.Fprintf(stderr, "digest: -awdb-cap must be 1 to %d. Nothing was sent.\n", maxAWDBCalls)
		return 2
	case strings.TrimSpace(getenv("MEDI_APP_USERAGENT")) == "":
		fmt.Fprintln(stderr, "digest: set MEDI_APP_USERAGENT, the User-Agent for the forecast sources (a contact URL, never a personal email). Nothing was sent.")
		return 2
	case cutoffErr == nil && cutoff.Hour() == 0 && cutoff.Minute() == 0:
		fmt.Fprintln(stderr, "digest: MEDI_DIGEST_SCHEDULE_END can't be 00:00; it is the time of day the phone's morning summary stops waiting for the avalanche forecast. Nothing was sent.")
		return 2
	case zone != "" && zone != digest.Zone:
		fmt.Fprintf(stderr, "digest: MEDI_DIGEST_SCHEDULE_TIMEZONE must be %s: MEDI_DIGEST_SCHEDULE_END is read there, so in another zone the last run could come before the phone's morning summary stops waiting. Nothing was sent.\n", digest.Zone)
		return 2
	case cutoffErr != nil:
		fmt.Fprintln(stderr, "digest: MEDI_DIGEST_SCHEDULE_END is not HH:MM. Nothing was sent.")
		return 2
	case alertCheck != "" && alertCheck != "off":
		fmt.Fprintln(stderr, `digest: MEDI_DIGEST_ALERTS can only be "off", or unset to check for alerts after the emails. Nothing was sent.`)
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
	fmt.Fprintf(stdout, "Sent %d of %d invited in project %s through %s; %d had no saved areas, %d not due now, %d had every area's daily email off, %d already had today's, %d waiting for a forecast, %d failed.\n",
		report.Sent, report.Invited, s.project, s.mailerName(), report.NoAreas, report.NotDue, report.AllOff, report.AlreadySent, report.Waiting, report.Failed)
	if report.Late > 0 {
		fmt.Fprintf(stdout, "%d sent without an avalanche forecast, with a note.\n", report.Late)
	}
	if report.AreasUnread > 0 {
		fmt.Fprintf(stdout, "%d areas could not be read and were sent with a note.\n", report.AreasUnread)
	}
	if report.CapReached {
		fmt.Fprintf(stdout, "Stopped at the send cap of %d; the next run sends to the rest.\n", s.sendCap)
	}
	if report.SendsStopped {
		fmt.Fprintf(stdout, "Stopped after %d failed sends in a row; the people not reached count as failed, and the next run tries them.\n", maxFailedSends)
	}
	if !worked(report, err) {
		return 1
	}
	return 0
}

// worked says whether a run did everything it should: its exit code, and what the Admin page says.
// Waiting for a forecast is not a failure.
func worked(report digest.Report, err error) bool {
	return err == nil && report.Failed == 0 && !report.CapReached && !report.SendsStopped
}

// modeProblem checks that the settings fit the project's mode, a demo- project on the emulators and
// Mailpit or a real one on Google and Resend, and that nothing mixes them. It returns what is wrong,
// naming the setting but never its value, or "".
func modeProblem(s settings, given map[string]bool, getenv func(string) string) string {
	if !s.real {
		switch {
		case s.firestore == "" || s.auth == "":
			return "set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) and FIREBASE_AUTH_EMULATOR_HOST (127.0.0.1:9099)"
		case strings.TrimSpace(getenv("MEDI_RESEND_APIKEY")) != "":
			return "MEDI_RESEND_APIKEY is set, but a demo- project sends only to Mailpit: unset it"
		}
		return ""
	}
	switch {
	case !projectID.MatchString(s.project):
		return "-project is neither a demo- project nor a Google Cloud project ID"
	case s.firestore != "":
		return "FIRESTORE_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project"
	case s.auth != "":
		return "FIREBASE_AUTH_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project"
	case given["smtp"]:
		return "-smtp is for Mailpit with a demo- project; a real project sends through Resend"
	case s.avalancheSamples:
		return "-avalanche-samples is for a demo- project; a real project must not store recorded forecasts"
	case given["from"]:
		return "-from is for a demo- project; a real project reads MEDI_DIGEST_FROM"
	case strings.TrimSpace(getenv("MEDI_AUTH_PROJECTID")) == "":
		return "set MEDI_AUTH_PROJECTID, the Firebase project, to the same project as -project"
	case strings.TrimSpace(getenv("MEDI_AUTH_PROJECTID")) != s.project:
		return "MEDI_AUTH_PROJECTID is not the same project as -project"
	case s.resendKey == "":
		return "set MEDI_RESEND_APIKEY, the Resend API key"
	case strings.ContainsAny(s.resendKey, "\r\n \t"):
		return "MEDI_RESEND_APIKEY has a space or line break"
	case s.from == "":
		return "set MEDI_DIGEST_FROM, the sender, such as Medi <digest@example.com>"
	case !oneAddress(s.from):
		return "MEDI_DIGEST_FROM is not one email address"
	case strings.TrimSpace(getenv("MEDI_PUBLIC_URL")) == "":
		return "set MEDI_PUBLIC_URL, the portal's https address the email links to"
	}
	return ""
}

func oneAddress(v string) bool {
	_, err := mail.ParseAddress(v)
	return err == nil && !strings.ContainsAny(v, "\r\n")
}

// endpoints replaces the outside addresses in tests; empty means the real ones.
type endpoints struct {
	metadata  string                // the metadata server's token URL
	firestore string                // Google's Firestore REST base, ending in /v1/
	invites   []option.ClientOption // how the invite list's client connects
	identity  string                // Google's Identity Toolkit
	resend    string                // Resend's send URL
}

// adapters are the data and mail adapters for one project.
type adapters struct {
	client   *firestorerest.Client
	invites  inviteList
	accounts digest.Accounts
	mailer   digest.Mailer
	// maxFailedSends is digest.Options.MaxFailedSends: 3 with Resend, none with Mailpit.
	maxFailedSends int
}

// connect builds the adapters for the project's mode: the emulators and Mailpit for a demo- project,
// or Google's Firestore and Auth with the service account's token and Resend for a real one.
func connect(s settings, e endpoints) (adapters, error) {
	if !s.real {
		// The mailer first: it refuses a non-local SMTP host before any setting is read or call made.
		mailer, err := smtpmail.New(s.smtp, s.from, time.Now)
		if err != nil {
			return adapters{}, err
		}
		client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore})
		if err != nil {
			return adapters{}, err
		}
		invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, EmulatorHost: s.firestore})
		if err != nil {
			return adapters{}, err
		}
		accounts, err := authaccounts.New(authaccounts.Options{ProjectID: s.project, EmulatorHost: s.auth})
		if err != nil {
			return adapters{}, err
		}
		return adapters{client: client, invites: invites, accounts: accounts, mailer: mailer}, nil
	}
	// One token source for every REST call: the runtime service account's, from the metadata server.
	tokens := firestorerest.NewMetadataTokens(nil, e.metadata, nil)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, Tokens: tokens, BaseURL: e.firestore})
	if err != nil {
		return adapters{}, err
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, ClientOptions: e.invites})
	if err != nil {
		return adapters{}, err
	}
	accounts, err := authaccounts.New(authaccounts.Options{ProjectID: s.project, Tokens: tokens, BaseURL: e.identity})
	if err != nil {
		return adapters{}, err
	}
	mailer, err := resendmail.New(resendmail.Options{APIKey: s.resendKey, From: s.from, Counter: firestoresends.New(client), Logger: s.logger, URL: e.resend})
	if err != nil {
		return adapters{}, err
	}
	return adapters{client: client, invites: invites, accounts: accounts, mailer: mailer, maxFailedSends: maxFailedSends}, nil
}

// newService wires the real adapters for the project, the forecasts from the live sources, and the
// summaries.
func newService(s settings) (runner, error) {
	a, err := connect(s, endpoints{})
	if err != nil {
		return nil, err
	}
	// The provinces' station files are read for the summaries' past days and again by the steps after the
	// emails, so both share one client, with its cache and daily cap.
	bc, ab := bcsnow.NewClient(s.logger, s.userAgent), absnow.NewClient(s.logger, s.userAgent)
	cond, av, err := openForecasts(s, a.client, bc, ab)
	if err != nil {
		return nil, err
	}
	zones, err := timezone.NewService() // one for the process: openForecasts already loaded it
	if err != nil {
		return nil, err
	}
	return nightly{digest: wire(s, a, cond, av, zones, time.Now), alerts: openAlerts(s, a, cond.avalanche, ""), water: openWater(s, a, bc, cond.locate).run,
		snowWater: openSnowWater(s, a, ab).run,
		backfill:  openBackfill(s, a, cond.budget, cond.locate).run,
		avalanche: openAvalancheHistory(s, a).run,
		record:    recordRun(s, a), now: time.Now, logger: s.logger}, nil
}

// recordRun keeps how this run ended for the owner's Admin page (MEDI-609).
func recordRun(s settings, a adapters) func(ctx context.Context, worked bool) {
	return func(ctx context.Context, worked bool) {
		adminstatus.RecordFinish(ctx, firestorestatus.NewRuns(a.client), adminstatus.MorningEmail,
			adminstatus.Run{FinishedAt: time.Now(), Worked: worked}, s.logger)
	}
}

// openWater builds the measured water step over the real AWDB client, the forecasts' location lookup and
// Firestore.
func openWater(s settings, a adapters, bc *bcsnow.Client, locate func(lat, lon float64) (*types.ForecastPoint, error)) waterStep {
	store := firestorewater.New(a.client, time.Now)
	// British Columbia's stations come from the province's files (MEDI-373); the client caps its own calls a
	// day and downloads each file once a run however many stations are read.
	service := measuredwater.NewService(snotel.NewClient(s.logger, s.userAgent), pointElevations{locate: locate}, store, s.logger,
		measuredwater.Options{MaxCalls: s.awdbCap, BC: bc})
	return waterStep{service: service, runs: store, invites: a.invites, accounts: a.accounts,
		areas: firestoreareas.New(a.client), now: time.Now, logger: s.logger}
}

// openForecasts builds the weather, avalanche and location services the way the API does. The avalanche
// service also answers whether today's forecast is out, so both share its cache. The Open-Meteo
// budget is the digest's daily total in Firestore, shared by every run that day (MEDI-204). Forecasts
// are read from and saved to the same Firestore answers the API uses (ADR-0115). With a Claude key it also
// makes missing summaries, from the same input as the API, past days included.
func openForecasts(s settings, client *firestorerest.Client, bc *bcsnow.Client, ab *absnow.Client) (*forecasts, digest.AvalancheSource, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	var store summary.Store = firestoresummaries.New(client)
	budget := openmeteo.NewDailyBudget(min(cfg.OpenMeteo.DailyCap, openmeteo.DigestDailyCap), time.Now, s.logger).
		WithSharedTotal(firestoreopenmeteo.New(client))
	// The area glance reads the forecast cache the weather service fills, as the API's Areas page
	// does, so the overview table's snow costs no Open-Meteo call of its own (MEDI-305).
	answers := firestoreanswers.New(client)
	forecastCache := weather.NewForecastCache(cfg, s.logger, budget, answers)
	weatherSvc, err := weather.NewWeatherServiceWithCache(cfg, s.logger, forecastCache)
	if err != nil {
		return nil, nil, err
	}
	todaySvc, err := weather.NewTodayService(cfg, s.logger, budget, forecastCache, answers)
	if err != nil {
		return nil, nil, err
	}
	townSvc, err := weather.NewTownForecastService(cfg, s.logger)
	if err != nil {
		return nil, nil, err
	}
	usAlertSvc, err := weather.NewUSAlertService(cfg, s.logger)
	if err != nil {
		return nil, nil, err
	}
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, nil, err
	}
	avalancheSvc := avalanche.NewAvalancheService(s.logger, cfg.App.UserAgent, tzSvc)
	// The same stored reports the API reads.
	reports := avcanlog.New(avcan.NewClient(s.logger, cfg.App.UserAgent), time.Now)
	avalancheLog := avalanchelog.NewService(firestorelog.New(client), []avalanchelog.Source{reports},
		avalanchelog.Options{Now: time.Now, Logger: s.logger})
	ask := openSummaries(cfg, s.logger, summary.CallShare{
		Own: firestorecalls.NewIn(client, digestClaudeCalls), Shared: firestorecalls.New(client), Max: digestClaudeCap,
	}, store, "", time.Now)
	summaryTime := &timeBudget{left: summaryBudget}
	locations := location.NewLocationService(s.logger, cfg.App.UserAgent, tzSvc, budget)
	sources := summary.Sources{
		Forecast:     weatherSvc,
		Discussion:   weatherSvc,
		Avalanche:    avalancheSvc,
		TownForecast: townSvc,
		USAlerts:     usAlertSvc,
		Observations: avalanche.NewReportsService(s.logger, avalancheLog, tzSvc, time.Now),
	}
	if ask != nil { // only a new summary uses the past days and the mountain region
		sources.Locations = locations
		stations := snowpack.NewHistoryService(snowpack.NewService(s.logger, cfg.App.UserAgent, bc), bc, ab,
			firestorestationwater.New(client, time.Now), s.logger, cfg.App.UserAgent)
		sources.History = history.SummaryDays{Logger: s.logger, Service: timedHistory{budget: summaryTime,
			service: history.NewService(firestorehistory.New(client, time.Now), firestorerecords.New(client, time.Now),
				store, stations, tzSvc, s.logger, time.Now)}}
	}
	builder := summary.NewBuilder(sources, time.Now)
	atHeights := heights{cfg: cfg, cache: forecastCache, tz: tzSvc, now: time.Now, logger: s.logger}
	return &forecasts{
		locate:      locations.GetForecastPoint,
		build:       builder.Build,
		glance:      func(p types.ForecastPoint) (*weather.Today, error) { return atHeights.glance(p, todaySvc) },
		heights:     atHeights.hold,
		avalanche:   avalancheSvc.GetForecast,
		video:       videosummary.NewReader(firestorevideos.New(client), firestorevideosummaries.New(client)).Get,
		store:       store,
		ask:         ask,
		summaryTime: summaryTime,
		budget:      budget,
		now:         time.Now,
		logger:      s.logger,
	}, avalancheLookup{avalancheSvc}, nil
}

// wire builds the digest service over the adapters, the forecast sources, the time zone lookup and the clock that
// decides who is due.
func wire(s settings, a adapters, cond digest.Conditions, av digest.AvalancheSource, zones zoneFinder, now func() time.Time) runner {
	return digest.NewService(a.invites, a.accounts, savedAreas{store: firestoreareas.New(a.client), portal: s.portal}, cond,
		firestoresent.New(a.client, time.Now), a.mailer, s.logger,
		digest.Options{SendCap: s.sendCap, Now: now, Avalanche: av, Units: recipientUnits{store: firestoreunits.New(a.client), zones: zones},
			SendTimes: firestoremorningemail.New(a.client), MaxFailedSends: a.maxFailedSends})
}

// portalOrigin reads MEDI_PUBLIC_URL, the site's address the email links to: an origin, with no path,
// query or fragment, so every link starts with it. Unset means the local portal, for a demo- project
// only; a real project needs an https address. A bad value is an error that names the setting, not
// the value, so an email never carries a dead link.
func portalOrigin(v string, real bool) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		if real {
			return "", nil // modeProblem names the missing setting
		}
		return "http://localhost:3000", nil
	}
	u, err := url.Parse(v)
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil:
		return "", fmt.Errorf("MEDI_PUBLIC_URL is not an http or https address")
	case u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "":
		return "", fmt.Errorf("MEDI_PUBLIC_URL must be the portal's address alone, with no path, query or fragment")
	case real && u.Scheme != "https":
		return "", fmt.Errorf("MEDI_PUBLIC_URL must be an https address for a real project")
	}
	return u.Scheme + "://" + u.Host, nil
}
