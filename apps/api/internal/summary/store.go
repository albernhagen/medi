package summary

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

// DefaultMinAge is how long a stored summary is kept when its inputs change (MEDI-184, ADR-0117): the
// weather models run every few hours, and each run changes the inputs. A new day or a new avalanche
// forecast ends it sooner.
const DefaultMinAge = 6 * time.Hour

// failureWait is how long the service waits after a call that made no summary before it calls again for
// the same share key.
const failureWait = 15 * time.Minute

// ForecastRef names the avalanche forecast a summary was made from: its source, center, zone,
// kind and times. A different ref for the same share key means the forecast was replaced.
type ForecastRef struct {
	Missing     string     `json:"missing,omitempty"`
	Source      string     `json:"source,omitempty"`
	CenterID    string     `json:"centerId,omitempty"`
	ZoneID      string     `json:"zoneId,omitempty"`
	Kind        string     `json:"kind,omitempty"`
	LinkOnly    bool       `json:"linkOnly,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
}

// ForecastOf returns the ref of the bundle's avalanche forecast, times in UTC.
func ForecastOf(b *Bundle) ForecastRef {
	av := b.Avalanche
	return ForecastRef{
		Missing:     av.Missing,
		Source:      av.Source,
		CenterID:    av.CenterID,
		ZoneID:      av.ZoneID,
		Kind:        av.Kind,
		LinkOnly:    av.LinkOnly,
		PublishedAt: timePtrUTC(av.PublishedAt),
		ExpiresAt:   timePtrUTC(av.ExpiresAt),
	}
}

// Equal reports whether two refs name the same forecast.
func (r ForecastRef) Equal(o ForecastRef) bool {
	return r.Missing == o.Missing && r.Source == o.Source && r.CenterID == o.CenterID &&
		r.ZoneID == o.ZoneID && r.Kind == o.Kind && r.LinkOnly == o.LinkOnly &&
		timesEqual(r.PublishedAt, o.PublishedAt) && timesEqual(r.ExpiresAt, o.ExpiresAt)
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// Stored is the latest summary for one share key.
type Stored struct {
	ShareKey   string
	Conditions Conditions
	// InputHash is the bundle hash the summary was made from.
	InputHash string
	// MadeAt is when the summary was made.
	MadeAt time.Time
	// Forecast is the avalanche forecast the summary was made from.
	Forecast ForecastRef
}

// DatedCopy is the last summary made for one share key on one local date, kept for good so a past day
// can be opened later (MEDI-676, ADR-0254).
type DatedCopy struct {
	ShareKey string
	// Date is the first day of the summary's input, YYYY-MM-DD in the area's time zone.
	Date string
	// Conditions are the ones shown when the summary was made. Unlike Stored, Avoid is kept: the
	// center's forecast it was built from is gone when the day is opened again.
	Conditions Conditions
	// InputHash is the bundle hash the summary was made from.
	InputHash string
	// MadeAt is when the summary was made.
	MadeAt time.Time
}

// Store keeps the latest summary per share key, and one copy per share key and local date, in storage
// every API instance shares. Adapters: internal/summary/firestoresummaries; summarytest.Store is the
// fake.
type Store interface {
	// Get returns the stored summary for key; found is false when there is none.
	Get(ctx context.Context, key string) (s Stored, found bool, err error)
	// Put stores s under s.ShareKey, replacing what was there.
	Put(ctx context.Context, s Stored) error
	// GetDated returns the copy kept for key on date (YYYY-MM-DD); found is false when there is none. A
	// key or date that can't be part of a document ID is an error.
	GetDated(ctx context.Context, key, date string) (c DatedCopy, found bool, err error)
	// PutDated keeps c under c.ShareKey and c.Date, replacing that date's copy only, and marks c.Date as a
	// day with a copy for the forecast point at. A key or date that can't be part of a document ID is an error.
	PutDated(ctx context.Context, at Point, c DatedCopy) error
	// DatedDays returns the dates from one to another, both included and YYYY-MM-DD, that have a copy for
	// the forecast point at, whatever its avalanche zone was, oldest first. It reads no summary. A bad date
	// is an error.
	DatedDays(ctx context.Context, at Point, from, to string) ([]string, error)
}

// Status says what an Answer holds.
type Status string

const (
	// StatusNew is a summary made for this request.
	StatusNew Status = "new"
	// StatusStored is the stored summary: its inputs are the same, or it was made today and is younger
	// than the minimum age.
	StatusStored Status = "stored"
	// StatusLast is the last stored summary, its forecast still current, because a new one could not
	// be made (the daily cap, or the call failed). Answer.Cause says why.
	StatusLast Status = "last"
	// StatusOutOfDate means the bundle's own avalanche forecast has expired (no call is made), or the
	// one behind the stored summary expired or was replaced and no new summary could be made. The
	// Answer holds no summary and no suggestions.
	StatusOutOfDate Status = "out_of_date"
	// StatusNone means nothing is stored and no summary could be made.
	StatusNone Status = "none"
)

// Answer is the summary to show for one bundle.
type Answer struct {
	Status Status
	// Conditions and MadeAt are set for StatusNew, StatusStored and StatusLast only.
	Conditions *Conditions
	MadeAt     time.Time
	// Cause is why no new summary was made, for StatusLast, StatusOutOfDate and StatusNone when a
	// call was tried: the summarizer's error, such as ErrLimitReached.
	Cause error
}

// ErrNoShareKey means the bundle has no share key, so it can't be stored.
var ErrNoShareKey = errors.New("summary bundle has no share key")

// ErrNotStored means a new summary was made and is in the Answer, but the store refused it.
var ErrNotStored = errors.New("summary not stored")

// ErrDatedNotStored means a new summary was made, stored as the latest and is in the Answer, but the
// store refused its dated copy. The next request reuses the stored summary, so it costs no call.
var ErrDatedNotStored = errors.New("dated copy of the summary not stored")

// Service gives every area with the same share key the same summary, and calls the summarizer
// only when no usable summary is stored (MEDI-184, ADR-0084).
type Service struct {
	store  Store
	writer *Writer
	now    func() time.Time
	minAge time.Duration
	locks  keyLocks
	failed failures
}

// NewService returns a Service. A minAge of 0 or less means DefaultMinAge.
func NewService(store Store, writer *Writer, now func() time.Time, minAge time.Duration) *Service {
	if minAge <= 0 {
		minAge = DefaultMinAge
	}
	return &Service{store: store, writer: writer, now: now, minAge: minAge}
}

// Get returns the summary for b. It returns the stored summary when its forecast is still the
// bundle's and current, and its input hash matches b's or it was made today and is younger than the
// minimum age.
// Otherwise it makes one call, at most one per share key at a time in this process, and stores the
// result, with a copy under b's first day. While b's own avalanche forecast is expired it makes no call and answers
// StatusOutOfDate. When the call fails it falls back to the stored summary if its forecast is still current,
// and makes no other call for that key for failureWait.
//
// It returns an error, and makes no call, when b has no share key or the store can't be read. On
// ErrNotStored and ErrDatedNotStored the Answer still holds the new summary.
func (s *Service) Get(ctx context.Context, b *Bundle) (Answer, error) {
	if b == nil || b.ShareKey == "" {
		return Answer{}, ErrNoShareKey
	}
	if exp := b.Avalanche.ExpiresAt; exp != nil && !s.now().Before(*exp) {
		// The center has not replaced its expired forecast yet. A summary made now would be out of
		// date at once, so every request would make another call.
		return Answer{Status: StatusOutOfDate}, nil
	}
	if a, ok, err := s.fromStore(ctx, b); err != nil || ok {
		return a, err
	}
	unlock, err := s.locks.lock(ctx, b.ShareKey)
	if err != nil {
		return Answer{}, err
	}
	defer unlock()
	// Another request may have stored a summary while this one waited.
	stored, found, err := s.store.Get(ctx, b.ShareKey)
	if err != nil {
		return Answer{}, fmt.Errorf("read the stored summary: %w", err)
	}
	if a, ok := s.reuse(stored, found, b); ok {
		return a, nil
	}
	if cause := s.failed.recent(b.ShareKey, s.now()); cause != nil {
		return s.fallback(stored, found, b, cause), nil
	}
	written, werr := s.writer.Write(ctx, b)
	if werr != nil {
		if ctx.Err() == nil && callFailed(werr) {
			s.failed.add(b.ShareKey, werr, s.now().Add(failureWait))
		}
		return s.fallback(stored, found, b, werr), nil
	}
	made := Stored{
		ShareKey:   b.ShareKey,
		Conditions: written.Conditions,
		InputHash:  b.Hash,
		// Whole seconds, so the time read back from any store equals the one returned here.
		MadeAt:   s.now().UTC().Truncate(time.Second),
		Forecast: ForecastOf(b),
	}
	answer := s.serve(made, b, StatusNew, nil)
	made.Conditions.Avoid = nil // built from the center's forecast each time a summary is served
	if err := s.store.Put(ctx, made); err != nil {
		return answer, fmt.Errorf("%w: %v", ErrNotStored, err)
	}
	dated := DatedCopy{ShareKey: made.ShareKey, Conditions: *answer.Conditions, InputHash: made.InputHash, MadeAt: made.MadeAt}
	if len(b.Days) > 0 { // without a day the store refuses the copy
		dated.Date = b.Days[0]
	}
	if err := s.store.PutDated(ctx, b.Point, dated); err != nil {
		return answer, fmt.Errorf("%w: %v", ErrDatedNotStored, err)
	}
	return answer, nil
}

func (s *Service) fromStore(ctx context.Context, b *Bundle) (Answer, bool, error) {
	stored, found, err := s.store.Get(ctx, b.ShareKey)
	if err != nil {
		return Answer{}, false, fmt.Errorf("read the stored summary: %w", err)
	}
	a, ok := s.reuse(stored, found, b)
	return a, ok, nil
}

// reuse returns the stored summary when no call is needed.
func (s *Service) reuse(stored Stored, found bool, b *Bundle) (Answer, bool) {
	if !found || !s.forecastCurrent(stored, b) {
		return Answer{}, false
	}
	if stored.InputHash != b.Hash && (s.now().Sub(stored.MadeAt) >= s.minAge || !madeToday(stored, b)) {
		return Answer{}, false
	}
	return s.serve(stored, b, StatusStored, nil), true
}

// callFailed reports whether err is about a call that was sent. The other errors cost nothing, so the
// next request may try at once.
func callFailed(err error) bool {
	return !errors.Is(err, ErrLimitReached) && !errors.Is(err, ErrNotConfigured) && !errors.Is(err, ErrNoCallCount)
}

// madeToday reports whether the summary was made on the bundle's first day, in its time zone. Yesterday's
// summary says "today" about the wrong day.
func madeToday(stored Stored, b *Bundle) bool {
	loc, err := time.LoadLocation(b.TimeZone)
	if err != nil || len(b.Days) == 0 {
		return true
	}
	return stored.MadeAt.In(loc).Format(time.DateOnly) == b.Days[0]
}

// fallback is the answer when no new summary could be made.
func (s *Service) fallback(stored Stored, found bool, b *Bundle, cause error) Answer {
	switch {
	case !found:
		return Answer{Status: StatusNone, Cause: cause}
	case !s.forecastCurrent(stored, b):
		return Answer{Status: StatusOutOfDate, Cause: cause}
	}
	return s.serve(stored, b, StatusLast, cause)
}

// forecastCurrent reports whether the forecast behind the stored summary is still the bundle's
// and has not expired.
func (s *Service) forecastCurrent(stored Stored, b *Bundle) bool {
	return forecastCurrent(stored, b, s.now())
}

func forecastCurrent(stored Stored, b *Bundle, now time.Time) bool {
	if !stored.Forecast.Equal(ForecastOf(b)) {
		return false
	}
	exp := stored.Forecast.ExpiresAt
	return exp == nil || now.Before(*exp)
}

// Latest returns the stored summary for b and never calls the summarizer (MEDI-174): the daily
// email falls back on it when no new summary can be made. found is false when nothing is stored, b's own avalanche
// forecast has expired, the stored summary's forecast is no longer b's or has expired, or the
// summary is maxAge old or older. A found summary has been through the safety check again at now.
func Latest(ctx context.Context, store Store, b *Bundle, now time.Time, maxAge time.Duration) (c Conditions, madeAt time.Time, found bool, err error) {
	if b == nil || b.ShareKey == "" {
		return Conditions{}, time.Time{}, false, ErrNoShareKey
	}
	if exp := b.Avalanche.ExpiresAt; exp != nil && !now.Before(*exp) {
		return Conditions{}, time.Time{}, false, nil
	}
	stored, ok, err := store.Get(ctx, b.ShareKey)
	if err != nil {
		return Conditions{}, time.Time{}, false, fmt.Errorf("read the stored summary: %w", err)
	}
	if !ok || !forecastCurrent(stored, b, now) || now.Sub(stored.MadeAt) >= maxAge {
		return Conditions{}, time.Time{}, false, nil
	}
	c, _ = ApplySafety(copyConditions(stored.Conditions), b, now)
	return c, stored.MadeAt, true, nil
}

// serve runs the safety check again against the bundle at the current time, so a band whose
// rating no longer allows riding is never suggested and the avoid list is the center's latest.
func (s *Service) serve(stored Stored, b *Bundle, status Status, cause error) Answer {
	c, _ := ApplySafety(copyConditions(stored.Conditions), b, s.now())
	return Answer{Status: status, Conditions: &c, MadeAt: stored.MadeAt, Cause: cause}
}

func copyConditions(c Conditions) Conditions {
	c.Ride = slices.Clone(c.Ride)
	c.Watch = slices.Clone(c.Watch)
	c.Gaps = slices.Clone(c.Gaps)
	return c
}

// failures remembers, per share key, a call that made no summary and until when not to call again. It is
// kept in memory: a restart tries again at once.
type failures struct {
	mu sync.Mutex
	m  map[string]failure
}

type failure struct {
	cause error
	until time.Time
}

func (f *failures) add(key string, cause error, until time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[string]failure{}
	}
	f.m[key] = failure{cause: cause, until: until}
}

// recent returns why the last call for key failed, or nil when it may be tried again. Entries whose
// time is up are removed.
func (f *failures) recent(key string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.DeleteFunc(f.m, func(_ string, v failure) bool { return !now.Before(v.until) })
	return f.m[key].cause
}

// keyLocks holds one lock per share key while anyone holds or waits for it.
type keyLocks struct {
	mu sync.Mutex
	m  map[string]*keyLock
}

type keyLock struct {
	ch    chan struct{} // holds one token while the lock is free
	users int
}

// lock waits for key's lock, or for ctx to end.
func (k *keyLocks) lock(ctx context.Context, key string) (func(), error) {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyLock{}
	}
	l := k.m[key]
	if l == nil {
		l = &keyLock{ch: make(chan struct{}, 1)}
		l.ch <- struct{}{}
		k.m[key] = l
	}
	l.users++
	k.mu.Unlock()

	release := func() {
		k.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
	select {
	case <-l.ch:
		return func() { l.ch <- struct{}{}; release() }, nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}
