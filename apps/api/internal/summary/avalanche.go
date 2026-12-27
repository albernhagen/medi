package summary

import (
	"time"

	"medi/internal/avalanche"
)

// mapAvalanche keeps the forecast's ratings, times, problems and text, with the text marked untrusted
// and cut at its limits.
func mapAvalanche(f *avalanche.AvalancheForecast) AvalancheSection {
	s := AvalancheSection{
		Source:           label(f.Source.Name),
		CenterID:         label(f.Center.Id),
		Center:           label(f.Center.Name),
		ZoneID:           label(f.Zone.Id),
		Zone:             label(f.Zone.Name),
		URL:              link(f.ForecastURL),
		Kind:             label(string(f.Kind)),
		LinkOnly:         f.LinkOnly,
		Expired:          f.Expired,
		PublishedAt:      timeOrNil(f.PublishedTime),
		ExpiresAt:        timeOrNil(f.ExpiresTime),
		Confidence:       plainText(f.Confidence, MaxShortTextRunes),
		DangerRatings:    []DangerDay{},
		Problems:         []Problem{},
		BottomLine:       htmlText(f.BottomLine, MaxForecastTextRunes),
		HazardDiscussion: htmlText(f.HazardDiscussion, MaxForecastTextRunes),
		Summaries:        []TitledText{},
		Notices:          []NoticeText{},
		TravelAdvice:     []*Text{},
		Message:          htmlText(f.Message, MaxForecastTextRunes),
	}
	if s.Source == "" {
		s.Source = "avalanche.org"
	}
	if f.OverallDanger.Rated() {
		s.OverallDanger = f.OverallDanger.String()
	}
	if f.OtherForecast != nil {
		s.OtherForecast = &ForecastLink{Name: label(f.OtherForecast.Name), URL: link(f.OtherForecast.URL)}
	}
	for i, r := range f.DangerRatings {
		if i == MaxDangerRatings {
			break
		}
		s.DangerRatings = append(s.DangerRatings, DangerDay{
			Date:     label(r.Date),
			ValidDay: label(r.ValidDay),
			DayName:  label(r.DayName),
			Upper:    band(r.Upper, r.UpperDetail),
			Middle:   band(r.Middle, r.MiddleDetail),
			Lower:    band(r.Lower, r.LowerDetail),
		})
	}
	for i, p := range f.Problems {
		if i == MaxProblems {
			s.ProblemsCut = true
			break
		}
		s.Problems = append(s.Problems, mapProblem(p))
	}
	for i, t := range f.Summaries {
		if i == MaxSummaries {
			break
		}
		s.Summaries = append(s.Summaries, TitledText{
			Title: plainText(t.Title, MaxShortTextRunes),
			Body:  htmlText(t.Content, MaxForecastTextRunes),
		})
	}
	for i, n := range f.Notices {
		if i == MaxNotices {
			break
		}
		s.Notices = append(s.Notices, NoticeText{Kind: label(string(n.Kind)), Text: htmlText(n.Content, MaxProblemTextRunes)})
	}
	for i, a := range f.TravelAdvice {
		if i == MaxTravelAdvice {
			break
		}
		if t := plainText(a, MaxShortTextRunes); t != nil {
			s.TravelAdvice = append(s.TravelAdvice, t)
		}
	}
	return s
}

func band(level avalanche.DangerLevel, detail avalanche.BandDetail) Band {
	state := avalanche.BandState(level, detail)
	b := Band{State: string(state), Name: level.String()}
	if state == avalanche.StateRated && level.Rated() {
		b.Level = int(level)
	} else if detail.Display != "" {
		b.Name = label(detail.Display)
	}
	return b
}

func mapProblem(p avalanche.AvalancheProblem) Problem {
	out := Problem{
		Rank:       p.Rank,
		Name:       label(p.Name),
		Locations:  labels(p.Location, maxLocations),
		Discussion: htmlText(p.Discussion, MaxProblemTextRunes),
	}
	out.LocationsCut = len(out.Locations) < len(p.Location)
	switch {
	case p.LikelihoodText != "":
		out.Likelihood = label(p.LikelihoodText)
	case p.Likelihood != 0:
		out.Likelihood = p.Likelihood.String()
	}
	// A size of 0 means the center gave none.
	if p.Size.Min > 0 {
		out.SizeMin = &p.Size.Min
	}
	if p.Size.Max > 0 {
		out.SizeMax = &p.Size.Max
	}
	return out
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}
