package weather

import (
	"fmt"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
)

// The days the clocks change in America/Denver, 25 and 23 hours long.
const (
	fallBackDay      = "2026-11-01"
	springForwardDay = "2026-03-08"
)

// dayTimes are one day's hourly labels as Open-Meteo writes them.
func dayTimes(date string) []string {
	times := make([]string, 24)
	for h := range times {
		times[h] = fmt.Sprintf("%sT%02d:00", date, h)
	}
	return times
}

// clockChangeShapes are the ways an answer can list a clock change day. They are built here, not recorded.
// Open-Meteo gives a whole answer one UTC offset (utc_offset_seconds, with evenly spaced hours), so it
// sends 24 rows for every day. The rows a local clock would have are accepted too.
var clockChangeShapes = []struct {
	name, date string
	times      []string
}{
	{"fall back, one offset", fallBackDay, dayTimes(fallBackDay)},
	{"fall back, local clock", fallBackDay, slices.Insert(dayTimes(fallBackDay), 2, fallBackDay+"T01:00")},
	{"spring forward, one offset", springForwardDay, dayTimes(springForwardDay)},
	{"spring forward, local clock", springForwardDay, slices.Delete(dayTimes(springForwardDay), 2, 3)},
}

// freezingOn is today's freezing level for an answer of these hours, read at noon on date. GFS has every
// hour at 9,000 feet; ECMWF has 7,000 with no value for the hour at gap (-1 for none).
func freezingOn(t *testing.T, date string, times []string, gap int) *FreezingRange {
	t.Helper()
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver"}
	r.Hourly.Time = times
	r.Hourly.FreezingLevelHeightGfsSeamless = hours(len(times), 9000)
	r.Hourly.FreezingLevelHeightEcmwfIfs = hours(len(times), 7000)
	if gap >= 0 {
		r.Hourly.FreezingLevelHeightEcmwfIfs[gap] = nil
	}
	now, err := time.Parse(time.RFC3339, date+"T19:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	service := NewTodayServiceWithProviders(&fakeForecastCache{fresh: withUpperAir(r)}, &fakeFetcher{}, fixedTimezone("America/Denver"), 16,
		slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return now })
	today, err := service.GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	return today.FreezingToday
}

func TestGetToday_GivenAClockChangeDay_ThenItsFreezingLevelRange(t *testing.T) {
	for _, tc := range clockChangeShapes {
		t.Run(tc.name, func(t *testing.T) {
			if f := freezingOn(t, tc.date, tc.times, -1); f == nil || f.LowFt != 8000 || f.HighFt != 8000 || f.Models != 2 {
				t.Errorf("freezing = %+v, want 8000 from 2 models", f)
			}
		})
	}
}

func TestGetToday_GivenAModelMissingAnHourOfAClockChangeDay_ThenItIsLeftOut(t *testing.T) {
	for _, tc := range clockChangeShapes {
		t.Run(tc.name, func(t *testing.T) {
			if f := freezingOn(t, tc.date, tc.times, 12); f == nil || f.LowFt != 9000 || f.Models != 1 {
				t.Errorf("freezing = %+v, want 9000 from GFS alone", f)
			}
		})
	}
}

func TestGetToday_GivenA25RowDayThatStopsBeforeItsLastHour_ThenNoFreezingLevel(t *testing.T) {
	times := slices.Insert(dayTimes(fallBackDay), 2, fallBackDay+"T01:00")[:24]
	if f := freezingOn(t, fallBackDay, times, -1); f != nil {
		t.Errorf("freezing = %+v, want nil", f)
	}
}

func TestComputeProbabilities_GivenAClockChangeDay_ThenItHasChancesFromTheMembersWithEveryHour(t *testing.T) {
	for _, tc := range clockChangeShapes {
		t.Run(tc.name, func(t *testing.T) {
			n := len(tc.times)
			gappy := constant(n, 0.5)
			gappy[12] = nil
			resp := ensembleResponse(n, map[string][]*float64{
				memberKey("snowfall", 0, openmeteo.EnsembleKeyGFS): constant(n, 0.5),
				memberKey("snowfall", 1, openmeteo.EnsembleKeyGFS): gappy,
			})
			resp.Hourly.Time = tc.times
			p, err := computeAtSevenToOne(t, resp)
			if err != nil {
				t.Fatal(err)
			}
			day := modelByID(t, p, EnsembleGFS).Days[0]
			if day.Snowfall.Members != 1 || day.SnowAtLeast[0].Members != 1 {
				t.Errorf("snowfall = %+v, chance = %+v; want 1 member", day.Snowfall, day.SnowAtLeast[0])
			}
		})
	}
}
