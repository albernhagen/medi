package sources

import (
	"errors"
	"testing"

	"medi/internal/forecastscore"
	"medi/internal/providers/snotel"
	"medi/internal/snowpack"
)

type fakeDailyRange struct {
	data       []snotel.StationData
	elements   []string
	begin, end string
	err        error
}

func (f *fakeDailyRange) GetDailyData(_ string, elements []string, begin, end string) ([]snotel.StationData, error) {
	f.elements, f.begin, f.end = elements, begin, end
	return f.data, f.err
}

func values(pairs ...any) []snotel.Value {
	var out []snotel.Value
	for i := 0; i < len(pairs); i += 2 {
		v := snotel.Value{Date: pairs[i].(string)}
		if f, ok := pairs[i+1].(float64); ok {
			v.Value = &f
		}
		out = append(out, v)
	}
	return out
}

func element(code string, vs []snotel.Value) snotel.ElementData {
	return snotel.ElementData{StationElement: snotel.StationElement{ElementCode: code}, Values: vs}
}

func sameWater(t *testing.T, got, want map[string]float64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for d, v := range want {
		if g, ok := got[d]; !ok || g != v {
			t.Errorf("%s = %v (present %v), want %v", d, g, ok, v)
		}
	}
}

var snotelStation = forecastscore.Station{ID: "713", Triplet: "713:CO:SNTL", Network: snowpack.NetworkSNOTEL}

func TestGainsWater_GivenASnotelStation_ThenTheLargerEndOfDayGainFlooredAtZero(t *testing.T) {
	p := &fakeDailyRange{data: []snotel.StationData{
		{StationTriplet: "999:CO:SNTL", Data: []snotel.ElementData{element("PREC", values("2026-12-26", 50.0, "2026-12-27", 99.0))}},
		{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
			element("WTEQ", values("2026-12-25", 10.0, "2026-12-26", 10.5, "2026-12-27", 10.2, "2026-12-28", 10.4, "2026-12-29", nil)),
			element("PREC", values("2026-12-25", 20.0, "2026-12-26", 20.3, "2026-12-27", 20.1, "2026-12-28", nil, "2026-12-29", nil)),
		}},
	}}

	got, err := GainsWater{Provider: p}.DailyWater(snotelStation, "2026-12-26", "2026-12-29")
	if err != nil {
		t.Fatal(err)
	}
	if p.begin != "2026-12-25" || p.end != "2026-12-29" {
		t.Errorf("asked %s to %s, want the day before the first day through the last", p.begin, p.end)
	}
	if len(p.elements) != 2 || p.elements[0] != "WTEQ" || p.elements[1] != "PREC" {
		t.Errorf("elements = %v, want WTEQ and PREC", p.elements)
	}
	// 26: pillow 0.5 beats gauge 0.3. 27: both fall, floored at 0. 28: the pillow alone, 0.2. 29: neither
	// element has a reading, so the day is missing, not 0.
	sameWater(t, got, map[string]float64{"2026-12-26": 0.5, "2026-12-27": 0, "2026-12-28": 0.2})
}

func TestGainsWater_GivenTheGaugeGainIsLarger_ThenTheGaugeGain(t *testing.T) {
	p := &fakeDailyRange{data: []snotel.StationData{{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
		element("WTEQ", values("2026-12-25", 10.0, "2026-12-26", 10.1)),
		element("PREC", values("2026-12-25", 20.0, "2026-12-26", 20.4)),
	}}}}
	got, err := GainsWater{Provider: p}.DailyWater(snotelStation, "2026-12-26", "2026-12-26")
	if err != nil {
		t.Fatal(err)
	}
	sameWater(t, got, map[string]float64{"2026-12-26": 0.4})
}

func TestGainsWater_GivenAMissingPreviousDay_ThenTheDayIsSkipped(t *testing.T) {
	p := &fakeDailyRange{data: []snotel.StationData{{StationTriplet: "713:CO:SNTL", Data: []snotel.ElementData{
		element("WTEQ", values("2026-12-25", 10.0, "2026-12-27", 11.0)),
		element("PREC", values("2026-12-25", 20.0, "2026-12-27", 21.0)),
	}}}}
	got, err := GainsWater{Provider: p}.DailyWater(snotelStation, "2026-12-26", "2026-12-27")
	if err != nil {
		t.Fatal(err)
	}
	// No reading on the 26th: neither the 26th nor the 27th has a gain, so both are left out.
	sameWater(t, got, map[string]float64{})
}

func TestGainsWater_GivenABCStation_ThenTheBCRule(t *testing.T) {
	bc := &fakeBC{days: []snowpack.DailyWater{
		{Date: "2026-12-25", WaterIn: ptr(10), PrecipIn: ptr(20)},
		{Date: "2026-12-26", WaterIn: ptr(10.6), PrecipIn: ptr(20.2)},
		{Date: "2026-12-27", WaterIn: nil, PrecipIn: nil},
	}}
	st := forecastscore.Station{ID: "2A99P", Triplet: "BC:2A99P", Network: snowpack.NetworkBC}
	got, err := GainsWater{BC: bc}.DailyWater(st, "2026-12-26", "2026-12-27")
	if err != nil {
		t.Fatal(err)
	}
	if bc.asked != "2A99P" {
		t.Errorf("asked %q, want the station id", bc.asked)
	}
	sameWater(t, got, map[string]float64{"2026-12-26": 0.6})
}

func TestGainsWater_GivenASourceFailsOrIsMissing_ThenAnError(t *testing.T) {
	cause := errors.New("down")
	if _, err := (GainsWater{Provider: &fakeDailyRange{err: cause}}).DailyWater(snotelStation, "2026-12-26", "2026-12-27"); !errors.Is(err, cause) {
		t.Errorf("err = %v, want the cause", err)
	}
	if _, err := (GainsWater{}).DailyWater(snotelStation, "2026-12-26", "2026-12-27"); err == nil {
		t.Error("no SNOTEL source: want an error")
	}
	bcStation := forecastscore.Station{ID: "2A99P", Network: snowpack.NetworkBC}
	if _, err := (GainsWater{}).DailyWater(bcStation, "2026-12-26", "2026-12-27"); err == nil {
		t.Error("no BC source: want an error")
	}
}
