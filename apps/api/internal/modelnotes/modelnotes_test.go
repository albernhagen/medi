package modelnotes_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"medi/internal/modelnotes"
	"medi/internal/modelnotes/modelnotestest"
)

// oneArea is a user's only area, in Denver.
type oneArea struct{}

func (oneArea) Zone(_ context.Context, userID, areaID string) (string, error) {
	if userID != "uid-1" || areaID != "a1" {
		return "", modelnotes.ErrAreaNotFound
	}
	return "America/Denver", nil
}

// It is 11 PM on December 29 in Denver and already December 30 in UTC.
var now = time.Date(2026, 12, 30, 6, 0, 0, 0, time.UTC)

func newService() (*modelnotes.Service, *modelnotestest.Store) {
	store := modelnotestest.NewStore()
	at := now
	clock := func() time.Time { at = at.Add(time.Second); return at }
	return modelnotes.NewService(store, oneArea{}, []string{"EcmwIfs", "GfsSeamless"}, clock), store
}

func note(date, text string) modelnotes.Note {
	return modelnotes.Note{Model: "EcmwIfs", Date: date, Text: text}
}

func TestAdd_GivenANote_ThenItIsTrimmedAndStored(t *testing.T) {
	service, store := newService()
	// 500 characters of more than one byte each are not too long.
	for _, text := range []string{"Ran low in northwest flow\nagain", strings.Repeat("é", modelnotes.MaxTextLength)} {
		got, err := service.Add(context.Background(), "uid-1", "a1", note("2026-12-29", " \n"+text+"\t "))
		if err != nil {
			t.Fatal(err)
		}
		if got.ID == "" || got.Text != text || got.Model != "EcmwIfs" || got.Date != "2026-12-29" || got.CreatedAt.IsZero() {
			t.Errorf("note = %+v", got)
		}
	}
	if n := len(store.Notes[[2]string{"uid-1", "a1"}]); n != 2 {
		t.Errorf("%d notes stored, want 2", n)
	}
}

func TestAdd_GivenABadNote_ThenItsErrorAndNothingIsStored(t *testing.T) {
	for name, tc := range map[string]struct {
		note modelnotes.Note
		want error
	}{
		"empty text":                   {note("2026-12-29", " \n\t "), modelnotes.ErrInvalidText},
		"501 characters":               {note("2026-12-29", strings.Repeat("a", 501)), modelnotes.ErrInvalidText},
		"no model":                     {modelnotes.Note{Date: "2026-12-29", Text: "x"}, modelnotes.ErrInvalidModel},
		"another model":                {modelnotes.Note{Model: "ECMWF", Date: "2026-12-29", Text: "x"}, modelnotes.ErrInvalidModel},
		"no date":                      {note("", "x"), modelnotes.ErrInvalidDate},
		"a day that isn't one":         {note("2026-02-30", "x"), modelnotes.ErrInvalidDate},
		"a time":                       {note("2026-12-29T10:00:00Z", "x"), modelnotes.ErrInvalidDate},
		"today in UTC, tomorrow there": {note("2026-12-30", "x"), modelnotes.ErrFutureDate},
	} {
		service, store := newService()
		if _, err := service.Add(context.Background(), "uid-1", "a1", tc.note); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
		if len(store.Notes) != 0 {
			t.Errorf("%s: stored %v", name, store.Notes)
		}
	}
}

func TestAdd_GivenTheAreaIsFull_ThenErrLimitReached(t *testing.T) {
	service, store := newService()
	key := [2]string{"uid-1", "a1"}
	store.Notes[key] = make([]modelnotes.Note, modelnotes.MaxNotes-1)
	if _, err := service.Add(context.Background(), "uid-1", "a1", note("2026-12-29", "the 100th")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Add(context.Background(), "uid-1", "a1", note("2026-12-29", "one more")); !errors.Is(err, modelnotes.ErrLimitReached) {
		t.Errorf("err = %v, want ErrLimitReached", err)
	}
	if len(store.Notes[key]) != modelnotes.MaxNotes {
		t.Errorf("%d notes", len(store.Notes[key]))
	}
}

func TestList_GivenNotes_ThenNewestDateFirstAndTheAreasZone(t *testing.T) {
	service, _ := newService()
	for _, n := range []modelnotes.Note{note("2026-12-20", "c"), note("2026-12-29", "b"), note("2026-12-29", "a"), note("2025-12-31", "d")} {
		if _, err := service.Add(context.Background(), "uid-1", "a1", n); err != nil {
			t.Fatal(err)
		}
	}
	notes, zone, err := service.List(context.Background(), "uid-1", "a1")
	if err != nil || zone != "America/Denver" {
		t.Fatalf("zone = %q, %v", zone, err)
	}
	var texts string
	for _, n := range notes {
		texts += n.Text
	}
	// On one date, the note written last comes first.
	if texts != "abcd" {
		t.Errorf("order = %q, want abcd", texts)
	}
}

func TestListAndAdd_GivenAnotherUsersArea_ThenErrAreaNotFound(t *testing.T) {
	service, store := newService()
	if _, _, err := service.List(context.Background(), "uid-2", "a1"); !errors.Is(err, modelnotes.ErrAreaNotFound) {
		t.Errorf("list: %v", err)
	}
	if _, err := service.Add(context.Background(), "uid-2", "a1", note("2026-12-29", "")); !errors.Is(err, modelnotes.ErrAreaNotFound) {
		t.Errorf("add: %v", err)
	}
	if len(store.Notes) != 0 {
		t.Errorf("stored %v", store.Notes)
	}
}
