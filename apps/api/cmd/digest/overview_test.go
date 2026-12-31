package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"medi/internal/summary"
	"medi/internal/summary/summarytest"
	"medi/internal/types"
	"medi/internal/weather"
)

// The overview table's data (MEDI-305): the glance's snow and gust, the problems and warnings.

func TestForecastsForAddsTheGlanceAfterTheBundle(t *testing.T) {
	b := redMountainBundle()
	var order []string
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { order = append(order, "build"); return b, nil }, nil)
	dir := 292
	f.glance = func(p types.ForecastPoint) (*weather.Today, error) {
		order = append(order, "glance")
		if p.Coordinates.Latitude != redMountainArea.Latitude {
			t.Errorf("glance for %+v, want the area's point", p)
		}
		return &weather.Today{Next24h: &weather.SnowRange{Low: 0, High: 0.6, Models: 6}, Next3d: &weather.SnowRange{Low: 2, High: 9},
			Next7d: &weather.SnowRange{Low: 6, High: 12}, PeakGust: &weather.PeakGust{Mph: 44.6, DirectionDeg: &dir}}, nil
	}
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil {
		t.Fatal(err)
	}
	// The bundle comes first: it fetches the forecast the glance then reads from the cache.
	if len(order) != 2 || order[0] != "build" || order[1] != "glance" {
		t.Fatalf("calls %v, want build then glance", order)
	}
	o := fc.Outlook
	if o == nil || o.Snow24h.HighIn != 0.6 || o.Snow3d.LowIn != 2 || o.Snow7d.HighIn != 12 || *o.GustMph != 44.6 || o.GustFrom != "WNW" {
		t.Fatalf("outlook %+v", o)
	}
}

func TestForecastsForGivenAFailingGlanceThenNoOutlook(t *testing.T) {
	b := redMountainBundle()
	f := newTestForecasts(func(types.ForecastPoint) (*summary.Bundle, error) { return b, nil }, nil)
	f.glance = func(types.ForecastPoint) (*weather.Today, error) {
		return nil, errors.New("open-meteo daily limit reached")
	}
	fc, err := f.For(context.Background(), redMountainArea)
	if err != nil || fc.Outlook != nil || fc.Avalanche.KeyMessages == "" {
		t.Fatalf("forecast %+v, %v; want the forecast without an outlook", fc, err)
	}
}

func TestOutlookFromKeepsMissingRangesMissing(t *testing.T) {
	o := outlookFrom(&weather.Today{Next7d: &weather.SnowRange{Low: 1, High: 3}})
	if o.Snow24h != nil || o.Snow3d != nil || o.Snow7d == nil || o.GustMph != nil || o.GustFrom != "" {
		t.Fatalf("outlook %+v", o)
	}
	if outlookFrom(nil) != nil {
		t.Fatal("no glance gave an outlook")
	}
	o = outlookFrom(&weather.Today{PeakGust: &weather.PeakGust{Mph: 30}})
	if *o.GustMph != 30 || o.GustFrom != "" {
		t.Fatalf("gust with no direction: %+v", o)
	}
}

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
