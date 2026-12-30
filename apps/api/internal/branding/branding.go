// Package branding holds the full Medi logo (MEDI-392, ADR-0162): one private artwork file the
// owner uploads, and each account's switch that shows it in place of the clean logo. The artwork
// lives in the database, never in the repository, and is served only to an account whose switch is
// on. The package owns its ports; internal/branding/firestorebranding implements them.
package branding

import (
	"bytes"
	"context"
	"errors"
	"unicode/utf8"
)

// MaxArtworkBytes caps the artwork at 256 KiB. Stored as base64 it stays well under Firestore's
// 1 MiB document and the API's 1 MiB read of one answer.
const MaxArtworkBytes = 256 << 10

// The two kinds of file the artwork may be.
const (
	TypePNG = "image/png"
	TypeSVG = "image/svg+xml"
)

var (
	// ErrNoArtwork means the owner has not uploaded the artwork.
	ErrNoArtwork = errors.New("no full logo has been uploaded")
	// ErrSwitchOff means the account has not turned the full logo on.
	ErrSwitchOff = errors.New("the full logo is off for this account")
	// ErrTooLarge means the upload is over MaxArtworkBytes.
	ErrTooLarge = errors.New("the logo file is over 256 KiB")
	// ErrNotImage means the upload is neither a PNG nor an SVG.
	ErrNotImage = errors.New("the logo file must be a PNG or an SVG")
)

// Artwork is the uploaded file and its type, found from its bytes.
type Artwork struct {
	ContentType string
	Data        []byte
}

// ArtworkStore keeps the one artwork file.
type ArtworkStore interface {
	// Artwork returns the stored file, or ErrNoArtwork.
	Artwork(ctx context.Context) (Artwork, error)
	// HasArtwork reports whether a file is stored, without reading it.
	HasArtwork(ctx context.Context) (bool, error)
	// PutArtwork replaces the stored file in one write: on an error the old file stays.
	PutArtwork(ctx context.Context, artwork Artwork) error
}

// PreferenceStore keeps each account's switch, by user ID.
type PreferenceStore interface {
	// FullLogo returns the account's switch; an account that never set it is off.
	FullLogo(ctx context.Context, uid string) (bool, error)
	// SetFullLogo stores the account's switch.
	SetFullLogo(ctx context.Context, uid string, on bool) error
}

// Settings is what the web app needs to pick a logo for an account.
type Settings struct {
	// FullLogo is the account's switch.
	FullLogo bool
	// Available is whether the artwork is uploaded. Without it the web app hides the switch.
	Available bool
}

// Service answers the logo routes.
type Service struct {
	artwork ArtworkStore
	prefs   PreferenceStore
}

// NewService returns a Service over its two stores.
func NewService(artwork ArtworkStore, prefs PreferenceStore) *Service {
	return &Service{artwork: artwork, prefs: prefs}
}

// Settings returns the account's switch and whether the artwork is uploaded.
func (s *Service) Settings(ctx context.Context, uid string) (Settings, error) {
	on, err := s.prefs.FullLogo(ctx, uid)
	if err != nil {
		return Settings{}, err
	}
	available, err := s.artwork.HasArtwork(ctx)
	if err != nil {
		return Settings{}, err
	}
	return Settings{FullLogo: on, Available: available}, nil
}

// SetFullLogo stores the account's switch and returns the settings that follow.
func (s *Service) SetFullLogo(ctx context.Context, uid string, on bool) (Settings, error) {
	if err := s.prefs.SetFullLogo(ctx, uid, on); err != nil {
		return Settings{}, err
	}
	return s.Settings(ctx, uid)
}

// Upload checks the file and replaces the artwork with it. Who may upload is the caller's check
// (the owner, in the API). A refused file leaves the stored one as it was.
func (s *Service) Upload(ctx context.Context, data []byte) (Artwork, error) {
	contentType, err := Detect(data)
	if err != nil {
		return Artwork{}, err
	}
	artwork := Artwork{ContentType: contentType, Data: bytes.Clone(data)}
	if err := s.artwork.PutArtwork(ctx, artwork); err != nil {
		return Artwork{}, err
	}
	return artwork, nil
}

// ArtworkFor returns the artwork for an account whose switch is on: ErrSwitchOff otherwise, and
// ErrNoArtwork when none is uploaded.
func (s *Service) ArtworkFor(ctx context.Context, uid string) (Artwork, error) {
	on, err := s.prefs.FullLogo(ctx, uid)
	if err != nil {
		return Artwork{}, err
	}
	if !on {
		return Artwork{}, ErrSwitchOff
	}
	return s.artwork.Artwork(ctx)
}

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// Detect finds the file's type from its bytes, never from what the uploader says it is. A PNG
// starts with the PNG signature. An SVG is UTF-8 text whose first element is <svg, after an
// optional byte order mark, XML declaration, comments and doctype.
func Detect(data []byte) (string, error) {
	if len(data) > MaxArtworkBytes {
		return "", ErrTooLarge
	}
	if bytes.HasPrefix(data, pngSignature) {
		return TypePNG, nil
	}
	if isSVG(data) {
		return TypeSVG, nil
	}
	return "", ErrNotImage
}

func isSVG(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	rest := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	for {
		rest = bytes.TrimLeft(rest, " \t\r\n")
		switch {
		case bytes.HasPrefix(rest, []byte("<?xml")):
			rest = after(rest, "?>")
		case bytes.HasPrefix(rest, []byte("<!--")):
			rest = after(rest, "-->")
		case bytes.HasPrefix(rest, []byte("<!DOCTYPE")):
			rest = afterDoctype(rest)
		default:
			if !bytes.HasPrefix(rest, []byte("<svg")) || len(rest) < 5 {
				return false
			}
			next := rest[4]
			return next == ' ' || next == '>' || next == '\t' || next == '\r' || next == '\n' || next == '/'
		}
		if rest == nil {
			return false
		}
	}
}

// afterDoctype returns what follows the doctype at the start of b. Drawing programs export one with
// an internal subset, `<!DOCTYPE svg [ <!ENTITY ...> ]>`, whose own ">" don't end it.
func afterDoctype(b []byte) []byte {
	end, subset := bytes.IndexByte(b, '>'), bytes.IndexByte(b, '[')
	if subset < 0 || end < subset {
		return after(b, ">")
	}
	rest := after(b[subset:], "]")
	if rest == nil {
		return nil
	}
	return after(rest, ">")
}

// after returns what follows the first end in b, or nil when there is none.
func after(b []byte, end string) []byte {
	i := bytes.Index(b, []byte(end))
	if i < 0 {
		return nil
	}
	return b[i+len(end):]
}
