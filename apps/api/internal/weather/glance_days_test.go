package weather

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"medi/internal/providers/openmeteo"
	"medi/internal/types"
)

const (
	mst = -7 * 3600
	mdt = -6 * 3600
)

// intHours is n hourly values, each v.
func intHours(n, v int) []*int {
	out := make([]*int, n)
	for i := range out {
		out[i] = intPtr(v)
	}
	return out
}

// daysAnswer is n empty hours in Denver, labelled from midnight on date at one UTC offset, as Open-Meteo does.
func daysAnswer(t *testing.T, date string, offset, n int) *openmeteo.ForecastAPIResponse {
	t.Helper()
	start, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	r := &openmeteo.ForecastAPIResponse{Timezone: "America/Denver", UtcOffsetSeconds: offset}
	for i := range n {
		r.Hourly.Time = append(r.Hourly.Time, start.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
	}
	return r
}

// daysAt is the glance's days for the saved answer r, read at now (RFC 3339), with no call allowed.
func daysAt(t *testing.T, r *openmeteo.ForecastAPIResponse, now string) []GlanceDay {
	t.Helper()
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &fakeFetcher{err: errors.New("must not be called")}
	service := NewTodayServiceWithProviders(&fakeForecastCache{fresh: withUpperAir(r)}, fetcher, fixedTimezone("America/Denver"), 16,
		slog.New(slog.NewTextHandler(io.Discard, nil)), func() time.Time { return at })
	today, err := service.GetToday(todayPoint)
	if err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 0 || len(today.Days) != 3 {
		t.Fatalf("calls = %d, days = %+v; want no call and 3 days", fetcher.calls, today.Days)
	}
	return today.Days
}

func wantRange(t *testing.T, name string, got *LikelyRange, average, low, high float64) {
	t.Helper()
	if got == nil || !near(got.Average, average) || !near(got.LikelyLow, low) || !near(got.LikelyHigh, high) {
		t.Errorf("%s = %+v, want %v (%v to %v)", name, got, average, low, high)
	}
}

func TestNewLikelyRange_GivenTheModelsValues_ThenPercentilesFromFourModels(t *testing.T) {
	if got := newLikelyRange(nil); got != nil {
		t.Errorf("no models: %+v, want nil", got)
	}
	wantRange(t, "3 models", newLikelyRange([]float64{-6, 0, 3}), -1, -6, 3)
	wantRange(t, "4 models", newLikelyRange([]float64{8, 1, 4, 3}), 4, 2.5, 5)
}

func TestGetToday_GivenFiveModels_ThenEachDaysTemperatureWindAndFreezingLevelAsLikelyRanges(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	h.Temperature2MGemSeamless, h.Temperature2MEcmwfIfs, h.Temperature2MGfsSeamless = hours(n, 10), hours(n, 12), hours(n, 14)
	h.Temperature2MIconSeamless, h.Temperature2MNcepNbmConus = hours(n, 16), hours(n, 38)
	// AIGFS is not in consensus and never counts.
	h.Temperature2MNcepAigfs025, h.WindSpeed10MNcepAigfs025 = hours(n, 90), hours(n, 90)
	// Tomorrow NBM's high is at 02:00 and its low at 23:00: the temperature is over the whole day.
	*h.Temperature2MNcepNbmConus[26], *h.Temperature2MNcepNbmConus[47] = 43, -2
	// Wind and the freezing level are for the daytime: the hours at 05:00 and 18:00 don't count.
	h.WindSpeed10MGemSeamless, h.WindSpeed10MEcmwfIfs = hours(n, 6), hours(n, 12)
	*h.WindSpeed10MGemSeamless[5], *h.WindSpeed10MGemSeamless[18] = 90, 90
	*h.WindSpeed10MGemSeamless[6], *h.WindSpeed10MGemSeamless[17] = 12, 12
	h.FreezingLevelHeightGfsSeamless, h.FreezingLevelHeightGemSeamless = hours(n, 7000), hours(n, 8000)
	*h.FreezingLevelHeightGfsSeamless[5], *h.FreezingLevelHeightGfsSeamless[18], *h.FreezingLevelHeightGfsSeamless[12] = 15000, 15000, 9000

	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	for i, date := range []string{"2026-12-26", "2026-12-27", "2026-12-28"} {
		if days[i].Date != date {
			t.Errorf("day %d is %s, want %s", i, days[i].Date, date)
		}
	}
	wantRange(t, "today's high", days[0].HighF, 18, 12, 16)
	wantRange(t, "tomorrow's high", days[1].HighF, 19, 12, 16)
	wantRange(t, "tomorrow's low", days[1].LowF, 10, 10, 14)
	// GEM's mean is 7: 10 hours at 6 mph and 2 at 12.
	wantRange(t, "today's wind", days[0].WindMph, 9.5, 7, 12)
	wantRange(t, "today's freezing level", days[0].FreezingFt, 8500, 8000, 9000)
	wantRange(t, "the day after's freezing level", days[2].FreezingFt, 7500, 7000, 8000)
	if days[0].Gust != nil || days[0].Sky != nil {
		t.Errorf("gust = %+v, sky = %+v; want none: no model sends them", days[0].Gust, days[0].Sky)
	}
}

func TestGetToday_GivenGusts_ThenTheirRangeAndTheHourTheAveragePeaksWithItsDirection(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	h.WindGusts10MGemSeamless, h.WindGusts10MEcmwfIfs, h.WindGusts10MGfsSeamless = hours(n, 10), hours(n, 10), hours(n, 99)
	// GEM alone peaks at 03:00 with 40; both blow 38 at 14:00, where the average is highest.
	*h.WindGusts10MGemSeamless[3], *h.WindGusts10MGemSeamless[14], *h.WindGusts10MEcmwfIfs[14] = 40, 38, 38
	// GFS lacks one hour, so neither its 99 mph nor its direction counts.
	h.WindGusts10MGfsSeamless[20] = nil
	h.WindDirection10MGemSeamless, h.WindDirection10MEcmwfIfs, h.WindDirection10MGfsSeamless = intHours(n, 90), intHours(n, 90), intHours(n, 90)
	h.WindDirection10MGemSeamless[14], h.WindDirection10MEcmwfIfs[14] = intPtr(350), intPtr(20)
	// Tomorrow the two directions cancel out; the day after there is none.
	h.WindDirection10MGemSeamless[24] = intPtr(270)
	for i := 48; i < n; i++ {
		h.WindDirection10MGemSeamless[i], h.WindDirection10MEcmwfIfs[i], h.WindGusts10MGfsSeamless[i] = nil, nil, nil
	}
	h.WindGusts10MGfsSeamless[30] = nil

	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	g := days[0].Gust
	if g == nil {
		t.Fatal("no gust today")
	}
	wantRange(t, "today's gust", &g.LikelyRange, 39, 38, 40)
	if at := g.PeaksAt.Format(time.RFC3339); at != "2026-12-26T14:00:00-07:00" {
		t.Errorf("peaks at %s, want 14:00 in Denver", at)
	}
	if g.WindFromDeg == nil || *g.WindFromDeg != 5 {
		t.Errorf("direction = %v, want 5: the mean of 350 and 20", g.WindFromDeg)
	}
	for _, d := range days[1:] {
		if d.Gust == nil || !near(d.Gust.Average, 10) || d.Gust.WindFromDeg != nil {
			t.Errorf("%s gust = %+v, want 10 mph with no direction", d.Date, d.Gust)
		}
	}
}

func TestGetToday_GivenAModelMissingAnHour_ThenItIsOutOfOnlyTheValuesThatNeedIt(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	h.Temperature2MGemSeamless, h.Temperature2MEcmwfIfs = hours(n, 10), hours(n, 20)
	h.WindSpeed10MGemSeamless, h.WindSpeed10MEcmwfIfs = hours(n, 10), hours(n, 20)
	// ECMWF misses 03:00 today, which is outside the daytime, and has nothing on the last day. GEM misses
	// noon tomorrow and the last day's.
	h.Temperature2MEcmwfIfs[3], h.WindSpeed10MEcmwfIfs[3] = nil, nil
	h.WindSpeed10MGemSeamless[36], h.WindSpeed10MGemSeamless[60] = nil, nil
	h.WindSpeed10MEcmwfIfs = h.WindSpeed10MEcmwfIfs[:48]

	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	wantRange(t, "today's high", days[0].HighF, 10, 10, 10)
	wantRange(t, "today's wind", days[0].WindMph, 15, 10, 20)
	wantRange(t, "tomorrow's high", days[1].HighF, 15, 10, 20)
	wantRange(t, "tomorrow's wind", days[1].WindMph, 20, 20, 20)
	if days[2].WindMph != nil {
		t.Errorf("the day after's wind = %+v, want none", days[2].WindMph)
	}
}

func TestGetToday_GivenTheAnswerStopsAnHourShort_ThenThatDayHasNoValues(t *testing.T) {
	const n = 3*24 - 1
	r := daysAnswer(t, "2026-12-26", mst, n)
	r.Hourly.Temperature2MGemSeamless, r.Hourly.WindSpeed10MGemSeamless = hours(n, 10), hours(n, 10)
	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	if days[1].HighF == nil || days[2] != (GlanceDay{Date: "2026-12-28"}) {
		t.Errorf("days = %+v, want no values on the last", days)
	}
}

func TestGetToday_GivenAnotherElevation_ThenItsDaysHaveItsTemperatureAndTheSameWind(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	// Rain at 36°F at 10,000 ft falls as snow 2,000 ft up.
	h.Temperature2MGemSeamless, h.WindGusts10MGemSeamless, h.CloudCoverGemSeamless = hours(n, 36), hours(n, 25), intHours(n, 100)
	h.PrecipitationGemSeamless, h.SnowfallGemSeamless = hours(n, 0.05), hours(n, 0)
	point := todayPoint
	point.Elevation = types.NewElevationFromFeet(10000)
	today, err := newTestToday(&fakeForecastCache{fresh: withUpperAir(r)}, &fakeFetcher{}).GetToday(point, 12000)
	if err != nil {
		t.Fatal(err)
	}
	up := today.AtElevation(12000).Days[1]
	own := today.Days[1]
	wantRange(t, "own high", own.HighF, 36, 36, 36)
	moved := 36 + TemperatureShiftF(10000, 12000)
	wantRange(t, "high at 12,000 ft", up.HighF, moved, moved, moved)
	wantRange(t, "gust at 12,000 ft", &up.Gust.LikelyRange, 25, 25, 25)
	if own.Sky == nil || own.Sky.Word != SkyRain || up.Sky == nil || up.Sky.Word != SkySnow {
		t.Errorf("sky = %+v, at 12,000 ft %+v; want rain, then snow", own.Sky, up.Sky)
	}
}

// The clocks go back at 02:00 on 2026-11-01, so that day is 25 hours. At the summer offset its last hour is
// labelled midnight on the 2nd.
func TestGetToday_GivenTheClocksGoBackTomorrow_ThenThatDayHasIts25Hours(t *testing.T) {
	const n = 4 * 24
	r := daysAnswer(t, "2026-10-31", mdt, n)
	h := &r.Hourly
	h.Temperature2MGemSeamless, h.WindGusts10MGemSeamless = hours(n, 30), hours(n, 10)
	*h.Temperature2MGemSeamless[48], *h.WindGusts10MGemSeamless[48] = 40, 50 // 23:00 on the 1st
	*h.Temperature2MGemSeamless[49] = 55                                     // 00:00 on the 2nd
	h.WindSpeed10MGemSeamless = hours(n, 5)
	*h.WindSpeed10MGemSeamless[24+6], *h.WindSpeed10MGemSeamless[24+18] = 90, 17 // 05:00 and 17:00 on the 1st

	days := daysAt(t, r, "2026-10-31T18:00:00Z")
	wantRange(t, "high on the 1st", days[1].HighF, 40, 40, 40)
	wantRange(t, "wind on the 1st", days[1].WindMph, 6, 6, 6)
	wantRange(t, "high on the 2nd", days[2].HighF, 55, 55, 55)
	if g := days[1].Gust; g == nil || g.PeaksAt.Format(time.RFC3339) != "2026-11-01T23:00:00-07:00" {
		t.Errorf("gust on the 1st = %+v, want its peak at 23:00", g)
	}

	// A model that lacks the 25th hour is left out of the day.
	h.Temperature2MGemSeamless[48] = nil
	if days := daysAt(t, r, "2026-10-31T18:00:00Z"); days[1].HighF != nil || days[2].HighF == nil {
		t.Errorf("highs = %+v, %+v; want none on the 1st only", days[1].HighF, days[2].HighF)
	}
}

// An answer fetched after the clocks went back starts at midnight at the winter offset, 01:00 before the
// change: 24 of the day's 25 hours.
func TestGetToday_GivenTheClocksWentBackThisMorning_ThenTodayHasTheHoursThatAreLeft(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-11-01", mst, n)
	r.Hourly.Temperature2MGemSeamless = hours(n, 30)
	*r.Hourly.Temperature2MGemSeamless[23], *r.Hourly.Temperature2MGemSeamless[24] = 40, 55
	days := daysAt(t, r, "2026-11-01T18:00:00Z")
	wantRange(t, "today's high", days[0].HighF, 40, 40, 40)
	wantRange(t, "tomorrow's high", days[1].HighF, 55, 55, 55)
}

// The clocks go forward at 02:00 on 2026-03-08, so that day is 23 hours. At the winter offset the hour
// labelled 23:00 is midnight on the 9th.
func TestGetToday_GivenTheClocksGoForwardTomorrow_ThenThatDayHasIts23Hours(t *testing.T) {
	const n = 4 * 24
	r := daysAnswer(t, "2026-03-07", mst, n)
	r.Hourly.Temperature2MGemSeamless = hours(n, 30)
	*r.Hourly.Temperature2MGemSeamless[24+22], *r.Hourly.Temperature2MGemSeamless[24+23] = 40, 55
	days := daysAt(t, r, "2026-03-07T18:00:00Z")
	wantRange(t, "high on the 8th", days[1].HighF, 40, 40, 40)
	wantRange(t, "high on the 9th", days[2].HighF, 55, 55, 55)
}

func TestGetToday_GivenTheModelsSkies_ThenTheMostCommonWordAndHowManyAgree(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	dry := hours(n, 0)
	h.PrecipitationGemSeamless, h.SnowfallGemSeamless, h.CloudCoverGemSeamless = dry, dry, intHours(n, 10)
	h.PrecipitationEcmwfIfs, h.SnowfallEcmwfIfs, h.CloudCoverEcmwfIfs = dry, dry, intHours(n, 10)
	h.PrecipitationIconSeamless, h.SnowfallIconSeamless, h.CloudCoverIconSeamless = dry, dry, intHours(n, 100)
	// GFS sends no cloud cover at noon tomorrow, so it has a word today and none tomorrow.
	h.PrecipitationGfsSeamless, h.SnowfallGfsSeamless, h.CloudCoverGfsSeamless = dry, dry, intHours(n, 100)
	h.CloudCoverGfsSeamless[36] = nil

	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	if s := days[0].Sky; s == nil || *s != (DaySky{Word: SkyCloudy, Agree: 2, Models: 4}) {
		t.Errorf("today's sky = %+v, want a tie to go to Cloudy, 2 of 4", s)
	}
	if s := days[1].Sky; s == nil || *s != (DaySky{Word: SkySunny, Agree: 2, Models: 3}) {
		t.Errorf("tomorrow's sky = %+v, want Sunny, 2 of 3", s)
	}
}

func TestGetToday_GivenSnowAndCloudAtNight_ThenTheSkyIsTheDaytimes(t *testing.T) {
	const n = 3 * 24
	r := daysAnswer(t, "2026-12-26", mst, n)
	h := &r.Hourly
	h.PrecipitationGemSeamless, h.SnowfallGemSeamless, h.CloudCoverGemSeamless = hours(n, 0), hours(n, 0), intHours(n, 0)
	h.PrecipitationEcmwfIfs, h.SnowfallEcmwfIfs, h.CloudCoverEcmwfIfs = hours(n, 0), hours(n, 0), intHours(n, 0)
	snowAt := func(i int) { *h.PrecipitationGemSeamless[i], *h.SnowfallGemSeamless[i] = 0.02, 0.14 }
	// Today is clear from 06:00 to 18:00. In every other hour GEM has snow and ECMWF cloud.
	for i := range 24 {
		if i < 6 || i >= 18 {
			snowAt(i)
			h.CloudCoverEcmwfIfs[i] = intPtr(100)
		}
	}
	// Tomorrow only 2 of GEM's 4 hours of snow are in the daytime: 05:00 and 18:00 don't count.
	for _, hour := range []int{5, 6, 17, 18} {
		snowAt(24 + hour)
	}
	// The day after, all 3 are: 06:00 and 17:00 count.
	for _, hour := range []int{6, 12, 17} {
		snowAt(48 + hour)
	}

	days := daysAt(t, r, "2026-12-26T18:00:00Z")
	for i, want := range []DaySky{
		{Word: SkySunny, Agree: 2, Models: 2},
		{Word: SkySunny, Agree: 2, Models: 2},
		{Word: SkySnow, Agree: 1, Models: 2}, // snow wins the tie with ECMWF's Sunny
	} {
		if s := days[i].Sky; s == nil || *s != want {
			t.Errorf("%s sky = %+v, want %+v", days[i].Date, s, want)
		}
	}
}

func TestModelSky_GivenCloudAndWater_ThenTheDayCardsWord(t *testing.T) {
	daytime := []int{0, 1, 2, 3, 4, 5}
	for _, tc := range []struct {
		name  string
		cover []int
		// snow and rain are inches of water an hour.
		snow, rain []float64
		want       SkyWord
	}{
		{"clear", []int{0, 0, 31, 31, 0, 0}, nil, nil, SkySunny},
		{"3 to 5 eighths", []int{32, 32, 68, 68, 0, 100}, nil, nil, SkyPartlyCloudy},
		{"6 eighths", []int{69, 69, 69, 69, 0, 0}, nil, nil, SkyCloudy},
		{"a tie goes to the cloudier word", []int{0, 0, 0, 50, 50, 50}, nil, nil, SkyPartlyCloudy},
		{"3 hours of snow", []int{0, 0, 0, 0, 0, 0}, []float64{0.01, 0.01, 0.01, 0, 0, 0}, nil, SkySnow},
		{"2 hours of rain count as cloudy", []int{0, 0, 0, 100, 0, 0}, nil, []float64{0.1, 0.1, 0, 0, 0, 0}, SkyCloudy},
		{"3 hours of rain", []int{0, 0, 0, 0, 0, 0}, nil, []float64{0.1, 0.1, 0.1, 0, 0, 0}, SkyRain},
		{"snow wins a tie with rain", []int{0, 0, 0, 0, 0, 0}, []float64{0.1, 0.1, 0.1, 0, 0, 0}, []float64{0, 0, 0, 0.1, 0.1, 0.1}, SkySnow},
		{"a trace is dry", []int{0, 0, 0, 0, 0, 0}, []float64{0.009, 0.009, 0.009, 0.009, 0, 0}, nil, SkySunny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h hourlyColumns
			for i := range daytime {
				var snow, rain float64
				if tc.snow != nil {
					snow = tc.snow[i]
				}
				if tc.rain != nil {
					rain = tc.rain[i]
				}
				h.cloudCover = append(h.cloudCover, intPtr(tc.cover[i]))
				h.precipitation = append(h.precipitation, pointer(snow+rain))
				h.rain = append(h.rain, pointer(rain))
			}
			// NBM sends its own rain, so the test sets the split directly.
			c := modelColumns{model: ModelNcepNbmConus, hourly: h}
			if got, ok := modelSky(c, daytime); !ok || got != tc.want {
				t.Errorf("sky = %q, %v; want %q", got, ok, tc.want)
			}
			c.hourly.rain[5] = nil
			if got, ok := modelSky(c, daytime); ok {
				t.Errorf("with an hour's rain missing: %q, want none", got)
			}
		})
	}
}
