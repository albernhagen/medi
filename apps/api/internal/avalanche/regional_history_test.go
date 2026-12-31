package avalanche

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/providers/caic"
)

// fakeHistory records each Save. block, when set, holds Save until it is closed, whatever the context says.
type fakeHistory struct {
	err   error
	block chan struct{}

	mu    sync.Mutex
	saves [][]SavedDiscussion
}

func (f *fakeHistory) Save(_ context.Context, copies []SavedDiscussion) error {
	f.mu.Lock()
	f.saves = append(f.saves, copies)
	f.mu.Unlock()
	if f.block != nil {
		<-f.block
	}
	return f.err
}

func (f *fakeHistory) Get(context.Context, string, string) (SavedDiscussion, bool, error) {
	return SavedDiscussion{}, false, errors.New("the service never reads the history")
}

func TestHistory_GivenAFetch_ThenEveryRegionIsSavedOnceUnderItsDenverDate(t *testing.T) {
	products := regionalProducts()
	products[0].IssueDateTime = time.Date(2026, 12, 26, 6, 59, 0, 0, time.UTC) // 23:59 on the 25th in Denver
	products[1].IssueDateTime = time.Date(2026, 12, 26, 7, 0, 0, 0, time.UTC)  // midnight on the 26th
	f, history := &fakeCAIC{products: products}, &fakeHistory{}
	svc, _ := newRegionalWithHistory(f, history, io.Discard)
	for range 2 { // the second answer comes from the cache
		if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
			t.Fatal(err)
		}
	}
	if len(history.saves) != 1 || len(history.saves[0]) != 2 {
		t.Fatalf("saves = %+v, want one save of both regions", history.saves)
	}
	central := SavedDiscussion{
		RegionID: "area-central", Date: "2026-12-26", Title: "Central Mountains",
		IssuedAt: products[1].IssueDateTime, ExpiresAt: products[1].ExpiryDateTime, SavedAt: regionalNow,
		Content: `<p>Invented <a href="https://example.com/a" rel="noopener noreferrer nofollow">central</a> text.</p>`,
	}
	if got := history.saves[0][0]; got != central {
		t.Errorf("central = %+v, want %+v", got, central)
	}
	if got := history.saves[0][1]; got.RegionID != "area-north" || got.Date != "2026-12-25" {
		t.Errorf("north = %+v, want the 25th", got)
	}
	if strings.Join(f.calls, ",") != "robots,areas,products" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestHistory_GivenNoAnswerFromCAIC_ThenNothingIsSaved(t *testing.T) {
	for name, f := range map[string]*fakeCAIC{
		"refused": {productsErr: &caic.StatusError{StatusCode: 403}},
		"failed":  {productsErr: errors.New("connection reset")},
		"empty":   {products: []caic.Product{}},
	} {
		history := &fakeHistory{}
		svc, _ := newRegionalWithHistory(f, history, io.Discard)
		_, _ = svc.GetRegionalDiscussion(centralLat, centralLon)
		if len(history.saves) != 0 {
			t.Errorf("%s: saves = %+v, want none", name, history.saves)
		}
	}
}

func TestHistory_GivenTheSaveFails_ThenTheLiveTextStillShowsAndCAICIsNotAskedAgain(t *testing.T) {
	var logs bytes.Buffer
	f := &fakeCAIC{}
	svc, c := newRegionalWithHistory(f, &fakeHistory{err: errors.New("firestore answered 503")}, &logs)
	for range 2 {
		if d, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil || d.Title != "Central Mountains" {
			t.Fatalf("got %+v, %v; want the live discussion", d, err)
		}
		c.t = c.t.Add(10 * time.Hour) // still before the earliest expiry
	}
	if strings.Join(f.calls, ",") != "robots,areas,products" {
		t.Errorf("calls = %v, want no extra request", f.calls)
	}
	if got := logs.String(); !strings.Contains(got, "firestore answered 503") || strings.Contains(got, "Invented") || strings.Contains(got, "@") {
		t.Errorf("logs = %s, want the failure without the text or an email", got)
	}
}

func TestHistory_GivenAStoreThatNeverAnswers_ThenTheLiveTextShowsAfterFiveSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		history := &fakeHistory{block: make(chan struct{})}
		defer close(history.block)
		f := &fakeCAIC{}
		svc, _ := newRegionalWithHistory(f, history, &logs)
		start := time.Now()
		first := make(chan error, 1)
		go func() {
			_, err := svc.GetRegionalDiscussion(centralLat, centralLon)
			first <- err
		}()
		synctest.Wait() // the first request now waits for the store
		if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil || time.Since(start) != 0 {
			t.Errorf("second request: err %v after %v, want the cached text at once", err, time.Since(start))
		}
		if err := <-first; err != nil {
			t.Error(err)
		}
		if waited := time.Since(start); waited != 5*time.Second {
			t.Errorf("waited %v, want 5s", waited)
		}
		if len(f.calls) != 3 || !strings.Contains(logs.String(), "deadline exceeded") {
			t.Errorf("calls = %v, logs = %s", f.calls, logs.String())
		}
	})
}

func TestSavedDiscussions_GivenTwoForOneRegionAndDate_ThenKeepsTheOneIssuedLast(t *testing.T) {
	at := func(hours int, text string) caic.Product {
		return caic.Product{AreaID: "a", IssueDateTime: regionalNow.Add(time.Duration(hours) * time.Hour), Message: text}
	}
	early, late, yesterday := at(0, "early"), at(2, "late"), at(-24, "yesterday")
	blankLater := at(3, "<p>&nbsp;</p><br>")
	for _, products := range [][]caic.Product{{early, late, yesterday, blankLater}, {blankLater, yesterday, late, early}} {
		got := savedDiscussions(products, regionalNow)
		if len(got) != 2 || got[0].Content != "late" || got[0].Date != "2026-12-26" || got[1].Content != "yesterday" || got[1].Date != "2026-12-25" {
			t.Errorf("copies = %+v, want the late one and yesterday's", got)
		}
	}
}

func TestSavedDiscussions_GivenNoIssueTimeOrNoText_ThenSkipsItAndKeepsTheOthers(t *testing.T) {
	products := append(regionalProducts(),
		caic.Product{AreaID: "no-time", Message: "words"},
		caic.Product{AreaID: "no-text", IssueDateTime: regionalNow},
		caic.Product{AreaID: "only-script", IssueDateTime: regionalNow, Message: "<script>bad()</script>"},
		caic.Product{AreaID: "only-tags", IssueDateTime: regionalNow, Message: "<p> </p><br>"})
	got := savedDiscussions(products, regionalNow)
	if len(got) != 2 || got[0].RegionID != "area-central" || got[1].RegionID != "area-north" {
		t.Errorf("copies = %+v, want only the two whole ones", got)
	}
}

func TestHistory_GivenAnEndlessAnswer_ThenSavesAtMostTheCap(t *testing.T) {
	products := regionalProducts()
	for i := range maxSavedDiscussions {
		products = append(products, caic.Product{AreaID: fmt.Sprintf("extra-%d", i), IssueDateTime: regionalNow, Message: "words"})
	}
	history := &fakeHistory{}
	svc, _ := newRegionalWithHistory(&fakeCAIC{products: products}, history, io.Discard)
	if _, err := svc.GetRegionalDiscussion(centralLat, centralLon); err != nil {
		t.Fatal(err)
	}
	if len(history.saves) != 1 || len(history.saves[0]) != maxSavedDiscussions {
		t.Errorf("saved %d times, want one save of %d", len(history.saves), maxSavedDiscussions)
	}
}
