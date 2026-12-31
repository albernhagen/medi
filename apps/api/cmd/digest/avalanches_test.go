package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/digest"
)

// slowMonths is a source whose older months don't answer until release is closed.
type slowMonths struct{ release chan struct{} }

func (slowMonths) Source() avalanchelog.Source { return avalanchelog.Source{ID: "avcan"} }

func (s slowMonths) Collect(_ context.Context, _, to string) (avalanchelog.Collection, error) {
	if to != "" {
		<-s.release
	}
	return avalanchelog.Collection{}, nil
}

type runnerFunc func(ctx context.Context) (digest.Report, error)

func (f runnerFunc) Run(ctx context.Context) (digest.Report, error) { return f(ctx) }

func TestNightly_WaitsForTheOlderAvalancheReports(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	store := avalanchelog.NewMemoryStore()
	source := slowMonths{release: make(chan struct{})}
	now := func() time.Time { return time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC) }
	log := avalanchelog.NewService(logger, store, now, source)
	n := nightly{logger: logger, olderAvalanches: waitFor(log.Wait),
		digest: runnerFunc(func(ctx context.Context) (digest.Report, error) {
			_, err := log.Near(ctx, 51.3, -117.52, 7)
			return digest.Report{}, err
		}),
		// The older months answer only once the steps before the wait have run.
		backfill: func(context.Context) { time.AfterFunc(20*time.Millisecond, func() { close(source.release) }) },
	}
	if _, err := n.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, err := store.State(context.Background(), "avcan")
	if err != nil || state.BackfilledTo != "2026-10-20" || !state.LeaseUntil.IsZero() {
		t.Errorf("state = %+v, %v; want both older months in and the turn given up", state, err)
	}
}

func TestWaitFor_GivenTheTimeIsUp_ThenStopsWaiting(t *testing.T) {
	never := make(chan struct{})
	defer close(never)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	waitFor(func() { <-never })(ctx)
}

func TestNewService_WaitsForTheOlderAvalancheReports(t *testing.T) {
	t.Setenv("MEDI_APP_USERAGENT", testUserAgent)
	service, err := newService(settings{project: "demo-medi", firestore: "127.0.0.1:1", auth: "127.0.0.1:1", smtp: "127.0.0.1:1",
		from: "Medi <digest@medi.local>", portal: "http://localhost:3000", sendCap: 1, awdbCap: 1, userAgent: testUserAgent,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	n, ok := service.(nightly)
	if !ok || n.olderAvalanches == nil {
		t.Fatalf("service = %T with no wait for the older avalanche reports", service)
	}
	n.olderAvalanches(context.Background()) // nothing is being fetched, so it ends at once
}
