// Package firestoresent is the adapter for digest.SentLog (MEDI-172, ADR-0090): one Firestore
// document per person and digest date, digestSent/{YYYY-MM-DD}_{sha256 of the email}. It calls
// Firestore's REST API through internal/firestorerest.
//
// Claim creates the document with firestorerest's CreateOnce, the atomic claim: when two runs claim at
// once, exactly one create succeeds. Release deletes the document. The document holds the date, the claim
// time and, once the email is out, areas: for each area in it the saved area's ID, whether the email carried that
// day's avalanche forecast and the day's danger in it (MEDI-783, ADR-0937). The ID carries a hash of the email,
// not the email. Old documents stay; each is small.
package firestoresent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"medi/internal/digest"
	"medi/internal/firestorerest"
)

// Collection holds one document per person and digest date.
const Collection = "digestSent"

// Log keeps the sent records in Firestore.
type Log struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ digest.SentLog = (*Log)(nil)

// New returns a Log over a Firestore client. now stamps each claim; nil means time.Now.
func New(client *firestorerest.Client, now func() time.Time) *Log {
	if now == nil {
		now = time.Now
	}
	return &Log{client: client, now: now}
}

// DocumentID is the record's ID for an email on a day: the day, an underscore and the hex SHA-256
// of the email.
func DocumentID(email, day string) string {
	sum := sha256.Sum256([]byte(email))
	return day + "_" + hex.EncodeToString(sum[:])
}

func checkDay(day string) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return fmt.Errorf("firestoresent: %q is not a date", day)
	}
	return nil
}

// Sent reports whether the record exists.
func (l *Log) Sent(ctx context.Context, email, day string) (bool, error) {
	if err := checkDay(day); err != nil {
		return false, err
	}
	return l.client.Exists(ctx, Collection, DocumentID(email, day))
}

// Claim creates the record. It returns false, with no error, when the record already exists.
func (l *Log) Claim(ctx context.Context, email, day string) (bool, error) {
	if err := checkDay(day); err != nil {
		return false, err
	}
	return l.client.CreateOnce(ctx, Collection, DocumentID(email, day), map[string]any{
		"day":       map[string]any{"stringValue": day},
		"claimedAt": map[string]any{"timestampValue": l.now().UTC().Format(time.RFC3339Nano)},
	})
}

// Release deletes the record. Releasing a missing one is not an error.
func (l *Log) Release(ctx context.Context, email, day string) error {
	if err := checkDay(day); err != nil {
		return err
	}
	return l.client.Delete(ctx, Collection, DocumentID(email, day))
}

// The areas field and its parts, in Firestore's JSON shape.
type (
	sentFields struct {
		Areas areaArray `json:"areas"`
	}
	areaArray struct {
		ArrayValue struct {
			Values []areaValue `json:"values"`
		} `json:"arrayValue"`
	}
	areaValue struct {
		MapValue struct {
			Fields areaFields `json:"fields"`
		} `json:"mapValue"`
	}
	areaFields struct {
		ID struct {
			StringValue string `json:"stringValue"`
		} `json:"id"`
		Today struct {
			BooleanValue bool `json:"booleanValue"`
		} `json:"today"`
		Danger struct {
			IntegerValue string `json:"integerValue"`
		} `json:"danger"`
	}
)

// Carried writes the record's areas and leaves its other fields alone. It is an error when there is no record.
func (l *Log) Carried(ctx context.Context, email, day string, areas []digest.SentArea) error {
	if err := checkDay(day); err != nil {
		return err
	}
	var fields sentFields
	fields.Areas.ArrayValue.Values = make([]areaValue, len(areas))
	for i, a := range areas {
		f := &fields.Areas.ArrayValue.Values[i].MapValue.Fields
		f.ID.StringValue, f.Today.BooleanValue, f.Danger.IntegerValue = a.ID, a.Today, strconv.Itoa(a.Danger)
	}
	target := l.client.URL(Collection, DocumentID(email, day)) + "?updateMask.fieldPaths=areas&currentDocument.exists=true"
	status, _, err := l.client.Do(ctx, http.MethodPatch, target, map[string]any{"fields": fields})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Areas returns what the person's email of the day carried, by saved area ID. It is empty while the email is not
// out, and when what it carried was never recorded.
func (l *Log) Areas(ctx context.Context, email, day string) (map[string]digest.SentArea, error) {
	if err := checkDay(day); err != nil {
		return nil, err
	}
	status, body, err := l.client.Do(ctx, http.MethodGet, l.client.URL(Collection, DocumentID(email, day)), nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, nil
	case status != http.StatusOK:
		return nil, &firestorerest.StatusError{Status: status}
	}
	var doc struct {
		Fields sentFields `json:"fields"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errors.New("firestoresent: the record is not as Medi writes it")
	}
	out := map[string]digest.SentArea{}
	for _, v := range doc.Fields.Areas.ArrayValue.Values {
		f := v.MapValue.Fields
		danger, err := strconv.Atoi(f.Danger.IntegerValue)
		if err != nil || f.ID.StringValue == "" {
			return nil, errors.New("firestoresent: the record is not as Medi writes it")
		}
		out[f.ID.StringValue] = digest.SentArea{ID: f.ID.StringValue, Today: f.Today.BooleanValue, Danger: danger}
	}
	return out, nil
}
