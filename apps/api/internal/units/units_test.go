package units_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/units"
	"medi/internal/units/unitstest"
)

func TestParse_GivenAnythingButTheTwoSystems_ThenErrInvalid(t *testing.T) {
	for _, s := range []string{"", "Metric", " metric", "metric ", "kelvin", "null"} {
		if got, err := units.Parse(s); !errors.Is(err, units.ErrInvalid) || got != units.None {
			t.Errorf("Parse(%q) = %q, %v", s, got, err)
		}
	}
	for _, want := range []units.System{units.Imperial, units.Metric} {
		if got, err := units.Parse(string(want)); err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v", want, got, err)
		}
	}
}

func TestDecide_GivenAChoiceAndAreas_ThenTheChoiceThenCanadaThenInches(t *testing.T) {
	const denver, vancouver, edmonton = "America/Denver", "America/Vancouver", "America/Edmonton"
	for _, tc := range []struct {
		name   string
		choice units.System
		zones  []string
		want   units.System
	}{
		{"metric chosen, US areas", units.Metric, []string{denver}, units.Metric},
		{"inches chosen, Canadian areas", units.Imperial, []string{vancouver}, units.Imperial},
		{"all in Canada", units.None, []string{vancouver, edmonton}, units.Metric},
		{"one in the US, last", units.None, []string{vancouver, denver}, units.Imperial},
		{"one in the US, first", units.None, []string{denver, vancouver}, units.Imperial},
		{"all in the US", units.None, []string{denver}, units.Imperial},
		{"no areas", units.None, nil, units.Imperial},
	} {
		if got := units.Decide(tc.choice, tc.zones); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// zonesFunc is a units.Areas.
type zonesFunc func(ctx context.Context, userID string) ([]string, error)

func (f zonesFunc) Zones(ctx context.Context, userID string) ([]string, error) { return f(ctx, userID) }

func inCanada(context.Context, string) ([]string, error) { return []string{"America/Vancouver"}, nil }

func TestFor_GivenAChoice_ThenItWithoutReadingTheAreas(t *testing.T) {
	store := unitstest.NewStore()
	store.Choices["uid-1"] = units.Metric
	service := units.NewService(store, zonesFunc(func(context.Context, string) ([]string, error) {
		t.Error("the saved areas were read")
		return nil, nil
	}))
	if got, err := service.For(context.Background(), "uid-1"); err != nil || got != units.Metric {
		t.Errorf("units = %q, %v", got, err)
	}
}

func TestFor_GivenTheChoiceOrTheAreasCantBeRead_ThenInchesAndTheError(t *testing.T) {
	down := errors.New("firestore answered 503")
	broken := unitstest.NewStore()
	broken.Err = down
	// Canadian areas would say metric: without the choice, Medi can't know that is right.
	for name, service := range map[string]*units.Service{
		"the choice": units.NewService(broken, zonesFunc(inCanada)),
		"the areas": units.NewService(unitstest.NewStore(), zonesFunc(func(context.Context, string) ([]string, error) {
			return nil, down
		})),
	} {
		if got, err := service.For(context.Background(), "uid-1"); !errors.Is(err, down) || got != units.Imperial {
			t.Errorf("%s: units = %q, %v", name, got, err)
		}
	}
}

// slowStore takes a while to say there is no choice, and doesn't notice that its caller gave up.
type slowStore struct {
	*unitstest.Store
	wait time.Duration
}

func (s slowStore) Get(context.Context, string) (units.System, error) {
	time.Sleep(s.wait)
	return units.None, nil
}

func TestFor_GivenSlowReads_ThenItStopsWaitingAfter2SecondsInTotal(t *testing.T) {
	for _, tc := range []struct {
		name          string
		choice, areas time.Duration
		want          units.System
		took          time.Duration
	}{
		{"both inside the limit", time.Second, 900 * time.Millisecond, units.Metric, 1900 * time.Millisecond},
		{"each inside the limit, together over it", 1500 * time.Millisecond, 1500 * time.Millisecond, units.Imperial, units.MaxWait},
		{"a read that hangs", time.Hour, 0, units.Imperial, units.MaxWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				service := units.NewService(slowStore{unitstest.NewStore(), tc.choice}, zonesFunc(func(ctx context.Context, userID string) ([]string, error) {
					time.Sleep(tc.areas)
					return inCanada(ctx, userID)
				}))
				start := time.Now()
				got, err := service.For(context.Background(), "uid-1")
				if took := time.Since(start); got != tc.want || took != tc.took {
					t.Errorf("units = %q after %v, want %q after %v", got, took, tc.want, tc.took)
				}
				if late := tc.took == units.MaxWait; late != errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("err = %v", err)
				}
				time.Sleep(2 * time.Hour) // let the read left behind end
			})
		})
	}
}

func TestSet_GivenAnInvalidValue_ThenNothingChanges(t *testing.T) {
	store := unitstest.NewStore()
	service := units.NewService(store, zonesFunc(inCanada))
	if got, err := service.Set(context.Background(), "uid-1", "metric"); err != nil || got != units.Metric {
		t.Fatalf("set = %q, %v", got, err)
	}
	if _, err := service.Set(context.Background(), "uid-1", "both"); !errors.Is(err, units.ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
	if len(store.Choices) != 1 || store.Choices["uid-1"] != units.Metric {
		t.Errorf("choices = %v", store.Choices)
	}
}
