//go:build integration

package eccc

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/livetest"
)

func TestMain(m *testing.M) { livetest.Main(m) }

func liveClient() *Client {
	return NewClient(slog.New(slog.NewTextHandler(os.Stderr, nil)), "medi-integration-test")
}

// wantSome fails for every field that is usable in none of the items. A field the source renamed or dropped
// decodes as empty in all of them, while one item without a value is normal.
func wantSome[T any](t *testing.T, items []T, fields map[string]func(T) bool) {
	t.Helper()
	for name, usable := range fields {
		if !slices.ContainsFunc(items, usable) {
			t.Errorf("none of the %d items has a usable %s", len(items), name)
		}
	}
}

func isTime(s string) bool {
	_, err := time.Parse(time.RFC3339, s)
	return err == nil
}

// TestClient_GetCityPages_Integration asks for the towns round Revelstoke and Golden, British Columbia, and
// checks every field the town forecast reads. One request.
func TestClient_GetCityPages_Integration(t *testing.T) {
	west, south, east, north := -118.5, 50.7, -116.5, 51.9
	resp, err := liveClient().GetCityPages(west, south, east, north)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Features) == 0 {
		t.Fatal("no town in the box")
	}
	if err := checkMatched(resp.pageInfo, len(resp.Features)); err != nil {
		t.Error(err)
	}
	var periods []ForecastPeriod
	for _, f := range resp.Features {
		t.Logf("%s: %s, %d periods", f.Properties.Identifier, f.Properties.Name.En, len(f.Properties.ForecastGroup.Forecasts))
		periods = append(periods, f.Properties.ForecastGroup.Forecasts...)
	}
	wantSome(t, resp.Features, map[string]func(CityPageFeature) bool{
		"geometry, longitude first": func(f CityPageFeature) bool {
			at := f.Geometry.Coordinates
			return len(at) >= 2 && at[0] >= west && at[0] <= east && at[1] >= south && at[1] <= north
		},
		"id":          func(f CityPageFeature) bool { return f.ID != "" },
		"identifier":  func(f CityPageFeature) bool { return f.Properties.Identifier != "" },
		"name.en":     func(f CityPageFeature) bool { return f.Properties.Name.En != "" },
		"region.en":   func(f CityPageFeature) bool { return f.Properties.Region.En != "" },
		"lastUpdated": func(f CityPageFeature) bool { return isTime(f.Properties.LastUpdated) },
		"url.en on weather.gc.ca": func(f CityPageFeature) bool {
			return strings.HasPrefix(f.Properties.URL.En, "https://weather.gc.ca/")
		},
		"forecastGroup.timestamp.en": func(f CityPageFeature) bool {
			return isTime(f.Properties.ForecastGroup.Timestamp.En)
		},
	})
	wantSome(t, periods, map[string]func(ForecastPeriod) bool{
		"period.textForecastName.en": func(p ForecastPeriod) bool { return p.Period.TextForecastName.En != "" },
		"period.value.en":            func(p ForecastPeriod) bool { return p.Period.Value.En != "" },
		"textSummary.en":             func(p ForecastPeriod) bool { return p.TextSummary.En != "" },
	})
}

// alertBoxes are asked in turn until one has a warning in force: west, south, east, north. Each is part of
// the country, since an answer for all of it can pass the client's limits.
var alertBoxes = []struct {
	name string
	box  [4]float64
}{
	{"southern British Columbia", [4]float64{-125, 48.5, -114, 54}},
	{"Newfoundland", [4]float64{-59, 46, -52, 52}},
	{"the Maritimes", [4]float64{-67, 44, -59, 48}},
	{"the Prairies", [4]float64{-114, 49, -101, 54}},
	{"southern Ontario", [4]float64{-84, 42, -76, 46}},
}

func inForce(f AlertFeature) bool {
	return !strings.EqualFold(strings.TrimSpace(f.Properties.StatusEn), "ended")
}

func isWarning(f AlertFeature) bool { return strings.EqualFold(f.Properties.AlertType, "warning") }

// TestClient_GetAlerts_Integration checks every field the weather alerts read, on whatever alerts are out.
// The colour is checked when a warning is, since other alerts can have none. At most 6 requests.
func TestClient_GetAlerts_Integration(t *testing.T) {
	c := liveClient()
	var alerts []AlertFeature
	var warnings []AlertFeature
	var box [4]float64
	for _, b := range alertBoxes {
		resp, err := c.GetAlerts(b.box[0], b.box[1], b.box[2], b.box[3])
		if err != nil {
			t.Fatalf("%s: %v", b.name, err)
		}
		if err := checkMatched(resp.pageInfo, len(resp.Features)); err != nil {
			t.Errorf("%s: %v", b.name, err)
		}
		var current, severe []AlertFeature
		for _, f := range resp.Features {
			if inForce(f) {
				current = append(current, f)
				if isWarning(f) {
					severe = append(severe, f)
				}
			}
		}
		t.Logf("%s: %d alerts, %d in force, %d of them warnings", b.name, len(resp.Features), len(current), len(severe))
		if len(current) > 0 && (len(alerts) == 0 || len(severe) > 0) {
			alerts, warnings, box = current, severe, b.box
		}
		if len(warnings) > 0 {
			break
		}
	}
	if len(alerts) == 0 {
		t.Skip("no alert is in force in any box, so there are no fields to check")
	}

	for _, f := range alerts {
		if kind := strings.ToLower(f.Properties.AlertType); !slices.Contains([]string{"warning", "watch", "advisory", "statement"}, kind) {
			t.Errorf("%s: alert_type is %q, which Medi doesn't know", f.ID, kind)
		}
	}
	wantSome(t, alerts, map[string]func(AlertFeature) bool{
		"id":                   func(f AlertFeature) bool { return f.ID != "" },
		"geometry":             func(f AlertFeature) bool { return len(f.Geometry.Polygons) > 0 },
		"alert_name_en":        func(f AlertFeature) bool { return f.Properties.AlertNameEn != "" },
		"alert_text_en":        func(f AlertFeature) bool { return f.Properties.AlertTextEn != "" },
		"publication_datetime": func(f AlertFeature) bool { return isTime(f.Properties.PublicationDatetime) },
		"expiration_datetime":  func(f AlertFeature) bool { return isTime(f.Properties.ExpirationDatetime) },
		"feature_name_en":      func(f AlertFeature) bool { return f.Properties.FeatureNameEn != "" },
		"status_en":            func(f AlertFeature) bool { return f.Properties.StatusEn != "" },
	})
	if len(warnings) > 0 {
		wantSome(t, warnings, map[string]func(AlertFeature) bool{
			"risk_colour_en (yellow, orange or red)": func(f AlertFeature) bool {
				colour := strings.ToLower(strings.TrimSpace(f.Properties.RiskColourEn))
				return slices.Contains([]string{"yellow", "orange", "red"}, colour)
			},
		})
	}

	// An alert may have no end of its event, so the decoded value can't tell a renamed field from an empty one.
	// Ask for the box once more and look for the field itself.
	var raw struct {
		Features []struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"features"`
	}
	if err := c.getJSON(alertPath, fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", box[0], box[1], box[2], box[3]), maxAlertBytes, &raw); err != nil {
		t.Fatal(err)
	}
	for _, f := range raw.Features {
		if _, ok := f.Properties["event_end_datetime"]; ok {
			return
		}
	}
	t.Errorf("none of the %d alerts has an event_end_datetime field", len(raw.Features))
}
