// Package memorylog keeps the avalanche log in memory: for a command that has no Firestore, and as the
// fake in tests. It passes the same contract as firestorelog.
package memorylog

import (
	"context"
	"sync"
	"time"

	"medi/internal/avalanchelog"
)

type key struct{ source, id string }

// Store is an avalanchelog.Store that is lost with the process.
type Store struct {
	mu      sync.Mutex
	reports map[key]avalanchelog.Report
	states  map[string]avalanchelog.State
}

var _ avalanchelog.Store = (*Store)(nil)

// New returns an empty Store.
func New() *Store {
	return &Store{reports: map[key]avalanchelog.Report{}, states: map[string]avalanchelog.State{}}
}

// State returns the source's state.
func (s *Store) State(_ context.Context, source string) (avalanchelog.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[source], nil
}

// UpdateState changes the source's state.
func (s *Store) UpdateState(_ context.Context, source string, change func(avalanchelog.State) (avalanchelog.State, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next, ok := change(s.states[source]); ok {
		s.states[source] = next
	}
	return nil
}

// Near returns the reports in the box and the days that access allows.
func (s *Store) Near(_ context.Context, box avalanchelog.Box, from, to string, access avalanchelog.Access) ([]avalanchelog.Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []avalanchelog.Report
	for _, r := range s.reports {
		if access.Allows(r.Source) && r.ObservedOn >= from && r.ObservedOn <= to &&
			r.Latitude >= box.MinLatitude && r.Latitude <= box.MaxLatitude &&
			r.Longitude >= box.MinLongitude && r.Longitude <= box.MaxLongitude {
			out = append(out, r)
		}
	}
	return out, nil
}

// Marks returns the marks of a source's reports in the days.
func (s *Store) Marks(_ context.Context, source, from, to string) (map[string]avalanchelog.Mark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]avalanchelog.Mark{}
	for k, r := range s.reports {
		if k.source == source && r.ObservedOn >= from && r.ObservedOn <= to {
			out[k.id] = mark(r)
		}
	}
	return out, nil
}

func mark(r avalanchelog.Report) avalanchelog.Mark {
	return avalanchelog.Mark{ObservedOn: r.ObservedOn, Hash: r.Hash(), Removed: !r.RemovedAt.IsZero(), CollectedAt: r.CollectedAt}
}

// MarksOf returns the marks of the source's reports with these IDs that are stored.
func (s *Store) MarksOf(_ context.Context, source string, sourceIDs []string) (map[string]avalanchelog.Mark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]avalanchelog.Mark{}
	for _, id := range sourceIDs {
		if r, ok := s.reports[key{source, id}]; ok {
			out[id] = mark(r)
		}
	}
	return out, nil
}

// Season makes the list from the reports, so it is always whole.
func (s *Store) Season(_ context.Context, source string, season int, access avalanchelog.Access) ([]avalanchelog.SeasonEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []avalanchelog.SeasonEntry
	for k, r := range s.reports {
		if entry, ok := r.Entry(); ok && k.source == source && access.Allows(source) && avalanchelog.SeasonOf(r.ObservedOn) == season {
			out = append(out, entry)
		}
	}
	return out, true, nil
}

// IndexSeason has nothing to do here.
func (s *Store) IndexSeason(context.Context, string, int) (int, error) { return 0, nil }

// Details returns the details of the source's shown reports with these IDs.
func (s *Store) Details(_ context.Context, source string, sourceIDs []string, access avalanchelog.Access) (map[string]avalanchelog.Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]avalanchelog.Detail{}
	for _, id := range sourceIDs {
		if r, ok := s.reports[key{source, id}]; ok && r.RemovedAt.IsZero() && access.Allows(source) {
			out[id] = avalanchelog.Detail{URL: r.URL, Text: r.Text, ApproximateLocation: r.ApproximateLocation, SawAvalanche: r.SawAvalanche}
		}
	}
	return out, nil
}

// Save writes the reports.
func (s *Store) Save(_ context.Context, reports []avalanchelog.Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range reports {
		s.reports[key{r.Source, r.SourceID}] = r
	}
	return nil
}

// MarkRemoved sets RemovedAt on a source's reports.
func (s *Store) MarkRemoved(_ context.Context, source string, sourceIDs []string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range sourceIDs {
		if r, ok := s.reports[key{source, id}]; ok {
			r.RemovedAt = at
			s.reports[key{source, id}] = r
		}
	}
	return nil
}
