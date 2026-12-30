package openmeteo

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// forecastAnswer names the forecast request's answers in errors and Store keys.
const forecastAnswer = "forecast"

// RoundedPoint is a point the way every cached request sends it: hundredths of a degree, about 1.1 km.
type RoundedPoint struct {
	LatE2, LonE2 int64
}

// RoundPoint rounds a point.
func RoundPoint(latitude, longitude float64) RoundedPoint {
	return RoundedPoint{LatE2: int64(math.Round(latitude * 100)), LonE2: int64(math.Round(longitude * 100))}
}

// Latitude is the rounded latitude in degrees.
func (p RoundedPoint) Latitude() float64 { return float64(p.LatE2) / 100 }

// Longitude is the rounded longitude in degrees.
func (p RoundedPoint) Longitude() float64 { return float64(p.LonE2) / 100 }

// storeKeyPrefix is how every Store key for the point starts; it ends with "|".
func (p RoundedPoint) storeKeyPrefix(what string) string {
	return fmt.Sprintf("%s|%s|lat=%d|lon=%d|", storeKeyVersion, what, p.LatE2, p.LonE2)
}

// ForecastKeyPrefix is how the Store key of every forecast saved for the point starts, whatever its
// elevation, days, time zone, variables or models. It ends with "|".
func (p RoundedPoint) ForecastKeyPrefix() string { return p.storeKeyPrefix(forecastAnswer) }

// DecodeForecast reads a forecast answer from a Store, with its fetch time.
func DecodeForecast(answer StoredAnswer) (*ForecastAPIResponse, error) {
	resp := new(ForecastAPIResponse)
	if err := json.Unmarshal(answer.Body, resp); err != nil {
		return nil, fmt.Errorf("the saved forecast does not decode: %w", err)
	}
	if resp.Timezone == "" || len(resp.Hourly.Time) == 0 {
		return nil, errors.New("the saved forecast has no time zone or no hours")
	}
	resp.FetchedAt = answer.FetchedAt.UTC()
	return resp, nil
}
