package alertcheck_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts"
	"medi/internal/alerts/alertcheck"
	"medi/internal/digest"
	"medi/internal/push"
)

// The follow-ups to the morning email (MEDI-783). What he says here is invented.

func (w *world) Areas(_ context.Context, email, day string) (map[string]digest.SentArea, error) {
	return w.emailed[email+" "+day], nil
}

// videoBox is alertcheck.Videos in memory: texts by area name.
type videoBox struct {
	mu     sync.Mutex
	newest alertcheck.Video
	err    error
	texts  map[string]alertcheck.VideoText
	errs   map[string]error
	reads  int
}

func (b *videoBox) Newest(context.Context) (alertcheck.Video, bool, error) {
	return b.newest, b.newest.ID != "", b.err
}

func (b *videoBox) Text(_ context.Context, v alertcheck.Video, a alertcheck.Area) (alertcheck.VideoText, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	text, ok := b.texts[a.Name]
	return text, ok && v.ID == b.newest.ID, b.errs[a.Name]
}

var (
	followUp  = on{alerts.ForecastAfterEmail: {Email: true, Phone: true}}
	videoBoth = on{alerts.NewVideo: {Email: true, Phone: true}}
)

// videoWorld has his video of 8:45 AM, with texts stored at 9:07, and a check at 9:40.
func videoWorld(texts map[string]alertcheck.VideoText, areas ...alertcheck.Area) *world {
	w := newWorld()
	w.now = at(9, 40)
	w.areas["uid-1"] = areas
	for name, text := range texts {
		if text.MadeAt.IsZero() {
			text.MadeAt = at(9, 7)
		}
		texts[name] = text
	}
	w.videos.newest = alertcheck.Video{ID: "new", URL: "https://www.youtube.com/watch?v=new", PublishedAt: at(8, 45)}
	w.videos.texts = texts
	return w
}

// lateWorld has an email sent without the forecast of 7:45 AM, whose highest danger it gave as before.
func lateWorld(before int) *world {
	w := newWorld()
	w.areas["uid-1"] = []alertcheck.Area{area("Alta", 40.6, followUp)}
	f := rated(at(7, 45), 3, 3)
	f.DangerRatings[0].Lower = 2
	f.BottomLine = "<p>Wind slabs on <b>north</b> slopes.</p><p>Choose slopes under 30 degrees.</p>"
	w.forecasts[40.6] = f
	w.emailed = map[string]map[string]digest.SentArea{friend + " 2026-12-30": {"id-Alta": {Danger: before}}}
	return w
}

func TestForecastAfterEmail_GivenTheEmailWentWithoutIt_ThenOneFollowUpThatDay(t *testing.T) {
	w := lateWorld(2)
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v, log %s", r, w.log.String())
	}
	m := w.mail[0]
	for _, part := range []string{m.Body, m.HTML, w.pushed[0].Body} {
		for _, want := range []string{
			"Danger today 3 Considerable, up from 2 Moderate in your morning email. Above treeline 3 Considerable, near treeline 3 Considerable, below treeline 2 Moderate.",
			"Wind slabs on north slopes. Choose slopes under 30 degrees.", "From Colorado Avalanche Information Center."} {
			if !strings.Contains(part, want) {
				t.Errorf("lacks %q:\n%s", want, part)
			}
		}
	}
	if m.Subject != "Medi alert: Alta" || !strings.Contains(m.Body, "https://medi.example/forecast?latitude=40.6&longitude=-107.7") {
		t.Errorf("email %q:\n%s", m.Subject, m.Body)
	}
	// A correction later that day is not a second follow-up.
	w.now, w.forecasts[40.6] = at(11, 0), rated(at(10, 30), 4, 4)
	if r := w.check(t); r != (alertcheck.Report{}) {
		t.Errorf("an update the same day: %+v", r)
	}
}

func TestForecastAfterEmail_GivenHowTheDangerMoved_ThenItSaysSo(t *testing.T) {
	for before, want := range map[int]string{
		0: "Danger today 3 Considerable. Above",
		3: "Danger today 3 Considerable. Above",
		4: "Danger today 3 Considerable, down from 4 High in your morning email. Above",
	} {
		w := lateWorld(before)
		if w.check(t); len(w.mail) != 1 || !strings.Contains(w.mail[0].Body, want) {
			t.Errorf("after %d: %v, want %q", before, w.mail, want)
		}
	}
	w := lateWorld(2)
	w.forecasts[40.6].DangerRatings = nil
	if w.check(t); len(w.mail) != 1 || !strings.Contains(w.mail[0].Body, "no danger rating for today") {
		t.Errorf("with no rating: %v", w.mail)
	}
	w = lateWorld(2)
	w.forecasts[40.6].LinkOnly = true
	if w.check(t); len(w.mail) != 1 || !strings.Contains(w.mail[0].Body, "on its own page") || strings.Contains(w.mail[0].Body, "Danger today") {
		t.Errorf("from a center that publishes on its own page: %v", w.mail)
	}
	w = lateWorld(2)
	w.forecasts[40.6].BottomLine = strings.Repeat("Wind slabs. ", 400)
	if w.check(t); len(w.mail[0].Body) > 2500 || len(w.pushed[0].Body) > 700 || !strings.Contains(w.pushed[0].Body, "…") {
		t.Errorf("a long bottom line: %d bytes by email, %d by phone", len(w.mail[0].Body), len(w.pushed[0].Body))
	}
}

func TestForecastAfterEmail_GivenNoEmailOrOneThatHadIt_ThenNothing(t *testing.T) {
	for name, change := range map[string]func(*world){
		"the email had today's forecast": func(w *world) {
			w.emailed[friend+" 2026-12-30"]["id-Alta"] = digest.SentArea{Forecast: true, Danger: 2}
		},
		"no email yet today": func(w *world) {
			w.emailed = map[string]map[string]digest.SentArea{friend + " 2026-12-29": {"id-Alta": {}}}
		},
		"the area was not in the email": func(w *world) {
			w.emailed[friend+" 2026-12-30"] = map[string]digest.SentArea{"id-Other": {}}
		},
		"still yesterday's forecast": func(w *world) { w.forecasts[40.6] = rated(at(7, 45).AddDate(0, 0, -1), 3, 3) },
		"tomorrow's forecast": func(w *world) {
			w.now, w.forecasts[40.6] = at(17, 0), rated(at(16, 30), 3, 3)
		},
		"a forecast that has ended": func(w *world) { w.now, w.forecasts[40.6].ExpiresTime = at(17, 0), at(16, 30) },
		"switched off":              func(w *world) { w.areas["uid-1"][0].Choices[alerts.ForecastAfterEmail] = alerts.Choice{} },
	} {
		w := lateWorld(2)
		change(w)
		if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
			t.Errorf("%s: %+v, claims %v", name, r, w.claims)
		}
	}
}

func TestNewVideo_GivenAreasThatShareAText_ThenItShowsOnceWithTheirNamesAndTheVideoIsToldOnce(t *testing.T) {
	sanJuans := alertcheck.VideoText{Takeaway: "Next storm Jan 2 to 4, and he is fairly sure.", Changed: "Slower by 12 hours."}
	w := videoWorld(map[string]alertcheck.VideoText{"Red Mountain Pass": sanJuans, "Ophir": sanJuans, "Berthoud Pass": {Takeaway: "Dry through Jan 5."}},
		area("Red Mountain Pass", 37.9, videoBoth), area("Berthoud Pass", 39.8, videoBoth), area("Ophir", 37.8, videoBoth),
		area("Utah", 40.6, videoBoth), area("Off", 41, on{}))
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Fatalf("report %+v, log %s", r, w.log.String())
	}
	m := w.mail[0]
	if m.Subject != "Medi: Chris Tomer's new video" || strings.Contains(m.Body+m.HTML, "Utah") || strings.Contains(m.Body, "Off") {
		t.Errorf("email %q:\n%s", m.Subject, m.Body)
	}
	for _, want := range []string{"Published Wed Dec 30, 8:45 AM MST. Summarized by AI from his video.", "Red Mountain Pass, Ophir", "Berthoud Pass",
		sanJuans.Takeaway, sanJuans.Changed, "Dry through Jan 5.", "https://www.youtube.com/watch?v=new",
		"https://medi.example/forecast?latitude=37.8&longitude=-107.7&view=tomer"} {
		if html := strings.ReplaceAll(m.HTML, "&amp;", "&"); strings.Count(m.Body, want) == 0 || !strings.Contains(html, want) {
			t.Errorf("the email lacks %q:\n%s\n%s", want, m.Body, html)
		}
	}
	if strings.Count(m.Body, sanJuans.Takeaway) != 1 {
		t.Errorf("the shared text shows more than once:\n%s", m.Body)
	}
	want := push.Message{Title: "Chris Tomer's new video", Navigate: "https://medi.example/areas", TTL: 6 * time.Hour, Urgency: push.UrgencyNormal,
		Body: "Red Mountain Pass, Ophir: " + sanJuans.Takeaway + " What changed: " + sanJuans.Changed + " Berthoud Pass: Dry through Jan 5."}
	if w.pushed[0] != want {
		t.Errorf("notification %+v", w.pushed[0])
	}

	// One area's text was borrowed and its own is stored now, and Utah has one at last: no second message.
	reads := w.videos.reads
	w.now = at(10, 10)
	w.videos.texts["Ophir"] = alertcheck.VideoText{Takeaway: "Its own county's.", MadeAt: at(10, 7)}
	w.videos.texts["Utah"] = alertcheck.VideoText{Takeaway: "Late.", MadeAt: at(10, 7)}
	if r := w.check(t); r != (alertcheck.Report{}) || w.videos.reads != reads {
		t.Errorf("again: %+v, %d texts read", r, w.videos.reads-reads)
	}
	// The next video is news again.
	w.now, w.videos.newest.ID, w.videos.newest.PublishedAt = at(9, 40).AddDate(0, 0, 1), "next", at(8, 45).AddDate(0, 0, 1)
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1}) {
		t.Errorf("the next day's video: %+v", r)
	}
}

func TestNewVideo_GivenTextsStillBeingWritten_ThenItWaitsForThemButNotLong(t *testing.T) {
	w := videoWorld(map[string]alertcheck.VideoText{"First": {Takeaway: "One.", MadeAt: at(9, 8)}},
		area("First", 37.9, videoBoth), area("Second", 39.8, videoBoth))
	w.now = at(9, 10)
	if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
		t.Fatalf("2 minutes after the first text: %+v", r)
	}
	w.videos.texts["Second"] = alertcheck.VideoText{Takeaway: "Two.", MadeAt: at(9, 9)}
	if r := w.check(t); r.Emails != 1 || !strings.Contains(w.mail[0].Body, "Two.") {
		t.Errorf("with every text there: %+v", r)
	}
	delete(w.videos.texts, "Second")
	w.claims, w.mail, w.now = map[alertcheck.Key]bool{}, nil, at(9, 40)
	if r := w.check(t); r.Emails != 1 || strings.Contains(w.mail[0].Body, "Second") {
		t.Errorf("half an hour later: %+v", r)
	}
}

func TestNewVideo_GivenNothingToTell_ThenNothingIsClaimed(t *testing.T) {
	for name, change := range map[string]func(*world){
		"no text":            func(w *world) { w.videos.texts = nil },
		"no video":           func(w *world) { w.videos.newest = alertcheck.Video{} },
		"a day-old video":    func(w *world) { w.now = at(8, 45).AddDate(0, 0, 1) },
		"quiet hours":        func(w *world) { w.now = at(21, 0) },
		"quiet at one place": func(w *world) { w.zones, w.now = map[float64]string{39.8: "America/New_York"}, at(20, 0) },
	} {
		w := videoWorld(map[string]alertcheck.VideoText{"A": {Takeaway: "One."}, "B": {Takeaway: "One."}}, area("A", 37.9, videoBoth), area("B", 39.8, videoBoth))
		change(w)
		if r := w.check(t); r != (alertcheck.Report{}) || len(w.claims) != 0 {
			t.Errorf("%s: %+v, claims %v", name, r, w.claims)
		}
	}
	w := videoWorld(map[string]alertcheck.VideoText{"A": {Takeaway: "One."}}, area("A", 37.9, videoBoth), area("B", 39.8, videoBoth))
	w.videos.errs = map[string]error{"B": errors.New("the place lookup gave no usable answer")}
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 1, Failed: 1}) || w.videos.reads != 2 {
		t.Errorf("one area that can't be read: %+v, %d reads, want each point read once", r, w.videos.reads)
	}
	w = videoWorld(nil, area("A", 37.9, videoBoth))
	w.videos.err = errors.New("firestore answered 503")
	if r := w.check(t); r != (alertcheck.Report{Failed: 1}) {
		t.Errorf("a store that is down: %+v", r)
	}
}

// Only his other lines are stored, such as what he says for the rest of the state.
func TestNewVideo_GivenNoTakeaway_ThenItSaysSo(t *testing.T) {
	w := videoWorld(map[string]alertcheck.VideoText{"A": {}, "B": {Changed: "Slower."}}, area("A", 37.9, videoBoth), area("B", 39.8, videoBoth))
	if w.check(t); len(w.pushed) != 1 || w.pushed[0].Body != "A: No takeaway for here. The rest of what he says is in Medi. B: What changed: Slower." {
		t.Errorf("notification %+v", w.pushed)
	}
}

func TestNewVideo_GivenTwoAccountsWithOneEmail_ThenOneEmailForBoth(t *testing.T) {
	w := videoWorld(map[string]alertcheck.VideoText{"A": {Takeaway: "One."}, "B": {Takeaway: "Two."}}, area("A", 37.9, videoBoth))
	w.accounts[friend] = []string{"uid-1", "uid-2"}
	w.areas["uid-2"] = []alertcheck.Area{area("A", 37.9, videoBoth), area("B", 39.8, videoBoth)}
	if w.check(t); len(w.mail) != 1 || len(w.pushed) != 2 || strings.Count(w.mail[0].Body, "One.") != 1 || strings.Count(w.mail[0].Body, "A in Medi") != 1 {
		t.Errorf("%d emails, %d notifications: %v", len(w.mail), len(w.pushed), w.mail)
	}
}

func TestFollowUps_GivenOneCheckHasBoth_ThenOneEmailAndASendThatFailsGivesEveryClaimBack(t *testing.T) {
	w := lateWorld(2)
	w.now = at(9, 40)
	w.videos.newest = alertcheck.Video{ID: "new", PublishedAt: at(8, 45)}
	w.videos.texts = map[string]alertcheck.VideoText{"Alta": {Takeaway: "One.", MadeAt: at(9, 7)}}
	w.areas["uid-1"][0].Choices[alerts.NewVideo] = alerts.Choice{Email: true, Phone: true}
	w.mailErr, w.pushErr = digest.ErrDailyLimit, push.ErrSendFailed
	if r := w.check(t); r != (alertcheck.Report{Capped: 1, Failed: 2}) || len(w.claims) != 0 {
		t.Fatalf("report %+v, claims left %v", r, w.claims)
	}
	w.mailErr, w.pushErr = nil, nil
	if r := w.check(t); r != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("report %+v", r)
	}
	if m := w.mail[0]; !strings.Contains(m.Body, "up from 2 Moderate") || !strings.Contains(m.Body, "One.") || m.Subject != "Medi alert: Alta" {
		t.Errorf("email %q:\n%s", m.Subject, m.Body)
	}
}

func TestFollowUps_GivenChecksAtOnce_ThenEachIsSentOnce(t *testing.T) {
	w := lateWorld(2)
	w.now = at(9, 40)
	w.videos.newest = alertcheck.Video{ID: "new", PublishedAt: at(8, 45)}
	w.videos.texts = map[string]alertcheck.VideoText{"Alta": {Takeaway: "One.", MadeAt: at(9, 7)}}
	w.areas["uid-1"][0].Choices[alerts.NewVideo] = alerts.Choice{Email: true, Phone: true}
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
	if len(w.pushed) != 2 || strings.Count(bodies, "One.") != 1 || strings.Count(bodies, "Today's avalanche forecast is out.") != 1 {
		t.Errorf("%d notifications, emails:\n%s", len(w.pushed), bodies)
	}
}
