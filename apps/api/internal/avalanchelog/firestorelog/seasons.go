package firestorelog

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"medi/internal/avalanchelog"
	"medi/internal/firestorerest"
)

const (
	// SeasonCollection holds one document per source and season, such as avalancheSeasons/caic_2026: every
	// avalanche and field report in it, as one compressed list (ADR-0338, ADR-0970).
	SeasonCollection = "avalancheSeasons"

	// maxSeasonBytes is the largest list. As base64 it still fits in one answer of
	// firestorerest.MaxBodyBytes, and in one document. That is about 19,000 reports of one avalanche; a season has a
	// few thousand.
	maxSeasonBytes = 700_000
	// maxSeason caps the reports IndexSeason reads.
	maxSeason = 30_000
)

// packed is a report in a season's list. The names are short because the list has thousands.
type packed struct {
	ID         string            `json:"i"`
	Day        string            `json:"d"`
	Latitude   float64           `json:"y"`
	Longitude  float64           `json:"x"`
	Avalanches []packedAvalanche `json:"a,omitempty"`
	ReportID   string            `json:"r,omitempty"`
	// Instability and Signs are the report's, each sign as its code and its strength.
	Instability []string    `json:"u,omitempty"`
	Signs       [][2]string `json:"g,omitempty"`
}

type packedAvalanche struct {
	Size       *float64 `json:"s,omitempty"`
	Trigger    string   `json:"t"`
	Type       string   `json:"k,omitempty"`
	Problem    string   `json:"p,omitempty"`
	Aspects    []string `json:"n,omitempty"`
	Elevations []string `json:"e,omitempty"`
}

// pack compresses a list, newest first. One over limit bytes loses its oldest reports, and is then not whole.
func pack(entries []avalanchelog.SeasonEntry, limit int) (data []byte, whole bool, err error) {
	slices.SortFunc(entries, func(a, b avalanchelog.SeasonEntry) int {
		return cmp.Or(strings.Compare(b.ObservedOn, a.ObservedOn), strings.Compare(a.SourceID, b.SourceID))
	})
	list := make([]packed, len(entries))
	for i, e := range entries {
		list[i] = packed{ID: e.SourceID, Day: e.ObservedOn, Latitude: e.Latitude, Longitude: e.Longitude,
			ReportID: e.ReportID, Instability: e.Instability}
		for _, sign := range e.Signs {
			list[i].Signs = append(list[i].Signs, [2]string{sign.Code, sign.Strength})
		}
		for _, a := range e.Avalanches {
			list[i].Avalanches = append(list[i].Avalanches, packedAvalanche{Size: a.DestructiveSize, Trigger: a.Trigger, Type: a.Type,
				Problem: a.Problem, Aspects: a.Aspects, Elevations: a.Elevations})
		}
	}
	for whole = true; ; whole = false {
		var out bytes.Buffer
		zip := gzip.NewWriter(&out)
		if err := errors.Join(json.NewEncoder(zip).Encode(list), zip.Close()); err != nil {
			return nil, false, err
		}
		if out.Len() <= limit {
			return out.Bytes(), whole, nil
		}
		list = list[:len(list)*9/10]
	}
}

func unpack(data []byte) ([]avalanchelog.SeasonEntry, error) {
	zip, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zip)
	if err != nil {
		return nil, err
	}
	var list []packed
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make([]avalanchelog.SeasonEntry, len(list))
	for i, p := range list {
		out[i] = avalanchelog.SeasonEntry{SourceID: p.ID, ObservedOn: p.Day, Latitude: p.Latitude, Longitude: p.Longitude,
			ReportID: p.ReportID, Instability: append([]string{}, p.Instability...)}
		for _, sign := range p.Signs {
			out[i].Signs = append(out[i].Signs, avalanchelog.Sign{Code: sign[0], Strength: sign[1]})
		}
		for _, a := range p.Avalanches {
			out[i].Avalanches = append(out[i].Avalanches, avalanchelog.Avalanche{DestructiveSize: a.Size, Trigger: a.Trigger, Type: a.Type,
				Problem: a.Problem, Aspects: append([]string{}, a.Aspects...), Elevations: append([]string{}, a.Elevations...)})
		}
	}
	return out, nil
}

func seasonID(source string, season int) string { return source + "_" + strconv.Itoa(season) }

// Season reads one document.
func (s *Store) Season(ctx context.Context, source string, season int, access avalanchelog.Access) ([]avalanchelog.SeasonEntry, bool, error) {
	if !access.Allows(source) {
		return nil, true, nil
	}
	return s.season(ctx, source, season, "")
}

func (s *Store) season(ctx context.Context, source string, season int, transaction string) ([]avalanchelog.SeasonEntry, bool, error) {
	d, err := s.one(ctx, s.client.Name(SeasonCollection, seasonID(source, season)), transaction)
	if err != nil || d == nil {
		return nil, true, err
	}
	entries, err := unpack(d.Fields["data"].BytesValue)
	if err != nil {
		return nil, false, fmt.Errorf("firestore avalanche season can't be read: %w", err)
	}
	return entries, !d.Fields["cut"].yes(), nil
}

func (s *Store) seasonWrite(source string, season int, entries []avalanchelog.SeasonEntry, whole bool) (firestorerest.Write, error) {
	data, fits, err := pack(entries, maxSeasonBytes)
	if err != nil {
		return nil, err
	}
	cut := !whole || !fits
	return firestorerest.Write{"update": map[string]any{"name": s.client.Name(SeasonCollection, seasonID(source, season)),
		"fields": fields{"data": {BytesValue: data}, "cut": {BooleanValue: &cut}}}}, nil
}

// IndexSeason reads the season's reports without their texts and replaces its document.
func (s *Store) IndexSeason(ctx context.Context, source string, season int) (int, error) {
	from, to := avalanchelog.SeasonDays(season)
	read := 0
	var entries []avalanchelog.SeasonEntry
	whole, err := s.query(ctx, rangeQuery{field: "sourceDay", from: sourceDay(source, from), to: sourceDay(source, to), page: marksPage, limit: maxSeason,
		only: []string{"source", "sourceDay", "sourceId", "observedOn", "latitude", "longitude", "avalanches", "reportId", "instability", "signs", "removedAt"}},
		func(d document) error {
			read++
			r, err := d.report()
			if entry, ok := r.Entry(); ok && err == nil {
				entries = append(entries, entry)
			}
			return err
		})
	if err != nil {
		return read, err
	}
	// No document rather than an empty one, so that making lists after all reports were deleted leaves nothing.
	write := firestorerest.Write{"delete": s.client.Name(SeasonCollection, seasonID(source, season))}
	if len(entries) > 0 || !whole {
		if write, err = s.seasonWrite(source, season, entries, whole); err != nil {
			return read, err
		}
	}
	return read, s.commit(ctx, []firestorerest.Write{write})
}

// Details reads the link, the text and two facts of each report.
func (s *Store) Details(ctx context.Context, source string, sourceIDs []string, access avalanchelog.Access) (map[string]avalanchelog.Detail, error) {
	out := map[string]avalanchelog.Detail{}
	if !access.Allows(source) {
		return out, nil
	}
	docs, err := s.lookup(ctx, source, sourceIDs, []string{"sourceId", "url", "text", "approximateLocation", "sawAvalanche", "removedAt"})
	for _, d := range docs {
		if d.Fields["removedAt"].TimestampValue == nil {
			out[d.Fields["sourceId"].text()] = avalanchelog.Detail{URL: d.Fields["url"].text(), Text: d.Fields["text"].text(),
				ApproximateLocation: d.Fields["approximateLocation"].yes(), SawAvalanche: d.Fields["sawAvalanche"].yes()}
		}
	}
	return out, err
}

// seasonChange is what a save or a removal changes in one season's list.
type seasonChange struct {
	gone map[string]bool
	put  []avalanchelog.SeasonEntry
}

// updateSeasons takes a source's reports with these IDs out of the lists they are in, and puts in the ones
// given. It runs before the reports themselves are written: when it or that write fails, the reports aren't
// stored as they should be, so the next collection sees them as changed and does both again. A report can move
// to another season when its day is corrected, so the stored days are read first.
func (s *Store) updateSeasons(ctx context.Context, source string, sourceIDs []string, reports map[string]avalanchelog.Report) error {
	stored, err := s.lookup(ctx, source, sourceIDs, []string{"sourceId", "observedOn"})
	if err != nil {
		return err
	}
	changes := map[int]*seasonChange{}
	in := func(day, sourceID string) *seasonChange {
		season := avalanchelog.SeasonOf(day)
		if changes[season] == nil {
			changes[season] = &seasonChange{gone: map[string]bool{}}
		}
		changes[season].gone[sourceID] = true
		return changes[season]
	}
	for _, d := range stored {
		in(d.Fields["observedOn"].text(), d.Fields["sourceId"].text())
	}
	for id, r := range reports {
		if entry, ok := r.Entry(); ok {
			c := in(r.ObservedOn, id)
			c.put = append(c.put, entry)
		}
	}
	for _, season := range slices.Sorted(maps.Keys(changes)) {
		if err := s.updateSeason(ctx, source, season, changes[season]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) updateSeason(ctx context.Context, source string, season int, change *seasonChange) error {
	return s.client.RunInTransaction(ctx, func(tx firestorerest.Tx) ([]firestorerest.Write, error) {
		entries, whole, err := s.season(ctx, source, season, tx.ID)
		if err != nil {
			return nil, err
		}
		before := len(entries)
		entries = slices.DeleteFunc(entries, func(e avalanchelog.SeasonEntry) bool { return change.gone[e.SourceID] })
		if len(entries) == before && len(change.put) == 0 {
			return nil, nil
		}
		write, err := s.seasonWrite(source, season, append(entries, change.put...), whole)
		return []firestorerest.Write{write}, err
	})
}

// one reads a document with POST (batchGet), in a transaction when one is given: the emulator never answers a
// GET with a transaction in its URL (ADR-0069). It is nil when there is none.
func (s *Store) one(ctx context.Context, name, transaction string) (*document, error) {
	request := map[string]any{"documents": []string{name}}
	if transaction != "" {
		request["transaction"] = transaction
	}
	entries, err := s.batchGet(ctx, request)
	if err != nil {
		var status *firestorerest.StatusError
		if transaction != "" && errors.As(err, &status) && firestorerest.Contention(status.Status) {
			err = firestorerest.ErrContention
		}
		return nil, err
	}
	for _, e := range entries {
		if e.Found != nil || e.Missing != "" {
			return e.Found, nil
		}
	}
	return nil, errors.New("firestore batchGet did not answer for the document")
}

// lookup reads some fields of a source's reports by their document IDs, lookupBatch at a time, or fewer when
// an answer is over firestorerest.MaxBodyBytes. A report that isn't stored has no document.
func (s *Store) lookup(ctx context.Context, source string, sourceIDs, only []string) ([]document, error) {
	var names []string
	// Firestore answers once for an ID that is asked twice.
	for _, sourceID := range slices.Compact(slices.Sorted(slices.Values(sourceIDs))) {
		id, err := documentID(source, sourceID)
		if err != nil {
			return nil, err
		}
		names = append(names, s.client.Name(ReportCollection, id))
	}
	var out []document
	for n := lookupBatch; len(names) > 0; {
		n = min(n, len(names))
		entries, err := s.batchGet(ctx, map[string]any{"documents": names[:n], "mask": map[string]any{"fieldPaths": only}})
		if errors.Is(err, firestorerest.ErrTooLarge) && n > 1 {
			n /= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		answered := 0
		for _, e := range entries {
			if e.Found != nil {
				out = append(out, *e.Found)
			}
			if e.Found != nil || e.Missing != "" {
				answered++
			}
		}
		// Taking an unanswered report for a missing one would look like a report nobody has stored.
		if answered < n {
			return nil, errors.New("firestore batchGet did not answer for every report")
		}
		names = names[n:]
	}
	return out, nil
}

// got is one entry of a batchGet answer.
type got struct {
	Found   *document `json:"found"`
	Missing string    `json:"missing"`
}

func (s *Store) batchGet(ctx context.Context, request map[string]any) ([]got, error) {
	status, body, err := s.client.Do(ctx, http.MethodPost, s.client.ActionURL("batchGet"), request)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, &firestorerest.StatusError{Status: status}
	}
	var entries []got
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore batchGet answer is not JSON")
	}
	return entries, nil
}
