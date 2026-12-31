// Package avalanchelog keeps the avalanches and field reports Medi has collected, in one record whatever
// the source (MEDI-690, ADR-0271). It owns the record, the rules for collecting and the ports: a Store
// (firestoreavalanches in production) and one Collector a source (avcanlog for Avalanche Canada). It
// imports none of Medi's packages.
package avalanchelog

import (
	"context"
	"errors"
	"time"
)

// Trigger is what set an avalanche off.
type Trigger string

// The triggers, for every source.
const (
	TriggerNatural   Trigger = "natural"
	TriggerPerson    Trigger = "person"
	TriggerExplosive Trigger = "explosive"
	TriggerOther     Trigger = "other"
	TriggerUnknown   Trigger = "unknown"
)

// Band is where on the mountain an avalanche started. Empty when the source doesn't say, or names more
// than one.
type Band string

// The elevation bands, against treeline.
const (
	BandBelow Band = "below"
	BandNear  Band = "near"
	BandAbove Band = "above"
)

// Aspects are the compass points an avalanche's Aspects may hold, clockwise from north.
var Aspects = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}

// Source is where records come from.
type Source struct {
	// ID is Medi's short name for it, such as "avcan". Every record carries it.
	ID   string
	Name string
	// URL is the page to credit.
	URL string
}

// Report is one stored record: what one person or center reported, with each avalanche it saw. A
// report that saw none is kept with an empty list. It never holds who posted it, or a photo. The JSON
// names are the stored field names.
type Report struct {
	Source   string `json:"source"`
	SourceID string `json:"sourceId"`
	// URL links to the original, or to the source's public page when one report has no known address.
	URL string `json:"url"`
	// Date is the day of the observation, YYYY-MM-DD.
	Date string `json:"date"`
	// SubmittedAt is when it was posted; zero when the source doesn't say.
	SubmittedAt time.Time `json:"submittedAt,omitzero"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	// Title, Region and Text are a stranger's plain text, never HTML.
	Title  string `json:"title"`
	Region string `json:"region"`
	Text   string `json:"text"`
	// Activities and Instability are the source's own codes.
	Activities   []string `json:"activities"`
	Instability  []string `json:"instability"`
	SawAvalanche bool     `json:"sawAvalanche"`
	// Caught and Killed count people over all the report's avalanches; nil when the source doesn't say.
	Caught     *int        `json:"caught,omitempty"`
	Killed     *int        `json:"killed,omitempty"`
	Avalanches []Avalanche `json:"avalanches"`
	// RemovedAt is when a collection found that the source no longer lists the report. A removed report
	// stays stored but is in no answer, count or summary.
	RemovedAt time.Time `json:"removedAt,omitzero"`
}

// Avalanche is one avalanche in a report, in Medi's codes. Empty and zero mean the source didn't say.
type Avalanche struct {
	// Size is the destructive size, 1 to 5, such as 2.5.
	Size float64 `json:"size,omitzero"`
	// RelativeSize is the size against the path, such as "R2". Avalanche Canada never gives one.
	RelativeSize string  `json:"relativeSize,omitempty"`
	Trigger      Trigger `json:"trigger"`
	// Type is slab, loose, cornice or glide.
	Type string `json:"type,omitempty"`
	// Aspects are compass points from Aspects, in the source's order.
	Aspects []string `json:"aspects"`
	Band    Band     `json:"band,omitempty"`
	// Problem is a code such as storm_slab.
	Problem string `json:"problem,omitempty"`
	// Given holds the source's own codes, which GET /avalanche/reports still answers with.
	Given Given `json:"given"`
}

// Given is an avalanche in the source's own codes, as text.
type Given struct {
	Size    string `json:"size,omitempty"`
	Aspect  string `json:"aspect,omitempty"`
	Band    string `json:"band,omitempty"`
	Trigger string `json:"trigger,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// State is how far collecting one source has got. It is stored, so a restart keeps it.
type State struct {
	// CollectedAt is when the last collection that worked started; zero when none has.
	CollectedAt time.Time `json:"collectedAt,omitzero"`
	// TriedAt is when the last collection started, whether or not it worked.
	TriedAt time.Time `json:"triedAt,omitzero"`
	// LeaseUntil is when the run now collecting gives up its turn; zero when none is.
	LeaseUntil time.Time `json:"leaseUntil,omitzero"`
	// BackfilledTo is the oldest day fetched so far, YYYY-MM-DD; empty before the first older month.
	BackfilledTo string `json:"backfilledTo,omitempty"`
	// GapFrom and GapTo are the days, YYYY-MM-DD, still to fetch between two collections more than MaxDays
	// apart. Both are empty when there are none. GapTo moves back to GapFrom as they are fetched.
	GapFrom string `json:"gapFrom,omitempty"`
	GapTo   string `json:"gapTo,omitempty"`
	// Revision goes up when the last MaxDays may have changed, so a copy in memory knows it is old.
	Revision int `json:"revision"`
}

// Store keeps the records and each source's State.
type Store interface {
	// State returns the source's state, zero when it has none.
	State(ctx context.Context, source string) (State, error)
	// Claim gives the caller the source's turn to collect when due says so for the stored state. In one
	// step no other caller can split, it stores the state with TriedAt set to now and LeaseUntil to until.
	// It returns the state as stored after the call and whether the caller has the turn.
	Claim(ctx context.Context, source string, now, until time.Time, due func(State) bool) (State, bool, error)
	// SaveState replaces the source's state. Only the caller that holds the turn may call it.
	SaveState(ctx context.Context, source string, state State) error
	// Reports returns the source's reports dated from one day to another, both included, newest day
	// first, the removed ones too.
	Reports(ctx context.Context, source, from, to string) ([]Report, error)
	// Put stores each report under its source and source id, replacing the whole record.
	Put(ctx context.Context, reports []Report) error
}

// Collection is one answer from a source.
type Collection struct {
	Reports []Report
	// Unreadable is how many items in the answer could not be made into a report.
	Unreadable int
}

// Collector fetches one source and maps its codes to Medi's.
type Collector interface {
	Source() Source
	// Collect fetches the reports from one day to another, both included and at most MonthDays. An
	// empty to means everything up to now.
	Collect(ctx context.Context, from, to string) (Collection, error)
}

// Errors for a point or a span the caller can't ask for.
var (
	ErrInvalidLatitude  = errors.New("invalid latitude: must be between -90 and 90")
	ErrInvalidLongitude = errors.New("invalid longitude: must be between -180 and 180")
)
