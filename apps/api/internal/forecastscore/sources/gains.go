package sources

import (
	"fmt"
	"math"
	"time"

	"medi/internal/forecastscore"
	"medi/internal/measuredwater"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

// GainsWater is the benchmark scores' measured water (MEDI-369): the nightly job's rule (MEDI-344) for every
// network. A day's water is the larger of the gauge gain (PREC) and the snow pillow gain (WTEQ), each the
// day's end-of-day reading minus the day before's, floored at 0; one gain alone where the station has only
// one; no value when neither has two readings. A SNOTEL station's readings come from AWDB, a British
// Columbia station's from the province's files, as for a saved area's scores.
type GainsWater struct {
	Provider DailyDataProvider
	BC       BCNetwork
}

// DailyWater returns one value per day with a gain; a day with neither gain has no key, never 0.
func (g GainsWater) DailyWater(st forecastscore.Station, begin, end string) (map[string]float64, error) {
	if st.Network == snowpack.NetworkBC {
		return MeasuredWater{BC: g.BC}.bcDailyWater(st, begin, end)
	}
	if g.Provider == nil {
		return nil, fmt.Errorf("no SNOTEL source for station %s", st.Triplet)
	}
	first, err := time.Parse(dateLayout, begin)
	if err != nil {
		return nil, err
	}
	last, err := time.Parse(dateLayout, end)
	if err != nil {
		return nil, err
	}
	// The first day's gain needs the day before's reading.
	before := first.AddDate(0, 0, -1).Format(dateLayout)
	data, err := g.Provider.GetDailyData(st.Triplet,
		[]string{snotel.WaterEquivalentElement, snotel.PrecipitationElement}, before, end)
	if err != nil {
		return nil, fmt.Errorf("failed to get measured water for station %s: %w", st.Triplet, err)
	}
	wteq, prec := map[string]float64{}, map[string]float64{}
	for _, sd := range data {
		if sd.StationTriplet != st.Triplet {
			continue
		}
		for _, el := range sd.Data {
			into := map[string]map[string]float64{
				snotel.WaterEquivalentElement: wteq, snotel.PrecipitationElement: prec,
			}[el.StationElement.ElementCode]
			if into == nil {
				continue
			}
			for _, v := range el.Values {
				if v.Value != nil && usableReading(*v.Value) {
					into[v.Date] = *v.Value
				}
			}
		}
	}
	at := func(values map[string]float64, date string) *float64 {
		if v, ok := values[date]; ok {
			return &v
		}
		return nil
	}
	out := map[string]float64{}
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		date, prev := d.Format(dateLayout), d.AddDate(0, 0, -1).Format(dateLayout)
		_, _, water := measuredwater.Gains(at(prec, prev), at(prec, date), at(wteq, prev), at(wteq, date))
		if water != nil && plausible(*water) {
			out[date] = *water
		}
	}
	return out, nil
}

// usableReading is a season-to-date reading that is a number and not below 0. It can be far above a day's
// water, so plausible's daily ceiling does not apply.
func usableReading(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}
