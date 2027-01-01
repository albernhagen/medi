package alertjob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/auth/firestoreinvites/invitestest"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/firestorerest"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/push"
	"medi/internal/push/pushtest"
	"medi/internal/weather"
)

const root = "/v1/projects/demo-medi/databases/(default)/documents"

// backend is Firestore, Resend and nothing else: a request for any other path fails the test.
type backend struct {
	t      *testing.T
	mu     sync.Mutex
	docs   map[string]map[string]any // fields by collection/ID
	emails []map[string]any
}

func (b *backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, root), "/")
	fields, found := b.docs[path]
	switch {
	case r.URL.Path == "/emails":
		b.emails = append(b.emails, body)
		answer(map[string]any{"id": "1"})
	case path == ":beginTransaction":
		answer(map[string]any{"transaction": "tx"})
	case path == ":rollback":
		answer(map[string]any{})
	case path == ":batchGet":
		entries := []any{}
		for _, name := range body["documents"].([]any) {
			if fields, ok := b.docs[strings.SplitN(name.(string), "/documents/", 2)[1]]; ok {
				entries = append(entries, map[string]any{"found": map[string]any{"name": name, "fields": fields}})
			} else {
				entries = append(entries, map[string]any{"missing": name})
			}
		}
		answer(entries)
	case path == ":commit":
		for _, write := range body["writes"].([]any) {
			update := write.(map[string]any)["update"].(map[string]any)
			b.docs[strings.SplitN(update["name"].(string), "/documents/", 2)[1]] = update["fields"].(map[string]any)
		}
		answer(map[string]any{})
	case strings.HasSuffix(path, ":runQuery"), r.Method == http.MethodGet && (strings.HasSuffix(path, "/areas") || strings.HasSuffix(path, "/devices")):
		parent, query := strings.CutSuffix(path, ":runQuery")
		prefix := path + "/"
		if query && parent == "" {
			from := body["structuredQuery"].(map[string]any)["from"].([]any)[0].(map[string]any)
			prefix = from["collectionId"].(string) + "/"
		} else if query {
			prefix = parent + "/devices/"
		}
		entries, list := []any{map[string]any{"readTime": "2026-12-30T13:30:00Z"}}, []any{}
		for id, fields := range b.docs {
			if strings.HasPrefix(id, prefix) {
				doc := map[string]any{"name": "projects/demo-medi/databases/(default)/documents/" + id, "fields": fields}
				entries, list = append(entries, map[string]any{"document": doc}), append(list, doc)
			}
		}
		if query {
			answer(entries)
			return
		}
		answer(map[string]any{"documents": list})
	case r.Method == http.MethodPost && path == "alertSent":
		id := "alertSent/" + r.URL.Query().Get("documentId")
		if _, ok := b.docs[id]; ok {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"status":"ALREADY_EXISTS"}}`)
			return
		}
		b.docs[id] = body["fields"].(map[string]any)
	case r.Method == http.MethodDelete:
		delete(b.docs, path)
	case r.Method == http.MethodPatch:
		if b.docs[path] == nil {
			b.docs[path] = map[string]any{}
		}
		for k, v := range body["fields"].(map[string]any) {
			b.docs[path][k] = v
		}
		answer(map[string]any{"name": path, "fields": b.docs[path]})
	case r.Method == http.MethodGet && found:
		answer(map[string]any{"name": "projects/demo-medi/databases/(default)/documents/" + path, "fields": fields})
	case r.Method == http.MethodGet:
		w.WriteHeader(http.StatusNotFound)
	default:
		b.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

// watched notes the host of every request made through Go's default transport, which Medi's Open-Meteo and
// Claude clients use.
type watched struct {
	next  http.RoundTripper
	mu    sync.Mutex
	hosts map[string]int
}

func (w *watched) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.hosts[r.URL.Host]++
	w.mu.Unlock()
	return w.next.RoundTrip(r)
}

type accounts struct{}

func (accounts) UserIDs(context.Context, string) ([]string, error) { return []string{"uid-1"}, nil }

type denver struct{}

func (denver) GetTimezone(float64, float64) (string, error) { return "America/Denver", nil }

// warnings is one weather warning everywhere.
func warnings(float64, float64) ([]weather.WeatherAlert, error) {
	return []weather.WeatherAlert{{ID: "urn:oid:1", Type: "warning", Name: "Winter Storm Warning", Severity: "severe", Status: "issued", Issuer: "NWS Grand Junction CO"}}, nil
}

// savedAnswer is an Open-Meteo answer of three days from 2026-12-30, at 20 degrees F: 0.02 in of water an hour
// from GFS, half of it from ECMWF and two and a half times as much from GEM.
func savedAnswer(t *testing.T, fetchedAt time.Time) openmeteo.StoredAnswer {
	t.Helper()
	first := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	var times []string
	columns := map[string][]float64{}
	for i := range 72 {
		times = append(times, first.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
		for model, water := range map[string]float64{"gfs_seamless": 0.02, "ecmwf_ifs": 0.01, "gem_seamless": 0.05} {
			for column, v := range map[string]float64{"precipitation_": water, "snowfall_": 10 * water, "temperature_2m_": 20} {
				columns[column+model] = append(columns[column+model], v)
			}
		}
	}
	hourly := map[string]any{"time": times}
	for name, values := range columns {
		hourly[name] = values
	}
	body, err := json.Marshal(map[string]any{"timezone": "America/Denver", "elevation": 3400, "hourly": hourly})
	if err != nil {
		t.Fatal(err)
	}
	return openmeteo.StoredAnswer{Body: body, FetchedAt: fetchedAt}
}

func str(v string) map[string]any { return map[string]any{"stringValue": v} }

// TestCheck_EndToEnd_CallsNoForecastOrClaudeHost runs the check as the commands wire it, over a fake
// Firestore, Resend and push server: an email, an alert on the phone and a morning summary with its snow go out
// once, and no request goes anywhere else. The snow alert, too, comes from the saved forecast.
func TestCheck_EndToEnd_CallsNoForecastOrClaudeHost(t *testing.T) {
	watch := &watched{next: http.DefaultTransport, hosts: map[string]int{}}
	http.DefaultTransport = watch
	t.Cleanup(func() { http.DefaultTransport = watch.next })

	now := time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC) // 06:30 in Denver
	clock := func() time.Time { return now }
	b := &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{Invited: func() []string { return []string{"friend@example.com"} }}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	flag := func(route string) map[string]any {
		return map[string]any{"mapValue": map[string]any{"fields": map[string]any{route: map[string]any{"booleanValue": true}}}}
	}
	// The snow alert starts at the default 6 in.
	b.docs["users/uid-1/areas/A1"] = map[string]any{"name": str("Red Mountain Pass"), "latitude": map[string]any{"doubleValue": 37.8989},
		"longitude": map[string]any{"doubleValue": -107.7128}, "createdAt": map[string]any{"timestampValue": "2026-12-01T00:00:00Z"},
		"alertChoices": map[string]any{"mapValue": map[string]any{"fields": map[string]any{"danger": flag("email"), "daily": flag("phone"),
			"snow": flag("email"), "weatherWarning": flag("email")}}}}
	point := openmeteo.RoundPoint(37.8989, -107.7128)
	if err := firestoreanswers.New(client).Put(context.Background(), point.ForecastKeyPrefix()+"test", savedAnswer(t, now.Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}

	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	pushServer := pushtest.NewServer(t)
	phone, err := NewPhone(PhoneOptions{Client: client, Invites: invites, PrivateKey: pushtest.NewKeyPEM(t), Portal: "https://medi.example",
		UserAgent: "medi-test", Now: clock, Logger: logger, Transport: pushServer.Transport()})
	if err != nil {
		t.Fatal(err)
	}
	browser := pushtest.NewBrowser(t, "https://web.push.apple.com/device")
	if _, err := phone.(*push.Service).Add(context.Background(), "uid-1", browser.Subscription, "iPhone"); err != nil {
		t.Fatal(err)
	}
	mailer, _, err := NewMailers(client, "re_key", "Medi <digest@medi.example>", clock, logger, "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	forecast := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Name: "CAIC"}, Kind: avalanche.KindForecast,
		PublishedTime: now.Add(-14 * time.Hour), ExpiresTime: now.Add(10 * time.Hour),
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 4, Middle: 4, Lower: 3}}}
	check := New(Options{Client: client, Invites: invites, Accounts: accounts{}, Zones: denver{}, Mailer: mailer, Phone: phone, Weather: warnings,
		Avalanche: func(float64, float64) (*avalanche.AvalancheForecast, error) { return forecast, nil },
		Portal:    "https://medi.example", Now: clock, Logger: logger})

	report, err := check.Run(context.Background())
	if err != nil || report != (alertcheck.Report{Emails: 1, Notifications: 2}) {
		t.Fatalf("report %+v, err %v, log:\n%s", report, err, log.String())
	}
	text, _ := b.emails[0]["text"].(string)
	for _, want := range []string{"Avalanche danger today 4 High.", "Snow in the next 24 hours: 4 to 18 in, most models near 7.",
		"Winter Storm Warning. Severity: severe. Issued by NWS Grand Junction CO."} {
		if !strings.Contains(text, want) {
			t.Errorf("the email lacks %q:\n%s", want, text)
		}
	}
	var told []string
	for _, r := range pushServer.Requests() {
		told = append(told, browser.Decrypt(t, r.Body))
	}
	all := strings.Join(told, "\n")
	if !strings.Contains(all, `"title":"Red Mountain Pass"`) || !strings.Contains(all, `"Red Mountain Pass 4 High, `) || !strings.Contains(all, ` in."`) {
		t.Errorf("notifications:\n%s", all)
	}
	for _, counter := range []string{"alertSends/2026-12-30", "digestSends/2026-12-30"} {
		if b.docs[counter]["count"].(map[string]any)["integerValue"] != "1" {
			t.Errorf("%s holds %v", counter, b.docs[counter])
		}
	}
	if again, err := check.Run(context.Background()); err != nil || again != (alertcheck.Report{}) {
		t.Errorf("a second check: %+v, %v", again, err)
	}
	// The push server has a transport of its own.
	if len(watch.hosts) != 1 || watch.hosts[host] == 0 {
		t.Errorf("hosts called: %v, want only the fake Firestore and Resend at %s", watch.hosts, host)
	}
	if strings.Contains(log.String(), "friend@") || strings.Contains(log.String(), "re_key") || strings.Contains(log.String(), "web.push") {
		t.Errorf("the log holds an address or a key:\n%s", log.String())
	}
}

func TestNewMailer_GivenTwentyAlertEmailsToday_ThenNoMoreAndTheDigestsCountIsLeftAlone(t *testing.T) {
	b := &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	mailer, _, err := NewMailers(client, "re_key", "Medi <digest@medi.example>",
		func() time.Time { return time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC) }, slog.New(slog.DiscardHandler), "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	b.docs["alertSends/2026-12-30"] = map[string]any{"count": map[string]any{"integerValue": "20"}}
	err = mailer.Send(context.Background(), digest.Message{To: "friend@example.com", Subject: "s", Body: "b"})
	if !errors.Is(err, digest.ErrDailyLimit) || len(b.emails) != 0 || len(b.docs) != 1 {
		t.Errorf("err %v, %d emails, records %v", err, len(b.emails), b.docs)
	}
}

func TestNewMailers_GivenTenAlertEmailsToday_ThenOnlyFollowUpsStop(t *testing.T) {
	b := &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	all, followUps, err := NewMailers(client, "re_key", "Medi <digest@medi.example>",
		func() time.Time { return time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC) }, slog.New(slog.DiscardHandler), "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	b.docs["alertSends/2026-12-30"] = map[string]any{"count": map[string]any{"integerValue": "10"}}
	message := digest.Message{To: "friend@example.com", Subject: "s", Body: "b"}
	if err := followUps.Send(context.Background(), message); !errors.Is(err, digest.ErrDailyLimit) || len(b.emails) != 0 {
		t.Errorf("a follow-up: err %v, %d emails", err, len(b.emails))
	}
	if err := all.Send(context.Background(), message); err != nil || len(b.emails) != 1 {
		t.Errorf("a safety alert: err %v, %d emails", err, len(b.emails))
	}
}

func TestNewPhone_GivenNoKeyOrABadOne_ThenOffOrAnErrorWithoutTheKey(t *testing.T) {
	o := PhoneOptions{Logger: slog.New(slog.DiscardHandler), Portal: "https://medi.example", Now: time.Now}
	if phone, err := NewPhone(o); phone != nil || err != nil {
		t.Errorf("no key: %v, %v", phone, err)
	}
	o.PrivateKey = "not-a-key"
	if phone, err := NewPhone(o); phone != nil || err == nil || !strings.Contains(err.Error(), "MEDI_PUSH_PRIVATEKEY") || strings.Contains(err.Error(), "not-a-key") {
		t.Errorf("a bad key: %v, %v", phone, err)
	}
	o.PrivateKey, o.Portal = pushtest.NewKeyPEM(t), "http://localhost:3000"
	if phone, err := NewPhone(o); phone != nil || err == nil || !strings.Contains(err.Error(), "MEDI_PUBLIC_URL") {
		t.Errorf("an http address: %v, %v", phone, err)
	}
}

type zoneAt map[float64]string // by latitude

func (z zoneAt) GetTimezone(lat, _ float64) (string, error) { return z[lat], nil }

// nwsSource and ecccSource are the two countries' sources: they count their requests, and fail where failAt says.
type nwsSource struct {
	failAt func(latitude float64) bool
	reads  int
}

func (s *nwsSource) GetActiveAlerts(lat, _ float64) (*nws.AlertsAPIResponse, error) {
	s.reads++
	if s.failAt(lat) {
		return nil, errors.New("timeout")
	}
	return &nws.AlertsAPIResponse{}, nil
}

type ecccSource struct {
	weather.TownForecastProvider
	failAt func(south float64) bool
	reads  int
}

func (s *ecccSource) GetAlerts(_, south, _, _ float64) (*eccc.AlertResponse, error) {
	s.reads++
	if s.failAt(south) {
		return nil, errors.New("timeout")
	}
	return &eccc.AlertResponse{}, nil
}

// fixedClock keeps the services' cached answers from running out during a slow test run.
func fixedClock() time.Time { return time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC) }

func TestWeatherFrom_GivenAPoint_ThenOnlyItsOwnCountryIsAskedAndAFailingSourceOnlyThreeTimes(t *testing.T) {
	zones := zoneAt{37.9: "America/Denver", 38: "America/Denver", 39: "America/Denver", 40: "America/Denver",
		51.3: "America/Vancouver", 46: "Europe/Zurich"}
	us := &nwsSource{failAt: func(float64) bool { return true }}
	canada := &ecccSource{failAt: func(float64) bool { return false }}
	read := weatherFrom(zones, us, canada, fixedClock, slog.New(slog.DiscardHandler))
	for _, lat := range []float64{37.9, 38, 39, 40, 40} {
		if list, err := read(lat, -107.7); err == nil || list != nil {
			t.Errorf("US: %v, %v, want an error each time", list, err)
		}
	}
	if _, err := read(51.3, -117.5); err != nil {
		t.Errorf("Canada: %v", err)
	}
	if list, err := read(46, 7); err != nil || len(list) != 0 {
		t.Errorf("Switzerland: %v, %v", list, err)
	}
	if us.reads != maxFailedReads || canada.reads != 1 {
		t.Errorf("%d US and %d Canadian reads, want %d and 1", us.reads, canada.reads, maxFailedReads)
	}
}

// A failed answer is kept for a minute and given again, to the same US point or the same Canadian cell.
func TestWeatherFrom_GivenOneFailedRequestAnsweredAgain_ThenItCountsOnceAndOtherPointsAreRead(t *testing.T) {
	zones := zoneAt{37.9: "America/Denver", 39: "America/Denver", 51.3: "America/Vancouver", 51.31: "America/Vancouver",
		51.32: "America/Vancouver", 53: "America/Vancouver"}
	us := &nwsSource{failAt: func(lat float64) bool { return lat == 37.9 }}
	canada := &ecccSource{failAt: func(south float64) bool { return south < 52 }}
	read := weatherFrom(zones, us, canada, fixedClock, slog.New(slog.DiscardHandler))
	// One US point three times, and three Canadian points in one cell.
	for _, lat := range []float64{37.9, 37.9, 37.9, 51.3, 51.31, 51.32} {
		if _, err := read(lat, -117.5); err == nil {
			t.Errorf("%v: no error", lat)
		}
	}
	for _, lat := range []float64{39, 53} {
		if _, err := read(lat, -117.5); err != nil {
			t.Errorf("%v: a healthy point was not read: %v", lat, err)
		}
	}
	if us.reads != 2 || canada.reads != 2 {
		t.Errorf("%d US and %d Canadian requests, want 2 and 2", us.reads, canada.reads)
	}
}

func TestNext24h_GivenNoFreshAnswer_ThenNoSnowAndNoError(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC)
	b := &backend{t: t, docs: map[string]map[string]any{}}
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: invitestest.Start(t, &invitestest.Server{}, b)})
	if err != nil {
		t.Fatal(err)
	}
	answers := firestoreanswers.New(client)
	snow := savedSnow{answers: answers, now: func() time.Time { return now }}
	area := alertcheck.Area{Latitude: 37.9, Longitude: -107.7}
	if got, err := snow.Next24h(context.Background(), area); got != nil || err != nil {
		t.Errorf("nothing saved: %v, %v", got, err)
	}
	key := openmeteo.RoundPoint(37.9, -107.7).ForecastKeyPrefix() + "test"
	if err := answers.Put(context.Background(), key, savedAnswer(t, now.Add(-13*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got, err := snow.Next24h(context.Background(), area); got != nil || err != nil {
		t.Errorf("an answer 13 hours old: %v, %v", got, err)
	}
	if err := answers.Put(context.Background(), key, savedAnswer(t, now.Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	own, err := snow.Next24h(context.Background(), area)
	if err != nil || own == nil || own.HighIn < 3 || own.LowestIn >= own.MiddleIn || own.MiddleIn >= own.HighestIn || own.Models != 3 {
		t.Fatalf("a fresh answer: %v, %v; want the snow of 0.48 in of water in the cold", own, err)
	}
	lower := 6000.0 // about 18 degrees F warmer, so partly rain
	area.DefaultElevationFeet = &lower
	if at, err := snow.Next24h(context.Background(), area); err != nil || at == nil || at.HighIn >= own.HighIn {
		t.Errorf("at 6,000 ft: %v, %v; want less than %v", at, err, own)
	}
}
