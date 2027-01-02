// Command alerts runs the alert check once (MEDI-587, ADR-0323): it tells each invited person, by email or
// phone as they chose for each saved area, about avalanche danger at or above their level, an avalanche
// warning, a new avalanche forecast, snow on the way and a weather warning (MEDI-589), and sends the phone's
// morning summary. The digest command runs the same check after its emails; both may run at once, since each
// alert is claimed in Firestore first.
//
// The project decides where it runs, as for the digest (ADR-0103):
//
//   - A demo- project reads the Firestore and Auth emulators and sends email to Mailpit:
//
//     MEDI_APP_USERAGENT=https://example.org/contact FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 \
//     FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 alerts -project demo-medi
//
//   - Any other project is the real one, as a Cloud Run job runs it: `/app/alerts -project <id>`, with
//     MEDI_AUTH_PROJECTID (the same project), MEDI_RESEND_APIKEY, MEDI_DIGEST_FROM and an https
//     MEDI_PUBLIC_URL. It refuses an emulator setting, -smtp and -from.
//
// Both need MEDI_APP_USERAGENT. MEDI_PUSH_PRIVATEKEY turns phone notifications on; without it only emails go.
// MEDI_DIGEST_SCHEDULE_END (default 07:30, America/Denver) is when the morning summary stops waiting for an
// avalanche forecast.
//
// It reads avalanche.org, Avalanche Canada, the National Weather Service and Environment Canada, and never
// calls Open-Meteo or Claude: its snow comes from saved forecasts. Exit codes: 0 when nothing failed; 1 when a read or send failed or the run stopped early; 2 for a bad setting, which it names
// without its value.
//
// Once the alerts are sent, it stores the avalanches and field reports people posted to CAIC and Avalanche Canada,
// when internal/readschedule says a source is due: once a day (MEDI-913, ADR-0939). That never changes the exit
// code. MEDI_CAIC_COLLECT=false turns CAIC off; it is on for a real project and off for a demo- one unless set.
// With -collect-reports a demo- project does only this, now, whatever the schedule says.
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
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/api/option"

	"medi/internal/alerts/alertcheck"
	"medi/internal/alerts/alertjob"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanche"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchehistory/savedday"
	"medi/internal/avalanchehistory/sources"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/digest"
	"medi/internal/digest/authaccounts"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
	"medi/internal/providers/avcan"
	"medi/internal/providers/caic"
	"medi/internal/providers/nac"
	"medi/internal/readschedule"
	"medi/internal/timezone"
)

const (
	// timeout bounds one run, every call included.
	timeout = 4 * time.Minute
	// collectTimeout bounds the collection of avalanche reports, in what is left of timeout.
	collectTimeout = 2 * time.Minute
)

const usage = `usage: alerts -project demo-<id> [-smtp 127.0.0.1:1025] [-from "Medi <digest@medi.local>"] [-collect-reports]
       alerts -project <real project id>`

// projectID is the form of a Google Cloud project ID.
var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// settings is what the command was told, after its checks.
type settings struct {
	project   string
	real      bool   // not a demo- project: Google's Firestore and Auth, and Resend
	firestore string // FIRESTORE_EMULATOR_HOST; demo- only
	auth      string // FIREBASE_AUTH_EMULATOR_HOST; demo- only
	smtp      string // Mailpit; demo- only
	from      string // -from for demo-, MEDI_DIGEST_FROM for real
	resendKey string // never printed
	pushKey   string // never printed
	portal    string
	userAgent string
	cutoff    time.Duration
	// collectOnly is -collect-reports, and collectCAIC is MEDI_CAIC_COLLECT.
	collectOnly bool
	collectCAIC bool
	now         func() time.Time
	logger      *slog.Logger
}

// checker is what the command needs from alertcheck.Service.
type checker interface {
	Run(ctx context.Context) (alertcheck.Report, error)
}

// collector is what the command needs from avalanchelog.Collector. What goes wrong is in its log.
type collector interface {
	Collect(ctx context.Context)
	CollectNow(ctx context.Context)
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, func(s settings) (checker, collector, error) { return open(s, endpoints{}) }))
}

// run is the whole command; it returns the exit code. It checks every setting before it builds anything.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(settings) (checker, collector, error)) int {
	flags := flag.NewFlagSet("alerts", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase project: demo-<id> on the emulators, or the real one (required)")
	smtpAddr := flags.String("smtp", "127.0.0.1:1025", "Mailpit's SMTP address, demo- projects only; only a local one is allowed")
	from := flags.String("from", "Medi <digest@medi.local>", "the sender address, demo- projects only (a real project reads MEDI_DIGEST_FROM)")
	collectOnly := flags.Bool("collect-reports", false, "only collect the avalanche reports once, now; demo- projects only")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	get := func(name string) string { return strings.TrimSpace(getenv(name)) }
	s := settings{
		project: strings.TrimSpace(*project), firestore: get("FIRESTORE_EMULATOR_HOST"), auth: get("FIREBASE_AUTH_EMULATOR_HOST"),
		smtp: strings.TrimSpace(*smtpAddr), from: strings.TrimSpace(*from), resendKey: get("MEDI_RESEND_APIKEY"),
		pushKey: get("MEDI_PUSH_PRIVATEKEY"), portal: strings.TrimSuffix(get("MEDI_PUBLIC_URL"), "/"), userAgent: get("MEDI_APP_USERAGENT"),
		collectOnly: *collectOnly, now: time.Now, logger: slog.New(slog.NewTextHandler(stderr, nil)),
	}
	s.real = !strings.HasPrefix(s.project, "demo-")
	s.collectCAIC = collectsCAIC(get("MEDI_CAIC_COLLECT"), s.real, s.logger)
	if s.real {
		s.from = get("MEDI_DIGEST_FROM")
	} else if s.portal == "" {
		s.portal = "http://localhost:3000"
	}
	problem := settingsProblem(s, given, get("MEDI_AUTH_PROJECTID"))
	if end := get("MEDI_DIGEST_SCHEDULE_END"); problem == "" && end != "" {
		at, err := time.Parse("15:04", end)
		if s.cutoff = time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute; err != nil || s.cutoff == 0 {
			problem = "MEDI_DIGEST_SCHEDULE_END is not HH:MM, or is 00:00"
		}
	}
	if problem != "" {
		fmt.Fprintf(stderr, "alerts: %s. Nothing was sent.\n%s\n", problem, usage)
		return 2
	}
	service, reports, err := open(s)
	if err != nil {
		fmt.Fprintf(stderr, "alerts: %v. Nothing was sent.\n", err)
		return 2
	}
	// Cloud Run stops a job with SIGTERM: the check then finishes the send it has claimed.
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signals, timeout)
	defer cancel()
	if s.collectOnly {
		reports.CollectNow(ctx)
		fmt.Fprintf(stdout, "Avalanche reports in project %s: one collection is over. The log says how each source went.\n", s.project)
		return 0
	}
	report, err := service.Run(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "alerts: %v\n", err)
	}
	fmt.Fprintf(stdout, "Alerts in project %s: %d emails, %d notifications, %d stopped by a daily cap, %d failed.\n",
		s.project, report.Emails, report.Notifications, report.Capped, report.Failed)
	collectReports(ctx, reports, s.logger)
	if err != nil || report.Failed > 0 {
		return 1
	}
	return 0
}

// collectsCAIC reads MEDI_CAIC_COLLECT. A value that isn't yes or no turns the collection off and not the alerts:
// whoever set it most likely wanted CAIC left alone.
func collectsCAIC(given string, real bool, logger *slog.Logger) bool {
	if given == "" {
		return real
	}
	on, err := strconv.ParseBool(given)
	if err != nil {
		logger.Error("MEDI_CAIC_COLLECT is not true or false, so CAIC's reports are not collected")
	}
	return on
}

// collectReports collects what is due once the alerts are out, in the time that is left. Nothing it does, a panic
// included, reaches the exit code.
func collectReports(ctx context.Context, reports collector, logger *slog.Logger) {
	defer func() {
		if p := recover(); p != nil {
			logger.Error("the avalanche report collection panicked", "panic", fmt.Sprint(p))
		}
	}()
	if ctx.Err() != nil {
		logger.Warn("no time left to collect avalanche reports; the next run tries again")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, collectTimeout)
	defer cancel()
	reports.Collect(ctx)
}

// settingsProblem says what is wrong with the settings, naming one but never its value, or "". A demo-
// project and a real one can't be mixed.
func settingsProblem(s settings, given map[string]bool, authProject string) string {
	portal, err := url.Parse(s.portal)
	badPortal := err != nil || portal.Host == "" || portal.User != nil || portal.Path != "" || portal.RawQuery != "" || portal.Fragment != ""
	switch {
	case s.project == "":
		return "-project is required"
	case s.userAgent == "":
		return "set MEDI_APP_USERAGENT, the User-Agent for the avalanche centers (a contact URL, never a personal email)"
	case !s.real && (s.firestore == "" || s.auth == ""):
		return "set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose) and FIREBASE_AUTH_EMULATOR_HOST (127.0.0.1:9099)"
	case !s.real && s.resendKey != "":
		return "MEDI_RESEND_APIKEY is set, but a demo- project sends only to Mailpit: unset it"
	case !s.real && (badPortal || portal.Scheme != "https" && portal.Scheme != "http"):
		return "MEDI_PUBLIC_URL must be the site's address alone, with no path, query or fragment"
	case !s.real:
		return ""
	case !projectID.MatchString(s.project):
		return "-project is neither a demo- project nor a Google Cloud project ID"
	case s.firestore != "" || s.auth != "":
		return "FIRESTORE_EMULATOR_HOST or FIREBASE_AUTH_EMULATOR_HOST is set, but the project is a real one: unset it, or use a demo- project"
	case s.collectOnly:
		return "-collect-reports is for a demo- project; a real one is read once a day, on its schedule"
	case given["smtp"] || given["from"]:
		return "-smtp and -from are for a demo- project; a real one sends through Resend from MEDI_DIGEST_FROM"
	case authProject != s.project:
		return "set MEDI_AUTH_PROJECTID, the Firebase project, to the same project as -project"
	case s.resendKey == "":
		return "set MEDI_RESEND_APIKEY, the Resend API key"
	case !oneAddress(s.from):
		return "set MEDI_DIGEST_FROM, the sender, to one address such as Medi <digest@example.com>"
	case badPortal || portal.Scheme != "https":
		return "set MEDI_PUBLIC_URL to the site's https address alone, with no path, query or fragment"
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

// open builds the check and the collection over the emulators and Mailpit, or over Google and Resend with the job's
// service account.
func open(s settings, e endpoints) (checker, collector, error) {
	var mailer digest.Mailer
	var err error
	if !s.real {
		// First: it refuses a mail server that is not local before anything is read.
		if mailer, err = smtpmail.New(s.smtp, s.from, s.now); err != nil {
			return nil, nil, err
		}
	}
	client := firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore, BaseURL: e.firestore}
	accounts := authaccounts.Options{ProjectID: s.project, EmulatorHost: s.auth, BaseURL: e.identity}
	if s.real {
		tokens := firestorerest.NewMetadataTokens(nil, e.metadata, nil)
		client.Tokens, accounts.Tokens = tokens, tokens
	}
	store, err := firestorerest.New(client)
	if err != nil {
		return nil, nil, err
	}
	auth, err := authaccounts.New(accounts)
	if err != nil {
		return nil, nil, err
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, EmulatorHost: s.firestore, ClientOptions: e.invites})
	if err != nil {
		return nil, nil, err
	}
	if s.real {
		if mailer, err = alertjob.NewMailer(store, s.resendKey, s.from, s.now, s.logger, e.resend); err != nil {
			return nil, nil, err
		}
	}
	phone, err := alertjob.NewPhone(alertjob.PhoneOptions{Client: store, Invites: invites, PrivateKey: s.pushKey, Portal: s.portal,
		UserAgent: s.userAgent, Now: s.now, Logger: s.logger})
	if err != nil {
		return nil, nil, err
	}
	zones, err := timezone.NewService()
	if err != nil {
		return nil, nil, err
	}
	// Like the Areas page, the check keeps today's danger once a center has published tomorrow's forecast.
	issues := sources.Published{US: sources.NewUS(nac.NewClient(s.logger, s.userAgent)), Canada: sources.NewCanada(avcan.NewClient(s.logger, s.userAgent))}
	forecasts := avalanche.KeepToday(avalanche.NewAvalancheService(s.logger, s.userAgent, zones),
		savedday.New(firestorehistory.New(store, s.now), issues, s.now), zones, s.logger, s.now)
	return alertjob.New(alertjob.Options{Client: store, Invites: invites, Accounts: auth,
		Avalanche: forecasts.GetForecast, Zones: zones,
		Weather: alertjob.NewWeather(s.userAgent, zones, s.now, s.logger),
		Mailer:  mailer, Phone: phone, Portal: s.portal, Cutoff: s.cutoff, Now: s.now, Logger: s.logger}), newCollector(s, firestorelog.New(store)), nil
}

// newCollector reads Avalanche Canada's reports and CAIC's into the store the API and the digest serve them from.
// It knows nothing about who may read CAIC's: the API checks that when it serves them (ADR-0327).
func newCollector(s settings, store avalanchelog.Store) *avalanchelog.Collector {
	return avalanchelog.NewCollector(store, avalanchelog.CollectorOptions{
		Now: s.now, Logger: s.logger,
		Sources:  []avalanchelog.Source{avcanlog.New(avcan.NewClient(s.logger, s.userAgent), s.now)},
		Paged:    caiclog.New(caic.NewAPIClient(s.logger, s.userAgent), s.userAgent, s.now),
		PagedOff: !s.collectCAIC,
		Schedule: map[string]readschedule.Entry{
			avalanchelog.CAIC:            readschedule.Of(readschedule.CAICReports),
			avalanchelog.AvalancheCanada: readschedule.Of(readschedule.AvalancheCanadaReports),
		},
	})
}
