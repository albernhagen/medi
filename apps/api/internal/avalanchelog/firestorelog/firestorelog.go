// Package firestorelog is the Firestore adapter for avalanchelog.Store (MEDI-690, ADR-0287). Each report
// is the document avalancheReports/{source}_{source ID}, and each source's state is
// avalancheSources/{source}. docs/features/avalanche-activity.md lists the fields.
//
// Two fields exist only to be queried, because a range on one field needs no composite index:
// sourceDay ("avcan_2026-12-24") and cellDay ("51_-118_2026-12-24", the whole degrees below the report's
// position and its day). CAIC's cellDay starts with "caic_", so a query for an account that may not read
// CAIC can't match one of its reports (ADR-0327).
//
// Only the API and its commands read and write it; firestore.rules refuses every client.
package firestorelog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/firestorerest"
)

const (
	// ReportCollection holds one document per report.
	ReportCollection = "avalancheReports"
	// StateCollection holds one document per source.
	StateCollection = "avalancheSources"

	// saveBatch is how many documents one commit writes. The largest report avcanlog keeps is about 250 KB
	// of JSON when every character is escaped, so a commit stays under Firestore's 10 MiB.
	saveBatch = 25
	// nearPage suits ordinary reports, of a few KB. A page of larger ones can pass
	// firestorerest.MaxBodyBytes; query then asks for fewer at a time. maxNear caps the reports read of one
	// degree cell; the oldest are left out.
	nearPage = 40
	maxNear  = 2_000
	// marksPage is for documents cut to a few short fields. A collection never holds more than 5,000
	// reports, so maxMarks is never reached unless something is wrong.
	marksPage = 300
	maxMarks  = 12_000
)

// Store keeps the avalanche log in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ avalanchelog.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

func cell(latitude, longitude float64) (int, int) {
	return int(math.Floor(latitude)), int(math.Floor(longitude))
}

// cellDay is the key Near looks a report up by. CAIC's have their own.
func cellDay(caic bool, lat, lon int, day string) string {
	key := fmt.Sprintf("%d_%d_%s", lat, lon, day)
	if caic {
		key = avalanchelog.CAIC + "_" + key
	}
	return key
}

func sourceDay(source, day string) string { return source + "_" + day }

func documentID(source, sourceID string) (string, error) {
	id := source + "_" + sourceID
	if !firestorerest.ValidDocumentID(id) {
		return "", errors.New("a report's ID can't be a document ID")
	}
	return id, nil
}

// Near reads each degree cell the box touches: one query a cell, newest days first, and a second one for
// CAIC's reports when access allows them.
func (s *Store) Near(ctx context.Context, box avalanchelog.Box, from, to string, access avalanchelog.Access) ([]avalanchelog.Report, error) {
	minLat, minLon := cell(box.MinLatitude, box.MinLongitude)
	maxLat, maxLon := cell(box.MaxLatitude, box.MaxLongitude)
	kinds := []bool{false}
	if access.CAIC {
		kinds = append(kinds, true)
	}
	var out []avalanchelog.Report
	for _, caic := range kinds {
		for lat := minLat; lat <= maxLat; lat++ {
			for lon := minLon; lon <= maxLon; lon++ {
				_, err := s.query(ctx, rangeQuery{field: "cellDay", from: cellDay(caic, lat, lon, from), to: cellDay(caic, lat, lon, to), page: nearPage, limit: maxNear},
					func(d document) error {
						r, err := d.report()
						out = append(out, r)
						return err
					})
				if err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// markFields are the only fields a mark needs.
var markFields = []string{"sourceDay", "sourceId", "observedOn", "hash", "collectedAt", "removedAt"}

func (d document) mark() (string, avalanchelog.Mark, error) {
	id := d.Fields["sourceId"].text()
	if id == "" {
		return "", avalanchelog.Mark{}, errors.New("firestore avalanche report has no sourceId")
	}
	collected, err := d.Fields["collectedAt"].time()
	return id, avalanchelog.Mark{ObservedOn: d.Fields["observedOn"].text(), Hash: d.Fields["hash"].text(),
		Removed: d.Fields["removedAt"].TimestampValue != nil, CollectedAt: collected}, err
}

// Marks reads the hash of each of a source's reports in the days.
func (s *Store) Marks(ctx context.Context, source, from, to string) (map[string]avalanchelog.Mark, error) {
	out := map[string]avalanchelog.Mark{}
	all, err := s.query(ctx, rangeQuery{field: "sourceDay", from: sourceDay(source, from), to: sourceDay(source, to),
		page: marksPage, limit: maxMarks, only: markFields},
		func(d document) error {
			id, mark, err := d.mark()
			out[id] = mark
			return err
		})
	if err == nil && !all {
		err = errors.New("more avalanche reports are stored for these days than can be read")
	}
	return out, err
}

// MarksOf looks the reports up by their document IDs.
func (s *Store) MarksOf(ctx context.Context, source string, sourceIDs []string) (map[string]avalanchelog.Mark, error) {
	out := map[string]avalanchelog.Mark{}
	if len(sourceIDs) == 0 {
		return out, nil
	}
	var names []string
	// Firestore answers once for an ID that is asked twice.
	for _, sourceID := range slices.Compact(slices.Sorted(slices.Values(sourceIDs))) {
		id, err := documentID(source, sourceID)
		if err != nil {
			return nil, err
		}
		names = append(names, s.client.Name(ReportCollection, id))
	}
	entries, err := s.batchGet(ctx, map[string]any{"documents": names, "mask": map[string]any{"fieldPaths": markFields}})
	if err != nil {
		return nil, err
	}
	answered := 0
	for _, e := range entries {
		if e.Found == nil {
			if e.Missing != "" {
				answered++
			}
			continue
		}
		answered++
		id, mark, err := e.Found.mark()
		if err != nil {
			return nil, err
		}
		out[id] = mark
	}
	// Taking an unanswered report for a missing one would look like a report nobody has stored.
	if answered < len(names) {
		return nil, errors.New("firestore batchGet did not answer for every report")
	}
	return out, nil
}

type rangeQuery struct {
	field, from, to string
	// page is how many documents one answer holds, and limit how many are read in all.
	page, limit int
	// only names the fields to read; empty reads them all.
	only []string
}

// query reads the documents whose field is in the range, highest first, page by page, and reports whether
// it read them all. When a page is over firestorerest.MaxBodyBytes, it asks for half as many from there on.
func (s *Store) query(ctx context.Context, q rangeQuery, each func(document) error) (bool, error) {
	bound := func(op, text string) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": map[string]any{"fieldPath": q.field}, "op": op, "value": stringValue(text)}}
	}
	order := func(path string) map[string]any {
		return map[string]any{"field": map[string]any{"fieldPath": path}, "direction": "DESCENDING"}
	}
	structured := map[string]any{
		"from": []any{map[string]any{"collectionId": ReportCollection}},
		"where": map[string]any{"compositeFilter": map[string]any{"op": "AND", "filters": []any{
			bound("GREATER_THAN_OR_EQUAL", q.from), bound("LESS_THAN_OR_EQUAL", q.to)}}},
		"orderBy": []any{order(q.field), order("__name__")},
	}
	if len(q.only) > 0 {
		var paths []any
		for _, path := range q.only {
			paths = append(paths, map[string]any{"fieldPath": path})
		}
		structured["select"] = map[string]any{"fields": paths}
	}
	for total, page := 0, q.page; total < q.limit; {
		structured["limit"] = page
		status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{"structuredQuery": structured})
		if errors.Is(err, firestorerest.ErrTooLarge) && page > 1 {
			page /= 2
			continue
		}
		if err != nil {
			return false, err
		}
		if status != http.StatusOK {
			return false, &firestorerest.StatusError{Status: status}
		}
		// One entry per document, and at least one without a document that only carries the read time.
		var entries []struct {
			Document *document       `json:"document"`
			Error    json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return false, errors.New("firestore query answer is not JSON")
		}
		read := 0
		var last document
		for _, e := range entries {
			if e.Error != nil {
				return false, errors.New("firestore query answer holds an error")
			}
			if e.Document == nil {
				continue
			}
			read, last = read+1, *e.Document
			if err := each(last); err != nil {
				return false, err
			}
		}
		if read < page {
			return true, nil
		}
		total += read
		structured["startAt"] = map[string]any{"before": false, "values": []any{
			last.Fields[q.field], map[string]any{"referenceValue": last.Name}}}
	}
	return false, nil
}

// Save replaces the reports' documents, saveBatch a commit. A commit is all or nothing; the reports of
// earlier commits stay.
func (s *Store) Save(ctx context.Context, reports []avalanchelog.Report) error {
	writes := make([]firestorerest.Write, 0, len(reports))
	for _, r := range reports {
		id, err := documentID(r.Source, r.SourceID)
		if err != nil {
			return err
		}
		writes = append(writes, firestorerest.Write{"update": map[string]any{
			"name": s.client.Name(ReportCollection, id), "fields": reportFields(r)}})
	}
	return s.commit(ctx, writes)
}

// MarkRemoved sets removedAt on the reports and leaves the rest of each as it was.
func (s *Store) MarkRemoved(ctx context.Context, source string, sourceIDs []string, at time.Time) error {
	writes := make([]firestorerest.Write, 0, len(sourceIDs))
	for _, sourceID := range sourceIDs {
		id, err := documentID(source, sourceID)
		if err != nil {
			return err
		}
		writes = append(writes, firestorerest.Write{
			"update": map[string]any{
				"name": s.client.Name(ReportCollection, id), "fields": map[string]any{"removedAt": timestampValue(at)}},
			"updateMask":      map[string]any{"fieldPaths": []string{"removedAt"}},
			"currentDocument": map[string]any{"exists": true},
		})
	}
	return s.commit(ctx, writes)
}

func (s *Store) commit(ctx context.Context, writes []firestorerest.Write) error {
	for len(writes) > 0 {
		n := min(saveBatch, len(writes))
		status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"), map[string]any{"writes": writes[:n]})
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return &firestorerest.StatusError{Status: status}
		}
		writes = writes[n:]
	}
	return nil
}

// State reads the source's state.
func (s *Store) State(ctx context.Context, source string) (avalanchelog.State, error) {
	return s.state(ctx, source, "")
}

// UpdateState changes the source's state in a transaction.
func (s *Store) UpdateState(ctx context.Context, source string, change func(avalanchelog.State) (avalanchelog.State, bool)) error {
	return s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		state, err := s.state(ctx, source, tx.ID)
		if err != nil {
			return nil, err
		}
		next, ok := change(state)
		if !ok {
			return nil, nil
		}
		return []firestorerest.Write{{"update": map[string]any{
			"name": s.client.Name(StateCollection, source), "fields": stateFields(next)}}}, nil
	})
}

// state reads with POST (batchGet), in a transaction when one is given: the emulator never answers a GET
// with a transaction in its URL (ADR-0069).
func (s *Store) state(ctx context.Context, source, transaction string) (avalanchelog.State, error) {
	if !firestorerest.ValidDocumentID(source) {
		return avalanchelog.State{}, errors.New("the source's ID can't be a document ID")
	}
	request := map[string]any{"documents": []string{s.client.Name(StateCollection, source)}}
	if transaction != "" {
		request["transaction"] = transaction
	}
	entries, err := s.batchGet(ctx, request)
	if err != nil {
		var status *firestorerest.StatusError
		if transaction != "" && errors.As(err, &status) && firestorerest.Contention(status.Status) {
			err = firestorerest.ErrContention
		}
		return avalanchelog.State{}, err
	}
	for _, e := range entries {
		switch {
		case e.Found != nil:
			return e.Found.state()
		case e.Missing != "":
			return avalanchelog.State{}, nil
		}
	}
	return avalanchelog.State{}, errors.New("firestore batchGet did not answer for the source's state")
}

// got is one entry of a batchGet answer.
type got struct {
	Found   *document `json:"found"`
	Missing string    `json:"missing"`
}

func (s *Store) batchGet(ctx context.Context, request map[string]any) ([]got, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"), request)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []got
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore batchGet answer is not JSON")
	}
	return entries, nil
}
