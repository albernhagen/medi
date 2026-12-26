package avcan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PointForecastResponse is Avalanche Canada's forecast for a point
// (GET /forecasts/en/products/point). Outside its zones the API answers 200 with every text field
// empty and the lists null: a blank ID means the point is not covered.
type PointForecastResponse struct {
	ID            string         `json:"id"`
	URL           string         `json:"url"`
	Area          Area           `json:"area"`
	Owner         Value          `json:"owner"`
	Notifications []Notification `json:"notifications"`
	Report        Report         `json:"report"`
}

// Area is the forecast area.
type Area struct {
	ID string `json:"id"`
}

// Value is Avalanche Canada's common {value, display} pair: a code and its words.
type Value struct {
	Value   string `json:"value"`
	Display string `json:"display"`
}

// Notification is a note on the forecast. Type "spaw" is a special public avalanche warning.
type Notification struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

// Report is the forecast itself.
type Report struct {
	Title                  string         `json:"title"`
	Forecaster             string         `json:"forecaster"`
	DateIssued             Time           `json:"dateIssued"`
	ValidUntil             Time           `json:"validUntil"`
	Timezone               string         `json:"timezone"`
	Highlights             string         `json:"highlights"`
	Confidence             *Confidence    `json:"confidence"`
	Summaries              []Summary      `json:"summaries"`
	DangerRatings          []DangerRating `json:"dangerRatings"`
	Problems               []Problem      `json:"problems"`
	TerrainAndTravelAdvice []string       `json:"terrainAndTravelAdvice"`
	Message                string         `json:"message"`
}

// Confidence is the forecaster's confidence in the forecast.
type Confidence struct {
	Rating Value `json:"rating"`
}

// Summary is one of the forecast's texts, such as the avalanche or snowpack summary.
type Summary struct {
	Type    Value  `json:"type"`
	Content string `json:"content"`
}

// DangerRating is one day's danger by elevation band.
type DangerRating struct {
	Date    DangerDate `json:"date"`
	Ratings struct {
		Alp BandRating `json:"alp"`
		Tln BandRating `json:"tln"`
		Btl BandRating `json:"btl"`
	} `json:"ratings"`
}

// DangerDate is the day a rating is for.
type DangerDate struct {
	Value   Time   `json:"value"`
	Display string `json:"display"`
}

// BandRating is one band's rating. Display is the band's name, such as "Alpine".
type BandRating struct {
	Display string `json:"display"`
	Rating  Value  `json:"rating"`
}

// Problem is one avalanche problem.
type Problem struct {
	Type    Value  `json:"type"`
	Comment string `json:"comment"`
	Data    struct {
		Elevations []Value `json:"elevations"`
		Aspects    []Value `json:"aspects"`
		// AspectElevations are plain codes, such as "nw_alp", not Values like the two lists above.
		AspectElevations []string `json:"aspectElevations"`
		Likelihood       Value    `json:"likelihood"`
		ExpectedSize     struct {
			Min Text `json:"min"`
			Max Text `json:"max"`
		} `json:"expectedSize"`
	} `json:"data"`
}

// Time reads an RFC 3339 time, with or without fractions of a second. An empty string or null is
// the zero time, as the API sends for a point outside its zones.
type Time struct {
	time.Time
}

func (t *Time) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if strings.TrimSpace(s) == "" {
		t.Time = time.Time{}
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fmt.Errorf("avalanche canada time %q: %w", s, err)
	}
	t.Time = parsed
	return nil
}

// Text reads a JSON string or number as text, such as a size of "1.5" or 1.5. Null is empty.
type Text string

func (t *Text) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		*t = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*t = Text(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*t = Text(n.String())
	return nil
}
