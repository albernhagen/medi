package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeWindow struct{ times []time.Time }

func (f *fakeWindow) Next(time.Time) time.Time {
	t := f.times[0]
	if len(f.times) > 1 {
		f.times = f.times[1:]
	}
	return t
}

func TestLoopLogsStartAndEndOfEachRun(t *testing.T) {
	base := time.Date(2026, 12, 27, 5, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	waits := 0
	wait := func(ctx context.Context, d time.Duration) bool {
		waits++
		if waits > 2 {
			cancel()
			return false
		}
		return true
	}
	exe := func(context.Context) error {
		calls++
		if calls == 2 {
			return errors.New("exit status 1")
		}
		return nil
	}
	w := &fakeWindow{times: []time.Time{base.Add(30 * time.Minute)}}
	loop(ctx, logger, w, func() time.Time { return base }, wait, exe)
	out := buf.String()
	if calls != 2 {
		t.Fatalf("ran %d times, want 2", calls)
	}
	for _, want := range []string{"digest run started", "digest run ended", "status=ok", "status=failed", "digest schedule stopped"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
}

func TestRunCommandGivenAStop_ThenTheCommandCanFinishCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &stopOnReady{stop: cancel}
	script := `trap 'echo finished; exit 0' TERM; echo ready; while :; do sleep 0.05; done`
	err := runCommand(ctx, []string{"sh", "-c", script}, out, io.Discard)
	if !strings.Contains(out.buf.String(), "finished") {
		t.Fatalf("err = %v, output %q; want the command to finish its work", err, out.buf.String())
	}
}

// stopOnReady calls stop once the command has written "ready".
type stopOnReady struct {
	buf  bytes.Buffer
	stop func()
}

func (w *stopOnReady) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if strings.Contains(w.buf.String(), "ready") {
		w.stop()
	}
	return n, err
}

func TestRunRejectsBadSchedule(t *testing.T) {
	var out, errb bytes.Buffer
	getenv := func(k string) string {
		if k == "MEDI_DIGEST_SCHEDULE_INTERVAL" {
			return "soon"
		}
		return ""
	}
	if code := run(context.Background(), []string{"--", "true"}, getenv, &out, &errb); code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "bad schedule") {
		t.Fatalf("stderr: %s", errb.String())
	}
}

func TestRunNeedsACommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), nil, func(string) string { return "" }, &out, &errb); code != 2 {
		t.Fatalf("code %d, want 2", code)
	}
}
