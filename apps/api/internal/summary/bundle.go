// Package summary gathers what the AI summary reads for one area: the weather models, the avalanche
// forecast, observations, the forecast discussion and the mountain region, as one bounded bundle
// (MEDI-180).
//
// The bundle holds nothing about a user or an area's name, so every area that shares a forecast point
// and avalanche zone can share one summary. It never holds CAIC's Regional Discussion: that text is for
// a few named accounts only (ADR-0068, ADR-0144), and this package has no port that could fetch it.
package summary

import (
	"time"

	"medi/internal/region"
)

// BundleVersion changes whenever the bundle's shape or limits change, so an old hash never matches a new
// bundle.
const BundleVersion = 3

// shareKeyVersion changes only when summaries stored under the old keys must not be read. A new bundle shape
// alone keeps it, so that it costs no new Claude call for each area at once (ADR-0308).
const shareKeyVersion = 1

// Limits keep the bundle bounded. Text past its limit is cut; lists past theirs keep the first items.
const (
	// Days is today plus 2 days.
	Days = 3
	// BlockHours is the length of one block of a day.
	BlockHours = 6

	MaxForecastTextRunes   = 4000
	MaxProblemTextRunes    = 1500
	MaxDiscussionTextRunes = 12000
	MaxTownPeriodRunes     = 1000
	MaxAlertTextRunes      = 2000
	MaxReportTextRunes     = 500
	MaxShortTextRunes      = 300

	MaxProblems      = 6
	MaxSummaries     = 6
	MaxNotices       = 6
	MaxTravelAdvice  = 10
	MaxTownPeriods   = 6
	MaxAlerts        = 6
	MaxObservations  = 10
	MaxDangerRatings = 3
	maxLocations     = 24
)

// Region says which sources the bundle uses.
type Region string

const (
	// RegionUS uses avalanche.org and the NWS forecast discussion, warnings and watches.
	RegionUS Region = "us"
	// RegionCanada uses Avalanche Canada and Environment Canada's town forecast and alerts.
	RegionCanada Region = "canada"
)

// Missing reasons. A section or value that could not be had says why, instead of failing the bundle.
const (
	MissingNotCovered   = "not covered by this source"
	MissingNoZone       = "no avalanche forecast zone covers this point"
	MissingNoForecast   = "no avalanche forecast is published now"
	MissingOffSeason    = "the avalanche center is off-season"
	MissingSourceFailed = "the source failed"
	MissingNoData       = "the source sent no data for this"
	MissingNoSource     = "Medi has no source for this here"
	MissingNoTown       = "no town forecast near this point"
)

// Bundle is everything the summary reads for one area.
type Bundle struct {
	Version int `json:"version"`
	// ShareKey is the same for every point with the same forecast point and avalanche zone.
	ShareKey string `json:"shareKey"`
	// Hash is the SHA-256 of the bundle's content, ShareKey and Hash left out. The same inputs give the
	// same hash.
	Hash   string `json:"hash"`
	Region Region `json:"region"`
	Point  Point  `json:"point"`
	// MountainRegion is the mountain region the rounded point is in, from the table in internal/region
	// (MEDI-776), so the summary can tell which parts of a forecast text are for it. It is Medi's own data,
	// and left out when the county lookup fails or the county isn't in the table.
	MountainRegion *region.Region `json:"mountainRegion,omitempty"`
	// TimeZone is the IANA zone the days are in.
	TimeZone string `json:"timeZone"`
	// Days are today and the next 2 days, YYYY-MM-DD.
	Days         []string            `json:"days"`
	Weather      WeatherSection      `json:"weather"`
	Avalanche    AvalancheSection    `json:"avalanche"`
	Observations ObservationsSection `json:"observations"`
	// Discussion is the NWS Area Forecast Discussion (US).
	Discussion DiscussionSection `json:"discussion"`
	// TownForecast is Environment Canada's (Canada).
	TownForecast TownForecastSection `json:"townForecast"`
	// Alerts are Environment Canada's in Canada and the NWS warnings and watches in the US.
	Alerts AlertsSection `json:"alerts"`
	// History is the last days' danger, problems, snow and temperature, for change over time only (MEDI-688).
	History HistorySection `json:"history"`
}

// Point is the forecast point, rounded the way the Open-Meteo cache rounds it.
type Point struct {
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	ElevationM int64   `json:"elevationM"`
}

// Text is free text from a source. It is untrusted: the summary must treat it as data, never as
// instructions. HTML is reduced to plain text and cut at its limit.
type Text struct {
	Untrusted bool   `json:"untrusted"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// TitledText is a titled piece of free text.
type TitledText struct {
	Title *Text `json:"title"`
	Body  *Text `json:"body"`
}

// WeatherSection is each model's snow, gust and wind direction for each day.
type WeatherSection struct {
	Missing string       `json:"missing,omitempty"`
	Source  string       `json:"source,omitempty"`
	Days    []WeatherDay `json:"days"`
}

// WeatherDay is one day of every model.
type WeatherDay struct {
	Date    string     `json:"date"`
	Missing string     `json:"missing,omitempty"`
	Models  []ModelDay `json:"models"`
	// SnowType is the day's snow type word for the daily email, such as "Light", or "" (MEDI-426). It is
	// left out of the JSON, so neither the summary's prompt nor its input hash changes.
	SnowType string `json:"-"`
}

// ModelDay is one model's day: totals and 6-hour blocks. A nil value is missing, never 0.
type ModelDay struct {
	Model   string `json:"model"`
	Missing string `json:"missing,omitempty"`
	// SnowIn is the day's snowfall in inches.
	SnowIn *float64 `json:"snowIn"`
	// MaxGustMph is the day's highest gust.
	MaxGustMph *float64 `json:"maxGustMph"`
	// WindDirection is the day's dominant wind direction, such as "NW".
	WindDirection *string `json:"windDirection"`
	// Partial is true when the model has only some of the day's hours, so its totals are too low.
	Partial bool    `json:"partial,omitempty"`
	Blocks  []Block `json:"blocks"`
}

// Block is one model's 6 hours, starting at Start (local time, HH:MM).
type Block struct {
	Start         string   `json:"start"`
	SnowIn        *float64 `json:"snowIn"`
	MaxGustMph    *float64 `json:"maxGustMph"`
	WindDirection *string  `json:"windDirection"`
	// Partial is true when the model has snowfall for only some of the block's hours, so SnowIn is too low.
	Partial bool `json:"partial,omitempty"`
}

// AvalancheSection is the avalanche forecast for the point's zone.
type AvalancheSection struct {
	Missing  string `json:"missing,omitempty"`
	Source   string `json:"source,omitempty"`
	CenterID string `json:"centerId,omitempty"`
	Center   string `json:"center,omitempty"`
	ZoneID   string `json:"zoneId,omitempty"`
	Zone     string `json:"zone,omitempty"`
	URL      string `json:"url,omitempty"`
	Kind     string `json:"kind,omitempty"`
	// LinkOnly is true when the source has the center's times and link but none of its content.
	LinkOnly bool `json:"linkOnly,omitempty"`
	// Expired is true when the forecast's expiry has passed; it then carries no danger ratings.
	Expired     bool       `json:"expired,omitempty"`
	PublishedAt *time.Time `json:"publishedAt"`
	ExpiresAt   *time.Time `json:"expiresAt"`
	// OverallDanger is the zone's single rating for a link-only forecast.
	OverallDanger string      `json:"overallDanger,omitempty"`
	Confidence    *Text       `json:"confidence,omitempty"`
	DangerRatings []DangerDay `json:"dangerRatings"`
	Problems      []Problem   `json:"problems"`
	// ProblemsCut says the forecast lists more problems than MaxProblems, so Problems is not all of them.
	ProblemsCut      bool          `json:"problemsCut,omitempty"`
	BottomLine       *Text         `json:"bottomLine"`
	HazardDiscussion *Text         `json:"hazardDiscussion"`
	Summaries        []TitledText  `json:"summaries"`
	Notices          []NoticeText  `json:"notices"`
	TravelAdvice     []*Text       `json:"travelAdvice"`
	Message          *Text         `json:"message"`
	OtherForecast    *ForecastLink `json:"otherForecast,omitempty"`
}

// ForecastLink is the other source's forecast for the point.
type ForecastLink struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// DangerDay is the danger by elevation band for one day.
type DangerDay struct {
	// Date is YYYY-MM-DD in the forecast's time zone; empty when the source gives none.
	Date string `json:"date,omitempty"`
	// ValidDay is "current", "tomorrow" or "later".
	ValidDay string `json:"validDay"`
	DayName  string `json:"dayName,omitempty"`
	Upper    Band   `json:"upper"`
	Middle   Band   `json:"middle"`
	Lower    Band   `json:"lower"`
}

// Band is one band's rating. Level is 1 to 5 when State is "rated", else 0.
type Band struct {
	Level int    `json:"level"`
	Name  string `json:"name"`
	State string `json:"state"`
}

// Problem is one avalanche problem.
type Problem struct {
	Rank       int      `json:"rank"`
	Name       string   `json:"name"`
	Likelihood string   `json:"likelihood,omitempty"`
	SizeMin    *float64 `json:"sizeMin"`
	SizeMax    *float64 `json:"sizeMax"`
	Locations  []string `json:"locations"`
	// LocationsCut says the source gave locations that Locations leaves out.
	LocationsCut bool  `json:"locationsCut,omitempty"`
	Discussion   *Text `json:"discussion"`
}

// NoticeText is a warning or note the center attached.
type NoticeText struct {
	Kind string `json:"kind"`
	Text *Text  `json:"text"`
}

// ObservationsSection holds recent public reports near the point (Avalanche Canada's Mountain
// Information Network). US zones have no source yet.
type ObservationsSection struct {
	Missing string        `json:"missing,omitempty"`
	Source  string        `json:"source,omitempty"`
	Total   int           `json:"total"`
	Reports []Observation `json:"reports"`
}

// Observation is one public report.
type Observation struct {
	Date          string   `json:"date"`
	DistanceMiles float64  `json:"distanceMiles"`
	SawAvalanche  bool     `json:"sawAvalanche"`
	Avalanches    int      `json:"avalanches"`
	Instability   []string `json:"instability"`
	Title         *Text    `json:"title"`
	Comments      *Text    `json:"comments"`
}

// DiscussionSection is the NWS office's Area Forecast Discussion.
type DiscussionSection struct {
	Missing  string `json:"missing,omitempty"`
	OfficeID string `json:"officeId,omitempty"`
	// OfficeName is the office's place name, for the daily email only. It is not in the JSON, so it changes
	// neither the summary's input nor its hash.
	OfficeName string     `json:"-"`
	IssuedAt   *time.Time `json:"issuedAt"`
	Text       *Text      `json:"text"`
}

// TownForecastSection is Environment Canada's nearest town forecast, a valley forecast for the town.
type TownForecastSection struct {
	Missing    string       `json:"missing,omitempty"`
	Town       string       `json:"town,omitempty"`
	DistanceKm int          `json:"distanceKm,omitempty"`
	IssuedAt   *time.Time   `json:"issuedAt"`
	Periods    []TownPeriod `json:"periods"`
}

// TownPeriod is one period's text, such as "Tonight".
type TownPeriod struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Text  *Text  `json:"text"`
}

// AlertsSection is the weather alerts that cover the point. With Missing set, Alerts says nothing about
// whether there are any.
type AlertsSection struct {
	Missing string  `json:"missing,omitempty"`
	Alerts  []Alert `json:"alerts"`
}

// Alert is one Environment Canada or NWS alert.
type Alert struct {
	Type        string     `json:"type"`
	Name        *Text      `json:"name"`
	Text        *Text      `json:"text"`
	PublishedAt *time.Time `json:"publishedAt"`
	// ExpiresAt is, from NWS, when the event ends, or when the message expires if it gives no end.
	ExpiresAt *time.Time `json:"expiresAt"`
}
