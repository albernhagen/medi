// Command summarize writes one conditions summary for a point and prints it, with the suggestions the
// safety check dropped and the token counts, so Andy can compare models by hand (MEDI-182):
//
//	go run ./cmd/summarize -lat 37.8989 -lon -107.7128
//	go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-sonnet-5-5
//
// It reads the same settings as the API: MEDI_APP_USERAGENT and MEDI_ANTHROPIC_APIKEY are required,
// and -model overrides MEDI_ANTHROPIC_MODEL. Each run calls the weather and avalanche sources once, looks
// up the point's location, then the county of the rounded point for its mountain region, and sends one
// Claude request (two with the adapter's retry). A run needs no Firestore, so it doesn't count against the
// API's daily cap: runCounter allows the two requests and no more.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"strings"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/memorylog"
	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/providers/anthropic"
	"medi/internal/providers/avcan"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/weather"
)

// timeout bounds one run, the Claude request included.
const timeout = 2 * time.Minute

// deps is what one run needs. Tests pass fakes.
type deps struct {
	locate     func(lat, lon float64) (*types.ForecastPoint, error)
	build      func(types.ForecastPoint) (*summary.Bundle, error)
	summarizer summary.Summarizer
	model      string
	now        func() time.Time
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, openDeps))
}

// openDeps builds the real services, the same way the API does.
func openDeps(model string) (*deps, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Anthropic.APIKey) == "" {
		return nil, errors.New("set MEDI_ANTHROPIC_APIKEY: without it no summary can be written")
	}
	if model == "" {
		model = cfg.Anthropic.Model
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	budget := openmeteo.NewDailyBudget(cfg.OpenMeteo.DailyCap, time.Now, logger)
	weatherSvc, err := weather.NewWeatherService(cfg, logger, budget, nil)
	if err != nil {
		return nil, err
	}
	townSvc, err := weather.NewTownForecastService(cfg, logger)
	if err != nil {
		return nil, err
	}
	usAlertSvc, err := weather.NewUSAlertService(cfg, logger)
	if err != nil {
		return nil, err
	}
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, err
	}
	locationSvc := location.NewLocationService(logger, cfg.App.UserAgent, tzSvc, budget)
	// The command has no Firestore: the reports are collected into memory, without the older months.
	avalancheLog := avalanchelog.NewService(memorylog.New(), []avalanchelog.Source{avcanlog.New(avcan.NewClient(logger, cfg.App.UserAgent), time.Now)},
		avalanchelog.Options{Now: time.Now, Logger: logger, RecentOnly: true})
	builder := summary.NewBuilder(summary.Sources{
		Forecast:     weatherSvc,
		Discussion:   weatherSvc,
		Avalanche:    avalanche.NewAvalancheService(logger, cfg.App.UserAgent, tzSvc),
		TownForecast: townSvc,
		USAlerts:     usAlertSvc,
		Observations: avalanche.NewReportsService(logger, avalancheLog, tzSvc, time.Now),
		Locations:    locationSvc,
	}, time.Now)
	client := anthropic.NewClient(logger, anthropic.Options{
		APIKey:    cfg.Anthropic.APIKey,
		Model:     model,
		UserAgent: cfg.App.UserAgent,
		Counter:   &runCounter{},
	})
	return &deps{
		locate:     locationSvc.GetForecastPoint,
		build:      builder.Build,
		summarizer: client,
		model:      client.Model(),
		now:        time.Now,
	}, nil
}

// requestsPerRun is one Claude request and the adapter's one retry.
const requestsPerRun = 2

// runCounter is the summary.CallCounter for one run of the command.
type runCounter struct{ used int }

// Take allows requestsPerRun calls, or fewer when limit is lower.
func (c *runCounter) Take(_ context.Context, _ string, limit int) (int, error) {
	if c.used >= min(limit, requestsPerRun) {
		return c.used, fmt.Errorf("%w: %d requests sent in this run", summary.ErrLimitReached, c.used)
	}
	c.used++
	return c.used, nil
}

const usage = "usage: summarize -lat <latitude> -lon <longitude> [-model <claude model>]"

// run is the whole command; it returns the exit code. It checks the flags before it builds anything,
// so a bad call makes no request.
func run(args []string, stdout, stderr io.Writer, open func(model string) (*deps, error)) int {
	flags := flag.NewFlagSet("summarize", flag.ContinueOnError)
	flags.SetOutput(stderr)
	lat := flags.Float64("lat", math.NaN(), "latitude, -90 to 90 (required)")
	lon := flags.Float64("lon", math.NaN(), "longitude, -180 to 180 (required)")
	model := flags.String("model", "", "Claude model to use; default MEDI_ANTHROPIC_MODEL")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 || math.IsNaN(*lat) || math.IsNaN(*lon) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if *lat < -90 || *lat > 90 || *lon < -180 || *lon > 180 {
		fmt.Fprintln(stderr, "latitude must be -90 to 90 and longitude -180 to 180")
		return 2
	}

	d, err := open(strings.TrimSpace(*model))
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	point, err := d.locate(*lat, *lon)
	if err != nil {
		fmt.Fprintln(stderr, "error: look up the point:", err)
		return 1
	}
	bundle, err := d.build(*point)
	if err != nil {
		fmt.Fprintln(stderr, "error: gather the sources:", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := summary.NewWriter(d.summarizer, d.now).Write(ctx, bundle)

	fmt.Fprintf(stdout, "Model: %s\n", d.model)
	fmt.Fprintf(stdout, "Point: %.2f, %.2f, %d m, %s\n", bundle.Point.Latitude, bundle.Point.Longitude, bundle.Point.ElevationM, bundle.TimeZone)
	fmt.Fprintf(stdout, "Avalanche forecast: %s\n", forecastLine(bundle, d.now()))
	fmt.Fprintf(stdout, "Tokens: %d in, %d out\n", out.InputTokens, out.OutputTokens)
	if err != nil {
		fmt.Fprintln(stderr, "no summary:", err)
		return 1
	}
	printConditions(stdout, out)
	return 0
}

// forecastLine says whether the avalanche forecast is current, which decides whether ride and avoid
// items can be shown.
func forecastLine(b *summary.Bundle, now time.Time) string {
	av := b.Avalanche
	if av.Missing != "" {
		return "none (" + av.Missing + ")"
	}
	name := strings.TrimSpace(av.CenterID + " zone " + av.ZoneID)
	if _, ok := summary.CurrentDanger(b, now); !ok {
		return name + ", not current: no ride or avoid items"
	}
	loc, err := time.LoadLocation(b.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	return name + ", expires " + av.ExpiresAt.In(loc).Format("2006-01-02 3:04 PM MST")
}

func printConditions(w io.Writer, out summary.Written) {
	c := out.Conditions
	fmt.Fprintf(w, "\nSummary\n  %s\n", c.Summary)
	printSuggestions(w, "Ride", c.Ride)
	printSuggestions(w, "Avoid", c.Avoid)
	printList(w, "Watch", c.Watch)
	printList(w, "Gaps", c.Gaps)
	if len(out.Dropped) > 0 {
		fmt.Fprintln(w, "\nLeft out of Ride by the safety check")
		for _, d := range out.Dropped {
			fmt.Fprintf(w, "  %s %s treeline: %s\n", d.Aspect, d.Band, d.Why)
		}
	}
}

func printSuggestions(w io.Writer, title string, items []summary.Suggestion) {
	fmt.Fprintf(w, "\n%s\n", title)
	if len(items) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	for _, s := range items {
		var parts []string
		for _, part := range []string{s.Title, summary.Where(s.Places), s.Reason} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		fmt.Fprintf(w, "  %s\n", strings.Join(parts, ": "))
	}
}

func printList(w io.Writer, title string, items []string) {
	fmt.Fprintf(w, "\n%s\n", title)
	if len(items) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	for _, s := range items {
		fmt.Fprintf(w, "  %s\n", s)
	}
}
