package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medi/internal/snowmap"
)

// estimateSource is snowSource with an answer for each whole degree of latitude: no data at 54, only a depth
// at 40, a failure at 41, and the day's calls used up at 42.
type estimateSource struct{ snowSource }

func (s *estimateSource) Inches(ctx context.Context, layer snowmap.Layer, latitude, longitude float64) (*float64, error) {
	switch int(latitude) {
	case 54:
		return nil, nil
	case 41:
		return nil, errors.New("status 500 <html>")
	case 42:
		return nil, fmt.Errorf("NOAA's snow service, /identify: %w (5000)", snowmap.ErrDailyCap)
	case 40:
		if layer == snowmap.Water {
			return nil, nil
		}
	}
	return s.snowSource.Inches(ctx, layer, latitude, longitude)
}

func estimateTools(t *testing.T) *snowTools {
	t.Helper()
	tools := newSnowTools(t, nil, nil)
	tools.app.snowMap = snowmap.NewService(&estimateSource{snowSource{depth: ptr(34.2519), water: ptr(11.7323)}}, tools.app.logger, tools.clock)
	return tools
}

func TestGetEstimatedSnow_GivenAPlace_ThenTheSameNumbersAsTheSitesRoute(t *testing.T) {
	tools := estimateTools(t)
	got, failed := tools.call(t, "get_estimated_snow", `{"places":[{"name":"Red Mountain Pass","latitude":37.8989,"longitude":-107.7128}]}`)
	if failed != "" {
		t.Fatal(failed)
	}
	place := toolPlaces(t, got)[0]
	wantFields(t, place, map[string]any{"place": "Red Mountain Pass", "status": "ok", "depthInches": 34.25, "waterInches": 11.73})

	w := tools.send(http.MethodGet, "/snow/map/point?latitude=37.8989&longitude=-107.7128", tools.firebaseToken("friend@example.com"), "", "")
	site := estimateBody(t, w)
	for _, k := range []string{"depthInches", "waterInches", "depthValidAt", "waterValidAt"} {
		if place[k] == nil || place[k] != site[k] {
			t.Errorf("%s = %v, the site's is %v", k, place[k], site[k])
		}
	}
	if part(t, got, "source")["url"] != part(t, site, "source")["url"] {
		t.Errorf("source = %v", got["source"])
	}
}

func TestGetEstimatedSnow_GivenPlacesItCantDo_ThenNullWithAReasonAndTheOthersStillAnswer(t *testing.T) {
	got, failed := estimateTools(t).call(t, "get_estimated_snow", `{"places":[{"latitude":54.5,"longitude":-130},{"latitude":40.1,"longitude":-106},
		{"latitude":41.1,"longitude":-106},{"latitude":91,"longitude":0},{"latitude":39.1,"longitude":-106}]}`)
	if failed != "" {
		t.Fatal(failed)
	}
	for i, want := range []struct {
		status, reason string
		depth, water   any
	}{
		{"no_data", "doesn't mean no snow", nil, nil}, {"ok", "no usable value", 34.25, nil}, {"failed", "Ask for this place again", nil, nil},
		{"failed", "latitude must be -90 to 90", nil, nil}, {"ok", "", 34.25, 11.73},
	} {
		place := toolPlaces(t, got)[i]
		wantFields(t, place, map[string]any{"status": want.status, "depthInches": want.depth, "waterInches": want.water})
		reason, _ := place["reason"].(string)
		if !strings.Contains(reason, want.reason) || (reason == "") != (want.reason == "") || strings.Contains(reason, "html") {
			t.Errorf("place %d: reason = %q, want %q", i, reason, want.reason)
		}
	}
}

func TestGetEstimatedSnow_GivenTheDaysCallsAreUsedUp_ThenItSaysWhenTheyStartAgain(t *testing.T) {
	got, failed := estimateTools(t).call(t, "get_estimated_snow", `{"places":[{"latitude":42.1,"longitude":-106}]}`)
	if failed != "" {
		t.Fatal(failed)
	}
	place := toolPlaces(t, got)[0]
	wantFields(t, place, map[string]any{"status": "failed", "depthInches": nil, "waterInches": nil})
	if reason, _ := place["reason"].(string); !strings.Contains(reason, "until 00:00 UTC") || strings.Contains(reason, "in a minute") || strings.Contains(reason, "identify") {
		t.Errorf("reason = %q, want that the day's calls are used up until 00:00 UTC", reason)
	}
}

func TestGetEstimatedSnow_GivenNoneOrElevenPlaces_ThenRefused(t *testing.T) {
	tools := estimateTools(t)
	for _, arguments := range []string{`{"places":[]}`, passArguments(11)} {
		if _, failed := tools.call(t, "get_estimated_snow", arguments); !strings.Contains(failed, "1 to 10 places") {
			t.Errorf("failed = %q", failed)
		}
	}
}

func estimateBody(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return body
}
