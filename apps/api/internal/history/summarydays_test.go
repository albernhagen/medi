package history

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"testing"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/snowpack"
	"medi/internal/summary"
)

// stubDays answers every read with history and err.
type stubDays struct {
	history *History
	err     error
	calls   int
}

func (s *stubDays) Get(context.Context, float64, float64, string, string) (*History, error) {
	s.calls++
	return s.history, s.err
}

func TestSummaryDays_GivesTheStoredDays(t *testing.T) {
	band := func(level int, given string) avalanchehistory.Band {
		return avalanchehistory.Band{Level: level, Given: given}
	}
	snow, depth, low, high := 6.0, 48.0, 9.0, 27.0
	service := &stubDays{history: &History{
		Station: &snowpack.StationHistory{Station: snowpack.Station{Name: "Red Mountain Pass", DistanceMiles: 0.5}},
		Days: []Day{
			{Date: "2026-12-24"},
			{Date: "2026-12-25", Avalanche: &Avalanches{}},
			{Date: "2026-12-26",
				Avalanche: &Avalanches{
					Record: avalanchehistory.Record{Problems: []avalanchehistory.Problem{{Type: "1", Name: "Wind Slab"}}},
					Today:  &avalanchehistory.DangerDay{Date: "2026-12-26", Upper: band(3, "3"), Middle: band(2, "2"), Lower: band(0, "earlyseason")}},
				Station: &snowpack.HistoryDay{NewSnowIn: &snow, DepthIn: &depth, LowF: &low, HighF: &high}},
		},
	}}
	got, err := SummaryDays{Service: service, Logger: slog.New(slog.DiscardHandler)}.RecentDays(37.8989, -107.7128, "2026-12-24", "2026-12-26")
	if err != nil {
		t.Fatal(err)
	}
	unrated, detail := avalanche.StoredBand(0, "earlyseason")
	rated := avalanche.BandDetail{State: avalanche.StateRated}
	want := &summary.RecentHistory{Station: "Red Mountain Pass", Days: []summary.PastDay{
		{Date: "2026-12-24"},
		{Date: "2026-12-25", Avalanche: &summary.PastAvalanche{Problems: []string{}}},
		{Date: "2026-12-26", NewSnowIn: &snow, DepthIn: &depth, LowF: &low, HighF: &high, Avalanche: &summary.PastAvalanche{
			Problems: []string{"Wind Slab"},
			Danger: &avalanche.DangerRating{Date: "2026-12-26", Upper: avalanche.DangerConsiderable, UpperDetail: rated,
				Middle: avalanche.DangerModerate, MiddleDetail: rated, Lower: unrated, LowerDetail: detail}}},
	}}
	if !reflect.DeepEqual(got, want) || service.calls != 1 {
		t.Errorf("RecentDays = %+v after %d reads, want %+v", got, service.calls, want)
	}
	if detail.State == avalanche.StateRated {
		t.Errorf("early season = %+v, want it off the scale", detail)
	}
}

func TestSummaryDays_GivenProblemsMediDidNotRead_ThenTheDaySaysSo(t *testing.T) {
	service := &stubDays{history: &History{Days: []Day{
		{Date: "2026-12-26", Avalanche: &Avalanches{Record: avalanchehistory.Record{ProblemsSkipped: true}}}}}}
	got, err := SummaryDays{Service: service, Logger: slog.New(slog.DiscardHandler)}.RecentDays(37.9, -107.7, "2026-12-26", "2026-12-26")
	if err != nil || !got.Days[0].Avalanche.ProblemsUnknown {
		t.Errorf("RecentDays = %+v, %v; want the problems unknown", got, err)
	}
}

func TestSummaryDays_GivenNoStationOrAFailedRead(t *testing.T) {
	service := &stubDays{history: &History{StationStatus: StationFailed, Days: []Day{{Date: "2026-12-26"}}}}
	source := SummaryDays{Service: service, Logger: slog.New(slog.DiscardHandler)}
	if got, err := source.RecentDays(37.9, -107.7, "2026-12-26", "2026-12-26"); err != nil || got.Station != "" || len(got.Days) != 1 {
		t.Errorf("without a station = %+v, %v", got, err)
	}
	service.history, service.err = nil, ErrDailyCap
	if got, err := source.RecentDays(37.9, -107.7, "2026-12-26", "2026-12-26"); got != nil || !errors.Is(err, ErrDailyCap) {
		t.Errorf("failed read = %+v, %v", got, err)
	}
}
