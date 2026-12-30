// Package firestorebranding is the adapter for the branding stores (MEDI-392, ADR-0162), over
// Firestore's REST API through internal/firestorerest.
//
// Each account's switch is the boolean field fullLogo on its user document, users/{uid}, the same
// document that holds areasChangedAt for saved areas. Reads and writes name only that field, so
// they never touch the areas' field. A user document without it is off.
//
// The artwork is the one document branding/fullLogo, with fields contentType (a string) and data
// (bytes). A PATCH replaces it in one write, so a failed upload leaves the old file.
package firestorebranding

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"medi/internal/branding"
	"medi/internal/firestorerest"
)

const (
	// UsersCollection holds one document per user, shared with saved areas.
	UsersCollection = "users"
	// BrandingCollection holds the artwork document.
	BrandingCollection = "branding"
	// ArtworkID is the artwork document's ID.
	ArtworkID = "fullLogo"
	// fullLogoField is the switch's field on a user document.
	fullLogoField = "fullLogo"
)

// Store keeps the switches and the artwork in Firestore.
type Store struct {
	client *firestorerest.Client
}

var (
	_ branding.ArtworkStore    = (*Store)(nil)
	_ branding.PreferenceStore = (*Store)(nil)
)

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store { return &Store{client: client} }

type value struct {
	BooleanValue *bool   `json:"booleanValue,omitempty"`
	StringValue  *string `json:"stringValue,omitempty"`
	BytesValue   *string `json:"bytesValue,omitempty"`
}

type document struct {
	Fields map[string]value `json:"fields"`
}

var errBadUser = errors.New("firestorebranding: not a user ID")

// get reads one document; found is false on 404.
func (s *Store) get(ctx context.Context, target string) (doc document, found bool, err error) {
	status, body, err := s.client.Do(ctx, http.MethodGet, target, nil)
	switch {
	case err != nil:
		return document{}, false, err
	case status == http.StatusNotFound:
		return document{}, false, nil
	case status != http.StatusOK:
		return document{}, false, &firestorerest.StatusError{Status: status}
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return document{}, false, fmt.Errorf("firestore document is not JSON: %w", err)
	}
	return doc, true, nil
}

// patch writes only the named fields of one document, making it if it is missing.
func (s *Store) patch(ctx context.Context, target string, fields map[string]value) error {
	query := url.Values{}
	for name := range fields {
		query.Add("updateMask.fieldPaths", name)
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, target+"?"+query.Encode(), document{Fields: fields})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// FullLogo implements branding.PreferenceStore.
func (s *Store) FullLogo(ctx context.Context, uid string) (bool, error) {
	if !firestorerest.ValidDocumentID(uid) {
		return false, errBadUser
	}
	doc, found, err := s.get(ctx, s.client.URL(UsersCollection, uid)+"?mask.fieldPaths="+fullLogoField)
	if err != nil || !found {
		return false, err
	}
	v, ok := doc.Fields[fullLogoField]
	if !ok {
		return false, nil
	}
	if v.BooleanValue == nil {
		return false, errors.New("firestore fullLogo field is not a boolean")
	}
	return *v.BooleanValue, nil
}

// SetFullLogo implements branding.PreferenceStore.
func (s *Store) SetFullLogo(ctx context.Context, uid string, on bool) error {
	if !firestorerest.ValidDocumentID(uid) {
		return errBadUser
	}
	return s.patch(ctx, s.client.URL(UsersCollection, uid), map[string]value{fullLogoField: {BooleanValue: &on}})
}

// Artwork implements branding.ArtworkStore.
func (s *Store) Artwork(ctx context.Context) (branding.Artwork, error) {
	doc, found, err := s.get(ctx, s.client.URL(BrandingCollection, ArtworkID))
	if err != nil {
		return branding.Artwork{}, err
	}
	if !found {
		return branding.Artwork{}, branding.ErrNoArtwork
	}
	contentType, data := doc.Fields["contentType"].StringValue, doc.Fields["data"].BytesValue
	if contentType == nil || data == nil {
		return branding.Artwork{}, errors.New("firestore logo document is missing a field")
	}
	raw, err := base64.StdEncoding.DecodeString(*data)
	if err != nil {
		return branding.Artwork{}, errors.New("firestore logo data is not base64")
	}
	// Check it again on the way out, so only a PNG or an SVG under the cap is ever served.
	if detected, err := branding.Detect(raw); err != nil || detected != *contentType {
		return branding.Artwork{}, errors.New("firestore logo document holds an unexpected file")
	}
	return branding.Artwork{ContentType: *contentType, Data: raw}, nil
}

// HasArtwork implements branding.ArtworkStore. It reads only the contentType field.
func (s *Store) HasArtwork(ctx context.Context) (bool, error) {
	_, found, err := s.get(ctx, s.client.URL(BrandingCollection, ArtworkID)+"?mask.fieldPaths=contentType")
	return found, err
}

// PutArtwork implements branding.ArtworkStore.
func (s *Store) PutArtwork(ctx context.Context, a branding.Artwork) error {
	data := base64.StdEncoding.EncodeToString(a.Data)
	return s.patch(ctx, s.client.URL(BrandingCollection, ArtworkID), map[string]value{
		"contentType": {StringValue: &a.ContentType},
		"data":        {BytesValue: &data},
	})
}
