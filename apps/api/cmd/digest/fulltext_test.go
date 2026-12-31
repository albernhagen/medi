package main

import (
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
	"medi/internal/weather"
)

// fakeAvalanche is the avalanche service for one point.
type fakeAvalanche struct{ f *avalanche.AvalancheForecast }

func (a fakeAvalanche) GetForecast(float64, float64) (*avalanche.AvalancheForecast, error) {
	return a.f, nil
}

// noWarnings is NWS with no warning out, so the email has no "Alerts" heading.
type noWarnings struct{}

func (noWarnings) GetAlerts(float64, float64) ([]weather.WeatherAlert, error) { return nil, nil }

// caicForecast is a current CAIC forecast at summarytest.ContractNow with every text field set, some
// of them carrying HTML and a script.
func caicForecast() *avalanche.AvalancheForecast {
	return &avalanche.AvalancheForecast{
		Center:           avalanche.AvalancheCenter{Id: "CAIC", Name: "Colorado Avalanche Information Center"},
		Zone:             avalanche.ForecastZone{Id: "2660", Name: "Northern San Juan"},
		PublishedTime:    summarytest.ContractNow.Add(-time.Hour),
		ExpiresTime:      summarytest.ContractNow.Add(10 * time.Hour),
		Kind:             avalanche.KindForecast,
		ForecastURL:      "https://avalanche.state.co.us/",
		BottomLine:       "<p>Fresh wind slabs on east-facing slopes.</p><script>alert('bottom')</script>",
		HazardDiscussion: "<p>A storm left 10 inches.</p><script type=\"text/javascript\">steal()</script><p>Wind followed.</p>",
		Confidence:       "Moderate",
		DangerRatings: []avalanche.DangerRating{
			{ValidDay: "current", Date: "2026-12-27", Upper: 3, Middle: 3, Lower: 2},
			{ValidDay: "tomorrow", Date: "2026-12-28", Upper: 2, Middle: 2, Lower: 1},
		},
		Problems: []avalanche.AvalancheProblem{{
			Name: "Wind Slab", Rank: 1, Likelihood: avalanche.LikelihoodLikely,
			Discussion: "<p>Slabs up to 2 feet deep.</p>", Location: []string{"northeast upper", "east middle"},
			Size: avalanche.AvalancheSize{Min: 1, Max: 2.5},
		}},
		Summaries:    []avalanche.TextSection{{Title: "Snowpack summary", Content: "<p>Weak layers near the ground.</p>"}},
		Notices:      []avalanche.Notice{{Kind: avalanche.NoticeWarning, Content: "<p>Special avalanche warning.</p>"}},
		TravelAdvice: []string{"Avoid wind-loaded slopes.", "Keep to low-angle terrain."},
		Message:      "<p>Message from the center.</p>",
	}
}

func buildBundle(t *testing.T, f *avalanche.AvalancheForecast) *summary.Bundle {
	t.Helper()
	b, err := summary.NewBuilder(summary.Sources{Avalanche: fakeAvalanche{f}, USAlerts: noWarnings{}}, func() time.Time { return summarytest.ContractNow }).
		Build(types.ForecastPoint{Coordinates: types.Coords{Latitude: 37.8989, Longitude: -107.7128}, TimeZone: "America/Denver"})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestForecastFromGivenACurrentForecastThenEveryTextFieldInTheFullForecast(t *testing.T) {
	b := buildBundle(t, caicForecast())
	av := forecastFrom(b, summarytest.ContractNow).Avalanche
	if av.Full == nil {
		t.Fatalf("no full forecast: %+v", av)
	}
	if !av.PublishedAt.Equal(summarytest.ContractNow.Add(-time.Hour)) || !av.ExpiresAt.Equal(summarytest.ContractNow.Add(10*time.Hour)) {
		t.Fatalf("times %v / %v", av.PublishedAt, av.ExpiresAt)
	}
	full := av.Full
	if len(full.Days) != 2 || full.Days[0].Label != "Sun Dec 27" || full.Days[1].Label != "Mon Dec 28" ||
		full.Days[1].Bands[0] != (digest.Band{Name: "Above treeline", Level: 2}) {
		t.Fatalf("days %+v", full.Days)
	}
	want := []digest.TextSection{
		{Heading: "Bottom line", Body: "Fresh wind slabs on east-facing slopes."},
		{Heading: "Confidence", Body: "Moderate"},
		{Heading: "Problem 1: Wind Slab", Body: "Likelihood: Likely.\nSize: 1 to 2.5.\nWhere: NE, above treeline; E, near treeline.\nSlabs up to 2 feet deep."},
		{Heading: "Forecast discussion", Body: "A storm left 10 inches.\n\nWind followed."},
		{Heading: "Snowpack summary", Body: "Weak layers near the ground."},
		{Heading: "Warning", Body: "Special avalanche warning."},
		{Heading: "Travel advice", Body: "Avoid wind-loaded slopes.\nKeep to low-angle terrain."},
		{Heading: "Message", Body: "Message from the center."},
	}
	if len(full.Sections) != len(want) {
		t.Fatalf("sections %+v, want %+v", full.Sections, want)
	}
	for i := range want {
		if full.Sections[i] != want[i] {
			t.Errorf("section %d = %+v, want %+v", i, full.Sections[i], want[i])
		}
	}
	if full.Cut || full.RegionalDiscussionURL != caicURL {
		t.Fatalf("cut %v, regional discussion %q", full.Cut, full.RegionalDiscussionURL)
	}
}

func TestDigestGivenAScriptInTheForecastThenItIsStrippedBeforeTheHTML(t *testing.T) {
	b := buildBundle(t, caicForecast())
	msg, err := digest.Compose("andy@example.com", []digest.AreaForecast{{Area: redMountainArea, Forecast: forecastFrom(b, summarytest.ContractNow)}}, summarytest.ContractNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{msg.HTML, msg.Body} {
		for _, bad := range []string{"script", "alert", "steal"} {
			if strings.Contains(strings.ToLower(part), bad) {
				t.Fatalf("a part has %q:\n%s", bad, part)
			}
		}
	}
	// The email quotes the bottom line only (MEDI-472); the rest of the text is in Medi.
	if !strings.Contains(msg.Body, "Fresh wind slabs on east-facing slopes.") || strings.Contains(msg.Body, "A storm left 10 inches.") {
		t.Fatalf("want the bottom line without its script, and no full text:\n%s", msg.Body)
	}
}

func TestForecastFromGivenAnExpiredOrMissingForecastThenNoFullForecast(t *testing.T) {
	expired := caicForecast()
	expired.Expired = true
	expired.ExpiresTime = summarytest.ContractNow.Add(-time.Minute)
	cases := map[string]struct {
		b   *summary.Bundle
		now time.Time
	}{
		"expired flag": {buildBundle(t, expired), summarytest.ContractNow},
		"past expiry":  {buildBundle(t, caicForecast()), summarytest.ContractNow.Add(11 * time.Hour)},
		"link only":    {func() *summary.Bundle { b := redMountainBundle(); b.Avalanche.LinkOnly = true; return b }(), summarytest.ContractNow},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if av := forecastFrom(c.b, c.now).Avalanche; av.Full != nil || av.Note == "" {
				t.Fatalf("avalanche %+v, want a note and no full forecast", av)
			}
		})
	}
}

func TestFullForecastGivenTextTheBundleCutThenItSaysSo(t *testing.T) {
	b := redMountainBundle()
	b.Avalanche.HazardDiscussion = &summary.Text{Text: "long", Truncated: true}
	if full := fullForecast(b.Avalanche, b.TimeZone); !full.Cut {
		t.Fatal("cut text not marked")
	}
	b = redMountainBundle()
	b.Avalanche.ProblemsCut = true
	b.Avalanche.CenterID = "UAC"
	full := fullForecast(b.Avalanche, b.TimeZone)
	if !full.Cut || full.RegionalDiscussionURL != "" {
		t.Fatalf("full %+v, want cut and no CAIC link", full)
	}
}

func TestWhereOfGroupsLocationsByBand(t *testing.T) {
	got := whereOf([]string{"northwest upper", "east middle", "north upper", "all aspects", "north upper", "south lower"})
	if want := "NW and N, above treeline; E, near treeline; S, below treeline; all aspects"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := whereOf(nil); got != "" {
		t.Fatalf("got %q, want nothing", got)
	}
}
