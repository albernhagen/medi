package summary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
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
	maxSuggestions      = 24 // 8 aspects × 3 bands
	maxSummaryRunes     = 700
	maxItemRunes        = 300
)

// Conditions is the checked summary: what Medi may show.
type Conditions struct {
	Summary string       `json:"summary"`
	Ride    []Suggestion `json:"ride"`
	Avoid   []Suggestion `json:"avoid"`
	Watch   []string     `json:"watch"`
	Gaps    []string     `json:"gaps"`
}

// Suggestion is one aspect and band to ride or avoid, with the model's reason.
type Suggestion struct {
	Aspect string `json:"aspect"`
	Band   string `json:"band"`
	Reason string `json:"reason"`
}

// Dropped is a suggestion the safety check removed, and why.
type Dropped struct {
	List       string     `json:"list"` // "ride" or "avoid"
	Suggestion Suggestion `json:"suggestion"`
	Why        string     `json:"why"`
}

// Reasons a suggestion is dropped.
const (
	DropNoCurrentForecast = "no current avalanche forecast"
	DropBandNotLowMod     = "band is not rated Low or Moderate"
	DropProblemAspect     = "a listed avalanche problem names this aspect in this band"
	DropProblemUnknown    = "a listed avalanche problem gives no aspects Medi can read"
	DropAlsoAvoid         = "the same aspect and band is in avoid"
)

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
		Summary *string       `json:"summary"`
		Ride    *[]Suggestion `json:"ride"`
		Avoid   *[]Suggestion `json:"avoid"`
		Watch   *[]string     `json:"watch"`
		Gaps    *[]string     `json:"gaps"`
	}
	if err := dec.Decode(&c); err != nil {
		return Conditions{}, fmt.Errorf("%w: not the expected JSON object: %v", ErrInvalidOutput, err)
	}
	// Not dec.More(): at the top level it is false before a stray } or ].
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Conditions{}, fmt.Errorf("%w: text after the JSON object", ErrInvalidOutput)
	}
	if c.Summary == nil || c.Ride == nil || c.Avoid == nil || c.Watch == nil || c.Gaps == nil {
		return Conditions{}, fmt.Errorf("%w: a field is missing or null", ErrInvalidOutput)
	}
	out := Conditions{Summary: strings.TrimSpace(*c.Summary), Ride: *c.Ride, Avoid: *c.Avoid, Watch: *c.Watch, Gaps: *c.Gaps}

	if out.Summary == "" {
		return Conditions{}, fmt.Errorf("%w: empty summary", ErrInvalidOutput)
	}
	if err := checkString("summary", out.Summary, maxSummaryRunes); err != nil {
		return Conditions{}, err
	}
	if n := countSentences(out.Summary); n > MaxSummarySentences {
		return Conditions{}, fmt.Errorf("%w: summary has %d sentences, over %d", ErrInvalidOutput, n, MaxSummarySentences)
	}
	for _, list := range []struct {
		name  string
		items []Suggestion
	}{{"ride", out.Ride}, {"avoid", out.Avoid}} {
		if len(list.items) > maxSuggestions {
			return Conditions{}, fmt.Errorf("%w: %s has %d items, over %d", ErrInvalidOutput, list.name, len(list.items), maxSuggestions)
		}
		for i := range list.items {
			s := &list.items[i]
			s.Reason = strings.TrimSpace(s.Reason)
			if !contains(Aspects, s.Aspect) {
				return Conditions{}, fmt.Errorf("%w: %s aspect %q is not in the list", ErrInvalidOutput, list.name, s.Aspect)
			}
			if !contains(Bands, s.Band) {
				return Conditions{}, fmt.Errorf("%w: %s band %q is not in the list", ErrInvalidOutput, list.name, s.Band)
			}
			if s.Reason == "" {
				return Conditions{}, fmt.Errorf("%w: %s item has no reason", ErrInvalidOutput, list.name)
			}
			if err := checkString(list.name+" reason", s.Reason, maxItemRunes); err != nil {
				return Conditions{}, err
			}
		}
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

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// CurrentDanger returns today's danger ratings when the bundle has a current avalanche forecast at
// now: a full forecast (not link only, not a summary, not off-season or missing), not expired, with an
// expiry time still ahead and a rating for today. Anything else has no current forecast.
func CurrentDanger(b *Bundle, now time.Time) (DangerDay, bool) {
	av := b.Avalanche
	if av.Missing != "" || av.LinkOnly || av.Expired || av.Kind != "forecast" {
		return DangerDay{}, false
	}
	if av.ExpiresAt == nil || !now.Before(*av.ExpiresAt) {
		return DangerDay{}, false
	}
	if av.PublishedAt != nil && now.Before(*av.PublishedAt) {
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

// problemCells reads every problem's locations into a set of "ASPECT band". ok is false when the bundle
// left out a problem or a location, or a problem has no locations or one Medi can't read, so its reach
// is unknown.
func problemCells(av AvalancheSection) (cells map[string]bool, ok bool) {
	if av.ProblemsCut {
		return nil, false
	}
	cells = map[string]bool{}
	for _, p := range av.Problems {
		if p.LocationsCut || len(p.Locations) == 0 {
			return nil, false
		}
		for _, loc := range p.Locations {
			aspect, band, found := strings.Cut(strings.ToLower(strings.TrimSpace(loc)), " ")
			a, okA := problemAspect[aspect]
			bd, okB := problemBand[strings.TrimSpace(band)]
			if !found || !okA || !okB {
				return nil, false
			}
			cells[a+" "+bd] = true
		}
	}
	return cells, true
}

// ApplySafety drops what Medi must not show. Without a current forecast it drops every ride and avoid
// item. Otherwise it drops a ride item whose band today is not rated Low or Moderate, whose aspect a
// listed problem names in that band, or that is also in avoid; and every ride item when a problem's
// reach can't be read. Avoid items stay.
func ApplySafety(c Conditions, b *Bundle, now time.Time) (Conditions, []Dropped) {
	var dropped []Dropped
	danger, current := CurrentDanger(b, now)
	if !current {
		for _, s := range c.Ride {
			dropped = append(dropped, Dropped{List: "ride", Suggestion: s, Why: DropNoCurrentForecast})
		}
		for _, s := range c.Avoid {
			dropped = append(dropped, Dropped{List: "avoid", Suggestion: s, Why: DropNoCurrentForecast})
		}
		c.Ride, c.Avoid = []Suggestion{}, []Suggestion{}
		return c, dropped
	}
	cells, readable := problemCells(b.Avalanche)
	avoid := map[string]bool{}
	for _, s := range c.Avoid {
		avoid[s.Aspect+" "+s.Band] = true
	}
	ride := make([]Suggestion, 0, len(c.Ride))
	for _, s := range c.Ride {
		key := s.Aspect + " " + s.Band
		rating := bandOf(danger, s.Band)
		why := ""
		switch {
		case rating.State != "rated" || rating.Level < 1 || rating.Level > 2:
			why = DropBandNotLowMod
		case !readable:
			why = DropProblemUnknown
		case cells[key]:
			why = DropProblemAspect
		case avoid[key]:
			why = DropAlsoAvoid
		}
		if why != "" {
			dropped = append(dropped, Dropped{List: "ride", Suggestion: s, Why: why})
			continue
		}
		ride = append(ride, s)
	}
	c.Ride = ride
	if c.Avoid == nil {
		c.Avoid = []Suggestion{}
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
