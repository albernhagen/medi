package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"medi/internal/digest"
	"medi/internal/snowpack"
)

// snowSource is one Alberta station's last days.
type snowSource struct{ err error }

func (s snowSource) Stations() ([]snowpack.NetworkStation, error) {
	return []snowpack.NetworkStation{{ID: "05BB803"}}, nil
}

func (s snowSource) RecentReadings(context.Context, string) ([]snowpack.DailyReading, error) {
	return []snowpack.DailyReading{{Date: "2026-12-29", WaterMM: 179, ReadAt: time.Date(2026, 12, 30, 6, 45, 0, 0, time.UTC)}}, s.err
}

type snowStore struct {
	saved []snowpack.DailyReading
	err   error
}

func (s *snowStore) Range(context.Context, string, string, string, string) ([]snowpack.DailyReading, error) {
	return nil, s.err
}

func (s *snowStore) Put(_ context.Context, _, _ string, r []snowpack.DailyReading) error {
	s.saved = append(s.saved, r...)
	return nil
}

func TestNightly_SavesAlbertasSnowWaterAfterTheEmails(t *testing.T) {
	want := digest.Report{Invited: 2, Sent: 2}
	for name, tt := range map[string]struct {
		source snowSource
		store  snowStore
		saved  int
	}{
		"a run that works":        {saved: 1},
		"a station that fails":    {source: snowSource{err: errors.New("status 503")}},
		"a store that can't read": {store: snowStore{err: errors.New("firestore answered 503")}},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			logger := slog.New(slog.DiscardHandler)
			step := snowWaterStep{source: tt.source, store: &tt.store, logger: logger,
				now: func() time.Time { return time.Date(2026, 12, 30, 12, 30, 0, 0, time.UTC) }}
			n := nightly{digest: stubRunner{report: want, ran: &ran}, logger: logger,
				water: func(context.Context) { ran = append(ran, "water") },
				snowWater: func(ctx context.Context) {
					if d, ok := ctx.Deadline(); !ok || time.Until(d) > snowWaterTimeout {
						t.Error("the step has no 30-second limit")
					}
					ran = append(ran, "snow water")
					step.run(ctx)
				}}
			got, err := n.Run(context.Background())
			if err != nil || got != want {
				t.Errorf("report %+v, err %v; want the digest's own", got, err)
			}
			if len(ran) != 3 || ran[0] != "digest" || ran[2] != "snow water" {
				t.Errorf("ran %v", ran)
			}
			if len(tt.store.saved) != tt.saved {
				t.Errorf("saved %v, want %d days", tt.store.saved, tt.saved)
			}
		})
	}
}
