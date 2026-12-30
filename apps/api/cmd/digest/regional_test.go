package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/digest"
)

type fakeRegionalService struct {
	d   *avalanche.RegionalDiscussion
	err error
}

func (f fakeRegionalService) GetRegionalDiscussion(float64, float64) (*avalanche.RegionalDiscussion, error) {
	return f.d, f.err
}

func TestRegionalLookupGivesPlainText(t *testing.T) {
	issued := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	r := regionalLookup{fakeRegionalService{d: &avalanche.RegionalDiscussion{
		Title: "Central Mountains", IssuedAt: issued, Content: "<p>First <b>point</b>.</p><p>Mail a@example.org</p>"}}}
	got, err := r.For(context.Background(), digest.Area{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Central Mountains" || !got.IssuedAt.Equal(issued) || got.Text != "First point.\n\nMail a@example.org" && got.Text != "First point.\nMail a@example.org" {
		t.Errorf("got %+v", got)
	}
	if strings.Contains(got.Text, "<") {
		t.Errorf("text has markup: %q", got.Text)
	}
}

func TestRegionalLookupGivenAnExpiredDiscussionThenNone(t *testing.T) {
	r := regionalLookup{fakeRegionalService{d: &avalanche.RegionalDiscussion{Title: "Central Mountains", Expired: true, Content: "<p>Old.</p>"}}}
	if got, err := r.For(context.Background(), digest.Area{}); got != nil || err != nil {
		t.Errorf("got %+v, %v; want no text and no error", got, err)
	}
}

func TestRegionalLookupPassesErrorsOn(t *testing.T) {
	r := regionalLookup{fakeRegionalService{err: avalanche.ErrDiscussionPaused}}
	if _, err := r.For(context.Background(), digest.Area{}); !errors.Is(err, avalanche.ErrDiscussionPaused) {
		t.Errorf("err = %v", err)
	}
}

func TestOpenCAICGivenNoOwnerThenThereIsNoReader(t *testing.T) {
	s := settings{logger: slog.Default()}
	for _, owner := range []string{"", "  ", " , "} {
		if c := openCAIC(s, config.CAICConfig{OwnerEmail: owner}, "ua"); c.reader != nil || len(c.readers) != 0 {
			t.Errorf("owner %q: got %+v", owner, c)
		}
	}
	if c := openCAIC(s, config.CAICConfig{OwnerEmail: " Owner@Example.com ,friend@example.com"}, "ua"); c.reader == nil || !slices.Equal(c.readers, []string{"owner@example.com", "friend@example.com"}) {
		t.Errorf("got %+v", c)
	}
}
