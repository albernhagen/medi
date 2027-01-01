package main

import (
	"context"
	"testing"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/areas/areastest"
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
		if list[0].EmailOff != c.emailOff || list[0].ChoiceUnread != c.unread {
			t.Errorf("%s: off %v, unread %v; want %v and %v", name, list[0].EmailOff, list[0].ChoiceUnread, c.emailOff, c.unread)
		}
	}
}
