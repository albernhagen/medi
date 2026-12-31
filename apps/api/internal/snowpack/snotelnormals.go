package snowpack

import (
	"math"

	"medi/internal/providers/snotel"
)

// SNOTELNormalsProvider is the part of the AWDB REST API the SNOTEL normals source uses. snotel.Client
// implements it.
type SNOTELNormalsProvider interface {
	GetDailyDataWithNormals(triplet string, elements []string, begin, end string) ([]snotel.StationData, error)
	GetDailyRecord(triplet, element, begin, end string) ([]snotel.StationData, error)
}

type snotelNormals struct {
	provider SNOTELNormalsProvider
}

// NewSNOTELNormals is the NormalsSource on SNOTEL: snow water equivalent (element WTEQ) with the 1991 to 2020
// daily median as the normal and the median peak as the usual peak.
func NewSNOTELNormals(provider SNOTELNormalsProvider) NormalsSource {
	return &snotelNormals{provider: provider}
}

func (n *snotelNormals) RecentWater(st Station, begin, end string) (RecentWater, error) {
	data, err := n.provider.GetDailyDataWithNormals(st.Triplet, []string{snotel.WaterEquivalentElement}, begin, end)
	if err != nil {
		return RecentWater{}, err
	}
	var out RecentWater
	for _, el := range waterElements(st.Triplet, data) {
		if out.Peak == nil {
			out.Peak = mapPeak(el.TimingCentralTendencies)
		}
		for _, v := range el.Values {
			out.Days = append(out.Days, NormalDay{Date: v.Date, WaterIn: validWater(v.Value), NormalIn: validWater(v.Median)})
		}
	}
	return out, nil
}

func (n *snotelNormals) WaterRecord(st Station, end string) (WaterRecord, error) {
	data, err := n.provider.GetDailyRecord(st.Triplet, snotel.WaterEquivalentElement, snotel.RecordBegin, end)
	if err != nil {
		return WaterRecord{}, err
	}
	var out WaterRecord
	for _, el := range waterElements(st.Triplet, data) {
		for _, v := range el.Values {
			if w := validWater(v.Value); w != nil {
				out.Values = append(out.Values, WaterValue{Date: v.Date, WaterIn: *w})
			}
		}
	}
	return out, nil
}

// waterElements returns the station's WTEQ elements in the answer.
func waterElements(triplet string, data []snotel.StationData) []snotel.ElementData {
	var out []snotel.ElementData
	for _, sd := range data {
		if sd.StationTriplet != triplet {
			continue
		}
		for _, el := range sd.Data {
			if el.StationElement.ElementCode == snotel.WaterEquivalentElement {
				out = append(out, el)
			}
		}
	}
	return out
}

// validWater is v when it is a finite number of 0 or more, else nil: missing, never 0.
func validWater(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
		return nil
	}
	w := *v
	return &w
}

// mapPeak is the median peak, or nil when it is absent or not a real day and value.
func mapPeak(t *snotel.TimingCentralTendencies) *UsualPeak {
	if t == nil || t.MedianPeak == nil {
		return nil
	}
	p := t.MedianPeak
	w := validWater(p.Value)
	if w == nil || p.Month < 1 || p.Month > 12 || p.Day < 1 || p.Day > 31 {
		return nil
	}
	return &UsualPeak{WaterIn: *w, Month: p.Month, Day: p.Day}
}
