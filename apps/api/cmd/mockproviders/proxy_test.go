package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// theProxy is the running tool, which every outside call in this package's tests goes through. TestMain sets
// the same two settings compose.mock.yaml sets, before anything reads them, so the clients under test are the
// production ones, unchanged. control is its plain address.
var (
	theProxy *proxy
	control  string
)

const userAgent = "medi-test (+https://example.org/contact)"

func TestMain(m *testing.M) {
	os.Exit(func() int {
		files, err := loadRecorded(os.DirFS("../../internal"))
		if err != nil {
			panic(err)
		}
		if theProxy, err = newProxy(files, time.Now); err != nil {
			panic(err)
		}
		defer theProxy.close()
		server := httptest.NewServer(theProxy)
		defer server.Close()
		control = server.URL
		dir, err := os.MkdirTemp("", "mockproviders")
		if err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(dir) }()
		ca := filepath.Join(dir, "ca.pem")
		if err := os.WriteFile(ca, theProxy.ca.certPEM, 0o600); err != nil {
			panic(err)
		}
		for name, value := range map[string]string{
			"HTTPS_PROXY": server.URL, "https_proxy": server.URL, "NO_PROXY": "", "no_proxy": "",
			"SSL_CERT_FILE": ca, "SSL_CERT_DIR": dir,
		} {
			if err := os.Setenv(name, value); err != nil {
				panic(err)
			}
		}
		return m.Run()
	}())
}

// post calls a control path and fails the test unless it answers want.
func post(t *testing.T, path string, want int) string {
	t.Helper()
	resp, err := http.Post(control+path, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("POST %s answered %d, want %d: %s", path, resp.StatusCode, want, body)
	}
	return string(body)
}

// setVideo sets the video scenario for one test.
func setVideo(t *testing.T, value string) {
	t.Helper()
	post(t, "/_mock/set?key=video&value="+value, http.StatusOK)
	t.Cleanup(func() { post(t, "/_mock/set?key=video&value="+videoNew, http.StatusOK) })
}

type logAnswer struct {
	Calls, Unmocked, Failing map[string]int
	Settings                 map[string]string
	Pushed                   []pushed
}

func readLog(t *testing.T) logAnswer {
	t.Helper()
	resp, err := http.Get(control + "/_mock/log")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out logAnswer
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// get fetches an outside address through the proxy.
func get(t *testing.T, address string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func TestGivenNoStandIn_WhenAsked_Then502AndListed(t *testing.T) {
	for address, listed := range map[string]string{
		"https://no-stand-in.example/some/path?secret=1":                                                                    "GET https://no-stand-in.example/some/path",
		"https://api.weather.gov/gridpoints/GJT/1,1/forecast":                                                               "GET https://api.weather.gov/gridpoints/GJT/1,1/forecast",
		"https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/NEW.csv":                                                "GET https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/NEW.csv",
		"https://api.open-meteo.com/v1/forecast?latitude=39&longitude=-106&hourly=uv_index":                                 "GET https://api.open-meteo.com/v1/forecast (variable uv_index)",
		"https://api.open-meteo.com/v1/forecast?latitude=39&longitude=-106&hourly=temperature_2m&temperature_unit=celsius":  `GET https://api.open-meteo.com/v1/forecast (temperature_2m in "celsius")`,
		"https://api.open-meteo.com/v1/forecast?latitude=39&longitude=-106&hourly=is_day&models=new_model":                  "GET https://api.open-meteo.com/v1/forecast (model new_model)",
		"https://ensemble-api.open-meteo.com/v1/ensemble?latitude=39&longitude=-106&hourly=is_day&models=new_ensemble_mean": "GET https://ensemble-api.open-meteo.com/v1/ensemble (ensemble model new_ensemble_mean)",
	} {
		if status, _ := get(t, address); status != http.StatusBadGateway {
			t.Errorf("GET %s answered %d, want 502", address, status)
		}
		if readLog(t).Unmocked[listed] == 0 {
			t.Errorf("%q is not listed as unmocked: %v", listed, readLog(t).Unmocked)
		}
	}
}

// A real server stands where a request asks to go. The proxy must refuse without connecting to it.
func TestGivenAReachableHost_WhenAsked_ThenNoConnectionIsMade(t *testing.T) {
	outside, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outside.Close() }()
	reached := make(chan struct{}, 1)
	go func() {
		if c, err := outside.Accept(); err == nil {
			_ = c.Close()
			reached <- struct{}{}
		}
	}()
	proxyURL, err := url.Parse(control)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	host := outside.Addr().String()

	if resp, err := client.Get("https://" + host + "/"); err == nil {
		_ = resp.Body.Close()
		t.Error("CONNECT to a port that is not 443 was accepted")
	}
	resp, err := client.Get("http://" + host + "/plain")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("a plain HTTP request answered %d, want 502", resp.StatusCode)
	}
	select {
	case <-reached:
		t.Error("the proxy connected to the outside server")
	case <-time.After(50 * time.Millisecond):
	}
	unmocked := readLog(t).Unmocked
	for _, want := range []string{"CONNECT " + host, "GET http://" + host + "/plain"} {
		if unmocked[want] == 0 {
			t.Errorf("%q is not listed as unmocked: %v", want, unmocked)
		}
	}
}

func TestGivenAFailingService_WhenAsked_ThenItsStatusUntilCleared(t *testing.T) {
	const address = "https://photon.komoot.io/api/?q=rogers"
	t.Cleanup(func() { post(t, "/_mock/fail?host=photon.komoot.io&status=0", http.StatusOK) })
	post(t, "/_mock/fail?host=photon.komoot.io&status=503", http.StatusOK)
	for range 2 {
		if status, _ := get(t, address); status != http.StatusServiceUnavailable {
			t.Fatalf("answered %d, want 503", status)
		}
	}
	if status, _ := get(t, "https://nominatim.openstreetmap.org/reverse?lat=51.3&lon=-117.5"); status != http.StatusOK {
		t.Errorf("another service answered %d, want 200", status)
	}
	if got := readLog(t).Failing["photon.komoot.io"]; got != 503 {
		t.Errorf("the log gives the failure as %d, want 503", got)
	}
	post(t, "/_mock/fail?host=photon.komoot.io&status=0", http.StatusOK)
	if status, _ := get(t, address); status != http.StatusOK {
		t.Errorf("answered %d after the failure was cleared, want 200", status)
	}
}

func TestControlPathsRefuseWhatTheyDoNotKnow(t *testing.T) {
	for _, path := range []string{
		"/_mock/fail?host=unknown.example&status=503", "/_mock/fail?host=photon.komoot.io&status=200",
		"/_mock/fail?host=photon.komoot.io", "/_mock/set?key=video&value=later", "/_mock/set?key=other&value=new",
	} {
		post(t, path, http.StatusBadRequest)
	}
}

func TestPushIsAcceptedAndListed(t *testing.T) {
	before := len(readLog(t).Pushed)
	resp, err := http.Post("https://fcm.googleapis.com/fcm/send/device-1", "application/octet-stream", strings.NewReader("12345"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	got := readLog(t).Pushed
	if resp.StatusCode != http.StatusCreated || len(got) != before+1 || got[before].Path != "/fcm/send/device-1" || got[before].Bytes != 5 {
		t.Errorf("answered %d and listed %+v", resp.StatusCode, got)
	}
}

func TestTheMapsBackgroundAnswersABrowser(t *testing.T) {
	for address, kind := range map[string]string{
		"https://tiles.openfreemap.org/styles/liberty":                            "application/json",
		"https://elevation-tiles-prod.s3.amazonaws.com/terrarium/8/50/100.png":    "image/png",
		"https://elevation-tiles-prod.s3.amazonaws.com/terrarium/12/800/1600.png": "image/png",
	} {
		resp, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != kind || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: %d %v", address, resp.StatusCode, resp.Header)
		}
	}
}

// The recorded map holds a real day's ratings. This changes every one of them and expects the same answer.
func TestGivenOtherRecordedRatings_WhenTheZoneMapAnswers_ThenNothingChanges(t *testing.T) {
	now := func() time.Time { return time.Date(2027, time.January, 5, 18, 0, 0, 0, time.UTC) }
	internal := os.DirFS("../../internal")
	files := fstest.MapFS{}
	for _, name := range []string{"nac_map_layer_response.json", "avcan_areas_response.json", "avcan_products_response.json"} {
		name = "avalanche/testdata/" + name
		body, err := fs.ReadFile(internal, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: body}
	}
	answer := func() []byte {
		recorded, err := loadRecorded(files)
		if err != nil {
			t.Fatal(err)
		}
		p, err := newProxy(recorded, now)
		if err != nil {
			t.Fatal(err)
		}
		defer p.close()
		w := httptest.NewRecorder()
		p.zoneMap(w, httptest.NewRequest(http.MethodGet, "/", nil))
		return w.Body.Bytes()
	}
	asRecorded := answer()

	const name = "avalanche/testdata/nac_map_layer_response.json"
	var layer map[string]any
	if err := json.Unmarshal(files[name].Data, &layer); err != nil {
		t.Fatal(err)
	}
	for _, f := range layer["features"].([]any) {
		properties := f.(map[string]any)["properties"].(map[string]any)
		properties["danger_level"], properties["danger"], properties["color"] = 5, "extreme", "#000000"
		properties["warning"], properties["off_season"] = map[string]any{"product": "watch"}, true
		properties["travel_advice"], properties["start_date"], properties["end_date"] = "changed", "1999-01-01T00:00:00", "1999-01-02T00:00:00"
	}
	changed, err := json.Marshal(layer)
	if err != nil {
		t.Fatal(err)
	}
	files[name] = &fstest.MapFile{Data: changed}
	// Compared as values: re-encoding the outlines above changed the order of their fields.
	var before, after any
	if err := errors.Join(json.Unmarshal(asRecorded, &before), json.Unmarshal(answer(), &after)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Error("the zone map's answer depends on the recorded ratings")
	}

	var got struct {
		Features []struct {
			ID         int
			Properties struct {
				Level     int    `json:"danger_level"`
				Danger    string `json:"danger"`
				Color     string `json:"color"`
				OffSeason bool   `json:"off_season"`
				Start     string `json:"start_date"`
				Warning   struct {
					Product *string `json:"product"`
				} `json:"warning"`
			}
		}
	}
	if err := json.Unmarshal(asRecorded, &got); err != nil {
		t.Fatal(err)
	}
	for _, f := range got.Features {
		p := f.Properties
		level, danger, color, warned := 3, "considerable", "#ff9933", false
		if f.ID == warningZone {
			level, danger, color, warned = 4, "high", "#e32321", true
		}
		if p.Level != level || p.Danger != danger || p.Color != color || p.OffSeason || (p.Warning.Product != nil) != warned ||
			!strings.HasSuffix(p.Start, "T04:00:00") {
			t.Fatalf("zone %d: %+v", f.ID, p)
		}
	}
}

func TestForecastsAreIssuedAt4InTheZonesOwnTime(t *testing.T) {
	denver, seattle := zoneOf("America/Denver"), zoneOf("America/Los_Angeles")
	for _, c := range []struct {
		now  time.Time
		loc  *time.Location
		want time.Time
	}{
		{time.Date(2027, 1, 5, 4, 0, 0, 0, denver), denver, time.Date(2027, 1, 5, 4, 0, 0, 0, denver)},
		{time.Date(2027, 1, 5, 23, 59, 0, 0, denver), denver, time.Date(2027, 1, 5, 4, 0, 0, 0, denver)},
		// Before 04:00 the day before's is in force: at 04:30 in Denver it is 03:30 in Seattle.
		{time.Date(2027, 1, 5, 4, 30, 0, 0, denver), seattle, time.Date(2027, 1, 4, 4, 0, 0, 0, seattle)},
	} {
		if got := issued(c.now, c.loc); !got.Equal(c.want) {
			t.Errorf("issued(%v, %v) = %v, want %v", c.now, c.loc, got, c.want)
		}
	}
}

func TestOnlyALoopbackAddressOutsideCompose(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8899", "localhost:0", "[::1]:8899"} {
		if err := checkListen(address, false); err != nil {
			t.Error(err)
		}
	}
	for _, address := range []string{":8899", "0.0.0.0:8899", "192.168.1.2:8899", "example.org:8899", "8899"} {
		var stderr bytes.Buffer
		ca := filepath.Join(t.TempDir(), "ca.pem")
		if code := run([]string{"-listen", address, "-ca", ca, "-fixtures", "../../internal"}, io.Discard, &stderr); code != 2 {
			t.Errorf("%s: exit code %d, want 2: %s", address, code, stderr.String())
		}
		if _, err := os.Stat(ca); err == nil {
			t.Errorf("%s: the certificate was written", address)
		}
	}
	if err := checkListen("0.0.0.0:8899", true); err != nil {
		t.Error(err)
	}
}

// The production image copies named binaries out of its build stage. Neither tool may be one of them, and the
// build context leaves their source out.
func TestTheProductionImageHasNeitherTool(t *testing.T) {
	dockerfile, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	ignored, err := os.ReadFile("../../.dockerignore")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"mockproviders", "mockseed"} {
		if strings.Contains(string(dockerfile), tool) {
			t.Errorf("apps/api/Dockerfile names %s", tool)
		}
		if !strings.Contains(string(ignored), fmt.Sprintf("\ncmd/%s/\n", tool)) {
			t.Errorf("apps/api/.dockerignore does not leave out cmd/%s/", tool)
		}
	}
	if !strings.Contains(string(ignored), "\ninternal/mockseason/\n") {
		t.Error("apps/api/.dockerignore does not leave out internal/mockseason/, the made-up season")
	}
	for _, line := range strings.Split(string(dockerfile), "\n") {
		// The trusted certificate list is the one other thing it takes from the build stage (MEDI-917).
		if line == "COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt" {
			continue
		}
		if strings.HasPrefix(line, "COPY --from=build") && !strings.HasPrefix(line, "COPY --from=build /out/") {
			t.Errorf("this copies more than one named binary: %s", line)
		}
	}
}
