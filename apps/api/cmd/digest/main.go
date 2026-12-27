// Command digest sends the daily email (MEDI-170, ADR-0081): one plain-text email to each invited
// user with at least one saved area, listing those areas. This first version runs only against the
// local stack: the Firestore and Auth emulators for the data and Mailpit for the mail.
//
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
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"medi/internal/areas/firestoreareas"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/digest/authaccounts"
	"medi/internal/digest/firestoresent"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
	"medi/internal/timezone"
)

// timeout bounds one run, every call included. Each person costs one Auth lookup, one areas read
// and one send, each with its own shorter timeout.
const timeout = 5 * time.Minute

// settings is what the command was told, after its checks.
type settings struct {
	project   string
	firestore string // FIRESTORE_EMULATOR_HOST
	auth      string // FIREBASE_AUTH_EMULATOR_HOST
	smtp      string
	from      string
	sendCap   int
	userAgent string        // MEDI_APP_USERAGENT, for the avalanche sources
	cutoff    time.Duration // MEDI_DIGEST_SCHEDULE_END, as time after midnight in Denver
	logger    *slog.Logger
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
	cutoff, cutoffErr := time.Parse("15:04", cutoffText)
	s := settings{
		project:   strings.TrimSpace(*project),
		firestore: strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST")),
		auth:      strings.TrimSpace(getenv("FIREBASE_AUTH_EMULATOR_HOST")),
		smtp:      strings.TrimSpace(*smtpAddr),
		from:      strings.TrimSpace(*from),
		sendCap:   *sendCap,
		userAgent: strings.TrimSpace(getenv("MEDI_APP_USERAGENT")),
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
	case s.userAgent == "":
		fmt.Fprintln(stderr, "digest: set MEDI_APP_USERAGENT, the User-Agent for the avalanche forecast sources (a contact URL, never a personal email). Nothing was sent.")
		return 2
	case cutoffErr != nil:
		fmt.Fprintf(stderr, "digest: MEDI_DIGEST_SCHEDULE_END %q is not HH:MM. Nothing was sent.\n", cutoffText)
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

// newService wires the real adapters: the invite list and saved areas from the Firestore emulator,
// account lookups from the Auth emulator, sent records in the Firestore emulator, mail to Mailpit,
// and avalanche forecasts from avalanche.org and Avalanche Canada.
func newService(s settings) (runner, error) {
	return buildService(s, func() (digest.Avalanche, error) {
		// The time zone lookup tells a Canadian point from a US one, as in the API.
		tz, err := timezone.NewService()
		if err != nil {
			return nil, err
		}
		return avalancheLookup{avalanche.NewAvalancheService(s.logger, s.userAgent, tz)}, nil
	})
}

// buildService wires the Firestore, Auth and mail adapters around the given avalanche lookup. It
// opens the avalanche lookup last, so a bad setting fails before the time zone data loads.
func buildService(s settings, openAvalanche func() (digest.Avalanche, error)) (runner, error) {
	mailer, err := smtpmail.New(s.smtp, s.from, time.Now)
	if err != nil {
		return nil, err
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: s.firestore})
	if err != nil {
		return nil, err
	}
	accounts, err := authaccounts.New(authaccounts.Options{ProjectID: s.project, EmulatorHost: s.auth})
	if err != nil {
		return nil, err
	}
	av, err := openAvalanche()
	if err != nil {
		return nil, err
	}
	return digest.NewService(invites, accounts, savedAreas{firestoreareas.New(client)}, firestoresent.New(client, time.Now),
		mailer, s.logger, digest.Options{SendCap: s.sendCap, Avalanche: av, Cutoff: s.cutoff}), nil
}
