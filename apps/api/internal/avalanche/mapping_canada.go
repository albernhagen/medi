package avalanche

import (
	"medi/internal/providers/avcan"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// AvalancheCanadaName and AvalancheCanadaURL credit Avalanche Canada, as its data sharing policy
	// asks (https://avalanche.ca/data-sharing-policy).
	AvalancheCanadaName = "Avalanche Canada"
	AvalancheCanadaURL  = "https://avalanche.ca/"
)

// canadaLevels maps Avalanche Canada's rated values to the danger scale. Any other value is a state.
var canadaLevels = map[string]DangerLevel{
	"low":          DangerLow,
	"moderate":     DangerModerate,
	"considerable": DangerConsiderable,
	"high":         DangerHigh,
	"extreme":      DangerExtreme,
}

// canadaAspects maps Avalanche Canada's aspect codes to the words avalanche.org uses.
var canadaAspects = map[string]string{
	"n": "north", "ne": "northeast", "e": "east", "se": "southeast",
	"s": "south", "sw": "southwest", "w": "west", "nw": "northwest",
}

// canadaElevations maps alp, tln and btl to Medi's upper, middle and lower bands.
var canadaElevations = map[string]string{"alp": "upper", "tln": "middle", "btl": "lower"}

// canadaCovers reports whether Avalanche Canada's answer is a forecast. A blank id means the point
// is outside its zones.
func canadaCovers(resp *avcan.PointForecastResponse) bool {
	return resp != nil && strings.TrimSpace(resp.ID) != ""
}

// mapCanadaForecast translates Avalanche Canada's point forecast into the domain model. now decides
// expiry and which rated days have passed: a day before today, in the forecast's own time zone, is
// dropped so that it never reads as today's. pointZone, the point's own time zone, stands in when the
// forecast names none that is known: in UTC, a North American evening would already be tomorrow and
// drop today's rating. HTML text is passed through SanitizeHTML.
func mapCanadaForecast(resp *avcan.PointForecastResponse, now time.Time, pointZone string) *AvalancheForecast {
	r := resp.Report
	loc, zoneName := time.UTC, "UTC"
	for _, name := range []string{r.Timezone, pointZone} {
		if l, err := time.LoadLocation(name); err == nil && name != "" {
			loc, zoneName = l, name
			break
		}
	}
	forecastURL := HTTPURL(resp.URL)
	if forecastURL == "" {
		forecastURL = AvalancheCanadaURL
	}
	f := &AvalancheForecast{
		Zone: ForecastZone{
			Id:   strings.TrimSpace(resp.Area.ID),
			Name: strings.TrimSpace(r.Title),
			URL:  forecastURL,
		},
		Center: AvalancheCenter{
			Id:   resp.Owner.Value,
			Name: strings.TrimSpace(resp.Owner.Display),
		},
		PublishedTime: r.DateIssued.Time,
		ExpiresTime:   r.ValidUntil.Time,
		Author:        strings.TrimSpace(r.Forecaster),
		BottomLine:    SanitizeHTML(r.Highlights),
		ForecastURL:   forecastURL,
		Expired:       r.ValidUntil.IsZero() || !now.Before(r.ValidUntil.Time),
		Kind:          KindForecast,
		Source:        Source{Name: AvalancheCanadaName, URL: AvalancheCanadaURL},
		TimeZone:      zoneName,
		Message:       SanitizeHTML(r.Message),
		DangerRatings: []DangerRating{},
		Problems:      []AvalancheProblem{},
		TravelAdvice:  []string{},
		Summaries:     []TextSection{},
		Notices:       []Notice{},
	}
	if f.Center.Name == "" {
		f.Center.Name = AvalancheCanadaName
	}
	if f.Center.Id == "" {
		f.Center.Id = "avalanche-canada"
	}
	if f.Center.Id == "avalanche-canada" {
		f.Center.URL = AvalancheCanadaURL
	}
	if c := r.Confidence; c != nil && !strings.EqualFold(c.Rating.Value, "noRating") {
		f.Confidence = strings.TrimSpace(c.Rating.Display)
	}
	for _, advice := range r.TerrainAndTravelAdvice {
		if a := strings.TrimSpace(advice); a != "" {
			f.TravelAdvice = append(f.TravelAdvice, a)
		}
	}
	for _, s := range r.Summaries {
		if content := SanitizeHTML(s.Content); content != "" {
			f.Summaries = append(f.Summaries, TextSection{Title: strings.TrimSpace(s.Type.Display), Content: content})
		}
	}
	for _, n := range resp.Notifications {
		// A Canadian notice is part of the forecast and has no expiry of its own.
		if f.Expired {
			break
		}
		content := SanitizeHTML(n.Content)
		if content == "" {
			continue
		}
		kind := NoticeInfo
		if strings.EqualFold(n.Type, "spaw") {
			kind = NoticeWarning
		}
		f.Notices = append(f.Notices, Notice{Kind: kind, Content: content})
	}

	if !f.Expired {
		today := now.In(loc).Format(time.DateOnly)
		tomorrow := now.In(loc).AddDate(0, 0, 1).Format(time.DateOnly)
		for _, d := range r.DangerRatings {
			date, validDay := "", "later"
			if !d.Date.Value.IsZero() {
				date = d.Date.Value.In(loc).Format(time.DateOnly)
				if date < today {
					continue
				}
				switch date {
				case today:
					validDay = "current"
				case tomorrow:
					validDay = "tomorrow"
				}
			}
			upper, upperDetail := CanadaBand(d.Ratings.Alp)
			middle, middleDetail := CanadaBand(d.Ratings.Tln)
			lower, lowerDetail := CanadaBand(d.Ratings.Btl)
			f.DangerRatings = append(f.DangerRatings, DangerRating{
				ValidDay:     validDay,
				Date:         date,
				DayName:      strings.TrimSpace(d.Date.Display),
				Upper:        upper,
				Middle:       middle,
				Lower:        lower,
				UpperDetail:  upperDetail,
				MiddleDetail: middleDetail,
				LowerDetail:  lowerDetail,
			})
		}
	}
	if len(r.DangerRatings) > 0 {
		first := r.DangerRatings[0].Ratings
		f.BandNames = BandNames{
			Upper:  strings.TrimSpace(first.Alp.Display),
			Middle: strings.TrimSpace(first.Tln.Display),
			Lower:  strings.TrimSpace(first.Btl.Display),
		}
	}

	for i, p := range r.Problems {
		f.Problems = append(f.Problems, mapCanadaProblem(i+1, p))
	}
	return f
}

// CanadaBand returns a band's danger level and detail. A value off the danger scale keeps the
// center's own words and no level.
func CanadaBand(b avcan.BandRating) (DangerLevel, BandDetail) {
	value := strings.ToLower(strings.TrimSpace(b.Rating.Value))
	display := strings.TrimSpace(b.Rating.Display)
	if level, ok := canadaLevels[value]; ok {
		return level, BandDetail{State: StateRated, Display: display}
	}
	switch value {
	case "earlyseason":
		return DangerNone, BandDetail{State: StateEarlySeason, Display: display}
	case "norating", "":
		return DangerNone, BandDetail{State: StateNoRating, Display: display}
	default:
		if display == "" {
			display = b.Rating.Value
		}
		return DangerNone, BandDetail{State: StateUnknown, Display: display}
	}
}

func mapCanadaProblem(rank int, p avcan.Problem) AvalancheProblem {
	problem := AvalancheProblem{
		Name:       strings.TrimSpace(p.Type.Display),
		Rank:       rank,
		Likelihood: ParseLikelihood(p.Data.Likelihood.Value),
		Discussion: SanitizeHTML(p.Comment),
		Location:   CanadaProblemLocations(p),
		Size:       parseSize(nonEmpty(string(p.Data.ExpectedSize.Min), string(p.Data.ExpectedSize.Max))),
	}
	if problem.Name == "" {
		problem.Name = p.Type.Value
	}
	if problem.Likelihood == 0 {
		problem.LikelihoodText = likelihoodWords(p.Data.Likelihood)
	}
	return problem
}

// CanadaProblemLocations returns where a problem is, one aspect and elevation each in avalanche.org's
// words, such as "north upper". A code Medi doesn't know is left out.
func CanadaProblemLocations(p avcan.Problem) []string {
	locations := []string{}
	seen := map[string]bool{}
	add := func(aspect, elevation string) {
		a, okA := canadaAspects[aspect]
		e, okE := canadaElevations[elevation]
		if !okA || !okE {
			return
		}
		key := a + " " + e
		if !seen[key] {
			seen[key] = true
			locations = append(locations, key)
		}
	}
	if len(p.Data.AspectElevations) > 0 {
		for _, ae := range p.Data.AspectElevations {
			aspect, elevation, _ := strings.Cut(strings.ToLower(ae), "_")
			add(aspect, elevation)
		}
	} else {
		for _, e := range p.Data.Elevations {
			for _, a := range p.Data.Aspects {
				add(strings.ToLower(a.Value), strings.ToLower(e.Value))
			}
		}
	}
	return locations
}

func nonEmpty(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// likelihoodWords writes a likelihood the scale has no single value for. Avalanche Canada's
// display text for a range is its raw code, such as "veryLikely_likely", so the code is spelled
// out word by word: "Very likely to likely". Other display text is kept as the center wrote it.
func likelihoodWords(v avcan.Value) string {
	code := strings.TrimSpace(v.Value)
	display := strings.TrimSpace(v.Display)
	if display != "" && display != code {
		return display
	}
	if code == "" {
		return ""
	}
	parts := strings.Split(code, "_")
	for i, part := range parts {
		var b strings.Builder
		for j, r := range part {
			if j > 0 && unicode.IsUpper(r) {
				b.WriteRune(' ')
			}
			b.WriteRune(unicode.ToLower(r))
		}
		parts[i] = b.String()
	}
	words := strings.Join(parts, " to ")
	return strings.ToUpper(words[:1]) + words[1:]
}

// canadaCacheTTL is how long Avalanche Canada's answer is kept: forecastTTL, never past the
// forecast's own expiry, and retryTTL for a failure, a blank answer or an expired forecast.
func canadaCacheTTL(resp *avcan.PointForecastResponse, err error, now time.Time) time.Duration {
	if err != nil || !canadaCovers(resp) || !now.Before(resp.Report.ValidUntil.Time) {
		return retryTTL
	}
	return min(forecastTTL, resp.Report.ValidUntil.Sub(now))
}

// pointKey is the cache key for a point, rounded to about 10 m.
func pointKey(latitude, longitude float64) string {
	return strconv.FormatFloat(latitude, 'f', 4, 64) + "," + strconv.FormatFloat(longitude, 'f', 4, 64)
}
