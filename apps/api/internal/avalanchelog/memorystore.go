package avalanchelog

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// MemoryStore is a Store that forgets everything when the process ends. The summarize command uses it,
// because it runs without Firestore, and so do tests.
type MemoryStore struct {
	mu      sync.Mutex
	states  map[string]State
	reports map[[2]string]Report
}

var _ Store = (*MemoryStore)(nil)

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{states: map[string]State{}, reports: map[[2]string]Report{}}
}

// State returns the source's state.
func (m *MemoryStore) State(_ context.Context, source string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.states[source], nil
}

// Claim takes the turn when due says so.
func (m *MemoryStore) Claim(_ context.Context, source string, now, until time.Time, due func(State) bool) (State, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.states[source]
	if !due(state) {
		return state, false, nil
	}
	state.TriedAt, state.LeaseUntil = now, until
	m.states[source] = state
	return state, true, nil
}

// SaveState replaces the state.
func (m *MemoryStore) SaveState(_ context.Context, source string, state State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[source] = state
	return nil
}

// Reports returns the reports dated from one day to another.
func (m *MemoryStore) Reports(_ context.Context, source, from, to string) ([]Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Report
	for _, r := range m.reports {
		if r.Source == source && r.Date >= from && r.Date <= to {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Report) int {
		return cmp.Or(strings.Compare(b.Date, a.Date), strings.Compare(b.SourceID, a.SourceID))
	})
	return out, nil
}

// Put stores the reports.
func (m *MemoryStore) Put(_ context.Context, reports []Report) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range reports {
		m.reports[[2]string{r.Source, r.SourceID}] = r
	}
	return nil
}
