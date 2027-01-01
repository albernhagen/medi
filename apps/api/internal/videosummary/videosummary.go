// Package videosummary writes and serves the short summaries of Chris Tomer's newest "Mountain Weather
// Update" video, one for each county with a saved area (MEDI-408, ADR-0189). It reads the stored
// transcript (internal/videoforecast), asks Claude through summary.Summarizer what the video says for
// the county, its mountain region (internal/region) and its state, checks the answer and keeps it through the
// Store port. A summary is one takeaway and a few short lines (Content, ADR-0273).
//
// Areas in the same county and state share one summary, so a video costs one Claude request a county.
// An avalanche zone is not used: CAIC redraws and renumbers its zones, so a summary made in the
// afternoon would not be found by the next morning's email.
//
// A video over MaxAge old has no summary to show. A video that says nothing about the area's state or
// region is kept as an empty summary, so it isn't asked about again, and shows nothing. That answer is not
// believed at first when the same video has a summary for another county in the state (ADR-0298).
//
// The package has no network or database imports; its adapters are
// internal/videosummary/firestorevideosummaries, internal/videoforecast/firestorevideos and
// internal/providers/anthropic.
package videosummary

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/summary"
	"medi/internal/types"
	"medi/internal/videoforecast"
)

// MaxAge is how old a video may be and still be shown.
const MaxAge = 48 * time.Hour

// MaxPerRun caps the summaries one Cover call writes.
const MaxPerRun = 10

// maxFailures is how many tries with no usable answer a county gets for one video, each of at most two
// requests. After that it counts as nothing to show, so it can't use up the day's requests.
const maxFailures = 2

// failureWait is how long Get waits after a request that made no summary before it asks again for the
// same county.
const failureWait = 15 * time.Minute

// Place is what a summary is written for. Every area with the same Place shares it.
type Place struct {
	County  string `json:"county,omitempty"`
	State   string `json:"state"`
	Country string `json:"country"`
}

// PlaceOf reads the place from a point's reverse lookup. ok is false without a state and a country: the
// video can't be matched to the area then.
func PlaceOf(l types.LocationInfo) (p Place, ok bool) {
	p = Place{County: strings.TrimSpace(l.County), State: strings.TrimSpace(l.State), Country: strings.ToUpper(strings.TrimSpace(l.CountryCode))}
	return p, p.State != "" && p.Country != ""
}

// Key names the summary of one video for one place. It is a Firestore document ID.
func Key(videoID string, p Place) string {
	sum := sha256.Sum256([]byte(strings.ToLower(p.Country + "\n" + p.State + "\n" + p.County)))
	return videoID + "-" + hex.EncodeToString(sum[:8])
}

// Current reports whether a video is still recent enough to show.
func Current(v videoforecast.Video, now time.Time) bool { return now.Sub(v.PublishedAt) <= MaxAge }

// CurrentFormat is the version of Content that new summaries are stored with. A stored summary of any other
// version counts as not written, so raise it when the fields, their meaning or what SystemPrompt asks for
// change. 0 is the one paragraph of MEDI-408, which had no version (ADR-0273); 3 cut filler and repeats from
// what 2 asked for; 4 added the region and RestOfState (ADR-0321).
const CurrentFormat = 4

// Content is what one video says for one place, in plain text. Any field may be empty; with all of them empty
// the video says nothing for the place.
type Content struct {
	// Takeaway is the one thing to know. It is empty beside other lines when it failed its check twice, or when
	// RestOfState is the only line.
	Takeaway string
	// Storms are in date order, but for a last entry of dates he only lists.
	Storms []Storm
	// Amounts are the ones he says, each with its place and period.
	Amounts string
	// DependsOn is how sure he is and what has to happen first.
	DependsOn string
	// Changed is what he says moved since his last video.
	Changed            string
	WindAndTemperature string
	// RestOfState is what he says for the state's other regions (ADR-0321).
	RestOfState string
}

// Empty reports whether there is nothing to show.
func (c Content) Empty() bool {
	return len(c.Storms) == 0 && c.Takeaway+c.Amounts+c.DependsOn+c.Changed+c.WindAndTemperature+c.RestOfState == ""
}

// Storm is one storm: its dates, such as "Jan 2 to 4", and what he says of it. The dates he only lists may
// come last as one entry, with "Also listed" as When and the dates as What.
type Storm struct {
	When string `json:"when"`
	What string `json:"what"`
}

// Summary is what the Store keeps for one video and place.
type Summary struct {
	VideoID string
	Place   Place
	Content
	// Format is the version of Content it was written in.
	Format int
	MadeAt time.Time
	// Failures counts the tries that gave no usable answer; Content is empty while it isn't 0.
	Failures int
	// FailedBefore counts those tries from before this answer, so they still count if the answer is doubted
	// later.
	FailedBefore int
}

// settled is false while another request may still give a summary.
func (s Summary) settled() bool { return s.Failures == 0 || s.Failures >= maxFailures }

// Store keeps summaries by Key, and which saved areas each video was last written for.
type Store interface {
	// Get returns the summary stored under key, in any format; found is false when there is none.
	Get(ctx context.Context, key string) (s Summary, found bool, err error)
	// Put stores s under Key(s.VideoID, s.Place), replacing what was there.
	Put(ctx context.Context, s Summary) error
	// OfVideo returns every summary stored for the video, in any format.
	OfVideo(ctx context.Context, videoID string) ([]Summary, error)
	// Covered returns the fingerprint of the saved areas the video has been written for in full, or "".
	Covered(ctx context.Context, videoID string) (string, error)
	// MarkCovered replaces it.
	MarkCovered(ctx context.Context, videoID, fingerprint string) error
}

// Saved is every user's saved areas, as places.
type Saved interface {
	// Fingerprint names the set of saved points. It makes no place lookup.
	Fingerprint(ctx context.Context) (string, error)
	// Places looks up the points' places. complete is false when some could not be looked up.
	Places(ctx context.Context) (places []Place, complete bool, err error)
}

// Transcripts reads the stored transcripts.
type Transcripts interface {
	// Newest returns the transcript of the most recently published video; found is false when none is
	// stored.
	Newest(ctx context.Context) (t videoforecast.Transcript, found bool, err error)
}

// Shown is a summary with the video it came from.
type Shown struct {
	Video videoforecast.Video
	Content
}

// Service serves stored summaries and writes missing ones.
type Service struct {
	transcripts Transcripts
	store       Store
	writer      *Writer
	now         func() time.Time

	// writing lets one summary be written at a time in this process, so two areas of a county that open
	// together make one request.
	writing chan struct{}
	mu      sync.Mutex
	failed  map[string]failure
}

type failure struct {
	cause error
	until time.Time
}

// NewService returns a Service.
func NewService(transcripts Transcripts, store Store, writer *Writer, now func() time.Time) *Service {
	return &Service{transcripts: transcripts, store: store, writer: writer, now: now,
		writing: make(chan struct{}, 1), failed: map[string]failure{}}
}

// Get returns the newest video's summary for p, writing it when it isn't stored. It returns nil when
// there is nothing to show: no current video, or one that says nothing for the place. After a request
// that made no summary it makes no other for that place for failureWait.
func (s *Service) Get(ctx context.Context, p Place) (*Shown, error) {
	t, ok, err := newest(ctx, s.transcripts, s.now())
	if err != nil || !ok {
		return nil, err
	}
	stored, _, err := s.ensure(ctx, t, p)
	if err != nil {
		return nil, err
	}
	return shown(t.Video, stored), nil
}

// Report is what one Cover call did, in places.
type Report struct {
	Written int
	// Stored were written before.
	Stored int
	// Failed gave an answer that can't be used; the others went on.
	Failed int
	// Skipped were left for the next run or for when the area is opened, past MaxPerRun.
	Skipped int
	// Unchanged means an earlier run wrote this video for the same saved areas, so nothing was looked up.
	Unchanged bool
}

// Cover writes the newest video's missing summaries for the saved areas, at most MaxPerRun of them. A
// place whose answer can't be used is counted and passed over. It stops when Claude or the store fails,
// so an outage costs one request a run. It looks up no place without a current video, or when an earlier
// run covered the same areas.
func (s *Service) Cover(ctx context.Context, saved Saved) (Report, error) {
	var r Report
	t, ok, err := newest(ctx, s.transcripts, s.now())
	if err != nil || !ok {
		return r, err
	}
	fingerprint, err := saved.Fingerprint(ctx)
	if err != nil {
		return r, err
	}
	// An earlier format's mark must not stand for summaries that count as not written now.
	fingerprint = fmt.Sprintf("format%d-%s", CurrentFormat, fingerprint)
	covered, err := s.store.Covered(ctx, t.Video.ID)
	if err != nil {
		return r, fmt.Errorf("read which areas the video covers: %w", err)
	}
	if covered == fingerprint {
		r.Unchanged = true
		return r, nil
	}
	places, complete, err := saved.Places(ctx)
	if err != nil {
		return r, err
	}
	seen := map[string]bool{}
	var none []answered // believed to be not covered
	for _, p := range places {
		key := Key(t.Video.ID, p)
		if seen[key] {
			continue
		}
		seen[key] = true
		if r.Written+r.Failed >= MaxPerRun {
			r.Skipped++
			continue
		}
		got, wrote, err := s.ensure(ctx, t, p)
		switch {
		case unusable(err):
			r.Failed++
		case err != nil:
			return r, err
		case wrote:
			r.Written++
		default:
			r.Stored++
			s.log(got, before(got), nil)
		}
		if err == nil && got.Failures == 0 && got.Empty() {
			none = append(none, answered{got, wrote})
		}
	}
	// Another county in the state may have got its summary only after the answer that this one isn't covered.
	var all []Summary
	if len(none) > 0 {
		if all, err = s.ofVideo(ctx, t.Video.ID); err != nil {
			return r, err
		}
	}
	for _, a := range none {
		if !stateHasSummary(all, a.Place) {
			continue
		}
		a.Failures, a.FailedBefore = a.FailedBefore+1, 0
		if err := s.store.Put(ctx, a.Summary); err != nil {
			return r, fmt.Errorf("count an unusable answer: %w", err)
		}
		s.log(a.Summary, refusedOutcome, []string{errDoubted.Error()})
		r.Failed++
		if a.wrote {
			r.Written--
		} else {
			r.Stored--
		}
	}
	if complete && r.Failed == 0 && r.Skipped == 0 {
		if err := s.store.MarkCovered(ctx, t.Video.ID, fingerprint); err != nil {
			return r, fmt.Errorf("record which areas the video covers: %w", err)
		}
	}
	return r, nil
}

// answered is a stored summary, and whether this run wrote it.
type answered struct {
	Summary
	wrote bool
}

// errDoubted is an answer that a county isn't covered, when another in its state has a summary.
var errDoubted = fmt.Errorf("%w: not covered, but another county in the state has a summary", ErrBadAnswer)

// ofVideo returns every summary stored for the video.
func (s *Service) ofVideo(ctx context.Context, videoID string) ([]Summary, error) {
	all, err := s.store.OfVideo(ctx, videoID)
	if err != nil {
		return nil, fmt.Errorf("read the video's summaries: %w", err)
	}
	return all, nil
}

// stateHasSummary reports whether one of the video's summaries has something to show for a county in p's state.
func stateHasSummary(all []Summary, p Place) bool {
	return slices.ContainsFunc(all, func(o Summary) bool {
		return o.Format == CurrentFormat && !o.Empty() && strings.EqualFold(o.Place.State, p.State) && strings.EqualFold(o.Place.Country, p.Country)
	})
}

const refusedOutcome = "refused"

// before is the outcome to log for a summary an earlier run or an opened page stored.
func before(s Summary) string {
	switch {
	case s.Failures > 0:
		return "given up on before"
	case s.Empty():
		return "not covered before"
	}
	return "written before"
}

// log says how one place ended, and each rule its answers failed. It holds nothing the video or an answer
// says.
func (s *Service) log(got Summary, outcome string, failed []string) {
	level := slog.LevelInfo
	attrs := []any{"video", got.VideoID, "county", got.Place.County, "state", got.Place.State, "outcome", outcome}
	if len(failed) > 0 {
		level = slog.LevelWarn
		attrs = append(attrs, "failed", strings.Join(failed, "; "))
	}
	s.writer.logger.Log(context.Background(), level, "video summary: a county is done", attrs...)
}

// unusable reports whether err is about this place's answer alone, not about Claude or the store.
func unusable(err error) bool {
	return errors.Is(err, ErrBadAnswer) || errors.Is(err, ErrTooLong) || errors.Is(err, summary.ErrNoSummary)
}

// ensure returns the stored summary, or writes and stores it. wrote is true for a new one.
func (s *Service) ensure(ctx context.Context, t videoforecast.Transcript, p Place) (out Summary, wrote bool, err error) {
	key := Key(t.Video.ID, p)
	if out, found, err := read(ctx, s.store, key); err != nil || found && out.settled() {
		return out, false, err
	}
	select {
	case s.writing <- struct{}{}:
		defer func() { <-s.writing }()
	case <-ctx.Done():
		return Summary{}, false, ctx.Err()
	}
	// Another request may have stored it while this one waited.
	out, found, err := read(ctx, s.store, key)
	if err != nil || found && out.settled() {
		return out, false, err
	}
	failures := out.Failures
	if cause := s.recentFailure(key); cause != nil {
		return Summary{}, false, cause
	}
	content, failed, err := s.writer.Write(ctx, t, p)
	out = Summary{VideoID: t.Video.ID, Place: p, Content: content, Format: CurrentFormat, MadeAt: s.now().UTC().Truncate(time.Second)}
	if err == nil && content.Empty() {
		var all []Summary
		if all, err = s.ofVideo(ctx, t.Video.ID); err == nil && stateHasSummary(all, p) {
			err = errDoubted
			failed = append(failed, err.Error())
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			s.remember(key, err)
		}
		if unusable(err) {
			out.Failures = failures + 1
			s.log(out, refusedOutcome, failed)
			if perr := s.store.Put(ctx, out); perr != nil {
				// Without the count this place could be asked about again and again.
				return Summary{}, false, fmt.Errorf("count an unusable answer (%v): %w", err, perr)
			}
		}
		return Summary{}, false, err
	}
	out.FailedBefore = failures
	if err := s.store.Put(ctx, out); err != nil {
		s.remember(key, err)
		return Summary{}, false, fmt.Errorf("store the video summary: %w", err)
	}
	outcome := "written"
	switch {
	case content.Empty():
		outcome = "not covered"
	case slices.ContainsFunc(failed, func(f string) bool { return !strings.HasPrefix(f, firstAnswer) }):
		outcome = "written, fields dropped"
	}
	s.log(out, outcome, failed)
	return out, true, nil
}

// read returns the summary stored under key. One in another format is not found.
func read(ctx context.Context, store Store, key string) (Summary, bool, error) {
	out, found, err := store.Get(ctx, key)
	if err != nil {
		return Summary{}, false, fmt.Errorf("read the stored video summary: %w", err)
	}
	if !found || out.Format != CurrentFormat {
		return Summary{}, false, nil
	}
	return out, true, nil
}

func (s *Service) remember(key string, cause error) {
	// These cost nothing, so the next request may try at once.
	if errors.Is(cause, summary.ErrNotConfigured) || errors.Is(cause, summary.ErrLimitReached) || errors.Is(cause, summary.ErrNoCallCount) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed[key] = failure{cause: cause, until: s.now().Add(failureWait)}
}

func (s *Service) recentFailure(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	maps.DeleteFunc(s.failed, func(_ string, f failure) bool { return !now.Before(f.until) })
	return s.failed[key].cause
}

// Reader reads what is stored and never asks Claude: the daily email uses it. It reads the newest
// transcript once, however many areas ask.
type Reader struct {
	transcripts Transcripts
	store       Store
	now         func() time.Time

	once  sync.Once
	video videoforecast.Transcript
	ok    bool
	err   error
}

// NewReader returns a Reader for one run.
func NewReader(transcripts Transcripts, store Store, now func() time.Time) *Reader {
	return &Reader{transcripts: transcripts, store: store, now: now}
}

// Get returns the newest video's stored summary for p, or nil when there is none to show.
func (r *Reader) Get(ctx context.Context, p Place) (*Shown, error) {
	r.once.Do(func() { r.video, r.ok, r.err = newest(ctx, r.transcripts, r.now()) })
	if r.err != nil || !r.ok {
		return nil, r.err
	}
	stored, found, err := read(ctx, r.store, Key(r.video.Video.ID, p))
	if err != nil || !found {
		return nil, err
	}
	return shown(r.video.Video, stored), nil
}

// newest returns the newest transcript while its video is current.
func newest(ctx context.Context, transcripts Transcripts, now time.Time) (videoforecast.Transcript, bool, error) {
	t, found, err := transcripts.Newest(ctx)
	if err != nil {
		return videoforecast.Transcript{}, false, fmt.Errorf("read the newest transcript: %w", err)
	}
	if !found || !Current(t.Video, now) {
		return videoforecast.Transcript{}, false, nil
	}
	return t, true, nil
}

func shown(v videoforecast.Video, s Summary) *Shown {
	if s.Empty() {
		return nil
	}
	return &Shown{Video: v, Content: s.Content}
}
