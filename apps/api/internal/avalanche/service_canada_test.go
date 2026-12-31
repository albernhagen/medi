package avalanche

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
	"os"
	"strings"
	"testing"
	"time"
)

// Rogers Pass, in Glacier National Park.
const rogersLat, rogersLon = 51.3014, -117.52

// canadaNow is noon on 2026-12-26 in Vancouver.
var canadaNow = time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)

func loadCanadaSnapshot(t *testing.T, name string) *avcan.PointForecastResponse {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var resp avcan.PointForecastResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatal(err)
	}
	return &resp
}

type fakeCanada struct {
	resp  *avcan.PointForecastResponse
	err   error
	calls int
}

func (f *fakeCanada) GetPointForecast(_, _ float64) (*avcan.PointForecastResponse, error) {
	f.calls++
	return f.resp, f.err
}

type fakeTimezone string

func (z fakeTimezone) GetTimezone(_, _ float64) (string, error) { return string(z), nil }

type brokenTimezone struct{}

func (brokenTimezone) GetTimezone(_, _ float64) (string, error) {
	return "", errors.New("time zone lookup failed")
}

// squareLayer is an avalanche.org zone map with one square zone around a point.
func squareLayer(t *testing.T, lat, lon float64) *nac.MapLayerResponse {
	t.Helper()
	geo := `{"type":"FeatureCollection","features":[{"id":77,"type":"Feature","properties":{
		"name":"Border Zone","center_id":"XX","link":"https://example.org/border","off_season":false},
		"geometry":{"type":"Polygon","coordinates":[[[LON0,LAT0],[LON1,LAT0],[LON1,LAT1],[LON0,LAT1],[LON0,LAT0]]]}}]}`
	r := strings.NewReplacer("LON0", ftoa(lon-0.5), "LON1", ftoa(lon+0.5), "LAT0", ftoa(lat-0.5), "LAT1", ftoa(lat+0.5))
	var layer nac.MapLayerResponse
	if err := json.Unmarshal([]byte(r.Replace(geo)), &layer); err != nil {
		t.Fatal(err)
	}
	return &layer
}

func ftoa(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func canadaService(ml MapLayerProvider, fp ForecastProvider, ca CanadaForecastProvider, tz TimezoneProvider) *avalancheService {
	s := newAvalancheService(slog.New(slog.NewTextHandler(io.Discard, nil)), ml, fp, func() time.Time { return canadaNow })
	s.canadaProvider = ca
	s.tz = tz
	return s
}

func TestCanada_GivenAPointInAZone_ThenEveryPartOfTheForecastIsReturned(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	fp := &countingForecastProvider{}
	svc := canadaService(&mockMapLayerProvider{response: &nac.MapLayerResponse{}}, fp, ca, fakeTimezone("America/Vancouver"))

	f, err := svc.GetForecast(rogersLat, rogersLon)
	if err != nil {
		t.Fatal(err)
	}
	if fp.calls != 0 {
		t.Errorf("avalanche.org forecast asked %d times, want 0", fp.calls)
	}
	if f.Source.Name != "Avalanche Canada" || f.Center.Name != "Parks Canada" || f.Center.Id != "parks-glacier" {
		t.Errorf("source=%q center=%q/%q", f.Source.Name, f.Center.Id, f.Center.Name)
	}
	if f.Zone.Name != "Glacier National Park" || f.ForecastURL != "https://avalanche.ca/forecasts/glacier" {
		t.Errorf("zone=%q url=%q", f.Zone.Name, f.ForecastURL)
	}
	if f.Expired || f.PublishedTime.IsZero() || f.ExpiresTime.IsZero() {
		t.Errorf("expired=%v issued=%v expires=%v", f.Expired, f.PublishedTime, f.ExpiresTime)
	}
	if f.BandNames != (BandNames{Upper: "Alpine", Middle: "Treeline", Lower: "Below Treeline"}) {
		t.Errorf("band names = %+v", f.BandNames)
	}
	if f.Confidence != "" {
		t.Errorf("confidence = %q, want none for noRating", f.Confidence)
	}
	if len(f.TravelAdvice) != 2 || f.TravelAdvice[0] != "Avoid avalanche terrain." {
		t.Errorf("travel advice = %q", f.TravelAdvice)
	}
	if len(f.Summaries) != 3 || f.Summaries[1].Title != "Snowpack Summary" || strings.Contains(f.Summaries[1].Content, "onclick") {
		t.Errorf("summaries = %+v", f.Summaries)
	}
	if strings.Contains(f.BottomLine, "script") || !strings.Contains(f.BottomLine, "Storm slabs are reactive.") {
		t.Errorf("bottom line = %q", f.BottomLine)
	}
	if len(f.Notices) != 2 || f.Notices[0].Kind != NoticeWarning || f.Notices[1].Kind != NoticeInfo {
		t.Errorf("notices = %+v", f.Notices)
	}

	// Friday, the 25th, has passed in Vancouver: it is dropped, so no old day reads as today.
	if len(f.DangerRatings) != 2 {
		t.Fatalf("days = %d, want 2", len(f.DangerRatings))
	}
	sat, sun := f.DangerRatings[0], f.DangerRatings[1]
	if sat.Date != "2026-12-26" || sat.ValidDay != "current" || sat.DayName != "Saturday" {
		t.Errorf("first day = %q %q %q", sat.Date, sat.ValidDay, sat.DayName)
	}
	if sun.Date != "2026-12-27" || sun.ValidDay != "tomorrow" {
		t.Errorf("second day = %q %q", sun.Date, sun.ValidDay)
	}
	if sat.Upper != DangerConsiderable || sat.UpperDetail != (BandDetail{State: StateRated, Display: "3 - Considerable"}) {
		t.Errorf("upper = %v %+v", sat.Upper, sat.UpperDetail)
	}
	if sat.Middle != DangerNone || sat.MiddleDetail.State != StateEarlySeason {
		t.Errorf("middle = %v %+v, want early season and no level", sat.Middle, sat.MiddleDetail)
	}
	if sat.Lower != DangerNone || sat.LowerDetail != (BandDetail{State: StateUnknown, Display: "Spring"}) {
		t.Errorf("lower = %v %+v, want an unknown state with its own words", sat.Lower, sat.LowerDetail)
	}
	if sun.Upper.Rated() || sun.UpperDetail.State != StateNoRating {
		t.Errorf("sunday upper = %v %+v", sun.Upper, sun.UpperDetail)
	}

	if len(f.Problems) != 1 {
		t.Fatalf("problems = %d", len(f.Problems))
	}
	p := f.Problems[0]
	if p.Name != "Storm Slab" || p.Rank != 1 || p.Likelihood != 0 || p.LikelihoodText != "Very likely to likely" {
		t.Errorf("problem = %+v", p)
	}
	if p.Size != (AvalancheSize{Min: 1, Max: 3.5}) {
		t.Errorf("size = %+v", p.Size)
	}
	if strings.Join(p.Location, ",") != "north upper,northwest middle" {
		t.Errorf("locations = %q", p.Location)
	}
}

func TestCanada_GivenNoSourceCoversThePoint_ThenNoZone(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_not_covered_response.json")}
	svc := canadaService(&mockMapLayerProvider{response: &nac.MapLayerResponse{}}, &countingForecastProvider{}, ca, fakeTimezone("America/Edmonton"))

	// Calgary.
	_, err := svc.GetForecast(51.05, -114.07)
	if !errors.Is(err, ErrNoZone) || errors.Is(err, ErrSourceFailed) {
		t.Fatalf("error = %v, want ErrNoZone", err)
	}
}

func TestCanada_GivenAvalancheCanadaFails_ThenTheSourceFailed(t *testing.T) {
	ca := &fakeCanada{err: errors.New("status 403")}
	svc := canadaService(&mockMapLayerProvider{response: &nac.MapLayerResponse{}}, &countingForecastProvider{}, ca, fakeTimezone("America/Vancouver"))

	_, err := svc.GetForecast(rogersLat, rogersLon)
	if !errors.Is(err, ErrSourceFailed) {
		t.Fatalf("error = %v, want ErrSourceFailed", err)
	}
}

func TestCanada_GivenAvalancheOrgIsDown_ThenACanadianPointStillGetsItsForecast(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	svc := canadaService(&mockMapLayerProvider{err: errors.New("down")}, &countingForecastProvider{}, ca, fakeTimezone("America/Vancouver"))

	f, err := svc.GetForecast(rogersLat, rogersLon)
	if err != nil || f.Source.Name != AvalancheCanadaName {
		t.Fatalf("forecast = %v, %v", f, err)
	}
}

func TestCanada_GivenBothCoverACanadianPoint_ThenTheCanadianForecastLinksTheOther(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	fp := &countingForecastProvider{}
	svc := canadaService(&mockMapLayerProvider{response: squareLayer(t, rogersLat, rogersLon)}, fp, ca, fakeTimezone("America/Vancouver"))

	f, err := svc.GetForecast(rogersLat, rogersLon)
	if err != nil {
		t.Fatal(err)
	}
	if f.Source.Name != AvalancheCanadaName || fp.calls != 0 {
		t.Errorf("source = %q, avalanche.org asked %d times", f.Source.Name, fp.calls)
	}
	if f.OtherForecast == nil || f.OtherForecast.URL != "https://example.org/border" {
		t.Errorf("other forecast = %+v, want the avalanche.org zone's link", f.OtherForecast)
	}
}

func TestCanada_GivenAUSPointInAZone_ThenAvalancheCanadaIsNotAsked(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	fp := &countingForecastProvider{err: errors.New("stop here")}
	svc := canadaService(&mockMapLayerProvider{response: squareLayer(t, 48.9, -120)}, fp, ca, fakeTimezone("America/Los_Angeles"))

	_, _ = svc.GetForecast(48.9, -120)
	if ca.calls != 0 || fp.calls != 1 {
		t.Errorf("avalanche canada asked %d times, avalanche.org %d; want 0 and 1", ca.calls, fp.calls)
	}
}

func TestCanada_GivenAPointOutsideCanadaWithNoZone_WhenAvalancheCanadaIsDown_ThenNoZoneAndItIsNotAsked(t *testing.T) {
	ca := &fakeCanada{err: errors.New("status 500")}
	svc := canadaService(&mockMapLayerProvider{response: &nac.MapLayerResponse{}}, &countingForecastProvider{}, ca, fakeTimezone("America/New_York"))

	// Miami.
	_, err := svc.GetForecast(25.8, -80.2)
	if !errors.Is(err, ErrNoZone) || ca.calls != 0 {
		t.Errorf("error = %v, calls = %d; want ErrNoZone and 0", err, ca.calls)
	}
}

func TestCanada_GivenTheTimeZoneLookupFails_ThenAvalancheCanadaIsAskedWhereAvalancheOrgHasNoZone(t *testing.T) {
	noZones := &mockMapLayerProvider{response: &nac.MapLayerResponse{}}

	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	f, err := canadaService(noZones, &countingForecastProvider{}, ca, brokenTimezone{}).GetForecast(51.3, -117.52)
	if err != nil || f.Source.Name != "Avalanche Canada" {
		t.Errorf("forecast = %+v, error = %v; want Avalanche Canada's", f, err)
	}

	ca = &fakeCanada{err: errors.New("status 500")}
	_, err = canadaService(noZones, &countingForecastProvider{}, ca, brokenTimezone{}).GetForecast(51.3, -117.52)
	if !errors.Is(err, ErrSourceFailed) {
		t.Errorf("error = %v, want ErrSourceFailed, not a false no-zone answer", err)
	}

	// Without the zone map either, a covered point still gets its forecast.
	ca = &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	noMap := &mockMapLayerProvider{err: errors.New("map layer down")}
	f, err = canadaService(noMap, &countingForecastProvider{}, ca, brokenTimezone{}).GetForecast(51.3, -117.52)
	if err != nil || f.Source.Name != AvalancheCanadaName {
		t.Errorf("no zone map: forecast = %+v, error = %v; want Avalanche Canada's", f, err)
	}
}

func TestCanada_GivenTheTimeZoneLookupFails_WhenAvalancheOrgHasAZone_ThenAvalancheCanadaIsNotAsked(t *testing.T) {
	ca := &fakeCanada{err: errors.New("status 500")}
	fp := &countingForecastProvider{}
	svc := canadaService(&mockMapLayerProvider{response: squareLayer(t, 39.6, -106)}, fp, ca, brokenTimezone{})

	// Colorado. The fake center publishes nothing, so the answer is avalanche.org's "no forecast".
	_, err := svc.GetForecast(39.6, -106)
	if !errors.Is(err, ErrNoForecast) || ca.calls != 0 || fp.calls != 1 {
		t.Errorf("error = %v, avalanche canada asked %d times, avalanche.org %d; want ErrNoForecast, 0 and 1", err, ca.calls, fp.calls)
	}
}

func TestCanada_GivenTheForecastNamesNoKnownTimeZone_ThenThePointsZoneDecidesToday(t *testing.T) {
	// 8 PM on Friday the 25th in Vancouver is already Saturday in UTC. Friday's rating must stay.
	evening := time.Date(2026, 12, 26, 4, 0, 0, 0, time.UTC)
	for _, name := range []string{"", "Mars/Olympus"} {
		resp := loadCanadaSnapshot(t, "avcan_point_response.json")
		resp.Report.Timezone = name
		f := mapCanadaForecast(resp, evening, "America/Vancouver")
		if len(f.DangerRatings) == 0 || f.DangerRatings[0].DayName != "Friday" || f.DangerRatings[0].ValidDay != "current" {
			t.Errorf("timezone %q: days = %+v, want Friday first, as today", name, f.DangerRatings)
		}
		if f.TimeZone != "America/Vancouver" {
			t.Errorf("timezone %q: forecast time zone = %q", name, f.TimeZone)
		}
	}
}

func TestCanada_GivenAnExpiredForecast_ThenItIsMarkedExpiredWithNoRatings(t *testing.T) {
	resp := loadCanadaSnapshot(t, "avcan_point_response.json")
	f := mapCanadaForecast(resp, resp.Report.ValidUntil.Add(time.Minute), "America/Vancouver")
	if !f.Expired || len(f.DangerRatings) != 0 || len(f.Notices) != 0 {
		t.Errorf("expired=%v days=%d notices=%+v", f.Expired, len(f.DangerRatings), f.Notices)
	}
}

func TestCanada_GivenEveryRatedDayHasPassed_ThenNoDayIsReturned(t *testing.T) {
	// Haines Pass: valid for months, rated only for its first days.
	resp := loadCanadaSnapshot(t, "avcan_point_response.json")
	resp.Report.Message = "<p>Forecasting resumes in spring.</p>"
	resp.Report.ValidUntil = avcan.Time{Time: time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)}
	f := mapCanadaForecast(resp, time.Date(2027, 1, 15, 20, 0, 0, 0, time.UTC), "America/Vancouver")
	if f.Expired || len(f.DangerRatings) != 0 || f.Message == "" {
		t.Errorf("expired=%v days=%d message=%q", f.Expired, len(f.DangerRatings), f.Message)
	}
}

func TestCanada_AnswersAreCached(t *testing.T) {
	ca := &fakeCanada{resp: loadCanadaSnapshot(t, "avcan_point_response.json")}
	svc := canadaService(&mockMapLayerProvider{response: &nac.MapLayerResponse{}}, &countingForecastProvider{}, ca, fakeTimezone("America/Vancouver"))
	for range 3 {
		if _, err := svc.GetForecast(rogersLat, rogersLon); err != nil {
			t.Fatal(err)
		}
	}
	if ca.calls != 1 {
		t.Errorf("avalanche canada asked %d times, want 1", ca.calls)
	}
}

func TestCanadaCacheTTL(t *testing.T) {
	resp := loadCanadaSnapshot(t, "avcan_point_response.json")
	if got := canadaCacheTTL(resp, nil, canadaNow); got != forecastTTL {
		t.Errorf("current forecast ttl = %v", got)
	}
	nearExpiry := resp.Report.ValidUntil.Add(-time.Minute * 2)
	if got := canadaCacheTTL(resp, nil, nearExpiry); got != 2*time.Minute {
		t.Errorf("near expiry ttl = %v", got)
	}
	if got := canadaCacheTTL(loadCanadaSnapshot(t, "avcan_not_covered_response.json"), nil, canadaNow); got != retryTTL {
		t.Errorf("blank ttl = %v", got)
	}
	if got := canadaCacheTTL(nil, errors.New("x"), canadaNow); got != retryTTL {
		t.Errorf("failure ttl = %v", got)
	}
}
