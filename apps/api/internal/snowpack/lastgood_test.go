package snowpack

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/providers/snotel"
)

const keeperWait = 4 * time.Second

// fakeSummaryStore is a SummaryStore in memory. Each call takes delay, or until its context ends.
type fakeSummaryStore struct {
	mu         sync.Mutex
	docs       map[[2]float64]SavedSummary
	getErr     error
	putErr     error
	delay      time.Duration
	gets, puts int
}

func (f *fakeSummaryStore) Get(ctx context.Context, lat, lon float64) (*SavedSummary, error) {
	err := f.pause(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if err = errors.Join(err, f.getErr); err != nil {
		return nil, err
	}
	saved, ok := f.docs[[2]float64{lat, lon}]
	if !ok {
		return nil, nil
	}
	return &saved, nil
}

func (f *fakeSummaryStore) Put(ctx context.Context, lat, lon float64, saved SavedSummary) error {
	err := f.pause(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts++
	if err = errors.Join(err, f.putErr); err != nil {
		return err
	}
	if f.docs == nil {
		f.docs = map[[2]float64]SavedSummary{}
	}
	f.docs[[2]float64{lat, lon}] = saved
	return nil
}

func (f *fakeSummaryStore) pause(ctx context.Context) error {
	select {
	case <-time.After(f.delay):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// slowLister gives the station list after delay the first time and at once from then on, like the real one,
// which keeps the list in memory.
type slowLister struct {
	fakeLister
	delay time.Duration
	first sync.Once
}

func (l *slowLister) ListStations() ([]Station, error) {
	l.first.Do(func() { time.Sleep(l.delay) })
	return l.fakeLister.ListStations()
}

// newProcess is a keeper over a season service with nothing in memory, as in a new API process. Its station
// list takes delay, and the readings are Red Mountain's.
func newProcess(t *testing.T, store SummaryStore, delay time.Duration, listErr error, now time.Time, logs *bytes.Buffer) *SummaryKeeper {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(logs, nil))
	c := &clock{now}
	live := NewSeasonServiceWithSource(&slowLister{fakeLister: fakeLister{mapStations(stationsFixture), listErr}, delay: delay},
		NewSNOTELNormals(&fakeNormalsProvider{recent: map[string][]snotel.StationData{"713:CO:SNTL": loadNormalsFixture(t)}}), logger, c.now)
	return NewSummaryKeeper(live, store, logger, c.now)
}

func TestSummaryKeeper_GivenAnEmptyCacheAndASourceSlowerThanTheWait_ThenTheSavedSummaryOnTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store := &fakeSummaryStore{delay: 50 * time.Millisecond}
		first, err := newProcess(t, store, 0, nil, redNow, &logs).Start(redLat, redLon, keeperWait).Wait()
		if err != nil || store.puts != 1 {
			t.Fatalf("first process: %+v, %v, %d saves", first, err, store.puts)
		}

		start := time.Now()
		got, err := newProcess(t, store, 5300*time.Millisecond, nil, redNow, &logs).Start(redLat, redLon, keeperWait).Wait()
		if err != nil || got.Date != "2026-12-29" || *got.PercentOfNormal != 124 || got.Station.Name != "Red Mountain Pass" {
			t.Errorf("second process: %+v, %v; want the saved summary", got, err)
		}
		if took := time.Since(start); took != keeperWait {
			t.Errorf("took %v, want the wait, %v", took, keeperWait)
		}
		time.Sleep(10 * time.Second) // the late live summary comes in
		synctest.Wait()
		if store.puts != 2 {
			t.Errorf("saves = %d, want the late live summary saved too", store.puts)
		}
	})
}

func TestSummaryKeeper_GivenTheSourceFails_ThenTheSavedSummaryWhileItsReadingIsAtMost3DaysOld(t *testing.T) {
	// The reading is from December 29, and the station's day starts at 08:00 UTC.
	for _, tc := range []struct {
		now  time.Time
		want bool
	}{
		{redNow, true},
		{time.Date(2027, 1, 2, 7, 59, 0, 0, time.UTC), true},
		{time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC), false},
	} {
		synctest.Test(t, func(t *testing.T) {
			var logs bytes.Buffer
			store := &fakeSummaryStore{}
			if _, err := newProcess(t, store, 0, nil, redNow, &logs).Start(redLat, redLon, keeperWait).Wait(); err != nil {
				t.Fatal(err)
			}
			down := errors.New("snotel down")
			start := time.Now()
			got, err := newProcess(t, store, 0, down, tc.now, &logs).Start(redLat, redLon, keeperWait).Wait()
			if tc.want && (err != nil || got.Date != "2026-12-29") {
				t.Errorf("at %v: %+v, %v; want the saved summary", tc.now, got, err)
			}
			if !tc.want && (got != nil || !errors.Is(err, down)) {
				t.Errorf("at %v: %+v, %v; want the source's error", tc.now, got, err)
			}
			if took := time.Since(start); took != 0 {
				t.Errorf("at %v: waited %v after the source had failed", tc.now, took)
			}
		})
	}
}

func TestSummaryKeeper_GivenTheLiveSummaryIsInMemory_ThenNoReadAndNoSecondSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store := &fakeSummaryStore{}
		k := newProcess(t, store, 0, nil, redNow, &logs)
		for range 3 {
			if got, err := k.Start(redLat, redLon, keeperWait).Wait(); err != nil || got.Date != "2026-12-29" {
				t.Fatalf("got %+v, %v", got, err)
			}
		}
		if store.puts != 1 || store.gets != 0 {
			t.Errorf("saves %d, reads %d; want 1 and 0", store.puts, store.gets)
		}
	})
}

func TestSummaryKeeper_GivenALiveSummaryAfterTheWaitButBeforeWaitIsCalled_ThenTheLiveOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store := &fakeSummaryStore{}
		p := newProcess(t, store, 5*time.Second, nil, redNow, &logs).Start(redLat, redLon, keeperWait)
		time.Sleep(6 * time.Second)
		if got, err := p.Wait(); err != nil || got.Date != "2026-12-29" {
			t.Errorf("got %+v, %v; want the live summary", got, err)
		}
	})
}

func TestSummaryKeeper_GivenTheSaveOfALateSummaryFailed_ThenTheNextLoadSavesItBeforeAnswering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store := &fakeSummaryStore{delay: time.Hour} // stands in for no CPU after the answer: the save times out
		k := newProcess(t, store, 5*time.Second, nil, redNow, &logs)
		if got, err := k.Start(redLat, redLon, keeperWait).Wait(); got != nil || !errors.Is(err, ErrSummaryLate) {
			t.Fatalf("first load: got %+v, %v; want ErrSummaryLate", got, err)
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if store.puts != 1 || len(store.docs) != 0 {
			t.Fatalf("%d saves tried, %d kept; want 1 and 0", store.puts, len(store.docs))
		}

		store.delay = 50 * time.Millisecond
		if got, err := k.Start(redLat, redLon, keeperWait).Wait(); err != nil || got.Date != "2026-12-29" {
			t.Fatalf("second load: got %+v, %v; want the live summary", got, err)
		}
		if saved := store.docs[[2]float64{redLat, redLon}]; saved.Summary.Date != "2026-12-29" {
			t.Errorf("saved = %+v, want the summary saved by the time the second load is answered", saved)
		}
	})
}

func TestSummaryKeeper_GivenNoStationInRange_ThenThatEvenWithASavedSummary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		store := &fakeSummaryStore{docs: map[[2]float64]SavedSummary{{mtWashLat, mtWashLon}: {ExpiresAt: redNow.Add(time.Hour)}}}
		got, err := newProcess(t, store, 0, nil, redNow, &logs).Start(mtWashLat, mtWashLon, keeperWait).Wait()
		if got != nil || !errors.Is(err, ErrNoNormalStation) {
			t.Errorf("got %+v, %v; want ErrNoNormalStation", got, err)
		}
	})
}

func TestSummaryKeeper_GivenTheStoreFailsOrHangs_ThenItIsLoggedAndTheAnswerIsOnTime(t *testing.T) {
	for name, store := range map[string]*fakeSummaryStore{
		"fails": {getErr: errors.New("firestore down"), putErr: errors.New("firestore down")},
		"hangs": {delay: time.Hour},
	} {
		synctest.Test(t, func(t *testing.T) {
			var logs bytes.Buffer
			start := time.Now()
			got, err := newProcess(t, store, 0, nil, redNow, &logs).Start(redLat, redLon, keeperWait).Wait()
			if err != nil || got.Date != "2026-12-29" || time.Since(start) > summarySaveTimeout {
				t.Errorf("%s: got %+v, %v after %v; want the live summary", name, got, err, time.Since(start))
			}
			synctest.Wait()
			if !strings.Contains(logs.String(), "could not save a snowpack summary") {
				t.Errorf("%s: the failed save is not logged: %s", name, logs.String())
			}

			start = time.Now()
			got, err = newProcess(t, store, 5*time.Second, nil, redNow, &logs).Start(redLat, redLon, keeperWait).Wait()
			if got != nil || !errors.Is(err, ErrSummaryLate) || time.Since(start) != keeperWait {
				t.Errorf("%s: got %+v, %v after %v; want ErrSummaryLate at %v", name, got, err, time.Since(start), keeperWait)
			}
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if !strings.Contains(logs.String(), "could not read a saved snowpack summary") {
				t.Errorf("%s: the failed read is not logged: %s", name, logs.String())
			}
		})
	}
}
