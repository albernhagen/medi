package alerts_test

import (
	"errors"
	"reflect"
	"testing"

	"medi/internal/alerts"
)

func ptr[T any](v T) *T { return &v }

func TestChoices_GivenNoChanges_ThenTheDefaults(t *testing.T) {
	want := alerts.Choices{
		alerts.Daily:              {Email: true},
		alerts.Danger:             {Phone: true, Level: 4},
		alerts.AvalancheWarning:   {Phone: true},
		alerts.NewForecast:        {},
		alerts.Snow:               {Inches: 6},
		alerts.WeatherWarning:     {},
		alerts.NewVideo:           {Email: true},
		alerts.ForecastAfterEmail: {Email: true},
	}
	for name, changes := range map[string]alerts.Changes{"nil": nil, "empty": {}} {
		if got := changes.Choices(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

func TestNormalise_GivenDefaultsAndChanges_ThenOnlyTheChangesAreKept(t *testing.T) {
	got, err := alerts.Normalise(alerts.Changes{
		alerts.Daily:  {Email: ptr(true), Phone: ptr(false)},
		alerts.Danger: {Email: ptr(true), Phone: ptr(true), Level: ptr(3)},
		alerts.Snow:   {Phone: ptr(true), Inches: ptr(6)},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := alerts.Changes{
		alerts.Danger: {Email: ptr(true), Level: ptr(3)},
		alerts.Snow:   {Phone: ptr(true)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	choices := got.Choices()
	if choices[alerts.Danger] != (alerts.Choice{Email: true, Phone: true, Level: 3}) ||
		choices[alerts.Snow] != (alerts.Choice{Phone: true, Inches: 6}) ||
		choices[alerts.Daily] != (alerts.Choice{Email: true}) {
		t.Errorf("choices = %+v", choices)
	}
}

func TestNormalise_GivenAnAmountAtOrPastTheLimits_ThenKeptOrRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		asked alerts.Changes
		want  error
	}{
		"level 2":           {alerts.Changes{alerts.Danger: {Level: ptr(2)}}, alerts.ErrInvalidLevel},
		"level 3":           {alerts.Changes{alerts.Danger: {Level: ptr(3)}}, nil},
		"level 5":           {alerts.Changes{alerts.Danger: {Level: ptr(5)}}, nil},
		"level 6":           {alerts.Changes{alerts.Danger: {Level: ptr(6)}}, alerts.ErrInvalidLevel},
		"level 0 for daily": {alerts.Changes{alerts.Daily: {Level: ptr(0)}}, alerts.ErrInvalidLevel},
		"level for snow":    {alerts.Changes{alerts.Snow: {Level: ptr(4)}}, alerts.ErrInvalidLevel},
		"0 inches":          {alerts.Changes{alerts.Snow: {Inches: ptr(0)}}, alerts.ErrInvalidInches},
		"1 inch":            {alerts.Changes{alerts.Snow: {Inches: ptr(1)}}, nil},
		"36 inches":         {alerts.Changes{alerts.Snow: {Inches: ptr(36)}}, nil},
		"37 inches":         {alerts.Changes{alerts.Snow: {Inches: ptr(37)}}, alerts.ErrInvalidInches},
		"inches for danger": {alerts.Changes{alerts.Danger: {Inches: ptr(6)}}, alerts.ErrInvalidInches},
		"unknown type":      {alerts.Changes{"earthquake": {Email: ptr(true)}}, alerts.ErrUnknownType},
		"type in capitals":  {alerts.Changes{"Daily": {}}, alerts.ErrUnknownType},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := alerts.Normalise(tc.asked)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want == nil && !reflect.DeepEqual(got, tc.asked) {
				t.Errorf("got %+v, want %+v", got, tc.asked)
			}
		})
	}
}

// A document written before the types or limits changed must still read.
func TestChoices_GivenAStoredTypeOrAmountNoLongerAllowed_ThenItIsIgnored(t *testing.T) {
	got := alerts.Changes{
		"retired":     {Email: ptr(true)},
		alerts.Danger: {Email: ptr(true), Level: ptr(1)},
		alerts.Snow:   {Inches: ptr(99), Level: ptr(4)},
	}.Choices()
	want := alerts.Changes{alerts.Danger: {Email: ptr(true)}}.Choices()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestChoices_GivenACallerChangesTheAnswer_ThenTheDefaultsStay(t *testing.T) {
	alerts.Changes(nil).Choices()[alerts.Daily] = alerts.Choice{}
	if !alerts.Changes(nil).Choices()[alerts.Daily].Email {
		t.Error("the defaults changed")
	}
}
