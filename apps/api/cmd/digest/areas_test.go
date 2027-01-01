package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/areastest"
	"medi/internal/digest"
	"medi/internal/units"
)

func TestSavedAreasGivesTheDailyEmailChoice(t *testing.T) {
	on, off := true, false
	for name, c := range map[string]struct {
		area             areas.Area
		emailOff, unread bool
	}{
		"nothing saved":       {area: areas.Area{}},
		"another alert saved": {area: areas.Area{Alerts: alerts.Changes{alerts.Danger: {Email: &off}, alerts.Daily: {Phone: &on}}}},
		"off":                 {area: areas.Area{Alerts: alerts.Changes{alerts.Daily: {Email: &off}}}, emailOff: true},
		"unread":              {area: areas.Area{DailyEmailUnread: true}, unread: true},
	} {
		store := areastest.NewStore()
		if _, err := store.Create(context.Background(), "uid", c.area, 1, false); err != nil {
			t.Fatal(err)
		}
		list, err := savedAreas{store: store}.List(context.Background(), "uid")
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: %+v, %v", name, list, err)
		}
		if saved, _ := store.List(context.Background(), "uid"); list[0].ID == "" || list[0].ID != saved[0].ID {
			t.Errorf("%s: ID %q, want the saved area's", name, list[0].ID)
		}
		if list[0].EmailOff != c.emailOff || list[0].ChoiceUnread != c.unread {
			t.Errorf("%s: off %v, unread %v; want %v and %v", name, list[0].EmailOff, list[0].ChoiceUnread, c.emailOff, c.unread)
		}
	}
}

// unitStore is units.Store with each account's choice and failure; it keeps the accounts it was asked for.
type unitStore struct {
	units.Store // Set is never called
	choices     map[string]units.System
	errs        map[string]error
	asked       []string
}

func (s *unitStore) Get(_ context.Context, id string) (units.System, error) {
	s.asked = append(s.asked, id)
	return s.choices[id], s.errs[id]
}

// zonesByLatitude finds a zone for the latitudes it knows.
type zonesByLatitude map[float64]string

func (z zonesByLatitude) GetTimezone(latitude, _ float64) (string, error) {
	if zone := z[latitude]; zone != "" {
		return zone, nil
	}
	return "", errors.New("no zone at 12.345")
}

func TestRecipientUnits(t *testing.T) {
	zones := zonesByLatitude{50.1: "America/Vancouver", 51.3: "America/Edmonton", 39.5: "America/Denver"}
	whistler, lakeLouise, vail, atSea := digest.Area{Latitude: 50.1}, digest.Area{Latitude: 51.3}, digest.Area{Latitude: 39.5}, digest.Area{Latitude: 12.345}
	canada := []digest.Area{whistler, lakeLouise}
	down := errors.New("firestore answered 503")
	for name, c := range map[string]struct {
		choices map[string]units.System
		errs    map[string]error
		areas   []digest.Area
		metric  bool
		fails   string
		asked   []string
	}{
		"a choice of metric":                {choices: map[string]units.System{"one": units.Metric}, areas: []digest.Area{vail}, metric: true, asked: []string{"one"}},
		"a choice of inches in Canada":      {choices: map[string]units.System{"one": units.Imperial}, areas: canada, asked: []string{"one"}},
		"the first of two choices":          {choices: map[string]units.System{"one": units.Imperial, "two": units.Metric}, areas: canada, asked: []string{"one"}},
		"only the second account chose":     {choices: map[string]units.System{"two": units.Metric}, areas: []digest.Area{vail}, metric: true, asked: []string{"one", "two"}},
		"no choice, every area in Canada":   {areas: canada, metric: true, asked: []string{"one", "two"}},
		"no choice, one area in the US":     {areas: []digest.Area{whistler, vail}, asked: []string{"one", "two"}},
		"the first account unread":          {choices: map[string]units.System{"two": units.Metric}, errs: map[string]error{"one": down}, areas: canada, fails: "503", asked: []string{"one"}},
		"a choice before an unread account": {choices: map[string]units.System{"one": units.Metric}, errs: map[string]error{"two": down}, areas: canada, metric: true, asked: []string{"one"}},
		"no choice, an area with no zone":   {areas: []digest.Area{whistler, atSea}, fails: "no time zone", asked: []string{"one", "two"}},
		"a choice, an area with no zone":    {choices: map[string]units.System{"one": units.Metric}, areas: []digest.Area{atSea}, metric: true, asked: []string{"one"}},
	} {
		store := &unitStore{choices: c.choices, errs: c.errs}
		metric, err := recipientUnits{store: store, zones: zones}.Metric(context.Background(), []string{"one", "two"}, c.areas)
		if metric != c.metric || (err != nil) != (c.fails != "") || !slices.Equal(store.asked, c.asked) {
			t.Errorf("%s: metric %v, %v, asked %v; want %v, asked %v", name, metric, err, store.asked, c.metric, c.asked)
		}
		if err != nil && (!strings.Contains(err.Error(), c.fails) || strings.Contains(err.Error(), "12.345")) {
			t.Errorf("%s: error %q, want %q and no saved point", name, err, c.fails)
		}
	}
}
