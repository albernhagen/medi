// Package areas holds each user's saved areas (MEDI-96, ADR-0067): a named point in the US or
// Canada that the dashboard, and later the summary and the email, are built from. It owns the
// rules (name, point, at most MaxAreas per user) and the Store port; internal/areas/firestoreareas
// keeps the areas in Firestore at users/{uid}/areas/{areaId}. Each area points at a shared place
// (MEDI-347, ADR-0135) through the Places port. It imports no framework or network: the location
// lookup comes through the Locator port. The one Medi package it imports is internal/alerts, the rules
// for the alert choices each area holds (MEDI-582, ADR-0250).
package areas

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"medi/internal/alerts"
)

// MaxAreas is the most areas one user may save. Each area costs Open-Meteo calls for the daily
// summary and email, and the free tier's daily limit must never run out.
const MaxAreas = 25

// MaxNameRunes is the longest name, in characters, after trimming.
const MaxNameRunes = 60

// maxUserIDBytes matches the longest Firebase user ID.
const maxUserIDBytes = 128

var (
	// ErrInvalidName means the name is empty, longer than MaxNameRunes or has a control character.
	ErrInvalidName = errors.New("name must be 1 to 60 characters, with no control characters")
	// ErrInvalidPoint means the latitude or longitude is out of range.
	ErrInvalidPoint = errors.New("latitude must be between -90 and 90 and longitude between -180 and 180")
	// ErrNotCovered means the point is outside the US and Canada.
	ErrNotCovered = errors.New("point is outside the US and Canada, the only places Medi covers")
	// ErrLimitReached means the user already has MaxAreas areas.
	ErrLimitReached = fmt.Errorf("at most %d areas per user", MaxAreas)
	// ErrNotFound means the user has no area with that ID. Another user's area is not found too.
	ErrNotFound = errors.New("area not found")
	// ErrInvalidUser means the signed-in user's ID can't be a Firestore document ID.
	ErrInvalidUser = errors.New("this user ID can't hold saved areas")
	// ErrLookupFailed means the location service could not look the point up.
	ErrLookupFailed = errors.New("could not look up the point")
	// ErrPlaceNotFound means the place ID asked for names no shared place.
	ErrPlaceNotFound = errors.New("no shared place has that ID")
)

// Point is where a saved area is.
type Point struct {
	Latitude  float64
	Longitude float64
}

// Area is one saved area.
type Area struct {
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	// PlaceName is the name the location service gave the point.
	PlaceName string
	// PlaceID is the shared place the area points at; empty only for an area saved before
	// MEDI-347 that has not been read since.
	PlaceID string
	// ElevationFeet is the shared place's elevation, copied when the area is linked to it.
	ElevationFeet float64
	// Elevations are the 1 to MaxElevations elevations the user follows at the area (MEDI-348). The first
	// is always the place's own, ElevationFeet; the Service fills it in on every read.
	Elevations []Elevation
	// DefaultElevationFeet is the elevation the Areas list and the daily email use for the area
	// (MEDI-652); nil means the place's own. DefaultElevation finds it in Elevations.
	DefaultElevationFeet *float64
	// Alerts is what the user changed about the area's alerts (MEDI-582); Alerts.Choices() is every
	// alert with the defaults filled in. Empty for an area whose alerts were never changed.
	Alerts alerts.Changes
	// DailyEmailUnread is true when the stored choice for the daily email could not be read, so Alerts has
	// it as not changed. The daily email then leaves no area out (MEDI-586).
	DailyEmailUnread bool
	CreatedAt        time.Time
}

// NewArea is what a user asks to save. With PlaceID set, the area takes that place's name, point
// and elevation, and Name, Kind and the point are ignored. Without it, a new shared place is made
// from Kind and the point, named by the location lookup: Name is the area's alone.
type NewArea struct {
	Name      string
	Kind      string
	Latitude  float64
	Longitude float64
	PlaceID   string
	// Elevations are the elevations to follow; empty means only the place's own. See NormaliseElevations.
	Elevations []Elevation
}

// Place is the part of a shared place an area needs.
type Place struct {
	ID            string
	Name          string
	Latitude      float64
	Longitude     float64
	ElevationFeet float64
}

// Places is the port for the shared places; cmd/api adapts the place registry to it.
type Places interface {
	// Get returns a place, or ErrPlaceNotFound.
	Get(ctx context.Context, placeID string) (Place, error)
	// AtPoint returns a place at the same point, or makes one with the name, kind and elevation.
	AtPoint(ctx context.Context, name, kind string, latitude, longitude, elevationFeet float64) (Place, error)
}

// Lookup is what the location service says about a point.
type Lookup struct {
	PlaceName     string
	ElevationFeet float64
}

// Store is the port for saved areas. Every method is scoped to one user; an area of another user
// is ErrNotFound. Errors other than the ones named mean the store could not be read or changed.
type Store interface {
	// List returns the user's areas, in any order.
	List(ctx context.Context, userID string) ([]Area, error)
	// Get returns one of the user's areas, or ErrNotFound.
	Get(ctx context.Context, userID, areaID string) (Area, error)
	// Create saves a new area, giving it an ID, unless the user already has max areas: then it
	// returns ErrLimitReached. The count and the write are one transaction, so two creates at
	// once can't both pass the limit.
	Create(ctx context.Context, userID string, area Area, max int) (Area, error)
	// Rename changes an area's name and returns the area, or ErrNotFound.
	Rename(ctx context.Context, userID, areaID, name string) (Area, error)
	// LinkPlace sets an area's place ID and elevation and returns the area, or ErrNotFound.
	LinkPlace(ctx context.Context, userID, areaID, placeID string, elevationFeet float64) (Area, error)
	// SetElevations replaces an area's elevations, and in the same write clears its default elevation
	// when clearDefault is true. It returns the area, or ErrNotFound.
	SetElevations(ctx context.Context, userID, areaID string, elevations []Elevation, clearDefault bool) (Area, error)
	// SetDefaultElevation sets an area's default elevation, or clears it for nil, and returns the area, or
	// ErrNotFound.
	SetDefaultElevation(ctx context.Context, userID, areaID string, feet *float64) (Area, error)
	// SetAlerts replaces an area's alert changes and returns the area, or ErrNotFound.
	SetAlerts(ctx context.Context, userID, areaID string, changes alerts.Changes) (Area, error)
	// SetAllAlerts replaces the alert changes of every area the user has, all or none, and returns the
	// areas in any order.
	SetAllAlerts(ctx context.Context, userID string, changes alerts.Changes) ([]Area, error)
	// Delete removes an area with its alert changes, or returns ErrNotFound.
	Delete(ctx context.Context, userID, areaID string) error
}

// Locator looks a point up and returns its place name and elevation. It answers ErrInvalidPoint
// for coordinates out of range and ErrNotCovered outside the US and Canada; any other error is a
// failed lookup. cmd/api adapts the cached location service to it.
type Locator interface {
	Lookup(latitude, longitude float64) (Lookup, error)
}

// Service applies the rules for saved areas.
type Service struct {
	store   Store
	places  Places
	locator Locator
	now     func() time.Time
}

// NewService returns a Service. A nil now means time.Now.
func NewService(store Store, places Places, locator Locator, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, places: places, locator: locator, now: now}
}

// NormaliseName trims the name and checks it: 1 to MaxNameRunes characters, valid UTF-8, no
// control characters.
func NormaliseName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > MaxNameRunes {
		return "", ErrInvalidName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return name, nil
}

// ValidUserID reports whether a user ID can be a Firestore document ID: 1 to 128 bytes of valid
// UTF-8, no slash or control character, not "." or "..", and not of the reserved form __x__.
func ValidUserID(id string) bool {
	if id == "" || len(id) > maxUserIDBytes || !utf8.ValidString(id) {
		return false
	}
	if id == "." || id == ".." || strings.Contains(id, "/") {
		return false
	}
	if len(id) >= 4 && strings.HasPrefix(id, "__") && strings.HasSuffix(id, "__") {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// List returns the user's areas, oldest first; areas created at the same time come in ID order.
func (s *Service) List(ctx context.Context, userID string) ([]Area, error) {
	if !ValidUserID(userID) {
		return nil, ErrInvalidUser
	}
	list, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	sortOldestFirst(list)
	linked := 0
	for i := range list {
		if list[i].PlaceID == "" && linked < MaxLinksPerRead {
			linked++
			list[i] = s.linkPlace(ctx, userID, list[i])
		}
		list[i] = WithOwnElevation(list[i])
	}
	return list, nil
}

// sortOldestFirst sorts areas by when they were made, then by ID.
func sortOldestFirst(list []Area) {
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		return list[i].ID < list[j].ID
	})
}

// MaxLinksPerRead is the most areas without a place one List links, so the first read after
// shared places arrive stays quick; the rest are linked on the next reads.
const MaxLinksPerRead = 5

// linkPlace links an area with no place (one saved before shared places existed, or one whose
// place could not be made when it was saved) to a place at its point, making one if none is there,
// so no area needs a hand migration. A place made here is named by the location service, never by
// the area's own name: the user typed that name before names were shared, and every signed-in user
// can read a place's name. It is best effort: when the lookup or a store fails, the area is
// answered as it is and the link is tried again on the next read.
func (s *Service) linkPlace(ctx context.Context, userID string, a Area) Area {
	if a.PlaceID != "" {
		return a
	}
	found, err := s.locator.Lookup(a.Latitude, a.Longitude)
	if err != nil {
		return a
	}
	place, err := s.places.AtPoint(ctx, PublicName(found.PlaceName, a.Latitude, a.Longitude), "", a.Latitude, a.Longitude, found.ElevationFeet)
	if err != nil {
		return a
	}
	linked, err := s.store.LinkPlace(ctx, userID, a.ID, place.ID, place.ElevationFeet)
	if err != nil {
		return a
	}
	return linked
}

// Get returns the user's area. Another user's area is ErrNotFound, like a missing one.
func (s *Service) Get(ctx context.Context, userID, areaID string) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	a, err := s.store.Get(ctx, userID, areaID)
	if err != nil {
		return Area{}, err
	}
	return WithOwnElevation(s.linkPlace(ctx, userID, a)), nil
}

// Create saves an area. With a place ID, the place must exist and the area takes its name, point
// and elevation. Without one, the name is checked, the area is saved, and only then is it linked
// to the shared place at its point, made from the lookup's name (PublicName) and the area's kind
// when none is there. The area's own name never names a shared place: it can come from a link
// (MEDI-488), and every signed-in user can read a place's name. So a save that is refused leaves no
// shared place behind, and saving the same point again makes no second place. When the place can't be made, the area is still saved and the next read links it.
// A user at the limit is refused before the lookup, so a full user spends no lookups, and again
// in the store's transaction. The point is looked up (it must be in the US or Canada) for its
// place name. An unknown place ID saves nothing.
func (s *Service) Create(ctx context.Context, userID string, in NewArea) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	var place Place
	if in.PlaceID != "" {
		p, err := s.places.Get(ctx, in.PlaceID)
		if err != nil {
			return Area{}, err
		}
		place = p
		in.Name, in.Latitude, in.Longitude = p.Name, p.Latitude, p.Longitude
	}
	name, err := NormaliseName(in.Name)
	if err != nil {
		return Area{}, err
	}
	existing, err := s.store.List(ctx, userID)
	if err != nil {
		return Area{}, err
	}
	if len(existing) >= MaxAreas {
		return Area{}, ErrLimitReached
	}
	if len(in.Elevations) > MaxElevations {
		// Refused before the lookup, so a bad body spends no lookup.
		return Area{}, ErrTooManyElevations
	}
	found, err := s.locator.Lookup(in.Latitude, in.Longitude)
	switch {
	case errors.Is(err, ErrInvalidPoint), errors.Is(err, ErrNotCovered):
		return Area{}, err
	case err != nil:
		return Area{}, fmt.Errorf("%w: %v", ErrLookupFailed, err)
	}
	own := found.ElevationFeet
	if place.ID != "" {
		own = place.ElevationFeet
	}
	elevations, err := NormaliseElevations(own, in.Elevations)
	if err != nil {
		return Area{}, err
	}
	area, err := s.store.Create(ctx, userID, Area{
		Name:          name,
		Latitude:      in.Latitude,
		Longitude:     in.Longitude,
		PlaceName:     found.PlaceName,
		PlaceID:       place.ID,
		ElevationFeet: place.ElevationFeet,
		Elevations:    elevations,
		// Firestore keeps microseconds, so the answer to a create matches later lists.
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}, MaxAreas)
	if err != nil || area.PlaceID != "" {
		return WithOwnElevation(area), err
	}
	// Not linked yet: the answer uses the lookup's elevation, which the extras were checked against.
	// Later reads leave the elevations out until the area is linked.
	unlinked := area
	unlinked.Elevations = elevationsAt(found.ElevationFeet, area.Elevations)
	made, err := s.places.AtPoint(ctx, PublicName(found.PlaceName, in.Latitude, in.Longitude), in.Kind, in.Latitude, in.Longitude, found.ElevationFeet)
	if err != nil {
		return unlinked, nil
	}
	linked, err := s.store.LinkPlace(ctx, userID, area.ID, made.ID, made.ElevationFeet)
	if err != nil {
		return unlinked, nil
	}
	// The place may have been there already, at another elevation: extras that no longer fit are
	// left out of the answer (see elevationsAt).
	return WithOwnElevation(linked), nil
}

// PublicName is the name a shared place gets when it is made: the location service's name for the point, cut at a comma to fit MaxNameRunes, or
// the point's coordinates when the service gave no name.
func PublicName(placeName string, latitude, longitude float64) string {
	name := ""
	for _, part := range strings.Split(placeName, ",") {
		part = strings.TrimSpace(part)
		next := part
		if name != "" {
			next = name + ", " + part
		}
		if part == "" || utf8.RuneCountInString(next) > MaxNameRunes {
			break
		}
		name = next
	}
	if name == "" {
		return fmt.Sprintf("%.4f, %.4f", latitude, longitude)
	}
	return name
}

// Rename checks the new name and renames the user's area. The shared place keeps its name.
func (s *Service) Rename(ctx context.Context, userID, areaID, name string) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	name, err := NormaliseName(name)
	if err != nil {
		return Area{}, err
	}
	a, err := s.store.Rename(ctx, userID, areaID, name)
	return WithOwnElevation(a), err
}

// Delete removes the user's area. The shared place stays.
func (s *Service) Delete(ctx context.Context, userID, areaID string) error {
	if !ValidUserID(userID) {
		return ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return ErrNotFound
	}
	return s.store.Delete(ctx, userID, areaID)
}

// AreaIDLength is the length of the IDs the store gives areas.
const AreaIDLength = 20

// ValidAreaID reports whether id has the shape of an area ID: AreaIDLength letters and digits. Any
// other ID can't name an area, so it is not found without asking the store.
func ValidAreaID(id string) bool {
	if len(id) != AreaIDLength {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// MaxElevations is the most elevations one area holds, the place's own included (MEDI-348).
const MaxElevations = 3

// Elevation limits: every elevation but the place's own must be from MinElevationFeet to MaxElevationFeet
// and at most MaxElevationOffsetFeet from the place's own. The weather package works forecasts out within
// the same limits.
const (
	MinElevationFeet       = 0.0
	MaxElevationFeet       = 20500.0
	MaxElevationOffsetFeet = 6000.0
	// SuggestedClimbFeet is the height above the place the suggestions add, about one tour's skin up.
	SuggestedClimbFeet = 1500.0
	// OwnElevationLabel is the label the place's own elevation gets when the user gives none.
	OwnElevationLabel = "Place"
)

var (
	// ErrTooManyElevations means more than MaxElevations elevations were sent.
	ErrTooManyElevations = fmt.Errorf("an area holds at most %d elevations, the place's own included", MaxElevations)
	// ErrInvalidElevation means an elevation is missing, outside 0 to 20,500 ft, or more than 6,000 ft
	// from the place's own.
	ErrInvalidElevation = errors.New("each elevation must be between 0 and 20,500 ft and within 6,000 ft of the place's own")
	// ErrInvalidElevationLabel means a label is longer than MaxNameRunes or has a control character.
	ErrInvalidElevationLabel = errors.New("an elevation label must be at most 60 characters, with no control characters")
	// ErrNoOwnElevation means the area is not yet linked to its place, so its own elevation is not known.
	ErrNoOwnElevation = errors.New("the area's own elevation is not known yet")
	// ErrNotAreaElevation means the default elevation asked for is not one the area follows.
	ErrNotAreaElevation = errors.New("the default must be one of the area's own elevations")
)

// Elevation is one elevation a user follows at an area.
type Elevation struct {
	// Label is the user's short name for it, such as "Pass" or "Skin track top".
	Label string
	Feet  float64
}

// NormaliseElevations checks the elevations asked for an area whose place is at own feet and returns
// them as stored. Empty means only the place's own. The first entry is always the place's own: its feet
// are set to own, whatever was sent, so it can be relabelled but never removed. Every other entry must
// be inside the limits. Labels are trimmed and capped like area names; an empty one becomes
// OwnElevationLabel for the first and the feet ("12,518 ft") for the others.
func NormaliseElevations(own float64, in []Elevation) ([]Elevation, error) {
	if len(in) > MaxElevations {
		return nil, ErrTooManyElevations
	}
	if len(in) == 0 {
		in = []Elevation{{}}
	}
	out := make([]Elevation, 0, len(in))
	for i, e := range in {
		if i == 0 {
			e.Feet = own
		} else if !ValidElevation(own, e.Feet) {
			return nil, ErrInvalidElevation
		}
		label, err := normaliseLabel(e.Label)
		if err != nil {
			return nil, err
		}
		if label == "" {
			label = OwnElevationLabel
			if i > 0 {
				label = feetLabel(e.Feet)
			}
		}
		out = append(out, Elevation{Label: label, Feet: e.Feet})
	}
	return out, nil
}

// ValidElevation reports whether feet is a finite number inside the limits for a place at own feet.
func ValidElevation(own, feet float64) bool {
	if math.IsNaN(feet) || math.IsInf(feet, 0) {
		return false
	}
	return feet >= MinElevationFeet && feet <= MaxElevationFeet && math.Abs(feet-own) <= MaxElevationOffsetFeet
}

// normaliseLabel trims a label; empty is allowed, and the caller fills it in.
func normaliseLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", nil
	}
	name, err := NormaliseName(label)
	if err != nil {
		return "", ErrInvalidElevationLabel
	}
	return name, nil
}

// feetLabel is whole feet with a comma every three digits and " ft": 12518 is "12,518 ft".
func feetLabel(feet float64) string {
	s := fmt.Sprintf("%d", int64(math.Round(feet)))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + " ft"
}

// WithOwnElevation fills in a linked area's elevations: only the place's own when none are stored (an
// area saved before MEDI-348), and the first set to the place's current elevation, so a place whose
// elevation was linked after the save is right. An area not yet linked to its place has no own
// elevation, so it gets no elevations at all rather than a first entry at 0 ft. A stored default that is
// no longer among the elevations is dropped, so the place's own is used. The Service does this on every
// read; a caller that reads a Store itself must do it too.
func WithOwnElevation(a Area) Area {
	if a.PlaceID == "" {
		a.Elevations, a.DefaultElevationFeet = nil, nil
		return a
	}
	a.Elevations = elevationsAt(a.ElevationFeet, a.Elevations)
	if a.DefaultElevation() == 0 {
		a.DefaultElevationFeet = nil
	}
	return a
}

// DefaultElevation is the index in Elevations of the area's default elevation: 0, the place's own, when
// none is stored or the stored one is not among them.
func (a Area) DefaultElevation() int {
	if a.DefaultElevationFeet == nil {
		return 0
	}
	return max(0, elevationIndex(a.Elevations, *a.DefaultElevationFeet))
}

// elevationIndex is the first elevation in list at feet, to the whole foot, or -1 for none. The web shows
// and sends whole feet, while a place's own elevation can have decimals.
func elevationIndex(list []Elevation, feet float64) int {
	return slices.IndexFunc(list, func(e Elevation) bool { return math.Round(e.Feet) == math.Round(feet) })
}

// elevationsAt is the stored list as read for a place at own feet. The first entry is the place's own.
// Entries past MaxElevations are left out, and so is any other entry outside the limits for own. That
// happens when the extras were checked against the location lookup's elevation and the area was then
// linked to a place with a different one. The forecast route would refuse such an elevation, so it is
// not offered. The stored list is not changed.
func elevationsAt(own float64, stored []Elevation) []Elevation {
	if len(stored) == 0 {
		return []Elevation{{Label: OwnElevationLabel, Feet: own}}
	}
	if len(stored) > MaxElevations {
		stored = stored[:MaxElevations]
	}
	out := make([]Elevation, 0, len(stored))
	out = append(out, Elevation{Label: stored[0].Label, Feet: own})
	for _, e := range stored[1:] {
		if ValidElevation(own, e.Feet) {
			out = append(out, e)
		}
	}
	return out
}

// SetElevations checks and replaces the elevations of the user's area. The first is always the place's
// own. Nothing changes when any entry is refused. An area not yet linked to its place answers
// ErrNoOwnElevation, since the limits depend on the place's elevation. A default elevation that is not in
// the new list is cleared, so the place's own is the default again.
func (s *Service) SetElevations(ctx context.Context, userID, areaID string, in []Elevation) (Area, error) {
	if len(in) > MaxElevations {
		return Area{}, ErrTooManyElevations
	}
	a, err := s.Get(ctx, userID, areaID)
	if err != nil {
		return Area{}, err
	}
	if a.PlaceID == "" {
		return Area{}, ErrNoOwnElevation
	}
	elevations, err := NormaliseElevations(a.ElevationFeet, in)
	if err != nil {
		return Area{}, err
	}
	keepsDefault := a.DefaultElevationFeet != nil && elevationIndex(elevations, *a.DefaultElevationFeet) > 0
	updated, err := s.store.SetElevations(ctx, userID, areaID, elevations, !keepsDefault)
	return WithOwnElevation(updated), err
}

// SetDefaultElevation makes one of the elevations the user's area follows its default (MEDI-652), given by
// its feet, to the whole foot. The place's own is stored as no default, so it keeps following the place.
// Any other feet is ErrNotAreaElevation, and an area not yet linked to its place ErrNoOwnElevation; both
// change nothing.
func (s *Service) SetDefaultElevation(ctx context.Context, userID, areaID string, feet float64) (Area, error) {
	a, err := s.Get(ctx, userID, areaID)
	if err != nil {
		return Area{}, err
	}
	if a.PlaceID == "" {
		return Area{}, ErrNoOwnElevation
	}
	var chosen *float64
	switch i := elevationIndex(a.Elevations, feet); {
	case i < 0:
		return Area{}, ErrNotAreaElevation
	case i > 0:
		chosen = &a.Elevations[i].Feet
	}
	updated, err := s.store.SetDefaultElevation(ctx, userID, areaID, chosen)
	return WithOwnElevation(updated), err
}

// SetAlerts replaces the alert choices of the user's area; anything not asked for goes back to its
// default. Nothing changes when any choice is refused, with an error from alerts.Normalise.
func (s *Service) SetAlerts(ctx context.Context, userID, areaID string, asked alerts.Changes) (Area, error) {
	if !ValidUserID(userID) {
		return Area{}, ErrInvalidUser
	}
	if !ValidAreaID(areaID) {
		return Area{}, ErrNotFound
	}
	changes, err := alerts.Normalise(asked)
	if err != nil {
		return Area{}, err
	}
	a, err := s.store.SetAlerts(ctx, userID, areaID, changes)
	return WithOwnElevation(a), err
}

// SetAllAlerts replaces the alert choices of every area the user has, like SetAlerts, and returns the
// areas oldest first. Either every area changes or none does.
func (s *Service) SetAllAlerts(ctx context.Context, userID string, asked alerts.Changes) ([]Area, error) {
	if !ValidUserID(userID) {
		return nil, ErrInvalidUser
	}
	changes, err := alerts.Normalise(asked)
	if err != nil {
		return nil, err
	}
	list, err := s.store.SetAllAlerts(ctx, userID, changes)
	if err != nil {
		return nil, err
	}
	sortOldestFirst(list)
	for i := range list {
		list[i] = WithOwnElevation(list[i])
	}
	return list, nil
}

// SuggestedElevations are elevations worth following at the user's area: the place's own and
// SuggestedClimbFeet above it, when that is inside the limits. Medi holds no ski area base or top
// elevations yet, so none are suggested; this reads only what is already stored and calls nothing else.
func (s *Service) SuggestedElevations(ctx context.Context, userID, areaID string) ([]Elevation, error) {
	a, err := s.Get(ctx, userID, areaID)
	if err != nil {
		return nil, err
	}
	if a.PlaceID == "" {
		return nil, ErrNoOwnElevation
	}
	own := a.ElevationFeet
	out := []Elevation{{Label: a.Elevations[0].Label, Feet: own}}
	if up := own + SuggestedClimbFeet; ValidElevation(own, up) {
		out = append(out, Elevation{Label: feetLabel(SuggestedClimbFeet) + " up", Feet: up})
	}
	return out, nil
}
