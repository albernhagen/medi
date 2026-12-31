package history

import (
	"reflect"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/snowpack"
)

// days builds consecutive days from December 1 2026.
func days(n int, build func(i int, d *Day)) []Day {
	out := make([]Day, n)
	for i := range out {
		out[i].Date = time.Date(2026, 12, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		build(i, &out[i])
	}
	return out
}

func TestSeasonOf_CountsDangerByTheHighestBandAndNeverAMissingRating(t *testing.T) {
	levels := []int{1, -1, 0, 4, 5, 3}
	got := SeasonOf(days(len(levels), func(i int, d *Day) {
		if levels[i] < 0 {
			return // no forecast stored
		}
		// The center's own overall level is not the highest band's.
		d.Avalanche = &Avalanches{Today: &avalanchehistory.DangerDay{Overall: 2, Middle: avalanchehistory.Band{Level: levels[i]}, Lower: avalanchehistory.Band{Given: "norating"}}}
	}))
	want := []DangerDate{{"2026-12-04", 4}, {"2026-12-05", 5}}
	if got.DangerDays != [5]int{1, 0, 1, 1, 1} || !reflect.DeepEqual(got.HighDays, want) {
		t.Errorf("season = %+v", got)
	}
	if empty := SeasonOf(days(2, func(int, *Day) {})); !reflect.DeepEqual(empty, Season{}) {
		t.Errorf("days with nothing stored gave %+v", empty)
	}
}

func TestSeasonOf_GivesEachProblemsFirstDayAndCurrentRun(t *testing.T) {
	// w is a wind slab, p a persistent slab; "" is a forecast with none and "-" a day with no forecast.
	listed := []string{"w", "wp", "p", "-", "p", "wp", "-"}
	got := SeasonOf(days(len(listed), func(i int, d *Day) {
		if listed[i] == "-" {
			return
		}
		d.Avalanche = &Avalanches{}
		for _, p := range listed[i] {
			problem := map[rune]avalanchehistory.Problem{'w': {Type: "windslab", Name: "Wind Slab"}, 'p': {Name: "Persistent Slab"}}[p]
			d.Avalanche.Problems = append(d.Avalanche.Problems, problem, problem)
		}
	})).Problems
	want := []ProblemRun{{"windslab", "Wind Slab", "2026-12-01", 1}, {"", "Persistent Slab", "2026-12-02", 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %+v, want %+v", got, want)
	}
	ended := SeasonOf(days(2, func(i int, d *Day) {
		d.Avalanche = &Avalanches{}
		if i == 0 {
			d.Avalanche.Problems = []avalanchehistory.Problem{{Type: "1"}}
		}
	})).Problems
	if len(ended) != 1 || ended[0].CurrentDays != 0 {
		t.Errorf("a problem no longer listed = %+v", ended)
	}
}

// A backfilled day whose problems were never read says nothing about them.
func TestSeasonOf_GivenADayWhoseProblemsWereNotRead_ThenItCountsAsADayWithNoForecast(t *testing.T) {
	for listed, want := range map[string]int{"ww?": 2, "ww-": 2, "w?w": 1, "w-w": 1, "w?.": 0} {
		got := SeasonOf(days(len(listed), func(i int, d *Day) {
			switch listed[i] {
			case 'w':
				d.Avalanche = &Avalanches{Record: avalanchehistory.Record{Problems: []avalanchehistory.Problem{{Type: "windslab"}}}}
			case '?':
				d.Avalanche = &Avalanches{Record: avalanchehistory.Record{ProblemsSkipped: true}}
			case '.':
				d.Avalanche = &Avalanches{}
			}
		})).Problems
		if len(got) != 1 || got[0].FirstDay != "2026-12-01" || got[0].CurrentDays != want {
			t.Errorf("%s: problems = %+v, want %d current days", listed, got, want)
		}
	}
}

func TestSeasonOf_ReadsSnowAndFreezingFromTheStation(t *testing.T) {
	// -1 is a day with no reading.
	snow := []float64{0, 2, 10, 8, 1, 0, 0.4, -1, 0, 5, 0, 0, 0, 0}
	high := map[int]float64{0: 40, 3: 32.1, 5: 32, 6: 20}
	got := SeasonOf(days(len(snow), func(i int, d *Day) {
		d.Station = &snowpack.HistoryDay{}
		if snow[i] >= 0 {
			d.Station.NewSnowIn = &snow[i]
		}
		if f, ok := high[i]; ok {
			d.Station.HighF = &f
		}
	}))
	// December 2 to 4 is the largest; the 9 to 11 one shares no day with it. A window over the 8th is not known.
	if want := []Snowfall{{"2026-12-02", "2026-12-04", 20}, {"2026-12-09", "2026-12-11", 5}, {"2026-12-05", "2026-12-07", 1.4}}; !reflect.DeepEqual(got.Snowfalls, want) {
		t.Errorf("snowfalls = %+v, want %+v", got.Snowfalls, want)
	}
	if want := (&DrySpell{"2026-12-11", "2026-12-14", 4}); !reflect.DeepEqual(got.DrySpell, want) {
		t.Errorf("dry spell = %+v, want %+v", got.DrySpell, want)
	}
	if got.LastAboveFreezing != "2026-12-04" {
		t.Errorf("last above freezing = %s", got.LastAboveFreezing)
	}
}
