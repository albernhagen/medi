// Package firestoremodelnotes is the adapter for modelnotes.Store (MEDI-429, ADR-0960): each note is the Firestore
// document users/{uid}/areas/{areaId}/modelNotes/{noteId}, holding model, date (YYYY-MM-DD), text and createdAt.
//
// Add checks the area and its number of notes and writes the note in one transaction. The transaction also reads
// and writes the area's document (field notesChangedAt), so two adds at once always conflict, and so do an add
// and a delete of the area: Firestore refuses one commit (409 ABORTED), and its retry sees what the other did.
// Deleting an area deletes its notes in internal/areas/firestoreareas.
package firestoremodelnotes

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"medi/internal/areas/firestoreareas"
	"medi/internal/firestorerest"
	"medi/internal/modelnotes"
)

// listPageSize caps List at one page. modelnotes.MaxNotes is 100, so a full page means something wrote around the
// limit. 100 notes of the longest text stay under firestorerest.MaxBodyBytes.
const listPageSize = 200

// Store keeps notes in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ modelnotes.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

func stringValue(s string) value { return value{StringValue: &s} }

func timestampValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

// toNote reads a document; one missing a field is an error.
func toNote(d document) (modelnotes.Note, error) {
	model, date, text := d.Fields["model"].StringValue, d.Fields["date"].StringValue, d.Fields["text"].StringValue
	created := d.Fields["createdAt"].TimestampValue
	if model == nil || date == nil || text == nil || created == nil {
		return modelnotes.Note{}, errors.New("firestore model note is missing a field")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, *created)
	if err != nil {
		return modelnotes.Note{}, errors.New("firestore model note has a bad createdAt")
	}
	id := d.Name[strings.LastIndex(d.Name, "/")+1:]
	return modelnotes.Note{ID: id, Model: *model, Date: *date, Text: *text, CreatedAt: createdAt}, nil
}

// areaPath is the area's document. An ID that can't be one is as good as an area that isn't there.
func areaPath(userID, areaID string) ([]string, error) {
	if !firestorerest.ValidDocumentID(userID) {
		return nil, modelnotes.ErrInvalidUser
	}
	if !firestorerest.ValidDocumentID(areaID) {
		return nil, modelnotes.ErrAreaNotFound
	}
	return []string{firestoreareas.UsersCollection, userID, firestoreareas.AreasCollection, areaID}, nil
}

// List returns the area's notes.
func (s *Store) List(ctx context.Context, userID, areaID string) ([]modelnotes.Note, error) {
	area, err := areaPath(userID, areaID)
	if err != nil {
		return nil, err
	}
	query := url.Values{"pageSize": {fmt.Sprint(listPageSize)}}
	status, body, err := s.client.Do(ctx, http.MethodGet,
		s.client.URL(append(area, firestoreareas.NotesCollection)...)+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	var page struct {
		Documents     []document `json:"documents"`
		NextPageToken string     `json:"nextPageToken"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		// Not wrapped: a JSON error can quote what it read.
		return nil, errors.New("firestore list of model notes could not be read")
	}
	if page.NextPageToken != "" {
		return nil, fmt.Errorf("more than %d model notes: refusing to read further", listPageSize)
	}
	notes := make([]modelnotes.Note, 0, len(page.Documents))
	for _, d := range page.Documents {
		note, err := toNote(d)
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, nil
}

// Add saves the note under a new ID, unless the area is gone or has max notes already.
func (s *Store) Add(ctx context.Context, userID, areaID string, note modelnotes.Note, max int) (modelnotes.Note, error) {
	area, err := areaPath(userID, areaID)
	if err != nil {
		return modelnotes.Note{}, err
	}
	note.ID = rand.Text()
	name := s.client.Name(area...)
	err = s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		exists, err := s.client.ExistsIn(ctx, tx, area...)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, modelnotes.ErrAreaNotFound
		}
		saved, err := s.client.IDsIn(ctx, tx, max, firestoreareas.NotesCollection, area...)
		if err != nil {
			return nil, err
		}
		if len(saved) >= max {
			return nil, modelnotes.ErrLimitReached
		}
		return []firestorerest.Write{
			{
				"update": map[string]any{
					"name": name + "/" + firestoreareas.NotesCollection + "/" + note.ID,
					"fields": map[string]value{
						"model":     stringValue(note.Model),
						"date":      stringValue(note.Date),
						"text":      stringValue(note.Text),
						"createdAt": timestampValue(note.CreatedAt),
					},
				},
				"currentDocument": map[string]any{"exists": false},
			},
			{
				"update": map[string]any{
					"name":   name,
					"fields": map[string]value{"notesChangedAt": timestampValue(note.CreatedAt)},
				},
				"updateMask":      map[string]any{"fieldPaths": []string{"notesChangedAt"}},
				"currentDocument": map[string]any{"exists": true},
			},
		}, nil
	})
	if err != nil {
		return modelnotes.Note{}, err
	}
	return note, nil
}

// Delete removes the note. It must exist, so a missing one is ErrNoteNotFound.
func (s *Store) Delete(ctx context.Context, userID, areaID, noteID string) error {
	area, err := areaPath(userID, areaID)
	if err != nil {
		return err
	}
	if !firestorerest.ValidDocumentID(noteID) {
		return modelnotes.ErrNoteNotFound
	}
	query := url.Values{"currentDocument.exists": {"true"}}
	status, _, err := s.client.Do(ctx, http.MethodDelete,
		s.client.URL(append(area, firestoreareas.NotesCollection, noteID)...)+"?"+query.Encode(), nil)
	switch {
	case err != nil:
		return err
	case status == http.StatusOK:
		return nil
	case status == http.StatusNotFound:
		return modelnotes.ErrNoteNotFound
	default:
		return &firestorerest.StatusError{Status: status}
	}
}
