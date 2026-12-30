package digest

import (
	"context"
	"strings"
	"testing"
)

// runRegional sends to several recipients who share one CAIC area (and so one shared FullForecast).
func runRegional(t *testing.T) map[string]Message {
	t.Helper()
	emails := []string{"owner@example.com", "friend@example.com", "other@example.com"}
	ids, byUser := map[string][]string{}, map[string][]Area{}
	for _, e := range emails {
		ids[e] = []string{"uid-" + e}
		byUser["uid-"+e] = []Area{redMountain}
	}
	fc := redMountainForecast()
	mailer := &fakeMailer{}
	s, _ := newTestServiceWith(fakeInvites{emails: emails}, fakeAccounts{ids: ids}, fakeAreas{byUser: byUser}, mailer, newSentLog(), Options{Now: fixedNow})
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

// Since MEDI-472 the email quotes no full text, CAIC's Regional Discussion included, for anyone, so
// the Service has no way to read it: every email keeps the link to CAIC's page.
func TestRunGivesNobodyTheRegionalDiscussionTextButEveryoneTheLink(t *testing.T) {
	for to, m := range runRegional(t) {
		for name, part := range map[string]string{"text": m.Body, "html": m.HTML} {
			if strings.Contains(part, "Regional Discussion") {
				t.Errorf("%s part to %s quotes the Regional Discussion", name, to)
			}
			if !strings.Contains(part, "https://avalanche.state.co.us/") {
				t.Errorf("%s part to %s: link is missing", name, to)
			}
		}
	}
}
