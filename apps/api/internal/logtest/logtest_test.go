package logtest_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"medi/internal/logtest"
)

// A line's own time can hold a number a test searches the log for: "99" (MEDI-852) or "37.9" (MEDI-987).
func TestHandlerLeavesOutTheTimeAndNothingElse(t *testing.T) {
	// The time of the line that failed on PR 865.
	at := time.Date(2027, 1, 1, 13, 55, 37, 986_000_000, time.UTC)
	line := func(r slog.Record) string {
		var out strings.Builder
		if err := logtest.Handler(&out).Handle(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	clean := slog.NewRecord(at, slog.LevelInfo, "a lookup failed", 0)
	if out := line(clean); strings.Contains(out, "37.9") {
		t.Errorf("the log holds the time: %s", out)
	}

	// A logged number or text stays, even under the time's own name, so a test still sees a leak.
	leaked := slog.NewRecord(at, slog.LevelWarn, "99 inches", 0)
	leaked.AddAttrs(slog.Float64("latitude", 37.9), slog.String("time", "8 to 14"))
	out := line(leaked)
	for _, text := range []string{"99 inches", "latitude=37.9", "8 to 14"} {
		if !strings.Contains(out, text) {
			t.Errorf("the log lost %q: %s", text, out)
		}
	}
}
