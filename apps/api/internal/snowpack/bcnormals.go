package snowpack

import (
	"fmt"
	"math"
	"time"
)

// British Columbia's snowpack against normal (MEDI-474, ADR-0187). The province publishes no daily normal as
// data, only every station's daily snow water back to 1967, so the normal is worked out here the province's
// own way: the median of the station's whole record for that calendar day, with at least MinBandSeasons
// years ("Percent of Period-of-Record Median").
const (
	// BCNormalPeriod is what a British Columbia station's normal covers.
	BCNormalPeriod = "all years on record"
)

// WaterRecordNetwork is a station network that gives each station's whole daily snow water record: British
// Columbia's, through bcsnow.Client, and Alberta's, through absnow.Client (MEDI-495). The adapter converts to
// inches and drops values that are not plausible, and caches its own answers.
type WaterRecordNetwork interface {
	// Stations returns the network's active stations.
	Stations() ([]NetworkStation, error)
	// WaterHistory returns one station's daily snow water, in inches, for every day it has a value: past
	// seasons and this one, oldest first, one per date. A missing day has no entry, never 0. An unknown
	// station has none.
	WaterHistory(stationID string) ([]WaterValue, error)
}

type bcNormals struct {
	net WaterRecordNetwork
}

// NewRecordNormals is the NormalsSource on a network that publishes each station's whole record, British
// Columbia's or Alberta's (MEDI-495): the normal for a date is the median of every past season's value on that
// calendar day, and the usual peak is the median of the past seasons' highest values on the median day they
// fall on.
func NewRecordNormals(net WaterRecordNetwork) NormalsSource {
	return &bcNormals{net: net}
}

// NewBCNormals is NewRecordNormals on British Columbia's stations.
func NewBCNormals(net WaterRecordNetwork) NormalsSource { return NewRecordNormals(net) }

func (b *bcNormals) RecentWater(st Station, begin, end string) (RecentWater, error) {
	from, err := time.Parse(dateLayout, begin)
	if err != nil {
		return RecentWater{}, fmt.Errorf("bad begin date %q: %w", begin, err)
	}
	to, err := time.Parse(dateLayout, end)
	if err != nil {
		return RecentWater{}, fmt.Errorf("bad end date %q: %w", end, err)
	}
	values, err := b.net.WaterHistory(st.ID)
	if err != nil {
		return RecentWater{}, err
	}
	byDate, past := splitRecord(values, seasonOf(to))
	byDay := pastByDay(past)
	out := RecentWater{Peak: usualPeak(past)}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		day := NormalDay{Date: date}
		if w, ok := byDate[date]; ok {
			day.WaterIn = &w
		}
		if n := byDay[statKey(d)]; len(n) >= MinBandSeasons {
			normal := quantile(n, 0.5)
			years := len(n)
			day.NormalIn, day.NormalYears = &normal, &years
		}
		out.Days = append(out.Days, day)
	}
	return out, nil
}

func (b *bcNormals) WaterRecord(st Station, end string) ([]WaterValue, error) {
	values, err := b.net.WaterHistory(st.ID)
	if err != nil {
		return nil, err
	}
	out := make([]WaterValue, 0, len(values))
	for _, v := range values {
		if v.Date <= end {
			out = append(out, v)
		}
	}
	return out, nil
}

// splitRecord sorts a record into the values by date and each past season's values by date, seasons before
// current. Values below 0, not finite or with a date that does not parse are dropped.
func splitRecord(values []WaterValue, current int) (map[string]float64, map[int]map[string]float64) {
	byDate := map[string]float64{}
	past := map[int]map[string]float64{}
	for _, v := range values {
		if math.IsNaN(v.WaterIn) || math.IsInf(v.WaterIn, 0) || v.WaterIn < 0 {
			continue
		}
		d, err := time.Parse(dateLayout, v.Date)
		if err != nil {
			continue
		}
		date := d.Format(dateLayout)
		byDate[date] = v.WaterIn
		if season := seasonOf(d); season < current {
			if past[season] == nil {
				past[season] = map[string]float64{}
			}
			past[season][date] = v.WaterIn
		}
	}
	return byDate, past
}

// pastByDay holds every past season's value for each day of the year, keyed MM-DD. February 29 is left out:
// statKey sends it to February 28.
func pastByDay(past map[int]map[string]float64) map[string][]float64 {
	out := map[string][]float64{}
	for _, days := range past {
		for date, w := range days {
			d, _ := time.Parse(dateLayout, date)
			if d.Month() == time.February && d.Day() == 29 {
				continue
			}
			key := d.Format("01-02")
			out[key] = append(out[key], w)
		}
	}
	return out
}

// usualPeak is the median of the past seasons' highest values and the median day they fall on, counting
// seasons with at least MinSeasonValues values. It is nil with fewer than MinBandSeasons such seasons.
func usualPeak(past map[int]map[string]float64) *UsualPeak {
	var peaks, offsets []float64
	for _, days := range past {
		if len(days) < MinSeasonValues {
			continue
		}
		peak, peakDate := -1.0, ""
		for date, w := range days {
			// On a tie, the earlier day is the peak's day.
			if w > peak || (w == peak && date < peakDate) {
				peak, peakDate = w, date
			}
		}
		d, _ := time.Parse(dateLayout, peakDate)
		peaks = append(peaks, peak)
		offsets = append(offsets, float64(seasonDayOffset(d)))
	}
	if len(peaks) < MinBandSeasons {
		return nil
	}
	day := peakReference.AddDate(0, 0, int(math.Round(quantile(offsets, 0.5))))
	return &UsualPeak{WaterIn: quantile(peaks, 0.5), Month: int(day.Month()), Day: day.Day()}
}

// peakReference is the October 1 of a season with no February 29, so a day offset names the same calendar
// day in every season.
var peakReference = seasonStart(2026)

// seasonDayOffset is how many days after October 1 the date's calendar day falls in a season with no
// February 29. February 29 counts as February 28.
func seasonDayOffset(d time.Time) int {
	month, day := d.Month(), d.Day()
	if month == time.February && day == 29 {
		day = 28
	}
	year := peakReference.Year()
	if month < time.October {
		year++
	}
	ref := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return int(ref.Sub(peakReference).Hours() / 24)
}
