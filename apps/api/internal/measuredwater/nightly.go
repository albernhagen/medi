package measuredwater

import (
	"context"
	"fmt"
)

// RunLog records which days have had a complete run, so the digest's several morning runs record the water
// once. firestorewater implements it.
type RunLog interface {
	// Done reports whether day already had a complete run.
	Done(ctx context.Context, day string) (bool, error)
	// MarkDone records that day had a complete run.
	MarkDone(ctx context.Context, day string) error
}

// Nightly runs at most once a day: it skips a day the log marks done, reads the areas, adds BenchmarkSites,
// runs, and marks the
// day done when the run was complete. areas also says how many people's areas it could not read; a run with
// anyone left out, or one that hit the cap or skipped a station, is not marked, so the next run tries again. skipped is true when the day was already done. When the log can't be read, it runs
// anyway: a rerun only overwrites the same documents.
func (s *Service) Nightly(ctx context.Context, day string, runs RunLog, areas func(context.Context) (list []Area, peopleLeftOut int, err error)) (report Report, skipped bool, err error) {
	done, err := runs.Done(ctx, day)
	switch {
	case err != nil:
		s.logger.Warn("measured water: could not read the run log; running anyway", "error", err)
	case done:
		return Report{}, true, nil
	}
	list, leftOut, err := areas(ctx)
	if err != nil {
		return Report{}, false, fmt.Errorf("read the saved areas: %w", err)
	}
	// The benchmark sites are recorded every night, after the saved areas so they never take an area's
	// place under MaxAreas.
	report, err = s.Run(ctx, append(list, BenchmarkSites...))
	report.PeopleLeftOut = leftOut
	if err != nil {
		return report, false, err
	}
	if report.Complete() {
		if err := runs.MarkDone(ctx, day); err != nil {
			s.logger.Warn("measured water: could not mark the day done; the next run records it again", "error", err)
		}
	}
	return report, false, nil
}
