package firestorelog

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"medi/internal/avalanchelog"
)

// value is one value in Firestore's JSON shape.
type value struct {
	StringValue    *string    `json:"stringValue,omitempty"`
	BytesValue     []byte     `json:"bytesValue,omitempty"`
	DoubleValue    *float64   `json:"doubleValue,omitempty"`
	IntegerValue   *string    `json:"integerValue,omitempty"`
	BooleanValue   *bool      `json:"booleanValue,omitempty"`
	TimestampValue *string    `json:"timestampValue,omitempty"`
	ArrayValue     *listValue `json:"arrayValue,omitempty"`
	MapValue       *mapValue  `json:"mapValue,omitempty"`
}

type listValue struct {
	Values []value `json:"values,omitempty"`
}

type mapValue struct {
	Fields map[string]value `json:"fields"`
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

func listOf[T any](items []T, encode func(T) value) value {
	values := make([]value, len(items))
	for i, item := range items {
		values[i] = encode(item)
	}
	return value{ArrayValue: &listValue{Values: values}}
}

// fields collects a document's values. A value the source didn't give has no field.
type fields map[string]value

func (f fields) text(name, s string)           { f[name] = stringValue(s) }
func (f fields) texts(name string, s []string) { f[name] = listOf(s, stringValue) }
func (f fields) double(name string, n *float64) {
	if n != nil {
		f[name] = value{DoubleValue: n}
	}
}
func (f fields) count(name string, n *int) {
	if n != nil {
		s := strconv.Itoa(*n)
		f[name] = value{IntegerValue: &s}
	}
}

// number leaves a zero out.
func (f fields) number(name string, n int) {
	if n != 0 {
		f.count(name, &n)
	}
}
func (f fields) time(name string, t time.Time) {
	if !t.IsZero() {
		f[name] = timestampValue(t)
	}
}

func reportFields(r avalanchelog.Report) fields {
	lat, lon := cell(r.Latitude, r.Longitude)
	f := fields{"sawAvalanche": {BooleanValue: &r.SawAvalanche}, "avalanches": listOf(r.Avalanches, avalancheValue)}
	f.text("source", r.Source)
	f.text("sourceId", r.SourceID)
	f.text("url", r.URL)
	f.text("observedOn", r.ObservedOn)
	f.text("sourceDay", sourceDay(r.Source, r.ObservedOn))
	f.text("cellDay", cellDay(r.Source == avalanchelog.CAIC, lat, lon, r.ObservedOn))
	f.time("postedAt", r.PostedAt)
	f.double("latitude", &r.Latitude)
	f.double("longitude", &r.Longitude)
	f.text("title", r.Title)
	f.text("region", r.Region)
	f.text("text", r.Text)
	f.texts("activities", r.Activities)
	f.texts("instability", r.Instability)
	f.count("caught", r.Caught)
	f.count("killed", r.Killed)
	if r.Incident {
		f["incident"] = value{BooleanValue: &r.Incident}
	}
	// The fields only some sources have. A missing one is empty.
	if r.ReportID != "" {
		f.text("reportId", r.ReportID)
	}
	if len(r.Signs) > 0 {
		f["signs"] = listOf(r.Signs, func(s avalanchelog.Sign) value {
			sign := fields{}
			sign.text("code", s.Code)
			sign.text("strength", s.Strength)
			return value{MapValue: &mapValue{Fields: sign}}
		})
	}
	if r.WeakLayers != "" {
		f.text("weakLayers", r.WeakLayers)
	}
	if r.ApproximateLocation {
		f["approximateLocation"] = value{BooleanValue: &r.ApproximateLocation}
	}
	f.text("hash", r.Hash())
	f.time("collectedAt", r.CollectedAt)
	f.time("removedAt", r.RemovedAt)
	return f
}

func avalancheValue(a avalanchelog.Avalanche) value {
	given := fields{}
	given.text("size", a.Given.Size)
	given.text("aspect", a.Given.Aspect)
	given.text("elevation", a.Given.Elevation)
	given.text("trigger", a.Given.Trigger)
	given.text("problem", a.Given.Problem)
	f := fields{"given": {MapValue: &mapValue{Fields: given}}}
	f.double("destructiveSize", a.DestructiveSize)
	f.double("relativeSize", a.RelativeSize)
	f.text("trigger", a.Trigger)
	f.text("type", a.Type)
	f.text("problem", a.Problem)
	f.texts("aspects", a.Aspects)
	f.texts("elevations", a.Elevations)
	return value{MapValue: &mapValue{Fields: f}}
}

func stateFields(s avalanchelog.State) fields {
	f := fields{}
	f.time("collectedAt", s.CollectedAt)
	f.time("failedAt", s.FailedAt)
	f.text("backfilledTo", s.BackfilledTo)
	f.text("backfillVersion", s.BackfillVersion)
	f.text("gapFrom", s.GapFrom)
	f.text("gapTo", s.GapTo)
	f.number("gapPage", s.GapPage)
	f.time("gapSince", s.GapSince)
	f.time("gapEmptyAt", s.GapEmptyAt)
	f.number("backfillPage", s.BackfillPage)
	f.time("backfillEmptyAt", s.BackfillEmptyAt)
	f.time("backfillDoneAt", s.BackfillDoneAt)
	f.time("blockedAt", s.BlockedAt)
	f.number("indexedTo", s.IndexedTo)
	f.text("indexVersion", s.IndexVersion)
	if s.Writing {
		f["writing"] = value{BooleanValue: &s.Writing}
	}
	f.time("triedAt", s.TriedAt)
	f.number("tries", s.Tries)
	f.text("lease", s.Lease)
	f.time("leaseUntil", s.LeaseUntil)
	return f
}

func (v value) text() string {
	if v.StringValue == nil {
		return ""
	}
	return *v.StringValue
}

func (v value) texts() []string {
	out := []string{}
	for _, item := range v.list() {
		out = append(out, item.text())
	}
	return out
}

func (v value) list() []value {
	if v.ArrayValue == nil {
		return nil
	}
	return v.ArrayValue.Values
}

func (v value) object() map[string]value {
	if v.MapValue == nil {
		return nil
	}
	return v.MapValue.Fields
}

// double reads a number: Firestore gives a whole one written as a double back as either kind.
func (v value) double() *float64 {
	switch {
	case v.DoubleValue != nil:
		return v.DoubleValue
	case v.IntegerValue != nil:
		if n, err := strconv.ParseFloat(*v.IntegerValue, 64); err == nil {
			return &n
		}
	}
	return nil
}

func (v value) count() *int {
	if v.IntegerValue == nil {
		return nil
	}
	n, err := strconv.Atoi(*v.IntegerValue)
	if err != nil {
		return nil
	}
	return &n
}

func (v value) yes() bool { return v.BooleanValue != nil && *v.BooleanValue }

// number is zero for a missing value.
func (v value) number() int {
	if n := v.count(); n != nil {
		return *n
	}
	return 0
}

// time is zero for a missing value.
func (v value) time() (time.Time, error) {
	if v.TimestampValue == nil {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, *v.TimestampValue)
}

func (d document) report() (avalanchelog.Report, error) {
	f := d.Fields
	lat, lon := f["latitude"].double(), f["longitude"].double()
	posted, postedErr := f["postedAt"].time()
	collected, collectedErr := f["collectedAt"].time()
	removed, removedErr := f["removedAt"].time()
	if err := errors.Join(postedErr, collectedErr, removedErr); err != nil {
		return avalanchelog.Report{}, fmt.Errorf("firestore avalanche report has a bad time: %w", err)
	}
	if f["source"].text() == "" || f["sourceId"].text() == "" || f["observedOn"].text() == "" || lat == nil || lon == nil {
		return avalanchelog.Report{}, errors.New("firestore avalanche report is missing a field")
	}
	r := avalanchelog.Report{
		Source: f["source"].text(), SourceID: f["sourceId"].text(), URL: f["url"].text(), ObservedOn: f["observedOn"].text(),
		PostedAt: posted, Latitude: *lat, Longitude: *lon,
		Title: f["title"].text(), Region: f["region"].text(), Text: f["text"].text(),
		Activities: f["activities"].texts(), Instability: f["instability"].texts(),
		SawAvalanche: f["sawAvalanche"].yes(), Incident: f["incident"].yes(),
		Caught: f["caught"].count(), Killed: f["killed"].count(),
		ReportID: f["reportId"].text(), WeakLayers: f["weakLayers"].text(), ApproximateLocation: f["approximateLocation"].yes(),
		Avalanches:  []avalanchelog.Avalanche{},
		CollectedAt: collected, RemovedAt: removed,
	}
	for _, item := range f["signs"].list() {
		sign := item.object()
		r.Signs = append(r.Signs, avalanchelog.Sign{Code: sign["code"].text(), Strength: sign["strength"].text()})
	}
	for _, item := range f["avalanches"].list() {
		a := item.object()
		given := a["given"].object()
		r.Avalanches = append(r.Avalanches, avalanchelog.Avalanche{
			DestructiveSize: a["destructiveSize"].double(), RelativeSize: a["relativeSize"].double(),
			Trigger: a["trigger"].text(), Type: a["type"].text(), Problem: a["problem"].text(),
			Aspects: a["aspects"].texts(), Elevations: a["elevations"].texts(),
			Given: avalanchelog.Given{Size: given["size"].text(), Aspect: given["aspect"].text(),
				Elevation: given["elevation"].text(), Trigger: given["trigger"].text(), Problem: given["problem"].text()},
		})
	}
	return r, nil
}

func (d document) state() (avalanchelog.State, error) {
	f := d.Fields
	collected, collectedErr := f["collectedAt"].time()
	failed, failedErr := f["failedAt"].time()
	lease, leaseErr := f["leaseUntil"].time()
	gapSince, gapErr := f["gapSince"].time()
	gapEmpty, gapEmptyErr := f["gapEmptyAt"].time()
	empty, emptyErr := f["backfillEmptyAt"].time()
	done, doneErr := f["backfillDoneAt"].time()
	blocked, blockedErr := f["blockedAt"].time()
	tried, triedErr := f["triedAt"].time()
	if err := errors.Join(collectedErr, failedErr, leaseErr, gapErr, gapEmptyErr, emptyErr, doneErr, blockedErr, triedErr); err != nil {
		return avalanchelog.State{}, fmt.Errorf("firestore avalanche source has a bad time: %w", err)
	}
	return avalanchelog.State{CollectedAt: collected, FailedAt: failed, BackfilledTo: f["backfilledTo"].text(),
		BackfillVersion: f["backfillVersion"].text(), GapFrom: f["gapFrom"].text(), GapTo: f["gapTo"].text(),
		GapPage: f["gapPage"].number(), GapSince: gapSince, GapEmptyAt: gapEmpty,
		BackfillPage: f["backfillPage"].number(), BackfillEmptyAt: empty, BackfillDoneAt: done, BlockedAt: blocked,
		IndexedTo: f["indexedTo"].number(), IndexVersion: f["indexVersion"].text(), Writing: f["writing"].yes(),
		TriedAt: tried, Tries: f["tries"].number(), Lease: f["lease"].text(), LeaseUntil: lease}, nil
}
