package alertcheck_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/push"
	"medi/internal/weather"
)

// Areas answers what the daily emails carried, by email address and day.
func (w *world) Areas(_ context.Context, email, day string) (map[string]digest.SentArea, error) {
	return w.emailed[email+" "+day], w.emailedErr
}

// videoDesk is alertcheck.Videos in memory. A point's county is the one for its latitude.
type videoDesk struct {
	mu       sync.Mutex
	video    *alertcheck.Video
	err      error
	counties map[float64]string
	placeErr error
	// notAsked are the latitudes it does not ask about in this check.
	notAsked map[float64]bool
	// slow, when set, is a lookup that takes until the check gives up on it.
	slow    func()
	lookups int
}

func (d *videoDesk) Newest(context.Context) (*alertcheck.Video, error) { return d.video, d.err }

func (d *videoDesk) Place(ctx context.Context, latitude, _ float64) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.slow != nil {
		d.slow()
		<-ctx.Done()
		return "", fmt.Errorf("%w: %w", alertcheck.ErrNotAsked, ctx.Err())
	}
	if d.notAsked[latitude] {
		return "", alertcheck.ErrNotAsked
	}
	d.lookups++
	if d.placeErr != nil {
		return "", d.placeErr
	}
	return d.counties[latitude], nil
}

const day = "2026-12-30"

// center is a forecast for all three bands, published at from and in force for 24 hours.
func center(from time.Time, upper, middle, lower avalanche.DangerLevel) *avalanche.AvalancheForecast {
	f := rated(from, upper, upper)
	f.DangerRatings[0].Middle, f.DangerRatings[0].Lower = middle, lower
	f.BottomLine = "<p>Wind slabs sit on a <b>weak</b> layer.</p>\n<p>Avoid steep slopes &amp; cornices.</p>"
	return f
}

// lateWorld is an area whose email at 05:30 had yesterday's forecast, with today's out at 07:05.
func lateWorld() *world {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.ForecastAfterEmail: {Email: true, Phone: true}})}
	w.emailed = map[string]map[string]digest.SentArea{friend + " " + day: {"id-Alta": {ID: "id-Alta", Danger: 2}}}
	w.forecasts[40.6] = center(at(7, 5), 3, 3, 2)
	return w
}

func TestForecastAfterEmail_GivenAnEmailWithoutTodaysForecast_ThenOneFollowUpByEachRoute(t *testing.T) {
	w := lateWorld()
	todays := w.forecasts[40.6]
	w.forecasts[40.6], w.now = center(at(7, 5).AddDate(0, 0, -1), 2, 2, 1), at(6, 40)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Fatalf("yesterday's forecast is still the newest: %+v", r)
	}
	w.forecasts[40.6], w.now = todays, at(7, 10)
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v", r)
	}
	const told = "Today's avalanche forecast is out, published Wed Dec 30, 7:05 AM MST. Above treeline 3 Considerable, Near treeline 3 Considerable, Below treeline 2 Moderate. Up from 2 Moderate in your email."
	const quote = "Bottom line: Wind slabs sit on a weak layer. Avoid steep slopes & cornices."
	if body := w.pushed[0].Body; body != told+" "+quote+" From Colorado Avalanche Information Center." {
		t.Errorf("notification %q", body)
	}
	if m := w.mail[0]; m.Subject != "Medi alert: Alta" || !strings.Contains(m.Body, told+"\n"+quote+"\nFrom Colorado") || !strings.Contains(m.HTML, "weak layer. Avoid steep slopes &amp; cornices.") {
		t.Errorf("email %q:\n%s", m.Subject, m.Body)
	}
	// The center updates it at noon: still the same area and day.
	w.forecasts[40.6], w.now = center(at(11, 45), 4, 4, 3), at(12, 10)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("an update the same day: %+v", r)
	}
}

func TestForecastAfterEmail_GivenAnythingElse_ThenNothing(t *testing.T) {
	for name, change := range map[string]func(*world){
		"the email had today's": func(w *world) { w.emailed[friend+" "+day]["id-Alta"] = digest.SentArea{ID: "id-Alta", Today: true} },
		"no email yet":          func(w *world) { w.emailed = nil },
		"only yesterday's email is recorded": func(w *world) {
			w.emailed = map[string]map[string]digest.SentArea{friend + " 2026-12-29": {"id-Alta": {}}}
		},
		"a center's summary, not a forecast": func(w *world) { w.forecasts[40.6].Kind = avalanche.KindSummary },
		"the area was not in the email":      func(w *world) { w.emailed[friend+" "+day] = map[string]digest.SentArea{"id-Brighton": {}} },
		"the forecast is for tomorrow":       func(w *world) { w.forecasts[40.6], w.now = center(at(16, 30), 3, 3, 3), at(16, 40) },
		"no zone":                            func(w *world) { delete(w.forecasts, 40.6) },
		"quiet hours":                        func(w *world) { w.now = at(21, 10) },
		"both switches are off":              func(w *world) { w.areas["uid-1"][0].Choices[alerts.ForecastAfterEmail] = alerts.Choice{} },
	} {
		w := lateWorld()
		change(w)
		if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
			t.Errorf("%s: %+v, claims %v", name, r, w.claims)
		}
	}
	w := lateWorld()
	w.emailedErr = errors.New("firestore answered 503")
	if r := w.check(t); r != (alertcheck.Report{Failed: 1}) {
		t.Errorf("a record that can't be read: %+v", r)
	}
}

func TestForecastAfterEmail_TellsHowTheDangerMoved(t *testing.T) {
	for name, c := range map[string]struct {
		emailed  int
		forecast func(*avalanche.AvalancheForecast)
		want     string
		not      string
	}{
		"down":               {4, nil, "Down from 4 High in your email.", "Up from"},
		"the same":           {3, nil, "Below treeline 2 Moderate.", " from "},
		"none in the email":  {0, nil, "Below treeline 2 Moderate.", " from "},
		"no rating":          {2, func(f *avalanche.AvalancheForecast) { f.DangerRatings = nil }, "No danger rating for today.", " from "},
		"a band not rated":   {3, func(f *avalanche.AvalancheForecast) { f.DangerRatings[0].Lower = avalanche.DangerNone }, "Below treeline no rating.", " from "},
		"the center's names": {3, func(f *avalanche.AvalancheForecast) { f.BandNames = avalanche.BandNames{Upper: "Alpine"} }, "Alpine 3 Considerable, Near treeline", "Above"},
		"only on its page":   {3, func(f *avalanche.AvalancheForecast) { f.LinkOnly, f.BottomLine = true, "" }, "The center publishes it on its own page.", "Bottom line"},
	} {
		w := lateWorld()
		w.emailed[friend+" "+day]["id-Alta"] = digest.SentArea{ID: "id-Alta", Danger: c.emailed}
		if c.forecast != nil {
			c.forecast(w.forecasts[40.6])
		}
		w.check(t)
		if len(w.mail) != 1 || !strings.Contains(w.mail[0].Body, c.want) || strings.Contains(strings.SplitN(w.mail[0].Body, "\nFrom ", 2)[0], c.not) {
			t.Errorf("%s: %+v, want %q and no %q", name, w.mail, c.want, c.not)
		}
	}
}

// videoWorld has three areas, two of them in San Juan County, and a video of 08:46 summarised for both counties.
func videoWorld() *world {
	w := newWorld()
	wants := on{alerts.NewVideo: {Email: true, Phone: true}}
	w.areas["uid-1"] = []alertcheck.Area{area("Red Mountain Pass", 37.9, wants), area("Berthoud Pass", 39.8, wants), area("Molas Pass", 37.7, wants)}
	w.videos = &videoDesk{counties: map[float64]string{37.9: "san-juan", 37.7: "san-juan", 39.8: "grand"}, video: &alertcheck.Video{
		ID: "abcdefghijk", PublishedAt: at(8, 46), StartedAt: at(9, 5), Summaries: map[string]alertcheck.VideoSummary{
			"san-juan": {Takeaway: "A big storm lands Friday.", Changed: "It's a day later than he said before."},
			"grand":    {Takeaway: "Light snow <Saturday>."}}}}
	w.now = at(9, 10)
	return w
}

func TestNewVideo_GivenAreasThatShareASummary_ThenOneMessageByEachRouteShowsItOnce(t *testing.T) {
	w := videoWorld()
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v, log:\n%s", r, w.log.String())
	}
	want := push.Message{Title: "Chris Tomer's new video", Navigate: "https://medi.example/areas", TTL: 6 * time.Hour, Urgency: push.UrgencyNormal,
		Body: "Red Mountain Pass, Molas Pass: A big storm lands Friday. What changed: It's a day later than he said before. " +
			"Berthoud Pass: Light snow <Saturday>. Summarized by AI from his video."}
	if w.pushed[0] != want {
		t.Errorf("notification %+v", w.pushed[0])
	}
	m := w.mail[0]
	if m.Subject != "Medi alert: Chris Tomer's new video" {
		t.Errorf("subject %q", m.Subject)
	}
	for _, text := range []string{"Published Wed Dec 30, 8:46 AM MST. Summarized by AI from his video.",
		"Red Mountain Pass, Molas Pass\nA big storm lands Friday.\nWhat changed: It's a day later than he said before.\nForecast in Medi\nhttps://medi.example/forecast?latitude=37.9&longitude=-107.7\n",
		"Berthoud Pass\nLight snow <Saturday>.\nForecast in Medi\nhttps://medi.example/forecast?latitude=39.8&longitude=-107.7\n"} {
		if !strings.Contains(m.Body, text) {
			t.Errorf("the email lacks %q:\n%s", text, m.Body)
		}
	}
	if strings.Count(m.Body, "A big storm") != 1 || strings.Count(m.HTML, "A big storm") != 1 || !strings.Contains(m.HTML, "8:46 AM MST") || !strings.Contains(m.HTML, "&lt;Saturday&gt;") {
		t.Errorf("email:\n%s", m.HTML)
	}
	lookups := w.videos.lookups
	w.now = at(9, 40)
	if r := w.check(t); r != (alertcheck.Report{}) || w.videos.lookups != lookups {
		t.Errorf("again: %+v, %d lookups more", r, w.videos.lookups-lookups)
	}
	w.videos.video = &alertcheck.Video{ID: "lmnopqrstuv", PublishedAt: at(8, 50).AddDate(0, 0, 1), StartedAt: at(9, 5).AddDate(0, 0, 1), Summaries: w.videos.video.Summaries}
	w.now = at(9, 10).AddDate(0, 0, 1)
	if r := w.check(t); r.Emails != 1 || r.Notifications != 1 {
		t.Errorf("the next video: %+v", r)
	}
}

func TestNewVideo_GivenEachRouteAndArea_ThenOnlyWhatIsOnAndCoveredIsTold(t *testing.T) {
	w := videoWorld()
	w.areas["uid-1"][1].Choices[alerts.NewVideo] = alerts.Choice{Phone: true}
	w.areas["uid-1"][2].Choices[alerts.NewVideo] = alerts.Choice{}
	w.videos.video.Summaries["san-juan"] = alertcheck.VideoSummary{} // a summary with neither line
	w.videos.video.Summaries["grand"] = alertcheck.VideoSummary{Nothing: true}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v", r)
	}
	if got := w.pushed[0]; got.Body != "Red Mountain Pass: What he says is on the area's page. Summarized by AI from his video." || !strings.HasSuffix(got.Navigate, "latitude=37.9&longitude=-107.7") {
		t.Errorf("notification %+v", got)
	}
	if body := w.mail[0].Body; strings.Contains(body, "Molas") || strings.Contains(body, "Berthoud") {
		t.Errorf("email:\n%s", body)
	}
}

func TestNewVideo_GivenASafetyAlertToo_ThenItGoesFirstInItsOwnEmail(t *testing.T) {
	w := videoWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Red Mountain Pass", 37.9, on{alerts.NewVideo: {Email: true}, alerts.WeatherWarning: {Email: true}})}
	w.warnings = map[float64][]weather.WeatherAlert{37.9: {{ID: "urn:1", Type: "warning", Name: "Winter Storm Warning", Status: "issued", Issuer: "NWS"}}}
	if r := w.check(t); r != (alertcheck.Report{Emails: 2}) {
		t.Fatalf("report %+v", r)
	}
	if m := w.mail[0]; m.Subject != "Medi alert: Red Mountain Pass" || !strings.Contains(m.Body, "Winter Storm Warning") || strings.Contains(m.Body, "A big storm") {
		t.Errorf("the warning's email %q:\n%s", m.Subject, m.Body)
	}
	if m := w.mail[1]; m.Subject != "Medi alert: Chris Tomer's new video" || !strings.Contains(m.Body, "A big storm lands Friday.") {
		t.Errorf("the video's email %q:\n%s", m.Subject, m.Body)
	}
}

// warnedWorld is videoWorld with a second person, after the first, who has a weather warning and a late forecast.
func warnedWorld() *world {
	w := videoWorld()
	const other = "other@example.com"
	w.invited, w.accounts[other] = []string{friend, other}, []string{"uid-2"}
	w.areas["uid-2"] = []alertcheck.Area{area("Alta", 40.6, on{alerts.WeatherWarning: {Email: true}, alerts.ForecastAfterEmail: {Email: true}})}
	w.warnings = map[float64][]weather.WeatherAlert{40.6: {{ID: "urn:1", Type: "warning", Name: "Winter Storm Warning", Status: "issued", Issuer: "NWS"}}}
	w.forecasts[40.6] = center(at(7, 5), 3, 3, 2)
	w.emailed = map[string]map[string]digest.SentArea{other + " " + day: {"id-Alta": {ID: "id-Alta"}}}
	return w
}

func TestNewVideo_GivenCountyLookupsPastTheRunsDeadline_ThenTheWarningsHaveGone(t *testing.T) {
	w := warnedWorld()
	ctx, cancel := context.WithCancel(context.Background())
	w.videos.slow = cancel // the run's time is up during the first lookup
	r, err := w.service().Run(ctx)
	if !errors.Is(err, context.Canceled) || r != (alertcheck.Report{Emails: 1}) {
		t.Fatalf("report %+v, err %v", r, err)
	}
	if m := w.mail[0]; m.To != "other@example.com" || !strings.Contains(m.Body, "Winter Storm Warning") || !strings.Contains(m.Body, "Today's avalanche forecast is out") {
		t.Errorf("email to %q:\n%s", m.To, m.Body)
	}
}

func TestNewVideo_GivenTheLookupTimeIsUp_ThenTheLateForecastStillGoesAndTheVideoLater(t *testing.T) {
	w := lateWorld()
	w.areas["uid-1"][0].Choices[alerts.NewVideo] = alerts.Choice{Email: true}
	videos := videoWorld().videos
	videos.counties[40.6], videos.slow = "grand", func() {}
	w.videos, w.now = videos, at(9, 40)
	opts := w.options()
	opts.LookupTime = time.Millisecond
	r, err := alertcheck.NewService(opts).Run(context.Background())
	if err != nil || r != (alertcheck.Report{Emails: 1, Notifications: 1}) || strings.Contains(w.mail[0].Body, "Light snow") {
		t.Fatalf("report %+v, err %v, email %v", r, err, w.mail)
	}
	w.videos.slow = nil
	if r := w.check(t); r != (alertcheck.Report{Emails: 1}) || !strings.Contains(w.mail[1].Body, "Light snow") {
		t.Errorf("the next check: %+v, email %v", r, w.mail)
	}
}

// The wait for a county's summary has passed, but a county that was never looked up must not be left out.
func TestNewVideo_GivenACountyNotAskedInThisCheck_ThenNothingIsClaimedAndALaterCheckTellsAll(t *testing.T) {
	w := videoWorld()
	w.now = at(9, 40)
	w.videos.notAsked = map[float64]bool{39.8: true}
	if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 || len(w.mail)+len(w.pushed) != 0 {
		t.Fatalf("report %+v, claims %v, email %v", r, w.claims, w.mail)
	}
	w.videos.notAsked = nil
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) || !strings.Contains(w.mail[0].Body, "Berthoud Pass") {
		t.Errorf("the next check: %+v, email %v", r, w.mail)
	}
}

// followUpsFull is the follow-ups' mailer once the day's ceiling for them is reached.
type followUpsFull struct{}

func (followUpsFull) Send(context.Context, digest.Message) error { return digest.ErrDailyLimit }

func TestFollowUps_GivenTheirCeilingIsReached_ThenSafetyAlertsStillGo(t *testing.T) {
	w := warnedWorld()
	opts := w.options()
	opts.FollowUpMailer = followUpsFull{}
	r, err := alertcheck.NewService(opts).Run(context.Background())
	// The warning's email, with its late forecast, goes. The video's email is stopped; the phone's is not.
	if err != nil || r != (alertcheck.Report{Emails: 1, Notifications: 1, Capped: 1}) {
		t.Fatalf("report %+v, err %v", r, err)
	}
	if !strings.Contains(w.mail[0].Body, "Winter Storm Warning") {
		t.Errorf("email:\n%s", w.mail[0].Body)
	}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1}) || w.mail[1].To != friend {
		t.Errorf("the capped video is still to be sent: %+v, %v", r, w.mail)
	}
}

func TestNewVideo_GivenASummaryStillBeingWritten_ThenItWaitsHalfAnHourForIt(t *testing.T) {
	for name, arrives := range map[string]bool{"it arrives": true, "it doesn't": false} {
		w := videoWorld()
		grand := w.videos.video.Summaries["grand"]
		delete(w.videos.video.Summaries, "grand")
		if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
			t.Fatalf("%s: told too early: %+v", name, r)
		}
		if arrives {
			w.videos.video.Summaries["grand"] = grand
		}
		w.now = at(9, 40)
		if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) || strings.Contains(w.mail[0].Body, "Berthoud") != arrives {
			t.Errorf("%s: %+v, email %v", name, r, w.mail)
		}
	}
}

func TestNewVideo_GivenNothingForTheAreas_ThenTheyAreLookedUpOnceUntilASummaryArrives(t *testing.T) {
	w := videoWorld()
	w.areas["uid-1"] = w.areas["uid-1"][:1]
	w.videos.counties[37.9] = "ouray"
	w.videos.video.Summaries["ouray"] = alertcheck.VideoSummary{Nothing: true}
	for range 3 {
		if r := w.check(t); r != (alertcheck.Report{}) {
			t.Fatalf("report %+v", r)
		}
	}
	if w.videos.lookups != 2 { // one for each route, in the first check
		t.Errorf("%d lookups, want 2", w.videos.lookups)
	}
	w.videos.video.Summaries["ouray"] = alertcheck.VideoSummary{Takeaway: "Snow on Friday."}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Errorf("once it is written: %+v", r)
	}
}

func TestNewVideo_GivenNoVideoQuietHoursOrAFailure_ThenNothingIsSent(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*world)
		want   alertcheck.Report
	}{
		"no video":               {func(w *world) { w.videos.video = nil }, alertcheck.Report{}},
		"off everywhere":         {func(w *world) { w.areas["uid-1"] = []alertcheck.Area{area("Alta", 37.9, on{})} }, alertcheck.Report{}},
		"quiet at one area":      {func(w *world) { w.zones = map[float64]string{39.8: "Pacific/Honolulu"} }, alertcheck.Report{}}, // 06:10 there is 09:10 here
		"the store fails":        {func(w *world) { w.videos.err = errors.New("firestore answered 503") }, alertcheck.Report{Failed: 1}},
		"the lookups fail":       {func(w *world) { w.videos.placeErr = errors.New("status 503") }, alertcheck.Report{Failed: 6}},
		"the claims fail":        {func(w *world) { w.claimErr = errors.New("firestore answered 503") }, alertcheck.Report{Failed: 2}},
		"no longer on the list":  {func(w *world) { w.removed, w.pushErr = true, push.ErrNotInvited }, alertcheck.Report{}},
		"the daily cap is used":  {func(w *world) { w.mailErr, w.noDevices = digest.ErrDailyLimit, true }, alertcheck.Report{Capped: 1}},
		"the mail provider down": {func(w *world) { w.mailErr, w.noDevices = errors.New("timeout"), true }, alertcheck.Report{Failed: 1}},
	} {
		w := videoWorld()
		if name == "quiet at one area" {
			w.now = at(8, 50) // 05:50 in Hawaii
		}
		c.change(w)
		if r := w.check(t); r != c.want || len(w.claims) != 0 || len(w.mail)+len(w.pushed) != 0 {
			t.Errorf("%s: %+v, want %+v; claims %v", name, r, c.want, w.claims)
		}
	}
}

func TestNewVideo_GivenTwoAccountsWithOneEmail_ThenOneEmailAndEachPhoneItsOwnAreas(t *testing.T) {
	w := videoWorld()
	w.accounts[friend] = []string{"uid-1", "uid-2"}
	all := w.areas["uid-1"]
	w.areas["uid-1"], w.areas["uid-2"] = all[:1], all[1:]
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("report %+v", r)
	}
	if !strings.Contains(w.mail[0].Body, "Red Mountain Pass, Molas Pass\n") || strings.Contains(w.pushed[0].Body, "Molas") || !strings.Contains(w.pushed[1].Body, "Molas") {
		t.Errorf("email:\n%s\nnotifications %+v", w.mail[0].Body, w.pushed)
	}
}

func TestFollowUps_GivenTwoChecksAtOnce_ThenEachIsSentOnce(t *testing.T) {
	w := videoWorld()
	for i := range w.areas["uid-1"] {
		a := &w.areas["uid-1"][i]
		a.Choices[alerts.ForecastAfterEmail] = alerts.Choice{Email: true, Phone: true}
		w.forecasts[a.Latitude] = center(at(7, 5), 3, 3, 2)
	}
	w.emailed = map[string]map[string]digest.SentArea{friend + " " + day: {"id-Red Mountain Pass": {}, "id-Berthoud Pass": {}, "id-Molas Pass": {}}}
	s := w.service()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := s.Run(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	bodies := ""
	for _, m := range w.mail {
		bodies += m.Body
	}
	if strings.Count(bodies, "Today's avalanche forecast is out") != 3 || strings.Count(bodies, "Published Wed Dec 30, 8:46 AM") != 1 || len(w.pushed) != 4 {
		t.Errorf("%d notifications and emails:\n%s", len(w.pushed), bodies)
	}
}
