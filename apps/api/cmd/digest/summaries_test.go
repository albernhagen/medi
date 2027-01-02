package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/firestorerest"
	"medi/internal/history"
	"medi/internal/morningemail"
	"medi/internal/providers/absnow"
	"medi/internal/providers/bcsnow"
	"medi/internal/snowpack"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
)

// The summaries a run makes before it sends (MEDI-782): the real digest and summary services over a fake
// Claude server, stores in memory and a mailbox.

const madeSummary = "Low danger near treeline today. Light wind."

// mailbox is everyone invited and their areas, and the mail they got. It stands in for the ports around the
// conditions.
type mailbox struct {
	areas map[string][]digest.Area // by email, which is the user ID too
	sent  []digest.Message
	// forecast answers the wait for the avalanche forecast; nil means no zone anywhere.
	forecast *digest.AvalancheForecast
}

type (
	boxInvites struct{ *mailbox }
	boxAreas   struct{ *mailbox }
	boxClaims  map[string]bool
)

func (b boxInvites) List(context.Context) ([]string, error) {
	var emails []string
	for email := range b.areas {
		emails = append(emails, email)
	}
	return emails, nil
}

func (m *mailbox) Send(_ context.Context, msg digest.Message) error {
	m.sent = append(m.sent, msg)
	return nil
}

func (m *mailbox) UserIDs(_ context.Context, email string) ([]string, error) {
	return []string{email}, nil
}

func (b boxAreas) List(_ context.Context, uid string) ([]digest.Area, error) {
	return b.areas[uid], nil
}

func (m *mailbox) Forecast(context.Context, float64, float64) (digest.AvalancheForecast, error) {
	if m.forecast == nil {
		return digest.AvalancheForecast{}, digest.ErrNoAvalanche
	}
	return *m.forecast, nil
}

func (c boxClaims) Sent(_ context.Context, email, _ string) (bool, error) { return c[email], nil }
func (c boxClaims) Claim(_ context.Context, email, _ string) (bool, error) {
	c[email] = true
	return true, nil
}
func (c boxClaims) Release(_ context.Context, email, _ string) error { delete(c, email); return nil }

// usedUp is the shared daily count with no request left.
type usedUp struct{}

func (usedUp) Take(_ context.Context, _ string, limit int) (int, error) {
	return limit, summary.ErrLimitReached
}

// summaryRun is one digest run at ContractNow, 06:00 in Denver, for people who wait until waitUntil.
type summaryRun struct {
	mailbox
	bundle func(p types.ForecastPoint) *summary.Bundle // redMountainBundle when nil
	store  *summarytest.Store
	shared summary.CallCounter // the day's 40; a new count when nil
	// dailyCap is MEDI_ANTHROPIC_DAILYCAP, status Claude's answer (200 when 0), noKey leaves the key out.
	dailyCap, status int
	noKey            bool
	waitUntil        string // "" doesn't wait

	requests atomic.Int32
	logs     bytes.Buffer
}

// run runs the command and returns its exit code.
func (r *summaryRun) run(t *testing.T) int {
	t.Helper()
	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		r.requests.Add(1)
		if r.status != 0 {
			w.WriteHeader(r.status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"stop_reason": "end_turn",
			"content": []map[string]string{{"type": "text", "text": summarytest.ValidAnswer}}})
	}))
	defer claude.Close()
	if r.store == nil {
		r.store = &summarytest.Store{}
	}
	if r.shared == nil {
		r.shared = &summarytest.Counter{}
	}
	logger := slog.New(slog.NewTextHandler(&r.logs, nil))
	now := func() time.Time { return summarytest.ContractNow }
	cfg := &config.Config{}
	cfg.App.UserAgent, cfg.Anthropic.DailyCap = testUserAgent, 40
	if r.dailyCap != 0 {
		cfg.Anthropic.DailyCap = r.dailyCap
	}
	if !r.noKey {
		cfg.Anthropic.APIKey = "test-key"
	}
	f := newTestForecasts(func(p types.ForecastPoint) (*summary.Bundle, error) {
		if r.bundle != nil {
			return r.bundle(p), nil
		}
		return redMountainBundle(), nil
	}, r.store)
	f.logger = logger
	f.ask = openSummaries(cfg, logger, summary.CallShare{Own: &summarytest.Counter{}, Shared: r.shared, Max: digestClaudeCap}, r.store, claude.URL, now)
	times, err := morningemail.Parse("06:00", "America/Denver", r.waitUntil)
	if err != nil {
		t.Fatal(err)
	}
	return run([]string{"-project", "demo-medi"}, localEnv, io.Discard, &r.logs, func(settings) (runner, error) {
		return digest.NewService(boxInvites{&r.mailbox}, &r.mailbox, boxAreas{&r.mailbox}, f, boxClaims{}, &r.mailbox, logger,
			digest.Options{Now: now, Avalanche: &r.mailbox, SendTimes: everyone(times)}), nil
	})
}

// everyone gives each account the same send time.
type everyone morningemail.Settings

func (e everyone) Get(context.Context, string) (morningemail.Settings, bool, error) {
	return morningemail.Settings(e), true, nil
}

// withSummary counts the emails that show text.
func (r *summaryRun) withSummary(text string) int {
	n := 0
	for _, m := range r.sent {
		if strings.Contains(m.Body, text) {
			n++
		}
	}
	return n
}

func oneArea() mailbox {
	return mailbox{areas: map[string][]digest.Area{"a@example.com": {redMountainArea}}}
}

// stored is a summary stored before the run, made age ago from the bundle's forecast.
func stored(t *testing.T, age time.Duration) *summarytest.Store {
	t.Helper()
	b := redMountainBundle()
	store := &summarytest.Store{}
	if err := store.Put(context.Background(), summary.Stored{ShareKey: b.ShareKey, InputHash: "sha256:earlier",
		Conditions: summary.Conditions{Summary: "Stored earlier.", Ride: []summary.Suggestion{}, Watch: []string{}, Gaps: []string{}},
		MadeAt:     summarytest.ContractNow.Add(-age), Forecast: summary.ForecastOf(b)}); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestDigestGivenNoUsableStoredSummaryThenItMakesOneBeforeSending(t *testing.T) {
	for name, store := range map[string]*summarytest.Store{
		"nothing stored":         {},
		"stored yesterday night": stored(t, 9*time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			before := store.Puts()
			r := &summaryRun{mailbox: oneArea(), store: store}
			if code := r.run(t); code != 0 || r.requests.Load() != 1 || store.Puts() != before+1 {
				t.Fatalf("code %d, %d requests, %d stored; want one new summary stored\n%s", code, r.requests.Load(), store.Puts()-before, r.logs.String())
			}
			if len(r.sent) != 1 || r.withSummary(madeSummary) != 1 || r.withSummary("Made today 6:00 AM.") != 1 {
				t.Errorf("sent %+v, want one email with the new summary", r.sent)
			}
		})
	}
}

func TestDigestGivenAUsableStoredSummaryThenItAsksClaudeNothing(t *testing.T) {
	r := &summaryRun{mailbox: oneArea(), store: stored(t, time.Hour)}
	if code := r.run(t); code != 0 || r.requests.Load() != 0 || r.withSummary("Stored earlier.") != 1 {
		t.Errorf("code %d, %d requests, sent %+v; want the stored summary and no request", code, r.requests.Load(), r.sent)
	}
}

func TestDigestGivenAnExpiredAvalancheForecastThenItAsksClaudeNothing(t *testing.T) {
	r := &summaryRun{mailbox: oneArea(), bundle: func(types.ForecastPoint) *summary.Bundle {
		b := redMountainBundle()
		expired := summarytest.ContractNow.Add(-time.Minute)
		b.Avalanche.ExpiresAt = &expired
		return b
	}}
	if code := r.run(t); code != 0 || r.requests.Load() != 0 || len(r.sent) != 1 {
		t.Errorf("code %d, %d requests, %d sent; want the email and no request", code, r.requests.Load(), len(r.sent))
	}
}

// Two people saved the same point and a third one a few meters away: all three have one share key.
func TestDigestGivenAreasWithOneShareKeyThenAtMostOneRequest(t *testing.T) {
	near := redMountainArea
	near.Latitude += 0.0001
	for name, c := range map[string]struct {
		run  *summaryRun
		want int // emails with the summary
	}{
		"Claude answers": {&summaryRun{}, 3},
		"Claude fails":   {&summaryRun{status: http.StatusServiceUnavailable}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			c.run.areas = map[string][]digest.Area{"a@example.com": {redMountainArea}, "b@example.com": {redMountainArea}, "c@example.com": {near}}
			if code := c.run.run(t); code != 0 || c.run.requests.Load() != 1 || len(c.run.sent) != 3 {
				t.Fatalf("code %d, %d requests, %d sent; want 3 emails for one request", code, c.run.requests.Load(), len(c.run.sent))
			}
			if got := c.run.withSummary(madeSummary); got != c.want {
				t.Errorf("%d emails show the summary, want %d", got, c.want)
			}
		})
	}
}

func TestDigestGivenADailyLimitIsReachedThenTheEmailsGoWithoutNewSummaries(t *testing.T) {
	const people = digestClaudeCap + 3
	for name, c := range map[string]struct {
		dailyCap int
		shared   summary.CallCounter
		want     int
	}{
		"the digest's own 20":    {40, nil, digestClaudeCap},
		"the shared daily cap":   {5, nil, 5},
		"all used by page views": {40, usedUp{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := &summaryRun{dailyCap: c.dailyCap, shared: c.shared,
				// Each person's point has a share key of its own.
				bundle: func(p types.ForecastPoint) *summary.Bundle {
					b := redMountainBundle()
					b.ShareKey = fmt.Sprintf("sk2-%.0f", p.Coordinates.Latitude*1000)
					return b
				}}
			r.areas = map[string][]digest.Area{}
			for i := range people {
				a := redMountainArea
				a.Latitude = 37 + float64(i)/100
				r.areas[fmt.Sprintf("p%d@example.com", i)] = []digest.Area{a}
			}
			code := r.run(t)
			if code != 0 || len(r.sent) != people {
				t.Fatalf("code %d, %d sent; want all %d emails", code, len(r.sent), people)
			}
			if int(r.requests.Load()) != c.want || r.withSummary(madeSummary) != c.want {
				t.Errorf("%d requests, %d emails with a summary; want %d", r.requests.Load(), r.withSummary(madeSummary), c.want)
			}
		})
	}
}

func TestDigestGivenAFailedSummaryRequestThenTheEmailGoesAsBeforeAndTheExitCodeIs0(t *testing.T) {
	broken := &summarytest.Store{Err: errors.New("firestore answered 503")}
	for name, c := range map[string]struct {
		store    *summarytest.Store
		status   int
		requests int32
		want     string
	}{
		"nothing stored":            {nil, http.StatusInternalServerError, 1, ""},
		"one stored, still current": {stored(t, 9*time.Hour), http.StatusInternalServerError, 1, "Stored earlier."},
		"one stored too long ago":   {stored(t, 25*time.Hour), http.StatusInternalServerError, 1, ""},
		"the store can't be read":   {broken, 0, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := &summaryRun{mailbox: oneArea(), store: c.store, status: c.status}
			if code := r.run(t); code != 0 || len(r.sent) != 1 || r.requests.Load() != c.requests {
				t.Fatalf("code %d, %d sent, %d requests; want one email and %d requests", code, len(r.sent), r.requests.Load(), c.requests)
			}
			if c.want != "" && r.withSummary(c.want) != 1 || c.want == "" && r.withSummary("Written by AI") != 0 {
				t.Errorf("want the summary %q in:\n%s", c.want, r.sent[0].Body)
			}
			if !strings.Contains(r.logs.String(), "a new summary was not made") {
				t.Errorf("the failure was not logged:\n%s", r.logs.String())
			}
		})
	}
}

func TestDigestGivenAPersonWaitingForAnAvalancheForecastThenItAsksClaudeNothing(t *testing.T) {
	r := &summaryRun{mailbox: oneArea(), waitUntil: "07:30"}
	published := summarytest.ContractNow.Add(-23 * time.Hour)
	r.forecast = &digest.AvalancheForecast{Published: published, Expires: published.Add(24 * time.Hour)}
	if code := r.run(t); code != 0 || r.requests.Load() != 0 || len(r.sent) != 0 {
		t.Errorf("code %d, %d requests, %d sent; want the person to wait at no cost", code, r.requests.Load(), len(r.sent))
	}
}

func TestDigestGivenNoClaudeKeyThenItSaysSoOnceAndSendsWhatIsStored(t *testing.T) {
	r := &summaryRun{noKey: true, store: stored(t, 9*time.Hour)}
	r.areas = map[string][]digest.Area{"a@example.com": {redMountainArea}, "b@example.com": {redMountainArea}}
	if code := r.run(t); code != 0 || r.requests.Load() != 0 || r.withSummary("Stored earlier.") != 2 || r.withSummary("Made yesterday 9:00 PM.") != 2 {
		t.Errorf("code %d, %d requests, sent %+v; want the stored summary twice", code, r.requests.Load(), r.sent)
	}
	if n := strings.Count(r.logs.String(), "MEDI_ANTHROPIC_APIKEY"); n != 1 {
		t.Errorf("the missing key is logged %d times, want once:\n%s", n, r.logs.String())
	}
}

// A slow Claude may use the run's time for summaries, and never the end of the run, which sends the email.
func TestTimeBudgetIsSharedAndLeavesTheEndOfTheRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hang := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
		start := time.Now()
		b := &timeBudget{left: 4 * time.Minute}
		if err := b.run(context.Background(), func(context.Context) error { time.Sleep(time.Minute); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := b.run(context.Background(), hang); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 4*time.Minute {
			t.Errorf("err %v after %s, want a stop at 4 minutes in all", err, time.Since(start))
		}
		if err := b.run(context.Background(), hang); !errors.Is(err, errNoSummaryTime) {
			t.Errorf("err %v, want no call with the budget used up", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		start, b = time.Now(), &timeBudget{left: 4 * time.Minute}
		b.endsWith(ctx)
		if err := b.run(ctx, hang); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 2*time.Minute || ctx.Err() != nil {
			t.Errorf("err %v after %s, want a stop a minute before the run's end", err, time.Since(start))
		}
		if err := b.run(ctx, hang); !errors.Is(err, errNoSummaryTime) {
			t.Errorf("err %v, want no call in the run's last minute", err)
		}
	})
}

// pastDays stands in for the history service: 6 inches of new snow on every day asked for, after 5 seconds.
type pastDays struct{ calls int }

func (p *pastDays) Get(ctx context.Context, _, _ float64, from, to string) (*history.History, error) {
	p.calls++
	select {
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out := &history.History{}
	snow := 6.0
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, err
	}
	for d := first; d.Format(time.DateOnly) <= to; d = d.AddDate(0, 0, 1) {
		out.Days = append(out.Days, history.Day{Date: d.Format(time.DateOnly), Station: &snowpack.HistoryDay{NewSnowIn: &snow}})
	}
	return out, nil
}

// The past days are read under a 20-second limit of their own, which is not the end of the run.
func TestDigestReadsThePastDaysForASummaryUntilTheRunsLastMinute(t *testing.T) {
	for name, c := range map[string]struct {
		runLeft time.Duration
		calls   int
		used    time.Duration
	}{
		"a fresh run":                {timeout, 1, 5 * time.Second},
		"the run's last minute":      {summaryReserve, 0, 0},
		"3 seconds before that":      {summaryReserve + 3*time.Second, 1, 3 * time.Second},
		"a run without a time limit": {0, 1, 5 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := context.Background()
				if c.runLeft > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, c.runLeft)
					defer cancel()
				}
				days := &pastDays{}
				f := newTestForecasts(nil, nil)
				f.build = summary.NewBuilder(summary.Sources{History: history.SummaryDays{
					Logger: f.logger, Service: timedHistory{service: days, budget: f.summaryTime}}}, f.now).Build
				r, err := f.pointRead(ctx, redMountainArea)
				if err != nil {
					t.Fatal(err)
				}
				if days.calls != c.calls || f.summaryTime.left != summaryBudget-c.used {
					t.Errorf("%d reads, %s of the budget left; want %d reads that used %s", days.calls, f.summaryTime.left, c.calls, c.used)
				}
				got := r.bundle.History
				if whole := c.used == 5*time.Second; whole != (got.Missing == "") {
					t.Fatalf("past days missing = %q, want them in the bundle: %v", got.Missing, whole)
				}
				if got.Missing == "" && (len(got.Days) != summary.HistoryDays || got.Days[0].NewSnowIn == nil || *got.Days[0].NewSnowIn != 6) {
					t.Errorf("past days = %+v, want %d days with 6 inches", got.Days, summary.HistoryDays)
				}
			})
		})
	}
}

func TestOpenForecastsMakesNewSummariesOnlyWithAClaudeKey(t *testing.T) {
	t.Setenv("MEDI_APP_USERAGENT", testUserAgent)
	t.Setenv("MEDI_APP_ENVIRONMENT", "local")
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.DiscardHandler)
	for key, want := range map[string]bool{"": false, "test-key": true} {
		t.Setenv("MEDI_ANTHROPIC_APIKEY", key)
		f, _, err := openForecasts(settings{logger: logger, userAgent: testUserAgent}, client,
			bcsnow.NewClient(logger, testUserAgent), absnow.NewClient(logger, testUserAgent))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.ask != nil; got != want {
			t.Errorf("key %q: makes summaries = %v, want %v", key, got, want)
		}
	}
}
