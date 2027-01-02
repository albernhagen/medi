package videosummary

import (
	"context"
	"fmt"
	"strings"
	"time"

	"medi/internal/region"
	"medi/internal/videoforecast"
)

// This file says who shares a request, and who may make one (ADR-0982). One pass over the saved areas takes a request
// a group. His new video comes out hours after a UTC day's first run, so until that pass is done, or the job's last
// run of the day is over, nothing else may use the requests it needs.

// lastRunOver is the hour in zone when the job's last run of the day is over: it starts at 14:05 and stops within 10
// minutes (infra/prod/video-forecast.tf; a test compares the two).
const lastRunOver = 15

// lastRunPassed reports whether the job runs no more on now's UTC day.
func lastRunPassed(now time.Time) bool {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return false
	}
	year, month, day := now.UTC().Date()
	return !now.Before(time.Date(year, month, day, lastRunOver, 0, 0, 0, loc))
}

// publishedToday reports whether the video came out on now's UTC day, the one the requests are counted by.
func publishedToday(v videoforecast.Video, now time.Time) bool {
	return v.PublishedAt.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly)
}

// callsLeaving is how many of the day's requests work may use that leaves held of them for the new video's pass.
func callsLeaving(held int, now time.Time) int {
	if lastRunPassed(now) {
		return MaxDailyCalls
	}
	return max(0, MaxDailyCalls-held)
}

// jobCalls is how many of the day's requests the job may use for a video. asks is what one pass takes.
func jobCalls(v videoforecast.Video, asks int, now time.Time) int {
	if publishedToday(v, now) {
		return MaxDailyCalls
	}
	return callsLeaving(asks, now)
}

// pageCalls is how many of the day's requests may be used when an opened page asks about the newest video.
func (s *Service) pageCalls(ctx context.Context, v videoforecast.Video) (int, error) {
	p, err := s.store.Progress(ctx, v.ID)
	if err != nil {
		return 0, fmt.Errorf("read how far the video is: %w", err)
	}
	now, held := s.now(), p.Asks
	switch {
	case p.Asks == 0:
		held = MaxDailyCalls // the job has not got to the video, so what its pass takes is not known
	case publishedToday(v, now):
		held = p.Waiting
	}
	return callsLeaving(held, now), nil
}

// groupOf names what p shares a request with: its mountain region, or only itself when Medi has no region for it.
func groupOf(p Place) string {
	in, _, ok := region.Of(p.County, p.State, p.Country)
	if !ok {
		return Key("", p)
	}
	return strings.ToLower(strings.TrimSpace(p.Country) + "\n" + strings.TrimSpace(p.State) + "\n" + in.Name)
}

// inGroups returns the places, each key once, with those that share a request together, in the order they came.
func inGroups(places []Place) [][]Place {
	var groups [][]Place
	at, seen := map[string]int{}, map[string]bool{}
	for _, p := range places {
		if seen[Key("", p)] {
			continue
		}
		seen[Key("", p)] = true
		name := groupOf(p)
		i, ok := at[name]
		if !ok {
			i = len(groups)
			at[name], groups = i, append(groups, nil)
		}
		groups[i] = append(groups[i], p)
	}
	return groups
}

// standing is how one video stands for the places of a group.
type standing struct {
	// done need no request. One that is wrote takes the text another county of the region has, and is still to be
	// stored (putCopies).
	done []answered
	// open share the next request.
	open []Place
	// failures counts the refused tries of open, and tried is when the last one was; both zero for one never refused.
	failures int
	tried    time.Time
	// stored is what there is for each place, by key.
	stored map[string]Summary
}

// standingOf sorts out a group's places. all is every summary of the video. What was last answered for one county of
// the group counts for the others too. retry makes a group due that was refused maxFailures times.
func standingOf(all []Summary, videoID string, places []Place, now time.Time, retry bool) standing {
	st := standing{stored: map[string]Summary{}}
	var last Summary // the group's newest answer with no text
	for _, o := range all {
		st.stored[Key(videoID, o.Place)] = o
		if o.Format != CurrentFormat || !o.empty() || groupOf(o.Place) != groupOf(places[0]) {
			continue
		}
		if newer := o.MadeAt.Compare(last.MadeAt); last.Format == 0 || newer > 0 || newer == 0 && o.Failures > last.Failures {
			last = o
		}
	}
	settled := last.Format == CurrentFormat && last.settled() && !(retry && last.due(now))
	for _, p := range places {
		own := st.stored[Key(videoID, p)]
		if own.Format == CurrentFormat && !own.empty() {
			st.done = append(st.done, answered{own, false})
			continue
		}
		if text := regionText(all, p, CurrentFormat); !text.empty() {
			st.done = append(st.done, answered{Summary{VideoID: videoID, Place: p, Content: text, Format: CurrentFormat, MadeAt: now.UTC().Truncate(time.Second)}, true})
			continue
		}
		if !settled {
			st.open = append(st.open, p)
			continue
		}
		if own.Format != CurrentFormat {
			old, format := own.textAndFormat()
			own = last
			own.Place, own.Earlier, own.EarlierFormat = p, old, format
		}
		st.done = append(st.done, answered{own, false})
	}
	if last.Failures > 0 {
		st.failures, st.tried = last.Failures, last.MadeAt
	}
	return st
}
