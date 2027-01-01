package avalanche

import (
	"fmt"
	"strings"
	"time"
)

// AvalancheForecast is the top-level provider-agnostic domain model.
type AvalancheForecast struct {
	Zone             ForecastZone
	Center           AvalancheCenter
	PublishedTime    time.Time
	ExpiresTime      time.Time
	Author           string
	BottomLine       string // HTML summary
	HazardDiscussion string // HTML discussion
	DangerRatings    []DangerRating
	Problems         []AvalancheProblem
	ForecastURL      string // link to center's web page
	// Expired is true when the forecast's expiry time has passed (or is missing).
	// An expired forecast carries no danger ratings.
	Expired bool
	// Kind says what the center published: a forecast, or a summary with text and no danger ratings.
	Kind ProductKind
	// LinkOnly is true when avalanche.org has the center's times and link but none of its content, as
	// with Utah. An empty forecast must not read as "no danger".
	LinkOnly bool
	// OverallDanger is the zone's single rating from avalanche.org's map. Set only for a link-only
	// forecast that has not expired; DangerNone otherwise.
	OverallDanger DangerLevel

	// Source is the service Medi got the forecast from, credited on the page.
	Source Source
	// BandNames are the center's own names for its elevation bands. Empty for avalanche.org, whose
	// centers use the page's default names.
	BandNames BandNames
	// TimeZone is the forecast's own IANA time zone, empty when the source gives none.
	TimeZone string
	// Confidence is the forecaster's confidence in the center's words, such as "Moderate". Empty when
	// the center gives none or says "no rating".
	Confidence string
	// TravelAdvice is the center's terrain and travel advice, one plain sentence each.
	TravelAdvice []string
	// Summaries are the center's other texts (avalanche, snowpack and weather summaries), HTML.
	Summaries []TextSection
	// Notices are the center's warnings, watches, bulletins and notes. Each one here is in effect, even
	// when the forecast has expired: each source's mapping leaves out one that isn't.
	Notices []Notice
	// Message is the center's message for a forecast that runs for a long time, HTML.
	Message string
	// OtherForecast links the other source's forecast when both cover the point. Nil otherwise.
	OtherForecast *Link
	// EndedToday is today's danger from the forecast this one replaced, when this one starts tomorrow. Nil
	// otherwise, when Medi saved none, and from a Service without KeepToday.
	EndedToday *EndedToday
}

// Source is a forecast source with its public site.
type Source struct {
	Name string
	URL  string
}

// Link is a named link.
type Link struct {
	Name string
	URL  string
}

// BandNames are a center's own names for its upper, middle and lower elevation bands.
type BandNames struct {
	Upper  string
	Middle string
	Lower  string
}

// TextSection is one titled text of the forecast, HTML.
type TextSection struct {
	Title   string
	Content string
}

// NoticeKind is what a notice is.
type NoticeKind string

const (
	// NoticeWarning is an avalanche warning: Avalanche Canada's special public avalanche warning, or a
	// US center's avalanche warning.
	NoticeWarning NoticeKind = "warning"
	// NoticeWatch is a US center's avalanche watch: a warning may follow.
	NoticeWatch NoticeKind = "watch"
	// NoticeSpecial is a US center's special avalanche bulletin.
	NoticeSpecial NoticeKind = "special"
	// NoticeInfo is any other note.
	NoticeInfo NoticeKind = "info"
)

// Notice is a center's warning, watch, bulletin or note for the zone.
type Notice struct {
	Kind NoticeKind
	// ID is the source's own ID for the notice. Empty when the source gives none, as Avalanche Canada, or
	// it could not be read.
	ID string
	// Content is the center's text, HTML. Empty when the source says the notice is in effect but its
	// text could not be read: say so, never drop the notice.
	Content string
}

// RatingState says what a band's rating is. Only StateRated has a danger level.
type RatingState string

const (
	StateRated       RatingState = "rated"
	StateNoRating    RatingState = "noRating"
	StateEarlySeason RatingState = "earlySeason"
	// StateUnknown is a value Medi doesn't know, such as "spring". Its Display is shown as is.
	StateUnknown RatingState = "unknown"
)

// BandDetail is a band's state and the center's own words for it.
type BandDetail struct {
	State   RatingState
	Display string
}

// ProductKind is the type of product a center published for a zone.
type ProductKind string

const (
	KindForecast ProductKind = "forecast"
	KindSummary  ProductKind = "summary"
)

// ForecastZone identifies the geographic forecast zone.
type ForecastZone struct {
	Id    string
	Name  string
	State string
	URL   string
}

// AvalancheCenter identifies the issuing avalanche center.
type AvalancheCenter struct {
	Id    string // e.g. "CAIC", "BTAC"
	Name  string
	URL   string
	City  string
	State string
}

// DangerLevel is a normalized integer enum matching the North American
// Avalanche Danger Scale: 1 (Low) to 5 (Extreme). DangerNone means the center
// gave no rating; it is not a level on the scale. Use Rated to tell them apart.
type DangerLevel int

const (
	DangerNone         DangerLevel = 0
	DangerLow          DangerLevel = 1
	DangerModerate     DangerLevel = 2
	DangerConsiderable DangerLevel = 3
	DangerHigh         DangerLevel = 4
	DangerExtreme      DangerLevel = 5
)

var dangerLevelNames = map[DangerLevel]string{
	DangerNone:         "No Rating",
	DangerLow:          "Low",
	DangerModerate:     "Moderate",
	DangerConsiderable: "Considerable",
	DangerHigh:         "High",
	DangerExtreme:      "Extreme",
}

// Rated reports whether d is a level on the danger scale (1 to 5).
func (d DangerLevel) Rated() bool {
	return d >= DangerLow && d <= DangerExtreme
}

// normalizeDangerLevel maps a raw avalanche.org value to a DangerLevel. Anything
// outside 1 to 5 (null, 0, -1 for "no rating") becomes DangerNone.
func normalizeDangerLevel(v int) DangerLevel {
	d := DangerLevel(v)
	if !d.Rated() {
		return DangerNone
	}
	return d
}

func (d DangerLevel) String() string {
	if name, ok := dangerLevelNames[d]; ok {
		return name
	}
	return fmt.Sprintf("Unknown (%d)", int(d))
}

// DangerRating represents danger by elevation band for a given day.
type DangerRating struct {
	// ValidDay is "current" or "tomorrow". A dated day gets it from its date against the clock in the
	// forecast's time zone, or "later" for a day after tomorrow or one with no date.
	ValidDay string
	// Date is the day, YYYY-MM-DD in the forecast's own time zone. Empty when the source gives none.
	Date string
	// DayName is the center's name for the day, such as "Saturday". Empty when it gives none.
	DayName string
	Lower   DangerLevel
	Middle  DangerLevel
	Upper   DangerLevel
	// LowerDetail, MiddleDetail and UpperDetail carry each band's state and the center's words. A
	// zero detail means the state follows from the level: rated for 1 to 5, else no rating.
	LowerDetail  BandDetail
	MiddleDetail BandDetail
	UpperDetail  BandDetail
}

// BandState returns a band's state, worked out from its level when the detail has none.
func BandState(level DangerLevel, detail BandDetail) RatingState {
	if detail.State != "" {
		return detail.State
	}
	if level.Rated() {
		return StateRated
	}
	return StateNoRating
}

// AvalancheProblem describes a specific avalanche problem in the forecast.
type AvalancheProblem struct {
	Name       string
	Rank       int // 1 = primary problem
	Likelihood Likelihood
	// LikelihoodText is the likelihood in words when the center gave one that is not a single
	// value of the scale, such as "Very likely to likely". Empty otherwise.
	LikelihoodText string
	Discussion     string   // HTML
	Location       []string // aspect/elevation combos, e.g. "north upper"
	Size           AvalancheSize
	MediaURL       string // image URL if available (original size)
}

// Likelihood is a normalized enum for avalanche problem likelihood.
type Likelihood int

const (
	LikelihoodUnlikely      Likelihood = 1
	LikelihoodPossible      Likelihood = 2
	LikelihoodLikely        Likelihood = 3
	LikelihoodVeryLikely    Likelihood = 4
	LikelihoodAlmostCertain Likelihood = 5
)

var likelihoodNames = map[Likelihood]string{
	LikelihoodUnlikely:      "Unlikely",
	LikelihoodPossible:      "Possible",
	LikelihoodLikely:        "Likely",
	LikelihoodVeryLikely:    "Very Likely",
	LikelihoodAlmostCertain: "Almost Certain",
}

func (l Likelihood) String() string {
	if name, ok := likelihoodNames[l]; ok {
		return name
	}
	return fmt.Sprintf("Unknown (%d)", int(l))
}

// ParseLikelihood normalizes likelihood strings from various NAC centers.
// It handles both camelCase ("veryLikely") and space-separated ("very likely") formats.
func ParseLikelihood(s string) Likelihood {
	normalized := strings.ToLower(strings.TrimSpace(s))
	// Remove spaces and underscores for uniform comparison
	normalized = strings.ReplaceAll(normalized, " ", "")
	normalized = strings.ReplaceAll(normalized, "_", "")

	switch normalized {
	case "unlikely":
		return LikelihoodUnlikely
	case "possible":
		return LikelihoodPossible
	case "likely":
		return LikelihoodLikely
	case "verylikely":
		return LikelihoodVeryLikely
	case "almostcertain":
		return LikelihoodAlmostCertain
	default:
		return 0
	}
}

// AvalancheSize represents the min and max destructive size of an avalanche problem.
type AvalancheSize struct {
	Min float64
	Max float64
}
