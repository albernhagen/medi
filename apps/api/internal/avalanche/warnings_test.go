package avalanche

import (
	"errors"
	"medi/internal/providers/nac"
	"reflect"
	"testing"
	"time"
)

// warningAnswer is a made-up product answer in the layout avalanche.org's forecasts have. A live
// warning's own answer has not been recorded (MEDI-165).
func warningAnswer(product string, expires time.Time) *nac.WarningResponse {
	return &nac.WarningResponse{
		Id: 7, ProductType: product, ExpiresTime: expires,
		BottomLine:       `<p onclick="x()">Avoid avalanche terrain.</p><script>x()</script>`,
		HazardDiscussion: "Heavy snow and wind.",
	}
}

const warningText = "<p>Avoid avalanche terrain.</p><br><br>Heavy snow and wind."

// flaggedLayer is the recorded map layer with the Aspen zone's product set. As recorded it is "warning".
func flaggedLayer(t *testing.T, product string) *countingMapLayer {
	t.Helper()
	ml := loadMapLayerSnapshot(t)
	nac.FindZone(aspenLat, aspenLon, ml).Properties.Warning.Product = product
	return &countingMapLayer{resp: ml}
}

func TestZoneNotices_GivenTheRecordedMapLayersWarning_ThenItShowsWithTheCentersCleanedText(t *testing.T) {
	fc := loadForecastSnapshot(t)
	fp := &countingForecast{resp: fc, warning: warningAnswer("warning", fc.ExpiresTime)}
	svc := newTestService(&countingMapLayer{resp: loadMapLayerSnapshot(t)}, fp, &fakeClock{t: fc.PublishedTime})
	for range 2 {
		got, err := svc.GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatal(err)
		}
		if want := []Notice{{Kind: NoticeWarning, ID: "7", Content: warningText}}; !reflect.DeepEqual(got.Notices, want) {
			t.Fatalf("notices = %+v, want %+v", got.Notices, want)
		}
	}
	if fp.warningCalls != 1 || fp.warningAsked != "warning" {
		t.Errorf("asked %d times for %q, want once for the map's product", fp.warningCalls, fp.warningAsked)
	}
}

func TestZoneNotices_GivenEachProduct_ThenItsOwnKind(t *testing.T) {
	fc := loadForecastSnapshot(t)
	for product, want := range map[string]NoticeKind{
		"warning": NoticeWarning, "Watch": NoticeWatch, "special": NoticeSpecial, "special_bulletin": NoticeSpecial,
	} {
		fp := &countingForecast{resp: fc, warning: warningAnswer(product, fc.ExpiresTime)}
		got, err := newTestService(flaggedLayer(t, product), fp, &fakeClock{t: fc.PublishedTime}).GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Notices) != 1 || got.Notices[0].Kind != want || got.Notices[0].Content != warningText {
			t.Errorf("%s: notices = %+v, want kind %s", product, got.Notices, want)
		}
	}
}

func TestZoneNotices_GivenNoneOrAnUnknownProduct_ThenNoNoticeAndNoRequest(t *testing.T) {
	fc := loadForecastSnapshot(t)
	for _, product := range []string{"", "synopsis"} {
		fp := &countingForecast{resp: fc}
		got, err := newTestService(flaggedLayer(t, product), fp, &fakeClock{t: fc.PublishedTime}).GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Notices) != 0 || fp.warningCalls != 0 {
			t.Errorf("%q: notices = %+v after %d requests, want none", product, got.Notices, fp.warningCalls)
		}
	}
}

func TestZoneNotices_GivenTheTextCantBeRead_ThenTheWarningStaysWithoutIt(t *testing.T) {
	fc := loadForecastSnapshot(t)
	for name, tc := range map[string]struct {
		fp *countingForecast
		id string
	}{
		"the request fails":         {&countingForecast{resp: fc, warningErr: errors.New("connection refused")}, ""},
		"an empty answer":           {&countingForecast{resp: fc, warning: &nac.WarningResponse{}}, ""},
		"the forecast comes back":   {&countingForecast{resp: fc, warning: warningAnswer("forecast", fc.ExpiresTime)}, ""},
		"an answer with no wording": {&countingForecast{resp: fc, warning: &nac.WarningResponse{Id: 7, ProductType: "warning"}}, "7"},
	} {
		fp := tc.fp
		got, err := newTestService(flaggedLayer(t, "warning"), fp, &fakeClock{t: fc.PublishedTime}).GetForecast(aspenLat, aspenLon)
		if err != nil {
			t.Fatalf("%s: the forecast failed with its warning: %v", name, err)
		}
		if want := []Notice{{Kind: NoticeWarning, ID: tc.id}}; !reflect.DeepEqual(got.Notices, want) {
			t.Errorf("%s: notices = %+v, want %+v", name, got.Notices, want)
		}
	}
}

func TestZoneNotices_GivenItsOwnExpiry_ThenItEndsThenAndCanOutlastTheForecast(t *testing.T) {
	fc := loadForecastSnapshot(t)
	// Ends at an odd minute, so a copy kept for the full 15 minutes would outlast it.
	ends := fc.ExpiresTime.Add(time.Hour + 5*time.Minute)
	clock := &fakeClock{t: ends.Add(-time.Minute)}
	svc := newTestService(flaggedLayer(t, "warning"), &countingForecast{resp: fc, warning: warningAnswer("warning", ends)}, clock)
	got, err := svc.GetForecast(aspenLat, aspenLon)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Expired || len(got.Notices) != 1 {
		t.Errorf("before the warning ends: expired=%v notices=%+v, want an expired forecast and one warning", got.Expired, got.Notices)
	}
	if g := Glance(got, nil); g.Status != GlanceExpired || !g.Warning {
		t.Errorf("before the warning ends: glance = %+v, want expired with a warning", g)
	}
	clock.t = ends
	if got, err = svc.GetForecast(aspenLat, aspenLon); err != nil {
		t.Fatal(err)
	}
	if len(got.Notices) != 0 {
		t.Errorf("once the warning ends: notices = %+v, want none", got.Notices)
	}
	if g := Glance(got, nil); g.Status != GlanceExpired || g.Warning {
		t.Errorf("once the warning ends: glance = %+v, want expired with no warning", g)
	}
}

func TestGetZoneWarning_GivenAFailure_ThenItIsAskedAgainAfterAMinute(t *testing.T) {
	fc := loadForecastSnapshot(t)
	clock := &fakeClock{t: fc.PublishedTime}
	fp := &countingForecast{resp: fc, warningErr: errors.New("connection refused")}
	svc := newTestService(flaggedLayer(t, "warning"), fp, clock)
	for _, step := range []time.Duration{0, retryTTL - time.Second, time.Second} {
		clock.t = clock.t.Add(step)
		if _, err := svc.GetForecast(aspenLat, aspenLon); err != nil {
			t.Fatal(err)
		}
	}
	if fp.warningCalls != 2 {
		t.Errorf("asked %d times, want 2", fp.warningCalls)
	}
}
