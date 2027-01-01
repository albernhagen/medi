package alertjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/location"
	"medi/internal/providers/openstreetmap"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

const (
	// maxVideoAge is how old a video may be and still be told as new. The site and the email show older ones
	// (videosummary.MaxAge).
	maxVideoAge = 48 * time.Hour
	// maxLookups caps the place lookups of one check.
	maxLookups = 60
	// lookupPause keeps to Nominatim's one request a second.
	lookupPause = time.Second
)

// Lookup asks for the place at a point.
type Lookup func(latitude, longitude float64) (*openstreetmap.LookupAPIResponse, error)

// NewLookup asks OpenStreetMap. Its client logs the point of a failed lookup, so it gets no logger.
func NewLookup(userAgent string) Lookup {
	return openstreetmap.NewClient(slog.New(slog.DiscardHandler), userAgent).Lookup
}

// savedVideos adapts the stored transcripts and video summaries to alertcheck.Videos, for one check. It holds no
// Claude client. The county is looked up as the video job does, so that it finds the same summary.
type savedVideos struct {
	transcripts videosummary.Transcripts
	summaries   interface {
		OfVideo(ctx context.Context, videoID string) ([]videosummary.Summary, error)
	}
	lookup Lookup
	pause  time.Duration
	now    func() time.Time

	video         videoforecast.Video
	places        map[[2]float64]placeAnswer
	asked, failed int
}

// placeAnswer is what one point's lookup gave, a failure included.
type placeAnswer struct {
	place videosummary.Place
	ok    bool
	err   error
}

// Newest returns the newest video while it is at most maxVideoAge old, with its summaries in the current format. A
// county whose answers could not be used has no entry, as if it was not written yet.
func (s *savedVideos) Newest(ctx context.Context) (*alertcheck.Video, error) {
	t, found, err := s.transcripts.Newest(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the newest transcript: %w", err)
	}
	if !found || s.now().Sub(t.Video.PublishedAt) > maxVideoAge {
		return nil, nil
	}
	s.video = t.Video
	list, err := s.summaries.OfVideo(ctx, t.Video.ID)
	if err != nil {
		return nil, fmt.Errorf("read the video's summaries: %w", err)
	}
	out := &alertcheck.Video{ID: t.Video.ID, PublishedAt: t.Video.PublishedAt, Summaries: map[string]alertcheck.VideoSummary{}}
	for _, v := range list {
		if v.Format != videosummary.CurrentFormat {
			continue
		}
		if out.StartedAt.IsZero() || v.MadeAt.Before(out.StartedAt) {
			out.StartedAt = v.MadeAt
		}
		if v.Failures == 0 {
			out.Summaries[videosummary.Key(v.VideoID, v.Place)] = alertcheck.VideoSummary{Takeaway: v.Takeaway, Changed: v.Changed, Nothing: v.Empty()}
		}
	}
	return out, nil
}

// Place looks the point up once a check, at most one a second, and no more after maxFailedReads failures or once
// ctx ends.
func (s *savedVideos) Place(ctx context.Context, latitude, longitude float64) (string, error) {
	// 5 decimals, about 1 m, as the location service rounds.
	point := [2]float64{math.Round(latitude*1e5) / 1e5, math.Round(longitude*1e5) / 1e5}
	answer, known := s.places[point]
	if !known {
		if s.failed >= maxFailedReads || s.asked >= maxLookups {
			return "", fmt.Errorf("%w, after %d lookups of which %d failed", alertcheck.ErrNotAsked, s.asked, s.failed)
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("%w: %w", alertcheck.ErrNotAsked, ctx.Err())
		}
		if s.asked > 0 {
			select {
			case <-ctx.Done():
				return "", fmt.Errorf("%w: %w", alertcheck.ErrNotAsked, ctx.Err())
			case <-time.After(s.pause):
			}
		}
		s.asked++
		found, answered, err := s.ask(ctx, point)
		if !answered {
			return "", fmt.Errorf("%w: %w", alertcheck.ErrNotAsked, ctx.Err())
		}
		if err != nil || found == nil {
			s.failed++
			answer.err = lookupFailure(err)
		} else {
			answer.place, answer.ok = videosummary.PlaceOf(location.InfoFrom(found))
		}
		s.places[point] = answer
	}
	if answer.err != nil || !answer.ok {
		return "", answer.err
	}
	return videosummary.Key(s.video.ID, answer.place), nil
}

// ask makes one lookup, and gives up on it when ctx ends: the lookup takes no context and can take 30 seconds.
func (s *savedVideos) ask(ctx context.Context, point [2]float64) (found *openstreetmap.LookupAPIResponse, answered bool, err error) {
	type reply struct {
		found *openstreetmap.LookupAPIResponse
		err   error
	}
	done := make(chan reply, 1) // buffered, so a lookup given up on still ends
	lookup := s.lookup
	go func() {
		found, err := lookup(point[0], point[1])
		done <- reply{found, err}
	}()
	select {
	case r := <-done:
		return r.found, true, r.err
	case <-ctx.Done():
		return nil, false, nil
	}
}

// lookupStatus is the part of a lookup's error that is fit for the log.
var lookupStatus = regexp.MustCompile(`\bstatus \d{3}\b`)

// lookupFailure says why a lookup failed. The error itself may hold the request's address, with the saved point
// in it.
func lookupFailure(err error) error {
	if err != nil {
		if status := lookupStatus.FindString(err.Error()); status != "" {
			return errors.New("the place lookup answered " + status)
		}
	}
	return errors.New("the place lookup gave no usable answer")
}
