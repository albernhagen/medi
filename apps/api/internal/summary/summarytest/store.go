package summarytest

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"medi/internal/firestorerest"
	"medi/internal/summary"
)

// Store is a summary.Store in memory, with the same rules as the Firestore adapter: a key or date that
// can't be in a Firestore document ID is an error. It keeps a JSON copy of each summary, so a caller's
// later change to what it passed or got never reaches the store. When Err is set, every method returns
// it. The zero value is ready to use and safe for concurrent use.
type Store struct {
	Err error

	mu    sync.Mutex
	docs  map[string][]byte
	dated map[string][]byte // share key + "_" + date
	days  map[string]bool   // point key + "_" + date
	puts  int
}

// datedDoc adds the avoid list, which the JSON of summary.Conditions leaves out.
type datedDoc struct {
	Copy  summary.DatedCopy
	Avoid []summary.Suggestion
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

func datedID(key, date string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", errors.New("summarytest: date is not YYYY-MM-DD")
	}
	id := key + "_" + date
	return id, checkKey(id)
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

// GetDated returns the copy kept for key on date.
func (s *Store) GetDated(_ context.Context, key, date string) (summary.DatedCopy, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return summary.DatedCopy{}, false, s.Err
	}
	id, err := datedID(key, date)
	if err != nil {
		return summary.DatedCopy{}, false, err
	}
	data, ok := s.dated[id]
	if !ok {
		return summary.DatedCopy{}, false, nil
	}
	var doc datedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return summary.DatedCopy{}, false, err
	}
	doc.Copy.Conditions.Avoid = doc.Avoid
	return doc.Copy, true, nil
}

// PutDated keeps a copy of c under c.ShareKey and c.Date, and marks the point's day.
func (s *Store) PutDated(_ context.Context, at summary.Point, c summary.DatedCopy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	id, err := datedID(c.ShareKey, c.Date)
	if err != nil {
		return err
	}
	data, err := json.Marshal(datedDoc{Copy: c, Avoid: c.Conditions.Avoid})
	if err != nil {
		return err
	}
	if s.dated == nil {
		s.dated, s.days = map[string][]byte{}, map[string]bool{}
	}
	s.dated[id] = data
	s.days[summary.PointKey(at)+"_"+c.Date] = true
	return nil
}

// DatedDays returns the dates with a copy for the point.
func (s *Store) DatedDays(_ context.Context, at summary.Point, from, to string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return nil, s.Err
	}
	key := summary.PointKey(at)
	for _, date := range []string{from, to} {
		if _, err := datedID(key, date); err != nil {
			return nil, err
		}
	}
	var days []string
	for id := range s.days {
		if date, ok := strings.CutPrefix(id, key+"_"); ok && date >= from && date <= to {
			days = append(days, date)
		}
	}
	slices.Sort(days)
	return days, nil
}

// Puts returns how many latest summaries were stored; dated copies don't count.
func (s *Store) Puts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts
}
