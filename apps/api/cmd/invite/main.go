// Command invite adds, removes or lists the emails on Medi's invite list in Firestore (MEDI-94,
// ADR-0066). It needs an explicit project ID and prints which project it changed:
//
//	invite -project demo-medi add friend@example.com
//	invite -project demo-medi remove friend@example.com
//	invite -project demo-medi list
//
// With FIRESTORE_EMULATOR_HOST set it uses the emulator, and only for a demo- project. Without it
// it calls Google's Firestore with GOOGLE_OAUTH_ACCESS_TOKEN, for example
// `GOOGLE_OAUTH_ACCESS_TOKEN=$(gcloud auth print-access-token)`.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites"
)

// timeout bounds one run, every Firestore call included.
const timeout = 30 * time.Second

// maxEmailLength is the longest address SMTP allows.
const maxEmailLength = 254

// store is what the command needs from firestoreinvites.Store.
type store interface {
	Add(ctx context.Context, email string) error
	Remove(ctx context.Context, email string) (bool, error)
	List(ctx context.Context) ([]string, error)
}

// target is where the command makes its change.
type target struct {
	project      string
	emulatorHost string
}

func (t target) String() string {
	if t.emulatorHost != "" {
		return fmt.Sprintf("project %s (Firestore emulator at %s)", t.project, t.emulatorHost)
	}
	return "project " + t.project
}

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr, newStore))
}

func newStore(t target, getenv func(string) string) (store, error) {
	opts := firestoreinvites.Options{ProjectID: t.project, EmulatorHost: t.emulatorHost}
	if t.emulatorHost == "" {
		token := strings.TrimSpace(getenv("GOOGLE_OAUTH_ACCESS_TOKEN"))
		if token == "" {
			return nil, errors.New("set GOOGLE_OAUTH_ACCESS_TOKEN, for example to $(gcloud auth print-access-token), or FIRESTORE_EMULATOR_HOST for the local emulator")
		}
		opts.Tokens = firestoreinvites.StaticToken(token)
		opts.UserProject = t.project
	}
	return firestoreinvites.New(opts)
}

const usage = `usage: invite -project <id> add <email> | remove <email> | list`

// run is the whole command; it returns the exit code. It checks every argument before it makes the
// store, so a bad command changes nothing.
func run(args []string, getenv func(string) string, stdout, stderr io.Writer, open func(target, func(string) string) (store, error)) int {
	flags := flag.NewFlagSet("invite", flag.ContinueOnError)
	flags.SetOutput(stderr)
	project := flags.String("project", "", "the Firebase/GCP project ID to change (required)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	t := target{project: strings.TrimSpace(*project), emulatorHost: strings.TrimSpace(getenv("FIRESTORE_EMULATOR_HOST"))}
	if t.project == "" {
		fmt.Fprintln(stderr, "invite: -project is required, so you always say which project you change. Nothing was changed.")
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if t.emulatorHost != "" && !strings.HasPrefix(t.project, "demo-") {
		fmt.Fprintf(stderr, "invite: FIRESTORE_EMULATOR_HOST is set, so -project must be a demo- project; got %q. Nothing was changed.\n", t.project)
		return 2
	}
	if t.emulatorHost == "" && strings.HasPrefix(t.project, "demo-") {
		fmt.Fprintf(stderr, "invite: %q is a demo- project, which exists only on the emulator: set FIRESTORE_EMULATOR_HOST (127.0.0.1:8081 with compose). Nothing was changed.\n", t.project)
		return 2
	}

	rest := flags.Args()
	if len(rest) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	command, rest := rest[0], rest[1:]
	var email string
	switch command {
	case "add", "remove":
		if len(rest) != 1 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		var err error
		if email, err = checkEmail(rest[0]); err != nil {
			fmt.Fprintf(stderr, "invite: %v. Nothing was changed.\n", err)
			return 2
		}
	case "list":
		if len(rest) != 0 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
	default:
		fmt.Fprintf(stderr, "invite: unknown command %q\n%s\n", command, usage)
		return 2
	}

	s, err := open(t, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "invite: %v. Nothing was changed.\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	switch command {
	case "add":
		if err := s.Add(ctx, email); err != nil {
			fmt.Fprintf(stderr, "invite: could not add the invite in %s: %v\n", t, err)
			return 1
		}
		fmt.Fprintf(stdout, "Invited %s in %s.\n", email, t)
	case "remove":
		removed, err := s.Remove(ctx, email)
		if err != nil {
			fmt.Fprintf(stderr, "invite: could not remove the invite in %s: %v\n", t, err)
			return 1
		}
		if !removed {
			fmt.Fprintf(stdout, "%s was not invited in %s; nothing changed.\n", email, t)
			return 0
		}
		fmt.Fprintf(stdout, "Removed %s from the invite list in %s. The API refuses it within %v.\n", email, t, auth.InviteCacheTTL)
	case "list":
		emails, err := s.List(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "invite: could not list the invites in %s: %v\n", t, err)
			return 1
		}
		for _, e := range emails {
			fmt.Fprintln(stdout, e)
		}
		fmt.Fprintf(stdout, "%d invited in %s.\n", len(emails), t)
	}
	return 0
}

// checkEmail returns the normalised email, or why it is not one.
func checkEmail(raw string) (string, error) {
	email := auth.NormaliseEmail(raw)
	local, domain, ok := strings.Cut(email, "@")
	switch {
	case email == "":
		return "", errors.New("the email is empty")
	case len(email) > maxEmailLength:
		return "", fmt.Errorf("the email is over %d characters", maxEmailLength)
	case !ok || local == "" || domain == "" || strings.Contains(domain, "@"):
		return "", fmt.Errorf("%q is not an email address", raw)
	case strings.ContainsAny(email, " \t\r\n"):
		return "", fmt.Errorf("%q has a space in it", raw)
	}
	return email, nil
}
