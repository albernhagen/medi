package digestschedule

import (
	"testing"
	"time"
)

func denver(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestNext(t *testing.T) {
	loc := denver(t)
	w, err := Parse("05:30", "07:30", "15m", "America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	at := func(m time.Month, d, h, min int) time.Time { return time.Date(2026, m, d, h, min, 0, 0, loc) }
	tests := []struct {
		name  string
		after time.Time
		want  time.Time
	}{
		{"before the window", at(12, 27, 3, 0), at(12, 27, 5, 30)},
		{"on a slot goes to the next", at(12, 27, 5, 30), at(12, 27, 5, 45)},
		{"between slots", at(12, 27, 6, 7), at(12, 27, 6, 15)},
		{"the last slot is included", at(12, 27, 7, 16), at(12, 27, 7, 30)},
		{"after the window goes to tomorrow", at(12, 27, 7, 30), at(12, 28, 5, 30)},
		{"works from UTC input", at(12, 27, 5, 31).UTC(), at(12, 27, 5, 45)},
		{"across a month end", at(12, 31, 20, 0), at(1, 1, 5, 30).AddDate(1, 0, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := w.Next(tt.after); !got.Equal(tt.want) {
				t.Fatalf("Next(%v) = %v, want %v", tt.after, got, tt.want)
			}
		})
	}
}

func TestNextFollowsConfig(t *testing.T) {
	loc := denver(t)
	w, err := Parse("08:00", "08:20", "10m", "America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	got := w.Next(time.Date(2026, 12, 27, 8, 1, 0, 0, loc))
	if want := time.Date(2026, 12, 27, 8, 10, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNextSpringForward(t *testing.T) {
	loc := denver(t)
	// 2027-03-14: clocks jump from 02:00 to 03:00 in Denver. A 02:30 slot has no real time.
	w, err := Parse("01:30", "03:30", "30m", "America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	got := w.Next(time.Date(2027, 3, 14, 1, 30, 0, 0, loc))
	if !got.After(time.Date(2027, 3, 14, 1, 30, 0, 0, loc)) {
		t.Fatalf("Next went backwards: %v", got)
	}
}

func TestParseRejects(t *testing.T) {
	tests := []struct{ name, start, end, interval, zone string }{
		{"bad start", "5:3x", "07:30", "15m", "America/Denver"},
		{"bad end", "05:30", "25:00", "15m", "America/Denver"},
		{"end before start", "07:30", "05:30", "15m", "America/Denver"},
		{"zero interval", "05:30", "07:30", "0s", "America/Denver"},
		{"seconds interval", "05:30", "07:30", "90s", "America/Denver"},
		{"not a duration", "05:30", "07:30", "often", "America/Denver"},
		{"unknown zone", "05:30", "07:30", "15m", "Mars/Base"},
		{"empty zone", "05:30", "07:30", "15m", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse(tt.start, tt.end, tt.interval, tt.zone); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
