package readschedule

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, denver)
	if err != nil {
		panic(err)
	}
	return t
}

// runs is the job's start times from one time to another: 10 and 40 past each hour, as seen on a wall clock.
func runs(from, to string) []time.Time {
	var out []time.Time
	for t := at(from); !t.After(at(to)); t = t.Add(time.Minute) {
		if m := t.In(denver).Minute(); m == 10 || m == 40 {
			out = append(out, t)
		}
	}
	return out
}

// reads plays the job's runs against an entry. fails says which tries fail, counted from 1.
func reads(e Entry, when []time.Time, fails func(try int) bool) string {
	var m Memory
	var out []string
	for _, now := range when {
		if !e.Due(now, m) {
			continue
		}
		m = e.Tried(now, m)
		out = append(out, now.In(denver).Format("01-02 15:04"))
		if m.ReadAt = now; fails(len(out)) {
			m.ReadAt = time.Time{}
		}
	}
	return strings.Join(out, ", ")
}

func never(int) bool  { return false }
func always(int) bool { return true }

func TestDue_GivenTheReportsEntries_ThenOneReadADayAt510(t *testing.T) {
	for _, name := range []string{CAICReports, AvalancheCanadaReports} {
		if got := reads(Of(name), runs("2026-12-30 00:00", "2026-12-31 23:59"), never); got != "12-30 05:10, 12-31 05:10" {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestDue_GivenFailures_ThenTheNextRunTriesAgainAtMostThreeTimesADay(t *testing.T) {
	e, days := Of(CAICReports), runs("2026-12-30 00:00", "2026-12-31 23:59")
	if got := reads(e, days, always); got != "12-30 05:10, 12-30 05:40, 12-30 06:10, 12-31 05:10, 12-31 05:40, 12-31 06:10" {
		t.Errorf("all fail: %s", got)
	}
	if got := reads(e, days, func(try int) bool { return try == 1 }); got != "12-30 05:10, 12-30 05:40, 12-31 05:10" {
		t.Errorf("the first fails: %s", got)
	}
}

func TestDue_GivenTheFirstRunNeverStarted_ThenALaterOneReads(t *testing.T) {
	if got := reads(Of(CAICReports), runs("2026-12-30 14:00", "2026-12-30 23:59"), never); got != "12-30 14:10" {
		t.Errorf("read at %s", got)
	}
}

// Clocks go forward on 2027-03-14 and back on 2027-11-07. The read stays at 5:10 on the wall clock, once a day.
func TestDue_AcrossAClockChange(t *testing.T) {
	for name, days := range map[string][3]string{
		"forward": {"03-13", "03-14", "03-15"}, "back": {"11-06", "11-07", "11-08"},
	} {
		when := runs("2027-"+days[0]+" 00:00", "2027-"+days[2]+" 23:59")
		want := fmt.Sprintf("%s 05:10, %s 05:10, %s 05:10", days[0], days[1], days[2])
		if got := reads(Of(CAICReports), when, never); got != want {
			t.Errorf("%s: read at %s, want %s", name, got, want)
		}
		if got := reads(Of(CAICReports), when, always); strings.Count(got, ",") != 8 || !strings.Contains(got, days[1]+" 06:10, "+days[2]+" 05:10") {
			t.Errorf("%s, all fail: %s", name, got)
		}
	}
	// The hours that are missing or come twice. A window there opens once, and is read once.
	night := Entry{Zone: denver, Windows: []Window{{First: Clock{1, 30}, Last: Clock{2, 45}}}, MostTries: 3}
	if got := reads(night, runs("2027-03-14 00:00", "2027-03-14 23:59"), never); got != "03-14 01:40" {
		t.Errorf("clocks forward: %s", got)
	}
	if got := reads(night, runs("2027-11-07 00:00", "2027-11-07 23:59"), never); got != "11-07 01:40" {
		t.Errorf("clocks back: %s", got)
	}
}

// Two windows, each for an issue of its own, as for a text that comes out in the morning and the afternoon.
func TestDue_GivenAWindowForAnIssue_ThenItTriesUntilOneIsNewEnough(t *testing.T) {
	e := Entry{Zone: denver, MostTries: 5, Windows: []Window{
		{First: Clock{7, 0}, Last: Clock{9, 45}, Issued: &Clock{6, 0}},
		{First: Clock{16, 0}, Last: Clock{18, 45}, Issued: &Clock{15, 0}},
	}}
	morning, afternoon := at("2026-12-30 07:30"), at("2026-12-30 16:30")
	var m Memory
	var got []string
	for _, now := range runs("2026-12-30 00:00", "2026-12-31 07:59") {
		if !e.Due(now, m) {
			continue
		}
		got = append(got, now.Format("15:04"))
		m = e.Tried(now, m)
		m.ReadAt = now // a read that works, and may give an old issue
		for _, issue := range []time.Time{morning, afternoon} {
			if !issue.After(now) {
				m.IssuedAt = issue
			}
		}
	}
	if want := []string{"07:10", "07:40", "16:10", "16:40", "07:10", "07:40"}; !slices.Equal(got, want) {
		t.Errorf("read at %v, want %v", got, want)
	}
}

func TestDue_GivenOneEntryChanges_ThenOnlyItsReadsDo(t *testing.T) {
	day := runs("2026-12-30 00:00", "2026-12-30 23:59")
	before := table
	t.Cleanup(func() { table = before })
	table = slices.Clone(before)
	for i := range table {
		if table[i].Name == AvalancheCanadaReports {
			table[i].Windows, table[i].MostTries = []Window{{First: Clock{12, 0}, Last: Clock{13, 0}}}, 1
		}
	}
	if got := reads(Of(AvalancheCanadaReports), day, always); got != "12-30 12:10" {
		t.Errorf("the changed entry: %s", got)
	}
	if got := reads(Of(CAICReports), day, always); got != "12-30 05:10, 12-30 05:40, 12-30 06:10" {
		t.Errorf("the other entry: %s", got)
	}
}

func TestOf_GivenAnUnknownName_ThenItIsNeverDue(t *testing.T) {
	e := Of("nothing")
	for _, now := range runs("2026-12-30 00:00", "2026-12-30 23:59") {
		if e.Due(now, Memory{}) {
			t.Fatalf("due at %v", now)
		}
	}
	if m := e.Tried(at("2026-12-30 05:10"), Memory{}); m.Tries != 1 {
		t.Errorf("memory = %+v", m)
	}
}

// What a wrong line in the table would look like.
func TestTable_EveryEntryCanBeDue(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range table {
		if seen[e.Name] || e.Name == "" || e.Zone == nil || e.MostTries < 1 || len(e.Windows) == 0 || !reflect.DeepEqual(Of(e.Name), e) {
			t.Errorf("entry %+v", e)
		}
		seen[e.Name] = true
		for _, w := range e.Windows {
			if first, last := w.First.Hour*60+w.First.Minute, w.Last.Hour*60+w.Last.Minute; first >= last || first < 0 || last > 23*60+59 {
				t.Errorf("%s: window %+v", e.Name, w)
			}
		}
	}
}
