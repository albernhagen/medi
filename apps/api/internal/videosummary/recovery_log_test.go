package videosummary

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// MEDI-852: the log test searches every line for "99", and a line's own time can hold it.
func TestLogHandler_LeavesOutTheTimeAndNothingElse(t *testing.T) {
	// The time of the line that failed on PR 787.
	at := time.Date(2026, 12, 31, 20, 58, 17, 799_000_000, time.UTC)
	line := func(r slog.Record) string {
		var out strings.Builder
		if err := logHandler(&out).Handle(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	clean := slog.NewRecord(at, slog.LevelInfo, "a county is done", 0)
	if out := line(clean); strings.Contains(out, "99") {
		t.Errorf("the log holds the time: %s", out)
	}

	// A written amount or quote stays, even under the time's own name, so the log test still sees it.
	leaked := slog.NewRecord(at, slog.LevelWarn, "99 inches", 0)
	leaked.AddAttrs(slog.String("time", "8 to 14"), slog.String("quote", "zebra snow"))
	out := line(leaked)
	for _, text := range []string{"99 inches", "8 to 14", "zebra snow"} {
		if !strings.Contains(out, text) {
			t.Errorf("the log lost %q: %s", text, out)
		}
	}
}
