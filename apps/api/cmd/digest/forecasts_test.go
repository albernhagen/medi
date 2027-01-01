package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videosummary"
)

func pf(v float64) *float64 { return &v }
func ps(v string) *string   { return &v }

// redMountainBundle is summarytest's bundle at Red Mountain Pass (CAIC zone 2660), with a bottom
// line and one day of weather from three models.
func redMountainBundle() *summary.Bundle {
	b := summarytest.Bundle("sk1-red-mountain")
	b.Avalanche.ZoneID = "2660"
	b.Avalanche.Center = "Colorado Avalanche Information Center"
	b.Avalanche.Zone = "Northern San Juan"
	b.Avalanche.URL = "https://avalanche.state.co.us/"
	b.Avalanche.BottomLine = &summary.Text{Untrusted: true, Text: "Fresh wind slabs on east-facing slopes."}
	b.Weather = summary.WeatherSection{Source: "Open-Meteo", Days: []summary.WeatherDay{
		{Date: "2026-12-27", SnowType: "Average", Models: []summary.ModelDay{
			{Model: "NBM", SnowIn: pf(3.1), MaxGustMph: pf(30), WindDirection: ps("W")},
			{Model: "ECMWF", SnowIn: pf(0.7), MaxGustMph: pf(41), WindDirection: ps("SW")},
			{Model: "GFS", SnowIn: pf(7.9), WindDirection: ps("W")},
			{Model: "GEM", Missing: summary.MissingNoData},
		}},
		{Date: "2026-12-28", Missing: summary.MissingNoData},
	}}
	return b
}

func TestForecastFromGivenACurrentForecastThenDangerKeyMessagesAndWeather(t *testing.T) {
	b := redMountainBundle()
	fc := forecastFrom(b, summarytest.ContractNow)
	av := fc.Avalanche
	want := []digest.Band{{Name: "Above treeline", Level: 2}, {Name: "Near treeline", Level: 1}, {Name: "Below treeline", Level: 1}}
	if av.Note != "" || len(av.Bands) != 3 || av.Bands[0] != want[0] || av.Bands[1] != want[1] || av.Bands[2] != want[2] {
		t.Fatalf("avalanche %+v, want bands %+v", av, want)
	}
	if av.KeyMessages != "Fresh wind slabs on east-facing slopes." || av.Center != "Colorado Avalanche Information Center" ||
		av.Zone != "Northern San Juan" || !av.ExpiresAt.Equal(*b.Avalanche.ExpiresAt) || av.TimeZone != "America/Denver" {
		t.Fatalf("avalanche %+v", av)
	}
	if len(fc.Weather) != 2 || fc.Weather[1].Date != "2026-12-28" || fc.Weather[1].SnowHighIn != nil {
		t.Fatalf("weather %+v, want both days, the second without data", fc.Weather)
	}
	d := fc.Weather[0]
	if *d.SnowLowIn != 0.7 || *d.SnowHighIn != 7.9 || *d.GustLowMph != 30 || *d.GustHighMph != 41 || d.WindFrom != "W" || d.SnowType != "Average" {
		t.Fatalf("day %+v", d)
	}
}

func TestForecastFromGivenNoCurrentForecastThenOneSentenceAndNoDanger(t *testing.T) {
	expired := redMountainBundle()
	expired.Avalanche.Expired = true
	missing := redMountainBundle()
	missing.Avalanche = summary.AvalancheSection{Missing: summary.MissingOffSeason}
	noWeather := redMountainBundle()
	noWeather.Weather = summary.WeatherSection{Missing: summary.MissingSourceFailed}
	cases := map[string]struct {
		b    *summary.Bundle
		now  time.Time
		note string
	}{
		"expired flag":  {expired, summarytest.ContractNow, "No new avalanche forecast since Sun, Dec 27."},
		"past expiry":   {redMountainBundle(), summarytest.ContractNow.Add(11 * time.Hour), "No new avalanche forecast since Sun, Dec 27."},
		"off-season":    {missing, summarytest.ContractNow, "The avalanche center is off-season."},
		"weather fails": {noWeather, summarytest.ContractNow, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			fc := forecastFrom(c.b, c.now)
			if fc.Avalanche.Note != c.note {
				t.Fatalf("note %q, want %q", fc.Avalanche.Note, c.note)
			}
			if c.note != "" && (len(fc.Avalanche.Bands) != 0 || fc.Avalanche.KeyMessages != "") {
				t.Fatalf("avalanche %+v, want no danger or key messages", fc.Avalanche)
			}
			if name == "weather fails" && (fc.WeatherNote == "" || len(fc.Weather) != 0) {
				t.Fatalf("weather %+v / %q, want a note", fc.Weather, fc.WeatherNote)
			}
		})
	}
}

// The email says how fresh every forecast in force is (MEDI-781), also one with no rating to show.
func TestForecastFromGivesTheTimesOfEveryForecastInForceAndNoOther(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*summary.AvalancheSection)
		want   bool
	}{
		"rated today":     {func(*summary.AvalancheSection) {}, true},
		"link only":       {func(av *summary.AvalancheSection) { av.LinkOnly = true }, true},
		"a text summary":  {func(av *summary.AvalancheSection) { av.Kind = "summary" }, true},
		"expired":         {func(av *summary.AvalancheSection) { av.Expired = true }, false},
		"no publish time": {func(av *summary.AvalancheSection) { av.PublishedAt = nil }, false},
	} {
		b := redMountainBundle()
		published := *b.Avalanche.PublishedAt
		c.change(&b.Avalanche)
		got := forecastFrom(b, summarytest.ContractNow).Avalanche.PublishedAt
		if c.want && !got.Equal(published) || !c.want && !got.IsZero() {
			t.Errorf("%s: published at %v, want it: %v", name, got, c.want)
		}
	}
}

// At the hour the daily email goes out, a Colorado forecast published at 16:30 the day before and a Wyoming one
// published that morning both rate today, as on the Areas page. In the evening Colorado's rates only the next
// days, and the email says so in words, never with tomorrow's rating.
func TestForecastsForGivenColoradosAndWyomingsForecastsThenTodaysDangerIsTodays(t *testing.T) {
	colorado := [2]time.Time{time.Date(2026, 12, 30, 23, 30, 0, 0, time.UTC), time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)}
	wyoming := [2]time.Time{time.Date(2026, 12, 31, 13, 51, 0, 0, time.UTC), time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)}
	nextColorado := [2]time.Time{colorado[0].AddDate(0, 0, 1), colorado[1].AddDate(0, 0, 1)}
	for name, c := range map[string]struct {
		times           [2]time.Time
		now             time.Time
		today, tomorrow int
		note            string
	}{
		"Colorado in the morning": {colorado, time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC), 3, 2, ""},
		"Wyoming in the morning":  {wyoming, time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC), 3, 2, ""},
		"Colorado in the evening": {nextColorado, time.Date(2027, 1, 1, 1, 15, 0, 0, time.UTC), 0, 3, "No avalanche danger rating for today."},
		"Wyoming in the evening":  {wyoming, time.Date(2027, 1, 1, 1, 15, 0, 0, time.UTC), 3, 2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			b := redMountainBundle()
			b.Avalanche.PublishedAt, b.Avalanche.ExpiresAt = &c.times[0], &c.times[1]
			rated := func(validDay string, level int) summary.DangerDay {
				band := summary.Band{Level: level, State: "rated"}
				return summary.DangerDay{ValidDay: validDay, Upper: band, Middle: band, Lower: band}
			}
			b.Avalanche.DangerRatings = []summary.DangerDay{rated("current", 3), rated("tomorrow", 2)}
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return b, nil }, nil)
			f.now = func() time.Time { return c.now }
			f.avalanche = func(float64, float64) (*avalanche.AvalancheForecast, error) {
				return &avalanche.AvalancheForecast{Kind: avalanche.KindForecast, PublishedTime: c.times[0], ExpiresTime: c.times[1],
					DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 3, Middle: 3, Lower: 3}, {ValidDay: "tomorrow", Upper: 2, Middle: 2, Lower: 2}}}, nil
			}
			fc, err := f.For(context.Background(), redMountainArea)
			if err != nil {
				t.Fatal(err)
			}
			if fc.DangerToday != c.today || fc.DangerTomorrow != c.tomorrow || fc.Avalanche.Note != c.note || (len(fc.Avalanche.Bands) > 0) != (c.today > 0) {
				t.Errorf("danger %d and %d, note %q, bands %v; want %d and %d, %q", fc.DangerToday, fc.DangerTomorrow, fc.Avalanche.Note, fc.Avalanche.Bands, c.today, c.tomorrow, c.note)
			}
		})
	}
}

func newTestForecasts(build func(types.ForecastPoint) (*summary.Bundle, error), store summary.Store) *forecasts {
	return &forecasts{
		locate: func(lat, lon float64) (*types.ForecastPoint, error) {
			return &types.ForecastPoint{Coordinates: types.Coords{Latitude: lat, Longitude: lon}}, nil
		},
		build:       build,
		store:       store,
		summaryTime: &timeBudget{left: summaryBudget},
		now:         func() time.Time { return summarytest.ContractNow },
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

var redMountainArea = digest.Area{Name: "Red Mountain Pass", Latitude: 37.8989, Longitude: -107.7128}

func TestForecastsSummaryIsTheStoredOneAndEachPointIsBuiltOnce(t *testing.T) {
	b := redMountainBundle()
	c, err := summary.ParseConditions(summarytest.ValidAnswer)
	if err != nil {
		t.Fatal(err)
	}
	store := &summarytest.Store{}
	if err := store.Put(context.Background(), summary.Stored{ShareKey: b.ShareKey, Conditions: c, InputHash: b.Hash,
		MadeAt: summarytest.ContractNow.Add(-time.Hour), Forecast: summary.ForecastOf(b)}); err != nil {
		t.Fatal(err)
	}
	builds := 0
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { builds++; return b, nil }, store)
	for range 2 {
		if _, err := f.For(context.Background(), redMountainArea); err != nil {
			t.Fatal(err)
		}
		if got, madeAt := f.Summary(context.Background(), redMountainArea); got != c.Summary || !madeAt.Equal(summarytest.ContractNow.Add(-time.Hour)) {
			t.Fatalf("summary %q made %v, want the stored one and its time", got, madeAt)
		}
	}
	if builds != 1 || store.Puts() != 1 {
		t.Fatalf("builds %d, puts %d; want one build and no new summary written", builds, store.Puts())
	}
}

func TestForecastsSummaryGivenNoneStoredOrAFailingStoreThenNone(t *testing.T) {
	for name, store := range map[string]summary.Store{
		"nothing stored": &summarytest.Store{},
		"store fails":    &summarytest.Store{Err: errors.New("firestore answered 503")},
		"no store":       nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainBundle(), nil }, store)
			fc, err := f.For(context.Background(), redMountainArea)
			if err != nil || len(fc.Avalanche.Bands) != 3 {
				t.Fatalf("forecast %+v, %v; want danger", fc, err)
			}
			if got, _ := f.Summary(context.Background(), redMountainArea); got != "" {
				t.Fatalf("summary %q, want none", got)
			}
		})
	}
}

func TestForecastsForAddsTheStoredVideoSummaryForThePointsCounty(t *testing.T) {
	published := summarytest.ContractNow.Add(-20 * time.Hour)
	newer := videoforecast.Video{ID: "aaaaaaaaaa2", PublishedAt: published.Add(19 * time.Hour)}
	shown := videosummary.Shown{Content: videosummary.Content{Takeaway: "Invented snow.", Storms: []videosummary.Storm{{When: "Jan 1", What: "One."}},
		Amounts: "An inch.", DependsOn: "The track.", Changed: "Slower.", WindAndTemperature: "Colder.", RestOfState: "Less up north."}, Video: videoforecast.Video{ID: "aaaaaaaaaa1", PublishedAt: published}, Newest: newer}
	daysOld := func(age time.Duration) videosummary.Shown {
		old := shown
		old.Video.PublishedAt = summarytest.ContractNow.Add(-age)
		return old
	}
	for name, tc := range map[string]struct {
		shown videosummary.Shown
		err   error
		want  bool
	}{"stored": {shown: shown, want: true}, "nothing": {shown: videosummary.Shown{Newest: newer}}, "a failure": {err: errors.New("firestore answered 503")},
		"7 days old":      {shown: daysOld(7 * 24 * time.Hour), want: true},
		"over 7 days old": {shown: daysOld(7*24*time.Hour + time.Minute)}} {
		t.Run(name, func(t *testing.T) {
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return redMountainBundle(), nil }, nil)
			locate := f.locate
			f.locate = func(lat, lon float64) (*types.ForecastPoint, error) {
				p, err := locate(lat, lon)
				p.Location = types.LocationInfo{County: "San Juan County", State: "Colorado", CountryCode: "us"}
				return p, err
			}
			var asked videosummary.Place
			f.video = func(_ context.Context, p videosummary.Place) (videosummary.Shown, error) {
				asked = p
				return tc.shown, tc.err
			}
			fc, err := f.For(context.Background(), redMountainArea)
			if err != nil || asked.County != "San Juan County" || (fc.Video != nil) != tc.want {
				t.Fatalf("video %+v, asked %+v, %v", fc.Video, asked, err)
			}
			want := &digest.Video{Takeaway: "Invented snow.", Storms: []digest.VideoStorm{{When: "Jan 1", What: "One."}}, Amounts: "An inch.",
				DependsOn: "The track.", Changed: "Slower.", WindAndTemperature: "Colder.", RestOfState: "Less up north.", State: "Colorado",
				URL: "https://www.youtube.com/watch?v=aaaaaaaaaa1", PublishedAt: tc.shown.Video.PublishedAt, TimeZone: redMountainBundle().TimeZone,
				NewerURL: "https://www.youtube.com/watch?v=aaaaaaaaaa2", NewerPublishedAt: newer.PublishedAt}
			if tc.want && !reflect.DeepEqual(fc.Video, want) {
				t.Errorf("video = %+v, want %+v", fc.Video, want)
			}
		})
	}
}

func TestForecastsForGivenTheSourcesFailThenAnError(t *testing.T) {
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return nil, errors.New("bad point") }, nil)
	if _, err := f.For(context.Background(), redMountainArea); err == nil {
		t.Fatal("err = nil, want the builder's error")
	}
}

func TestForecastsForGivenAFailingPointTwoPeopleSavedThenItIsAskedOnce(t *testing.T) {
	builds := 0
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { builds++; return nil, errors.New("source is down") }, nil)
	for range 2 {
		if _, err := f.For(context.Background(), redMountainArea); err == nil {
			t.Fatal("err = nil, want the builder's error")
		}
	}
	if builds != 1 {
		t.Fatalf("%d builds, want 1", builds)
	}
}

func TestForecastsForGivenMoreThanMaxPointsThenTheRestAreNotAsked(t *testing.T) {
	builds := 0
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { builds++; return redMountainBundle(), nil }, nil)
	for i := range maxPoints + 5 {
		a := redMountainArea
		a.Latitude += float64(i) / 1000
		if _, err := f.For(context.Background(), a); (err != nil) != (i >= maxPoints) {
			t.Fatalf("point %d: err = %v", i, err)
		}
	}
	if builds != maxPoints {
		t.Fatalf("%d builds, want %d", builds, maxPoints)
	}
	if _, err := f.For(context.Background(), redMountainArea); err != nil {
		t.Fatalf("a point already read: %v", err)
	}
}

func TestForecastsReadyLooksThePointUpOnceAndReadsNoForecast(t *testing.T) {
	for name, lookupErr := range map[string]error{"found": nil, "lookup fails": errors.New("osm: 503")} {
		t.Run(name, func(t *testing.T) {
			builds, lookups := 0, 0
			f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { builds++; return redMountainBundle(), nil }, nil)
			f.locate = func(_, _ float64) (*types.ForecastPoint, error) { lookups++; return &types.ForecastPoint{}, lookupErr }
			if err := f.Ready(context.Background(), redMountainArea); !errors.Is(err, lookupErr) {
				t.Fatalf("Ready = %v, want %v", err, lookupErr)
			}
			if builds != 0 {
				t.Fatalf("%d builds, want none before For", builds)
			}
			if _, err := f.For(context.Background(), redMountainArea); !errors.Is(err, lookupErr) {
				t.Fatalf("For = %v, want %v", err, lookupErr)
			}
			if lookups != 1 {
				t.Fatalf("%d lookups, want 1", lookups)
			}
		})
	}
}

func TestForecastFromGivenDaysThatStartYesterdayThenOnlyTheAreasTodayIsToday(t *testing.T) {
	b := redMountainBundle()
	b.Weather.Days = append([]summary.WeatherDay{{Date: "2026-12-26"}}, b.Weather.Days...)
	fc := forecastFrom(b, summarytest.ContractNow)
	if len(fc.Weather) != 2 || fc.Weather[0].Date != "2026-12-27" || !fc.Weather[0].Today || fc.Weather[1].Today {
		t.Fatalf("weather %+v, want today first and marked", fc.Weather)
	}
}

func TestForecastFromGivenAUSAreaThenTheDiscussionWithItsOffice(t *testing.T) {
	b := redMountainBundle()
	issued := time.Date(2026, 12, 27, 13, 0, 0, 0, time.UTC)
	b.Region = summary.RegionUS
	b.Discussion = summary.DiscussionSection{OfficeID: "GJT", OfficeName: "Grand Junction", IssuedAt: &issued, Text: &summary.Text{Text: "Full text."}}
	fc := forecastFrom(b, time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC))
	if fc.Discussion == nil || fc.Discussion.OfficeID != "GJT" || fc.Discussion.OfficeName != "Grand Junction" || fc.Discussion.Text != "Full text." || !fc.Discussion.IssuedAt.Equal(issued) {
		t.Errorf("discussion = %+v", fc.Discussion)
	}
	if fc.Town != nil || len(fc.Alerts) != 0 || fc.AlertsNote != "" {
		t.Error("a US area with no warning has no town forecast, alert or note")
	}
}

func TestForecastFromGivenAUSWarningThenTheEmailShowsItAsACanadianOne(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionUS
	b.Avalanche.Notices = nil
	b.Alerts = summary.AlertsSection{Alerts: []summary.Alert{{Type: "warning", Name: &summary.Text{Text: "Winter Storm Warning"}, Text: &summary.Text{Text: "12 to 24 inches."}}}}
	msg, err := digest.Compose("andy@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: forecastFrom(b, summarytest.ContractNow)}}, summarytest.ContractNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{msg.Body, msg.HTML} {
		if !strings.Contains(part, "Warning: Winter Storm Warning") || strings.Contains(part, "12 to 24 inches.") {
			t.Errorf("want the warning's title and not its text:\n%s", part)
		}
	}
}

func TestForecastFromGivenUSWarningsFailedThenTheEmailSaysSo(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionUS
	b.Alerts = summary.AlertsSection{Missing: summary.MissingSourceFailed}
	msg, err := digest.Compose("andy@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: forecastFrom(b, summarytest.ContractNow)}}, summarytest.ContractNow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Body, "Medi could not read the National Weather Service's warnings this morning. Check weather.gov") {
		t.Errorf("want a sentence that the warnings could not be read:\n%s", msg.Body)
	}
}

// No read failed, but silence would be wrong too: the note keeps the area off the "Quiet today" line, whose
// rule says "No warning or alert".
func TestForecastFromGivenAPointNWSDoesNotCoverThenTheEmailSaysItWasNotChecked(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionUS
	b.Alerts = summary.AlertsSection{Missing: summary.MissingNotCovered}
	msg, err := digest.Compose("andy@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: forecastFrom(b, summarytest.ContractNow)}}, summarytest.ContractNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{msg.Body, msg.HTML} {
		if strings.Contains(part, "Medi could not read") || !strings.Contains(part, "Medi did not check weather warnings for this area") {
			t.Errorf("want a sentence that the warnings were not checked, and no failed read:\n%s", part)
		}
	}
}

func TestForecastFromGivenACanadianAreaThenTownForecastAndAlertsNotADiscussion(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionCanada
	b.Discussion = summary.DiscussionSection{Missing: summary.MissingNotCovered}
	b.TownForecast = summary.TownForecastSection{Town: "Whistler", DistanceKm: 4,
		Periods: []summary.TownPeriod{{Name: "Tonight", Text: &summary.Text{Text: "Snow."}}}}
	b.Alerts = summary.AlertsSection{Alerts: []summary.Alert{{Type: "warning", Name: &summary.Text{Text: "Snowfall warning"}, Text: &summary.Text{Text: "20 cm."}}}}
	fc := forecastFrom(b, time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC))
	if fc.Discussion != nil || fc.DiscussionNote != "" {
		t.Error("a Canadian area has no NWS discussion")
	}
	if fc.Town == nil || fc.Town.Town != "Whistler" || len(fc.Town.Periods) != 1 {
		t.Errorf("town = %+v", fc.Town)
	}
	if len(fc.Alerts) != 1 || fc.Alerts[0].Name != "Snowfall warning" {
		t.Errorf("alerts = %+v", fc.Alerts)
	}
}

func TestForecastFromGivenAlertsFailedThenANoteNotAnEmptyList(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionCanada
	b.Alerts = summary.AlertsSection{Missing: summary.MissingSourceFailed}
	fc := forecastFrom(b, time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC))
	if fc.AlertsNote == "" || len(fc.Alerts) != 0 {
		t.Errorf("want an alerts note, got %+v", fc)
	}
}

func TestForecastFromGivenTownPeriodsWithoutTextThenANote(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionCanada
	b.TownForecast = summary.TownForecastSection{Town: "Whistler",
		Periods: []summary.TownPeriod{{Name: "Tonight"}, {Name: "Monday", Text: &summary.Text{Text: " \n"}}}}
	fc := forecastFrom(b, time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC))
	if fc.Town != nil || fc.TownNote == "" {
		t.Errorf("town = %+v, note %q; want only a note", fc.Town, fc.TownNote)
	}
}

func TestForecastFromGivenABlankDiscussionThenANote(t *testing.T) {
	b := redMountainBundle()
	b.Region = summary.RegionUS
	b.Discussion = summary.DiscussionSection{OfficeID: "GJT", Text: &summary.Text{Text: " \n "}}
	fc := forecastFrom(b, time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC))
	if fc.Discussion != nil || fc.DiscussionNote == "" {
		t.Errorf("discussion = %+v, note %q; want only a note", fc.Discussion, fc.DiscussionNote)
	}
}

func TestWeatherSourceLinksNWSForUSAndEnvironmentCanadaForCanada(t *testing.T) {
	us := &summary.Bundle{Region: summary.RegionUS, Point: summary.Point{Latitude: 37.9, Longitude: -107.7}}
	name, url := weatherSource(us)
	if name != "NWS forecast" || url != "https://forecast.weather.gov/MapClick.php?lat=37.9000&lon=-107.7000" {
		t.Errorf("US: %q %q", name, url)
	}
	ca := &summary.Bundle{Region: summary.RegionCanada, Point: summary.Point{Latitude: 51, Longitude: -118.2}}
	name, url = weatherSource(ca)
	if name != "Environment Canada forecast" || url != "https://weather.gc.ca/en/location/index.html?coords=51.0000,-118.2000" {
		t.Errorf("Canada: %q %q", name, url)
	}
}

func TestPortalURLNeedsAnOrigin(t *testing.T) {
	if got := digest.AreaURL("https://medi.example/", 37.898912, -107.5); got != "https://medi.example/forecast?latitude=37.898912&longitude=-107.5" {
		t.Errorf("got %q", got)
	}
	if got := digest.AreaURL("", 1, 2); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestPortalOriginIsLocalWhenUnsetAndRefusesABadValue(t *testing.T) {
	for in, want := range map[string]string{
		"": "http://localhost:3000", " https://medi.example/ ": "https://medi.example", "http://localhost:3000": "http://localhost:3000",
	} {
		if got, err := portalOrigin(in, false); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	// A path, query or fragment is refused: every link must start with MEDI_PUBLIC_URL.
	for _, in := range []string{"medi.example", "not a url", "ftp://medi.example", "https://", "https://medi.example/x", "https://medi.example/?a=1", "https://u:p@medi.example"} {
		got, err := portalOrigin(in, false)
		if err == nil {
			t.Errorf("%q: got %q, want an error", in, got)
			continue
		}
		if !strings.Contains(err.Error(), "MEDI_PUBLIC_URL") || (in != "" && strings.Contains(err.Error(), in)) {
			t.Errorf("%q: error %q should name the setting, not its value", in, err)
		}
	}
}

func TestPortalOriginForARealProjectNeedsHTTPS(t *testing.T) {
	if got, err := portalOrigin("https://medi.example", true); err != nil || got != "https://medi.example" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := portalOrigin("http://medi.example", true); err == nil {
		t.Error("accepted http for a real project")
	}
}
