// Package avalanchelog keeps the avalanches people reported, from every source, in one form (MEDI-690,
// ADR-0287). A Source reads one publisher's reports and turns its codes into the codes below; a Store
// keeps them; Service answers what happened near a point, and collects again when a read finds a source's
// last collection too old.
//
// A report never holds the poster's name or user ID, or a photo.
package avalanchelog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Source IDs.
const (
	// AvalancheCanada is Avalanche Canada's Mountain Information Network.
	AvalancheCanada = "avcan"
	// CAIC is the Colorado Avalanche Information Center. Only a reader whose Access says so gets its reports.
	CAIC = "caic"
)

// Access says which restricted sources a read may return. The zero value leaves CAIC out. Only the route
// that checked the account sets it (MEDI-691, ADR-0327).
type Access struct{ CAIC bool }

// Allows reports whether a read may return a source's reports and credit.
func (a Access) Allows(source string) bool { return source != CAIC || a.CAIC }

// What set an avalanche off.
const (
	TriggerNatural   = "natural"
	TriggerPerson    = "person"
	TriggerExplosive = "explosive"
	TriggerOther     = "other"
	TriggerUnknown   = "unknown"
)

// Elevation bands.
const (
	BelowTreeline = "belowTreeline"
	NearTreeline  = "nearTreeline"
	AboveTreeline = "aboveTreeline"
)

// Avalanche types.
const (
	TypeSlab    = "slab"
	TypeLoose   = "loose"
	TypeCornice = "cornice"
	TypeGlide   = "glide"
)

// Avalanche problems.
const (
	ProblemStormSlab          = "stormSlab"
	ProblemWindSlab           = "windSlab"
	ProblemPersistentSlab     = "persistentSlab"
	ProblemDeepPersistentSlab = "deepPersistentSlab"
	ProblemWetSlab            = "wetSlab"
	ProblemLooseDry           = "looseDry"
	ProblemLooseWet           = "looseWet"
	ProblemCornice            = "cornice"
	ProblemGlide              = "glide"
)

// Signs of instability. SignNone means the observer looked and saw neither of the others.
const (
	SignCracking   = "cracking"
	SignCollapsing = "collapsing"
	SignNone       = "none"
)

// Sign is a sign of instability in Medi's code.
type Sign struct {
	Code string
	// Strength is the source's own word for how strong it was, such as "Moderate"; empty when not given.
	Strength string
}

// Aspects are the compass points a slope faces, in order.
var Aspects = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}

// Unknown is the aspect or elevation band a rose counts an avalanche under when its report gives none.
const Unknown = "unknown"

// Report is one report from one source, with the avalanches it saw: none, one or several.
type Report struct {
	// Source is the source's ID, such as "avcan", and SourceID the source's own ID for the report. The two
	// together name it.
	Source   string
	SourceID string
	// URL links to the original, or to the source's page when a report has no known address of its own.
	URL string
	// ObservedOn is the day of the observation, YYYY-MM-DD.
	ObservedOn string
	// PostedAt is when it was posted; zero when the source didn't say.
	PostedAt  time.Time
	Latitude  float64
	Longitude float64
	// Title, Region and Text are a stranger's plain text, never HTML. Text keeps its line breaks.
	Title  string
	Region string
	Text   string
	// Activities and Instability are the source's codes.
	Activities   []string
	Instability  []string
	SawAvalanche bool
	// Caught and Killed count people over the whole report; nil when the source didn't say.
	Caught     *int
	Killed     *int
	Avalanches []Avalanche
	// Incident is true when the source marked the report as an accident or a close call. False is left out of
	// the hash, so reports stored before this field keep theirs.
	Incident bool `json:",omitempty"`
	// Signs are cracking, collapsing or both, or none; empty when the source said nothing about either. Like
	// Incident, each field from here to FieldReport is left out of the hash when it is empty.
	Signs []Sign `json:",omitempty"`
	// WeakLayers are the weak layers the report names, as plain text.
	WeakLayers string `json:",omitempty"`
	// Approximate is true when the source doesn't give the exact place.
	Approximate bool `json:",omitempty"`
	// FieldReport is the SourceID of the report this avalanche was seen in, for a source that gives its
	// avalanches one by one. Service.Near puts the two together.
	FieldReport string `json:",omitempty"`
	// CollectedAt is when Medi last wrote it.
	CollectedAt time.Time `json:"-"`
	// RemovedAt is when Medi found the source no longer had it. Zero means it is shown.
	RemovedAt time.Time `json:"-"`
}

// Avalanche is one avalanche a report saw.
type Avalanche struct {
	// DestructiveSize is 1 to 5, in halves, and RelativeSize is R1 to R5; nil when not given.
	DestructiveSize *float64
	RelativeSize    *float64
	Trigger         string
	// Type and Problem are empty when not known.
	Type    string
	Problem string
	// Aspects and Elevations are the slopes and bands it ran on, empty when not known.
	Aspects    []string
	Elevations []string
	Given      Given
}

// Given is an avalanche in the source's own codes.
type Given struct {
	Size      string
	Aspect    string
	Elevation string
	Trigger   string
	Problem   string
}

// hashVersion changes when the meaning of the stored fields does, so the next collection writes again.
const hashVersion = "1"

// Hash changes when anything the source says about the report changes, so an unchanged report is not
// written again.
func (r Report) Hash() string {
	// A Report has only texts, numbers and lists, so it always encodes.
	raw, _ := json.Marshal(r)
	sum := sha256.Sum256(append([]byte(hashVersion), raw...))
	return hex.EncodeToString(sum[:])
}

// CutText trims a stranger's text, gives it plain line breaks and cuts it to at most limit bytes.
func CutText(s string, limit int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

// Box is a range of latitudes and longitudes.
type Box struct {
	MinLatitude, MaxLatitude   float64
	MinLongitude, MaxLongitude float64
}

const (
	// earthRadiusKm is the mean Earth radius.
	earthRadiusKm = 6371.0
	// kmPerDegree is a little under the length of a degree of latitude, so a box is never too small.
	kmPerDegree = 111.0
	kmPerMile   = 1.609344
)

// DistanceKm is the great-circle distance between two points.
func DistanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(a)))
}

// boxAround holds every point within km of a point below maxLatitude. It stops at the 180th meridian,
// which no source is near.
func boxAround(latitude, longitude, km float64) Box {
	dLat := km / kmPerDegree
	dLon := dLat / math.Cos((math.Abs(latitude)+dLat)*math.Pi/180)
	return Box{
		MinLatitude: latitude - dLat, MaxLatitude: latitude + dLat,
		MinLongitude: math.Max(-180, longitude-dLon), MaxLongitude: math.Min(180, longitude+dLon),
	}
}

// Nearby is a report and its distance from the asked point.
type Nearby struct {
	Report
	DistanceKm float64
}

// DistanceMiles is the distance to 0.1 mile.
func (n Nearby) DistanceMiles() float64 { return math.Round(n.DistanceKm/kmPerMile*10) / 10 }

// joinFieldReports moves the avalanches a source gave one by one into the field report they were seen in, when
// that is in the list too, so one event shows once. The report keeps its own place and day, and gains the
// avalanche's words after its own. It changes nothing the store holds.
func joinFieldReports(reports []Nearby) []Nearby {
	type name struct{ source, id string }
	fieldReports := map[name]*Nearby{}
	for i, r := range reports {
		if r.FieldReport == "" {
			fieldReports[name{r.Source, r.SourceID}] = &reports[i]
		}
	}
	joined := map[name]bool{}
	for _, a := range reports {
		r := fieldReports[name{a.Source, a.FieldReport}]
		if a.FieldReport == "" || r == nil {
			continue
		}
		joined[name{a.Source, a.SourceID}] = true
		r.Avalanches = slices.Concat(r.Avalanches, a.Avalanches)
		r.SawAvalanche, r.Incident = true, r.Incident || a.Incident
		if !strings.Contains(r.Text, a.Text) {
			r.Text = strings.TrimSpace(r.Text + "\n\n" + a.Text)
		}
	}
	return slices.DeleteFunc(reports, func(r Nearby) bool { return joined[name{r.Source, r.SourceID}] })
}

// Summary counts some reports and their avalanches.
type Summary struct {
	Reports int
	// Cracking and Collapsing are how many reports have that sign.
	Cracking   int
	Collapsing int
	Avalanches int
	// LargestSize is the largest destructive size; nil when no avalanche has one.
	LargestSize *float64
	// PersonTriggered is how many were set off by people.
	PersonTriggered int
	// Rose counts the avalanches for each aspect and elevation band that has any, in compass order from the
	// lowest band up. One on two aspects counts under both, so the counts can add up to more than Avalanches.
	Rose []RoseCount
}

// RoseCount is one cell of the rose. Aspect or Elevation is Unknown when a report gave none.
type RoseCount struct {
	Aspect    string
	Elevation string
	Count     int
}

// Summarise counts the reports and their avalanches.
func Summarise(reports []Nearby) Summary {
	s := Summary{Reports: len(reports), Rose: []RoseCount{}}
	cells := map[[2]string]int{}
	for _, r := range reports {
		if r.shows(SignCracking) {
			s.Cracking++
		}
		if r.shows(SignCollapsing) {
			s.Collapsing++
		}
		for _, a := range r.Avalanches {
			s.Avalanches++
			if a.Trigger == TriggerPerson {
				s.PersonTriggered++
			}
			if a.DestructiveSize != nil && (s.LargestSize == nil || *a.DestructiveSize > *s.LargestSize) {
				size := *a.DestructiveSize
				s.LargestSize = &size
			}
			for _, aspect := range orUnknown(a.Aspects) {
				for _, band := range orUnknown(a.Elevations) {
					cells[[2]string{aspect, band}]++
				}
			}
		}
	}
	for _, aspect := range append(slices.Clone(Aspects), Unknown) {
		for _, band := range []string{BelowTreeline, NearTreeline, AboveTreeline, Unknown} {
			if n := cells[[2]string{aspect, band}]; n > 0 {
				s.Rose = append(s.Rose, RoseCount{Aspect: aspect, Elevation: band, Count: n})
			}
		}
	}
	return s
}

func (r Report) shows(code string) bool {
	return slices.ContainsFunc(r.Signs, func(s Sign) bool { return s.Code == code })
}

func orUnknown(codes []string) []string {
	if len(codes) == 0 {
		return []string{Unknown}
	}
	return codes
}

// day is a time's date in UTC. No Canadian or US day is ahead of it.
func day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

// newestFirst orders by day, then by posting time, then by ID.
func newestFirst(a, b Nearby) int {
	if c := strings.Compare(b.ObservedOn, a.ObservedOn); c != 0 {
		return c
	}
	if c := b.PostedAt.Compare(a.PostedAt); c != 0 {
		return c
	}
	return strings.Compare(a.Source+a.SourceID, b.Source+b.SourceID)
}
