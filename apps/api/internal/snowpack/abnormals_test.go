package snowpack

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"
)

// Near Banff, Alberta. Young Pillow is made up, standing in for Akamina Pass 2 with its 7 years; the others
// are close to the real Sunshine Village and Skoki Lodge.
const banffLat, banffLon = 51.1784, -115.5708

var (
	youngPillow = NetworkStation{ID: "05BB999", Name: "Young Pillow", ElevationFt: 6000, Latitude: 51.17, Longitude: -115.56, URL: ABSourceURL}
	sunshine    = NetworkStation{ID: "05BB803", Name: "Sunshine Village", ElevationFt: 7316, Latitude: 51.077454, Longitude: -115.78159, URL: ABSourceURL}
	skoki       = NetworkStation{ID: "05CA805", Name: "Skoki Lodge", ElevationFt: 6955, Latitude: 51.542156, Longitude: -116.06097, URL: ABSourceURL}
	// nearBanffBC stands in for a British Columbia station west of the Divide, further than Sunshine Village.
	nearBanffBC = NetworkStation{ID: "2C99P", Name: "Divide Ridge", ElevationFt: 6500, Latitude: 51.0, Longitude: -116.0, URL: BCSourceURL}
)

// sunshineRecord has 38 past seasons whose December 28 values run 239 to 276 mm, median 257.5 mm, and 179 mm
// this December 28: 70%.
func sunshineRecord() []WaterValue {
	return bcRecord(1989, func(i int) float64 { return 239 + float64(i) }, 179)
}

func newABTestService(snotelStations []Station, p *fakeNormalsProvider, bc, ab *fakeBCNetwork) SeasonService {
	var bcNet, abNet WaterRecordNetwork
	if bc != nil {
		bcNet = bc
	}
	if ab != nil {
		abNet = ab
	}
	return NewSeasonServiceWithNetworks(fakeLister{stations: snotelStations}, NewSNOTELNormals(p), bcNet, abNet, nil,
		slog.New(slog.DiscardHandler), func() time.Time { return bcNormalsNow })
}

func TestGetSnowSeason_NearBanffAnswersFromTheAlbertaStation(t *testing.T) {
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, history: map[string][]WaterValue{"05BB803": sunshineRecord()}}
	got, err := newABTestService(nil, &fakeNormalsProvider{}, nil, ab).GetSnowSeason(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	sum := got.Summary
	if sum.Station.ID != "05BB803" || sum.Station.Network != NetworkAB || sum.Station.TimeZone() != abDayZone {
		t.Errorf("station = %+v", sum.Station)
	}
	if sum.PercentOfNormal == nil || *sum.PercentOfNormal != 70 || *sum.Normal.Years != 38 || sum.Normal.Period != ABNormalPeriod {
		t.Errorf("summary = %+v", sum)
	}
	if sum.Source.Name != ABSourceName || sum.Source.Attribution != ABAttribution {
		t.Errorf("source = %+v", sum.Source)
	}
	if d := got.Days[87]; d.Date != "2026-12-27" || d.WaterIn != nil {
		t.Errorf("Dec 27 = %+v, want missing, not 0", d)
	}
}

func TestGetSnowpackSummary_AlbertaStationUnder10YearsUsesTheNextNearest(t *testing.T) {
	ab := &fakeBCNetwork{
		stations: []NetworkStation{youngPillow, sunshine},
		history: map[string][]WaterValue{
			"05BB999": bcRecord(2019, func(int) float64 { return 200 }, 150),
			"05BB803": sunshineRecord(),
		},
	}
	got, err := newABTestService(nil, &fakeNormalsProvider{}, nil, ab).GetSnowpackSummary(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "05BB803" {
		t.Errorf("station = %s, want Sunshine Village past the 7-year station", got.Station.ID)
	}
}

func TestGetSnowpackSummary_AlbertaDownAnswersFromAnotherNetworkInRange(t *testing.T) {
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, historyErr: errors.New("rivers.alberta.ca returned status 503")}
	bc := &fakeBCNetwork{stations: []NetworkStation{nearBanffBC}, history: map[string][]WaterValue{"2C99P": revelstokeRecord()}}
	got, err := newABTestService(nil, &fakeNormalsProvider{}, bc, ab).GetSnowpackSummary(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "2C99P" || got.Station.Network != NetworkBC {
		t.Errorf("station = %+v, want the British Columbia station", got.Station)
	}
}

func TestGetSnowpackSummary_AlbertaDownWithNoOtherStationIsAFailure(t *testing.T) {
	ab := &fakeBCNetwork{stations: []NetworkStation{sunshine}, historyErr: errors.New("down")}
	_, err := newABTestService(nil, &fakeNormalsProvider{}, nil, ab).GetSnowpackSummary(banffLat, banffLon)
	if err == nil || errors.Is(err, ErrNoNormalStation) {
		t.Errorf("err = %v, want the source failure, not no station", err)
	}
}

func TestGetSnowpackSummary_NearestAcrossAllThreeNetworks(t *testing.T) {
	// Skoki Lodge is further from Banff than the British Columbia station, Sunshine Village nearer.
	ab := &fakeBCNetwork{stations: []NetworkStation{skoki, sunshine}, history: map[string][]WaterValue{
		"05CA805": sunshineRecord(), "05BB803": sunshineRecord(),
	}}
	bc := &fakeBCNetwork{stations: []NetworkStation{nearBanffBC}, history: map[string][]WaterValue{"2C99P": revelstokeRecord()}}
	got, err := newABTestService(nil, &fakeNormalsProvider{}, bc, ab).GetSnowpackSummary(banffLat, banffLon)
	if err != nil {
		t.Fatal(err)
	}
	if got.Station.ID != "05BB803" {
		t.Errorf("station = %s, want the nearest, Sunshine Village", got.Station.ID)
	}
}

func TestGetSnowpackSummary_AsksAtMost5AlbertaStations(t *testing.T) {
	var stations []NetworkStation
	for i := range 8 {
		stations = append(stations, NetworkStation{ID: fmt.Sprintf("05BB80%d", i), Name: "Young",
			Latitude: 51.17 - float64(i)*0.01, Longitude: -115.57})
	}
	young := bcRecord(2019, func(int) float64 { return 200 }, 150)
	history := map[string][]WaterValue{}
	for _, st := range stations {
		history[st.ID] = young
	}
	ab := &fakeBCNetwork{stations: stations, history: history}
	_, err := newABTestService(nil, &fakeNormalsProvider{}, nil, ab).GetSnowpackSummary(banffLat, banffLon)
	if !errors.Is(err, ErrNoNormalStation) {
		t.Fatalf("err = %v, want no station", err)
	}
	if len(ab.calls) != MaxNormalStationsTried {
		t.Errorf("asked %d Alberta stations, want %d", len(ab.calls), MaxNormalStationsTried)
	}
}

// countingNetwork counts calls for its station list.
type countingNetwork struct {
	fakeBCNetwork
	listed int
}

func (c *countingNetwork) Stations() ([]NetworkStation, error) {
	c.listed++
	return c.fakeBCNetwork.Stations()
}

func TestGetSnowpackSummary_FarFromAlbertaNeverAsksIt(t *testing.T) {
	ab := &countingNetwork{}
	svc := NewSeasonServiceWithNetworks(fakeLister{}, NewSNOTELNormals(&fakeNormalsProvider{}), nil, ab, nil,
		slog.New(slog.DiscardHandler), func() time.Time { return bcNormalsNow })
	if _, err := svc.GetSnowpackSummary(37.9, -107.7); !errors.Is(err, ErrNoNormalStation) {
		t.Errorf("err = %v, want no station", err)
	}
	if ab.listed != 0 || len(ab.calls) != 0 {
		t.Errorf("Alberta asked %d times for its list and %d for records, want none for a Colorado point", ab.listed, len(ab.calls))
	}
	if _, err := svc.GetSnowpackSummary(banffLat, banffLon); !errors.Is(err, ErrNoNormalStation) {
		t.Errorf("err = %v, want no station", err)
	}
	if ab.listed != 1 {
		t.Errorf("Alberta list asked %d times near Banff, want 1", ab.listed)
	}
}
