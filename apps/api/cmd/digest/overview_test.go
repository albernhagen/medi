package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchelog"
	"medi/internal/digest"
	"medi/internal/providers/openmeteo"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
	"medi/internal/weather"
)

// The overview table's data (MEDI-305, MEDI-638): the glance's snow, notes and danger, the problems and warnings.

func TestForecastsForAddsTheGlanceAfterTheBundle(t *testing.T) {
	b := redMountainBundle()
	var order []string
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { order = append(order, "build"); return b, nil }, nil)
	f.avalanche = func(lat, lon float64) (*avalanche.AvalancheForecast, error) {
		order = append(order, "danger")
		if lat != redMountainArea.Latitude || lon != redMountainArea.Longitude {
			t.Errorf("danger for %v, %v, want the area's point", lat, lon)
		}
		return &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 2, Middle: 3}, {ValidDay: "tomorrow", Lower: 1}}}, nil
	}
	f.glance = func(p types.ForecastPoint) (*weather.Today, error) {
		order = append(order, "glance")
		if p.Coordinates.Latitude != redMountainArea.Latitude {
			t.Errorf("glance for %+v, want the area's point", p)
		}
		return &weather.Today{Next24h: &weather.SnowRange{High: 0.6}, Next3d: &weather.SnowRange{Low: 2, High: 9, Average: 5, LikelyLow: 4, LikelyHigh: 7}}, nil
	}
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil {
		t.Fatal(err)
	}
	// The danger comes right before the bundle, which asks the same service the same question next, so one
	// of the two is always from its cache. The bundle fetches the forecast the glance then reads.
	if !slices.Equal(order, []string{"danger", "build", "glance"}) {
		t.Fatalf("calls %v, want danger, build, glance", order)
	}
	o := fc.Outlook
	if o == nil || o.Snow24h.HighIn != 0.6 || *o.Snow3d != (digest.SnowSpan{AverageIn: 5, LikelyLowIn: 4, LikelyHighIn: 7, HighIn: 9}) || o.Snow7d != nil {
		t.Fatalf("outlook %+v", o)
	}
	if fc.DangerToday != 3 || fc.DangerTomorrow != 1 {
		t.Fatalf("danger %d and %d, want 3 and 1", fc.DangerToday, fc.DangerTomorrow)
	}
}

func TestForecastsForGivenAFailingGlanceThenNoOutlook(t *testing.T) {
	b := redMountainBundle()
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return b, nil }, nil)
	f.glance = func(types.ForecastPoint) (*weather.Today, error) {
		return nil, errors.New("open-meteo daily limit reached")
	}
	f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) {
		return &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 2}}}, nil
	}
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil || fc.Outlook != nil || fc.Avalanche.KeyMessages == "" || fc.DangerToday != 2 {
		t.Fatalf("forecast %+v, %v; want the forecast with its danger and no outlook", fc, err)
	}
}

func TestOutlookFromKeepsMissingPeriodsMissing(t *testing.T) {
	o := outlookFrom(&weather.Today{Next7d: &weather.SnowRange{Low: 1, High: 3}}, avalanche.DangerGlance{})
	if o.Snow24h != nil || o.Snow3d != nil || o.Snow7d == nil || o.ThawNote != "" || o.GoodSnow != "" {
		t.Fatalf("outlook %+v", o)
	}
	if o.Snow14dIn != nil || o.Wind != (digest.Wind{}) {
		t.Fatalf("outlook %+v, want no 14-day snow and no wind", o)
	}
	if outlookFrom(nil, avalanche.DangerGlance{}) != nil {
		t.Fatal("no glance gave an outlook")
	}
}

// Today's wind is the average of the first of the glance's days; each part the models lack stays missing.
func TestOutlookFromGivesTodaysWindAndThe14DaySnow(t *testing.T) {
	at, west := time.Date(2026, 12, 26, 14, 0, 0, 0, time.FixedZone("MST", -7*3600)), 270
	wind := &weather.LikelyRange{Average: 14.2, LikelyLow: 9, LikelyHigh: 20}
	gust := func(from *int) *weather.DayGust {
		return &weather.DayGust{LikelyRange: weather.LikelyRange{Average: 31.6, LikelyLow: 26, LikelyHigh: 38}, PeaksAt: at, WindFromDeg: from}
	}
	for name, c := range map[string]struct {
		today weather.GlanceDay
		want  digest.Wind
	}{
		"everything":   {weather.GlanceDay{WindMph: wind, Gust: gust(&west)}, digest.Wind{AverageMph: pf(14.2), GustMph: pf(31.6), GustFrom: "W", GustAt: at}},
		"no direction": {weather.GlanceDay{WindMph: wind, Gust: gust(nil)}, digest.Wind{AverageMph: pf(14.2), GustMph: pf(31.6), GustAt: at}},
		"no gust":      {weather.GlanceDay{WindMph: wind}, digest.Wind{AverageMph: pf(14.2)}},
		"no wind":      {weather.GlanceDay{Gust: gust(&west)}, digest.Wind{GustMph: pf(31.6), GustFrom: "W", GustAt: at}},
		"neither":      {weather.GlanceDay{}, digest.Wind{}},
	} {
		tomorrow := weather.GlanceDay{WindMph: &weather.LikelyRange{Average: 99}, Gust: &weather.DayGust{LikelyRange: weather.LikelyRange{Average: 99}}}
		o := outlookFrom(&weather.Today{Next14d: &weather.SnowRange{Low: 20, High: 50, Average: 31, LikelyLow: 25, LikelyHigh: 40}, Days: []weather.GlanceDay{c.today, tomorrow}}, avalanche.DangerGlance{})
		if !reflect.DeepEqual(o.Wind, c.want) {
			t.Errorf("%s: wind %+v, want %+v", name, o.Wind, c.want)
		}
		if o.Snow14dIn == nil || *o.Snow14dIn != 31 {
			t.Errorf("%s: 14-day snow %v, want the average, 31", name, o.Snow14dIn)
		}
	}
}

// goodSnowForecast is a forecast published at 07:00 on 2026-12-26 in Denver, with every band of both days
// rated. The glance route's test (cmd/api, areaglance_test.go) has the same cases.
func goodSnowForecast(today, tomorrow avalanche.DangerLevel, notices ...avalanche.Notice) *avalanche.AvalancheForecast {
	const low = avalanche.DangerLow
	published := time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	return &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, PublishedTime: published, ExpiresTime: published.Add(24 * time.Hour), Notices: notices,
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: low, Middle: low, Lower: today}, {ValidDay: "tomorrow", Upper: tomorrow, Middle: low, Lower: low}}}
}

// The label and the danger follow the route's rules, from the same code (weather.GoodSnowReason,
// avalanche.Glance): High danger, a warning, an unknown day or no zone holds the label back.
func TestForecastsForGivenGoodSnowThenTheRoutesReasonAndDanger(t *testing.T) {
	const reason = "9″ of dry snow by Friday, light wind"
	yesterdays := goodSnowForecast(1, 2)
	yesterdays.PublishedTime, yesterdays.ExpiresTime = yesterdays.PublishedTime.AddDate(0, 0, -1), yesterdays.ExpiresTime.AddDate(0, 0, -1)
	expired := goodSnowForecast(2, 2)
	expired.Expired = true
	for name, c := range map[string]struct {
		forecast        *avalanche.AvalancheForecast
		err             error
		today, tomorrow int
		want            string
	}{
		"below High":            {goodSnowForecast(2, 3), nil, 2, 3, reason},
		"High today":            {goodSnowForecast(4, 1), nil, 4, 1, ""},
		"Extreme tomorrow":      {goodSnowForecast(1, 5), nil, 1, 5, ""},
		"a warning":             {goodSnowForecast(1, 1, avalanche.Notice{Kind: avalanche.NoticeWarning}), nil, 1, 1, ""},
		"yesterday's forecast":  {yesterdays, nil, 2, 0, ""},
		"an expired forecast":   {expired, nil, 0, 0, ""},
		"no zone":               {nil, avalanche.ErrNoZone, 0, 0, ""},
		"the avalanche failure": {nil, avalanche.ErrSourceFailed, 0, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainBundle(), nil }, nil)
			f.now = func() time.Time { return time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC) }
			f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) { return c.forecast, c.err }
			f.glance = func(types.ForecastPoint) (*weather.Today, error) {
				return &weather.Today{Date: "2026-12-26", TimeZone: "America/Denver", GoodSnow: &weather.GoodSnowInputs{
					AverageInches: 9.2, SnowRatio: 14, PeakGustMph: 18, FreezingLevelFt: 7000, ElevationFt: 10318, LastDay: time.Friday}}, nil
			}
			fc, err := f.For(context.Background(), redMountainArea)
			if err != nil {
				t.Fatal(err)
			}
			if fc.Outlook.GoodSnow != c.want || fc.DangerToday != c.today || fc.DangerTomorrow != c.tomorrow {
				t.Errorf("good snow %q, danger %d and %d; want %q, %d and %d", fc.Outlook.GoodSnow, fc.DangerToday, fc.DangerTomorrow, c.want, c.today, c.tomorrow)
			}
			wantIn, wantDay := 0.0, ""
			if c.want != "" {
				wantIn, wantDay = 9.2, "Friday"
			}
			if fc.Outlook.GoodSnowIn != wantIn || fc.Outlook.GoodSnowDay != wantDay {
				t.Errorf("good snow %v inches by %q; want %v by %q", fc.Outlook.GoodSnowIn, fc.Outlook.GoodSnowDay, wantIn, wantDay)
			}
		})
	}
}

// metricFor is digest.Units with one person in metric.
type metricFor string

func (m metricFor) Metric(_ context.Context, ids []string, _ []digest.Area) (bool, error) {
	return ids[0] == string(m), nil
}

// internal/digest writes the metric good-snow sentence itself, so this holds its words to the ones
// weather.GoodSnowReason writes in inches. Both people save one area, whose forecast is read once.
func TestDigestGivenGoodSnowThenTheMetricSentenceHasTheSameWords(t *testing.T) {
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainBundle(), nil }, nil)
	f.now = func() time.Time { return time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC) }
	f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) { return goodSnowForecast(2, 3), nil }
	f.glance = func(types.ForecastPoint) (*weather.Today, error) {
		return &weather.Today{Date: "2026-12-26", TimeZone: "America/Denver", GoodSnow: &weather.GoodSnowInputs{
			AverageInches: 9.2, SnowRatio: 14, PeakGustMph: 18, FreezingLevelFt: 7000, ElevationFt: 10318, LastDay: time.Friday}}, nil
	}
	box := &mailbox{areas: map[string][]digest.Area{"inches@example.com": {redMountainArea}, "metric@example.com": {redMountainArea}}}
	_, err := digest.NewService(boxInvites{box}, box, boxAreas{box}, f, boxClaims{}, box, slog.New(slog.NewTextHandler(io.Discard, nil)),
		digest.Options{Now: f.now, Units: metricFor("metric@example.com")}).Run(context.Background())
	if err != nil || len(box.sent) != 2 {
		t.Fatalf("%d emails, %v; want 2", len(box.sent), err)
	}
	sentence := map[string]string{}
	for _, m := range box.sent {
		_, after, _ := strings.Cut(m.Body, "Good snow: ")
		sentence[m.To], _, _ = strings.Cut(after, "\n")
	}
	inches, metric := sentence["inches@example.com"], sentence["metric@example.com"]
	if inches != `9" of dry snow by Friday, light wind.` || metric != strings.Replace(inches, `9"`, "23 cm", 1) {
		t.Errorf("inches %q, metric %q; want the same words", inches, metric)
	}
}

// A forecast published at 07:00 on December 25, still valid when the next morning's email goes out: its
// "tomorrow" is today, and nothing rates tomorrow. The area's block gives the same danger as the table.
func TestForecastsForGivenYesterdaysUndatedForecastThenItsTomorrowIsTodayAndADashFollows(t *testing.T) {
	published := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	expires := published.Add(24 * time.Hour)
	b := redMountainBundle()
	b.Avalanche.PublishedAt, b.Avalanche.ExpiresAt = &published, &expires
	rated := func(validDay string, level int) summary.DangerDay {
		band := summary.Band{Level: level, State: "rated"}
		return summary.DangerDay{ValidDay: validDay, Upper: band, Middle: band, Lower: band}
	}
	b.Avalanche.DangerRatings = []summary.DangerDay{rated("current", 1), rated("tomorrow", 4)}
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return b, nil }, nil)
	f.now = func() time.Time { return expires.Add(-time.Hour) }
	f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) {
		return &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, PublishedTime: published, ExpiresTime: expires, DangerRatings: []avalanche.DangerRating{
			{ValidDay: "current", Upper: 1, Middle: 1, Lower: 1}, {ValidDay: "tomorrow", Upper: 4, Middle: 4, Lower: 4}}}, nil
	}
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil {
		t.Fatal(err)
	}
	if b.Avalanche.DangerRatings[0].ValidDay != "current" || len(b.Avalanche.DangerRatings) != 2 {
		t.Errorf("the bundle was changed: %+v", b.Avalanche.DangerRatings)
	}
	msg, err := digest.Compose("owner@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: fc}}, f.now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Danger today 4 High, tomorrow –.", "4 High, above treeline"} {
		if !strings.Contains(msg.Body, want) {
			t.Errorf("the email lacks %q:\n%s", want, msg.Body)
		}
	}
	if strings.Contains(msg.Body, "1 Low") || strings.Contains(msg.HTML, "1 Low") {
		t.Errorf("the email shows yesterday's danger:\n%s", msg.Body)
	}
}

// From one saved Open-Meteo answer to the email's row: the numbers and the note are the shared today
// service's, the ones GET /areas/{id}/glance returns.
func TestForecastsForGivenASavedForecastThenTheEmailsRowHasTheGlancesValues(t *testing.T) {
	saved := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver", UtcOffsetSeconds: -7 * 3600}
	hourly := func(v float64) []*float64 {
		out := make([]*float64, 14*24)
		for i := range out {
			out[i] = pf(v)
		}
		return out
	}
	for i := range 14 * 24 {
		saved.Hourly.Time = append(saved.Hourly.Time, time.Date(2026, 12, 26, i, 0, 0, 0, time.UTC).Format("2006-01-02T15:04"))
	}
	h := &saved.Hourly
	// Four models, one far above the rest; the freezing level is above the area from 14:00 tomorrow.
	h.SnowfallGemSeamless, h.SnowfallEcmwfIfs, h.SnowfallGfsSeamless, h.SnowfallNcepNbmConus = hourly(0.02), hourly(0.03), hourly(0.04), hourly(0.2)
	h.PrecipitationGemSeamless, h.FreezingLevelHeightGemSeamless = hourly(0.02), hourly(5000)
	*h.FreezingLevelHeightGemSeamless[38] = 12000
	// Two models have wind: 14 mph on average, and gusts of 32 on average at 2 PM today, from the west.
	h.WindSpeed10MGemSeamless, h.WindSpeed10MEcmwfIfs = hourly(12), hourly(16)
	h.WindGusts10MGemSeamless, h.WindGusts10MEcmwfIfs = hourly(18), hourly(20)
	*h.WindGusts10MGemSeamless[14], *h.WindGusts10MEcmwfIfs[14] = 30, 34
	west := 270
	h.WindDirection10MGemSeamless = make([]*int, 14*24)
	h.WindDirection10MGemSeamless[14] = &west
	at := time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)
	today := weather.NewTodayServiceWithProviders(savedForecast{saved}, savedForecast{saved}, denver{}, 16, slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return at })

	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainBundle(), nil }, nil)
	f.locate = func(lat, lon float64) (*types.ForecastPoint, error) {
		return &types.ForecastPoint{Coordinates: types.Coords{Latitude: lat, Longitude: lon}, Elevation: types.NewElevationFromFeet(11018)}, nil
	}
	f.glance = func(p types.ForecastPoint) (*weather.Today, error) { return today.GetToday(p) }
	f.now = func() time.Time { return at }
	f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) { return goodSnowForecast(2, 3), nil }
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil {
		t.Fatal(err)
	}
	glance, err := f.glance(types.ForecastPoint{Elevation: types.NewElevationFromFeet(11018)})
	if err != nil || glance.Next24h == nil || glance.Next3d == nil || glance.Next7d == nil || glance.Next14d == nil || glance.Thaw == nil {
		t.Fatalf("glance %+v, %v; want every period and a thaw", glance, err)
	}
	if glance.Next3d.LikelyHigh >= glance.Next3d.High || glance.Next3d.LikelyLow <= glance.Next3d.Low {
		t.Fatalf("3 days %+v: the likely range is the whole range, so the test can't tell them apart", glance.Next3d)
	}
	for i, c := range []struct {
		got  *digest.SnowSpan
		want *weather.SnowRange
	}{{fc.Outlook.Snow24h, glance.Next24h}, {fc.Outlook.Snow3d, glance.Next3d}, {fc.Outlook.Snow7d, glance.Next7d}} {
		if *c.got != (digest.SnowSpan{AverageIn: c.want.Average, LikelyLowIn: c.want.LikelyLow, LikelyHighIn: c.want.LikelyHigh, HighIn: c.want.High}) {
			t.Errorf("period %d: %+v, want the glance's %+v", i, c.got, c.want)
		}
	}
	if *fc.Outlook.Snow14dIn != glance.Next14d.Average {
		t.Errorf("14 days: %v, want the glance's %v", *fc.Outlook.Snow14dIn, glance.Next14d.Average)
	}
	msg, err := digest.Compose("owner@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: fc}}, f.now())
	if err != nil {
		t.Fatal(err)
	}
	if glance.Thaw.Text() != "Rain possible Sun afternoon" {
		t.Fatalf("thaw note %q", glance.Thaw.Text())
	}
	for _, want := range []string{"Danger today 2 Moderate, tomorrow 3 Considerable. Snow 24 h ", ". Wind 14 mph, gusts 32 W at 2 PM. Rain possible Sun afternoon."} {
		if !strings.Contains(msg.Body, want) {
			t.Errorf("the email lacks %q:\n%s", want, msg.Body)
		}
	}
}

// savedForecast is the forecast cache with one saved answer.
type savedForecast struct {
	answer *openmeteo.ForecastAPIResponse
}

func (s savedForecast) Cached(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return s.answer
}

func (s savedForecast) CachedStale(_, _, _ float64, _ int, _ string) *openmeteo.ForecastAPIResponse {
	return s.answer
}

func (s savedForecast) GetForecast(_, _, _ float64, _ int, _ string) (*openmeteo.ForecastAPIResponse, error) {
	return s.answer, nil
}

type denver struct{}

func (denver) GetTimezone(float64, float64) (string, error) { return "America/Denver", nil }

func TestForecastFromGivesTheProblemsAndAWarning(t *testing.T) {
	b := redMountainBundle()
	b.Avalanche.Problems = []summary.Problem{{Name: "Wind Slab", Likelihood: "likely", SizeMin: pf(1), SizeMax: pf(2)}}
	b.Avalanche.Notices = []summary.NoticeText{{Kind: "warning", Text: &summary.Text{Text: "Avalanche warning in effect."}}}
	fc := forecastFrom(b, summarytest.ContractNow)
	if p := fc.Avalanche.Problems; len(p) != 1 || p[0].Name != "Wind Slab" || p[0].Likelihood != "likely" || *p[0].SizeMax != 2 {
		t.Fatalf("problems %+v", p)
	}
	if !fc.Warning {
		t.Fatal("a center's warning notice is not a warning")
	}
	b.Avalanche.Notices = []summary.NoticeText{{Kind: "information", Text: &summary.Text{Text: "Read the blog."}}}
	if forecastFrom(b, summarytest.ContractNow).Warning {
		t.Fatal("a note shows as a warning")
	}
	b.Avalanche.Notices = []summary.NoticeText{{Kind: "watch"}}
	if forecastFrom(b, summarytest.ContractNow).Warning {
		t.Fatal("a watch shows as a warning")
	}
	// An expired forecast's problems are no longer the center's word. A warning in the bundle is still in
	// effect: the avalanche service leaves out one that isn't.
	b.Avalanche.Notices = []summary.NoticeText{{Kind: "warning", Text: &summary.Text{Text: "Avalanche warning in effect."}}}
	b.Avalanche.Expired = true
	if fc := forecastFrom(b, summarytest.ContractNow); !fc.Warning || len(fc.Avalanche.Problems) != 0 {
		t.Fatalf("expired forecast: %+v", fc)
	}
}

// A US notice can come with no text (the request for it failed), and with a forecast that has no Full
// section. The email still says it is in effect (MEDI-165).
func TestForecastFromGivenANoticeWithNoTextThenTheEmailStillNamesIt(t *testing.T) {
	for state, change := range map[string]func(*summary.AvalancheSection){
		"current":   func(*summary.AvalancheSection) {},
		"link-only": func(av *summary.AvalancheSection) { av.LinkOnly, av.DangerRatings = true, nil },
		"expired":   func(av *summary.AvalancheSection) { av.Expired = true },
	} {
		for kind, want := range map[string][]string{
			"warning": {"Avalanche warning"}, "watch": {"Avalanche watch"}, "special": {"Special avalanche bulletin"}, "info": nil,
		} {
			b := redMountainBundle()
			change(&b.Avalanche)
			b.Avalanche.Notices = []summary.NoticeText{{Kind: kind}, {Kind: kind}}
			fc := forecastFrom(b, summarytest.ContractNow)
			if !slices.Equal(fc.Avalanche.Notices, want) || fc.Warning != (kind == "warning") || fc.Avalanche.URL == "" {
				t.Errorf("%s forecast, %s: notices %q, warning %v, url %q, want %q", state, kind, fc.Avalanche.Notices, fc.Warning, fc.Avalanche.URL, want)
			}
		}
	}
}

func TestForecastsForGivenReportedAvalanchesThenTheirCountReadAfterTheBundle(t *testing.T) {
	size := 2.5
	source := avalanchelog.Info{ID: "avcan", Name: "Invented Network", URL: "https://example.invalid/min"}
	for name, c := range map[string]struct {
		recent *avalanchelog.Recent
		err    error
		want   *digest.Reported
	}{
		"some": {&avalanchelog.Recent{Avalanches: 6, LargestSize: &size, Sources: []avalanchelog.Info{source}}, nil,
			&digest.Reported{Avalanches: 6, LargestSize: &size, Sources: []digest.ReportSource{{Name: source.Name, URL: source.URL}}}},
		"none":             {&avalanchelog.Recent{Sources: []avalanchelog.Info{source}}, nil, nil},
		"nobody can say":   {nil, nil, nil},
		"the store failed": {nil, errors.New("firestore answered 503"), nil},
	} {
		t.Run(name, func(t *testing.T) {
			// The bundle collects a Canadian point's reports, so the count comes after it.
			var order []string
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) {
				order = append(order, "build")
				return redMountainBundle(), nil
			}, nil)
			f.recent = func(_ context.Context, lat, lon float64) (*avalanchelog.Recent, error) {
				order = append(order, "recent")
				if lat != redMountainArea.Latitude || lon != redMountainArea.Longitude {
					t.Errorf("reports near %v, %v, want the area's point", lat, lon)
				}
				return c.recent, c.err
			}
			fc, err := f.For(context.Background(), redMountainArea)
			if err != nil || !reflect.DeepEqual(fc.Reported, c.want) {
				t.Errorf("reported %+v, %v; want %+v", fc.Reported, err, c.want)
			}
			if !slices.Equal(order, []string{"build", "recent"}) {
				t.Errorf("calls %v, want build, recent", order)
			}
		})
	}
}
