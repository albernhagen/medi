package videosummary

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/region"
	"medi/internal/videoforecast"
)

// How many of the newest videos pick looks through for an earlier summary: for the county's own, findAtOnce at a
// time, and for another county of its region, in one query a video. They bound what one page view can read.
const (
	maxVideos       = 100
	findAtOnce      = 20
	maxRegionVideos = 14
)

// Shown is what to show for a place (ADR-0952).
type Shown struct {
	// Video is the one Content is from, which may be older than Newest. It is the zero Video, and Content is
	// empty, when nothing is stored for the place.
	Video videoforecast.Video
	Content
	// Newest is the newest video Medi has a transcript of; the zero Video when there is none.
	Newest videoforecast.Video
}

// Found reports whether there is text to show.
func (s Shown) Found() bool { return !s.empty() }

// Newer returns the newest video when the text is not from it, so a reader can go to it.
func (s Shown) Newer() (v videoforecast.Video, ok bool) {
	return s.Newest, s.Newest.ID != "" && s.Newest.ID != s.Video.ID
}

// videoLister lists the newest videos: Transcripts, or a Reader's memory of them.
type videoLister interface {
	Recent(ctx context.Context, limit int) ([]videoforecast.Video, error)
}

// pick returns the first of these that is stored, and never asks Claude: the county's summary of the newest
// video, another county's in its region for that video, the county's newest earlier one, and the region's newest
// earlier one. The county's own text counts in any format. With an error the Shown is the zero one.
func pick(ctx context.Context, list videoLister, store Store, p Place) (Shown, error) {
	first, err := list.Recent(ctx, 1)
	if err != nil {
		return Shown{}, fmt.Errorf("read the newest video: %w", err)
	}
	if len(first) == 0 {
		return Shown{}, nil
	}
	newest := first[0]
	now, found, err := ForVideo(ctx, store, newest, p)
	if err != nil {
		return Shown{}, err
	}
	if found {
		return Shown{Video: newest, Content: now.Content, Newest: newest}, nil
	}
	videos, err := list.Recent(ctx, maxVideos)
	if err != nil {
		return Shown{}, fmt.Errorf("list the earlier videos: %w", err)
	}
	videos = slices.DeleteFunc(slices.Clone(videos), func(v videoforecast.Video) bool { return v.ID == newest.ID })
	for some := range slices.Chunk(videos, findAtOnce) {
		keys := make([]string, len(some))
		for i, v := range some {
			keys[i] = Key(v.ID, p)
		}
		stored, err := store.Find(ctx, keys)
		if err != nil {
			return Shown{}, fmt.Errorf("read the county's earlier video summaries: %w", err)
		}
		for i, v := range some {
			if text := stored[keys[i]].text(); !text.empty() {
				return Shown{Video: v, Content: text, Newest: newest}, nil
			}
		}
	}
	for _, v := range videos[:min(len(videos), maxRegionVideos)] {
		theirs, found, err := borrowed(ctx, store, v, p)
		if err != nil {
			return Shown{}, err
		}
		if found {
			return Shown{Video: v, Content: theirs.Content, Newest: newest}, nil
		}
	}
	return Shown{Newest: newest}, nil
}

// ForVideo returns what this one video has for p and when it was stored: the county's own text, in any format, or
// else another county's of its region. It never looks at another video. found is false when there is nothing to show.
func ForVideo(ctx context.Context, store Store, v videoforecast.Video, p Place) (s Summary, found bool, err error) {
	own, err := read(ctx, store, Key(v.ID, p))
	if err != nil {
		return Summary{}, false, err
	}
	if own.Content = own.text(); !own.empty() {
		return own, true, nil
	}
	return borrowed(ctx, store, v, p)
}

// borrowed returns what the video says for p's mountain region, from another county's summary, or nothing. Only
// text from regionFormat on counts: since then the counties of a region are asked about with the same region,
// so the text is for all of it, and before that it was for the one county. A summary in CurrentFormat comes
// first; without one, the older text shows until it is written again (ADR-0975).
func borrowed(ctx context.Context, store Store, v videoforecast.Video, p Place) (s Summary, found bool, err error) {
	in, _, ok := region.Of(p.County, p.State, p.Country)
	if !ok {
		return Summary{}, false, nil
	}
	all, err := store.OfVideo(ctx, v.ID)
	if err != nil {
		return Summary{}, false, fmt.Errorf("read the video's summaries: %w", err)
	}
	// In the same order each time, so the text doesn't change from one page view to the next.
	slices.SortFunc(all, func(a, b Summary) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.Place.County, b.Place.County))
	})
	for _, s := range all {
		text, format := s.textAndFormat()
		if format < regionFormat || !strings.EqualFold(s.Place.State, p.State) || !strings.EqualFold(s.Place.Country, p.Country) {
			continue
		}
		if theirs, _, ok := region.Of(s.Place.County, s.Place.State, s.Place.Country); !ok || theirs.Name != in.Name {
			continue
		}
		if s.Content = text.without(s.Place.County); !s.empty() {
			return s, true, nil
		}
	}
	return Summary{}, false, nil
}

// rank puts a summary with text of its own in CurrentFormat before one that only has older text.
func (s Summary) rank() int {
	if s.Format == CurrentFormat && !s.empty() {
		return 0
	}
	return 1
}

// without is c without the lines that name the county. The prompt forbids the name, but no check refuses it, and
// such a line is not about the whole region. One such storm drops them all: a list with one missing would look
// complete.
func (c Content) without(county string) Content {
	names := func(text string) bool {
		return county != "" && strings.Contains(strings.ToLower(text), strings.ToLower(county))
	}
	for _, line := range []*string{&c.Takeaway, &c.Amounts, &c.DependsOn, &c.Changed, &c.WindAndTemperature, &c.RestOfState} {
		if names(*line) {
			*line = ""
		}
	}
	if slices.ContainsFunc(c.Storms, func(s Storm) bool { return names(s.When + " " + s.What) }) {
		c.Storms = nil
	}
	return c
}

// Reader reads what is stored and never asks Claude: the daily email and Claude's tool use it. It lists the
// videos once, however many areas ask.
type Reader struct {
	store  Store
	videos *listedOnce
}

// NewReader returns a Reader for one run.
func NewReader(transcripts Transcripts, store Store) *Reader {
	return &Reader{store: store, videos: &listedOnce{from: transcripts, lists: map[int]listed{}}}
}

// Get returns what is stored to show for p, of any age.
func (r *Reader) Get(ctx context.Context, p Place) (Shown, error) {
	return pick(ctx, r.videos, r.store, p)
}

// listedOnce remembers each answer, an error too, so a store that is down is asked once a run.
type listedOnce struct {
	from  videoLister
	mu    sync.Mutex
	lists map[int]listed // by limit
}

type listed struct {
	videos []videoforecast.Video
	err    error
}

// Recent asks at most once for each limit.
func (l *listedOnce) Recent(ctx context.Context, limit int) ([]videoforecast.Video, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	got, ok := l.lists[limit]
	if !ok {
		got.videos, got.err = l.from.Recent(ctx, limit)
		l.lists[limit] = got
	}
	return got.videos, got.err
}

// Coverage is how far the newest video's summaries are, for the owner's Admin page. Areas in one county share a
// summary, so it counts counties.
type Coverage struct {
	// PublishedAt is when the newest video came out; zero when no video is stored.
	PublishedAt time.Time
	// Written is how many counties have a summary of it.
	Written int
	// Refused is how many counties have none because no answer of Claude's could be used, by the rule the last one
	// broke. The rule is fixed text.
	Refused map[string]int
}

// ReadCoverage counts what is stored for the newest video.
func ReadCoverage(ctx context.Context, transcripts Transcripts, store Store) (Coverage, error) {
	videos, err := transcripts.Recent(ctx, 1)
	if err != nil {
		return Coverage{}, fmt.Errorf("read the newest video: %w", err)
	}
	if len(videos) == 0 {
		return Coverage{}, nil
	}
	all, err := store.OfVideo(ctx, videos[0].ID)
	if err != nil {
		return Coverage{}, fmt.Errorf("read the video's summaries: %w", err)
	}
	out := Coverage{PublishedAt: videos[0].PublishedAt, Refused: map[string]int{}}
	for _, s := range all {
		switch {
		case s.Failures > 0:
			out.Refused[cmp.Or(s.Refusal, "the rule was not kept")]++
		case !s.text().empty():
			out.Written++
		}
	}
	return out, nil
}
