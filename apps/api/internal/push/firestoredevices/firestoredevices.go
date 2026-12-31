// Package firestoredevices is the adapter for push.Store (MEDI-583, ADR-0251): each device is the
// Firestore document users/{uid}/devices/{hash of the endpoint}, holding endpoint, p256dh, auth, label,
// createdAt and, once a notification was taken, lastSuccessAt. A person's notifications of one UTC day
// are counted in users/{uid}/pushSends/{YYYY-MM-DD}.
//
// Save counts the devices and writes the new one in one transaction that also reads and writes the
// user's document (field devicesChangedAt), so two saves at once for one person always conflict, as
// internal/areas/firestoreareas does for areas.
package firestoredevices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/digest"
	"medi/internal/digest/firestoresends"
	"medi/internal/firestorerest"
	"medi/internal/push"
)

const (
	usersCollection   = "users"
	devicesCollection = "devices"
	sendsCollection   = "pushSends"
	// listPageSize caps List at one page. push.MaxDevices is 10, so a full page means something wrote
	// around the limit.
	listPageSize = 100
)

// Store keeps devices in Firestore.
type Store struct {
	client *firestorerest.Client
}

var _ push.Store = (*Store)(nil)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type value struct {
	StringValue    *string `json:"stringValue,omitempty"`
	TimestampValue *string `json:"timestampValue,omitempty"`
}

type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value { return value{StringValue: &s} }

func timestampValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

func (d document) text(field string) string {
	if v := d.Fields[field].StringValue; v != nil {
		return *v
	}
	return ""
}

// timestamp is zero when the field is missing or unreadable.
func (d document) timestamp(field string) time.Time {
	v := d.Fields[field].TimestampValue
	if v == nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339Nano, *v)
	return t
}

func fields(d push.Device) map[string]value {
	f := map[string]value{
		"endpoint":  stringValue(d.Endpoint),
		"p256dh":    stringValue(d.P256DH),
		"auth":      stringValue(d.Auth),
		"label":     stringValue(d.Label),
		"createdAt": timestampValue(d.CreatedAt),
	}
	if !d.LastSuccessAt.IsZero() {
		f["lastSuccessAt"] = timestampValue(d.LastSuccessAt)
	}
	return f
}

func toDevice(d document) (push.Device, error) {
	device := push.Device{
		ID:            d.Name[strings.LastIndex(d.Name, "/")+1:],
		Subscription:  push.Subscription{Endpoint: d.text("endpoint"), P256DH: d.text("p256dh"), Auth: d.text("auth")},
		Label:         d.text("label"),
		CreatedAt:     d.timestamp("createdAt"),
		LastSuccessAt: d.timestamp("lastSuccessAt"),
	}
	if device.ID == "" || device.Endpoint == "" || device.P256DH == "" || device.Auth == "" || device.CreatedAt.IsZero() {
		return push.Device{}, errors.New("firestore device document is missing a field")
	}
	return device, nil
}

func checkIDs(userID string, deviceIDs ...string) error {
	if !firestorerest.ValidDocumentID(userID) {
		return push.ErrInvalidUser
	}
	for _, id := range deviceIDs {
		if !firestorerest.ValidDocumentID(id) {
			return push.ErrNotFound
		}
	}
	return nil
}

// List returns the person's devices, at most listPageSize.
func (s *Store) List(ctx context.Context, userID string) ([]push.Device, error) {
	if err := checkIDs(userID); err != nil {
		return nil, err
	}
	target := s.client.URL(usersCollection, userID, devicesCollection) + "?pageSize=" + strconv.Itoa(listPageSize)
	status, body, err := s.client.Do(ctx, http.MethodGet, target, nil)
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
		return nil, errors.New("firestore list answer could not be read")
	}
	if page.NextPageToken != "" {
		return nil, fmt.Errorf("more than %d devices: refusing to read further", listPageSize)
	}
	list := make([]push.Device, 0, len(page.Documents))
	for _, d := range page.Documents {
		device, err := toDevice(d)
		if err != nil {
			return nil, err
		}
		list = append(list, device)
	}
	return list, nil
}

// Get reads one device.
func (s *Store) Get(ctx context.Context, userID, deviceID string) (push.Device, error) {
	if err := checkIDs(userID, deviceID); err != nil {
		return push.Device{}, err
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(usersCollection, userID, devicesCollection, deviceID), nil)
	if err != nil {
		return push.Device{}, err
	}
	if err := statusError(status); err != nil {
		return push.Device{}, err
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return push.Device{}, errors.New("firestore device answer could not be read")
	}
	return toDevice(d)
}

// statusError is nil for 200, push.ErrNotFound for 404 and a StatusError for the rest.
func statusError(status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return push.ErrNotFound
	default:
		return &firestorerest.StatusError{Status: status}
	}
}

// Save writes the device unless it is new and the person has max already.
func (s *Store) Save(ctx context.Context, userID string, device push.Device, max int) (push.Device, error) {
	if err := checkIDs(userID, device.ID); err != nil {
		return push.Device{}, err
	}
	name := s.client.Name(usersCollection, userID, devicesCollection, device.ID)
	saved := device
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		saved = device
		existing, err := s.readForSave(ctx, userID, name, tx.ID)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			if created := existing.timestamp("createdAt"); !created.IsZero() {
				saved.CreatedAt = created
			}
			saved.LastSuccessAt = existing.timestamp("lastSuccessAt")
		} else {
			count, err := s.count(ctx, userID, tx.ID, max)
			if err != nil {
				return nil, err
			}
			if count >= max {
				return nil, push.ErrLimitReached
			}
		}
		return []firestorerest.Write{
			{"update": map[string]any{"name": name, "fields": fields(saved)}},
			{
				"update": map[string]any{
					"name":   s.client.Name(usersCollection, userID),
					"fields": map[string]value{"devicesChangedAt": timestampValue(device.CreatedAt)},
				},
				"updateMask": map[string]any{"fieldPaths": []string{"devicesChangedAt"}},
			},
		}, nil
	})
	if err != nil {
		return push.Device{}, err
	}
	return saved, nil
}

// readForSave reads the device, nil when it is new, and the user's document in the transaction. Reading
// the user's document is what makes the commit conflict with any other save for the same person.
func (s *Store) readForSave(ctx context.Context, userID, device, transaction string) (*document, error) {
	body, err := s.readInTransaction(ctx, s.client.ActionURL("batchGet"), map[string]any{
		"documents":   []string{s.client.Name(usersCollection, userID), device},
		"mask":        map[string]any{"fieldPaths": []string{"createdAt", "lastSuccessAt"}},
		"transaction": transaction,
	})
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Found   *document `json:"found"`
		Missing string    `json:"missing"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore batchGet answer could not be read")
	}
	for _, e := range entries {
		if e.Found != nil && e.Found.Name == device {
			return e.Found, nil
		}
		if e.Missing == device {
			return nil, nil
		}
	}
	return nil, errors.New("firestore batchGet answer has no device")
}

// count counts the person's devices in the transaction, stopping at max.
func (s *Store) count(ctx context.Context, userID, transaction string, max int) (int, error) {
	body, err := s.readInTransaction(ctx, s.client.URL(usersCollection, userID)+":runQuery", map[string]any{
		"structuredQuery": map[string]any{
			"from":   []map[string]any{{"collectionId": devicesCollection}},
			"select": map[string]any{"fields": []map[string]any{{"fieldPath": "__name__"}}},
			"limit":  max,
		},
		"transaction": transaction,
	})
	if err != nil {
		return 0, err
	}
	// One entry per document, or one without a document that only carries the read time.
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil || len(entries) == 0 {
		return 0, errors.New("firestore query answer could not be read")
	}
	count := 0
	for _, e := range entries {
		if e.Error != nil {
			return 0, errors.New("firestore query answer holds an error")
		}
		if e.Document != nil {
			count++
		}
	}
	return count, nil
}

// readInTransaction makes a read whose transaction is in the JSON body. The GET forms take it in the URL
// instead, and the Firestore emulator never answers those (ADR-0069).
func (s *Store) readInTransaction(ctx context.Context, target string, request map[string]any) ([]byte, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, target, request)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusOK:
		return body, nil
	case firestorerest.Contention(status):
		return nil, firestorerest.ErrContention
	default:
		return nil, &firestorerest.StatusError{Status: status}
	}
}

// Delete removes the device.
func (s *Store) Delete(ctx context.Context, userID, deviceID string) error {
	return s.change(ctx, http.MethodDelete, userID, deviceID, url.Values{}, nil)
}

// MarkSuccess stores the time on the device.
func (s *Store) MarkSuccess(ctx context.Context, userID, deviceID string, at time.Time) error {
	return s.change(ctx, http.MethodPatch, userID, deviceID, url.Values{"updateMask.fieldPaths": {"lastSuccessAt"}},
		map[string]any{"fields": map[string]value{"lastSuccessAt": timestampValue(at)}})
}

// change makes one write that needs the device to exist, so it can't bring a deleted one back.
func (s *Store) change(ctx context.Context, method, userID, deviceID string, query url.Values, body any) error {
	if err := checkIDs(userID, deviceID); err != nil {
		return err
	}
	query.Set("currentDocument.exists", "true")
	status, _, err := s.client.Do(ctx, method,
		s.client.URL(usersCollection, userID, devicesCollection, deviceID)+"?"+query.Encode(), body)
	if err != nil {
		return err
	}
	return statusError(status)
}

// CountSend counts one notification on the day, in one transaction, or returns push.ErrDailyLimit.
func (s *Store) CountSend(ctx context.Context, userID, day string, limit int) error {
	if err := checkIDs(userID); err != nil {
		return err
	}
	counter := firestoresends.NewIn(s.client, usersCollection+"/"+userID+"/"+sendsCollection)
	_, err := counter.Take(ctx, day, limit)
	if errors.Is(err, digest.ErrDailyLimit) {
		return push.ErrDailyLimit
	}
	return err
}
