package ratelimit

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestAllow_GivenMoreThanTheLimit_ThenRefusesWithTimeToReset(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := New(3, c.now)
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	c.t = c.t.Add(20 * time.Second)
	ok, wait := l.Allow("a")
	if ok || wait != 40*time.Second {
		t.Fatalf("got ok=%v wait=%v, want refused with 40s", ok, wait)
	}
}

func TestAllow_GivenTheWindowResets_ThenServesAgain(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := New(1, c.now)
	l.Allow("a")
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("second request allowed")
	}
	c.t = c.t.Add(Window)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("request after reset refused")
	}
}

func TestAllow_GivenOneUserOverTheLimit_ThenOthersAreServed(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := New(1, c.now)
	l.Allow("a")
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("a not limited")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("b refused because of a")
	}
}

func TestAllow_GivenIdleUsers_ThenTheirCountsAreDropped(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := New(5, c.now)
	l.Allow("a")
	l.Allow("b")
	if l.Len() != 2 {
		t.Fatalf("Len = %d, want 2", l.Len())
	}
	c.t = c.t.Add(Window + time.Second)
	l.Allow("c")
	if l.Len() != 1 {
		t.Fatalf("Len = %d after idle window, want 1 (only c)", l.Len())
	}
}
