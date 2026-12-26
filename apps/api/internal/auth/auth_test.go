package auth_test

import (
	"context"
	"crypto/rsa"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"medi/internal/auth"
	"medi/internal/auth/authtest"
)

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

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
	svc := auth.NewService(signedVerifier(t), authtest.NewInvites("friend@example.com"), func() time.Time { return now })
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

func TestServiceMe_GivenTheListCantBeRead_ThenInvitesUnavailable(t *testing.T) {
	list := authtest.NewInvites("friend@example.com")
	list.Err = errors.New("connection refused")
	svc := auth.NewService(signedVerifier(t), list, func() time.Time { return now })
	if _, err := svc.Me(context.Background(), authtest.Signed(authtest.Claims("friend@example.com", now))); !errors.Is(err, auth.ErrInvitesUnavailable) {
		t.Errorf("err = %v, want ErrInvitesUnavailable", err)
	}
}

func TestServiceMe_GivenAnEmailRemoved_ThenRefusedWithin60Seconds(t *testing.T) {
	clock := now
	list := authtest.NewInvites("friend@example.com")
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock })
	token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
	if _, err := svc.Me(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	delete(list.Emails, "friend@example.com")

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
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock })
	token := authtest.Unsigned(authtest.Claims("friend@example.com", now))
	for range 20 {
		if _, err := svc.Me(context.Background(), token); !errors.Is(err, auth.ErrNotInvited) {
			t.Fatalf("err = %v, want ErrNotInvited", err)
		}
	}
	if list.Calls != 1 {
		t.Errorf("lookups = %d for 20 requests, want 1", list.Calls)
	}
	list.Emails["friend@example.com"] = true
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

func (g *gatedInvites) IsInvited(ctx context.Context, _ string) (bool, error) {
	g.calls.Add(1)
	<-g.gate
	return ctx.Err() == nil, ctx.Err()
}

func TestServiceMe_GivenRequestsTogether_WhenTheFirstHangsUp_ThenOneLookupServesThemAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		list := &gatedInvites{gate: make(chan struct{})}
		svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return now })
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
	svc := auth.NewService(emulatorVerifier(t), list, func() time.Time { return clock })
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

type keysFunc func(string) (*rsa.PublicKey, error)

func (f keysFunc) PublicKey(_ context.Context, id string) (*rsa.PublicKey, error) { return f(id) }
