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

func TestAllow_GivenALongerWindow_ThenTheCountLastsThatLong(t *testing.T) {
	c := &clock{time.Unix(1000, 0)}
	l := NewWindow(1, time.Hour, c.now)
	l.Allow("a")
	c.t = c.t.Add(time.Hour - time.Second)
	if ok, wait := l.Allow("a"); ok || wait != time.Second {
		t.Fatalf("got ok=%v wait=%v, want refused with 1s", ok, wait)
	}
	c.t = c.t.Add(time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("request after an hour refused")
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

func TestPerInstance_GivenTheLimitAndInstances_ThenSplitsItRoundingDown(t *testing.T) {
	cases := []struct{ limit, instances, want int }{
		{60, 3, 20},
		{60, 1, 60},
		{61, 3, 20},
		{2, 3, 1},
		{60, 0, 60},
	}
	for _, c := range cases {
		if got := PerInstance(c.limit, c.instances); got != c.want {
			t.Errorf("PerInstance(%d, %d) = %d, want %d", c.limit, c.instances, got, c.want)
		}
	}
}

// One user sends a request every 100 ms for 5 minutes, spread round-robin over 3 instances that each
// count on their own. In any 60 seconds no more than twice the limit may be allowed (MEDI-278).
func TestAllow_GivenThreeInstancesSharingTheLimit_ThenAUserNeverGetsMoreThanTwiceTheLimitInAMinute(t *testing.T) {
	const limit, instances = 60, 3
	c := &clock{time.Unix(1000, 0)}
	limiters := make([]*Limiter, instances)
	for i := range limiters {
		limiters[i] = New(PerInstance(limit, instances), c.now)
	}
	start := c.t
	var allowed []time.Time
	for i := 0; i < 3000; i++ {
		c.t = start.Add(time.Duration(i) * 100 * time.Millisecond)
		if ok, _ := limiters[i%instances].Allow("a"); ok {
			allowed = append(allowed, c.t)
		}
	}
	if len(allowed) == 0 {
		t.Fatal("no request allowed")
	}
	most := 0
	for i := range allowed {
		n := 0
		for j := i; j < len(allowed) && allowed[j].Sub(allowed[i]) < time.Minute; j++ {
			n++
		}
		most = max(most, n)
	}
	if most > 2*limit {
		t.Fatalf("%d requests allowed in one minute, want at most %d", most, 2*limit)
	}
	// Over 5 minutes each instance allows about 20 a minute: the user still gets the limit overall.
	if len(allowed) < 4*limit {
		t.Fatalf("only %d requests allowed in 5 minutes, want at least %d", len(allowed), 4*limit)
	}
}

// The worst burst: the user fills every instance's window, then fills each again the moment it resets.
func TestAllow_GivenABurstAcrossThreeInstancesAtAWindowEnd_ThenAtMostTwiceTheLimit(t *testing.T) {
	const limit, instances = 60, 3
	c := &clock{time.Unix(1000, 0)}
	limiters := make([]*Limiter, instances)
	for i := range limiters {
		limiters[i] = New(PerInstance(limit, instances), c.now)
	}
	burst := func() int {
		n := 0
		for _, l := range limiters {
			for i := 0; i < 100; i++ {
				if ok, _ := l.Allow("a"); ok {
					n++
				}
			}
		}
		return n
	}
	first := burst()
	c.t = c.t.Add(Window)
	if total := first + burst(); total > 2*limit {
		t.Fatalf("%d requests allowed within one minute, want at most %d", total, 2*limit)
	}
	if first != limit {
		t.Fatalf("first burst allowed %d, want the limit %d", first, limit)
	}
}
