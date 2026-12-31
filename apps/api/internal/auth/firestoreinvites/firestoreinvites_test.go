package firestoreinvites

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites/invitestest"
)

const friend = "friend@example.com"

// fakeDocuments is the collection in memory.
type fakeDocuments struct {
	docs map[string]invite
	err  error // when set, every call returns it
	ids  []string
	// deadline is how long the last call was allowed.
	deadline time.Duration
}

func (f *fakeDocuments) call(ctx context.Context, id string) error {
	f.ids = append(f.ids, id)
	if d, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(d)
	}
	return f.err
}

func (f *fakeDocuments) exists(ctx context.Context, id string) (bool, error) {
	if err := f.call(ctx, id); err != nil {
		return false, err
	}
	_, ok := f.docs[id]
	return ok, nil
}

func (f *fakeDocuments) set(ctx context.Context, id string, inv invite) error {
	if err := f.call(ctx, id); err != nil {
		return err
	}
	f.docs[id] = inv
	return nil
}

func (f *fakeDocuments) remove(ctx context.Context, id string) error {
	if ok, err := f.exists(ctx, id); err != nil {
		return err
	} else if !ok {
		return status.Errorf(codes.NotFound, "%q not found", id)
	}
	delete(f.docs, id)
	return nil
}

func (f *fakeDocuments) emails(ctx context.Context, limit int) ([]string, error) {
	if err := f.call(ctx, ""); err != nil {
		return nil, err
	}
	var out []string
	for _, inv := range f.docs {
		if len(out) == limit {
			break
		}
		out = append(out, inv.Email)
	}
	return out, nil
}

var added = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func newFake() (*fakeDocuments, *Store) {
	f := &fakeDocuments{docs: map[string]invite{}}
	return f, &Store{docs: f, now: func() time.Time { return added.Add(300 * time.Millisecond) }}
}

func TestStore_GivenAddThenRemove_ThenIsInvitedFollows(t *testing.T) {
	f, store := newFake()
	ctx := context.Background()
	if ok, err := store.IsInvited(ctx, friend); err != nil || ok {
		t.Fatalf("before add: ok = %v, err = %v", ok, err)
	}
	if err := store.Add(ctx, " Friend@Example.com "); err != nil {
		t.Fatal(err)
	}
	if got := f.docs[auth.InviteID(friend)]; got != (invite{Email: friend, AddedAt: added}) {
		t.Errorf("docs = %v, want the normalised email and the time under its hash", f.docs)
	}
	if ok, err := store.IsInvited(ctx, friend); err != nil || !ok {
		t.Errorf("after add: ok = %v, err = %v", ok, err)
	}
	if emails, err := store.List(ctx); err != nil || len(emails) != 1 || emails[0] != friend {
		t.Errorf("list = %v, err = %v", emails, err)
	}
	if removed, err := store.Remove(ctx, friend); err != nil || !removed {
		t.Errorf("remove: removed = %v, err = %v", removed, err)
	}
	if ok, err := store.IsInvited(ctx, friend); err != nil || ok {
		t.Errorf("after remove: ok = %v, err = %v", ok, err)
	}
	if removed, err := store.Remove(ctx, friend); err != nil || removed {
		t.Errorf("remove again: removed = %v, err = %v", removed, err)
	}
	for _, id := range f.ids {
		if id != "" && !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(id) {
			t.Errorf("document ID %q is not a hash", id)
		}
	}
	if f.deadline <= 0 || f.deadline > Timeout {
		t.Errorf("a call was allowed %v, want at most %v", f.deadline, Timeout)
	}
}

// Every failure must be an error, never "not invited", and must not name the person.
func TestStore_GivenAFailure_ThenAnErrorWithoutTheEmailOrItsHash(t *testing.T) {
	secret := friend + " projects/p/databases/(default)/documents/invites/" + auth.InviteID(friend)
	for name, failure := range map[string]error{
		"refused":     status.Error(codes.PermissionDenied, secret),
		"unavailable": status.Error(codes.Unavailable, secret),
		"timeout":     fmt.Errorf("%s: %w", secret, context.DeadlineExceeded),
		"cancelled":   fmt.Errorf("%s: %w", secret, context.Canceled),
		"no database": status.Error(codes.NotFound, secret),
		"no status":   errors.New(secret),
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newFake()
			f.err = failure
			ctx := context.Background()
			ok, isInvited := store.IsInvited(ctx, friend)
			removed, remove := store.Remove(ctx, friend)
			_, list := store.List(ctx)
			if ok || removed {
				t.Errorf("ok = %v, removed = %v, want false", ok, removed)
			}
			for call, err := range map[string]error{"IsInvited": isInvited, "Remove": remove, "List": list, "Add": store.Add(ctx, friend)} {
				if err == nil {
					t.Errorf("%s: err = nil", call)
				} else if strings.Contains(err.Error(), "friend") || strings.Contains(err.Error(), auth.InviteID(friend)) {
					t.Errorf("%s: error %q names the person", call, err)
				}
			}
		})
	}
}

func TestList_GivenMoreThanTheMost_ThenAnError(t *testing.T) {
	f, store := newFake()
	for i := range MaxListed {
		f.docs[fmt.Sprint(i)] = invite{}
	}
	if emails, err := store.List(context.Background()); err != nil || len(emails) != 3000 {
		t.Errorf("at the most: %d emails, err = %v", len(emails), err)
	}
	f.docs["one more"] = invite{}
	if _, err := store.List(context.Background()); err == nil {
		t.Error("over the most: err = nil")
	}
}

func TestNew_GivenABadProject_ThenFails(t *testing.T) {
	for _, project := range []string{"", " ", "a/b"} {
		if _, err := New(Options{ProjectID: project, EmulatorHost: "localhost:8081"}); err == nil {
			t.Errorf("project %q: err = nil", project)
		}
	}
}

// Google's client over a fake server: the emulator's admin token is sent, though the environment has no
// FIRESTORE_EMULATOR_HOST.
func TestNew_GivenAnEmulatorHost_ThenTheClientReadsItAsAdmin(t *testing.T) {
	t.Setenv("FIRESTORE_EMULATOR_HOST", "")
	host := invitestest.Start(t, &invitestest.Server{Authorization: "Bearer owner", Invited: func() []string { return []string{friend} }}, http.NotFoundHandler())
	store, err := New(Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if ok, err := store.IsInvited(ctx, friend); err != nil || !ok {
		t.Errorf("invited: ok = %v, err = %v", ok, err)
	}
	if ok, err := store.IsInvited(ctx, "other@example.com"); err != nil || ok {
		t.Errorf("not invited: ok = %v, err = %v", ok, err)
	}
	if emails, err := store.List(ctx); err != nil || len(emails) != 1 || emails[0] != friend {
		t.Errorf("list = %v, err = %v", emails, err)
	}
}

// A missing database answers NotFound too, as a missing invite does. It must not read as "not invited".
func TestStore_GivenNoDatabase_ThenAnErrorNotNotInvited(t *testing.T) {
	for _, missing := range []bool{true, false} {
		host := invitestest.Start(t, &invitestest.Server{NoDatabase: missing, Invited: func() []string { return nil }}, http.NotFoundHandler())
		store, err := New(Options{ProjectID: "demo-medi", EmulatorHost: host})
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := store.IsInvited(context.Background(), friend); ok || (err != nil) != missing {
			t.Errorf("no database %v: IsInvited = %v, %v", missing, ok, err)
		}
		if removed, err := store.Remove(context.Background(), friend); removed || (err != nil) != missing {
			t.Errorf("no database %v: Remove = %v, %v", missing, removed, err)
		}
	}
}

// The repo's firestore.rules must refuse every client read and write: only the API, with a
// service account that rules don't apply to, touches the database.
func TestFirestoreRules_GivenTheRepoRules_ThenEveryClientReadAndWriteIsDenied(t *testing.T) {
	raw, err := os.ReadFile("../../../../../firestore.rules")
	if err != nil {
		t.Fatal(err)
	}
	var allows []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "allow ") {
			allows = append(allows, line)
		}
	}
	if len(allows) != 1 || allows[0] != "allow read, write: if false;" {
		t.Errorf("allow lines = %q, want only `allow read, write: if false;`", allows)
	}
	if !strings.Contains(string(raw), "match /{document=**}") {
		t.Error("the deny rule does not cover every document")
	}
	// Collections are listed in the docs, so a new one needs no edit to the rules (MEDI-597).
	if !strings.Contains(string(raw), "docs/architecture/data.md") {
		t.Error("the comment does not link to the list of collections")
	}
}
