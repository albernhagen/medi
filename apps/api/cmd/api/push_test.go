package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medi/internal/auth/authtest"
	"medi/internal/auth/firestoreinvites/invitestest"
	"medi/internal/config"
	"medi/internal/push"
	"medi/internal/push/pushtest"
	"medi/internal/ratelimit"
)

const phoneEndpoint = "https://web.push.apple.com/QSecretPath"

func pushConfig(key string) *config.Config {
	return &config.Config{
		Push:      config.PushConfig{PrivateKey: key},
		Invites:   config.InvitesConfig{PublicURL: "https://medi.example.com"},
		App:       config.AppConfig{UserAgent: "medi-test", Environment: "local"},
		Auth:      config.AuthConfig{ProjectID: authtest.ProjectID},
		Server:    config.ServerConfig{GinMode: "test"},
		OpenMeteo: config.OpenMeteoConfig{DailyCap: 100, CacheTTL: time.Hour, EnsembleCacheTTL: time.Hour, StaleTTL: time.Hour},
		Anthropic: config.AnthropicConfig{Model: "claude-haiku-5-5", DailyCap: 1},
		RateLimit: config.RateLimitConfig{PerMinute: 120, MaxInstances: 1},
	}
}

// pushFixture is the API with the real push service and Web Push adapter, over an in-memory store and a
// fake push server. Everything it logs is in log and everything it answered in answers.
type pushFixture struct {
	app     *App
	store   *pushtest.Store
	server  *pushtest.Server
	invites *authtest.Invites // the sender's list; the sign-in check has its own
	key     string
	log     bytes.Buffer
	answers strings.Builder
}

func newPushFixture(t *testing.T) *pushFixture {
	t.Helper()
	f := &pushFixture{store: pushtest.NewStore(), server: pushtest.NewServer(t),
		invites: authtest.NewInvites("friend@example.com"), key: pushtest.NewKeyPEM(t)}
	f.app = newMeTestApp(t, authtest.Keys{})
	f.app.logger = slog.New(slog.NewTextHandler(&f.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc, err := newPushService(pushConfig(f.key), f.app.logger, f.store, f.invites, f.server.Transport())
	if err != nil {
		t.Fatal(err)
	}
	f.app.pushService = svc
	return f
}

func (f *pushFixture) call(method, path, body string) *httptest.ResponseRecorder {
	w := areasRequest(f.app, method, path, tokenFor("uid-1"), body)
	f.answers.WriteString(w.Body.String() + "\n")
	return w
}

func deviceBody(t *testing.T, b *pushtest.Browser, label string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"endpoint": b.Endpoint, "expirationTime": nil, "label": label,
		"keys": map[string]string{"p256dh": b.P256DH, "auth": b.Auth}})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *pushFixture) add(t *testing.T, b *pushtest.Browser) DeviceResponse {
	t.Helper()
	w := f.call(http.MethodPost, "/push/devices", deviceBody(t, b, "iPhone"))
	var d DeviceResponse
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	return d
}

func (f *pushFixture) devices(t *testing.T) []DeviceResponse {
	t.Helper()
	w := f.call(http.MethodGet, "/push/devices", "")
	var body DevicesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	return body.Devices
}

// checkNoSecrets fails if an endpoint, a device key or the private key was logged or answered.
func (f *pushFixture) checkNoSecrets(t *testing.T, b *pushtest.Browser) {
	t.Helper()
	keyLine := strings.Split(f.key, "\n")[1]
	for where, text := range map[string]string{"log": f.log.String(), "answers": f.answers.String()} {
		for _, secret := range []string{"QSecretPath", "push.apple.com", b.P256DH, b.Auth, keyLine} {
			if strings.Contains(text, secret) {
				t.Errorf("the %s hold %q", where, secret)
			}
		}
	}
}

func TestPush_GivenADeviceIsAddedAndTested_ThenOneEncryptedSignedRequestReachesIt(t *testing.T) {
	f, browser := newPushFixture(t), pushtest.NewBrowser(t, phoneEndpoint)
	var key PushKeyResponse
	w := f.call(http.MethodGet, "/push/key", "")
	if err := json.Unmarshal(w.Body.Bytes(), &key); err != nil || w.Code != http.StatusOK {
		t.Fatalf("key: %d %s", w.Code, w.Body)
	}
	device := f.add(t, browser)
	if device.ID != push.DeviceID(phoneEndpoint) || device.Label != "iPhone" || device.CreatedAt.IsZero() || device.LastSuccessAt != nil {
		t.Errorf("device = %+v", device)
	}
	if w := f.call(http.MethodPost, "/push/devices/"+device.ID+"/test", ""); w.Code != http.StatusNoContent {
		t.Fatalf("test: %d %s", w.Code, w.Body)
	}

	requests := f.server.Requests()
	if len(requests) != 1 || requests[0].URL != phoneEndpoint {
		t.Fatalf("requests = %+v", requests)
	}
	if claims := requests[0].Token(t, key.PublicKey); claims["sub"] != "https://medi.example.com" {
		t.Errorf("claims = %v", claims)
	}
	if got := browser.Decrypt(t, requests[0].Body); !strings.Contains(got, `"web_push":8030`) || !strings.Contains(got, `"navigate":"https://medi.example.com/areas"`) {
		t.Errorf("payload = %s", got)
	}
	if list := f.devices(t); len(list) != 1 || list[0].LastSuccessAt == nil {
		t.Errorf("devices = %+v", list)
	}
	f.checkNoSecrets(t, browser)
}

func TestPush_GivenAnEndpointOffTheList_Then400AndNeitherSavedNorCalled(t *testing.T) {
	f := newPushFixture(t)
	for _, endpoint := range []string{"http://web.push.apple.com/x", "https://169.254.169.254/x", "https://web.push.apple.com.example.com/x"} {
		w := f.call(http.MethodPost, "/push/devices", deviceBody(t, pushtest.NewBrowser(t, endpoint), "iPhone"))
		if w.Code != http.StatusBadRequest || errorCode(t, w) != "invalid_endpoint" {
			t.Errorf("%s: %d %s", endpoint, w.Code, w.Body)
		}
	}
	if len(f.devices(t)) != 0 || len(f.server.Requests()) != 0 {
		t.Error("a refused device was saved or called")
	}
}

func TestPush_GivenASavedEndpointThatIsOffTheList_ThenItIsNeverCalled(t *testing.T) {
	f, browser := newPushFixture(t), pushtest.NewBrowser(t, "https://example.com/x")
	id := push.DeviceID(browser.Endpoint)
	if _, err := f.store.Save(t.Context(), "uid-1", push.Device{ID: id, Subscription: browser.Subscription}, 10); err != nil {
		t.Fatal(err)
	}
	w := f.call(http.MethodPost, "/push/devices/"+id+"/test", "")
	if w.Code != http.StatusBadRequest || len(f.server.Requests()) != 0 {
		t.Errorf("%d %s after %d requests", w.Code, w.Body, len(f.server.Requests()))
	}
}

func TestPush_GivenThePushServerSaysTheDeviceIsGone_Then410AndTheDeviceIsDeleted(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		f, browser := newPushFixture(t), pushtest.NewBrowser(t, phoneEndpoint)
		f.server.Status = status
		device := f.add(t, browser)
		w := f.call(http.MethodPost, "/push/devices/"+device.ID+"/test", "")
		if w.Code != http.StatusGone || errorCode(t, w) != "device_gone" {
			t.Errorf("%d: %d %s", status, w.Code, w.Body)
		}
		if list := f.devices(t); len(list) != 0 {
			t.Errorf("%d: devices = %+v", status, list)
		}
		f.checkNoSecrets(t, browser)
	}
}

func TestPush_GivenThePushServerRefuses_Then502LoggedWithoutTheDevice(t *testing.T) {
	f, browser := newPushFixture(t), pushtest.NewBrowser(t, phoneEndpoint)
	f.server.Status = http.StatusForbidden
	device := f.add(t, browser)
	w := f.call(http.MethodPost, "/push/devices/"+device.ID+"/test", "")
	if w.Code != http.StatusBadGateway || errorCode(t, w) != "send_failed" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(f.log.String(), "answered 403") || len(f.devices(t)) != 1 {
		t.Errorf("log = %s", f.log.String())
	}
	f.checkNoSecrets(t, browser)
}

func TestPush_GivenSomeoneTakenOffTheInviteList_Then403AndNothingSent(t *testing.T) {
	f := newPushFixture(t)
	device := f.add(t, pushtest.NewBrowser(t, phoneEndpoint))
	// The sign-in check still remembers them, as it does for up to a minute.
	f.invites.Remove("friend@example.com")
	w := f.call(http.MethodPost, "/push/devices/"+device.ID+"/test", "")
	if w.Code != http.StatusForbidden || errorCode(t, w) != "not_invited" || len(f.server.Requests()) != 0 {
		t.Errorf("%d %s after %d requests", w.Code, w.Body, len(f.server.Requests()))
	}
}

func TestPush_GivenFourTestsInAMinute_ThenTheFourthIs429(t *testing.T) {
	f := newPushFixture(t)
	f.app.pushTestLimiter = ratelimit.New(pushTestsPerMinute, func() time.Time { return meNow })
	device := f.add(t, pushtest.NewBrowser(t, phoneEndpoint))
	for i := range 4 {
		w := f.call(http.MethodPost, "/push/devices/"+device.ID+"/test", "")
		if want := map[bool]int{true: http.StatusNoContent, false: http.StatusTooManyRequests}[i < 3]; w.Code != want {
			t.Errorf("test %d: %d, want %d", i+1, w.Code, want)
		}
	}
	if n := len(f.server.Requests()); n != 3 {
		t.Errorf("%d notifications sent, want 3", n)
	}
}

func TestPush_GivenAnotherUsersDevice_ThenNotListedTestedOrRemoved(t *testing.T) {
	f := newPushFixture(t)
	device := f.add(t, pushtest.NewBrowser(t, phoneEndpoint))
	other := tokenFor("uid-2")
	if w := areasRequest(f.app, http.MethodGet, "/push/devices", other, ""); w.Body.String() != `{"devices":[]}` {
		t.Errorf("list: %s", w.Body)
	}
	if w := areasRequest(f.app, http.MethodPost, "/push/devices/"+device.ID+"/test", other, ""); w.Code != http.StatusNotFound {
		t.Errorf("test: %d", w.Code)
	}
	if w := areasRequest(f.app, http.MethodDelete, "/push/devices/"+device.ID, other, ""); w.Code != http.StatusNotFound {
		t.Errorf("remove: %d", w.Code)
	}
	if w := f.call(http.MethodDelete, "/push/devices/"+device.ID, ""); w.Code != http.StatusNoContent || len(f.devices(t)) != 0 {
		t.Errorf("own remove: %d", w.Code)
	}
	if n := len(f.server.Requests()); n != 0 {
		t.Errorf("%d notifications sent", n)
	}
}

func TestPush_GivenABodyThatIsNotJSON_Then400(t *testing.T) {
	if w := newPushFixture(t).call(http.MethodPost, "/push/devices", "{"); w.Code != http.StatusBadRequest || errorCode(t, w) != "invalid_request" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestPush_GivenTheStoreIsDown_Then503(t *testing.T) {
	f := newPushFixture(t)
	f.store.Err = io.ErrUnexpectedEOF
	if w := f.call(http.MethodGet, "/push/devices", ""); w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "push_unavailable" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// newAppForPush starts the whole API as main does, with fake Firestore and Auth emulators.
func newAppForPush(t *testing.T, key string) (*App, string, error) {
	t.Helper()
	cfg := pushConfig(key)
	cfg.Auth.EmulatorHost = "localhost:9099"
	cfg.Firestore.EmulatorHost = invitestest.Start(t, &invitestest.Server{
		Invited: func() []string { return []string{"friend@example.com"} },
	}, http.NotFoundHandler())
	var log bytes.Buffer
	app, err := NewApp(cfg, slog.New(slog.NewTextHandler(&log, nil)))
	return app, log.String(), err
}

func TestNewApp_GivenNoPushKey_ThenItStartsWarnsOnceAndTheRoutesAnswerNotConfigured(t *testing.T) {
	app, log, err := newAppForPush(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(log, "MEDI_PUSH_PRIVATEKEY") != 1 || !strings.Contains(log, "level=WARN msg=\"MEDI_PUSH_PRIVATEKEY") {
		t.Errorf("log = %s", log)
	}
	token := "Bearer " + authtest.Unsigned(authtest.Claims("friend@example.com", time.Now()))
	for _, route := range [][2]string{
		{http.MethodGet, "/push/key"}, {http.MethodGet, "/push/devices"}, {http.MethodPost, "/push/devices"},
		{http.MethodDelete, "/push/devices/x"}, {http.MethodPost, "/push/devices/x/test"},
	} {
		w := areasRequest(app, route[0], route[1], token, "")
		if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "not_configured" {
			t.Errorf("%s %s: %d %s", route[0], route[1], w.Code, w.Body)
		}
	}
}

func TestNewApp_GivenAPushKeyItCantRead_ThenItDoesNotStartAndNamesOnlyTheSetting(t *testing.T) {
	_, log, err := newAppForPush(t, "hunter2")
	if err == nil || !strings.Contains(err.Error(), "MEDI_PUSH_PRIVATEKEY") || strings.Contains(err.Error()+log, "hunter2") {
		t.Errorf("err = %v, log = %s", err, log)
	}
}

func TestNewPushService_GivenAKeyButNoPublicAddress_ThenAnErrorThatNamesTheSetting(t *testing.T) {
	cfg := pushConfig(pushtest.NewKeyPEM(t))
	cfg.Invites.PublicURL = ""
	if _, err := newPushService(cfg, slog.New(slog.DiscardHandler), pushtest.NewStore(), authtest.NewInvites(), nil); err == nil ||
		!strings.Contains(err.Error(), "MEDI_PUBLIC_URL") {
		t.Errorf("err = %v", err)
	}
}
