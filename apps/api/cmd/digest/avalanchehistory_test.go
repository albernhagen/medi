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
	"testing"
	"time"

	"medi/internal/areas"
	"medi/internal/avalanchehistory"
	"medi/internal/digest"
	"medi/internal/firestorerest"
)

// brokenAvalanche fails every call to a source and to the store.
type brokenAvalanche struct{ avalanchehistory.US }

func (brokenAvalanche) Centers(context.Context) ([]avalanchehistory.Center, error) {
	return nil, errors.New("status 503")
}

type brokenCanada struct{ avalanchehistory.Canada }

func (brokenCanada) Forecasts(context.Context) ([]avalanchehistory.Record, error) {
	return nil, errors.New("status 503")
}

func TestRun_GivenTheAvalancheHistoryFailsOrRunsOutOfTime_ThenTheReportAndExitCodeStay(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	failing := avalancheHistoryStep{logger: logger, service: avalanchehistory.NewService(brokenCanada{}, brokenAvalanche{}, nil, logger,
		avalanchehistory.Options{Pause: time.Nanosecond})}
	outOfTime := func(ctx context.Context) {
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > avalancheHistoryTimeout {
			t.Error("the step has no 3-minute limit")
		}
		over, cancel := context.WithDeadline(ctx, time.Now())
		defer cancel()
		failing.run(over)
	}
	for name, digestRun := range map[string]fakeRunner{
		"all sent":   {report: digest.Report{Invited: 2, Sent: 2}},
		"one failed": {report: digest.Report{Invited: 2, Sent: 1, Failed: 1}},
		"stopped":    {err: errors.New("the invite list could not be read")},
	} {
		outcome := func(step func(context.Context)) string {
			var stdout, stderr bytes.Buffer
			code := run([]string{"-project", "demo-medi"}, localEnv, &stdout, &stderr, func(settings) (runner, error) {
				return nightly{digest: &digestRun, avalanche: step, logger: logger}, nil
			})
			return fmt.Sprintf("exit %d\n%s%s", code, stdout.String(), stderr.String())
		}
		want := outcome(nil)
		if got := outcome(failing.run); got != want {
			t.Errorf("%s: with a failing step %q, want %q", name, got, want)
		}
		if got := outcome(outOfTime); got != want {
			t.Errorf("%s: with a step out of time %q, want %q", name, got, want)
		}
	}
}

// onlyHost refuses a request to any other host.
type onlyHost struct {
	host string
	next http.RoundTripper
	t    *testing.T
}

func (o onlyHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.host {
		o.t.Errorf("called %s", r.URL)
		return nil, errors.New("no network in this test")
	}
	return o.next.RoundTrip(r)
}

func TestAvalancheHistory_GivenADemoProjectWithSamples_ThenItStoresRecordsAndCallsNoSource(t *testing.T) {
	stored, tiles := map[string]int{}, 0
	progress := map[string]json.RawMessage{}
	emulator := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ":batchGet") {
			var ask struct{ Documents []string }
			if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
				t.Error(err)
			}
			answers := []map[string]any{}
			for _, name := range ask.Documents {
				id := name[strings.LastIndex(name, "/")+1:]
				if fields := progress[id]; strings.HasSuffix(name, "/avalancheBackfills/"+id) && fields != nil {
					answers = append(answers, map[string]any{"found": map[string]any{"name": name, "fields": fields}})
				} else if stored[id] > 0 {
					answers = append(answers, map[string]any{"found": map[string]any{"name": name}})
				} else {
					answers = append(answers, map[string]any{"missing": name})
				}
			}
			_ = json.NewEncoder(w).Encode(answers)
			return
		}
		if strings.HasSuffix(r.URL.Path, ":commit") {
			var commit struct {
				Writes []struct{ Update struct{ Name string } }
			}
			if err := json.NewDecoder(r.Body).Decode(&commit); err != nil {
				t.Error(err)
			}
			for _, write := range commit.Writes {
				id := write.Update.Name[strings.LastIndex(write.Update.Name, "/")+1:]
				if !strings.Contains(write.Update.Name, "/avalancheZoneTiles/") || !strings.HasSuffix(id, "_2026-12-07") {
					t.Errorf("committed %s", write.Update.Name)
				}
				stored[id]++
				tiles++
			}
			_, _ = io.WriteString(w, "{}")
			return
		}
		if _, name, ok := strings.Cut(r.URL.Path, "/documents/avalancheBackfills/"); ok && r.Method == http.MethodPatch {
			var doc struct{ Fields json.RawMessage }
			if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
				t.Error(err)
			}
			progress[name] = doc.Fields
			return
		}
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/documents/avalancheForecasts") {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		stored[r.URL.Query().Get("documentId")]++
		_, _ = io.WriteString(w, "{}")
	}))
	defer emulator.Close()
	host := strings.TrimPrefix(emulator.URL, "http://")
	transport := http.DefaultTransport
	http.DefaultTransport = onlyHost{host: host, next: transport, t: t}
	defer func() { http.DefaultTransport = transport }()

	var s settings
	if code := run([]string{"-project", "demo-medi", "-avalanche-samples"}, localEnv, discard{}, discard{}, func(got settings) (runner, error) {
		s = got
		return &fakeRunner{}, nil
	}); code != 0 {
		t.Fatalf("code %d", code)
	}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: s.project, EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	step := openAvalancheHistory(s, adapters{client: client, invites: stubInvites{}, accounts: stubAccounts{}})
	// The digest runs several times a morning; the second run stores nothing twice.
	step.run(context.Background())
	step.run(context.Background())
	if tiles == 0 || len(stored)-tiles != 6 || stored["US_CAIC_2720_2026-12-07_20261206T233000Z"] != 1 {
		t.Errorf("stored %v, want Colorado's forecast, 5 Canadian ones and the zone map", stored)
	}
	for id, times := range stored {
		if times != 1 {
			t.Errorf("%s was written %d times", id, times)
		}
	}
	// Each run went back over 10 of the days since October 1; the recorded forecasts of those days were none.
	// The US backfill went through every week of both recorded centers.
	for name, next := range map[string]string{"CA": "2026-10-21", "US_BAC": "2026-12-12", "US_CAIC": "2026-12-12"} {
		got := string(progress[name])
		if !strings.Contains(got, `"nextDay":{"stringValue":"`+next+`"}`) || !strings.Contains(got, `"lastDay":{"stringValue":"2026-12-06"}`) {
			t.Errorf("the progress of %s = %s, want the next day %s", name, got, next)
		}
	}
}

// noCenters is a US source with nothing to save.
type noCenters struct{ avalanchehistory.US }

func (noCenters) Centers(context.Context) ([]avalanchehistory.Center, error) { return nil, nil }

// oneCanada answers the nightly call for the forecasts with err and the one for the zone map with mapErr. It
// counts the backfill's calls.
type oneCanada struct {
	err, mapErr error
	past        int
}

func (c *oneCanada) Forecasts(context.Context) ([]avalanchehistory.Record, error) {
	// Without a zone the record is not stored, but the zone map is asked for.
	return []avalanchehistory.Record{{}}, c.err
}
func (c *oneCanada) Outlines(context.Context) (map[string]avalanchehistory.Outline, error) {
	return nil, c.mapErr
}
func (c *oneCanada) ForecastsOn(ctx context.Context, _ time.Time) ([]avalanchehistory.Record, error) {
	if d, ok := ctx.Deadline(); !ok || time.Until(d) > avalancheBackfillTimeout {
		return nil, errors.New("the backfill has no 1-minute limit")
	}
	c.past++
	return nil, nil
}

// noProgress is a store with nothing in it.
type noProgress struct{ avalanchehistory.BackfillStore }

func (noProgress) Progress(context.Context, string) (avalanchehistory.Progress, error) {
	return avalanchehistory.Progress{}, nil
}
func (noProgress) SaveProgress(context.Context, string, avalanchehistory.Progress) error { return nil }

func TestAvalancheHistory_RunsTheBackfillOnlyAfterCanadasForecastsWereRead(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	opts := avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return time.Date(2026, 12, 31, 12, 30, 0, 0, time.UTC) }}
	for name, tc := range map[string]struct {
		err, mapErr error
		want        int
	}{
		"the nightly call worked":      {nil, nil, avalanchehistory.BackfillCalls},
		"the nightly call failed":      {errors.New("status 503"), nil, 0},
		"the nightly call was refused": {fmt.Errorf("%w: status 429", avalanchehistory.ErrBlocked), nil, 0},
		"the zone map failed":          {nil, errors.New("status 503"), avalanchehistory.BackfillCalls},
		"the zone map was refused":     {nil, fmt.Errorf("%w: status 429", avalanchehistory.ErrBlocked), 0},
	} {
		canada := &oneCanada{err: tc.err, mapErr: tc.mapErr}
		avalancheHistoryStep{logger: logger, service: avalanchehistory.NewService(canada, noCenters{}, noProgress{}, logger, opts),
			canadaBackfill: avalanchehistory.NewBackfill("CA", canada, noProgress{}, logger, opts)}.run(context.Background())
		if canada.past != tc.want {
			t.Errorf("%s: %d backfill calls, want %d", name, canada.past, tc.want)
		}
	}
}

// oneUS has one center, whose nightly list answers with err. It counts the backfill's lists.
type oneUS struct {
	avalanchehistory.US
	err  error
	past int
}

func (u *oneUS) Centers(context.Context) ([]avalanchehistory.Center, error) {
	return []avalanchehistory.Center{{ID: "A"}}, nil
}
func (u *oneUS) Forecasts(ctx context.Context, _ avalanchehistory.Center, _, _ string) ([]avalanchehistory.Record, error) {
	// In this test only the backfill's calls have a time limit.
	limit, ok := ctx.Deadline()
	if !ok {
		return nil, u.err
	}
	if time.Until(limit) <= usAvalancheBackfillTimeout {
		u.past++
	}
	return nil, nil
}

// noRecords is a store with no records and the progress it is told.
type noRecords struct {
	avalanchehistory.USBackfillStore
	progress map[string]avalanchehistory.Progress
}

func (n noRecords) Progress(_ context.Context, name string) (avalanchehistory.Progress, error) {
	return n.progress[name], nil
}
func (n noRecords) SaveProgress(_ context.Context, name string, p avalanchehistory.Progress) error {
	n.progress[name] = p
	return nil
}

func TestAvalancheHistory_RunsTheUSBackfillAfterTheNightlyRunUntilItIsFinished(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	opts := avalanchehistory.Options{Pause: time.Nanosecond, Now: func() time.Time { return time.Date(2026, 12, 31, 12, 30, 0, 0, time.UTC) }}
	nobody := func(context.Context) ([]avalanchehistory.Point, error) { return nil, nil }
	for name, tc := range map[string]struct {
		err   error
		areas func(context.Context) ([]avalanchehistory.Point, error)
		want  int
	}{
		// October 1 to December 30 in steps of 6 days.
		"the nightly list worked":      {nil, nobody, 16},
		"the nightly list failed":      {errors.New("status 503"), nobody, 0},
		"the nightly list was refused": {fmt.Errorf("%w: status 429", avalanchehistory.ErrBlocked), nobody, 0},
		"the areas could not be read":  {nil, func(context.Context) ([]avalanchehistory.Point, error) { return nil, errors.New("status 503") }, 0},
	} {
		us, store := &oneUS{err: tc.err}, noRecords{progress: map[string]avalanchehistory.Progress{}}
		step := avalancheHistoryStep{logger: logger, areas: tc.areas, usBackfill: avalanchehistory.NewUSBackfill(us, store, logger, opts),
			service: avalanchehistory.NewService(&oneCanada{err: errors.New("status 503")}, us, store, logger, opts)}
		step.run(context.Background())
		step.run(context.Background())
		if us.past != tc.want {
			t.Errorf("%s: %d backfill calls, want %d", name, us.past, tc.want)
		}
	}
}

func TestSavedPoints_GivenOnePersonsAreasCantBeRead_ThenAnError(t *testing.T) {
	accounts := stubAccounts{"a@example.com": {"uid-a"}, "b@example.com": {"uid-b"}}
	broken := ""
	list := areasList(func(_ context.Context, userID string) ([]areas.Area, error) {
		if userID == broken {
			return nil, errors.New("status 503")
		}
		return []areas.Area{{Latitude: 39.6, Longitude: -105.9}}, nil
	})
	read := func() ([]avalanchehistory.Point, error) {
		return savedPoints(context.Background(), stubInvites{"a@example.com", "b@example.com"}, accounts, list, slog.New(slog.DiscardHandler))
	}
	if got, err := read(); err != nil || len(got) != 2 || got[0] != (avalanchehistory.Point{Latitude: 39.6, Longitude: -105.9}) {
		t.Errorf("points = %+v, %v", got, err)
	}
	broken = "uid-b"
	if got, err := read(); err == nil {
		t.Errorf("one unreadable person gave %+v, want an error", got)
	}
}
