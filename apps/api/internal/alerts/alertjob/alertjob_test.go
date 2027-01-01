package alertjob

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"medi/internal/digest/firestoresent"
	"medi/internal/firestorerest"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/providers/openstreetmap"
	"medi/internal/push"
	"medi/internal/push/pushtest"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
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
		var ask struct {
			StructuredQuery struct {
				From  []struct{ CollectionID string }
				Where struct {
					FieldFilter struct{ Value map[string]any }
				}
			}
		}
		if query && parent == "" {
			raw, _ := json.Marshal(body)
			_ = json.Unmarshal(raw, &ask)
			prefix = ask.StructuredQuery.From[0].CollectionID + "/"
		} else if query {
			prefix = parent + "/devices/"
		}
		entries, list := []any{map[string]any{"readTime": "2026-12-30T13:30:00Z"}}, []any{}
		for id, fields := range b.docs {
			if video := ask.StructuredQuery.Where.FieldFilter.Value["stringValue"]; prefix == firestorevideosummaries.Collection+"/" &&
				(fields["videoId"] == nil || fields["videoId"].(map[string]any)["stringValue"] != video) {
				continue
			}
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
	case r.Method == http.MethodPost && (path == "alertSent" || path == firestoresent.Collection):
		id := path + "/" + r.URL.Query().Get("documentId")
		if _, ok := b.docs[id]; ok {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"status":"ALREADY_EXISTS"}}`)
			return
		}
		b.docs[id] = body["fields"].(map[string]any)
		answer(map[string]any{})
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

func TestNewMailers_GivenADaysEmails_ThenFollowUpsStopAtTwelveAndAllAlertsAtTwenty(t *testing.T) {
	b := &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	alertMail, followUps, err := NewMailers(client, "re_key", "Medi <digest@medi.example>",
		func() time.Time { return time.Date(2026, 12, 30, 13, 30, 0, 0, time.UTC) }, slog.New(slog.DiscardHandler), "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	send := func(mailer digest.Mailer, times int) (sent int) {
		for i := range times {
			err := mailer.Send(context.Background(), digest.Message{To: "friend@example.com", Subject: "s", Body: fmt.Sprint(i)})
			switch {
			case err == nil:
				sent++
			case !errors.Is(err, digest.ErrDailyLimit):
				t.Fatal(err)
			}
		}
		return sent
	}
	if got := send(followUps, 15); got != 12 {
		t.Errorf("%d follow-up emails, want 12", got)
	}
	// What is left is a warning's.
	if got := send(alertMail, 15); got != 8 || len(b.emails) != 20 {
		t.Errorf("%d other alert emails and %d in all, want 8 and 20", got, len(b.emails))
	}
	if count := b.docs["digestSends/2026-12-30"]["count"].(map[string]any)["integerValue"]; count != "20" {
		t.Errorf("the shared count is %v", count)
	}
}

// videoCheck gives friend@example.com an area at each latitude and stores what a video of 08:45 in Denver says for
// San Juan County. Each call of check is one check, a process of its own with its own count of lookups.
func videoCheck(t *testing.T, latitudes []float64, lookup *counties, clock func() time.Time, logger *slog.Logger) (b *backend, check func() (alertcheck.Report, error)) {
	t.Helper()
	ctx := context.Background()
	b = &backend{t: t, docs: map[string]map[string]any{}}
	host := invitestest.Start(t, &invitestest.Server{Invited: func() []string { return []string{"friend@example.com"} }}, b)
	client, err := firestorerest.New(firestorerest.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	invites, err := firestoreinvites.New(firestoreinvites.Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, latitude := range latitudes {
		b.docs[fmt.Sprintf("users/uid-1/areas/A%02d", i)] = map[string]any{"name": str(fmt.Sprintf("Area %d", i)),
			"latitude": map[string]any{"doubleValue": latitude}, "longitude": map[string]any{"doubleValue": -107.7},
			"createdAt": map[string]any{"timestampValue": created.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)}}
	}
	const video = "aaaaaaaaaa1"
	b.docs["videoTranscripts/"+video] = map[string]any{"videoId": str(video), "title": str("Mountain Weather Update"),
		"publishedAt": map[string]any{"timestampValue": "2026-12-30T15:45:00Z"}}
	if err := firestorevideosummaries.New(client).Put(ctx, videosummary.Summary{VideoID: video,
		Place: videosummary.Place{County: "San Juan County", State: "Colorado", Country: "US"}, Format: videosummary.CurrentFormat,
		MadeAt: clock().Add(-time.Hour), Content: videosummary.Content{Takeaway: "Next storm Jan 2."}}); err != nil {
		t.Fatal(err)
	}
	mailer, followUps, err := NewMailers(client, "re_key", "Medi <digest@medi.example>", clock, logger, "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	return b, func() (alertcheck.Report, error) {
		return New(Options{Client: client, Invites: invites, Accounts: accounts{}, Zones: denver{}, Mailer: mailer, FollowUpMailer: followUps,
			Weather: warnings, Places: placesFrom(lookup, 0), Portal: "https://medi.example", Now: clock, Logger: logger,
			Avalanche: func(float64, float64) (*avalanche.AvalancheForecast, error) { return nil, avalanche.ErrNoZone }}).Run(ctx)
	}
}

// More points than one check may look up: what it learns is kept, so the next check goes on from there.
func TestFollowUps_GivenMorePointsThanOneCheckLooksUp_ThenTheNextCheckLooksUpTheRest(t *testing.T) {
	now := time.Date(2026, 12, 30, 16, 40, 0, 0, time.UTC)
	lookup := &counties{byLatitude: map[float64]string{}}
	latitudes := make([]float64, maxLookups+1)
	for i := range latitudes {
		latitudes[i] = 37 + float64(i)/100
		lookup.byLatitude[latitudes[i]] = "Montrose County" // no summary
	}
	lookup.byLatitude[latitudes[maxLookups]] = "San Juan County"
	b, check := videoCheck(t, latitudes, lookup, func() time.Time { return now }, slog.New(slog.DiscardHandler))
	if report, err := check(); err != nil || report != (alertcheck.Report{}) || lookup.asked != maxLookups {
		t.Fatalf("the first check: %+v, %v, %d lookups", report, err, lookup.asked)
	}
	if report, err := check(); err != nil || report != (alertcheck.Report{Emails: 1}) || lookup.asked != maxLookups+1 {
		t.Fatalf("the second: %+v, %v, %d lookups", report, err, lookup.asked)
	}
	if text, _ := b.emails[0]["text"].(string); !strings.Contains(text, "Next storm Jan 2.") {
		t.Errorf("email:\n%s", text)
	}
}

// OpenStreetMap can answer without a state or country. That answer stands for an hour, not for good.
func TestFollowUps_GivenALookupWithoutACountry_ThenALaterCheckAsksAgainAndSends(t *testing.T) {
	now := time.Date(2026, 12, 30, 16, 40, 0, 0, time.UTC)
	lookup := &counties{byLatitude: map[float64]string{37.9: "San Juan County"}, incomplete: true}
	var log bytes.Buffer
	b, check := videoCheck(t, []float64{37.9}, lookup, func() time.Time { return now }, slog.New(slog.NewTextHandler(&log, nil)))
	for _, step := range []struct {
		name          string
		after         time.Duration
		incomplete    bool
		asked, emails int
	}{
		{"the first answer names no country", 0, true, 1, 0},
		{"half an hour later it still stands", 30 * time.Minute, false, 1, 0},
		{"an hour later it is asked for again, still without one", 30 * time.Minute, true, 2, 0},
		{"the next hour counts from that answer", 30 * time.Minute, false, 2, 0},
		{"then the county is found", 30 * time.Minute, false, 3, 1},
	} {
		now, lookup.incomplete = now.Add(step.after), step.incomplete
		report, err := check()
		if err != nil || report.Failed != 0 || lookup.asked != step.asked || len(b.emails) != step.emails {
			t.Fatalf("%s: %+v, %v, %d lookups, %d emails, log:\n%s", step.name, report, err, lookup.asked, len(b.emails), log.String())
		}
	}
	if text, _ := b.emails[0]["text"].(string); !strings.Contains(text, "Next storm Jan 2.") {
		t.Errorf("email:\n%s", text)
	}
	if strings.Count(log.String(), "named no state or country") != 2 || strings.Contains(log.String(), "107.7") {
		t.Errorf("want a line for each such answer, without the point:\n%s", log.String())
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

// counties is a place lookup by latitude. An unknown one fails, with the point in its error.
type counties struct {
	byLatitude map[float64]string
	// incomplete answers without an address, as Nominatim does with an error in a 200.
	incomplete bool
	asked      int
}

func (c *counties) Lookup(latitude, longitude float64) (*openstreetmap.LookupAPIResponse, error) {
	c.asked++
	if c.incomplete {
		return &openstreetmap.LookupAPIResponse{}, nil
	}
	county, ok := c.byLatitude[latitude]
	if !ok {
		return nil, fmt.Errorf("Get https://nominatim.example/reverse?lat=%f&lon=%f: timeout", latitude, longitude)
	}
	out := &openstreetmap.LookupAPIResponse{}
	out.Address.County, out.Address.State, out.Address.CountryCode = county, "Colorado", "us"
	return out, nil
}

// TestFollowUps_EndToEnd runs the two follow-ups of MEDI-783 as the commands wire them, over a fake Firestore and
// Resend. Ouray County's own answer was refused and its neighbor San Juan County's was written, so Ouray's area shows the
// neighbor's text, as the area's page does (ADR-0952). No request goes to Claude, Open-Meteo or any other host.
func TestFollowUps_EndToEnd(t *testing.T) {
	watch := &watched{next: http.DefaultTransport, hosts: map[string]int{}}
	http.DefaultTransport = watch
	t.Cleanup(func() { http.DefaultTransport = watch.next })

	ctx := context.Background()
	now := time.Date(2026, 12, 30, 16, 40, 0, 0, time.UTC) // 09:40 in Denver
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
	for id, a := range map[string]struct {
		name     string
		latitude float64
	}{"A1": {"Ouray Ice Park", 38.01}, "A2": {"Red Mountain Pass", 37.9}, "A3": {"Montrose", 38.5}, "A4": {"Nowhere", 39.9}} {
		b.docs["users/uid-1/areas/"+id] = map[string]any{"name": str(a.name), "latitude": map[string]any{"doubleValue": a.latitude},
			"longitude": map[string]any{"doubleValue": -107.7}, "createdAt": map[string]any{"timestampValue": "2026-12-0" + id[1:] + "T00:00:00Z"}}
	}
	// The daily email of 07:30 had yesterday's forecast for A1 and today's for A2. A3 and A4 have no zone.
	sent := firestoresent.New(client, clock)
	if _, err := sent.Claim(ctx, "friend@example.com", "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if err := sent.Record(ctx, "friend@example.com", "2026-12-30", map[string]digest.SentArea{"A1": {Danger: 2}, "A2": {Forecast: true, Danger: 2}, "A3": {}, "A4": {}}); err != nil {
		t.Fatal(err)
	}
	const video = "aaaaaaaaaa1"
	b.docs["videoTranscripts/"+video] = map[string]any{"videoId": str(video), "title": str("Mountain Weather Update"),
		"publishedAt": map[string]any{"timestampValue": "2026-12-30T15:45:00Z"}}
	place := func(county string) videosummary.Place {
		return videosummary.Place{County: county, State: "Colorado", Country: "US"}
	}
	store := firestorevideosummaries.New(client)
	made := now.Add(-33 * time.Minute)
	for _, s := range []videosummary.Summary{
		{VideoID: video, Place: place("Ouray County"), Format: videosummary.CurrentFormat, MadeAt: made, Failures: 1, Refusal: "takeaway: no words"},
		{VideoID: video, Place: place("San Juan County"), Format: videosummary.CurrentFormat, MadeAt: made, Content: videosummary.Content{
			Takeaway: "Next storm for the San Juans is Jan 2 to 4.", Changed: "More for San Juan County than yesterday."}},
		// An older video's text is never told as news.
		{VideoID: "aaaaaaaaaa0", Place: place("Montrose County"), Format: videosummary.CurrentFormat, MadeAt: made, Content: videosummary.Content{Takeaway: "Old words."}},
	} {
		if err := store.Put(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, nil))
	mailer, followUps, err := NewMailers(client, "re_key", "Medi <digest@medi.example>", clock, logger, "http://"+host+"/emails")
	if err != nil {
		t.Fatal(err)
	}
	forecast := &avalanche.AvalancheForecast{Center: avalanche.AvalancheCenter{Name: "CAIC"}, Kind: avalanche.KindForecast,
		PublishedTime: now.Add(-2 * time.Hour), ExpiresTime: now.Add(22 * time.Hour), BottomLine: "<p>Wind slabs.</p>",
		DangerRatings: []avalanche.DangerRating{{ValidDay: "current", Upper: 3, Middle: 3, Lower: 2}}}
	lookup := &counties{byLatitude: map[float64]string{38.01: "Ouray County", 37.9: "San Juan County", 38.5: "Montrose County"}}
	// Each check is a process of its own.
	check := func() (alertcheck.Report, error) {
		return New(Options{Client: client, Invites: invites, Accounts: accounts{}, Zones: denver{}, Mailer: mailer, FollowUpMailer: followUps,
			Weather: warnings, Places: placesFrom(lookup, 0),
			Avalanche: func(latitude, _ float64) (*avalanche.AvalancheForecast, error) {
				if latitude > 38.1 {
					return nil, avalanche.ErrNoZone
				}
				return forecast, nil
			},
			Portal: "https://medi.example", Now: clock, Logger: logger}).Run(ctx)
	}

	// Nowhere's county can't be looked up yet: the forecast goes, and the video waits for it.
	report, err := check()
	if err != nil || report != (alertcheck.Report{Emails: 1, Failed: 1}) {
		t.Fatalf("report %+v, err %v, log:\n%s", report, err, log.String())
	}
	// The next check asks for that county alone, and tells the video.
	lookup.byLatitude[39.9] = "Grand County"
	now = now.Add(30 * time.Minute)
	asked := lookup.asked
	if report, err = check(); err != nil || report != (alertcheck.Report{Emails: 1}) || lookup.asked != asked+1 {
		t.Fatalf("report %+v, err %v, %d more lookups, log:\n%s", report, err, lookup.asked-asked, log.String())
	}
	// Both emails held only follow-ups.
	if count := b.docs["alertFollowUpSends/2026-12-30"]["count"].(map[string]any)["integerValue"]; count != "2" {
		t.Errorf("%v follow-up emails counted", count)
	}
	forecastText, _ := b.emails[0]["text"].(string)
	videoText, _ := b.emails[1]["text"].(string)
	text := forecastText + videoText
	for _, want := range []string{"Danger today 3 Considerable, up from 2 Moderate in your morning email.", "Wind slabs.",
		// The line that names the neighbor's county is left out for Ouray, as on its page.
		"Ouray Ice Park\nNext storm for the San Juans is Jan 2 to 4.\nOuray Ice Park in Medi\n",
		"Red Mountain Pass\nNext storm for the San Juans is Jan 2 to 4.\nWhat changed: More for San Juan County than yesterday.\n", "Published Wed Dec 30, 8:45 AM MST."} {
		if strings.Count(text, want) != 1 {
			t.Errorf("the email should have %q once:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"Montrose", "Nowhere", "Old words"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("the email has %q:\n%s", unwanted, text)
		}
	}

	// Ouray County's own text is stored later: the video is not told again, and no county is looked up.
	if err := store.Put(ctx, videosummary.Summary{VideoID: video, Place: place("Ouray County"), Format: videosummary.CurrentFormat, MadeAt: now,
		Content: videosummary.Content{Takeaway: "Ouray's own."}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	asked = lookup.asked
	if again, err := check(); err != nil || again != (alertcheck.Report{}) || lookup.asked != asked || len(b.emails) != 2 {
		t.Errorf("a later check: %+v, %v, %d more lookups", again, err, lookup.asked-asked)
	}
	if len(watch.hosts) != 1 || watch.hosts[host] == 0 {
		t.Errorf("hosts called: %v, want only the fake Firestore and Resend at %s", watch.hosts, host)
	}
	if strings.Contains(log.String(), "107.7") || strings.Contains(log.String(), "friend@") {
		t.Errorf("the log holds a saved point or an address:\n%s", log.String())
	}
}

func TestPlacesFrom_GivenTheCapOfLookups_ThenTheRestAreForALaterCheck(t *testing.T) {
	lookup := &counties{byLatitude: map[float64]string{37.9: "Ouray County"}}
	places := placesFrom(lookup, 0)
	for range maxLookups {
		if _, err := places(context.Background(), 37.9, -107.7); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := places(context.Background(), 37.9, -107.7); !errors.Is(err, alertcheck.ErrVideoLater) || lookup.asked != maxLookups {
		t.Errorf("err %v after %d requests", err, lookup.asked)
	}
}

func TestPlacesFrom_GivenAFailingLookup_ThenItIsAskedOnlyThreeTimes(t *testing.T) {
	lookup := &counties{}
	places := placesFrom(lookup, 0)
	for range 5 {
		if _, err := places(context.Background(), 37.9, -107.7); !errors.Is(err, errNoPlace) {
			t.Errorf("err %v, want one that holds no point", err)
		}
	}
	if lookup.asked != maxFailedReads {
		t.Errorf("%d requests, want %d", lookup.asked, maxFailedReads)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slow := placesFrom(&counties{byLatitude: map[float64]string{37.9: "Ouray County"}}, time.Hour)
	if _, err := slow(ctx, 37.9, -107.7); err != nil {
		t.Errorf("the first lookup waits for nothing: %v", err)
	}
	if _, err := slow(ctx, 37.9, -107.7); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped check: %v", err)
	}
}
