package summary

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/types"
)

// stubHistory answers with days and records what it was asked.
type stubHistory struct {
	days     []PastDay
	err      error
	empty    bool
	at       types.Coords
	from, to string
	calls    int
}

func (s *stubHistory) RecentDays(lat, lon float64, from, to string) (*RecentHistory, error) {
	s.at, s.from, s.to = types.Coords{Latitude: lat, Longitude: lon}, from, to
	s.calls++
	if s.err != nil || s.empty {
		return nil, s.err
	}
	return &RecentHistory{Station: "Schofield Pass", Days: s.days}, nil
}

func inches(v float64) *float64 { return &v }

// pastDay is a day with a forecast at one level in every band, and no station reading.
func pastDay(date string, level avalanche.DangerLevel, problems ...string) PastDay {
	return PastDay{Date: date, Avalanche: &PastAvalanche{
		Danger: &avalanche.DangerRating{Upper: level, Middle: level, Lower: level}, Problems: problems,
	}}
}

// usDay is n days before usNow's 2026-02-20 in Denver.
func usDay(n int) string { return fmt.Sprintf("2026-02-%02d", 20-n) }

// forecastWith is a US forecast in force at usNow that lists the problems.
func forecastWith(problems ...string) fixedAvalanche {
	f := &avalanche.AvalancheForecast{
		Kind: avalanche.KindForecast, PublishedTime: usNow.Add(-12 * time.Hour), ExpiresTime: usNow.Add(12 * time.Hour),
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 3, Middle: 3, Lower: 2}},
	}
	for _, name := range problems {
		f.Problems = append(f.Problems, avalanche.AvalancheProblem{Name: name})
	}
	return fixedAvalanche{f}
}

func TestBuild_GivenStoredHistory_ThenTheBundleHoldsTheLast7DaysOfDangerProblemsSnowAndTemperature(t *testing.T) {
	yesterday := pastDay(usDay(1), avalanche.DangerConsiderable, "Wind Slab", "Persistent Slab")
	yesterday.Avalanche.Danger.Lower = avalanche.DangerNone
	yesterday.NewSnowIn, yesterday.DepthIn, yesterday.LowF, yesterday.HighF = inches(6), inches(48), inches(9), inches(27)
	src := &stubHistory{days: []PastDay{
		{Date: usDay(4), NewSnowIn: inches(0)}, {Date: usDay(3), Avalanche: &PastAvalanche{}, NewSnowIn: inches(0)},
		pastDay(usDay(2), avalanche.DangerModerate), yesterday,
		pastDay(usDay(0), avalanche.DangerHigh), pastDay(usDay(8), avalanche.DangerHigh), // outside the 7 days
	}}
	h := build(t, Sources{Avalanche: forecastWith(), History: src}, aspen, usNow).History

	if src.from != "2026-02-13" || src.to != "2026-02-19" || src.at != aspen.Coordinates {
		t.Errorf("asked for %s to %s at %v, want the 7 days before today at the exact point", src.from, src.to, src.at)
	}
	if h.Missing != "" || h.Station != "Schofield Pass" || len(h.Days) != HistoryDays || h.Days[0].Date != "2026-02-13" || h.Days[6].Date != "2026-02-19" {
		t.Fatalf("history = %+v", h)
	}
	last, err := json.Marshal(h.Days[6])
	if err != nil {
		t.Fatal(err)
	}
	const considerable = `{"level":3,"name":"Considerable","state":"rated"}`
	want := `{"date":"2026-02-19","danger":{"upper":` + considerable + `,"middle":` + considerable + `,"lower":{"level":0,"name":"No Rating","state":"noRating"}},` +
		`"problems":["Wind Slab","Persistent Slab"],"newSnowIn":6,"depthIn":48,"lowF":9,"highF":27}`
	if string(last) != want {
		t.Errorf("last day =\n%s\nwant\n%s", last, want)
	}
	// A day with nothing stored is null, never Low, no problems or 0.
	first, _ := json.Marshal(h.Days[0])
	if want := `{"date":"2026-02-13","danger":null,"problems":null,"newSnowIn":null,"depthIn":null,"lowF":null,"highF":null}`; string(first) != want {
		t.Errorf("empty day = %s, want %s", first, want)
	}
	// A stored forecast that rates no day and lists no problem.
	if d := h.Days[4]; d.Danger != nil || d.Problems == nil || len(d.Problems) != 0 {
		t.Errorf("unrated day = %+v, want no danger and an empty problem list", d)
	}
}

func TestBuild_GivenFewerThan3DaysOfHistory_ThenItSaysNoTrendIsAvailable(t *testing.T) {
	measured := func(n int) PastDay { return PastDay{Date: usDay(n), DepthIn: inches(40)} }
	unrated := PastDay{Date: usDay(4), Avalanche: &PastAvalanche{
		Danger:   &avalanche.DangerRating{UpperDetail: avalanche.BandDetail{State: avalanche.StateNoRating}},
		Problems: []string{"Wind Slab"},
	}}
	rated := func(n int) PastDay { return pastDay(usDay(n), avalanche.DangerModerate, "Wind Slab") }
	for name, tc := range map[string]struct {
		source             HistorySource
		missing            string
		avalanche, station string
		runs               int
	}{
		"no source":            {nil, MissingNoSource, TrendNone, TrendNone, 0},
		"the read failed":      {&stubHistory{err: errors.New("firestore answered 503")}, MissingSourceFailed, TrendNone, TrendNone, 0},
		"no answer":            {&stubHistory{empty: true}, MissingNoData, TrendNone, TrendNone, 0},
		"nothing stored":       {&stubHistory{}, "", TrendNone, TrendNone, 0},
		"2 days":               {&stubHistory{days: []PastDay{rated(1), rated(2), measured(3), measured(4)}}, "", TrendNone, TrendNone, 0},
		"an unrated third day": {&stubHistory{days: []PastDay{rated(1), rated(2), unrated}}, "", TrendNone, TrendNone, 0},
		"3 days of danger":     {&stubHistory{days: []PastDay{rated(1), rated(2), rated(3)}}, "", TrendAvailable, TrendNone, 1},
		"3 days at a station":  {&stubHistory{days: []PastDay{measured(1), measured(2), measured(7)}}, "", TrendNone, TrendAvailable, 0},
	} {
		h := build(t, Sources{Avalanche: forecastWith("Wind Slab"), History: tc.source}, aspen, usNow).History
		if h.Missing != tc.missing || h.AvalancheTrend != tc.avalanche || h.StationTrend != tc.station || len(h.ProblemRuns) != tc.runs {
			t.Errorf("%s: history = %+v", name, h)
		}
		if h.Days == nil || h.ProblemRuns == nil {
			t.Errorf("%s: days and problemRuns should be empty lists, not null", name)
		}
	}
	if !strings.Contains(TrendNone, "no trend is available") {
		t.Errorf("TrendNone = %q", TrendNone)
	}
}

// Without a rating now, "danger is down from Considerable" would be a guess from old levels.
func TestBuild_GivenNoCurrentDangerRating_ThenTheHistoryLeavesOutPastDangerAndProblems(t *testing.T) {
	var days []PastDay
	for n := range HistoryDays {
		d := pastDay(usDay(n+1), avalanche.DangerConsiderable, "Wind Slab")
		d.NewSnowIn = inches(4)
		days = append(days, d)
	}
	changed := func(change func(*avalanche.AvalancheForecast)) AvalancheSource {
		s := forecastWith("Wind Slab")
		change(s.f)
		return s
	}
	rating := func(r avalanche.DangerRating) AvalancheSource {
		return changed(func(f *avalanche.AvalancheForecast) { f.DangerRatings = []avalanche.DangerRating{r} })
	}
	for name, tc := range map[string]struct {
		source AvalancheSource
		rated  bool
	}{
		"no source":            {nil, false},
		"the read failed":      {failingAvalanche{errors.New("avalanche.org answered 503")}, false},
		"no forecast":          {failingAvalanche{avalanche.ErrNoForecast}, false},
		"off-season":           {failingAvalanche{avalanche.ErrOffSeason}, false},
		"expired":              {changed(func(f *avalanche.AvalancheForecast) { f.Expired, f.DangerRatings = true, nil }), false},
		"past its expiry time": {changed(func(f *avalanche.AvalancheForecast) { f.ExpiresTime = usNow }), false},
		"a summary":            {changed(func(f *avalanche.AvalancheForecast) { f.Kind = avalanche.KindSummary }), false},
		"link only":            {changed(func(f *avalanche.AvalancheForecast) { f.LinkOnly = true }), false},
		"no ratings":           {changed(func(f *avalanche.AvalancheForecast) { f.DangerRatings = nil }), false},
		"no band rated":        {rating(avalanche.DangerRating{ValidDay: "current"}), false},
		"rated for a past day": {rating(avalanche.DangerRating{Date: usDay(1), ValidDay: "current", Upper: 3}), false},
		"rated for later":      {rating(avalanche.DangerRating{ValidDay: "later", Upper: 3}), false},
		"rated for today":      {forecastWith("Wind Slab"), true},
		"one band rated today": {rating(avalanche.DangerRating{Date: usDay(0), ValidDay: "current", Lower: 1}), true},
		"rated for tomorrow":   {rating(avalanche.DangerRating{Date: "2026-02-21", ValidDay: "tomorrow", Upper: 3}), true},
	} {
		h := build(t, Sources{Avalanche: tc.source, History: &stubHistory{days: days}}, aspen, usNow).History
		if h.StationTrend != TrendAvailable || len(h.Days) != HistoryDays || h.Days[0].NewSnowIn == nil {
			t.Errorf("%s: the station's days should stay: %+v", name, h)
		}
		trend, runs := TrendNoCurrent, 0
		if tc.rated {
			trend, runs = TrendAvailable, 1
		}
		if h.AvalancheTrend != trend || h.ProblemRuns == nil || len(h.ProblemRuns) != runs {
			t.Errorf("%s: trend %q with %d problem runs, want %q with %d", name, h.AvalancheTrend, len(h.ProblemRuns), trend, runs)
		}
		if d := h.Days[1]; (d.Danger != nil) != tc.rated || (d.Problems != nil) != tc.rated {
			t.Errorf("%s: %s has danger %+v and problems %v", name, d.Date, d.Danger, d.Problems)
		}
	}
	if !strings.HasPrefix(TrendNoCurrent, "no trend is available") {
		t.Errorf("TrendNoCurrent = %q, want the words the prompt looks for", TrendNoCurrent)
	}
}

func TestBuild_GivenCurrentProblems_ThenEachHasItsFirstDayAndRunOfDays(t *testing.T) {
	const slab, wet = "Persistent Slab", "Wet Loose"
	level := avalanche.DangerModerate
	unread := func(n int) PastDay {
		d := pastDay(usDay(n), level)
		d.Avalanche.ProblemsUnknown = true
		return d
	}
	for name, tc := range map[string]struct {
		days []PastDay
		want ProblemRun
	}{
		"listed for 2 days before": {
			[]PastDay{pastDay(usDay(1), level, wet, "persistent slab "), pastDay(usDay(2), level, slab), pastDay(usDay(3), level, wet)},
			ProblemRun{slab, usDay(2), 3, false},
		},
		"new today": {
			[]PastDay{pastDay(usDay(1), level), pastDay(usDay(2), level), pastDay(usDay(3), level)},
			ProblemRun{slab, usDay(0), 1, false},
		},
		"listed, dropped and listed again": {
			[]PastDay{pastDay(usDay(1), level, slab), pastDay(usDay(2), level, wet), pastDay(usDay(5), level, slab)},
			ProblemRun{slab, usDay(5), 2, false},
		},
		"a day with no forecast ends the run": {
			[]PastDay{pastDay(usDay(1), level, slab), pastDay(usDay(3), level, slab), pastDay(usDay(4), level, slab)},
			ProblemRun{slab, usDay(4), 2, true},
		},
		"a day whose problems were not read ends the run, which may be longer": {
			[]PastDay{pastDay(usDay(1), level, slab), unread(2), pastDay(usDay(3), level, slab)},
			ProblemRun{slab, usDay(3), 2, true},
		},
		"on all 7 days": {
			[]PastDay{pastDay(usDay(1), level, slab), pastDay(usDay(2), level, slab), pastDay(usDay(3), level, slab), pastDay(usDay(4), level, slab),
				pastDay(usDay(5), level, slab), pastDay(usDay(6), level, slab), pastDay(usDay(7), level, slab)},
			ProblemRun{slab, usDay(7), 8, true},
		},
		"past the problem limit": {
			[]PastDay{pastDay(usDay(1), level, "a", "b", "c", "d", "e", "f", slab), pastDay(usDay(2), level), pastDay(usDay(3), level)},
			ProblemRun{slab, usDay(1), 2, false},
		},
	} {
		h := build(t, Sources{Avalanche: forecastWith(slab, slab, ""), History: &stubHistory{days: tc.days}}, aspen, usNow).History
		if !reflect.DeepEqual(h.ProblemRuns, []ProblemRun{tc.want}) {
			t.Errorf("%s: runs = %+v, want one %+v", name, h.ProblemRuns, tc.want)
		}
		for _, d := range h.Days {
			if len(d.Problems) > MaxProblems {
				t.Errorf("%s: %s lists %d problems", name, d.Date, len(d.Problems))
			}
		}
	}
}

func TestBuild_GivenADayWhoseProblemsWereNotRead_ThenItsProblemsAreNullAndItsDangerStays(t *testing.T) {
	day := pastDay(usDay(1), avalanche.DangerModerate)
	day.Avalanche.ProblemsUnknown = true
	h := build(t, Sources{Avalanche: forecastWith(), History: &stubHistory{days: []PastDay{day, pastDay(usDay(2), avalanche.DangerModerate)}}}, aspen, usNow).History
	if last := h.Days[6]; last.Problems != nil || last.Danger == nil {
		t.Errorf("day = %+v, want null problems and its danger", last)
	}
	if none := h.Days[5]; none.Problems == nil {
		t.Errorf("a day that lists no problem = %+v, want an empty list", none)
	}
}

// Colorado issues at 16:30 for the next day, so in the evening today is a past day of the forecast's.
func TestBuild_GivenAForecastForTomorrow_ThenTheHistoryEndsToday(t *testing.T) {
	denver, _ := time.LoadLocation("America/Denver")
	at := func(day, hour int) time.Time { return time.Date(2026, 2, day, hour, 0, 0, 0, denver) }
	evening := func(date, word string) *avalanche.AvalancheForecast {
		return &avalanche.AvalancheForecast{PublishedTime: at(20, 16), ExpiresTime: at(21, 16),
			DangerRatings: []avalanche.DangerRating{{Date: date, ValidDay: word, Upper: 3, Middle: 3, Lower: 3}}}
	}
	for name, tc := range map[string]struct {
		forecast *avalanche.AvalancheForecast
		now      time.Time
		want     string
	}{
		"undated, that evening":    {evening("", "current"), at(20, 18), "2026-02-20"},
		"undated, the next day":    {evening("", "current"), at(21, 8), "2026-02-20"},
		"dated, that evening":      {evening("2026-02-21", "tomorrow"), at(20, 18), "2026-02-20"},
		"dated, the next day":      {evening("2026-02-21", "current"), at(21, 8), "2026-02-20"},
		"issued the same morning":  {forecastWith().f, usNow, "2026-02-19"},
		"no ratings":               {&avalanche.AvalancheForecast{}, usNow, "2026-02-19"},
		"a rating, but no times":   {&avalanche.AvalancheForecast{DangerRatings: evening("", "current").DangerRatings}, at(20, 18), "2026-02-19"},
		"a day after its own last": {&avalanche.AvalancheForecast{PublishedTime: at(19, 7), ExpiresTime: at(20, 7), DangerRatings: evening("", "current").DangerRatings}, at(20, 5), "2026-02-19"},
	} {
		src := &stubHistory{}
		h := build(t, Sources{Avalanche: fixedAvalanche{tc.forecast}, History: src}, aspen, tc.now).History
		if src.to != tc.want || len(h.Days) != HistoryDays || h.Days[HistoryDays-1].Date != tc.want {
			t.Errorf("%s: history to %s, want %s", name, src.to, tc.want)
		}
	}
}

func TestBuild_GivenChangedHistory_ThenTheHashChangesAndTheShareKeyStays(t *testing.T) {
	with := func(days ...PastDay) *Bundle {
		return build(t, Sources{Avalanche: forecastWith(), History: &stubHistory{days: days}}, aspen, usNow)
	}
	a, same, b := with(pastDay(usDay(1), avalanche.DangerLow)), with(pastDay(usDay(1), avalanche.DangerLow)), with(pastDay(usDay(1), avalanche.DangerHigh))
	if a.Hash != same.Hash || a.Hash == b.Hash || a.ShareKey != b.ShareKey {
		t.Errorf("hashes %q, %q and %q, keys %q and %q", a.Hash, same.Hash, b.Hash, a.ShareKey, b.ShareKey)
	}
}

// Summaries stored before the history was added stay in use, so shipping it costs no call for every area.
func TestShareKey_StaysTheSameAcrossBundleVersions(t *testing.T) {
	b := &Bundle{TimeZone: "America/Denver", Point: Point{Latitude: 37.9, Longitude: -107.71},
		Avalanche: AvalancheSection{Source: "avalanche.org", CenterID: "CAIC", ZoneID: "2660"}}
	if got := ShareKey(b); got != "sk2-ec7f75054703aa51cb5f86d3f9fea7c1" {
		t.Errorf("ShareKey = %q", got)
	}
}

func TestBuild_TheHistoryStaysSmallAndItsNamesAreCleaned(t *testing.T) {
	long := "Wind\u200b Slab " + strings.Repeat("x", 500)
	var days []PastDay
	for n := range HistoryDays {
		d := pastDay(usDay(n+1), avalanche.DangerConsiderable, "Storm Slab", "Wind Slab", "Persistent Slab", "Deep Persistent Slab")
		d.NewSnowIn, d.DepthIn, d.LowF, d.HighF = inches(12.5), inches(101.5), inches(-10.5), inches(27.5)
		days = append(days, d)
	}
	src := &stubHistory{days: days}
	data, err := json.Marshal(build(t, Sources{Avalanche: forecastWith("Storm Slab", "Wind Slab"), History: src}, aspen, usNow).History)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("history is %d bytes", len(data))
	if len(data) > 4096 {
		t.Errorf("history is %d bytes, want at most 4096", len(data))
	}
	days[6].Avalanche.Problems = []string{long}
	h := build(t, Sources{Avalanche: forecastWith(), History: src}, aspen, usNow).History
	if got := h.Days[0].Problems[0]; len(got) != maxLabelRunes || strings.Contains(got, "\u200b") {
		t.Errorf("problem name = %q, want it cleaned and cut", got)
	}
}
