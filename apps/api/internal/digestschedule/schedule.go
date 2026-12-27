// Package digestschedule works out when the digest job runs: every Interval from Start to End
// (both inclusive) each day, in one time zone. It is pure: it never reads the clock.
package digestschedule

import (
	"fmt"
	"strings"
	"time"
)

// Window is a daily run window.
type Window struct {
	startMin int // minutes after local midnight
	endMin   int
	interval int // minutes
	loc      *time.Location
}

// Parse builds a Window from "HH:MM" start and end, an interval such as "15m" (whole minutes, at
// least 1m, at most 24h) and an IANA zone such as "America/Denver".
func Parse(start, end, interval, zone string) (Window, error) {
	s, err := parseClock(start)
	if err != nil {
		return Window{}, fmt.Errorf("start: %w", err)
	}
	e, err := parseClock(end)
	if err != nil {
		return Window{}, fmt.Errorf("end: %w", err)
	}
	if e < s {
		return Window{}, fmt.Errorf("end %s is before start %s", end, start)
	}
	d, err := time.ParseDuration(strings.TrimSpace(interval))
	if err != nil {
		return Window{}, fmt.Errorf("interval: %w", err)
	}
	if d < time.Minute || d > 24*time.Hour || d%time.Minute != 0 {
		return Window{}, fmt.Errorf("interval %s must be whole minutes, from 1m to 24h", interval)
	}
	zone = strings.TrimSpace(zone)
	if zone == "" {
		return Window{}, fmt.Errorf("time zone is empty")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return Window{}, fmt.Errorf("time zone: %w", err)
	}
	return Window{startMin: s, endMin: e, interval: int(d / time.Minute), loc: loc}, nil
}

func parseClock(v string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("%q is not HH:MM", v)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Next returns the first run time strictly after the given time.
func (w Window) Next(after time.Time) time.Time {
	local := after.In(w.loc)
	// Today and tomorrow are enough: tomorrow always has the first slot.
	for day := 0; day <= 1; day++ {
		d := local.AddDate(0, 0, day)
		for m := w.startMin; m <= w.endMin; m += w.interval {
			t := time.Date(d.Year(), d.Month(), d.Day(), m/60, m%60, 0, 0, w.loc)
			if t.After(after) {
				return t
			}
		}
	}
	// Unreachable for a valid window; fall back to a day later than now.
	return after.Add(24 * time.Hour)
}
