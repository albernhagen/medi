package avalanche

import (
	"encoding/json"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
	"strconv"
	"time"
)

// AvalancheOrgURL is avalanche.org's public site.
const AvalancheOrgURL = "https://avalanche.org/"

// AvalancheOrgName credits avalanche.org. It is part of a summary's share key, so changing it orphans the
// stored summaries.
const AvalancheOrgName = "avalanche.org"

// mapForecastResponse translates a NAC ForecastResponse into a provider-agnostic
// AvalancheForecast domain model. now decides whether the forecast has expired:
// an expired forecast, or one with no expiry time, keeps its text but no danger
// ratings. HTML text fields are passed through SanitizeHTML.
func mapForecastResponse(zone *nac.MapLayerFeature, resp *nac.ForecastResponse, now time.Time) *AvalancheForecast {
	forecast := &AvalancheForecast{
		Zone: ForecastZone{
			Id:   strconv.Itoa(zone.Id),
			Name: zone.Properties.Name,
			URL:  HTTPURL(zone.Properties.Link),
		},
		Center: AvalancheCenter{
			Id:    resp.AvalancheCenter.Id,
			Name:  resp.AvalancheCenter.Name,
			URL:   HTTPURL(resp.AvalancheCenter.Url),
			City:  resp.AvalancheCenter.City,
			State: resp.AvalancheCenter.State,
		},
		PublishedTime:    resp.PublishedTime,
		ExpiresTime:      resp.ExpiresTime,
		Author:           resp.Author,
		BottomLine:       SanitizeHTML(resp.BottomLine),
		HazardDiscussion: SanitizeHTML(resp.HazardDiscussion),
		ForecastURL:      HTTPURL(zone.Properties.Link),
		Source:           Source{Name: AvalancheOrgName, URL: AvalancheOrgURL},
		Expired:          resp.ExpiresTime.IsZero() || !now.Before(resp.ExpiresTime),
	}

	// Map the forecast zone state from the response if available
	if len(resp.ForecastZone) > 0 {
		for _, fz := range resp.ForecastZone {
			if fz.Id == zone.Id {
				forecast.Zone.State = fz.State
				if u := HTTPURL(fz.Url); u != "" {
					forecast.Zone.URL = u
				}
				break
			}
		}
	}

	// Map danger ratings. An expired forecast's ratings are no longer current.
	if forecast.Expired {
		forecast.DangerRatings = []DangerRating{}
	} else {
		forecast.DangerRatings = mapDangerRatings(resp)
	}

	// Map avalanche problems
	forecast.Problems = mapAvalancheProblems(resp)

	// Judged on the cleaned text: when cleaning leaves no words, there is nothing here to show either.
	forecast.LinkOnly = forecast.BottomLine == "" && forecast.HazardDiscussion == "" &&
		len(forecast.Problems) == 0 && !anyRated(resp)
	if forecast.LinkOnly && !forecast.Expired {
		forecast.OverallDanger = normalizeDangerLevel(zone.Properties.DangerLevel)
	}

	return forecast
}

// mapDangerRatings converts NAC danger entries to domain DangerRating values.
// anyRated reports whether the forecast rates any band on any day.
func anyRated(resp *nac.ForecastResponse) bool {
	for _, r := range mapDangerRatings(resp) {
		if r.Lower.Rated() || r.Middle.Rated() || r.Upper.Rated() {
			return true
		}
	}
	return false
}

func mapDangerRatings(resp *nac.ForecastResponse) []DangerRating {
	ratings := make([]DangerRating, 0, len(resp.Danger))
	for _, d := range resp.Danger {
		ratings = append(ratings, DangerRating{
			ValidDay: d.ValidDay,
			Lower:    normalizeDangerLevel(d.Lower),
			Middle:   normalizeDangerLevel(d.Middle),
			Upper:    normalizeDangerLevel(d.Upper),
		})
	}
	return ratings
}

// mapAvalancheProblems converts NAC avalanche problem entries to domain AvalancheProblem values.
func mapAvalancheProblems(resp *nac.ForecastResponse) []AvalancheProblem {
	problems := make([]AvalancheProblem, 0, len(resp.ForecastAvalancheProblems))
	for _, p := range resp.ForecastAvalancheProblems {
		problem := AvalancheProblem{
			Name:       p.Name,
			Rank:       p.Rank,
			Likelihood: ParseLikelihood(p.Likelihood),
			Discussion: SanitizeHTML(p.Discussion),
			Location:   p.Location,
			Size:       parseSize(p.Size),
			MediaURL:   HTTPURL(extractMediaURL(p.Media.Url)),
		}
		problems = append(problems, problem)
	}
	return problems
}

// parseSize converts a slice of size strings (e.g. ["1", "2.5"]) into an
// AvalancheSize with Min and Max values.
func parseSize(sizes []string) AvalancheSize {
	if len(sizes) == 0 {
		return AvalancheSize{}
	}

	result := AvalancheSize{}
	for i, s := range sizes {
		val, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if i == 0 {
			result.Min = val
			result.Max = val
		} else {
			if val < result.Min {
				result.Min = val
			}
			if val > result.Max {
				result.Max = val
			}
		}
	}
	return result
}

// StoredProblem builds a problem from the source's own codes, as avalanchehistory keeps them. Discussion is not
// kept, so it is empty.
func StoredProblem(name string, rank int, likelihood string, sizes, locations []string) AvalancheProblem {
	p := AvalancheProblem{Name: name, Rank: rank, Likelihood: ParseLikelihood(likelihood), Size: parseSize(nonEmpty(sizes...)), Location: locations}
	if p.Likelihood == 0 {
		p.LikelihoodText = likelihoodWords(avcan.Value{Value: likelihood})
	}
	return p
}

// StoredBand is a band's danger from the level and the source's own value, as avalanchehistory keeps them. A
// value off the danger scale, such as Canada's "earlyseason" and "norating", keeps its own state.
func StoredBand(level int, given string) (DangerLevel, BandDetail) {
	if l := DangerLevel(level); l.Rated() {
		return l, BandDetail{State: StateRated}
	}
	if _, err := strconv.Atoi(given); err == nil {
		return DangerNone, BandDetail{State: StateNoRating} // avalanche.org's 0 and -1
	}
	return CanadaBand(avcan.BandRating{Rating: avcan.Value{Value: given}})
}

// extractMediaURL handles the polymorphic media.url field from NAC.
// It may be a JSON object with size keys (Large, Medium, Original, Thumbnail)
// or a plain JSON string. Returns the Original URL if available.
func extractMediaURL(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	// Try as a struct first (most common case)
	var urlStruct struct {
		Large     string `json:"large"`
		Medium    string `json:"medium"`
		Original  string `json:"original"`
		Thumbnail string `json:"thumbnail"`
	}
	if err := json.Unmarshal(raw, &urlStruct); err == nil && urlStruct.Original != "" {
		return urlStruct.Original
	}

	// Try as a plain string (GNFAC returns this)
	var urlString string
	if err := json.Unmarshal(raw, &urlString); err == nil {
		return urlString
	}

	return ""
}
