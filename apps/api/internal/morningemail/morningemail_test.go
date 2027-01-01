package morningemail_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"medi/internal/morningemail"
	"medi/internal/morningemail/morningemailtest"
)

// words is settings as text, since two loads of one zone are not equal.
func words(s morningemail.Settings) string {
	if s.Zone == nil {
		return "none"
	}
	return s.SendAt.String() + " " + s.Zone.String() + " " + s.WaitUntil.String()
}

func parse(t *testing.T, sendAt, zone, waitUntil string) morningemail.Settings {
	t.Helper()
	s, err := morningemail.Parse(sendAt, zone, waitUntil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDefault_ThenItIs0600InDenverWithoutWaiting(t *testing.T) {
	if got := words(morningemail.Default()); got != "06:00 America/Denver 06:00" {
		t.Errorf("default = %s", got)
	}
}

func TestParse_GivenSettingsInRange_ThenTheyAreRead(t *testing.T) {
	for _, c := range []struct{ sendAt, zone, waitUntil, want string }{
		{"04:00", "America/Denver", "04:00", "04:00 America/Denver 04:00"},
		{"10:00", "Europe/Zurich", "14:00", "10:00 Europe/Zurich 14:00"},
		{"06:45", "America/Argentina/Buenos_Aires", "", "06:45 America/Argentina/Buenos_Aires 06:45"},
		{"06:45", "Etc/GMT+7", "07:00", "06:45 Etc/GMT+7 07:00"},
	} {
		if got := words(parse(t, c.sendAt, c.zone, c.waitUntil)); got != c.want {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
}

func TestParse_GivenAnythingElse_ThenErrInvalidThatNamesTheSettingAndNotItsValue(t *testing.T) {
	const zone = "America/Denver"
	for _, c := range []struct{ sendAt, zone, waitUntil, names string }{
		{"03:45", zone, "", "sendAt"},
		{"10:15", zone, "", "sendAt"},
		{"06:10", zone, "", "sendAt"},
		{"6:00", zone, "", "sendAt"},
		{"06:00:00", zone, "", "sendAt"},
		{"24:00", zone, "", "sendAt"},
		{"", zone, "", "sendAt"},
		{"06:00", "", "", "timeZone"},
		{"06:00", "Local", "", "timeZone"},
		{"06:00", "Mars/Olympus", "", "timeZone"},
		{"06:00", "../etc/passwd", "", "timeZone"},
		{"06:00", "America/Denver\n", "", "timeZone"},
		{"06:00", strings.Repeat("A", 65), "", "timeZone"},
		{"06:00", zone, "05:45", "waitUntil"},
		{"06:00", zone, "06:10", "waitUntil"},
		{"06:00", zone, "10:15", "waitUntil"},
		{"06:00", zone, "soon", "waitUntil"},
	} {
		got, err := morningemail.Parse(c.sendAt, c.zone, c.waitUntil)
		if !errors.Is(err, morningemail.ErrInvalid) || words(got) != "none" {
			t.Errorf("%q: %s, %v", c, words(got), err)
			continue
		}
		if detail := strings.TrimPrefix(err.Error(), morningemail.ErrInvalid.Error()+": "); !strings.HasPrefix(detail, c.names+" ") || strings.Contains(detail, "passwd") {
			t.Errorf("%q: %v, want %s named", c, err, c.names)
		}
	}
}

func TestSettings_GivenTheDaysTheClocksChange_ThenTheTimesAreTheClocks(t *testing.T) {
	s := parse(t, "06:00", "America/Denver", "07:30")
	for _, day := range []time.Time{time.Date(2027, 3, 14, 0, 0, 0, 0, s.Zone), time.Date(2027, 11, 7, 0, 0, 0, 0, s.Zone)} {
		at := func(h, m int) time.Time {
			return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, s.Zone).UTC()
		}
		if s.Due(at(5, 59)) || !s.Due(at(6, 0)) || !s.Due(at(12, 0)) || s.Due(at(12, 1)) {
			t.Errorf("%s: due from a time other than 06:00 to 12:00", day.Format(time.DateOnly))
		}
		if s.WaitOver(at(7, 29)) || !s.WaitOver(at(7, 30)) {
			t.Errorf("%s: the wait doesn't end at 07:30", day.Format(time.DateOnly))
		}
		if noon := s.Noon(at(6, 0)); !noon.Equal(at(12, 0)) || s.Day(at(6, 0)) != day.Format(time.DateOnly) {
			t.Errorf("noon %s, day %s", noon, s.Day(at(6, 0)))
		}
	}
}

// What the Alerts page says while the runs are from 05:30 to 07:30 in Denver: a send time more than 6 hours
// before 05:30 there gets no email, which is every morning time in a zone far enough ahead.
func TestSettings_GivenAZoneAheadOfDenver_ThenATimeOver6HoursBeforeTheFirstRunIsNeverDue(t *testing.T) {
	denver := parse(t, "06:00", "America/Denver", "").Zone
	for sendAt, want := range map[string]bool{
		"06:00": false, // 23:00 in Denver, 6 and a half hours before 05:30
		"06:30": true,  // 23:30 in Denver, 6 hours before
	} {
		s := parse(t, sendAt, "Europe/London", "")
		due := false
		for at := time.Date(2027, 1, 15, 5, 30, 0, 0, denver); at.Hour()*60+at.Minute() <= 7*60+30; at = at.Add(15 * time.Minute) {
			due = due || s.Due(at)
		}
		if due != want {
			t.Errorf("%s in London: due at a run %v, want %v", sendAt, due, want)
		}
	}
}

func TestEarliest_ThenTheSettingsWhoseMomentComesFirst(t *testing.T) {
	denver, east := parse(t, "06:00", "America/Denver", "08:00"), parse(t, "07:45", "America/New_York", "")
	same := parse(t, "08:00", "America/New_York", "")
	now := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	for want, list := range map[string][]morningemail.Settings{
		words(east):   {denver, east},
		words(denver): {denver, same}, // 08:00 in New York is 06:00 in Denver: the first one
		words(same):   {same, denver},
	} {
		if got := words(morningemail.Earliest(list, now)); got != want {
			t.Errorf("earliest = %s, want %s", got, want)
		}
	}
}

func TestService_GivenTheStore_ThenTheSavedSettingsTheDefaultsOrTheError(t *testing.T) {
	ctx, store := context.Background(), morningemailtest.NewStore()
	service := morningemail.NewService(store)
	if got, err := service.For(ctx, "uid-1"); err != nil || words(got) != words(morningemail.Default()) {
		t.Errorf("nothing saved: %s, %v", words(got), err)
	}
	if got, err := service.Set(ctx, "uid-1", "07:15", "Europe/Zurich", ""); err != nil || words(got) != "07:15 Europe/Zurich 07:15" {
		t.Errorf("set: %s, %v", words(got), err)
	}
	if _, err := service.Set(ctx, "uid-1", "07:20", "Europe/Zurich", ""); !errors.Is(err, morningemail.ErrInvalid) {
		t.Errorf("a bad time: %v", err)
	}
	if got, err := service.For(ctx, "uid-1"); err != nil || words(got) != "07:15 Europe/Zurich 07:15" {
		t.Errorf("for: %s, %v", words(got), err)
	}
	store.Err = morningemail.ErrStored
	if got, err := service.For(ctx, "uid-1"); !errors.Is(err, morningemail.ErrStored) || words(got) != words(morningemail.Default()) {
		t.Errorf("unreadable: %s, %v", words(got), err)
	}
	if _, err := service.Set(ctx, "uid-1", "07:15", "Europe/Zurich", ""); err == nil {
		t.Error("a failed save gave no error")
	}
}
