package alertcheck_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/auth"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/push"
)

const friend = "friend@example.com"

// world is everything around the check, in memory.
type world struct {
	mu        sync.Mutex
	invited   []string
	removed   bool // Find answers not invited, though List still had them
	accounts  map[string][]string
	areas     map[string][]alertcheck.Area
	zones     map[float64]string // by latitude; America/Denver otherwise
	forecasts map[float64]*avalanche.AvalancheForecast
	readErr   error
	reads     int
	claims    map[alertcheck.Key]float64 // the inches each was given
	claimErr  error
	noDevices bool
	snow      map[string]alertcheck.SnowRange
	snowReads int
	snowErr   error
	warnings  map[float64][]alertcheck.WeatherWarning // by latitude
	warnReads int
	warnErr   error
	warnTakes time.Duration
	mail      []digest.Message
	mailErr   error
	pushed    []push.Message
	pushedTo  []string
	pushErr   error
	now       time.Time
	log       bytes.Buffer
}

func (w *world) List(context.Context) ([]string, error) { return w.invited, nil }
func (w *world) Find(context.Context, string) (auth.Invite, bool, error) {
	return auth.Invite{}, !w.removed, nil
}
func (w *world) UserIDs(_ context.Context, email string) ([]string, error) {
	if email == "broken@example.com" {
		return nil, errors.New("auth answered 503")
	}
	return w.accounts[email], nil
}

type areaList struct{ *world }

func (l areaList) List(_ context.Context, uid string) ([]alertcheck.Area, error) {
	return l.areas[uid], nil
}

func (w *world) GetTimezone(lat, _ float64) (string, error) {
	if zone, ok := w.zones[lat]; ok {
		return zone, nil
	}
	return "America/Denver", nil
}

func (w *world) forecast(lat, _ float64) (*avalanche.AvalancheForecast, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	if w.readErr != nil {
		return nil, w.readErr
	}
	f, ok := w.forecasts[lat]
	if !ok {
		return nil, avalanche.ErrNoZone
	}
	return f, nil
}

func (w *world) Sent(_ context.Context, k alertcheck.Key) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, sent := w.claims[k]
	return sent, nil
}

func (w *world) Inches(_ context.Context, k alertcheck.Key) (float64, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	inches, sent := w.claims[k]
	return inches, sent, nil
}

func (w *world) Claim(_ context.Context, k alertcheck.Key, inches float64) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.claimErr != nil {
		return false, w.claimErr
	}
	if _, sent := w.claims[k]; sent {
		return false, nil
	}
	w.claims[k] = inches
	return true, nil
}

func (w *world) Release(_ context.Context, k alertcheck.Key) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.claims, k)
	return nil
}

func (w *world) Send(_ context.Context, m digest.Message) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.mailErr == nil {
		w.mail = append(w.mail, m)
	}
	return w.mailErr
}

func (w *world) HasDevices(context.Context, string) (bool, error) { return !w.noDevices, nil }
func (w *world) Notify(_ context.Context, to auth.User, m push.Message) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pushErr == nil {
		w.pushed, w.pushedTo = append(w.pushed, m), append(w.pushedTo, to.UID)
	}
	return w.pushErr
}

func (w *world) Next24h(_ context.Context, a alertcheck.Area) (*alertcheck.SnowRange, error) {
	w.snowReads++
	if w.snowErr != nil {
		return nil, w.snowErr
	}
	if r, ok := w.snow[a.Name]; ok {
		return &r, nil
	}
	return nil, nil
}

func (w *world) Warnings(lat, _ float64) ([]alertcheck.WeatherWarning, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.warnReads++
	w.now = w.now.Add(w.warnTakes)
	return w.warnings[lat], w.warnErr
}

func newWorld() *world {
	return &world{invited: []string{friend}, accounts: map[string][]string{friend: {"uid-1"}}, areas: map[string][]alertcheck.Area{},
		forecasts: map[float64]*avalanche.AvalancheForecast{}, claims: map[alertcheck.Key]float64{},
		warnings: map[float64][]alertcheck.WeatherWarning{}, now: at(9, 0)}
}

func (w *world) service() *alertcheck.Service {
	return alertcheck.NewService(alertcheck.Options{Invites: w, Accounts: w, Areas: areaList{w}, Avalanche: w.forecast, Zones: w,
		Sent: w, Mailer: w, Phone: w, Snow: w, Warnings: w, Portal: "https://medi.example", Now: func() time.Time { return w.now },
		Logger: slog.New(slog.NewTextHandler(&w.log, nil))})
}

func (w *world) check(t *testing.T) alertcheck.Report {
	t.Helper()
	r, err := w.service().Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func at(hour, minute int) time.Time {
	zone, _ := time.LoadLocation("America/Denver")
	return time.Date(2026, 12, 30, hour, minute, 0, 0, zone)
}

type on = map[alerts.Type]alerts.Choice

// area is a saved area with every alert off but those in choices.
func area(name string, lat float64, choices on) alertcheck.Area {
	all := alerts.Choices{}
	for t := range (alerts.Changes{}).Choices() {
		all[t] = choices[t]
	}
	return alertcheck.Area{ID: "id-" + name, Name: name, Latitude: lat, Longitude: -107.7, Choices: all}
}

// rated is a center's forecast published at from, valid for 24 hours, with one level today and tomorrow.
func rated(from time.Time, today, tomorrow avalanche.DangerLevel) *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Name: "Colorado Avalanche Information Center"}, Kind: avalanche.KindForecast,
		PublishedTime: from, ExpiresTime: from.Add(24 * time.Hour), DangerRatings: []avalanche.DangerRating{
			{ValidDay: "current", Upper: today, Middle: today, Lower: today}, {ValidDay: "tomorrow", Upper: tomorrow, Middle: tomorrow, Lower: tomorrow}}}
}

var (
	both      = alerts.Choice{Email: true, Phone: true, Level: 3}
	phoneOnly = alerts.Choice{Phone: true}
)

func TestRun_GivenDangerAtTheLevel_ThenOneAlertByEachRouteUntilItRises(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Red Mountain Pass", 37.9, on{alerts.Danger: both})}
	w.forecasts[37.9] = rated(at(6, 0), 3, 2)
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v", r)
	}
	want := push.Message{Title: "Red Mountain Pass", Navigate: "https://medi.example/forecast?latitude=37.9&longitude=-107.7", TTL: 6 * time.Hour,
		Urgency: push.UrgencyHigh, Body: "Avalanche danger today 3 Considerable, tomorrow 2 Moderate. From Colorado Avalanche Information Center."}
	if w.pushed[0] != want {
		t.Errorf("notification %+v", w.pushed[0])
	}
	m := w.mail[0]
	if m.To != friend || m.Subject != "Medi alert: Red Mountain Pass" {
		t.Errorf("email to %q, subject %q", m.To, m.Subject)
	}
	for _, part := range []string{m.Body, strings.ReplaceAll(m.HTML, "&amp;", "&")} {
		for _, text := range []string{"Red Mountain Pass", "Avalanche danger today 3 Considerable, tomorrow 2 Moderate.",
			"From Colorado Avalanche Information Center.", want.Navigate, "https://medi.example/notifications"} {
			if !strings.Contains(part, text) {
				t.Errorf("the email lacks %q:\n%s", text, part)
			}
		}
	}

	w.now = at(12, 0)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("the same day and level again: %+v", r)
	}
	w.forecasts[37.9] = rated(at(6, 0), 3, 4)
	if r := w.check(t); r.Emails != 1 || r.Notifications != 1 {
		t.Errorf("a rise to 4: %+v", r)
	}
	w.forecasts[37.9] = rated(at(6, 0), 3, 3)
	w.areas["uid-1"][0].Choices[alerts.Danger] = both
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("a fall back to 3: %+v", r)
	}
	w.now = at(9, 0).AddDate(0, 0, 1)
	w.forecasts[37.9] = rated(at(6, 0).AddDate(0, 0, 1), 3, 3)
	if r := w.check(t); r.Emails != 1 || r.Notifications != 1 {
		t.Errorf("the next day: %+v", r)
	}
}

func TestRun_GivenAFallToALevelNeverTold_ThenNothing(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both})}
	w.forecasts[40.6] = rated(at(6, 0), 4, 3)
	w.check(t)
	w.forecasts[40.6] = rated(at(6, 0), 3, 3)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("a fall from 4 to 3 the same day: %+v", r)
	}
}

func TestRun_GivenAWarningAndANewForecast_ThenEachOnceAndGrouped(t *testing.T) {
	w := newWorld()
	all := on{alerts.Danger: both, alerts.AvalancheWarning: both, alerts.NewForecast: both}
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, all), area("Brighton", 40.7, all)}
	f := rated(at(6, 0), 4, 4)
	f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, ID: "7", Content: "Avoid all avalanche terrain."}}
	w.forecasts[40.6], w.forecasts[40.7] = f, f
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("report %+v, want one email and one notification an area", r)
	}
	if m := w.mail[0]; m.Subject != "Medi alerts: 2 areas" || strings.Count(m.Body, "Avalanche warning in effect.") != 2 ||
		strings.Count(m.Body, "New avalanche forecast, published Wed Dec 30, 6:00 AM MST.") != 2 || strings.Contains(m.Body+m.HTML, "Avoid") {
		t.Errorf("email %q:\n%s", m.Subject, m.Body)
	}
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("again: %+v", r)
	}
	newer := *f
	newer.PublishedTime = at(8, 0)
	w.forecasts[40.6] = &newer
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Errorf("a newer forecast for one area: %+v", r)
	}
	if last := w.pushed[len(w.pushed)-1].Body; strings.Contains(last, "warning") || !strings.HasPrefix(last, "New avalanche forecast") {
		t.Errorf("the newer forecast's notification is %q", last)
	}
}

// The job in prod checks at 10 and 40 past every hour (infra/prod/alertcheck.tf, ADR-0337).
func TestRun_GivenAWarningPublishedInTheAfternoon_ThenChecksAllDayTellItOnceWithinHalfAnHour(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.AvalancheWarning: both})}
	published := at(15, 12)
	var told []time.Time
	for w.now = at(0, 10); w.now.Before(at(0, 0).AddDate(0, 0, 1)); w.now = w.now.Add(30 * time.Minute) {
		f := rated(at(6, 0), 4, 4)
		if !w.now.Before(published) {
			f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, ID: "7"}}
		}
		w.forecasts[40.6] = f
		if r := w.check(t); r != (alertcheck.Report{}) {
			told = append(told, w.now)
			if r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
				t.Errorf("%s: %+v", w.now, r)
			}
		}
	}
	if len(told) != 1 || !told[0].Equal(at(15, 40)) {
		t.Errorf("told at %v, want 15:40 only", told)
	}
}

func TestRun_GivenAWarningTold_ThenACheckThatCantReadItsTextDoesNotTellItAgain(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.AvalancheWarning: both})}
	once := alertcheck.Report{Emails: 1, Notifications: 1}
	for _, step := range []struct {
		name string
		day  int
		id   string // "" when the text could not be read
		want alertcheck.Report
	}{
		{"read and told", 0, "101", once},
		{"not read later that day", 0, "", alertcheck.Report{}},
		{"not read the next day", 1, "", alertcheck.Report{}},
		{"not read the day after", 2, "", alertcheck.Report{}},
		{"read again", 3, "101", alertcheck.Report{}},
		{"not read once more", 4, "", alertcheck.Report{}},
		{"a new warning is read", 4, "102", once},
		{"not read, days after the last warning", 9, "", once},
		{"not read the day after that", 10, "", alertcheck.Report{}},
	} {
		w.now = at(9, 0).AddDate(0, 0, step.day)
		f := rated(at(6, 0).AddDate(0, 0, step.day), 4, 4)
		f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, ID: step.id}}
		w.forecasts[40.6] = f
		if r := w.check(t); r != step.want {
			t.Errorf("%s: %+v, want %+v", step.name, r, step.want)
		}
	}
}

func TestRun_GivenAWarningWhoseSendFails_ThenACheckThatCantReadItsTextStillTellsIt(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.AvalancheWarning: both})}
	f := rated(at(6, 0), 4, 4)
	f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, ID: "101"}}
	w.forecasts[40.6] = f
	w.mailErr, w.pushErr = errors.New("Resend answered 500"), push.ErrSendFailed
	if w.check(t); len(w.claims) != 0 {
		t.Fatalf("claims left after the sends failed: %v", w.claims)
	}
	w.mailErr, w.pushErr, f.Notices[0].ID = nil, nil, ""
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Errorf("report %+v", r)
	}
}

func TestRun_GivenQuietHours_ThenNothingIsClaimedAndWhatStillHoldsGoesAtSix(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Mount Shasta", 41.4, on{alerts.Danger: both, alerts.AvalancheWarning: both, alerts.Daily: phoneOnly})}
	w.zones = map[float64]string{41.4: "America/Los_Angeles"}
	f := rated(at(6, 0).Add(-14*time.Hour), 4, 4) // the evening before
	f.Notices = []avalanche.Notice{{Kind: avalanche.NoticeWarning, ID: "7"}}
	w.forecasts[41.4] = f
	for _, now := range []time.Time{at(23, 0).AddDate(0, 0, -1), at(3, 0), at(6, 59)} { // 22:00, 02:00 and 05:59 there
		w.now = now
		if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
			t.Fatalf("at %s: %+v, %d claims", now, r, len(w.claims))
		}
	}
	w.now, f.Notices = at(7, 0), nil // the warning ended overnight
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("at 06:00 there: %+v", r)
	}
	if strings.Contains(w.mail[0].Body, "warning") || !strings.Contains(w.mail[0].Body, "4 High") {
		t.Errorf("email:\n%s", w.mail[0].Body)
	}
}

func TestRun_GivenAForecastThatCantBeRead_ThenNoAlertAndItIsAskedOnce(t *testing.T) {
	w := newWorld()
	w.invited = []string{friend, "other@example.com"}
	w.accounts["other@example.com"] = []string{"uid-2"}
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both})}
	w.areas["uid-2"] = w.areas["uid-1"]
	w.readErr = avalanche.ErrSourceFailed
	if r := w.check(t); r != (alertcheck.Report{Failed: 2}) || w.reads != 1 || len(w.claims) != 0 {
		t.Errorf("report %+v after %d reads", r, w.reads)
	}
	w.readErr = avalanche.ErrOffSeason
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("off-season: %+v", r)
	}
}

func TestRun_GivenTwoChecksAtOnce_ThenEachAlertIsSentOnce(t *testing.T) {
	w := newWorld()
	for i := range 5 {
		lat := 40 + float64(i)
		w.areas["uid-1"] = append(w.areas["uid-1"], area(fmt.Sprintf("Area %d.", i), lat, on{alerts.Danger: both}))
		w.forecasts[lat] = rated(at(6, 0), 4, 4)
	}
	service := w.service()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := service.Run(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	bodies := ""
	for _, m := range w.mail {
		bodies += m.Body
	}
	if len(w.pushed) != 5 || strings.Count(bodies, "4 High, tomorrow") != 5 {
		t.Errorf("%d notifications, %d areas in %d emails; want 5 and 5", len(w.pushed), strings.Count(bodies, "4 High, tomorrow"), len(w.mail))
	}
}

func TestRun_GivenASendThatFailsOrACap_ThenTheClaimIsGivenBackAndTheNextCheckSends(t *testing.T) {
	for name, c := range map[string]struct {
		mailErr, pushErr error
		want             alertcheck.Report
		log              string
	}{
		"failed":     {errors.New("Resend answered 500"), push.ErrSendFailed, alertcheck.Report{Failed: 2}, "could not send"},
		"capped":     {digest.ErrDailyLimit, push.ErrDailyLimit, alertcheck.Report{Capped: 2}, "a daily cap is used up"},
		"no invite":  {push.ErrNotInvited, push.ErrNotInvited, alertcheck.Report{}, "nobody to send to"},
		"no devices": {nil, push.ErrNoDevices, alertcheck.Report{Emails: 1}, "nobody to send to"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both})}
			w.forecasts[40.6] = rated(at(6, 0), 4, 4)
			w.mailErr, w.pushErr = c.mailErr, c.pushErr
			if r := w.check(t); r != c.want || !strings.Contains(w.log.String(), c.log) {
				t.Errorf("report %+v, log %s", r, w.log.String())
			}
			if strings.Contains(w.log.String(), friend) {
				t.Error("the log holds the email address")
			}
			w.mailErr, w.pushErr = nil, nil
			if w.check(t); len(w.mail) != 1 || len(w.pushed) != 1 {
				t.Errorf("after the next check: %d emails, %d notifications", len(w.mail), len(w.pushed))
			}
		})
	}
}

func TestRun_GivenNoClaimNoPhoneOrNoInvite_ThenNothingIsSent(t *testing.T) {
	setup := func() *world {
		w := newWorld()
		w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both})}
		w.forecasts[40.6] = rated(at(6, 0), 4, 4)
		return w
	}
	w := setup()
	w.claimErr = errors.New("firestore answered 503")
	if r := w.check(t); r != (alertcheck.Report{Failed: 2}) || len(w.mail)+len(w.pushed) != 0 {
		t.Errorf("a claim that fails: %+v", r)
	}
	w = setup()
	w.noDevices = true
	if w.check(t); len(w.claims) != 1 {
		t.Errorf("with no device the claims are %v, want the email's alone", w.claims)
	}
	w = setup()
	w.removed = true
	if w.check(t); len(w.mail) != 0 {
		t.Error("an email went to someone taken off the invite list during the check")
	}
	w = setup()
	w.invited = []string{"broken@example.com", friend}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1, Failed: 1}) {
		t.Errorf("one person's account can't be read: %+v", r)
	}
}

func TestRun_GivenTwoAccountsWithOneEmail_ThenOneEmailAndEachPhoneItsOwnAreas(t *testing.T) {
	w := newWorld()
	w.accounts[friend] = []string{"uid-1", "uid-2"}
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both})}
	w.areas["uid-2"] = []alertcheck.Area{area("Brighton", 40.6, on{alerts.Danger: both})}
	w.forecasts[40.6] = rated(at(6, 0), 4, 4)
	w.check(t)
	if len(w.mail) != 1 || fmt.Sprint(w.pushedTo) != "[uid-1 uid-2]" {
		t.Errorf("%d emails, notifications to %v", len(w.mail), w.pushedTo)
	}
}

func TestMorning_GivenEveryForecastIsOut_ThenOneNotificationAMorningNamesEachArea(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Red Mountain Pass", 37.9, on{alerts.Daily: phoneOnly}),
		area("Berthoud Pass", 39.8, on{alerts.Daily: phoneOnly}), area("Off", 41, on{alerts.Daily: {Email: true}})}
	evening := at(16, 30).AddDate(0, 0, -1)
	w.forecasts[37.9], w.forecasts[39.8] = rated(evening, 3, 3), rated(evening, 2, 2)
	w.forecasts[37.9].ExpiresTime, w.forecasts[39.8].ExpiresTime = at(16, 30), at(16, 30)
	w.snow = map[string]alertcheck.SnowRange{"Red Mountain Pass": {LowIn: 2, HighIn: 9}}
	w.now = at(5, 45)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Fatalf("before 06:00: %+v", r)
	}
	w.now = at(6, 0)
	if r := w.check(t); r != (alertcheck.Report{Notifications: 1}) {
		t.Fatalf("at 06:00: %+v", r)
	}
	m := w.pushed[0]
	if m.Body != "Red Mountain Pass 3 Considerable, 2 to 9 in. Berthoud Pass 2 Moderate." || m.Navigate != "https://medi.example/areas" {
		t.Errorf("summary %+v", m)
	}
	w.now = at(6, 15)
	if r := w.check(t); r != (alertcheck.Report{}) || w.snowReads != 2 {
		t.Errorf("again the same morning: %+v, %d saved forecasts read, want the first check's 2", r, w.snowReads)
	}
}

func TestMorning_GivenAForecastNotOut_ThenItWaitsForTheCutoffAndNeverGoesInTheAfternoon(t *testing.T) {
	setup := func() *world {
		w := newWorld()
		w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Daily: phoneOnly})}
		w.forecasts[40.6] = rated(at(7, 0).AddDate(0, 0, -1), 3, 2) // yesterday's, until 07:00
		return w
	}
	w := setup()
	w.now = at(7, 15)
	if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
		t.Fatalf("before the cutoff: %+v", r)
	}
	w.now = at(7, 30)
	if w.check(t); len(w.pushed) != 1 || w.pushed[0].Body != "Alta: avalanche forecast not out yet." ||
		w.pushed[0].Navigate != "https://medi.example/forecast?latitude=40.6&longitude=-107.7" {
		t.Errorf("at the cutoff: %+v", w.pushed)
	}
	w = setup()
	w.readErr = avalanche.ErrSourceFailed
	w.now = at(7, 15)
	w.check(t)
	w.now = at(7, 30)
	if w.check(t); len(w.pushed) != 1 || w.pushed[0].Body != "Alta: avalanche forecast could not be read." {
		t.Errorf("a source that fails: %+v", w.pushed)
	}
	w = setup()
	w.now = at(12, 0)
	if w.check(t); len(w.pushed) != 0 {
		t.Errorf("at noon: %+v", w.pushed)
	}
}

func TestMorning_GivenAnAreaInQuietHours_ThenFromTheCutoffTheOthersGoWithoutIt(t *testing.T) {
	w := newWorld()
	alaska := area("Turnagain Pass", 60.8, on{alerts.Daily: phoneOnly})
	w.areas["uid-1"] = []alertcheck.Area{area("Red Mountain Pass", 37.9, on{alerts.Daily: phoneOnly}), alaska}
	w.zones = map[float64]string{60.8: "America/Anchorage"}
	w.forecasts[37.9], w.forecasts[60.8] = rated(at(5, 0), 3, 3), rated(at(5, 0), 4, 4)
	w.now = at(7, 15)
	if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
		t.Fatalf("before the cutoff: %+v", r)
	}
	w.now = at(7, 30) // 05:30 in Alaska
	if r := w.check(t); r != (alertcheck.Report{Notifications: 1}) ||
		w.pushed[0].Body != "Red Mountain Pass 3 Considerable. Turnagain Pass: left out, still quiet hours there." || w.reads != 1 || w.snowReads != 1 {
		t.Fatalf("at the cutoff: %+v, %+v", r, w.pushed)
	}
	w.now = at(8, 0) // 06:00 in Alaska
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("again the same morning: %+v", r)
	}

	// With every area in quiet hours it waits for the first to leave them.
	w.areas["uid-1"], w.claims, w.pushed = []alertcheck.Area{alaska}, map[alertcheck.Key]float64{}, nil
	w.now = at(7, 30)
	if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
		t.Errorf("only an area in quiet hours: %+v", r)
	}
	w.now = at(8, 0)
	if w.check(t); len(w.pushed) != 1 || w.pushed[0].Body != "Turnagain Pass 4 High." {
		t.Errorf("at 06:00 there: %+v", w.pushed)
	}
}

func TestRun_GivenTheContextEnds_ThenItStopsWithoutClaiming(t *testing.T) {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.Danger: both, alerts.Daily: phoneOnly})}
	w.forecasts[40.6] = rated(at(6, 0), 4, 4)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.service().Run(ctx); !errors.Is(err, context.Canceled) || len(w.claims) != 0 {
		t.Errorf("err %v, claims %v", err, w.claims)
	}
}
