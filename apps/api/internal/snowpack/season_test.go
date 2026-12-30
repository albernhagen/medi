package snowpack

import (
	"math"
	"testing"
	"time"
)

// constantSeasons is every day of the seasons from first to last, each season holding water equal to its
// year minus 1980, except the seasons in short, which hold only their first 150 days.
func constantSeasons(first, last int, short ...int) []WaterValue {
	isShort := map[int]bool{}
	for _, s := range short {
		isShort[s] = true
	}
	var out []WaterValue
	for season := first; season <= last; season++ {
		start := seasonStart(season)
		for i := 0; i < seasonLength(season); i++ {
			if isShort[season] && i >= 150 {
				break
			}
			out = append(out, WaterValue{Date: start.AddDate(0, 0, i).Format(dateLayout), WaterIn: float64(season - 1980)})
		}
	}
	return out
}

func day(t *testing.T, h seasonHistory, date string) SeasonDay {
	t.Helper()
	for _, d := range h.days {
		if d.Date == date {
			return d
		}
	}
	t.Fatalf("no day %s", date)
	return SeasonDay{}
}

func eq(p *float64, want float64) bool { return p != nil && math.Abs(*p-want) < 1e-9 }

func TestBuildSeason_NormalBandsAndThisSeasonLeftOut(t *testing.T) {
	values := constantSeasons(1981, 2026)
	// This season: far above every past one, so it would show if it were counted.
	values = append(values, WaterValue{Date: "2026-12-29", WaterIn: 100})
	h := buildSeason(values, time.Date(2026, 12, 30, 8, 0, 0, 0, time.FixedZone("UTC-8", -8*3600)), false)
	if h.season != 2027 || len(h.days) != 365 {
		t.Fatalf("season %d, %d days", h.season, len(h.days))
	}
	d := day(t, h, "2026-12-29")
	// Normal: seasons 1991 to 2020 hold 11 to 40, median 25.5. Bands over 1 to 46: p10 5.5, p90 41.5.
	if !eq(d.WaterIn, 100) || !eq(d.NormalIn, 25.5) || !eq(d.P10In, 5.5) || !eq(d.P90In, 41.5) || !eq(d.MinIn, 1) || !eq(d.MaxIn, 46) {
		t.Errorf("Dec 29 = water %v normal %v p10 %v p90 %v min %v max %v", d.WaterIn, d.NormalIn, d.P10In, d.P90In, d.MinIn, d.MaxIn)
	}
	// Today has no value yet, and the future has none: null, never 0.
	if d := day(t, h, "2026-12-30"); d.WaterIn != nil || !eq(d.NormalIn, 25.5) {
		t.Errorf("Dec 30 = %+v", d)
	}
	if d := day(t, h, "2027-09-30"); d.WaterIn != nil {
		t.Errorf("Sep 30 = %+v, want no water", d)
	}
}

func TestBuildSeason_BandsNeed10PastSeasons(t *testing.T) {
	// Nine past seasons: 2018 to 2026.
	h := buildSeason(constantSeasons(2018, 2026), time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), false)
	d := day(t, h, "2026-12-29")
	if d.NormalIn != nil || d.P10In != nil || d.P90In != nil || d.MinIn != nil || d.MaxIn != nil {
		t.Errorf("Dec 29 = %+v, want every band null", d)
	}
	h = buildSeason(constantSeasons(2017, 2026), time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), false)
	if d := day(t, h, "2026-12-29"); !eq(d.MinIn, 37) || !eq(d.MaxIn, 46) || d.NormalIn != nil {
		t.Errorf("ten seasons: Dec 29 = %+v, want bands but no normal (none in 1991 to 2020)", d)
	}
}

func TestBuildSeason_February29UsesFebruary28(t *testing.T) {
	// The 2028 season has a February 29. Past seasons' February 29 values are 999 and must not count.
	values := constantSeasons(1981, 2027)
	values = append(values, WaterValue{Date: "2024-02-29", WaterIn: 999}, WaterValue{Date: "2028-02-29", WaterIn: 7})
	h := buildSeason(values, time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC), false)
	if len(h.days) != 366 {
		t.Fatalf("%d days, want 366", len(h.days))
	}
	feb28, feb29 := day(t, h, "2028-02-28"), day(t, h, "2028-02-29")
	if !eq(feb29.WaterIn, 7) || !eq(feb29.MaxIn, 47) || !eq(feb29.NormalIn, *feb28.NormalIn) || !eq(feb29.P90In, *feb28.P90In) {
		t.Errorf("Feb 29 = %+v, Feb 28 = %+v", feb29, feb28)
	}
}

func TestBuildSeason_DropsBadValuesAndLaterDates(t *testing.T) {
	values := []WaterValue{
		{Date: "2026-12-01", WaterIn: -0.1},
		{Date: "2026-12-02", WaterIn: math.NaN()},
		{Date: "2026-12-03", WaterIn: math.Inf(1)},
		{Date: "not a date", WaterIn: 3},
		{Date: "2026-12-31", WaterIn: 4},
		{Date: "2026-12-04", WaterIn: 0},
	}
	h := buildSeason(values, time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), false)
	for _, date := range []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-31"} {
		if d := day(t, h, date); d.WaterIn != nil {
			t.Errorf("%s = %v, want null", date, *d.WaterIn)
		}
	}
	if d := day(t, h, "2026-12-04"); !eq(d.WaterIn, 0) {
		t.Errorf("a real 0 = %v, want 0", d.WaterIn)
	}
	if len(h.past) != 0 {
		t.Errorf("past = %d, want none", len(h.past))
	}
}

func TestBuildSeason_PastSeasonsAreTheLast10AndTheHighestAndLowestPeaks(t *testing.T) {
	// 1981 to 2026; 1981 (the lowest) and 2024 have only 150 days and are left out.
	values := constantSeasons(1981, 2026, 1981, 2024)
	h := buildSeason(values, time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), false)
	var seasons []int
	for _, ps := range h.past {
		seasons = append(seasons, ps.Season)
	}
	want := []int{2026, 2025, 2023, 2022, 2021, 2020, 2019, 2018, 2017, 2016, 1982}
	if len(seasons) != len(want) {
		t.Fatalf("seasons = %v, want %v", seasons, want)
	}
	for i := range want {
		if seasons[i] != want[i] {
			t.Fatalf("seasons = %v, want %v", seasons, want)
		}
	}
	top, last := h.past[0], h.past[len(h.past)-1]
	if !top.Recent || !top.HighestPeak || top.LowestPeak || top.PeakIn != 46 || top.PeakDate != "2025-10-01" {
		t.Errorf("2026 = %+v", top)
	}
	if last.Recent || !last.LowestPeak || last.HighestPeak || last.PeakIn != 2 {
		t.Errorf("1982 = recent %v lowest %v highest %v peak %v", last.Recent, last.LowestPeak, last.HighestPeak, last.PeakIn)
	}
	if last.Start != "1981-10-01" || len(last.WaterIn) != 365 || !eq(last.WaterIn[0], 2) {
		t.Errorf("1982 starts %s with %d days", last.Start, len(last.WaterIn))
	}
	// 2016 ends in a leap year: 366 days.
	if ps := h.past[9]; ps.Season != 2016 || len(ps.WaterIn) != 366 {
		t.Errorf("2016 has %d days", len(ps.WaterIn))
	}
}

func TestQuantile_InterpolatesBetweenRanks(t *testing.T) {
	if q := quantile([]float64{4, 1, 3, 2}, 0.5); q != 2.5 {
		t.Errorf("median = %v", q)
	}
	if q := quantile([]float64{9.4, 9.5, 9.6}, 0.5); q != 9.5 {
		t.Errorf("median = %v", q)
	}
	if q := quantile([]float64{7}, 0.9); q != 7 {
		t.Errorf("one value = %v", q)
	}
}
