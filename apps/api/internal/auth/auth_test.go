package auth_test

import (
	"bytes"
	"context"
	"crypto/rsa"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
)

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

var quiet = slog.New(slog.DiscardHandler)

func signedVerifier(t *testing.T) *auth.Verifier {
	t.Helper()
	v, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID: authtest.ProjectID,
		Keys:      authtest.Keys{},
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func emulatorVerifier(t *testing.T) *auth.Verifier {
	t.Helper()
	v, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID:     authtest.ProjectID,
		AllowUnsigned: true,
		Now:           func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func with(email string, change func(map[string]any)) map[string]any {
	c := authtest.Claims(email, now)
	change(c)
	return c
}

func TestVerify_GivenAValidSignedToken_ThenReturnsTheUser(t *testing.T) {
	user, err := signedVerifier(t).Verify(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now)))
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "friend@example.com" || user.UID != "uid-1" {
		t.Errorf("user = %+v", user)
	}
}

func TestVerify_GivenABadToken_ThenUnauthenticated(t *testing.T) {
	good := authtest.Signed(authtest.Claims("friend@example.com", now))
	parts := strings.Split(good, ".")
	otherPayload := strings.Split(authtest.Signed(authtest.Claims("other@example.com", now)), ".")[1]

	cases := map[string]string{
		"empty":               "",
		"not three parts":     "abc.def",
		"too long":            strings.Repeat("a", auth.MaxTokenBytes+1),
		"header not base64":   "!!!." + parts[1] + "." + parts[2],
		"unsigned":            authtest.Unsigned(authtest.Claims("friend@example.com", now)),
		"signature stripped":  parts[0] + "." + parts[1] + ".",
		"payload tampered":    parts[0] + "." + otherPayload + "." + parts[2],
		"signature garbage":   parts[0] + "." + parts[1] + ".AAAA",
		"expired":             authtest.Signed(with("friend@example.com", func(c map[string]any) { c["exp"] = now.Add(-time.Second).Unix() })),
		"expires now":         authtest.Signed(with("friend@example.com", func(c map[string]any) { c["exp"] = now.Unix() })),
		"no expiry":           authtest.Signed(with("friend@example.com", func(c map[string]any) { delete(c, "exp") })),
		"issued in future":    authtest.Signed(with("friend@example.com", func(c map[string]any) { c["iat"] = now.Add(10 * time.Minute).Unix() })),
		"another project aud": authtest.Signed(with("friend@example.com", func(c map[string]any) { c["aud"] = "someone-else" })),
		"another project iss": authtest.Signed(with("friend@example.com", func(c map[string]any) { c["iss"] = "https://securetoken.google.com/someone-else" })),
		"audience array":      authtest.Signed(with("friend@example.com", func(c map[string]any) { c["aud"] = []string{authtest.ProjectID} })),
		"no subject":          authtest.Signed(with("friend@example.com", func(c map[string]any) { c["sub"] = "" })),
		"email unverified":    authtest.Signed(with("friend@example.com", func(c map[string]any) { c["email_verified"] = false })),
		"no email":            authtest.Signed(with("", func(map[string]any) {})),
	}
	v := signedVerifier(t)
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(context.Background(), token); !errors.Is(err, auth.ErrUnauthenticated) {
				t.Errorf("err = %v, want ErrUnauthenticated", err)
			}
		})
	}
}

func TestVerify_GivenAnUnknownKeyID_ThenUnauthenticated(t *testing.T) {
	v, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID: authtest.ProjectID,
		Keys:      keysFunc(func(string) (*rsa.PublicKey, error) { return nil, errors.New("unknown key ID") }),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("err = %v, want ErrUnauthenticated", err)
	}
}

func TestVerify_GivenKeysUnavailable_ThenKeysUnavailable(t *testing.T) {
	v, err := auth.NewVerifier(auth.VerifierOptions{
		ProjectID: authtest.ProjectID,
		Keys:      keysFunc(func(string) (*rsa.PublicKey, error) { return nil, auth.ErrKeysUnavailable }),
		Now:       func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Verify(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); !errors.Is(err, auth.ErrKeysUnavailable) {
		t.Errorf("err = %v, want ErrKeysUnavailable", err)
	}
}

func TestVerify_GivenEmulatorMode_ThenAcceptsOnlyUnsignedTokensForTheProject(t *testing.T) {
	v := emulatorVerifier(t)
	user, err := v.Verify(context.Background(), authtest.Unsigned(authtest.Claims("friend@example.com", now)))
	if err != nil || user.Email != "friend@example.com" {
		t.Fatalf("user = %+v, err = %v", user, err)
	}
	for name, token := range map[string]string{
		"signed":                authtest.Signed(authtest.Claims("friend@example.com", now)),
		"another project":       authtest.Unsigned(with("friend@example.com", func(c map[string]any) { c["aud"] = "someone-else" })),
		"expired":               authtest.Unsigned(with("friend@example.com", func(c map[string]any) { c["exp"] = now.Add(-time.Second).Unix() })),
		"none with a signature": strings.TrimSuffix(authtest.Unsigned(authtest.Claims("friend@example.com", now)), ".") + ".c2ln",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(context.Background(), token); !errors.Is(err, auth.ErrUnauthenticated) {
				t.Errorf("err = %v, want ErrUnauthenticated", err)
			}
		})
	}
}

func TestNewVerifier_GivenNoProjectOrNoKeys_ThenFails(t *testing.T) {
	if _, err := auth.NewVerifier(auth.VerifierOptions{Keys: authtest.Keys{}}); err == nil {
		t.Error("no project: err = nil")
	}
	if _, err := auth.NewVerifier(auth.VerifierOptions{ProjectID: authtest.ProjectID}); err == nil {
		t.Error("no keys and not emulator: err = nil")
	}
}

func TestInviteID_GivenTheSameEmailInAnyCaseOrSpacing_ThenTheSameSHA256Hex(t *testing.T) {
	id := auth.InviteID(" Friend@Example.com ")
	if id != auth.InviteID("friend@example.com") {
		t.Error("case or spaces change the ID")
	}
	// SHA-256 of "friend@example.com".
	if want := "f387373a9f44e7b317f6dc3f28e1807788ca174c44c247745fffaafbacb04bbe"; id != want {
		t.Errorf("id = %q, want %q", id, want)
	}
	if id == auth.InviteID("other@example.com") {
		t.Error("two emails share an ID")
	}
}

func TestServiceMe_GivenATokenForAnInvitedOrUninvitedEmail_ThenUserOrNotInvited(t *testing.T) {
	svc := auth.NewService(signedVerifier(t), authtest.NewInvites("friend@example.com"), func() time.Time { return now }, quiet)
	if user, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("Friend@Example.com", now))); err != nil || user.Email != "Friend@Example.com" {
		t.Errorf("invited: user = %+v, err = %v", user, err)
	}
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("stranger@example.com", now))); !errors.Is(err, auth.ErrNotInvited) {
		t.Errorf("uninvited: err = %v, want ErrNotInvited", err)
	}
	if _, err := svc.Me(context.Background(), "nope"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("bad token: err = %v, want ErrUnauthenticated", err)
	}
}

func TestServiceCheckInvited_GivenAnEmailMeJustLetIn_ThenTheSameAnswerWithoutAnotherLookup(t *testing.T) {
	invites := authtest.NewInvites("friend@example.com")
	svc := auth.NewService(signedVerifier(t), invites, func() time.Time { return now }, quiet)
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckInvited(context.Background(), "Friend@example.com"); err != nil || invites.Calls != 1 {
		t.Errorf("err = %v after %d lookups, want nil after 1", err, invites.Calls)
	}
	if err := svc.CheckInvited(context.Background(), "stranger@example.com"); !errors.Is(err, auth.ErrNotInvited) {
		t.Errorf("a stranger: %v, want ErrNotInvited", err)
	}
	invites.Err = errors.New("down")
	if err := svc.CheckInvited(context.Background(), "other@example.com"); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("list down: %v, want ErrInvitesUnavailable", err)
	}
}

func TestServiceMe_GivenTheListCantBeRead_ThenInvitesUnavailable(t *testing.T) {
	list := authtest.NewInvites("friend@example.com")
	list.Err = errors.New("connection refused")
	svc := auth.NewService(signedVerifier(t), list, func() time.Time { return now }, quiet)
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("err = %v, want ErrInvitesUnavailable", err)
	}
}

func TestServiceMe_GivenAnEmailRemoved_ThenRefusedWithin60Seconds(t *testing.T) {
	clock := now
	list := authtest.NewInvites("friend@example.com")
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock }, quiet)
	token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	list.Remove("friend@example.com")

	clock = now.Add(auth.InviteCacheTTL - time.Second)
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Errorf("within the cache time: err = %v, want the remembered yes", err)
	}
	clock = now.Add(auth.InviteCacheTTL)
	if _, err := svc.Me(context.Background(), token); !errors.Is(err, auth.ErrNotInvited) {
		t.Errorf("after %v: err = %v, want ErrNotInvited", auth.InviteCacheTTL, err)
	}
}

func TestServiceMe_GivenANo_ThenAsksOnceIn5SecondsAndANewInviteWorksAfterThat(t *testing.T) {
	clock := now
	list := authtest.NewInvites()
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock }, quiet)
	token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
	for range 20 {
		if _, err := svc.Me(context.Background(), token); !errors.Is(err, auth.ErrNotInvited) {
			t.Fatalf("err = %v, want ErrNotInvited", err)
		}
	}
	if list.Calls != 1 {
		t.Errorf("lookups = %d for 20 requests, want 1", list.Calls)
	}
	list.Add("friend@example.com")
	clock = now.Add(auth.NotInvitedCacheTTL)
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Errorf("after the invite: err = %v, want the user", err)
	}
}

// gatedInvites holds every lookup until gate is closed, and says yes unless its context was cancelled.
type gatedInvites struct {
	calls atomic.Int32
	gate  chan struct{}
}

func (g *gatedInvites) Find(ctx context.Context, _ string) (auth.Invite, bool, error) {
	g.calls.Add(1)
	<-g.gate
	return auth.Invite{}, ctx.Err() == nil, ctx.Err()
}

func (g *gatedInvites) MarkUsed(context.Context, string, string) error { return nil }

func TestServiceMe_GivenRequestsTogether_WhenTheFirstHangsUp_ThenOneLookupServesThemAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		list := &gatedInvites{gate: make(chan struct{})}
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return now }, quiet)
		token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
		first, hangUp := context.WithCancel(context.Background())
		defer hangUp()
		errs := make(chan error, 10)
		ask := func(ctx context.Context) {
			_, err := svc.Me(ctx, token)
			errs <- err
		}
		go ask(first)
		synctest.Wait() // The first request is in its lookup.
		for range 9 {
			go ask(context.Background())
		}
		synctest.Wait() // The others wait for it.
		hangUp()
		close(list.gate)
		for range 10 {
			if err := <-errs; err != nil {
				t.Errorf("err = %v, want every request let in", err)
			}
		}
		if got := list.calls.Load(); got != 1 {
			t.Errorf("lookups = %d, want 1", got)
		}
	})
}

func TestServiceMe_GivenAnOutageAfterAYes_ThenTheYesStillCountsUntilItExpires(t *testing.T) {
	clock := now
	list := authtest.NewInvites("friend@example.com")
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock }, quiet)
	token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	list.Err = errors.New("down")
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Errorf("within the cache time: err = %v", err)
	}
	clock = now.Add(auth.InviteCacheTTL)
	if _, err := svc.Me(context.Background(), token); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("after expiry: err = %v, want ErrInvitesUnavailable", err)
	}
}

func TestServiceMe_GivenRequestsAllDay_ThenTheUTCDayIsStoredOnceADay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// 18:30 on December 24 in Denver is already December 25 in UTC.
		clock := time.Date(2026, 12, 24, 18, 30, 0, 0, time.FixedZone("MST", -7*3600))
		list := authtest.NewInvites("friend@example.com")
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock }, quiet)
		token := authtest.Unsigned(authtest.Claims("Friend@Example.com", now))
		for range 20 { // 20 requests, 5 minutes apart
			if _, err := svc.Me(context.Background(), token); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			clock = clock.Add(5 * time.Minute)
		}
		want := []string{"friend@example.com 2026-12-25"}
		if got := list.Marks(); !slices.Equal(got, want) || list.Calls != 20 {
			t.Errorf("writes = %v after %d lookups, want %v after 20", got, list.Calls, want)
		}
		clock = clock.Add(24 * time.Hour)
		if _, err := svc.Me(context.Background(), token); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := list.Marks(); !slices.Equal(got, append(want, "friend@example.com 2026-12-26")) {
			t.Errorf("writes = %v, want one more the next day", got)
		}
	})
}

func TestServiceMe_GivenNobodyLetIn_ThenNoDayIsStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		list := authtest.NewInvites("friend@example.com")
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return now }, quiet)
		_, _ = svc.Me(context.Background(), "nope")
		_, _ = svc.Me(context.Background(), authtest.Unsigned(authtest.Claims("stranger@example.com", now)))
		list.Err = errors.New("down")
		_, _ = svc.Me(context.Background(), authtest.Unsigned(authtest.Claims("friend@example.com", now)))
		synctest.Wait()
		if got := list.Marks(); len(got) != 0 {
			t.Errorf("writes = %v, want none", got)
		}
	})
}

func TestServiceMe_GivenTheDayCantBeStored_ThenThePersonIsLetInAndNoEmailIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clock := now
		logs := &bytes.Buffer{}
		list := authtest.NewInvites("friend@example.com")
		list.MarkErr = errors.New("firestore answered Unavailable")
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock }, slog.New(slog.NewTextHandler(logs, nil)))
		token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
		for range 2 {
			if user, err := svc.Me(context.Background(), token); err != nil || user.Email != "friend@example.com" {
				t.Errorf("user = %+v, err = %v, want the user", user, err)
			}
			synctest.Wait()
			clock = clock.Add(auth.InviteCacheTTL)
		}
		if got := len(list.Marks()); got != 2 {
			t.Errorf("tries = %d, want 2: a failed write is tried again at the next lookup", got)
		}
		if text := logs.String(); !strings.Contains(text, "firestore answered Unavailable") ||
			strings.Contains(text, "@") || strings.Contains(text, auth.InviteID("friend@example.com")) {
			t.Errorf("log = %q, want the failure without the person", text)
		}
	})
}

// slowMarks never finishes storing a day until gate is closed.
type slowMarks struct {
	*authtest.Invites
	gate chan struct{}
}

func (s slowMarks) MarkUsed(ctx context.Context, email, day string) error {
	<-s.gate
	return s.Invites.MarkUsed(ctx, email, day)
}

func TestServiceMe_GivenASlowWrite_ThenNobodyWaitsForItAndAHangUpDoesntStopIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		list := slowMarks{authtest.NewInvites("friend@example.com"), make(chan struct{})}
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return now }, quiet)
		ctx, hangUp := context.WithCancel(context.Background())
		// Were the write waited for, this would never return and synctest would report a deadlock.
		if _, err := svc.Me(ctx, authtest.Unsigned(authtest.Claims("friend@example.com", now))); err != nil {
			t.Fatal(err)
		}
		if got := list.Marks(); len(got) != 0 {
			t.Errorf("writes = %v before the slow one finished", got)
		}
		hangUp()
		close(list.gate)
		synctest.Wait()
		if got := list.Marks(); len(got) != 1 {
			t.Errorf("writes = %v, want one", got)
		}
	})
}

func TestServiceMe_GivenAPersonRemovedDuringTheWrite_ThenTheyStayRemovedAndNoDayIsKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := &bytes.Buffer{}
		list := slowMarks{authtest.NewInvites("friend@example.com"), make(chan struct{})}
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return now }, slog.New(slog.NewTextHandler(logs, nil)))
		ctx := context.Background()
		if _, err := svc.Me(ctx, authtest.Unsigned(authtest.Claims("friend@example.com", now))); err != nil {
			t.Fatal(err)
		}
		list.Remove("friend@example.com")
		close(list.gate)
		synctest.Wait()
		if got, ok, err := list.Find(ctx, "friend@example.com"); err != nil || ok {
			t.Errorf("after the write: %+v, %v, %v, want no entry", got, ok, err)
		}
		if text := logs.String(); !strings.Contains(text, "no such invite") || strings.Contains(text, "@") {
			t.Errorf("log = %q, want the failure without the person", text)
		}
		list.Add("friend@example.com")
		if got, ok, err := list.Find(ctx, "friend@example.com"); err != nil || !ok || got.LastUsedOn != "" {
			t.Errorf("invited again: %+v, %v, %v, want no day", got, ok, err)
		}
	})
}

type keysFunc func(string) (*rsa.PublicKey, error)

func (f keysFunc) PublicKey(_ context.Context, id string) (*rsa.PublicKey, error) { return f(id) }
