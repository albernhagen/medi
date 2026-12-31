// Package firestorediscussions is the Firestore adapter for avalanche.DiscussionStore (MEDI-677,
// ADR-0257). It calls Firestore's REST API through internal/firestorerest.
//
//   - regionalDiscussions/{regionId}_{YYYY-MM-DD}: CAIC's Regional Discussion for one region and the day
//     it was issued in America/Denver, with regionId, date, title, issuedAt, expiresAt (left out when CAIC
//     gave none), content (sanitised HTML) and savedAt. expiresAt is CAIC's; the document never expires.
//
// firestore.rules deny every client.
package firestorediscussions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"medi/internal/avalanche"
	"medi/internal/firestorerest"
)

// Collection holds one document per region and issue date.
const Collection = "regionalDiscussions"

// ErrBadID means a region id or a date can't be part of a Firestore document ID.
var ErrBadID = errors.New("firestorediscussions: a region id or date can't be a document ID")

// Store keeps past Regional Discussions in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ avalanche.DiscussionStore = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client}
}

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value { return value{StringValue: &s} }

func timeValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

func (v value) time() (time.Time, bool) {
	if v.TimestampValue == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, *v.TimestampValue)
	return t, err == nil
}

// documentID is the ID of a region's copy for a date. A date has a fixed length, so no two pairs share one.
func documentID(regionID, date string) (string, error) {
	id := regionID + "_" + date
	if _, err := time.Parse(time.DateOnly, date); err != nil ||
		!firestorerest.ValidDocumentID(regionID) || !firestorerest.ValidDocumentID(id) {
		return "", ErrBadID
	}
	return id, nil
}

// Save writes the copies in one transaction, which first reads when each stored one was issued. Two API
// instances, as during a deploy, therefore can't put an older discussion over a newer one.
func (s *Store) Save(ctx context.Context, copies []avalanche.SavedDiscussion) error {
	var skipped error
	names := make([]string, 0, len(copies))
	byName := make(map[string]avalanche.SavedDiscussion, len(copies))
	for _, c := range copies {
		id, err := documentID(c.RegionID, c.Date)
		if err != nil {
			skipped = err
			continue
		}
		name := s.client.Name(Collection, id)
		names = append(names, name)
		byName[name] = c
	}
	if len(names) == 0 {
		return skipped
	}
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		issued, err := s.issueTimes(ctx, tx, names)
		if err != nil {
			return nil, err
		}
		var writes []firestorerest.Write
		for _, name := range names {
			if c := byName[name]; !issued[name].After(c.IssuedAt) {
				writes = append(writes, firestorerest.Write{"update": document{Name: name, Fields: fields(c)}})
			}
		}
		return writes, nil
	})
	return errors.Join(err, skipped)
}

// issueTimes reads, in the transaction, when each stored copy was issued. A name with no document, or
// none that can be read, has no entry.
func (s *Store) issueTimes(ctx context.Context, tx firestorerest.Tx, names []string) (map[string]time.Time, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"), map[string]any{
		"documents":   names,
		"mask":        map[string]any{"fieldPaths": []string{"issuedAt"}},
		"transaction": tx.ID,
	})
	switch {
	case err != nil:
		return nil, err
	case firestorerest.Contention(status):
		return nil, firestorerest.ErrContention
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var answers []struct {
		Found   *document `json:"found"`
		Missing string    `json:"missing"`
	}
	if err := json.Unmarshal(body, &answers); err != nil {
		return nil, errors.New("firestore batchGet answer could not be read")
	}
	answered := 0
	out := make(map[string]time.Time, len(names))
	for _, a := range answers {
		switch {
		case a.Found != nil:
			answered++
			if t, ok := a.Found.Fields["issuedAt"].time(); ok {
				out[a.Found.Name] = t
			}
		case a.Missing != "":
			answered++
		}
	}
	if answered != len(names) {
		return nil, errors.New("firestore batchGet did not answer for every document")
	}
	return out, nil
}

func fields(c avalanche.SavedDiscussion) map[string]value {
	f := map[string]value{
		"regionId": stringValue(c.RegionID),
		"date":     stringValue(c.Date),
		"title":    stringValue(c.Title),
		"issuedAt": timeValue(c.IssuedAt),
		"content":  stringValue(c.Content),
		"savedAt":  timeValue(c.SavedAt),
	}
	if !c.ExpiresAt.IsZero() {
		f["expiresAt"] = timeValue(c.ExpiresAt)
	}
	return f
}

// Get reads one copy; a missing document is not found.
func (s *Store) Get(ctx context.Context, regionID, date string) (avalanche.SavedDiscussion, bool, error) {
	id, err := documentID(regionID, date)
	if err != nil {
		return avalanche.SavedDiscussion{}, false, err
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(Collection, id), nil)
	switch {
	case err != nil:
		return avalanche.SavedDiscussion{}, false, err
	case status == http.StatusNotFound:
		return avalanche.SavedDiscussion{}, false, nil
	case status != http.StatusOK:
		return avalanche.SavedDiscussion{}, false, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return avalanche.SavedDiscussion{}, false, errors.New("firestore regional discussion answer is not JSON")
	}
	title, content := d.Fields["title"].StringValue, d.Fields["content"].StringValue
	issuedAt, issuedOK := d.Fields["issuedAt"].time()
	savedAt, savedOK := d.Fields["savedAt"].time()
	if title == nil || content == nil || !issuedOK || !savedOK {
		return avalanche.SavedDiscussion{}, false, errors.New("firestore regional discussion document is missing a field")
	}
	expiresAt, _ := d.Fields["expiresAt"].time() // absent when CAIC gave none
	return avalanche.SavedDiscussion{
		RegionID: regionID, Date: date, Title: *title, IssuedAt: issuedAt, ExpiresAt: expiresAt, Content: *content, SavedAt: savedAt,
	}, true, nil
}
