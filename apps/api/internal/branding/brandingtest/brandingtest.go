// Package brandingtest is an in-memory fake of the branding stores, for tests. Its images are
// plain placeholders, never the real artwork (MEDI-392).
package brandingtest

import (
	"bytes"
	"context"
	"sync"

	"medi/internal/branding"
)

// PlaceholderPNG is the 8-byte PNG signature and a few bytes: enough to pass branding.Detect.
var PlaceholderPNG = []byte("\x89PNG\r\n\x1a\nplaceholder")

// PlaceholderSVG is an empty square.
var PlaceholderSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"></svg>`)

// Store is both stores in memory. Err, when set, is every call's answer.
type Store struct {
	mu      sync.Mutex
	artwork *branding.Artwork
	prefs   map[string]bool
	Err     error
	// Puts counts PutArtwork calls that stored a file.
	Puts int
}

var (
	_ branding.ArtworkStore    = (*Store)(nil)
	_ branding.PreferenceStore = (*Store)(nil)
)

// New returns an empty Store: no artwork, every switch off.
func New() *Store { return &Store{prefs: map[string]bool{}} }

// WithArtwork stores a file, as if the owner had uploaded it.
func (s *Store) WithArtwork(a branding.Artwork) *Store {
	s.artwork = &branding.Artwork{ContentType: a.ContentType, Data: bytes.Clone(a.Data)}
	return s
}

// Artwork implements branding.ArtworkStore.
func (s *Store) Artwork(context.Context) (branding.Artwork, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return branding.Artwork{}, s.Err
	}
	if s.artwork == nil {
		return branding.Artwork{}, branding.ErrNoArtwork
	}
	return branding.Artwork{ContentType: s.artwork.ContentType, Data: bytes.Clone(s.artwork.Data)}, nil
}

// HasArtwork implements branding.ArtworkStore.
func (s *Store) HasArtwork(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.artwork != nil, s.Err
}

// PutArtwork implements branding.ArtworkStore.
func (s *Store) PutArtwork(_ context.Context, a branding.Artwork) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	s.artwork = &branding.Artwork{ContentType: a.ContentType, Data: bytes.Clone(a.Data)}
	s.Puts++
	return nil
}

// FullLogo implements branding.PreferenceStore.
func (s *Store) FullLogo(_ context.Context, uid string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prefs[uid], s.Err
}

// SetFullLogo implements branding.PreferenceStore.
func (s *Store) SetFullLogo(_ context.Context, uid string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	s.prefs[uid] = on
	return nil
}
