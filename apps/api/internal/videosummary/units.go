package videosummary

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// errNoUnit is a snow amount that a reader can't use: inches or centimeters? (MEDI-985)
var errNoUnit = errors.New("a snow amount with no unit")

// withUnits returns text without the sentences, or parts before a semicolon, that hold a snow amount with no unit,
// and whether it left any out. A number is never cut out of a sentence: the words around it would then say
// something he didn't. When a part to leave out holds a condition, it returns nothing: the condition may be on an
// amount that would stay, which would then read as certain.
//
// It knows a bare amount by what stands around a number: "10 by Friday" and "5 to 9 at the pass" are amounts,
// "2 storms", "12 hours" and "gusts near 50" are not. In the wind and temperature line every number is taken for
// wind or temperature, so there snowSaid counts only "10 of snow". It doesn't see an amount with no number, such
// as "double digits", or one followed by a word that isn't listed here; the prompt guards those.
func withUnits(text string, snowSaid bool) (kept string, cut bool) {
	ends := sentenceEnds(text)
	for i, r := range text {
		if r == ';' && !quoteOpen(text[:i]) {
			ends = append(ends, i+1)
		}
	}
	slices.Sort(ends)
	var parts []string
	start, conditional := 0, false
	for _, end := range append(ends, len(text)) {
		part := strings.TrimSpace(text[start:end])
		start = end
		switch {
		case part == "":
		case bareAmount(part, snowSaid):
			cut = true
			conditional = conditional || condition.MatchString(part)
		default:
			parts = append(parts, part)
		}
	}
	if !cut {
		return text, false
	}
	if conditional {
		return "", true
	}
	kept = strings.Join(parts, " ")
	if rest, ok := strings.CutSuffix(kept, ";"); ok {
		kept = rest + "."
	}
	first, size := utf8.DecodeRuneInString(kept)
	if size == 0 {
		return "", true
	}
	return string(unicode.ToUpper(first)) + kept[size:], true
}

var (
	clockTime = regexp.MustCompile(`\d{1,2}:\d{2}`)
	dashRange = regexp.MustCompile(`(\d)\s*[-–]\s*(\d)`)
	// condition is a word that puts a condition on what is said.
	condition = regexp.MustCompile(`(?i)\b(only|if|unless|otherwise)\b`)
	// signFraction is the part of "2½" or "2 and ½" after the whole number. It is part of that number.
	signFraction = regexp.MustCompile(`(\d)\s*(?:and\s+)?[½¼¾⅓⅔⅛]`)
	// odds are two numbers that say how sure he is. A dash counts only from the higher number down: "40-60" may
	// be a snow range.
	odds = regexp.MustCompile(`\b(?:50\s*(?:[-–/]|to)\s*50|(?:60\s*[-–/]\s*40|70\s*[-–/]\s*30|80\s*[-–/]\s*20|90\s*[-–/]\s*10)|40/60|30/70|20/80|10/90)\b`)
	// token is a number with any letters on it ("20s", "10cm"), a word, or one other character.
	token = regexp.MustCompile(`\d+(?:\.\d+)?\p{L}*|\p{L}+(?:['’]\p{L}+)*|\S`)
	digit = regexp.MustCompile(`^\d+(\.\d+)?$`)
)

func wordSet(list string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(list) {
		out[w] = true
	}
	return out
}

var (
	// joins links the two numbers of one amount: "5 to 9".
	joins = wordSet("to or and through")
	// approximately may stand between a number and the word that says what it is: "gusts of up to 50".
	approximately = wordSet("about around near nearly roughly approximately a another maybe up to of -")
	// notSnow right before a number says it is something else.
	notSnow = wordSet("above below down high low highway hwy interstate route day level levels elevation chance odds minus negative number model the these those his")
	// windOrHeight up to four words before a number says it is wind, temperature or elevation.
	windOrHeight = wordSet("gust gusts gusting wind winds highs lows temperature temperatures temps elevation level levels line")
	// amountWords may stand between an amount and what follows it: "10 or more", "10 of new snow".
	amountWords = wordSet("or so more less plus additional extra new fresh of total very good solid full whole heavy light fluffy dense wet dry - +")
	// afterBare are the words that follow an amount which has no unit. A unit or a counted thing is none of them.
	afterBare = wordSet("by at on for from through thru before after between near around across over until till with within into " +
		"if but and when while so then as possible possibly maybe there here snow powder it up again each this next " +
		"tonight overnight today tomorrow " +
		"monday tuesday wednesday thursday friday saturday sunday")
	// afterInches follow "in" when it is short for inches, and not the preposition.
	afterInches = wordSet("of by at on for")
	dayParts    = wordSet("morning afternoon evening")
)

// bareAmount reports whether one sentence holds a snow amount with no unit.
func bareAmount(sentence string, snowSaid bool) bool {
	s := strings.ReplaceAll(thousands.ReplaceAllString(sentence, "$1$2"), "U.S.", "US")
	s = odds.ReplaceAllString(signFraction.ReplaceAllString(s, "$1"), " odds ")
	s = dashRange.ReplaceAllString(clockTime.ReplaceAllString(s, " time "), "$1 to $2")
	dates := datePattern.FindAllStringIndex(s, -1)
	at := token.FindAllStringIndex(s, -1)
	raw := func(i int) string {
		if i < 0 || i >= len(at) {
			return ""
		}
		return s[at[i][0]:at[i][1]]
	}
	word := func(i int) string { return strings.ToLower(raw(i)) }
	isNumber := func(i int) bool {
		// "One" is left out: "the one to watch".
		return digit.MatchString(word(i)) || numberWords[word(i)] >= 2
	}
	for i := 0; i < len(at); i++ {
		if !isNumber(i) {
			continue
		}
		from := i
		for joins[word(i+1)] && isNumber(i+2) {
			i += 2
		}
		// No snow amount reaches 1,000: it is an elevation or a year.
		if n, err := strconv.ParseFloat(word(i), 64); err == nil && n >= 1000 {
			continue
		}
		if slices.ContainsFunc(dates, func(d []int) bool { return at[i][0] >= d[0] && at[i][0] < d[1] }) {
			continue
		}
		before := from - 1
		if word(before) == "of" && word(before-1) == "out" || word(before) == "in" && isNumber(before-1) {
			continue
		}
		for approximately[word(before)] {
			before--
		}
		if notSnow[word(before)] || raw(before) == "I" || raw(before) == "US" ||
			windOrHeight[word(from-1)] || windOrHeight[word(from-2)] || windOrHeight[word(from-3)] || windOrHeight[word(from-4)] {
			continue
		}
		next := i + 1
		for {
			if word(next) == "and" && (word(next+1) == "a" || word(next+1) == "one") && (word(next+2) == "half" || word(next+2) == "quarter") {
				next += 3
				continue
			}
			if !amountWords[word(next)] {
				break
			}
			next++
		}
		switch w := word(next); {
		case snowSaid:
			if w == "snow" || w == "powder" {
				return true
			}
		case w == "":
			return true
		case w == "in":
			inches := word(next+1) == "" || afterInches[word(next+1)] || !isWord(word(next+1)) && !isNumber(next+1)
			timeOfDay := word(next+1) == "the" && dayParts[word(next+2)]
			if !inches && !timeOfDay && !isNumber(next+1) {
				return true
			}
		case !isWord(w):
			// Inch marks, degrees, percent and fractions are units or not amounts; other punctuation ends one.
			if !strings.ContainsAny(w, `"”″°%/'’`) {
				return true
			}
		case afterBare[w]:
			return true
		}
	}
	return false
}

// isWord reports whether a token starts with a letter or a digit.
func isWord(t string) bool {
	r, _ := utf8.DecodeRuneInString(t)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
