// Package firestoreareas is the adapter for areas.Store (MEDI-96, ADR-0067, ADR-0069): each area is the
// Firestore document users/{uid}/areas/{areaId}, holding name, latitude, longitude, placeName,
// createdAt and elevationFeet, from MEDI-842 official (whether the area is on an official place, ADR-0355) and
// then placeId (that place's ID), from MEDI-348 elevations (an array of maps with label and feet), from
// MEDI-652 defaultElevationFeet when the user chose a default other than the place's own elevation, and from
// MEDI-582 alertChoices (a map from alert type to a map with the email, phone, level and inches the user
// changed, ADR-0250). A document without official was saved before MEDI-842: its placeId, if any, is an old
// shared place's, which nothing reads. It calls Firestore's REST API through internal/firestorerest.
//
// Create checks the user's areas and writes the new one in one transaction. The transaction also
// reads and writes the user's document (users/{uid}, field areasChangedAt), so two creates at
// once for one user always conflict: Firestore refuses one commit (409 ABORTED), and its retry
// sees the other's area. That holds whether or not a list read in a transaction locks the
// collection.
//
// An area's notes on the weather models are the subcollection modelNotes under its document (MEDI-429,
// ADR-0960). Firestore keeps a deleted document's subcollections, so Delete removes the notes itself.
package firestoreareas

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"medi/internal/alerts"
	"medi/internal/areas"
	"medi/internal/firestorerest"
	"medi/internal/placecandidates"
)

const (
	// UsersCollection holds one document per user that has saved areas.
	UsersCollection = "users"
	// AreasCollection is the subcollection under a user's document.
	AreasCollection = "areas"
	// NotesCollection is the subcollection under an area's document with the user's notes on the weather models
	// (MEDI-429, ADR-0960), which internal/modelnotes/firestoremodelnotes reads and writes.
	NotesCollection = "modelNotes"
	// notesDeleteMax caps the notes Delete removes with an area. modelnotes.MaxNotes is 100, so more means
	// something wrote around the limit.
	notesDeleteMax = 200
	// listPageSize caps List at one page. areas.MaxAreas is 25, so a full page means something
	// wrote around the limit.
	listPageSize = 100
	idAlphabet   = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

// Store keeps areas in Firestore.
type Store struct {
	client *firestorerest.Client
	newID  func() (string, error)
}

// New returns a Store over a Firestore client.
func New(client *firestorerest.Client) *Store {
	return &Store{client: client, newID: randomID}
}

// randomID is an area ID: areas.AreaIDLength letters and digits from crypto/rand, as Firestore's
// own clients make them.
func randomID() (string, error) {
	b := make([]byte, areas.AreaIDLength)
	max := big.NewInt(int64(len(idAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = idAlphabet[n.Int64()]
	}
	return string(b), nil
}

type value struct {
	StringValue    *string  `json:"stringValue,omitempty"`
	BooleanValue   *bool    `json:"booleanValue,omitempty"`
	DoubleValue    *float64 `json:"doubleValue,omitempty"`
	IntegerValue   *string  `json:"integerValue,omitempty"`
	TimestampValue *string  `json:"timestampValue,omitempty"`
	ArrayValue     *array   `json:"arrayValue,omitempty"`
	MapValue       *mapping `json:"mapValue,omitempty"`
}

type array struct {
	Values []value `json:"values,omitempty"`
}

type mapping struct {
	Fields map[string]value `json:"fields,omitempty"`
}

// elevationsValue is the area's elevations as a Firestore array of {label, feet} maps.
func elevationsValue(list []areas.Elevation) value {
	values := make([]value, 0, len(list))
	for _, e := range list {
		values = append(values, value{MapValue: &mapping{Fields: map[string]value{
			"label": stringValue(e.Label),
			"feet":  doubleValue(e.Feet),
		}}})
	}
	return value{ArrayValue: &array{Values: values}}
}

// elevations reads the elevations array; an entry missing its label or feet is skipped.
func (v value) elevations() []areas.Elevation {
	if v.ArrayValue == nil {
		return nil
	}
	var out []areas.Elevation
	for _, item := range v.ArrayValue.Values {
		if item.MapValue == nil {
			continue
		}
		label := item.MapValue.Fields["label"].StringValue
		feet, ok := item.MapValue.Fields["feet"].number()
		if label == nil || !ok {
			continue
		}
		out = append(out, areas.Elevation{Label: *label, Feet: feet})
	}
	return out
}

// alertsField is the area document's field for the user's alert changes.
const alertsField = "alertChoices"

// alertsValue is the alert changes as a Firestore map of maps, holding only what was changed.
func alertsValue(changes alerts.Changes) value {
	types := make(map[string]value, len(changes))
	for t, c := range changes {
		set := map[string]value{}
		if c.Email != nil {
			set["email"] = value{BooleanValue: c.Email}
		}
		if c.Phone != nil {
			set["phone"] = value{BooleanValue: c.Phone}
		}
		if c.Level != nil {
			set["level"] = integerValue(*c.Level)
		}
		if c.Inches != nil {
			set["inches"] = integerValue(*c.Inches)
		}
		types[string(t)] = value{MapValue: &mapping{Fields: set}}
	}
	return value{MapValue: &mapping{Fields: types}}
}

// alerts reads the alert changes; a value of the wrong kind reads as not changed.
func (v value) alerts() alerts.Changes {
	if v.MapValue == nil || len(v.MapValue.Fields) == 0 {
		return nil
	}
	out := make(alerts.Changes, len(v.MapValue.Fields))
	for t, item := range v.MapValue.Fields {
		if item.MapValue == nil {
			continue
		}
		set := item.MapValue.Fields
		out[alerts.Type(t)] = alerts.Change{
			Email:  set["email"].BooleanValue,
			Phone:  set["phone"].BooleanValue,
			Level:  set["level"].integer(),
			Inches: set["inches"].integer(),
		}
	}
	return out
}

// dailyEmailUnread is whether the area has something stored where the daily email's switch goes that is not
// one, so alerts reads it as not changed.
func dailyEmailUnread(fields map[string]value) bool {
	for _, key := range []string{alertsField, string(alerts.Daily)} {
		v, stored := fields[key]
		if !stored {
			return false
		}
		if v.MapValue == nil {
			return true
		}
		fields = v.MapValue.Fields
	}
	email, stored := fields["email"]
	return stored && email.BooleanValue == nil
}

type document struct {
	Name   string           `json:"name"`
	Fields map[string]value `json:"fields"`
}

func stringValue(s string) value  { return value{StringValue: &s} }
func doubleValue(f float64) value { return value{DoubleValue: &f} }
func boolValue(b bool) value      { return value{BooleanValue: &b} }
func integerValue(i int) value {
	s := strconv.Itoa(i)
	return value{IntegerValue: &s}
}
func timestampValue(t time.Time) value {
	s := t.UTC().Format(time.RFC3339Nano)
	return value{TimestampValue: &s}
}

func (v value) number() (float64, bool) {
	switch {
	case v.DoubleValue != nil:
		return *v.DoubleValue, true
	case v.IntegerValue != nil:
		var f float64
		_, err := fmt.Sscan(*v.IntegerValue, &f)
		return f, err == nil
	}
	return 0, false
}

// integer is a whole number, or nil for any other value.
func (v value) integer() *int {
	if v.IntegerValue == nil {
		return nil
	}
	i, err := strconv.Atoi(*v.IntegerValue)
	if err != nil {
		return nil
	}
	return &i
}

func fields(a areas.Area) map[string]value {
	f := map[string]value{
		"name":      stringValue(a.Name),
		"latitude":  doubleValue(a.Latitude),
		"longitude": doubleValue(a.Longitude),
		"placeName": stringValue(a.PlaceName),
		"createdAt": timestampValue(a.CreatedAt),
	}
	if a.Link != areas.LinkUndecided {
		f["official"] = boolValue(a.Link == areas.LinkOfficial)
	}
	if a.Link == areas.LinkOfficial {
		f["placeId"] = stringValue(a.PlaceID)
	}
	if a.ElevationKnown {
		f["elevationFeet"] = doubleValue(a.ElevationFeet)
	}
	if len(a.Elevations) > 0 {
		f["elevations"] = elevationsValue(a.Elevations)
	}
	if a.DefaultElevationFeet != nil {
		f["defaultElevationFeet"] = doubleValue(*a.DefaultElevationFeet)
	}
	if len(a.Alerts) > 0 {
		f[alertsField] = alertsValue(a.Alerts)
	}
	return f
}

// toArea reads a document; one missing a field it needs is an error.
func toArea(d document) (areas.Area, error) {
	id := lastSegment(d.Name)
	name, lat, lon := d.Fields["name"], d.Fields["latitude"], d.Fields["longitude"]
	created := d.Fields["createdAt"]
	latitude, latOK := lat.number()
	longitude, lonOK := lon.number()
	if id == "" || name.StringValue == nil || !latOK || !lonOK || created.TimestampValue == nil {
		return areas.Area{}, errors.New("firestore area document is missing a field")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, *created.TimestampValue)
	if err != nil {
		return areas.Area{}, errors.New("firestore area document has a bad createdAt")
	}
	a := areas.Area{ID: id, Name: *name.StringValue, Latitude: latitude, Longitude: longitude, CreatedAt: createdAt}
	if p := d.Fields["placeName"].StringValue; p != nil {
		a.PlaceName = *p
	}
	// Areas saved before MEDI-842 have no official field; areas.Service decides them on read. Their placeId, an
	// old shared place's, is left out.
	if official := d.Fields["official"].BooleanValue; official != nil {
		a.Link = areas.LinkCustom
		if p := d.Fields["placeId"].StringValue; *official && p != nil {
			a.Link, a.PlaceID = areas.LinkOfficial, *p
		}
	}
	a.ElevationFeet, a.ElevationKnown = d.Fields["elevationFeet"].number()
	// Areas saved before MEDI-348 have none; areas.Service fills in the place's own on read.
	a.Elevations = d.Fields["elevations"].elevations()
	if feet, ok := d.Fields["defaultElevationFeet"].number(); ok {
		a.DefaultElevationFeet = &feet
	}
	// Areas saved before MEDI-582, or whose alerts were never changed, have none.
	a.Alerts = d.Fields[alertsField].alerts()
	a.DailyEmailUnread = dailyEmailUnread(d.Fields)
	return a, nil
}

func lastSegment(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '/' {
			return name[i+1:]
		}
	}
	return name
}

func checkIDs(userID string, areaIDs ...string) error {
	if !firestorerest.ValidDocumentID(userID) {
		return areas.ErrInvalidUser
	}
	for _, id := range areaIDs {
		if !firestorerest.ValidDocumentID(id) {
			return areas.ErrNotFound
		}
	}
	return nil
}

// List returns the user's areas, at most listPageSize.
func (s *Store) List(ctx context.Context, userID string) ([]areas.Area, error) {
	if err := checkIDs(userID); err != nil {
		return nil, err
	}
	query := url.Values{"pageSize": {fmt.Sprint(listPageSize)}}
	status, body, err := s.client.Do(ctx, http.MethodGet,
		s.client.URL(UsersCollection, userID, AreasCollection)+"?"+query.Encode(), nil)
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
		return nil, fmt.Errorf("firestore list answer is not JSON: %w", err)
	}
	if page.NextPageToken != "" {
		return nil, fmt.Errorf("more than %d areas: refusing to read further", listPageSize)
	}
	list := make([]areas.Area, 0, len(page.Documents))
	for _, d := range page.Documents {
		a, err := toArea(d)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, nil
}

// pointsPageSize is how many areas ListPoints reads a page: about 300 bytes each, well under
// firestorerest.MaxBodyBytes.
const pointsPageSize = 500

// ListPoints returns the point of every user's saved areas, without the user or the name, for a job
// that covers all of them. unreadable counts the area documents with no usable point, which are left
// out. It refuses to read more than maxAreas.
func (s *Store) ListPoints(ctx context.Context, maxAreas int) (points []areas.Point, unreadable int, err error) {
	after := ""
	for {
		page, err := s.everyAreaPage(ctx, after, "latitude", "longitude")
		if err != nil {
			return nil, 0, err
		}
		for _, d := range page {
			latitude, latOK := d.Fields["latitude"].number()
			longitude, lonOK := d.Fields["longitude"].number()
			if !latOK || !lonOK {
				unreadable++
				continue
			}
			points = append(points, areas.Point{Latitude: latitude, Longitude: longitude})
		}
		if len(points)+unreadable > maxAreas {
			return nil, 0, fmt.Errorf("more than %d saved areas: refusing to read further", maxAreas)
		}
		if len(page) < pointsPageSize {
			return points, unreadable, nil
		}
		after = page[len(page)-1].Name
	}
}

// CustomAreas returns every user's saved areas that are not stored as on an official place, with who saved each,
// for the candidate official places (placecandidates.Source). A document with a field missing or no user in its
// name is left out. It refuses to read more than maxAreas.
func (s *Store) CustomAreas(ctx context.Context, maxAreas int) ([]placecandidates.Area, error) {
	var out []placecandidates.Area
	after, read := "", 0
	for {
		page, err := s.everyAreaPage(ctx, after, "name", "latitude", "longitude", "createdAt", "elevationFeet", "official", "placeId")
		if err != nil {
			return nil, err
		}
		if read += len(page); read > maxAreas {
			return nil, fmt.Errorf("more than %d saved areas: refusing to read further", maxAreas)
		}
		for _, d := range page {
			user := userOf(d.Name)
			a, err := toArea(d)
			if err != nil || user == "" || a.Link == areas.LinkOfficial {
				continue
			}
			out = append(out, placecandidates.Area{UserID: user, Name: a.Name, Latitude: a.Latitude, Longitude: a.Longitude,
				ElevationFeet: a.ElevationFeet, ElevationKnown: a.ElevationKnown, Undecided: a.Link == areas.LinkUndecided})
		}
		if len(page) < pointsPageSize {
			return out, nil
		}
		after = page[len(page)-1].Name
	}
}

// userOf is the user ID in an area document's name, .../users/{uid}/areas/{areaId}, or empty for any other.
func userOf(name string) string {
	parts := strings.Split(name, "/")
	if n := len(parts); n >= 4 && parts[n-4] == UsersCollection && parts[n-2] == AreasCollection {
		return parts[n-3]
	}
	return ""
}

// everyAreaPage reads the named fields of up to pointsPageSize areas of every user, in name order, after the
// named one.
func (s *Store) everyAreaPage(ctx context.Context, after string, fieldPaths ...string) ([]document, error) {
	selected := make([]map[string]any, 0, len(fieldPaths))
	for _, path := range fieldPaths {
		selected = append(selected, map[string]any{"fieldPath": path})
	}
	query := map[string]any{
		"from":    []map[string]any{{"collectionId": AreasCollection, "allDescendants": true}},
		"select":  map[string]any{"fields": selected},
		"orderBy": []map[string]any{{"field": map[string]any{"fieldPath": "__name__"}}},
		"limit":   pointsPageSize,
	}
	if after != "" {
		query["startAt"] = map[string]any{"values": []map[string]any{{"referenceValue": after}}, "before": false}
	}
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("runQuery"), map[string]any{"structuredQuery": query})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("firestore query answer is not JSON: %w", err)
	}
	var page []document
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document != nil {
			page = append(page, *e.Document)
		}
	}
	return page, nil
}

// Get reads one area. A missing one, or another user's, is ErrNotFound.
func (s *Store) Get(ctx context.Context, userID, areaID string) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	status, body, err := s.client.Do(ctx, http.MethodGet, s.client.URL(UsersCollection, userID, AreasCollection, areaID), nil)
	if err != nil {
		return areas.Area{}, err
	}
	if status == http.StatusNotFound {
		return areas.Area{}, areas.ErrNotFound
	}
	if status != http.StatusOK {
		return areas.Area{}, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return areas.Area{}, fmt.Errorf("firestore get answer is not JSON: %w", err)
	}
	return toArea(d)
}

// Create saves the area under a new ID unless the user has max areas already, or one on the same official
// place, or with onePerPoint one at the same point.
func (s *Store) Create(ctx context.Context, userID string, area areas.Area, max int, onePerPoint bool) (areas.Area, error) {
	if err := checkIDs(userID); err != nil {
		return areas.Area{}, err
	}
	id, err := s.newID()
	if err != nil {
		return areas.Area{}, fmt.Errorf("area ID: %w", err)
	}
	area.ID = id
	err = s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		if err := s.readUser(ctx, userID, tx.ID); err != nil {
			return nil, err
		}
		docs, err := s.queryAreas(ctx, userID, tx.ID, map[string]any{
			"select": map[string]any{"fields": []map[string]any{{"fieldPath": "name"}, {"fieldPath": "official"}, {"fieldPath": "placeId"},
				{"fieldPath": "latitude"}, {"fieldPath": "longitude"}}},
			"limit": max,
		})
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			if area.Link == areas.LinkOfficial && onPlace(d, area.PlaceID) || onePerPoint && atPoint(d, area) {
				saved := &areas.PlaceSavedError{}
				if name := d.Fields["name"].StringValue; name != nil {
					saved.AreaName = *name
				}
				return nil, saved
			}
		}
		if len(docs) >= max {
			return nil, areas.ErrLimitReached
		}
		return []firestorerest.Write{
			{
				"update": map[string]any{
					"name":   s.client.Name(UsersCollection, userID, AreasCollection, id),
					"fields": fields(area),
				},
				"currentDocument": map[string]any{"exists": false},
			},
			{
				"update": map[string]any{
					"name":   s.client.Name(UsersCollection, userID),
					"fields": map[string]value{"areasChangedAt": timestampValue(area.CreatedAt)},
				},
				"updateMask": map[string]any{"fieldPaths": []string{"areasChangedAt"}},
			},
		}, nil
	})
	if err != nil {
		return areas.Area{}, err
	}
	return area, nil
}

// readUser reads the user's document in the transaction, so the commit's write to it conflicts
// with any other create for the same user. A missing document is fine.
func (s *Store) readUser(ctx context.Context, userID, transaction string) error {
	_, err := s.readInTransaction(ctx, s.client.ActionURL("batchGet"), map[string]any{
		"documents":   []string{s.client.Name(UsersCollection, userID)},
		"mask":        map[string]any{"fieldPaths": []string{"areasChangedAt"}},
		"transaction": transaction,
	})
	return err
}

// onPlace reports whether an area document is on the official place.
func onPlace(d document, placeID string) bool {
	official, id := d.Fields["official"].BooleanValue, d.Fields["placeId"].StringValue
	return official != nil && *official && id != nil && *id == placeID
}

// atPoint reports whether an area document is at the area's point.
func atPoint(d document, area areas.Area) bool {
	latitude, latOK := d.Fields["latitude"].number()
	longitude, lonOK := d.Fields["longitude"].number()
	return latOK && lonOK && area.At(latitude, longitude)
}

// queryAreas reads the user's area documents in the transaction. query holds what the caller adds to the
// structured query, such as its limit.
func (s *Store) queryAreas(ctx context.Context, userID, transaction string, query map[string]any) ([]document, error) {
	query["from"] = []map[string]any{{"collectionId": AreasCollection}}
	body, err := s.readInTransaction(ctx, s.client.URL(UsersCollection, userID)+":runQuery",
		map[string]any{"structuredQuery": query, "transaction": transaction})
	if err != nil {
		return nil, err
	}
	// One entry per document, and at least one without a document that only carries the read time.
	var entries []struct {
		Document *document       `json:"document"`
		Error    json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("firestore query answer is not JSON: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("firestore query answer is empty")
	}
	var docs []document
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document != nil {
			docs = append(docs, *e.Document)
		}
	}
	return docs, nil
}

// readInTransaction makes a read whose transaction is in the JSON body. The GET forms take it in
// the URL instead, and the Firestore emulator never answers those.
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

// Rename sets the area's name. The area must exist, so a missing one is ErrNotFound.
func (s *Store) Rename(ctx context.Context, userID, areaID, name string) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	return s.patch(ctx, userID, areaID, map[string]value{"name": stringValue(name)})
}

// SetPlace sets the area's official, placeId and elevationFeet, and removes placeId for a custom area. The area
// must exist, so a missing one is ErrNotFound.
func (s *Store) SetPlace(ctx context.Context, userID, areaID, placeID string, elevationFeet float64) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	set := map[string]value{"official": boolValue(placeID != ""), "elevationFeet": doubleValue(elevationFeet)}
	if placeID == "" {
		return s.patch(ctx, userID, areaID, set, "placeId")
	}
	set["placeId"] = stringValue(placeID)
	return s.patch(ctx, userID, areaID, set)
}

// SetElevations replaces the area's elevations, and removes its default elevation in the same write when
// clearDefault is true. The area must exist, so a missing one is ErrNotFound.
func (s *Store) SetElevations(ctx context.Context, userID, areaID string, elevations []areas.Elevation, clearDefault bool) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	var remove []string
	if clearDefault {
		remove = []string{"defaultElevationFeet"}
	}
	return s.patch(ctx, userID, areaID, map[string]value{"elevations": elevationsValue(elevations)}, remove...)
}

// SetAlerts replaces the area's alert changes. The area must exist, so a missing one is ErrNotFound.
func (s *Store) SetAlerts(ctx context.Context, userID, areaID string, changes alerts.Changes) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	return s.patch(ctx, userID, areaID, map[string]value{alertsField: alertsValue(changes)})
}

// SetAllAlerts replaces the alert changes of every area the user has, in one transaction, so all of them
// change or none does, and an area deleted meanwhile is not made again.
func (s *Store) SetAllAlerts(ctx context.Context, userID string, changes alerts.Changes) ([]areas.Area, error) {
	if err := checkIDs(userID); err != nil {
		return nil, err
	}
	var list []areas.Area
	err := s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		docs, err := s.queryAreas(ctx, userID, tx.ID, map[string]any{"limit": listPageSize + 1})
		if err != nil {
			return nil, err
		}
		if len(docs) > listPageSize {
			return nil, fmt.Errorf("more than %d areas: refusing to change them", listPageSize)
		}
		list = make([]areas.Area, 0, len(docs))
		writes := make([]firestorerest.Write, 0, len(docs))
		for _, d := range docs {
			a, err := toArea(d)
			if err != nil {
				return nil, err
			}
			a.Alerts, a.DailyEmailUnread = changes, false
			list = append(list, a)
			writes = append(writes, firestorerest.Write{
				"update": map[string]any{
					"name":   s.client.Name(UsersCollection, userID, AreasCollection, a.ID),
					"fields": map[string]value{alertsField: alertsValue(changes)},
				},
				"updateMask":      map[string]any{"fieldPaths": []string{alertsField}},
				"currentDocument": map[string]any{"exists": true},
			})
		}
		return writes, nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// SetDefaultElevation sets the area's defaultElevationFeet, or removes the field for nil. The area must
// exist, so a missing one is ErrNotFound.
func (s *Store) SetDefaultElevation(ctx context.Context, userID, areaID string, feet *float64) (areas.Area, error) {
	if err := checkIDs(userID, areaID); err != nil {
		return areas.Area{}, err
	}
	if feet == nil {
		return s.patch(ctx, userID, areaID, map[string]value{}, "defaultElevationFeet")
	}
	return s.patch(ctx, userID, areaID, map[string]value{"defaultElevationFeet": doubleValue(*feet)})
}

// patch sets only the fields given on an existing area, removes the ones named in remove, and returns the
// whole area. Firestore removes a field that is in the mask but not in the body.
func (s *Store) patch(ctx context.Context, userID, areaID string, set map[string]value, remove ...string) (areas.Area, error) {
	query := url.Values{"currentDocument.exists": {"true"}}
	for field := range set {
		query.Add("updateMask.fieldPaths", field)
	}
	for _, field := range remove {
		query.Add("updateMask.fieldPaths", field)
	}
	status, body, err := s.client.Do(ctx, http.MethodPatch,
		s.client.URL(UsersCollection, userID, AreasCollection, areaID)+"?"+query.Encode(),
		map[string]any{"fields": set})
	if err != nil {
		return areas.Area{}, err
	}
	if status == http.StatusNotFound {
		return areas.Area{}, areas.ErrNotFound
	}
	if status != http.StatusOK {
		return areas.Area{}, &firestorerest.StatusError{Status: status}
	}
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return areas.Area{}, fmt.Errorf("firestore update answer is not JSON: %w", err)
	}
	return toArea(d)
}

// Delete removes the area and its model notes in one transaction, so both go or neither does. A note added
// meanwhile writes the area's document too, so one of the two is tried again. The area must exist, so a missing
// one is ErrNotFound.
func (s *Store) Delete(ctx context.Context, userID, areaID string) error {
	if err := checkIDs(userID, areaID); err != nil {
		return err
	}
	area := []string{UsersCollection, userID, AreasCollection, areaID}
	return s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		exists, err := s.client.ExistsIn(ctx, tx, area...)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, areas.ErrNotFound
		}
		notes, err := s.client.IDsIn(ctx, tx, notesDeleteMax+1, NotesCollection, area...)
		if err != nil {
			return nil, err
		}
		if len(notes) > notesDeleteMax {
			return nil, fmt.Errorf("more than %d model notes: refusing to delete the area", notesDeleteMax)
		}
		name := s.client.Name(area...)
		writes := []firestorerest.Write{{"delete": name}}
		for _, id := range notes {
			writes = append(writes, firestorerest.Write{"delete": name + "/" + NotesCollection + "/" + id})
		}
		return writes, nil
	})
}
