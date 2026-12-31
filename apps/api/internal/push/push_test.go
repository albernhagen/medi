package push_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
	"medi/internal/push"
	"medi/internal/push/pushtest"
)

const endpoint = "https://fcm.googleapis.com/fcm/send/secret-path"

var (
	start  = time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	friend = auth.User{UID: "uid-1", Email: "Friend@example.com"}
)

// fakePusher records what it is asked to send and answers err.
type fakePusher struct {
	err  error
	sent []push.Message
}

func (*fakePusher) PublicKey() string { return "public" }

func (f *fakePusher) Push(_ context.Context, _ push.Subscription, m push.Message) error {
	f.sent = append(f.sent, m)
	return f.err
}

type fixture struct {
	*push.Service
	store   *pushtest.Store
	pusher  *fakePusher
	invites *authtest.Invites
	log     bytes.Buffer
	now     time.Time
}

func newFixture() *fixture {
	f := &fixture{store: pushtest.NewStore(), pusher: &fakePusher{}, invites: authtest.NewInvites("friend@example.com"), now: start}
	f.Service = push.NewService(push.Options{Store: f.store, Pusher: f.pusher, Invites: f.invites,
		PublicURL: "https://medi.example.com/", Now: func() time.Time { return f.now },
		Logger: slog.New(slog.NewTextHandler(&f.log, nil))})
	return f
}

func (f *fixture) add(t *testing.T, endpoint, label string) push.Device {
	t.Helper()
	d, err := f.Add(context.Background(), friend.UID, pushtest.NewBrowser(t, endpoint).Subscription, label)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCheckEndpoint_GivenAKnownPushServer_ThenAccepted(t *testing.T) {
	for _, ok := range []string{
		"https://web.push.apple.com/QAbc",
		"https://fcm.googleapis.com/fcm/send/abc:def",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://wns2-by3p.notify.windows.com/w/?token=abc%2f",
		"https://db5.a.notify.windows.com/w/?token=abc",
	} {
		if err := push.CheckEndpoint(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
}

func TestCheckEndpoint_GivenAnythingElse_ThenRefused(t *testing.T) {
	for _, bad := range []string{
		"",
		"http://web.push.apple.com/x",
		"ftp://web.push.apple.com/x",
		"//web.push.apple.com/x",
		"https:web.push.apple.com/x",
		"https://example.com/x",
		"https://127.0.0.1/x",
		"https://169.254.169.254/computeMetadata/v1/",
		"https://metadata.google.internal/",
		"https://web.push.apple.com:8443/x",
		"https://web.push.apple.com.example.com/x",
		"https://sub.web.push.apple.com/x",
		"https://web.push.apple.com@example.com/x",
		"https://user:pass@web.push.apple.com/x",
		"https://example.com/#web.push.apple.com",
		"https://example.com\\@web.push.apple.com/x",
		"https://notify.windows.com/x",
		"https://.notify.windows.com/x",
		"https://a..notify.windows.com/x",
		"https://evilnotify.windows.com/x",
		"https://example.com%2f.notify.windows.com/x",
		"https://wns.notify.windows.com:80/x",
		"https://web.push.apple.com/" + strings.Repeat("x", 2048),
	} {
		if err := push.CheckEndpoint(bad); !errors.Is(err, push.ErrInvalidEndpoint) {
			t.Errorf("%.80s: err = %v", bad, err)
		}
	}
}

func TestAdd_GivenBadInput_ThenRefusedAndNothingSaved(t *testing.T) {
	f := newFixture()
	good := pushtest.NewBrowser(t, endpoint).Subscription
	with := func(change func(*push.Subscription)) push.Subscription { s := good; change(&s); return s }
	for name, c := range map[string]struct {
		sub   push.Subscription
		label string
		want  error
	}{
		"host off the list":    {with(func(s *push.Subscription) { s.Endpoint = "https://example.com/x" }), "iPhone", push.ErrInvalidEndpoint},
		"key not on P-256":     {with(func(s *push.Subscription) { s.P256DH = "BA" + strings.Repeat("A", 85) }), "iPhone", push.ErrInvalidKeys},
		"key not base64":       {with(func(s *push.Subscription) { s.P256DH = "!" }), "iPhone", push.ErrInvalidKeys},
		"secret of 3 bytes":    {with(func(s *push.Subscription) { s.Auth = "AAAA" }), "iPhone", push.ErrInvalidKeys},
		"secret not base64":    {with(func(s *push.Subscription) { s.Auth = "!" }), "iPhone", push.ErrInvalidKeys},
		"no label":             {good, "  ", push.ErrInvalidLabel},
		"label too long":       {good, strings.Repeat("é", 41), push.ErrInvalidLabel},
		"label with a newline": {good, "a\nb", push.ErrInvalidLabel},
	} {
		if _, err := f.Add(context.Background(), friend.UID, c.sub, c.label); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if list, err := f.List(context.Background(), friend.UID); err != nil || len(list) != 0 {
		t.Errorf("saved %d devices, %v", len(list), err)
	}
}

func TestAdd_GivenTenDevices_ThenAnEleventhIsRefusedAndTheListIsOldestFirst(t *testing.T) {
	f := newFixture()
	var want []string
	for i := range push.MaxDevices {
		f.now = f.now.Add(time.Minute)
		want = append(want, f.add(t, fmt.Sprint(endpoint, i), fmt.Sprint(" phone ", i, " ")).ID)
	}
	if _, err := f.Add(context.Background(), friend.UID, pushtest.NewBrowser(t, endpoint).Subscription, "one more"); !errors.Is(err, push.ErrLimitReached) {
		t.Errorf("eleventh: %v", err)
	}
	list, err := f.List(context.Background(), friend.UID)
	if err != nil || len(list) != len(want) {
		t.Fatalf("%d devices, %v", len(list), err)
	}
	for i, d := range list {
		if d.ID != want[i] || d.Label != fmt.Sprint("phone ", i) {
			t.Errorf("device %d = %s %q", i, d.ID, d.Label)
		}
	}
}

func TestSendTest_GivenADevice_ThenSentAndItsLastSuccessStored(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	f.now = start.Add(time.Hour)
	if err := f.SendTest(context.Background(), friend, d.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.pusher.sent) != 1 || f.pusher.sent[0].Navigate != "https://medi.example.com/areas" || f.pusher.sent[0].Title == "" {
		t.Errorf("sent = %+v", f.pusher.sent)
	}
	if got, _ := f.store.Get(context.Background(), friend.UID, d.ID); !got.LastSuccessAt.Equal(f.now) {
		t.Errorf("last success = %v", got.LastSuccessAt)
	}
}

func TestSendTest_GivenThePersonIsNoLongerInvitedOrTheListCantBeRead_ThenNothingSent(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	f.invites.Remove("friend@example.com")
	if err := f.SendTest(context.Background(), friend, d.ID); !errors.Is(err, push.ErrNotInvited) {
		t.Errorf("not invited: %v", err)
	}
	f.invites.Add("friend@example.com")
	f.invites.Err = errors.New("connection refused")
	if err := f.SendTest(context.Background(), friend, d.ID); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("list down: %v", err)
	}
	if len(f.pusher.sent) != 0 {
		t.Errorf("%d notifications sent", len(f.pusher.sent))
	}
}

func TestSendTest_GivenNoSuchDeviceOrAnotherPersons_ThenNotFoundAndNothingSent(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	for name, c := range map[string]struct {
		user auth.User
		id   string
	}{
		"another person's": {auth.User{UID: "uid-2", Email: friend.Email}, d.ID},
		"unknown":          {friend, push.DeviceID("https://other")},
		"not an ID":        {friend, "../areas/x"},
	} {
		if err := f.SendTest(context.Background(), c.user, c.id); !errors.Is(err, push.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.pusher.sent) != 0 {
		t.Errorf("%d notifications sent", len(f.pusher.sent))
	}
}

func TestSendTest_GivenTheDaysLimitIsUsed_ThenNothingSentUntilTheNextUTCDay(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	for range push.DailyLimit {
		if err := f.SendTest(context.Background(), friend, d.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SendTest(context.Background(), friend, d.ID); !errors.Is(err, push.ErrDailyLimit) {
		t.Errorf("past the limit: %v", err)
	}
	if len(f.pusher.sent) != push.DailyLimit {
		t.Errorf("%d sent, want %d", len(f.pusher.sent), push.DailyLimit)
	}
	f.now = start.Add(24 * time.Hour)
	if err := f.SendTest(context.Background(), friend, d.ID); err != nil {
		t.Errorf("next day: %v", err)
	}
}

var errCountFailed = errors.New("count failed")

// failCount is a store that works, except that it can't count a send.
type failCount struct{ *pushtest.Store }

func (failCount) CountSend(context.Context, string, string, int) error { return errCountFailed }

func TestSendTest_GivenTheDaysCountCantBeStored_ThenNothingSent(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	svc := push.NewService(push.Options{Store: failCount{f.store}, Pusher: f.pusher, Invites: f.invites,
		PublicURL: "https://medi.example.com", Now: func() time.Time { return f.now },
		Logger: slog.New(slog.NewTextHandler(&f.log, nil))})
	if err := svc.SendTest(context.Background(), friend, d.ID); !errors.Is(err, errCountFailed) {
		t.Errorf("err = %v, want %v", err, errCountFailed)
	}
	if len(f.pusher.sent) != 0 {
		t.Errorf("%d notifications sent", len(f.pusher.sent))
	}
}

func TestSendTest_GivenThePushServerSaysGone_ThenTheDeviceIsDeleted(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	f.pusher.err = push.ErrGone
	if err := f.SendTest(context.Background(), friend, d.ID); !errors.Is(err, push.ErrGone) {
		t.Errorf("err = %v", err)
	}
	if _, err := f.store.Get(context.Background(), friend.UID, d.ID); !errors.Is(err, push.ErrNotFound) {
		t.Errorf("the device is still there: %v", err)
	}
}

func TestSendTest_GivenAnotherFailure_ThenTheDeviceStaysWithNoSuccess(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	f.pusher.err = push.ErrSendFailed
	if err := f.SendTest(context.Background(), friend, d.ID); !errors.Is(err, push.ErrSendFailed) {
		t.Errorf("err = %v", err)
	}
	if got, err := f.store.Get(context.Background(), friend.UID, d.ID); err != nil || !got.LastSuccessAt.IsZero() {
		t.Errorf("device = %+v, %v", got, err)
	}
}

// failAfterSend is a store whose writes after a send fail.
type failAfterSend struct{ *pushtest.Store }

func (failAfterSend) Delete(context.Context, string, string) error { return errors.New("store down") }
func (failAfterSend) MarkSuccess(context.Context, string, string, time.Time) error {
	return errors.New("store down")
}

func TestSendTest_GivenTheStoreFailsAfterTheSend_ThenTheAnswerStandsAndOnlyTheFailureIsLogged(t *testing.T) {
	f := newFixture()
	d := f.add(t, endpoint, "iPhone")
	svc := push.NewService(push.Options{Store: failAfterSend{f.store}, Pusher: f.pusher, Invites: f.invites,
		PublicURL: "https://medi.example.com", Now: time.Now, Logger: slog.New(slog.NewTextHandler(&f.log, nil))})
	if err := svc.SendTest(context.Background(), friend, d.ID); err != nil {
		t.Errorf("sent, but err = %v", err)
	}
	f.pusher.err = push.ErrGone
	if err := svc.SendTest(context.Background(), friend, d.ID); !errors.Is(err, push.ErrGone) {
		t.Errorf("gone: %v", err)
	}
	log := f.log.String()
	if strings.Count(log, "store down") != 2 {
		t.Errorf("log = %s", log)
	}
	for _, secret := range []string{"secret-path", d.P256DH, d.Auth, d.ID, friend.UID, "example.com"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds %q: %s", secret, log)
		}
	}
}

func TestNotify_GivenSeveralDevices_ThenEachGetsItAndOneThatTookItIsEnough(t *testing.T) {
	f := newFixture()
	message := push.Message{Title: "Alta", Body: "Avalanche danger today 4 High.", Navigate: "https://medi.example.com/areas", TTL: time.Hour, Urgency: push.UrgencyHigh}
	if has, err := f.HasDevices(context.Background(), friend.UID); has || err != nil {
		t.Errorf("before any: %v, %v", has, err)
	}
	if err := f.Notify(context.Background(), friend, message); !errors.Is(err, push.ErrNoDevices) {
		t.Errorf("no device: err = %v", err)
	}
	for i := range 3 {
		f.add(t, fmt.Sprintf("%s/%d", endpoint, i), "iPhone")
	}
	if has, err := f.HasDevices(context.Background(), friend.UID); !has || err != nil {
		t.Errorf("with three: %v, %v", has, err)
	}
	if err := f.Notify(context.Background(), friend, message); err != nil || len(f.pusher.sent) != 3 || f.pusher.sent[0] != message {
		t.Fatalf("err %v, sent %+v", err, f.pusher.sent)
	}

	// The first device fails and the others take it: sending it again would repeat it there.
	flaky := &flakyPusher{failures: 1}
	service := push.NewService(push.Options{Store: f.store, Pusher: flaky, Invites: f.invites, Now: func() time.Time { return f.now }, Logger: slog.New(slog.NewTextHandler(&f.log, nil))})
	if err := service.Notify(context.Background(), friend, message); err != nil || flaky.calls != 3 {
		t.Errorf("one of three failed: err %v after %d calls", err, flaky.calls)
	}
	if strings.Contains(f.log.String(), endpoint) {
		t.Error("the log holds an endpoint")
	}
}

func TestNotify_GivenNoDeviceTakesIt_ThenAnErrorSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fixture)
		want   error
		sends  int
	}{
		"every send fails":    {func(f *fixture) { f.pusher.err = push.ErrSendFailed }, push.ErrSendFailed, 2},
		"every phone is gone": {func(f *fixture) { f.pusher.err = push.ErrGone }, push.ErrNoDevices, 2},
		"not invited":         {func(f *fixture) { f.invites = authtest.NewInvites() }, push.ErrNotInvited, 0},
		"no invite list":      {func(f *fixture) { f.invites.Err = errors.New("firestore answered 503") }, auth.ErrInvitesUnavailable, 0},
	} {
		f := newFixture()
		f.add(t, endpoint+"/1", "iPhone")
		f.add(t, endpoint+"/2", "Pixel")
		c.change(f)
		service := push.NewService(push.Options{Store: f.store, Pusher: f.pusher, Invites: f.invites, Now: func() time.Time { return f.now }, Logger: slog.New(slog.NewTextHandler(&f.log, nil))})
		if err := service.Notify(context.Background(), friend, push.Message{Title: "Alta"}); !errors.Is(err, c.want) || len(f.pusher.sent) != c.sends {
			t.Errorf("%s: err %v after %d sends, want %v after %d", name, err, len(f.pusher.sent), c.want, c.sends)
		}
	}
}

// flakyPusher fails its first sends.
type flakyPusher struct{ failures, calls int }

func (*flakyPusher) PublicKey() string { return "public" }

func (f *flakyPusher) Push(context.Context, push.Subscription, push.Message) error {
	if f.calls++; f.calls <= f.failures {
		return push.ErrSendFailed
	}
	return nil
}
