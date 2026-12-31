package summary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Aspects are the only aspects a suggestion may name.
var Aspects = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}

// Bands are the only elevation bands a suggestion may name: below, near and above treeline.
var Bands = []string{BandBelow, BandNear, BandAbove}

// Elevation bands, relative to treeline.
const (
	BandBelow = "below"
	BandNear  = "near"
	BandAbove = "above"
)

// Output limits. An answer past any of them is rejected whole.
const (
	MaxSummarySentences = 3
	MaxWatch            = 2
	MaxGaps             = 8
	maxRide             = 6
	maxSummaryRunes     = 700
	maxItemRunes        = 300
)

// Conditions is the checked summary: what Medi may show.
type Conditions struct {
	Summary string       `json:"summary"`
	Ride    []Suggestion `json:"ride"`
	// Avoid is worked out from the avalanche center's own forecast by ApplySafety each time a summary is
	// served. Claude doesn't write it, and only a DatedCopy stores it, in a field of its own.
	Avoid []Suggestion `json:"-"`
	Watch []string     `json:"watch"`
	Gaps  []string     `json:"gaps"`
}

// Suggestion is one line to ride or avoid: where, and why.
type Suggestion struct {
	// Title is the problem or danger rating an avoid item is about; empty for ride items.
	Title string `json:"title,omitempty"`
	// Places is empty only for an avoid item with no location Medi can read.
	Places []Place `json:"places"`
	Reason string  `json:"reason"`
}

// Dropped is one aspect and band the safety check took out of the ride list, and why.
type Dropped struct {
	Aspect string
	Band   string
	Why    string
}

// Reasons a ride place is dropped.
const (
	DropNoCurrentForecast = "no current avalanche forecast"
	DropBandNotLowMod     = "band is not rated Low or Moderate"
	DropProblemAspect     = "a listed avalanche problem names this aspect in this band"
	DropProblemUnknown    = "a listed avalanche problem gives no aspects Medi can read"
)

// reasonPartRide replaces the model's reason once the safety check took part of a ride item out: the
// model's words may be about the part that is gone.
const reasonPartRide = "Rated Low or Moderate today, with no listed problem here."

// ErrInvalidOutput means the model's answer failed the check, so there is no summary to show.
var ErrInvalidOutput = errors.New("summary output failed the check")

// ParseConditions decodes and checks the model's answer. It returns ErrInvalidOutput (wrapped) when the
// answer is not exactly one JSON object of the expected shape, a string has a link or markup, or a
// value is outside the fixed lists or limits.
func ParseConditions(text string) (Conditions, error) {
	raw := stripCodeFence(strings.TrimSpace(text))
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var c struct {
		Summary *string     `json:"summary"`
		Ride    *[]rideItem `json:"ride"`
		Watch   *[]string   `json:"watch"`
		Gaps    *[]string   `json:"gaps"`
	}
	if err := dec.Decode(&c); err != nil {
		return Conditions{}, fmt.Errorf("%w: not the expected JSON object: %v", ErrInvalidOutput, err)
	}
	// Not dec.More(): at the top level it is false before a stray } or ].
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Conditions{}, fmt.Errorf("%w: text after the JSON object", ErrInvalidOutput)
	}
	if c.Summary == nil || c.Ride == nil || c.Watch == nil || c.Gaps == nil {
		return Conditions{}, fmt.Errorf("%w: a field is missing or null", ErrInvalidOutput)
	}
	out := Conditions{Summary: strings.TrimSpace(*c.Summary), Ride: []Suggestion{}, Watch: *c.Watch, Gaps: *c.Gaps}

	if out.Summary == "" {
		return Conditions{}, fmt.Errorf("%w: empty summary", ErrInvalidOutput)
	}
	if err := checkString("summary", out.Summary, maxSummaryRunes); err != nil {
		return Conditions{}, err
	}
	if n := countSentences(out.Summary); n > MaxSummarySentences {
		return Conditions{}, fmt.Errorf("%w: summary has %d sentences, over %d", ErrInvalidOutput, n, MaxSummarySentences)
	}
	if len(*c.Ride) > maxRide {
		return Conditions{}, fmt.Errorf("%w: ride has %d items, over %d", ErrInvalidOutput, len(*c.Ride), maxRide)
	}
	for _, item := range *c.Ride {
		s, err := item.suggestion()
		if err != nil {
			return Conditions{}, err
		}
		out.Ride = append(out.Ride, s)
	}
	if len(out.Watch) > MaxWatch {
		return Conditions{}, fmt.Errorf("%w: %d watch items, over %d", ErrInvalidOutput, len(out.Watch), MaxWatch)
	}
	if len(out.Gaps) > MaxGaps {
		return Conditions{}, fmt.Errorf("%w: %d gaps, over %d", ErrInvalidOutput, len(out.Gaps), MaxGaps)
	}
	for _, list := range []struct {
		name  string
		items []string
	}{{"watch", out.Watch}, {"gaps", out.Gaps}} {
		for i, s := range list.items {
			s = strings.TrimSpace(s)
			if s == "" {
				return Conditions{}, fmt.Errorf("%w: empty %s item", ErrInvalidOutput, list.name)
			}
			if err := checkString(list.name, s, maxItemRunes); err != nil {
				return Conditions{}, err
			}
			list.items[i] = s
		}
	}
	return out, nil
}

// rideItem is one ride item as the model writes it.
type rideItem struct {
	Aspects []string `json:"aspects"`
	Bands   []string `json:"bands"`
	Reason  string   `json:"reason"`
}

// suggestion checks the item against the fixed lists. Repeats are merged.
func (r rideItem) suggestion() (Suggestion, error) {
	if len(r.Aspects) == 0 || len(r.Bands) == 0 {
		return Suggestion{}, fmt.Errorf("%w: ride item names no aspect or no band", ErrInvalidOutput)
	}
	for _, a := range r.Aspects {
		if !slices.Contains(Aspects, a) {
			return Suggestion{}, fmt.Errorf("%w: ride aspect %q is not in the list", ErrInvalidOutput, a)
		}
	}
	for _, b := range r.Bands {
		if !slices.Contains(Bands, b) {
			return Suggestion{}, fmt.Errorf("%w: ride band %q is not in the list", ErrInvalidOutput, b)
		}
	}
	reason := strings.TrimSpace(r.Reason)
	if reason == "" {
		return Suggestion{}, fmt.Errorf("%w: ride item has no reason", ErrInvalidOutput)
	}
	if err := checkString("ride reason", reason, maxItemRunes); err != nil {
		return Suggestion{}, err
	}
	set := map[cell]bool{}
	for _, c := range (Place{Aspects: r.Aspects, Bands: r.Bands}).cells() {
		set[c] = true
	}
	return Suggestion{Places: placesOf(set), Reason: reason}, nil
}

// stripCodeFence removes one Markdown code fence around the whole answer, which models often add.
// Anything else outside the object still fails to decode.
func stripCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") || !strings.HasSuffix(s, "```") || len(s) < 6 {
		return s
	}
	inner := strings.TrimSuffix(s[3:], "```")
	inner = strings.TrimPrefix(inner, "json")
	return strings.TrimSpace(inner)
}

var (
	// linkPattern finds a URL scheme, a www. host, or a bare domain: a dot with a letter or digit before it
	// and two letters after it. "1.5 in", "4:30 p.m." and a full stop before a space don't match.
	linkPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*:/{1,}|\bwww\.|\b(mailto|javascript|data|file|ftp):|[\p{L}\p{N}]\.\p{L}{2})`)
	// markupPattern finds HTML, Markdown emphasis, links, headings, code and table pipes.
	markupPattern = regexp.MustCompile("[<>`|]|\\*\\*|__|~~|\\]\\(|(^|\\n)\\s*(#|[-*+] |\\d+\\. )|&[a-zA-Z]+;|&#")
)

// checkString rejects text over limit, with control characters (a line break too: every field is one plain
// line), a link or markup.
func checkString(field, s string, limit int) error {
	if utf8.RuneCountInString(s) > limit {
		return fmt.Errorf("%w: %s is over %d characters", ErrInvalidOutput, field, limit)
	}
	for _, r := range s {
		if r == utf8.RuneError || unicode.Is(unicode.Cf, r) || unicode.IsControl(r) {
			return fmt.Errorf("%w: %s has a control or invisible character", ErrInvalidOutput, field)
		}
	}
	if linkPattern.MatchString(s) {
		return fmt.Errorf("%w: %s has a link", ErrInvalidOutput, field)
	}
	if markupPattern.MatchString(s) {
		return fmt.Errorf("%w: %s has markup", ErrInvalidOutput, field)
	}
	return nil
}

// countSentences counts runs of . ! or ? that end the text or are followed by a space, plus a last
// sentence with no end mark. "1.5 in" is one sentence. A full stop that ends an abbreviation ("4:30 p.m.
// today", "4 in. of snow") is not an end: one before a lower-case word, or after single letters with
// full stops. Counting too few only lets a summary run a little long; maxSummaryRunes still holds.
func countSentences(s string) int {
	n := 0
	runes := []rune(strings.TrimSpace(s))
	ended := false
	for i, r := range runes {
		if r != '.' && r != '!' && r != '?' {
			ended = false
			continue
		}
		if ended {
			continue
		}
		if r == '.' && abbreviation(runes, i) {
			continue
		}
		if i == len(runes)-1 || unicode.IsSpace(runes[i+1]) {
			n++
			ended = true
		}
	}
	if len(runes) > 0 && !strings.ContainsRune(".!?", runes[len(runes)-1]) {
		n++
	}
	return n
}

// abbreviation reports whether the full stop at i, with text after it, ends an abbreviation.
func abbreviation(runes []rune, i int) bool {
	next := i + 1
	for next < len(runes) && unicode.IsSpace(runes[next]) {
		next++
	}
	if next == i+1 || next == len(runes) {
		return false
	}
	if unicode.IsLower(runes[next]) {
		return true
	}
	return i >= 3 && unicode.IsLetter(runes[i-1]) && runes[i-2] == '.' && unicode.IsLetter(runes[i-3])
}

// CurrentDanger returns today's danger ratings when the bundle has a current avalanche forecast at
// now: a full forecast (not link only, not a summary, not off-season or missing), not expired, with an
// expiry time still ahead and a rating for today. Anything else has no current forecast.
func CurrentDanger(b *Bundle, now time.Time) (DangerDay, bool) {
	av := b.Avalanche
	if !inForce(av, now) {
		return DangerDay{}, false
	}
	today := ""
	if len(b.Days) > 0 {
		today = b.Days[0]
	}
	for _, d := range av.DangerRatings {
		if d.ValidDay != "current" {
			continue
		}
		// The day was worked out when the bundle was built; a dated rating must still be for today.
		if d.Date != "" && today != "" && d.Date != today {
			continue
		}
		return d, true
	}
	return DangerDay{}, false
}

// inForce is whether the section is a full forecast that is published and not expired at now.
func inForce(av AvalancheSection, now time.Time) bool {
	if av.Missing != "" || av.LinkOnly || av.Expired || av.Kind != "forecast" {
		return false
	}
	if av.ExpiresAt == nil || !now.Before(*av.ExpiresAt) {
		return false
	}
	return av.PublishedAt == nil || !now.Before(*av.PublishedAt)
}

// bandOf maps a suggestion band to its rating: below is lower, near is middle, above is upper.
func bandOf(d DangerDay, band string) Band {
	switch band {
	case BandAbove:
		return d.Upper
	case BandNear:
		return d.Middle
	default:
		return d.Lower
	}
}

// problemBand maps the bundle's location bands to suggestion bands.
var problemBand = map[string]string{"upper": BandAbove, "middle": BandNear, "lower": BandBelow}

// problemAspect maps the bundle's aspect words to suggestion aspects.
var problemAspect = map[string]string{
	"north": "N", "northeast": "NE", "east": "E", "southeast": "SE",
	"south": "S", "southwest": "SW", "west": "W", "northwest": "NW",
}

// problemCells is every aspect and band a listed problem names. ok is false when the bundle left out a
// problem or a location, or a problem has no locations or one Medi can't read, so its reach is unknown.
func problemCells(av AvalancheSection) (cells map[cell]bool, ok bool) {
	if av.ProblemsCut {
		return nil, false
	}
	cells = map[cell]bool{}
	for _, p := range av.Problems {
		places, rest := PlacesOf(p.Locations)
		if p.LocationsCut || len(places) == 0 || len(rest) > 0 {
			return nil, false
		}
		for _, place := range places {
			for _, c := range place.cells() {
				cells[c] = true
			}
		}
	}
	return cells, true
}

// ApplySafety drops what Medi must not show and builds the avoid list from the bundle's avalanche
// forecast. Without a current forecast both lists are empty. Otherwise it takes out of each ride item
// every aspect and band whose band today is not rated Low or Moderate or that a listed problem names,
// and drops every ride item when a problem's reach can't be read. What is left of an item keeps its
// place; its reason becomes a fixed one.
func ApplySafety(c Conditions, b *Bundle, now time.Time) (Conditions, []Dropped) {
	var dropped []Dropped
	danger, current := CurrentDanger(b, now)
	problems, readable := problemCells(b.Avalanche)
	why := func(at cell) string {
		rating := bandOf(danger, at.band)
		switch {
		case !current:
			return DropNoCurrentForecast
		case rating.State != "rated" || rating.Level < 1 || rating.Level > 2:
			return DropBandNotLowMod
		case !readable:
			return DropProblemUnknown
		case problems[at]:
			return DropProblemAspect
		}
		return ""
	}
	ride := make([]Suggestion, 0, len(c.Ride))
	for _, s := range c.Ride {
		left, lost := map[cell]bool{}, false
		for _, p := range s.Places {
			for _, at := range p.cells() {
				if w := why(at); w != "" {
					dropped = append(dropped, Dropped{Aspect: at.aspect, Band: at.band, Why: w})
					lost = true
					continue
				}
				left[at] = true
			}
		}
		if len(left) == 0 {
			continue
		}
		s.Places = placesOf(left)
		if lost {
			s.Reason = reasonPartRide
		}
		ride = append(ride, s)
	}
	c.Ride, c.Avoid = ride, []Suggestion{}
	if current {
		c.Avoid = avoidOf(danger, b.Avalanche)
	}
	return c, dropped
}

// Written is one checked summary and what it cost.
type Written struct {
	Conditions   Conditions
	Dropped      []Dropped
	InputTokens  int
	OutputTokens int
}

// Writer asks the summarizer for one area's conditions summary and checks the answer.
type Writer struct {
	summarizer Summarizer
	now        func() time.Time
}

// NewWriter returns a Writer. now decides whether the avalanche forecast is still current.
func NewWriter(s Summarizer, now func() time.Time) *Writer {
	return &Writer{summarizer: s, now: now}
}

// Write builds the prompt, asks the model once, checks its answer and applies the safety check. It
// returns the summarizer's errors, or ErrInvalidOutput when the answer fails the check. The token
// counts are filled in whenever the model answered, so a rejected answer still shows its cost.
func (w *Writer) Write(ctx context.Context, b *Bundle) (Written, error) {
	now := w.now()
	req, err := NewRequest(b, now)
	if err != nil {
		return Written{}, err
	}
	res, err := w.summarizer.Summarize(ctx, req)
	out := Written{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens}
	if err != nil {
		return out, err
	}
	c, err := ParseConditions(res.Text)
	if err != nil {
		return out, err
	}
	out.Conditions, out.Dropped = ApplySafety(c, b, now)
	return out, nil
}
