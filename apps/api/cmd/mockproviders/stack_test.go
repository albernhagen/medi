package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
)

// stack is the real commands, built from this checkout and unchanged, with the proxy and in-memory emulators.
type stack struct {
	t         *testing.T
	bin       string
	env       []string
	emulators *emulators
	mail      *mailbox
	proxy     string // the proxy's address
	api       string // the API's base URL
	apiLog    *bytes.Buffer
}

func startStack(t *testing.T) *stack {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the real commands")
	}
	if runtime.GOOS != "linux" {
		t.Skip("Go reads SSL_CERT_FILE on Linux only; compose.mock.yaml runs Linux containers everywhere")
	}
	s := &stack{t: t, bin: t.TempDir(), emulators: startEmulators(t), mail: startMailbox(t), apiLog: &bytes.Buffer{}}
	build := exec.Command("go", "build", "-o", s.bin, "./cmd/api", "./cmd/digest", "./cmd/videoforecast", "./cmd/forecastcheck", "./cmd/benchmark", "./cmd/mockseed")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	proxy, ca := startProxy(t, time.Now)
	s.proxy = proxy
	s.env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HTTPS_PROXY=http://" + proxy, "HTTP_PROXY=http://" + proxy, "NO_PROXY=localhost,127.0.0.1",
		"SSL_CERT_FILE=" + ca, "SSL_CERT_DIR=" + t.TempDir(),
		"FIRESTORE_EMULATOR_HOST=" + s.emulators.host, "FIREBASE_AUTH_EMULATOR_HOST=" + s.emulators.host,
		"MEDI_APP_ENVIRONMENT=local", "MEDI_APP_USERAGENT=medi (+https://example.org/contact)", "MEDI_AUTH_PROJECTID=demo-medi",
		"MEDI_ANTHROPIC_APIKEY=mock", "MEDI_GEMINI_APIKEY=mock", "MEDI_YOUTUBE_APIKEY=mock",
		"MEDI_CAIC_OWNEREMAIL=friend1@example.com", "MEDI_RATELIMIT_PERMINUTE=6000", "MEDI_LOG_LEVEL=warn",
	}
	s.run("mockseed", "-project", "demo-medi")
	return s
}

// command prepares one of the built commands with the stack's environment.
func (s *stack) command(name string, args ...string) *exec.Cmd {
	c := exec.Command(filepath.Join(s.bin, name), args...)
	c.Dir = "../.." // config.yaml
	c.Env = s.env
	return c
}

// run runs a job to its end and returns what it printed. It must exit 0.
func (s *stack) run(name string, args ...string) string {
	s.t.Helper()
	out, err := s.command(name, args...).CombinedOutput()
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return string(out)
}

func (s *stack) digest() []string {
	s.t.Helper()
	s.run("digest", "-project", "demo-medi", "-smtp", s.mail.address)
	return s.mail.empty(s.t)
}

func (s *stack) startAPI() {
	s.t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	api := s.command("api")
	api.Env = append(api.Env, fmt.Sprintf("MEDI_SERVER_PORT=%d", port))
	api.Stdout, api.Stderr = s.apiLog, s.apiLog
	if err := api.Start(); err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() {
		_ = api.Process.Kill()
		_ = api.Wait()
		if s.t.Failed() {
			s.t.Logf("the API's log:\n%s", s.apiLog)
		}
	})
	s.api = fmt.Sprintf("http://127.0.0.1:%d", port)
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(100 * time.Millisecond) {
		if resp, err := http.Get(s.api + "/health"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			s.t.Fatal("the API did not start")
		}
	}
}

// get asks the API as a test person and reads the answer into out.
func (s *stack) get(email, path string, out any) (int, string) {
	s.t.Helper()
	claims := authtest.Claims(email, time.Now())
	claims["sub"] = s.emulators.userID(email)
	req, err := http.NewRequest(http.MethodGet, s.api+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+authtest.Unsigned(claims))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, out); err != nil {
			s.t.Fatalf("GET %s: %v", path, err)
		}
	}
	return resp.StatusCode, string(body)
}

// must is get with a 200.
func (s *stack) must(path string, out any) string {
	s.t.Helper()
	status, body := s.get("friend1@example.com", path, out)
	if status != http.StatusOK {
		s.t.Errorf("GET %s answered %d: %s", path, status, body)
	}
	return body
}

type savedArea struct {
	ID, Name            string
	Latitude, Longitude float64
}

func (s *stack) areas() []savedArea {
	s.t.Helper()
	var list struct {
		Areas []savedArea `json:"areas"`
	}
	s.must("/areas", &list)
	if len(list.Areas) != 4 {
		s.t.Fatalf("friend1 has %d areas, want 4", len(list.Areas))
	}
	return list.Areas
}

// noUnmocked fails the test when a command asked for something with no stand-in.
func (s *stack) noUnmocked() {
	s.t.Helper()
	if got := readLog(s.t, s.proxy).Unmocked; len(got) != 0 {
		s.t.Errorf("requests with no stand-in: %+v", got)
	}
}

func TestStack_GivenNoKeysAndNoInternet_ThenEveryPageRouteAnswersWithMadeUpData(t *testing.T) {
	s := startStack(t)
	s.startAPI()

	if status, body := s.get("stranger@example.com", "/areas", nil); status != http.StatusForbidden {
		t.Errorf("stranger, who is not invited, got %d: %s", status, body)
	}
	if status, body := s.get("friend2@example.com", "/areas", nil); status != http.StatusOK || strings.Contains(body, "Pass") {
		t.Errorf("friend2, who has no areas, got %d: %s", status, body)
	}
	for _, area := range s.areas() {
		canada := area.Name == "Rogers Pass"
		point := "?" + url.Values{"latitude": {fmt.Sprint(area.Latitude)}, "longitude": {fmt.Sprint(area.Longitude)}}.Encode()

		var glance struct {
			Avalanche struct {
				Status string `json:"status"`
			} `json:"avalanche"`
		}
		s.must("/areas/"+area.ID+"/glance", &glance)
		if glance.Avalanche.Status != "rated" {
			t.Errorf("%s: the Areas page's avalanche status is %q, want rated", area.Name, glance.Avalanche.Status)
		}
		if body := s.must("/weather/forecast"+point, nil); !strings.Contains(body, "gfs") {
			t.Errorf("%s: the forecast has no GFS: %.300s", area.Name, body)
		}
		if body := s.must("/avalanche/forecast"+point, nil); !strings.Contains(body, "Made-up forecast") {
			t.Errorf("%s: the avalanche forecast is not the made-up one: %.300s", area.Name, body)
		}
		if body := s.must("/areas/"+area.ID+"/summary", nil); !strings.Contains(body, "Made-up summary") {
			t.Errorf("%s: no made-up summary: %.300s", area.Name, body)
		}
		for _, path := range []string{"/location/forecast-point", "/weather/probabilities", "/places/around", "/places/nearby", "/snow/stations", "/snow/season"} {
			s.must(path+point, nil)
		}
		s.must("/areas/"+area.ID+"/forecast-scores", nil)
		if canada {
			if body := s.must("/weather/town-forecast"+point, nil); !strings.Contains(body, "Made-up warning") || !strings.Contains(body, "Golden") {
				t.Errorf("the town forecast lacks its town or alert: %.500s", body)
			}
			if body := s.must("/avalanche/reports"+point, nil); !strings.Contains(body, "Made-up report") {
				t.Errorf("no public reports near Rogers Pass: %.300s", body)
			}
			continue
		}
		s.must("/snow/depth"+point, nil) // SNOTEL's stations are only in the US
		if body := s.must("/weather/discussion"+point, nil); !strings.Contains(body, "made-up text") {
			t.Errorf("%s: no made-up discussion: %.300s", area.Name, body)
		}
		if body := s.must("/weather/alerts"+point, nil); !strings.Contains(body, "Winter Storm Warning") {
			t.Errorf("%s: no warning: %.300s", area.Name, body)
		}
		if area.Name == "Red Mountain Pass" {
			if body := s.must("/avalanche/discussion"+point, nil); !strings.Contains(body, "Made-up regional discussion") {
				t.Errorf("no regional discussion for a CAIC reader: %.300s", body)
			}
		}
	}
	// A point in Alberta, whose snow history comes from the province's own files.
	s.must("/snow/season?latitude=51.0785&longitude=-115.7806", nil)
	s.must("/avalanche/zones", nil)
	s.must("/forecast-scores/benchmark", nil)
	if body := s.must("/places/search?q=red+mountain", nil); !strings.Contains(body, "Red Mountain Pass") {
		t.Errorf("the search did not find Red Mountain Pass: %s", body)
	}
	s.noUnmocked()
}

const videoHeading = "What Chris Tomer says"

func TestStack_GivenTheVideoJobThenTheDigest_ThenThePageAndTheEmailShowTheVideoOnlyWhenItIsUsable(t *testing.T) {
	s := startStack(t)
	s.startAPI()
	areas := s.areas()
	page := func() string {
		t.Helper()
		return s.must("/areas/"+areas[0].ID+"/video-summary", nil)
	}
	email := func() string {
		t.Helper()
		s.emulators.forget("digestSent")
		mail := s.digest()
		if len(mail) != 1 || !strings.Contains(mail[0], "To: <friend1@example.com>") {
			t.Fatalf("got %d emails, want one to friend1: %.500v", len(mail), mail)
		}
		return mail[0]
	}

	s.run("videoforecast", "-project", "demo-medi")
	if body := page(); !strings.Contains(body, "10 to 16 inches at Red Mountain Pass") {
		t.Errorf("the page's video block: %s", body)
	}
	got := email()
	for _, want := range []string{videoHeading, "10 to 16 inches at Red Mountain Pass", "20 to 35 centimeters", "Rogers Pass", "Made-up forecast"} {
		if !strings.Contains(got, want) {
			t.Errorf("the email lacks %q", want)
		}
	}

	for _, scenario := range []string{videoBad, videoOld, videoNone} {
		post(t, s.proxy, setPath+"?key=video&value="+scenario, http.StatusOK)
		if scenario != videoBad {
			// These two have no newer video, so the stored one would rightly still show.
			s.emulators.forget("videoTranscripts", "videoSummaries", "videoSummaryRuns")
		}
		s.emulators.forget("geminiCalls")
		s.run("videoforecast", "-project", "demo-medi")
		if stored := s.emulators.count("videoTranscripts"); (scenario == videoNone) != (stored == 0) {
			t.Errorf("%s: %d transcripts stored", scenario, stored)
		}
		if body := page(); !strings.Contains(body, `"video":null`) || strings.Contains(body, "summary") {
			t.Errorf("%s: the page still shows the video: %s", scenario, body)
		}
		if strings.Contains(email(), videoHeading) {
			t.Errorf("%s: the email still shows the video", scenario)
		}
	}
	s.noUnmocked()
}

func TestStack_GivenTheRecordJobs_ThenTheyStoreRecords(t *testing.T) {
	s := startStack(t)
	s.digest() // saves the forecasts the record job reads
	s.run("forecastcheck", "-project", "demo-medi")
	saved := s.emulators.count("forecastRecords")
	if saved == 0 {
		t.Error("the forecast record job stored nothing")
	}
	s.run("benchmark", "-project", "demo-medi")
	if after := s.emulators.count("forecastRecords"); after <= saved {
		t.Errorf("the benchmark job stored nothing: %d records before, %d after", saved, after)
	}
	seeded := s.emulators.count("users")
	s.run("mockseed", "-project", "demo-medi")
	if after := s.emulators.count("users"); after != seeded {
		t.Errorf("a second seed changed the areas: %d documents, then %d", seeded, after)
	}
	s.noUnmocked()
}
