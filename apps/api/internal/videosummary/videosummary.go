// Package videosummary writes and serves the short summaries of Chris Tomer's newest "Mountain Weather
// Update" video, one for each county with a saved area (MEDI-408, ADR-0189). It reads the stored
// transcript (internal/videoforecast), asks Claude through summary.Summarizer what the video says for
// the county, its mountain region (internal/region) and its state, checks the answer and keeps it through the
// Store port. A summary is one takeaway and a few short lines (Content, ADR-0273).
//
// Areas in the same county and state share one summary. Counties in one mountain region share one answer of Claude's,
// so a video costs one request a region, and one a county that Medi has no region for (ADR-0982).
// An avalanche zone is not used: CAIC redraws and renumbers its zones, so a summary made in the
// afternoon would not be found by the next morning's email.
//
// What is shown is the newest text stored for the county or its region, with the video it is from (shown.go,
// ADR-0952). A video that says nothing about the area's state or region is kept as an empty summary, so it
// isn't asked about again. That answer is not believed at first when the same video has a summary for another
// county in the state (ADR-0298).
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

// MaxAge is how old a video may be and still get a new summary, and still be in the daily email. What is
// stored shows on the page at any age.
const MaxAge = 7 * 24 * time.Hour

// maxFailures is how many tries with no usable answer a county or region gets for one video in a row, each of at most two
// requests. After that it counts as nothing to show, and only Cover asks again, retryWait after the last try.
const maxFailures = 2

// retryWait is how long Cover leaves a county alone after maxFailures or more tries. It asks again until there is a
// newer video (ADR-0971).
const retryWait = 3 * time.Hour

// failureWait is how long Get waits after a request that made no summary before it asks again for the
// same county.
const failureWait = 15 * time.Minute

// keepWait bounds the store's writes for a paid answer, which Cover makes even when its context has ended.
const keepWait = 10 * time.Second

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

// Current reports whether a video is at most MaxAge old.
func Current(v videoforecast.Video, now time.Time) bool { return now.Sub(v.PublishedAt) <= MaxAge }

// CurrentFormat is the version of Content that new summaries are stored with. A stored summary of any other
// version is written again, and its text shows until then, so raise it when the fields, their meaning or what
// SystemPrompt asks for change. 0 is the one paragraph of MEDI-408, which had no version (ADR-0273); 3 cut
// filler and repeats from what 2 asked for; 4 added the region and RestOfState (ADR-0321); 5 asks for a unit
// beside every snow amount (MEDI-985).
const CurrentFormat = 5

// regionFormat is the first format whose text is for a county's whole mountain region, so another county there
// may show it (ADR-0975).
const regionFormat = 4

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

// empty reports whether there is nothing to show.
func (c Content) empty() bool {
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
	// Refusal is the rule the last such try broke, in Medi's words; empty while Failures is 0.
	Refusal string
	// FailedBefore counts those tries from before this answer, so they still count if the answer is doubted
	// later.
	FailedBefore int
	// Earlier is this video's text in an earlier format, kept while Content is empty (ADR-0952).
	Earlier Content
	// EarlierFormat is the format Earlier was written in; 0 when Earlier is empty or its format wasn't stored.
	EarlierFormat int
}

// text is what can be shown of the summary, in the newest format there is.
func (s Summary) text() Content {
	text, _ := s.textAndFormat()
	return text
}

// textAndFormat is text and the format it was written in.
func (s Summary) textAndFormat() (Content, int) {
	if s.empty() {
		return s.Earlier, s.EarlierFormat
	}
	return s.Content, s.Format
}

// settled is false while another request may still give a summary. Cover asks again for a settled one that is due.
func (s Summary) settled() bool { return s.Failures == 0 || s.Failures >= maxFailures }

// refused reports whether the last try gave no usable answer, in the format that is written now.
func (s Summary) refused() bool { return s.Format == CurrentFormat && s.Failures > 0 }

// due reports whether Cover may ask again about a county that had maxFailures tries.
func (s Summary) due(now time.Time) bool {
	return s.refused() && s.Failures >= maxFailures && now.Sub(s.MadeAt) >= retryWait
}

// Progress is how far the job is with one video.
type Progress struct {
	// Areas is the fingerprint of the saved areas the video was last written for in full, or "".
	Areas string
	// Asks is how many requests one pass over the saved areas takes: one a region, and one a county with none. 0
	// means the job has not got to the video.
	Asks int
	// Waiting is how many of those have had no answer for this video yet. Both count a saved point whose county could
	// not be looked up as one more.
	Waiting int
}

// Store keeps summaries by Key, and the job's progress by video.
type Store interface {
	// Get returns the summary stored under key, in any format; found is false when there is none.
	Get(ctx context.Context, key string) (s Summary, found bool, err error)
	// Put stores s under Key(s.VideoID, s.Place), replacing what was there.
	Put(ctx context.Context, s Summary) error
	// OfVideo returns every summary stored for the video, in any format.
	OfVideo(ctx context.Context, videoID string) ([]Summary, error)
	// Find returns the summaries stored under the keys, in any format, by key. A key with none has no entry.
	Find(ctx context.Context, keys []string) (map[string]Summary, error)
	// Progress returns what PutProgress stored for the video, or the zero Progress.
	Progress(ctx context.Context, videoID string) (Progress, error)
	// PutProgress replaces it.
	PutProgress(ctx context.Context, videoID string, p Progress) error
}

// Saved is every user's saved areas, as places.
type Saved interface {
	// Fingerprint names the set of saved points. It makes no place lookup.
	Fingerprint(ctx context.Context) (string, error)
	// Places looks up the points' places. missing is how many points have none, because the lookup failed or named no
	// state.
	Places(ctx context.Context) (places []Place, missing int, err error)
}

// Transcripts reads the stored transcripts.
type Transcripts interface {
	// Newest returns the transcript of the most recently published video; found is false when none is
	// stored.
	Newest(ctx context.Context) (t videoforecast.Transcript, found bool, err error)
	// Recent returns the most recently published videos with a stored transcript, newest first, at most limit.
	Recent(ctx context.Context, limit int) ([]videoforecast.Video, error)
}

// Service serves stored summaries and writes missing ones.
type Service struct {
	transcripts Transcripts
	store       Store
	writer      *Writer
	now         func() time.Time

	// writing lets one summary be written at a time in this process, so two areas of a county that open
	// together make one request. Cover runs in a process of its own and doesn't wait for it.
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

// Get returns what is stored to show for p (pick), at once. Only when nothing is, it asks Claude for the newest
// video's summary, unless that video is over MaxAge old. After a request that made no summary it makes no other
// for that place for failureWait, and it makes none that the job needs for his new video (pageCalls). An error with a
// Newest video is about making a summary: nothing is stored for the place. One without is a failed read.
func (s *Service) Get(ctx context.Context, p Place) (Shown, error) {
	out, err := pick(ctx, s.transcripts, s.store, p)
	if err != nil || out.Found() || out.Newest.ID == "" || !Current(out.Newest, s.now()) {
		return out, err
	}
	t, ok, err := newest(ctx, s.transcripts, s.now())
	if err != nil || !ok {
		return out, err
	}
	stored, err := s.ensure(ctx, t, p)
	if err != nil {
		return out, err
	}
	if !stored.empty() {
		out = Shown{Video: t.Video, Content: stored.Content, Newest: t.Video}
	}
	return out, nil
}

// Report is what one Cover call did, in places.
type Report struct {
	// Written have a new summary, their own or their region's, or a new answer that the video doesn't cover them.
	Written int
	// Stored were written before.
	Stored int
	// Failed gave an answer that can't be used; the others went on.
	Failed int
	// Skipped were left for the next run or for when the area is opened: a limit or an outage came first.
	Skipped int
	// Unchanged means an earlier run wrote this video for the same saved areas, so nothing was looked up.
	Unchanged bool
}

// Cover writes the newest video's missing summaries for the saved areas, with one request for the places of a region.
// Every region and county gets its first request before any gets a second: first those never refused, then the others,
// the longest waiting first. With more of them than a day has requests, those left out of the video before go first.
// A place whose answer can't be used is counted and passed over. It stops when Claude or
// the store fails, so an outage costs one request a run, and at the limit of jobCalls. It looks up no place without a
// current video, or when an earlier run covered the same areas and no refused place is due. What an answer gave is
// stored also when ctx has ended since.
func (s *Service) Cover(ctx context.Context, saved Saved) (Report, error) {
	t, ok, err := newest(ctx, s.transcripts, s.now())
	if err != nil || !ok {
		return Report{}, err
	}
	fingerprint, err := saved.Fingerprint(ctx)
	if err != nil {
		return Report{}, err
	}
	// An earlier format's mark must not stand for summaries that count as not written now.
	fingerprint = fmt.Sprintf("format%d-%s", CurrentFormat, fingerprint)
	was, err := s.store.Progress(ctx, t.Video.ID)
	if err != nil {
		return Report{}, fmt.Errorf("read which areas the video covers: %w", err)
	}
	// Without Asks the mark is from before ADR-0982, and the pages wait for the number.
	if was.Areas == fingerprint && was.Asks > 0 {
		stored, err := s.ofVideo(ctx, t.Video.ID)
		if err != nil {
			return Report{}, err
		}
		if now := s.now(); !slices.ContainsFunc(stored, func(o Summary) bool { return o.due(now) }) {
			return Report{Unchanged: true}, nil
		}
	}
	places, missing, err := saved.Places(ctx)
	if err != nil {
		return Report{}, err
	}
	all, err := s.ofVideo(ctx, t.Video.ID)
	if err != nil {
		return Report{}, err
	}
	c := covering{s: s, t: t}
	groups := inGroups(places)
	if len(groups) > MaxDailyCalls {
		if groups, err = s.leftOutFirst(ctx, t.Video.ID, groups); err != nil {
			return Report{}, err
		}
	}
	// A point with no place yet may need a request too, in a later run.
	c.progress = Progress{Areas: was.Areas, Asks: len(groups) + missing, Waiting: missing}
	var asks []standing
	for _, g := range groups {
		st := standingOf(all, t.Video.ID, g, s.now(), true)
		if err := s.putCopies(ctx, st); err != nil {
			return c.r, err
		}
		c.count(st.done)
		if len(st.open) > 0 {
			asks = append(asks, st)
			if st.failures == 0 {
				c.progress.Waiting++
			}
		}
	}
	// An opened page reads this, so it is stored before the first request too.
	if c.progress != was {
		if err := s.store.PutProgress(ctx, t.Video.ID, c.progress); err != nil {
			return c.r, fmt.Errorf("record how far the video is: %w", err)
		}
	}
	was = c.progress
	c.ask(ctx, asks)
	c.doubt(ctx)
	if missing == 0 && c.stopped == nil && c.r.Failed == 0 && c.r.Skipped == 0 {
		c.progress.Areas = fingerprint
	}
	if c.progress != was {
		keep, cancel := keeping(ctx)
		defer cancel()
		if err := s.store.PutProgress(keep, t.Video.ID, c.progress); err != nil && c.stopped == nil {
			return c.r, fmt.Errorf("record how far the video is: %w", err)
		}
	}
	return c.r, c.stopped
}

// covering is one Cover call at work.
type covering struct {
	s        *Service
	t        videoforecast.Transcript
	r        Report
	progress Progress
	// none are the places believed to be not covered.
	none []answered
	// stopped is why no more requests are made: a limit, or Claude or the store failed.
	stopped error
	// missed is true when a group never asked about got no answer.
	missed bool
}

// ask makes the first request of every group, and then the second one of those whose first answer was refused.
func (c *covering) ask(ctx context.Context, asks []standing) {
	// The zero time, for a group never refused, comes first.
	slices.SortStableFunc(asks, func(a, b standing) int { return a.tried.Compare(b.tried) })
	calls := jobCalls(c.t.Video, c.progress.Asks, c.s.now())
	type refused struct {
		standing
		draft
	}
	var again []refused
	for _, st := range asks {
		if c.stopped != nil {
			c.r.Skipped += len(st.open)
			c.missed = c.missed || st.failures == 0
			continue
		}
		d := c.s.writer.first(ctx, c.t, st.open[0], calls)
		if d.refused() != nil {
			again = append(again, refused{st, d})
			continue
		}
		c.settle(ctx, st, d.content, d.failed, d.err)
	}
	for _, a := range again {
		var content Content
		var failed []string
		var err error
		if c.stopped == nil {
			content, failed, err = c.s.writer.second(ctx, a.draft, calls)
		} else {
			// The lines that passed in the first answer are paid for, so they are kept.
			content, failed, err = a.or(Content{}, []string{c.stopped.Error()}, c.stopped)
		}
		// A run out of time would pay for the first answer again, so without any line its refused try is stored.
		if ctx.Err() != nil && err != nil && !unusable(err) {
			if c.stopped == nil {
				c.stopped = err
			}
			content, failed, err = a.or(Content{}, []string{err.Error()}, a.err)
		}
		c.settle(ctx, a.standing, content, failed, err)
	}
	// With only retries cut off, the limit did what it is for.
	if errors.Is(c.stopped, summary.ErrLimitReached) && !c.missed {
		c.stopped = nil
	}
}

// settle stores and counts what came of asking about a group.
func (c *covering) settle(ctx context.Context, st standing, content Content, failed []string, err error) {
	keep, cancel := keeping(ctx)
	defer cancel()
	got, err := c.s.settle(keep, c.t.Video.ID, st, content, failed, err)
	c.count(got)
	c.r.Skipped += len(st.open) - len(got)
	if st.failures == 0 {
		if len(got) > 0 {
			c.progress.Waiting--
		} else {
			c.missed = true
		}
	}
	if err != nil && !unusable(err) && c.stopped == nil {
		c.stopped = err
	}
}

// keeping is ctx for storing what is paid for: it does not end with ctx, but keepWait after now.
func keeping(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), keepWait)
}

func (c *covering) count(got []answered) {
	for _, a := range got {
		switch {
		case a.wrote && a.Failures > 0:
			c.r.Failed++
		case a.wrote:
			c.r.Written++
		default:
			c.r.Stored++
			c.s.log(a.Summary, before(a.Summary), nil)
		}
		if a.Failures == 0 && a.empty() {
			c.none = append(c.none, a)
		}
	}
}

// doubt counts an answer that a county isn't covered as refused when another county in the state has a summary, which
// it may have got only after that answer.
func (c *covering) doubt(ctx context.Context) {
	if len(c.none) == 0 {
		return
	}
	all, err := c.s.ofVideo(ctx, c.t.Video.ID)
	for _, a := range c.none {
		if err != nil {
			break
		}
		if !stateHasSummary(all, a.Place) {
			continue
		}
		a.Failures, a.FailedBefore, a.Refusal = a.FailedBefore+1, 0, ruleOf(errDoubted)
		if err = c.s.put(ctx, a.Summary); err != nil {
			break
		}
		c.s.log(a.Summary, refusedOutcome, []string{errDoubted.Error()})
		c.r.Failed++
		if a.wrote {
			c.r.Written--
		} else {
			c.r.Stored--
		}
	}
	if err != nil && c.stopped == nil {
		c.stopped = err
	}
}

// answered is a stored summary, and whether this call wrote it.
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
		return o.Format == CurrentFormat && !o.empty() && strings.EqualFold(o.Place.State, p.State) && strings.EqualFold(o.Place.Country, p.Country)
	})
}

const refusedOutcome = "refused"

// before is the outcome to log for a summary an earlier run or an opened page stored.
func before(s Summary) string {
	switch {
	case s.Failures > 0:
		return "refused before"
	case s.empty():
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

// ruleOf is the rule an unusable answer broke, for Summary.Refusal. Like the log's, it holds nothing the video or
// an answer says.
func ruleOf(err error) string {
	rule := strings.TrimPrefix(err.Error(), ErrBadAnswer.Error()+": ")
	return strings.TrimPrefix(rule, "videosummary: ")
}

// ensure returns what is stored for an opened area's place in CurrentFormat, or asks Claude and stores the answer.
func (s *Service) ensure(ctx context.Context, t videoforecast.Transcript, p Place) (Summary, error) {
	look := func() (standing, error) {
		all, err := s.ofVideo(ctx, t.Video.ID)
		return standingOf(all, t.Video.ID, []Place{p}, s.now(), false), err
	}
	st, err := look()
	if err != nil {
		return Summary{}, err
	}
	if len(st.open) > 0 {
		select {
		case s.writing <- struct{}{}:
			defer func() { <-s.writing }()
		case <-ctx.Done():
			return Summary{}, ctx.Err()
		}
		// Another request may have stored it while this one waited.
		if st, err = look(); err != nil {
			return Summary{}, err
		}
	}
	if len(st.open) == 0 {
		return st.done[0].Summary, s.putCopies(ctx, st)
	}
	key := Key(t.Video.ID, p)
	if cause := s.recentFailure(key); cause != nil {
		return Summary{}, cause
	}
	calls, err := s.pageCalls(ctx, t.Video)
	if err != nil {
		return Summary{}, err
	}
	content, failed, err := s.writer.Write(ctx, t, p, calls)
	got, err := s.settle(ctx, t.Video.ID, st, content, failed, err)
	if err != nil {
		if ctx.Err() == nil {
			s.remember(key, err)
		}
		return Summary{}, err
	}
	return got[0].Summary, nil
}

// errNamesAnother is an answer for a region whose every line names the county it was asked for.
var errNamesAnother = fmt.Errorf("%w: every line names another county of the region", ErrBadAnswer)

// settle stores what came of asking about st.open, where the request named the first of them, and returns what it
// stored. content, failed and err are the Writer's. An unusable answer is stored as a refused try and its error
// returned too; after any other error the places have nothing new. Text in an earlier format stays in Earlier until
// there is new text.
func (s *Service) settle(ctx context.Context, videoID string, st standing, content Content, failed []string, err error) ([]answered, error) {
	if err == nil && content.empty() {
		var all []Summary
		if all, err = s.ofVideo(ctx, videoID); err == nil && stateHasSummary(all, st.open[0]) {
			err = errDoubted
			failed = append(failed, err.Error())
		}
	}
	if err != nil && !unusable(err) {
		return nil, err
	}
	var got []answered
	for i, p := range st.open {
		out := Summary{VideoID: videoID, Place: p, Content: content, Format: CurrentFormat, MadeAt: s.now().UTC().Truncate(time.Second), FailedBefore: st.failures}
		cause, rules := err, failed
		if i > 0 && !content.empty() {
			if out.Content = content.without(st.open[0].County); out.empty() {
				cause = errNamesAnother
				rules = append(slices.Clone(failed), cause.Error())
			}
		}
		if cause != nil {
			out.Failures, out.FailedBefore, out.Refusal = st.failures+1, 0, ruleOf(cause)
		}
		if old, format := st.stored[Key(videoID, p)].textAndFormat(); out.empty() && !old.empty() {
			out.Earlier, out.EarlierFormat = old, format
		}
		if err := s.put(ctx, out); err != nil {
			return got, err
		}
		outcome := "written"
		switch {
		case cause != nil:
			outcome = refusedOutcome
		case out.empty():
			outcome = "not covered"
		case slices.ContainsFunc(rules, func(f string) bool { return !strings.HasPrefix(f, firstAnswer) }):
			outcome = "written, fields dropped"
		}
		s.log(out, outcome, rules)
		got = append(got, answered{out, true})
	}
	return got, err
}

// putCopies stores the texts st's places take from another county of their region.
func (s *Service) putCopies(ctx context.Context, st standing) error {
	for _, a := range st.done {
		if !a.wrote {
			continue
		}
		if err := s.put(ctx, a.Summary); err != nil {
			return err
		}
		s.log(a.Summary, "written", nil)
	}
	return nil
}

func (s *Service) put(ctx context.Context, v Summary) error {
	if err := s.store.Put(ctx, v); err != nil {
		return fmt.Errorf("store the video summary: %w", err)
	}
	return nil
}

// read returns the summary stored under key, in any format: the zero Summary, which is in none that is written
// now, when there is none.
func read(ctx context.Context, store Store, key string) (Summary, error) {
	out, _, err := store.Get(ctx, key)
	if err != nil {
		return Summary{}, fmt.Errorf("read the stored video summary: %w", err)
	}
	return out, nil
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
