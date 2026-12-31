// Package firestorehistory is the Firestore adapter for avalanchehistory's stores (MEDI-674, ADR-0246). Each
// record is the document avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}; the feature
// doc (docs/features/avalanche-history.md) lists its fields.
//
// Each day's zone map is one document per tile of one degree, avalancheZoneTiles/{country}_{south}_{west}_{day}
// (MEDI-683, ADR-0290): country, day and zones, the tile's outlines as JSON text, because Firestore has no
// lists inside lists.
//
// Those documents are only ever created, never replaced, and never expire. avalancheBackfills/{name} says
// how far a backfill has come, Canada's (CA) or one US center's (US_CAIC), and is replaced as it goes on
// (MEDI-680, ADR-0286; MEDI-679, ADR-0320). firestore.rules deny every client.
package firestorehistory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/firestorerest"
)

// Collection holds one document per zone, valid day and issue.
const Collection = "avalancheForecasts"

// TilesCollection holds one document per zone map tile and day.
const TilesCollection = "avalancheZoneTiles"

const (
	// pageDocuments is how many documents one query of ZoneDays and Tiles returns. A record is about 15 KB of
	// Firestore's JSON at most, and the largest tile recorded 31 KB, so a page stays under
	// firestorerest.MaxBodyBytes.
	pageDocuments = 25
	// tilesPerCommit is how many tiles one write holds.
	tilesPerCommit = 100
)

// BackfillCollection holds one document per backfill, such as CA or US_CAIC.
const BackfillCollection = "avalancheBackfills"

// Store keeps the records in Firestore.
type Store struct {
	client *firestorerest.Client
	now    func() time.Time
}

var _ avalanchehistory.USBackfillStore = (*Store)(nil)

// New returns a Store over a Firestore client. now stamps each write.
func New(client *firestorerest.Client, now func() time.Time) *Store {
	return &Store{client: client, now: now}
}

// Stored returns which of the record IDs have a document.
func (s *Store) Stored(ctx context.Context, ids []string) (map[string]bool, error) {
	return s.exist(ctx, Collection, ids, "validDay")
}

// StoredTiles returns which of the tile IDs have a document.
func (s *Store) StoredTiles(ctx context.Context, ids []string) (map[string]bool, error) {
	return s.exist(ctx, TilesCollection, ids, "day")
}

func (s *Store) exist(ctx context.Context, collection string, ids []string, field string) (map[string]bool, error) {
	docs, err := s.client.GetDocuments(ctx, collection, ids, field)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(docs))
	for id := range docs {
		out[id] = true
	}
	return out, nil
}

// Create makes the record's document, or returns false when there is one.
func (s *Store) Create(ctx context.Context, r avalanchehistory.Record) (bool, error) {
	target := s.client.URL(Collection) + "?" + url.Values{"documentId": {r.ID()}}.Encode()
	status, answer, err := s.client.Do(ctx, http.MethodPost, target, s.document(r))
	switch {
	case err != nil:
		return false, err
	case status == http.StatusOK:
		return true, nil
	case status == http.StatusConflict && alreadyExists(answer):
		return false, nil
	default:
		return false, &firestorerest.StatusError{Status: status}
	}
}

// CreateTiles stores the tiles, tilesPerCommit at a time. A commit that names one that exists stores nothing.
func (s *Store) CreateTiles(ctx context.Context, tiles []avalanchehistory.MapTile) error {
	for batch := range slices.Chunk(tiles, tilesPerCommit) {
		writes := make([]firestorerest.Write, len(batch))
		for i, tile := range batch {
			zones, err := json.Marshal(tile.Zones)
			if err != nil {
				return fmt.Errorf("encode the zone map tile %s: %w", tile.ID(), err)
			}
			writes[i] = firestorerest.Write{
				"update": value{"name": s.client.Name(TilesCollection, tile.ID()), "fields": value{
					"country": text(tile.Country), "day": text(tile.Day), "zones": text(string(zones)), "recordedAt": timestamp(s.now())}},
				"currentDocument": value{"exists": false},
			}
		}
		status, _, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("commit"), value{"writes": writes})
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return &firestorerest.StatusError{Status: status}
		}
	}
	return nil
}

// Progress returns how far a backfill has come, or a zero Progress when it has not begun.
func (s *Store) Progress(ctx context.Context, name string) (avalanchehistory.Progress, error) {
	var p avalanchehistory.Progress
	docs, err := s.client.GetDocuments(ctx, BackfillCollection, []string{name}, "nextDay", "lastDay", "unreadSince")
	if err != nil || len(docs) == 0 {
		return p, err
	}
	var fields map[string]struct {
		Text string `json:"stringValue"`
	}
	if err := json.Unmarshal(docs[name], &fields); err != nil {
		return p, fmt.Errorf("firestorehistory: %s/%s could not be read", BackfillCollection, name)
	}
	var nextErr, lastErr, unreadErr error
	p.NextDay, nextErr = time.Parse(time.DateOnly, fields["nextDay"].Text)
	p.LastDay, lastErr = time.Parse(time.DateOnly, fields["lastDay"].Text)
	if since := fields["unreadSince"].Text; since != "" {
		p.UnreadSince, unreadErr = time.Parse(time.DateOnly, since)
	}
	if err := errors.Join(nextErr, lastErr, unreadErr); err != nil {
		return avalanchehistory.Progress{}, fmt.Errorf("firestorehistory: %s/%s has a bad day: %w", BackfillCollection, name, err)
	}
	return p, nil
}

// SaveProgress writes how far a backfill has come, replacing what was there.
func (s *Store) SaveProgress(ctx context.Context, name string, p avalanchehistory.Progress) error {
	fields := value{
		"nextDay":   text(p.NextDay.Format(time.DateOnly)),
		"lastDay":   text(p.LastDay.Format(time.DateOnly)),
		"updatedAt": timestamp(s.now()),
	}
	if !p.UnreadSince.IsZero() {
		fields["unreadSince"] = text(p.UnreadSince.Format(time.DateOnly))
	}
	status, _, err := s.client.Do(ctx, http.MethodPatch, s.client.URL(BackfillCollection, name), value{"fields": fields})
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &firestorerest.StatusError{Status: status}
	}
	return nil
}

// Tiles returns the tiles that hold a point, from one day to another, both included, oldest first.
func (s *Store) Tiles(ctx context.Context, country string, latitude, longitude float64, from, to string) ([]avalanchehistory.MapTile, error) {
	docs, err := s.client.Range(ctx, TilesCollection, avalanchehistory.TileID(country, latitude, longitude, from),
		avalanchehistory.TileID(country, latitude, longitude, to), pageDocuments, "day", "zones")
	if err != nil {
		return nil, err
	}
	out := make([]avalanchehistory.MapTile, len(docs))
	for i, doc := range docs {
		var f struct{ Day, Zones stored }
		if json.Unmarshal(doc.Fields, &f) != nil || f.Day.Text == "" || json.Unmarshal([]byte(f.Zones.Text), &out[i].Zones) != nil {
			return nil, fmt.Errorf("firestorehistory: the zone map tile %s could not be read", doc.ID)
		}
		out[i].Country, out[i].Day = country, f.Day.Text
		out[i].South, out[i].West = int(math.Floor(latitude)), int(math.Floor(longitude))
	}
	return out, nil
}

// ZoneDays returns every record of one zone with a valid day from one day to another, both included, by day
// and then issue time.
func (s *Store) ZoneDays(ctx context.Context, country, centerID, zoneID, from, to string) ([]avalanchehistory.Record, error) {
	prefix := country + "_" + centerID + "_" + zoneID + "_"
	// "~" sorts after every issue time.
	docs, err := s.client.Range(ctx, Collection, prefix+from, prefix+to+"_~", pageDocuments)
	if err != nil {
		return nil, err
	}
	out := make([]avalanchehistory.Record, len(docs))
	for i, doc := range docs {
		var f map[string]stored
		if err := json.Unmarshal(doc.Fields, &f); err != nil {
			return nil, fmt.Errorf("firestorehistory: the record %s could not be read", doc.ID)
		}
		out[i] = recordOf(f)
		if out[i].ID() != doc.ID {
			return nil, fmt.Errorf("firestorehistory: the record %s does not match its ID", doc.ID)
		}
	}
	return out, nil
}

// stored is one Firestore value as document writes it. A field that is absent or null reads as zero.
type stored struct {
	Text    string    `json:"stringValue"`
	Integer int       `json:"integerValue,string"`
	Boolean bool      `json:"booleanValue"`
	Time    time.Time `json:"timestampValue"`
	Map     struct {
		Fields map[string]stored `json:"fields"`
	} `json:"mapValue"`
	Array struct {
		Values []stored `json:"values"`
	} `json:"arrayValue"`
}

func each[T any](v stored, decode func(stored) T) []T {
	var out []T
	for _, item := range v.Array.Values {
		out = append(out, decode(item))
	}
	return out
}

// recordOf reads what document wrote.
func recordOf(f map[string]stored) avalanchehistory.Record {
	words := func(v stored) string { return v.Text }
	bandOf := func(v stored) avalanchehistory.Band {
		return avalanchehistory.Band{Level: v.Map.Fields["level"].Integer, Given: v.Map.Fields["given"].Text}
	}
	return avalanchehistory.Record{
		ProblemsSkipped: f["problemsSkipped"].Boolean,
		Country:         f["country"].Text, CenterID: f["centerId"].Text, CenterName: f["centerName"].Text,
		ZoneID: f["zoneId"].Text, ZoneName: f["zoneName"].Text, ProductID: f["productId"].Text,
		ValidDay: f["validDay"].Text, TimeZone: f["timeZone"].Text,
		IssuedAt: f["issuedAt"].Time, ValidFrom: f["validFrom"].Time, ValidUntil: f["validUntil"].Time,
		SourceURL: f["sourceUrl"].Text, BottomLine: f["bottomLine"].Text,
		Danger: each(f["danger"], func(v stored) avalanchehistory.DangerDay {
			d := v.Map.Fields
			return avalanchehistory.DangerDay{Date: d["date"].Text, Overall: d["overall"].Integer,
				Upper: bandOf(d["upper"]), Middle: bandOf(d["middle"]), Lower: bandOf(d["lower"])}
		}),
		Problems: each(f["problems"], func(v stored) avalanchehistory.Problem {
			p := v.Map.Fields
			return avalanchehistory.Problem{Type: p["type"].Text, Name: p["name"].Text, Rank: p["rank"].Integer,
				Likelihood: p["likelihood"].Text, Sizes: each(p["sizes"], words), Locations: each(p["locations"], words)}
		}),
	}
}

// alreadyExists tells a 409 for a document that exists from one for contention (ABORTED), where nothing
// was stored.
func alreadyExists(answer []byte) bool {
	var body struct {
		Error struct {
			Status string `json:"status"`
		} `json:"error"`
	}
	return json.Unmarshal(answer, &body) == nil && body.Error.Status == "ALREADY_EXISTS"
}

type value = map[string]any

func text(s string) value { return value{"stringValue": s} }
func integer(n int) value { return value{"integerValue": strconv.Itoa(n)} }

// timestamp is null for a time the source didn't give.
func timestamp(t time.Time) value {
	if t.IsZero() {
		return value{"nullValue": nil}
	}
	return value{"timestampValue": t.UTC().Format(time.RFC3339Nano)}
}

func fields(f map[string]any) value { return value{"mapValue": value{"fields": f}} }

func list[T any](items []T, encode func(T) value) value {
	values := make([]value, len(items))
	for i, item := range items {
		values[i] = encode(item)
	}
	return value{"arrayValue": value{"values": values}}
}

func band(b avalanchehistory.Band) value {
	return fields(value{"level": integer(b.Level), "given": text(b.Given)})
}

// document is the record in Firestore's JSON shape.
func (s *Store) document(r avalanchehistory.Record) value {
	document := value{
		"country":    text(r.Country),
		"centerId":   text(r.CenterID),
		"centerName": text(r.CenterName),
		"zoneId":     text(r.ZoneID),
		"zoneName":   text(r.ZoneName),
		"productId":  text(r.ProductID),
		"validDay":   text(r.ValidDay),
		"timeZone":   text(r.TimeZone),
		"issuedAt":   timestamp(r.IssuedAt),
		"validFrom":  timestamp(r.ValidFrom),
		"validUntil": timestamp(r.ValidUntil),
		"sourceUrl":  text(r.SourceURL),
		"danger": list(r.Danger, func(d avalanchehistory.DangerDay) value {
			return fields(value{"date": text(d.Date), "overall": integer(d.Overall),
				"upper": band(d.Upper), "middle": band(d.Middle), "lower": band(d.Lower)})
		}),
		"problems": list(r.Problems, func(p avalanchehistory.Problem) value {
			return fields(value{"type": text(p.Type), "name": text(p.Name), "rank": integer(p.Rank),
				"likelihood": text(p.Likelihood), "sizes": list(p.Sizes, text), "locations": list(p.Locations, text)})
		}),
		"bottomLine": text(r.BottomLine),
		"recordedAt": timestamp(s.now()),
	}
	if r.ProblemsSkipped {
		document["problemsSkipped"] = value{"booleanValue": true}
	}
	return value{"fields": document}
}
