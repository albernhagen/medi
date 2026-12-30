package videoforecast

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)

type fakeUploads struct {
	videos []Video
	err    error
	calls  int
}

func (f *fakeUploads) Newest(_ context.Context, handle string, max int) ([]Video, error) {
	f.calls++
	if handle != ChannelHandle || max != UploadsToRead {
		return nil, errors.New("unexpected handle or count")
	}
	return f.videos, f.err
}

type fakeTranscriber struct {
	answer Answer
	err    error
	calls  int
	url    string
}

func (f *fakeTranscriber) Transcribe(_ context.Context, videoURL, prompt string) (Answer, error) {
	f.calls++
	f.url = videoURL
	if prompt != Prompt {
		return Answer{}, errors.New("unexpected prompt")
	}
	return f.answer, f.err
}

func (f *fakeTranscriber) Model() string { return "gemini-test" }

type fakeStore struct {
	stored   map[string]Transcript
	attempts map[string]int
	hasErr   error
	putErr   error
	takeErr  error
}

func newStore() *fakeStore {
	return &fakeStore{stored: map[string]Transcript{}, attempts: map[string]int{}}
}

func (f *fakeStore) Has(_ context.Context, id string) (bool, error) {
	if f.hasErr != nil {
		return false, f.hasErr
	}
	_, ok := f.stored[id]
	return ok, nil
}

func (f *fakeStore) Put(_ context.Context, t Transcript) error {
	if f.putErr != nil {
		return f.putErr
	}
	f.stored[t.Video.ID] = t
	return nil
}

func (f *fakeStore) TakeAttempt(_ context.Context, d string, limit int) (int, error) {
	if f.takeErr != nil {
		return 0, f.takeErr
	}
	if f.attempts[d] >= limit {
		return f.attempts[d], ErrLimitReached
	}
	f.attempts[d]++
	return f.attempts[d], nil
}

// Invented titles and text: never a real transcript (the repo is public).
func uploads() *fakeUploads {
	return &fakeUploads{videos: []Video{
		{ID: "aaaaaaaaaa1", Title: "Mountain Weather Update 12/28", PublishedAt: day.Add(-48 * time.Hour)},
		{ID: "bbbbbbbbbb2", Title: "Storm chat, live", PublishedAt: day.Add(-time.Hour)},
		{ID: "cccccccccc3", Title: "MOUNTAIN WEATHER UPDATE 12/30: a test storm", PublishedAt: day.Add(-2 * time.Hour)},
	}}
}

func goodAnswer() Answer {
	return Answer{
		Text:     "  00:00 An invented forecast: snow on the test peaks.  ",
		Numbers:  []Number{{Label: "Testville 48h", Value: "6-10 in"}, {Label: " ", Value: "1"}},
		Complete: true, FinishReason: "STOP",
	}
}

func TestRefreshStoresTheNewestMatchingVideo(t *testing.T) {
	up, tr, st := uploads(), &fakeTranscriber{answer: goodAnswer()}, newStore()
	res, err := NewService(up, tr, st, func() time.Time { return day }).Refresh(context.Background())
	if err != nil || res.Outcome != Stored {
		t.Fatalf("Refresh = %v, %v; want stored", res, err)
	}
	if res.Video.ID != "cccccccccc3" || tr.url != "https://www.youtube.com/watch?v=cccccccccc3" {
		t.Fatalf("video = %s, url = %s", res.Video.ID, tr.url)
	}
	got := st.stored["cccccccccc3"]
	if got.Text != "00:00 An invented forecast: snow on the test peaks." {
		t.Errorf("text = %q", got.Text)
	}
	if len(got.Numbers) != 1 || got.Numbers[0] != (Number{Label: "Testville 48h", Value: "6-10 in"}) {
		t.Errorf("numbers = %v", got.Numbers)
	}
	if got.Video.Title != "MOUNTAIN WEATHER UPDATE 12/30: a test storm" || !got.Video.PublishedAt.Equal(day.Add(-2*time.Hour)) {
		t.Errorf("video = %+v", got.Video)
	}
	if got.Model != "gemini-test" || !got.StoredAt.Equal(day) {
		t.Errorf("model = %q, storedAt = %v", got.Model, got.StoredAt)
	}
	if st.attempts["2026-12-30"] != 1 {
		t.Errorf("attempts = %v", st.attempts)
	}
}

func TestRefreshStopsWithoutGeminiWhenStored(t *testing.T) {
	up, tr, st := uploads(), &fakeTranscriber{answer: goodAnswer()}, newStore()
	st.stored["cccccccccc3"] = Transcript{Text: "old"}
	res, err := NewService(up, tr, st, func() time.Time { return day }).Refresh(context.Background())
	if err != nil || res.Outcome != AlreadyStored {
		t.Fatalf("Refresh = %v, %v; want already stored", res, err)
	}
	if tr.calls != 0 || len(st.attempts) != 0 {
		t.Errorf("Gemini calls = %d, attempts = %v; want none", tr.calls, st.attempts)
	}
}

func TestRefreshWithNoMatchingVideo(t *testing.T) {
	up := &fakeUploads{videos: []Video{{ID: "bbbbbbbbbb2", Title: "Storm chat", PublishedAt: day}}}
	tr := &fakeTranscriber{answer: goodAnswer()}
	res, err := NewService(up, tr, newStore(), nil).Refresh(context.Background())
	if err != nil || res.Outcome != NoVideo || tr.calls != 0 {
		t.Fatalf("Refresh = %v, %v, Gemini calls %d", res, err, tr.calls)
	}
}

func TestRefreshKeepsTheStoredTranscriptOnErrors(t *testing.T) {
	cases := map[string]struct {
		uploadsErr error
		geminiErr  error
		answer     Answer
		wantErr    error
	}{
		"YouTube error":       {uploadsErr: &StatusError{Service: "YouTube", Status: 403}},
		"Gemini 402":          {geminiErr: &StatusError{Service: "Gemini", Status: 402}},
		"Gemini 500":          {geminiErr: &StatusError{Service: "Gemini", Status: 500}},
		"cut off":             {answer: Answer{Text: "00:00 half of it", Complete: false, FinishReason: "MAX_TOKENS"}, wantErr: ErrNoTranscript},
		"empty":               {answer: Answer{Text: " \n ", Complete: true, FinishReason: "STOP"}, wantErr: ErrNoTranscript},
		"over the size limit": {answer: Answer{Text: strings.Repeat("a", MaxTranscriptBytes+1), Complete: true}, wantErr: ErrNoTranscript},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			up := uploads()
			up.err = tc.uploadsErr
			tr := &fakeTranscriber{answer: tc.answer, err: tc.geminiErr}
			st := newStore()
			old := Transcript{Video: Video{ID: "aaaaaaaaaa1"}, Text: "old invented text"}
			st.stored["aaaaaaaaaa1"] = old
			res, err := NewService(up, tr, st, func() time.Time { return day }).Refresh(context.Background())
			if err == nil || res.Outcome != Failed {
				t.Fatalf("Refresh = %v, %v; want failed", res, err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("error = %v, want %v", err, tc.wantErr)
			}
			if len(st.stored) != 1 || st.stored["aaaaaaaaaa1"].Text != old.Text {
				t.Errorf("stored = %v; want only the old transcript", st.stored)
			}
			var status *StatusError
			if (tc.uploadsErr != nil || tc.geminiErr != nil) && !errors.As(err, &status) {
				t.Errorf("error %v carries no status", err)
			}
		})
	}
}

func TestRefreshSendsAtMostThreeGeminiRequestsADay(t *testing.T) {
	up, st := uploads(), newStore()
	tr := &fakeTranscriber{err: &StatusError{Service: "Gemini", Status: 503}}
	svc := NewService(up, tr, st, func() time.Time { return day })
	for i := range 5 {
		res, err := svc.Refresh(context.Background())
		if i < MaxAttemptsPerDay && (err == nil || res.Outcome != Failed) {
			t.Fatalf("run %d = %v, %v; want failed", i, res, err)
		}
		if i >= MaxAttemptsPerDay && (err != nil || res.Outcome != LimitReached) {
			t.Fatalf("run %d = %v, %v; want daily limit reached", i, res, err)
		}
	}
	if tr.calls != MaxAttemptsPerDay {
		t.Errorf("Gemini calls = %d, want %d", tr.calls, MaxAttemptsPerDay)
	}
	// The next UTC day starts a new count.
	svc.now = func() time.Time { return day.Add(12 * time.Hour) }
	if _, err := svc.Refresh(context.Background()); err == nil || tr.calls != MaxAttemptsPerDay+1 {
		t.Errorf("next day: err = %v, calls = %d", err, tr.calls)
	}
}

func TestRefreshMakesNoGeminiRequestWhenStoreFails(t *testing.T) {
	for name, st := range map[string]*fakeStore{
		"has":  {hasErr: errors.New("firestore down")},
		"take": {stored: map[string]Transcript{}, takeErr: errors.New("firestore down")},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &fakeTranscriber{answer: goodAnswer()}
			if _, err := NewService(uploads(), tr, st, nil).Refresh(context.Background()); err == nil || tr.calls != 0 {
				t.Errorf("err = %v, Gemini calls = %d; want an error and none", err, tr.calls)
			}
		})
	}
}

func TestNewestSkipsBadIDs(t *testing.T) {
	v, ok := Newest([]Video{
		{ID: "../../x", Title: "Mountain Weather Update", PublishedAt: day},
		{ID: "dddddddddd4", Title: "Mountain Weather Update " + strings.Repeat("é", 200), PublishedAt: day.Add(-time.Hour)},
	})
	if !ok || v.ID != "dddddddddd4" {
		t.Fatalf("Newest = %v, %v", v, ok)
	}
	if len(v.Title) > MaxTitleBytes || !strings.HasSuffix(v.Title, "é") {
		t.Errorf("title not cut on a character: %d bytes", len(v.Title))
	}
}

func TestCheckCapsNumbers(t *testing.T) {
	a := Answer{Text: "x", Complete: true}
	for range MaxNumbers + 5 {
		a.Numbers = append(a.Numbers, Number{Label: strings.Repeat("l", MaxNumberBytes+10), Value: "1"})
	}
	tr, err := Check(Video{}, a)
	if err != nil || len(tr.Numbers) != MaxNumbers || len(tr.Numbers[0].Label) != MaxNumberBytes {
		t.Fatalf("Check = %d numbers, %v", len(tr.Numbers), err)
	}
}
