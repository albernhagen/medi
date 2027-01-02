package chartmodels

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type memory map[string][]string

func (m memory) Hidden(_ context.Context, userID string) ([]string, error) { return m[userID], nil }

func (m memory) SetHidden(_ context.Context, userID string, hidden []string) error {
	m[userID] = hidden
	return nil
}

func TestSetHidden_GivenAListAtTheLimits_ThenItIsSaved(t *testing.T) {
	full := make([]string, MaxHidden)
	for i := range full {
		full[i] = "Model" + strings.Repeat("x", i)
	}
	for _, hidden := range [][]string{{}, {"a"}, {"EcmwfAifs025Single", "Unknown9"}, {strings.Repeat("Z", 64)}, full} {
		store := memory{}
		if err := NewService(store).SetHidden(t.Context(), "uid-1", hidden); err != nil {
			t.Errorf("%v: %v", hidden, err)
		}
		if got, _ := NewService(store).Hidden(t.Context(), "uid-1"); got == nil || !slices.Equal(got, hidden) {
			t.Errorf("saved %v, want %v", got, hidden)
		}
	}
}

func TestSetHidden_GivenABadList_ThenItIsRefusedAndTheSavedOneStays(t *testing.T) {
	for name, hidden := range map[string][]string{
		"21 models":     slices.Repeat([]string{"GfsSeamless"}, MaxHidden+1),
		"an empty id":   {"GfsSeamless", ""},
		"65 characters": {strings.Repeat("a", 65)},
		"a slash":       {"gfs/seamless"},
		"a space":       {"Gfs Seamless"},
		"a new line":    {"GfsSeamless\n"},
		"not ASCII":     {"Modèle"},
	} {
		store := memory{"uid-1": {"EcmwIfs"}}
		if err := NewService(store).SetHidden(t.Context(), "uid-1", hidden); !errors.Is(err, ErrInvalidModels) {
			t.Errorf("%s: err = %v, want ErrInvalidModels", name, err)
		}
		if got := store["uid-1"]; !slices.Equal(got, []string{"EcmwIfs"}) {
			t.Errorf("%s: saved %v", name, got)
		}
	}
}
