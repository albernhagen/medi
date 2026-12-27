package summarytest

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"medi/internal/firestorerest"
	"medi/internal/summary"
)

// Store is a summary.Store in memory, with the same rules as the Firestore adapter: a key that is
// not a Firestore document ID is an error. It keeps a JSON copy of each summary, so a caller's later change to
// what it passed or got never reaches the store. When Err is set, Get and Put return it. The zero
// value is ready to use and safe for concurrent use.
type Store struct {
	Err error

	mu   sync.Mutex
	docs map[string][]byte
	puts int
}

var _ summary.Store = (*Store)(nil)

// errBadKey is the fake's answer to a key Firestore can't hold as a document ID.
var errBadKey = errors.New("summarytest: share key is not a document ID")

func checkKey(key string) error {
	if !firestorerest.ValidDocumentID(key) {
		return errBadKey
	}
	return nil
}

// Get returns the summary stored under key.
func (s *Store) Get(_ context.Context, key string) (summary.Stored, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return summary.Stored{}, false, s.Err
	}
	if err := checkKey(key); err != nil {
		return summary.Stored{}, false, err
	}
	data, ok := s.docs[key]
	if !ok {
		return summary.Stored{}, false, nil
	}
	var out summary.Stored
	if err := json.Unmarshal(data, &out); err != nil {
		return summary.Stored{}, false, err
	}
	return out, true, nil
}

// Put stores a copy of st under st.ShareKey.
func (s *Store) Put(_ context.Context, st summary.Stored) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	if err := checkKey(st.ShareKey); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if s.docs == nil {
		s.docs = map[string][]byte{}
	}
	s.docs[st.ShareKey] = data
	s.puts++
	return nil
}

// Puts returns how many summaries were stored.
func (s *Store) Puts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts
}
