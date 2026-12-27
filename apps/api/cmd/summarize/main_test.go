package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
)

// Red Mountain Pass, Colorado, read at 8:00 AM Denver time on 2026-12-27.
var now = time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)

func redMountainPass() *summary.Bundle {
	published := time.Date(2026, 12, 26, 23, 30, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC)
	rated := func(level int, name string) summary.Band {
		return summary.Band{Level: level, Name: name, State: "rated"}
	}
	return &summary.Bundle{
		Point:    summary.Point{Latitude: 37.9, Longitude: -107.71, ElevationM: 3390},
		TimeZone: "America/Denver",
		Days:     []string{"2026-12-27", "2026-12-28", "2026-12-29"},
		Avalanche: summary.AvalancheSection{
			Source: "avalanche.org", CenterID: "CAIC", ZoneID: "2660", Kind: "forecast",
			PublishedAt: &published, ExpiresAt: &expires,
			DangerRatings: []summary.DangerDay{{
				Date: "2026-12-27", ValidDay: "current",
				Upper: rated(2, "Moderate"), Middle: rated(2, "Moderate"), Lower: rated(1, "Low"),
			}},
			Problems: []summary.Problem{{Rank: 1, Name: "Persistent Slab", Locations: []string{"south middle", "south upper"}}},
		},
	}
}

const answer = `{"summary": "Moderate danger near and above treeline, Low below.",
	"ride": [{"aspect": "W", "band": "near", "reason": "No listed problem on W."},
	         {"aspect": "S", "band": "near", "reason": "Sunny."}],
	"avoid": [{"aspect": "S", "band": "above", "reason": "Persistent Slab."}],
	"watch": ["Wind-stiffened slabs."], "gaps": ["The forecast expires at 4:30 PM."]}`

type opened struct {
	model string
	fake  *summarytest.Fake
	calls int
}

func (o *opened) open(model string) (*deps, error) {
	o.calls++
	o.model = model
	name := model
	if name == "" {
		name = "claude-haiku-5-5"
	}
	return &deps{
		locate: func(lat, lon float64) (*types.ForecastPoint, error) {
			return &types.ForecastPoint{Coordinates: types.Coords{Latitude: lat, Longitude: lon}, TimeZone: "America/Denver"}, nil
		},
		build:      func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainPass(), nil },
		summarizer: o.fake,
		model:      name,
		now:        func() time.Time { return now },
	}, nil
}

func TestRunPrintsSummarySuggestionsAndTokens(t *testing.T) {
	o := &opened{fake: &summarytest.Fake{Result: summary.Result{Text: answer, InputTokens: 8123, OutputTokens: 245}}}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-lat", "37.8989", "-lon", "-107.7128", "-model", "claude-sonnet-5-5"}, &stdout, &stderr, o.open)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if o.model != "claude-sonnet-5-5" {
		t.Errorf("model passed = %q", o.model)
	}
	got := stdout.String()
	for _, want := range []string{
		"Model: claude-sonnet-5-5",
		"Tokens: 8123 in, 245 out",
		"CAIC zone 2660, expires 2026-12-27 4:30 PM MST",
		"Moderate danger near and above treeline, Low below.",
		"W near treeline: No listed problem on W.",
		"S above treeline: Persistent Slab.",
		"Wind-stiffened slabs.",
		"The forecast expires at 4:30 PM.",
		"ride S near treeline: " + summary.DropProblemAspect,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output is missing %q:\n%s", want, got)
		}
	}
	if req := o.fake.Requests(); len(req) != 1 || req[0].System != summary.SystemPrompt {
		t.Errorf("want one request with the system prompt; got %d", len(req))
	}
}

func TestRunWithoutModelUsesTheDefault(t *testing.T) {
	o := &opened{fake: &summarytest.Fake{Result: summary.Result{Text: answer}}}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lat", "37.8989", "-lon", "-107.7128"}, &stdout, &stderr, o.open); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if o.model != "" || !strings.Contains(stdout.String(), "Model: claude-haiku-5-5") {
		t.Errorf("model passed = %q; output %q", o.model, stdout.String())
	}
}

func TestRunRejectedAnswerPrintsTokensAndFails(t *testing.T) {
	o := &opened{fake: &summarytest.Fake{Result: summary.Result{Text: "Not JSON", InputTokens: 50, OutputTokens: 3}}}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-lat", "37.8989", "-lon", "-107.7128"}, &stdout, &stderr, o.open); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "Tokens: 50 in, 3 out") || !strings.Contains(stderr.String(), "no summary") {
		t.Errorf("stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

func TestRunChecksFlagsBeforeOpening(t *testing.T) {
	for name, args := range map[string][]string{
		"no lat":       {"-lon", "-107.7128"},
		"no lon":       {"-lat", "37.8989"},
		"lat too big":  {"-lat", "91", "-lon", "-107.7128"},
		"extra arg":    {"-lat", "37.8989", "-lon", "-107.7128", "now"},
		"unknown flag": {"-lat", "37.8989", "-lon", "-107.7128", "-x"},
	} {
		t.Run(name, func(t *testing.T) {
			o := &opened{fake: &summarytest.Fake{}}
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr, o.open); code != 2 {
				t.Errorf("exit %d, want 2", code)
			}
			if o.calls != 0 {
				t.Error("a bad call must not build the services")
			}
		})
	}
}

func TestRunReportsOpenErrors(t *testing.T) {
	var stdout, stderr bytes.Buffer
	open := func(string) (*deps, error) { return nil, errors.New("set MEDI_ANTHROPIC_APIKEY") }
	if code := run([]string{"-lat", "37.8989", "-lon", "-107.7128"}, &stdout, &stderr, open); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "MEDI_ANTHROPIC_APIKEY") {
		t.Errorf("stderr %q", stderr.String())
	}
}

func TestRunCounterAllowsOneRequestAndItsRetry(t *testing.T) {
	c := &runCounter{}
	for i := 1; i <= requestsPerRun; i++ {
		if n, err := c.Take(context.Background(), "2026-12-27", 40); err != nil || n != i {
			t.Fatalf("Take %d = %d, %v", i, n, err)
		}
	}
	if _, err := c.Take(context.Background(), "2026-12-27", 40); !errors.Is(err, summary.ErrLimitReached) {
		t.Errorf("Take past the run's limit = %v, want ErrLimitReached", err)
	}
}
