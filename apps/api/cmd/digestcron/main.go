// Command digestcron runs another command on the digest schedule (MEDI-171, ADR-0087): every
// interval from a start to an end time each day, in one time zone. The runtime image has no shell
// or cron, so compose runs this beside the digest command.
//
//	digestcron -- /app/digest -project demo-medi -smtp mailpit:1025
//
// The schedule comes from the environment, so changing it needs no code change:
//
//	MEDI_DIGEST_SCHEDULE_START     HH:MM, default 05:30
//	MEDI_DIGEST_SCHEDULE_END       HH:MM, default 07:30
//	MEDI_DIGEST_SCHEDULE_INTERVAL  whole minutes such as 15m, default 15m
//	MEDI_DIGEST_SCHEDULE_TIMEZONE  IANA zone, default America/Denver
//
// Each run logs its start and its end with the exit status and duration. A run that fails is
// logged and the schedule goes on. Runs never overlap: a run that outlasts a slot skips it.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"medi/internal/digestschedule"
)

// runTimeout bounds one run of the command. The digest has its own limit, 15 minutes once it reads
// forecasts (MEDI-174), so this one only stops a run that hangs.
const runTimeout = 16 * time.Minute

// stopGrace is how long a stopped command gets to end by itself; one email takes at most 10 seconds.
const stopGrace = 15 * time.Second

// nexter is what the loop needs from digestschedule.Window.
type nexter interface {
	Next(after time.Time) time.Time
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func env(getenv func(string) string, key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	logger := slog.New(slog.NewTextHandler(stdout, nil))
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: digestcron -- <command> [args...]")
		return 2
	}
	w, err := digestschedule.Parse(
		env(getenv, "MEDI_DIGEST_SCHEDULE_START", "05:30"),
		env(getenv, "MEDI_DIGEST_SCHEDULE_END", "07:30"),
		env(getenv, "MEDI_DIGEST_SCHEDULE_INTERVAL", "15m"),
		env(getenv, "MEDI_DIGEST_SCHEDULE_TIMEZONE", "America/Denver"),
	)
	if err != nil {
		fmt.Fprintln(stderr, "digestcron: bad schedule:", err)
		return 2
	}
	exe := func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, runTimeout)
		defer cancel()
		return runCommand(ctx, args, stdout, stderr)
	}
	loop(ctx, logger, w, time.Now, sleep, exe)
	return 0
}

// runCommand runs args until it ends. When ctx ends it asks the command to stop with SIGTERM, so the
// digest can finish the email it is sending (ADR-0090), and kills it only after stopGrace.
func runCommand(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
	return cmd.Run()
}

// sleep waits until t or until ctx ends, and reports whether t was reached.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// loop runs exe at each scheduled time until ctx ends.
func loop(ctx context.Context, logger *slog.Logger, w nexter, now func() time.Time, wait func(context.Context, time.Duration) bool, exe func(context.Context) error) {
	next := w.Next(now())
	logger.Info("digest schedule started", "next_run", next.Format(time.RFC3339))
	for {
		if !wait(ctx, next.Sub(now())) {
			logger.Info("digest schedule stopped")
			return
		}
		start := now()
		logger.Info("digest run started", "scheduled", next.Format(time.RFC3339))
		err := exe(ctx)
		if ctx.Err() != nil {
			logger.Info("digest run interrupted", "duration", now().Sub(start).String())
			return
		}
		if err != nil {
			logger.Error("digest run ended", "status", "failed", "error", err.Error(), "duration", now().Sub(start).String())
		} else {
			logger.Info("digest run ended", "status", "ok", "duration", now().Sub(start).String())
		}
		next = w.Next(now())
		logger.Info("digest next run", "next_run", next.Format(time.RFC3339))
	}
}
