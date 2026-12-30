package digest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

type fakeRegional struct {
	calls int
	err   error
}

func (f *fakeRegional) For(context.Context, Area) (*RegionalDiscussion, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &RegionalDiscussion{Title: "Central Mountains", TimeZone: "America/Denver",
		Text: "Storm slabs are likely.\nWrite forecaster@example.org with reports."}, nil
}

const regionalSentence = "Storm slabs are likely."

// runRegional sends to several recipients who share one CAIC area (and so one shared FullForecast).
func runRegional(t *testing.T, opts Options) map[string]Message {
	t.Helper()
	emails := []string{"owner@example.com", "friend@example.com", "other@example.com"}
	ids, byUser := map[string][]string{}, map[string][]Area{}
	for _, e := range emails {
		ids[e] = []string{"uid-" + e}
		byUser["uid-"+e] = []Area{redMountain}
	}
	fc := redMountainForecast()
	mailer := &fakeMailer{}
	opts.Now = fixedNow
	s, _ := newTestServiceWith(fakeInvites{emails: emails}, fakeAccounts{ids: ids}, fakeAreas{byUser: byUser}, mailer, newSentLog(), opts)
	s.cond = fakeConditions{byName: map[string]Forecast{redMountain.Name: fc}}
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	out := map[string]Message{}
	for _, m := range mailer.sent {
		out[m.To] = m
	}
	if len(out) != len(emails) {
		t.Fatalf("sent %d emails, want %d", len(out), len(emails))
	}
	return out
}

func TestRunGivesTheRegionalDiscussionToTheOwnerOnly(t *testing.T) {
	reader := &fakeRegional{}
	sent := runRegional(t, Options{CAICReaders: []string{" Owner@Example.com "}, Regional: reader})
	for to, m := range sent {
		for name, part := range map[string]string{"text": m.Body, "html": m.HTML} {
			has := strings.Contains(part, regionalSentence)
			if want := to == "owner@example.com"; has != want {
				t.Errorf("%s part to %s: has the text = %v, want %v", name, to, has, want)
			}
			if !strings.Contains(part, "https://avalanche.state.co.us/") {
				t.Errorf("%s part to %s: link is missing", name, to)
			}
		}
	}
	if !strings.Contains(sent["owner@example.com"].Body, "forecaster@example.org") {
		t.Error("the owner's email should keep email addresses in the text")
	}
	if reader.calls != 1 {
		t.Errorf("CAIC was read %d times, want 1 (the owner's area only)", reader.calls)
	}
}

func TestRunGivenTwoReadersThenBothGetTheRegionalDiscussionAndNobodyElse(t *testing.T) {
	sent := runRegional(t, Options{CAICReaders: []string{"owner@example.com", "Friend@example.com"}, Regional: &fakeRegional{}})
	for to, m := range sent {
		want := to != "other@example.com"
		if has := strings.Contains(m.Body, regionalSentence) && strings.Contains(m.HTML, regionalSentence); has != want {
			t.Errorf("%s: has the text = %v, want %v", to, has, want)
		}
		if !want && strings.Contains(m.Body+m.HTML, regionalSentence) {
			t.Errorf("%s got the text", to)
		}
	}
}

func TestRunGivenNoOwnerThenNobodyGetsTheRegionalDiscussion(t *testing.T) {
	reader := &fakeRegional{}
	for name, opts := range map[string]Options{
		"owner unset": {Regional: reader},
		"no reader":   {CAICReaders: []string{"owner@example.com"}},
	} {
		for to, m := range runRegional(t, opts) {
			if strings.Contains(m.Body+m.HTML, regionalSentence) {
				t.Errorf("%s: %s got the text", name, to)
			}
		}
	}
	if reader.calls != 0 {
		t.Errorf("CAIC was read %d times, want 0", reader.calls)
	}
}

func TestRunGivenAReadFailureThenTheOwnerGetsTheLinkOnly(t *testing.T) {
	sent := runRegional(t, Options{CAICReaders: []string{"owner@example.com"}, Regional: &fakeRegional{err: errors.New("paused")}})
	m := sent["owner@example.com"]
	if strings.Contains(m.Body, regionalSentence) || !strings.Contains(m.Body, "CAIC writes a longer Regional Discussion") {
		t.Errorf("want the link only:\n%s", m.Body)
	}
}

func TestRunGivenAnAreaWithoutACAICForecastThenTheOwnerGetsNoDiscussion(t *testing.T) {
	reader := &fakeRegional{}
	mailer := &fakeMailer{}
	s, _ := newTestServiceWith(fakeInvites{emails: []string{"owner@example.com"}},
		fakeAccounts{ids: map[string][]string{"owner@example.com": {"u"}}},
		fakeAreas{byUser: map[string][]Area{"u": {alta}}}, mailer, newSentLog(),
		Options{Now: fixedNow, CAICReaders: []string{"owner@example.com"}, Regional: reader})
	if _, err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reader.calls != 0 {
		t.Errorf("CAIC was read %d times for an area with no CAIC forecast", reader.calls)
	}
}

func TestComposeEscapesRegionalDiscussionText(t *testing.T) {
	fc := redMountainForecast()
	full := *fc.Avalanche.Full
	full.RegionalDiscussion = &RegionalDiscussion{Title: "A", Text: "<script>x</script>"}
	fc.Avalanche.Full = &full
	msg := compose(t, AreaForecast{Area: redMountain, Forecast: fc})
	if strings.Contains(msg.HTML, "<script>") {
		t.Error("regional text must be escaped in HTML")
	}
}

func withRegional(fc Forecast, title, text string) Forecast {
	full := *fc.Avalanche.Full
	full.RegionalDiscussion = &RegionalDiscussion{Title: title, Text: text}
	fc.Avalanche.Full = &full
	return fc
}

func TestComposeGivenTwoAreasInOneRegionThenTheTextIsOnce(t *testing.T) {
	fc := withRegional(redMountainForecast(), "Southern Mountains", regionalSentence)
	other := withRegional(redMountainForecast(), "Central Mountains", "Different words.")
	msg := compose(t, AreaForecast{Area{Name: "A"}, fc}, AreaForecast{Area{Name: "B"}, fc}, AreaForecast{Area{Name: "C"}, other})
	for _, part := range []string{msg.Body, msg.HTML} {
		if n := strings.Count(part, regionalSentence); n != 1 {
			t.Errorf("text shown %d times, want 1", n)
		}
		if strings.Count(part, "The same text as under A above.") != 1 || !strings.Contains(part, "Different words.") {
			t.Errorf("want a pointer for B and its own text for C:\n%s", part)
		}
	}
}

func TestComposeGivenALongRegionalDiscussionThenItIsCutAndSaysSo(t *testing.T) {
	msg := compose(t, AreaForecast{redMountain, withRegional(redMountainForecast(), "A", strings.Repeat("word ", MaxDiscussionRunes))})
	if !strings.Contains(msg.Body, "The Regional Discussion continues on CAIC's site.") {
		t.Error("a cut discussion should say so")
	}
}

func TestComposeShrinksRegionalDiscussionsUntilTheEmailFits(t *testing.T) {
	var list []AreaForecast
	for i := range 6 {
		list = append(list, AreaForecast{Area{Name: "Area " + strconv.Itoa(i)},
			withRegional(longForecast(), "A", strings.Repeat("word"+strconv.Itoa(i)+" ", MaxDiscussionRunes/6))})
	}
	msg := compose(t, list...)
	if n := len(msg.HTML); n >= MaxHTMLBytes {
		t.Errorf("HTML part is %d bytes, want under %d", n, MaxHTMLBytes)
	}
	if strings.Count(msg.Body, "https://avalanche.state.co.us/") < 6 {
		t.Error("every area keeps the link")
	}
}
