package avalanche

import (
	"encoding/json"
	"medi/internal/providers/nac"
	"strconv"
	"time"
)

// AvalancheOrgURL is avalanche.org's public site.
const AvalancheOrgURL = "https://avalanche.org/"

// mapForecastResponse translates a NAC ForecastResponse into a provider-agnostic
// AvalancheForecast domain model. now decides whether the forecast has expired:
// an expired forecast, or one with no expiry time, keeps its text but no danger
// ratings. HTML text fields are passed through SanitizeHTML.
func mapForecastResponse(zone *nac.MapLayerFeature, resp *nac.ForecastResponse, now time.Time) *AvalancheForecast {
	forecast := &AvalancheForecast{
		Zone: ForecastZone{
			Id:   strconv.Itoa(zone.Id),
			Name: zone.Properties.Name,
			URL:  httpURL(zone.Properties.Link),
		},
		Center: AvalancheCenter{
			Id:    resp.AvalancheCenter.Id,
			Name:  resp.AvalancheCenter.Name,
			URL:   httpURL(resp.AvalancheCenter.Url),
			City:  resp.AvalancheCenter.City,
			State: resp.AvalancheCenter.State,
		},
		PublishedTime:    resp.PublishedTime,
		ExpiresTime:      resp.ExpiresTime,
		Author:           resp.Author,
		BottomLine:       SanitizeHTML(resp.BottomLine),
		HazardDiscussion: SanitizeHTML(resp.HazardDiscussion),
		ForecastURL:      httpURL(zone.Properties.Link),
		Source:           Source{Name: "avalanche.org", URL: AvalancheOrgURL},
		Expired:          resp.ExpiresTime.IsZero() || !now.Before(resp.ExpiresTime),
	}

	// Map the forecast zone state from the response if available
	if len(resp.ForecastZone) > 0 {
		for _, fz := range resp.ForecastZone {
			if fz.Id == zone.Id {
				forecast.Zone.State = fz.State
				if u := httpURL(fz.Url); u != "" {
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
			MediaURL:   httpURL(extractMediaURL(p.Media.Url)),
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
