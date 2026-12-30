package digest

import (
	"context"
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

// Since MEDI-472 the email quotes no full text, CAIC's Regional Discussion included, for anyone:
// every email keeps the link to CAIC's page.
func TestRunGivesNobodyTheRegionalDiscussionTextButEveryoneTheLink(t *testing.T) {
	sent := runRegional(t, Options{CAICReaders: []string{" Owner@Example.com ", "friend@example.com"}, Regional: &fakeRegional{}})
	for to, m := range sent {
		for name, part := range map[string]string{"text": m.Body, "html": m.HTML} {
			if strings.Contains(part, regionalSentence) || strings.Contains(part, "Regional Discussion") {
				t.Errorf("%s part to %s quotes the Regional Discussion", name, to)
			}
			if !strings.Contains(part, "https://avalanche.state.co.us/") {
				t.Errorf("%s part to %s: link is missing", name, to)
			}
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
