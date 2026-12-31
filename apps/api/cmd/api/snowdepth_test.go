package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"medi/internal/snowpack"

	"github.com/gin-gonic/gin"
)

type stubSnowDepthService struct {
	depth    *snowpack.SnowDepth
	stations []snowpack.StationReadings
	err      error
	// unavailable are the stations whose source call failed.
	unavailable []snowpack.Station
	// sources are the sources asked.
	sources []snowpack.SourceStatus
	// snotelStations is GetNearbySNOTELStations' answer; nil gives the SNOTEL stations in stations.
	snotelStations []snowpack.StationReadings
}

func (s *stubSnowDepthService) GetNearbySNOTELStations(float64, float64) (snowpack.NearbyStations, error) {
	got := s.snotelStations
	if got == nil {
		for _, r := range s.stations {
			if r.Station.Network == snowpack.NetworkSNOTEL {
				got = append(got, r)
			}
		}
	}
	return snowpack.NearbyStations{Stations: got, Sources: s.sources}, s.err
}

func (s *stubSnowDepthService) GetSnowDepth(float64, float64) (*snowpack.SnowDepth, error) {
	return s.depth, s.err
}

func (s *stubSnowDepthService) GetNearbyStations(float64, float64) (snowpack.NearbyStations, error) {
	return snowpack.NearbyStations{Stations: s.stations, Unavailable: s.unavailable, Sources: s.sources}, s.err
}

func (s *stubSnowDepthService) GetMapStations(float64, float64) (snowpack.MapStations, error) {
	return snowpack.MapStations{Stations: s.stations, Sources: s.sources}, s.err
}

func (s *stubSnowDepthService) GetStationReadings(st snowpack.Station) (*snowpack.StationReadings, error) {
	for _, r := range s.stations {
		if r.Station.ID == st.ID {
			return &r, s.err
		}
	}
	return nil, s.err
}

func (s *stubSnowDepthService) ListStations() ([]snowpack.Station, error) {
	return nil, s.err
}

func getSnowDepth(t *testing.T, svc snowpack.Service, query string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	app := &App{router: gin.New(), logger: slog.New(slog.DiscardHandler), snowDepthService: svc}
	app.router.GET("/snow/depth", app.handleGetSnowDepth)
	w := httptest.NewRecorder()
	app.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/snow/depth"+query, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", w.Body)
	}
	return w, body
}

func redMountainDepth() *snowpack.SnowDepth {
	start := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	days := make([]snowpack.Day, snowpack.Days)
	for i := range days {
		days[i] = snowpack.Day{Date: start.AddDate(0, 0, i).Format("2006-01-02")}
	}
	zero, depth := 0.0, 44.0
	days[0].DepthIn = &zero
	days[28].DepthIn = &depth
	latest := days[28]
	return &snowpack.SnowDepth{
		Station: snowpack.Station{ID: "713", Triplet: "713:CO:SNTL", Name: "Red Mountain Pass", ElevationFt: 11060,
			Latitude: 37.89168, Longitude: -107.71389, DistanceMiles: 0.5, URL: "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"},
		Days:      days,
		Latest:    &latest,
		FetchedAt: time.Date(2026, 12, 27, 8, 0, 0, 0, time.FixedZone("UTC-7", -7*3600)),
	}
}

func TestHandleGetSnowDepth_ReturnsStationAnd30Days(t *testing.T) {
	w, body := getSnowDepth(t, &stubSnowDepthService{depth: redMountainDepth()}, "?latitude=37.8989&longitude=-107.7128")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	st := part(t, body, "station")
	if st["id"] != "713" || st["triplet"] != "713:CO:SNTL" || st["name"] != "Red Mountain Pass" || st["elevation"] != 11060.0 ||
		st["latitude"] != 37.89168 || st["longitude"] != -107.71389 || st["distance"] != 0.5 ||
		st["url"] != "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713" {
		t.Errorf("station = %v", st)
	}
	days, ok := body["days"].([]any)
	if !ok || len(days) != 30 {
		t.Fatalf("days = %v, want 30", body["days"])
	}
	first, missing := days[0].(map[string]any), days[1].(map[string]any)
	if first["date"] != "2026-11-28" || first["depth"] != 0.0 {
		t.Errorf("first day = %v, want 2026-11-28 at 0", first)
	}
	if d, has := missing["depth"]; !has || d != nil {
		t.Errorf("a missing day = %v, want depth null", missing)
	}
	if last := days[29].(map[string]any); last["date"] != "2026-12-27" || last["depth"] != nil {
		t.Errorf("last day = %v", last)
	}
	if latest := part(t, body, "latest"); latest["date"] != "2026-12-26" || latest["depth"] != 44.0 {
		t.Errorf("latest = %v", latest)
	}
	if u := part(t, body, "units"); u["depth"] != "in" || u["elevation"] != "ft" || u["distance"] != "mi" {
		t.Errorf("units = %v", u)
	}
	if src := part(t, body, "source"); src["name"] != "USDA NRCS SNOTEL" || src["url"] != "https://wcc.sc.egov.usda.gov/" {
		t.Errorf("source = %v", src)
	}
	if body["fetchedAt"] != "2026-12-27T15:00:00Z" {
		t.Errorf("fetchedAt = %v, want UTC", body["fetchedAt"])
	}
}

func TestHandleGetSnowDepth_NoReadingsGivesNullLatest(t *testing.T) {
	d := redMountainDepth()
	d.Latest = nil
	_, body := getSnowDepth(t, &stubSnowDepthService{depth: d}, "?latitude=37.8989&longitude=-107.7128")
	if v, has := body["latest"]; !has || v != nil {
		t.Errorf("latest = %v, want null", v)
	}
}

func TestHandleGetSnowDepth_Errors(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		svc      *stubSnowDepthService
		wantCode int
		wantBody string
	}{
		{"missing longitude", "?latitude=37.9", &stubSnowDepthService{}, http.StatusBadRequest, ""},
		{"out of range", "?latitude=91&longitude=1", &stubSnowDepthService{err: snowpack.ErrInvalidLatitude}, http.StatusBadRequest, ""},
		{"no station", "?latitude=44.27&longitude=-71.30", &stubSnowDepthService{err: snowpack.ErrNoStation}, http.StatusNotFound, "no_station"},
		{"provider failed", "?latitude=37.9&longitude=-107.7", &stubSnowDepthService{err: errors.New("503")}, http.StatusBadGateway, "source_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, body := getSnowDepth(t, tt.svc, tt.query)
			if w.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", w.Code, tt.wantCode, w.Body)
			}
			if tt.wantBody != "" && body["code"] != tt.wantBody {
				t.Errorf("code = %v, want %s", body["code"], tt.wantBody)
			}
		})
	}
}
