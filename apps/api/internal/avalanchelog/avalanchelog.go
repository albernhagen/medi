// Package avalanchelog keeps the avalanches people reported, from every source, in one form (MEDI-690,
// ADR-0287). A Source reads one publisher's reports and turns its codes into the codes below; a Store
// keeps them; Service answers what happened near a point, and collects again when a read finds a source's
// last collection too old.
//
// A report never holds the poster's name or user ID, or a photo.
package avalanchelog

import (
	"cmp"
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

// Signs of instability.
const (
	// SignCracking is cracks that shoot through the snow, and SignCollapsing the snowpack settling with a
	// "whumpf".
	SignCracking   = "cracking"
	SignCollapsing = "collapsing"
	// SignNone means the observer looked and saw neither. No sign at all means that nobody said.
	SignNone = "none"
)

// Sign is one sign of instability an observer reported.
type Sign struct {
	Code string
	// Strength is the source's own word for how strong it was, such as "Moderate"; empty when it gives none.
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
	// The fields below are left out of the hash when empty too (MEDI-763, ADR-0357).

	// ReportID is for a source that publishes the avalanches of a field report as records of their own: the
	// SourceID of the field report the record belongs to. A field report's own is its SourceID. Empty for other
	// sources, and for avalanches stored before this field.
	ReportID string `json:",omitempty"`
	// Signs are the signs of instability in Medi's codes. Service.Near fills them in from Instability for a
	// Source, which stores none.
	Signs []Sign `json:",omitempty"`
	// WeakLayers is what the observer said about weak layers, as plain text.
	WeakLayers string `json:",omitempty"`
	// ApproximateLocation is true when the source moved the position on purpose to hide the exact place.
	ApproximateLocation bool `json:",omitempty"`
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

// Summary counts the avalanches of some reports.
type Summary struct {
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

// Summarise counts the avalanches of the reports.
func Summarise(reports []Nearby) Summary {
	return summarise(func(yield func(Avalanche) bool) {
		for _, r := range reports {
			for _, a := range r.Avalanches {
				if !yield(a) {
					return
				}
			}
		}
	})
}

// OnlyFieldReports returns those of the reports that count as field reports. CAIC publishes avalanches as
// records of their own, and one whose field report isn't among the reports is listed by itself: it is a field
// report only if it has words or a sign of instability. Every report of another source is one.
func OnlyFieldReports(reports []Nearby) []Nearby {
	out := []Nearby{}
	for _, r := range reports {
		// A field report from CAIC's feed of them has its own ID as its ReportID.
		if r.Source != CAIC || r.ReportID == r.SourceID || r.Text != "" || len(r.Signs) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// WithSign counts the reports of a sign of instability.
func WithSign(reports []Nearby, code string) int {
	n := 0
	for _, r := range reports {
		if slices.ContainsFunc(r.Signs, func(s Sign) bool { return s.Code == code }) {
			n++
		}
	}
	return n
}

// Newest returns at most limit of the reports, which are newest first. When there are more, those with an
// avalanche come before the ones without, so that field reports never push an avalanche off a list. The answer
// is newest first again.
func Newest(reports []Nearby, limit int) []Nearby {
	if len(reports) <= limit {
		return reports
	}
	slid := 0
	for _, r := range reports {
		if len(r.Avalanches) > 0 {
			slid++
		}
	}
	quiet := max(0, limit-slid)
	out := make([]Nearby, 0, limit)
	for _, r := range reports {
		if len(out) == limit {
			break
		}
		if len(r.Avalanches) == 0 {
			if quiet == 0 {
				continue
			}
			quiet--
		}
		out = append(out, r)
	}
	return out
}

// maxLinkedText cuts a field report's text, in bytes, once the words of its avalanches are added.
const maxLinkedText = 20_000

// link puts the avalanches a source publishes as records of their own into the field report they belong to,
// so that one event shows once. An avalanche whose field report isn't among the reports stays as it is. One
// stored before it had a ReportID is known by the address the two share, unless that is only the source's page.
func link(reports []Nearby, pages map[string]string) []Nearby {
	type key struct{ source, name string }
	at := map[key]int{}
	for i, r := range reports {
		if r.ReportID == "" || r.ReportID != r.SourceID {
			continue
		}
		at[key{r.Source, r.ReportID}] = i
		if r.URL != pages[r.Source] {
			at[key{r.Source, r.URL}] = i
		}
	}
	linked := make([]bool, len(reports))
	for i, r := range reports {
		to, ok := at[key{r.Source, cmp.Or(r.ReportID, r.URL)}]
		if !ok || to == i {
			continue
		}
		linked[i] = true
		into := &reports[to]
		into.Avalanches = append(slices.Clone(into.Avalanches), r.Avalanches...)
		into.SawAvalanche, into.Incident = true, into.Incident || r.Incident
		if !strings.Contains(into.Text, r.Text) {
			into.Text = CutText(into.Text+"\n\n"+r.Text, maxLinkedText)
		}
	}
	out := []Nearby{}
	for i, r := range reports {
		if !linked[i] {
			out = append(out, r)
		}
	}
	return out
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
