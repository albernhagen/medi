package ttlcache

import (
	"errors"
	"testing"
	"time"
)

func TestLoad_KeepsValuesAndFailuresUntilTheyExpire(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	down := errors.New("down")
	for name, fail := range map[string]error{"value": nil, "failure": down} {
		c := New[int](2)
		calls := 0
		load := func(at time.Time) error {
			_, err := c.Load("a", at,
				func() (int, error) { calls++; return calls, fail },
				func(int, error) time.Duration { return time.Minute })
			return err
		}
		for _, at := range []time.Time{now, now.Add(time.Minute - 1), now.Add(time.Minute)} {
			if err := load(at); !errors.Is(err, fail) {
				t.Errorf("%s: err = %v, want %v", name, err, fail)
			}
		}
		if calls != 2 {
			t.Errorf("%s: fetched %d times, want 2: once, then again when it expired", name, calls)
		}
	}
}

func TestLoad_IsBounded(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := New[int](2)
	for i, key := range []string{"a", "b", "c"} {
		_, _ = c.Load(key, now,
			func() (int, error) { return i, nil },
			func(int, error) time.Duration { return time.Duration(i+1) * time.Minute })
	}
	if len(c.entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(c.entries))
	}
	if _, ok := c.entries["a"]; ok {
		t.Error("the entry expiring soonest should have been evicted")
	}
}

func TestGet_GivesOnlyAValueThatHasNotExpired(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := New[int](2)
	minute := func(int, error) time.Duration { return time.Minute }
	_, _ = c.Load("value", now, func() (int, error) { return 7, nil }, minute)
	_, _ = c.Load("failure", now, func() (int, error) { return 7, errors.New("down") }, minute)
	if v, ok := c.Get("value", now); v != 7 || !ok {
		t.Errorf("value = %d, %v", v, ok)
	}
	for key, at := range map[string]time.Time{"value": now.Add(time.Minute), "failure": now, "other": now} {
		if v, ok := c.Get(key, at); v != 0 || ok {
			t.Errorf("%s at %v = %d, %v, want none", key, at, v, ok)
		}
	}
}
