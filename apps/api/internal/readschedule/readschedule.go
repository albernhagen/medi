// Package readschedule says when Medi reads a source that publishes about once a day (MEDI-913, ADR-0939). The
// table below has one entry for each thing Medi reads. The functions are pure: the caller gives the clock and
// what it remembers of the reads before, and does the reading.
package readschedule

import (
	"time"
	_ "time/tzdata" // the zones of the table, also where the system has no zone files
)

// The things Medi reads on a schedule.
const (
	CAICReports            = "caic reports"
	AvalancheCanadaReports = "avalanche-canada reports"
)

// table is the whole schedule. To tune one source, change its line: no entry uses another's. The job that reads
// runs at 10 and 40 past each hour, and asks here once its alerts are sent. So give a window's last try a few
// minutes more than that run's start.
var table = []Entry{
	{Name: CAICReports, Zone: denver, Windows: []Window{{First: Clock{5, 10}, Last: endOfDay}}, MostTries: 3},
	{Name: AvalancheCanadaReports, Zone: denver, Windows: []Window{{First: Clock{5, 10}, Last: endOfDay}}, MostTries: 3},
}

// endOfDay as a window's last try lets a later run make up for one that never started.
var endOfDay = Clock{23, 59}

var denver = zone("America/Denver")

func zone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err) // time/tzdata is embedded, so only a wrong name does this, at every start
	}
	return loc
}

// Clock is a time of day.
type Clock struct{ Hour, Minute int }

// on is the clock time on a day. When the clocks go forward over it, it is the same time an hour later.
func (c Clock) on(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), c.Hour, c.Minute, 0, 0, day.Location())
}

// Window is a part of the day in which one thing is looked for.
type Window struct {
	// First and Last are the first and the last minute a try may start in.
	First, Last Clock
	// Issued is the time of day an issue must be newer than to count as found. Nil means that any read which
	// worked since First is enough.
	Issued *Clock
}

// Entry is when one thing is read.
type Entry struct {
	Name string
	// Zone is the time zone of the windows, and the one a day of tries is counted in.
	Zone    *time.Location
	Windows []Window
	// MostTries is how many reads may start in a day, over all windows.
	MostTries int
}

// Memory is what the caller remembers between two runs.
type Memory struct {
	// ReadAt is when the last read that worked started, and zero when the one after it failed.
	ReadAt time.Time
	// IssuedAt is when the newest issue that was read came out. Only a window with Issued uses it.
	IssuedAt time.Time
	// TriedAt is when the last read started, and Tries how many had started by then that day, itself included.
	TriedAt time.Time
	Tries   int
}

// Of returns the entry with a name. One that isn't in the table is never due.
func Of(name string) Entry {
	for _, e := range table {
		if e.Name == name {
			return e
		}
	}
	return Entry{Name: name}
}

// Due reports whether a read should start now: a window is open, what it looks for is not found yet, and the day
// has a try left.
func (e Entry) Due(now time.Time, m Memory) bool {
	if e.triesOn(now, m) >= e.MostTries {
		return false
	}
	local := now.In(e.Zone)
	for _, w := range e.Windows {
		first, last := w.First.on(local), w.Last.on(local).Add(time.Minute)
		if !now.Before(first) && now.Before(last) && !w.found(local, first, m) {
			return true
		}
	}
	return false
}

func (w Window) found(day, first time.Time, m Memory) bool {
	if w.Issued != nil {
		return m.IssuedAt.After(w.Issued.on(day))
	}
	return !m.ReadAt.Before(first)
}

// Tried is what to remember when a read starts.
func (e Entry) Tried(now time.Time, m Memory) Memory {
	m.Tries, m.TriedAt = e.triesOn(now, m)+1, now
	return m
}

// triesOn is how many tries were made on now's day.
func (e Entry) triesOn(now time.Time, m Memory) int {
	if e.Zone == nil || m.TriedAt.IsZero() || m.TriedAt.In(e.Zone).Format(time.DateOnly) != now.In(e.Zone).Format(time.DateOnly) {
		return 0
	}
	return m.Tries
}
