// Package firestoreavalanches is the Firestore adapter for avalanchelog.Store (MEDI-690, ADR-0271). It
// calls Firestore's REST API through internal/firestorerest.
//
//   - avalancheSources/{source}, such as avcan: how far collecting it has got, avalanchelog.State.
//   - avalancheSources/{source}/reports/{sourceId}: one avalanchelog.Report, with its avalanches in it.
//
// The field names are those types' JSON names. Reports are read by date, which Firestore indexes by
// itself; keeping each source's apart means no query needs an index of its own. firestore.rules deny
// every client.
package firestoreavalanches

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/firestorerest"
)

const (
	// Collection holds one document a source, with its reports below it.
	Collection = "avalancheSources"
	// Subcollection holds one source's reports.
	Subcollection = "reports"

	// putBatch is how many reports one commit writes. Firestore takes at most 10 MB at once, and a report
	// is at most about 80 KB.
	putBatch = 100
	// pageSize is how many reports one query asks for. A page over firestorerest.MaxBodyBytes is asked for
	// again with fewer.
	pageSize = 150
	// maxReports caps one Reports call: 30 days for all of Canada is about 750.
	maxReports = 5000
)

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ avalanchelog.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

// document is a Firestore document as its REST API writes one.
type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

func validate(ids ...string) error {
	for _, id := range ids {
		if !firestorerest.ValidDocumentID(id) {
			return fmt.Errorf("firestoreavalanches: %q can't be a document ID", id)
		}
	}
	return nil
}

// State reads the source's document.
func (s *Store) State(ctx context.Context, source string) (avalanchelog.State, error) {
	if err := validate(source); err != nil {
		return avalanchelog.State{}, err
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, source), nil)
	if err != nil {
		return avalanchelog.State{}, err
	}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		return avalanchelog.State{}, nil
	default:
		return avalanchelog.State{}, &firestorerest.StatusError{Status: status}
	}
	var doc document
	if err := json.Unmarshal(body, &doc); err != nil {
		return avalanchelog.State{}, errors.New("firestore avalanche state could not be read")
	}
	return decode[avalanchelog.State](doc)
}

// Claim takes the turn in a transaction, so of two callers at once only one gets it.
func (s *Store) Claim(ctx context.Context, source string, now, until time.Time, due func(avalanchelog.State) bool) (avalanchelog.State, bool, error) {
	if err := validate(source); err != nil {
		return avalanchelog.State{}, false, err
	}
	var state avalanchelog.State
	var mine bool
	name := s.client.Name(Collection, source)
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		state, mine = avalanchelog.State{}, false
		status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"),
			map[string]any{"documents": []string{name}, "transaction": tx.ID})
		if err != nil {
			return nil, err
		}
		if firestorerest.Contention(status) {
			return nil, firestorerest.ErrContention
		}
		if status != http.StatusOK {
			return nil, &firestorerest.StatusError{Status: status}
		}
		var answers []struct {
			Found   *document `json:"found"`
			Missing string    `json:"missing"`
		}
		if err := json.Unmarshal(body, &answers); err != nil || len(answers) != 1 || (answers[0].Found == nil && answers[0].Missing == "") {
			return nil, errors.New("firestore avalanche state could not be read")
		}
		if answers[0].Found != nil {
			if state, err = decode[avalanchelog.State](*answers[0].Found); err != nil {
				return nil, err
			}
		}
		if mine = due(state); !mine {
			return nil, nil
		}
		state.TriedAt, state.LeaseUntil = now, until
		write, err := update(name, state)
		if err != nil {
			return nil, err
		}
		return []firestorerest.Write{write}, nil
	})
	if err != nil {
		return avalanchelog.State{}, false, err
	}
	return state, mine, nil
}

// SaveState replaces the source's document.
func (s *Store) SaveState(ctx context.Context, source string, state avalanchelog.State) error {
	if err := validate(source); err != nil {
		return err
	}
	write, err := update(s.client.Name(Collection, source), state)
	if err != nil {
		return err
	}
	return s.commit(ctx, []firestorerest.Write{write})
}

// Put writes the reports, putBatch at a time.
func (s *Store) Put(ctx context.Context, reports []avalanchelog.Report) error {
	for i := 0; i < len(reports); i += putBatch {
		var writes []firestorerest.Write
		for _, r := range reports[i:min(i+putBatch, len(reports))] {
			if err := validate(r.Source, r.SourceID); err != nil {
				return err
			}
			write, err := update(s.client.Name(Collection, r.Source, Subcollection, r.SourceID), r)
			if err != nil {
				return err
			}
			writes = append(writes, write)
		}
		if err := s.commit(ctx, writes); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) commit(ctx context.Context, writes []firestorerest.Write) error {
	status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"), map[string]any{"writes": writes})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Reports queries the source's reports by date, page by page, newest first.
func (s *Store) Reports(ctx context.Context, source, from, to string) ([]avalanchelog.Report, error) {
	if err := validate(source); err != nil {
		return nil, err
	}
	date := map[string]any{"fieldPath": "date"}
	bound := func(op, day string) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": date, "op": op, "value": map[string]any{"stringValue": day},
		}}
	}
	query := map[string]any{
		"from": []map[string]any{{"collectionId": Subcollection}},
		"where": map[string]any{"compositeFilter": map[string]any{
			"op":      "AND",
			"filters": []any{bound("GREATER_THAN_OR_EQUAL", from), bound("LESS_THAN_OR_EQUAL", to)},
		}},
		"orderBy": []map[string]any{
			{"field": date, "direction": "DESCENDING"},
			{"field": map[string]any{"fieldPath": "__name__"}, "direction": "DESCENDING"},
		},
	}
	var out []avalanchelog.Report
	limit := pageSize
	for len(out) < maxReports {
		query["limit"] = limit
		docs, err := s.page(ctx, source, query)
		if errors.Is(err, firestorerest.ErrTooLarge) && limit > 1 {
			limit = max(1, limit/4)
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, doc := range docs {
			r, err := decode[avalanchelog.Report](doc)
			if err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		if len(docs) < limit {
			break
		}
		last := docs[len(docs)-1]
		query["startAt"] = map[string]any{"before": false, "values": []any{
			map[string]any{"stringValue": out[len(out)-1].Date},
			map[string]any{"referenceValue": last.Name},
		}}
	}
	return out, nil
}

func (s *Store) page(ctx context.Context, source string, query map[string]any) ([]document, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.URL(Collection, source)+":runQuery",
		map[string]any{"structuredQuery": query})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	// One entry per document, and at least one without a document that only carries the read time.
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore avalanche query answer could not be read")
	}
	var docs []document
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore avalanche query answer holds an error")
		}
		if e.Document != nil {
			docs = append(docs, *e.Document)
		}
	}
	return docs, nil
}
