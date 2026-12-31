package firestoreinvites

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites/invitestest"
)

const friend = "friend@example.com"

// fakeDocuments is the collection in memory.
type fakeDocuments struct {
	docs map[string]map[string]any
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

func (f *fakeDocuments) get(ctx context.Context, id string) (map[string]any, bool, error) {
	if err := f.call(ctx, id); err != nil {
		return nil, false, err
	}
	data, ok := f.docs[id]
	return data, ok, nil
}

func (f *fakeDocuments) create(ctx context.Context, id string, inv invite) error {
	if _, ok, err := f.get(ctx, id); err != nil {
		return err
	} else if ok {
		return status.Errorf(codes.AlreadyExists, "%q already exists", id)
	}
	f.docs[id] = map[string]any{"email": inv.Email, "addedAt": inv.AddedAt, "lastUsedOn": inv.LastUsedOn}
	return nil
}

func (f *fakeDocuments) update(ctx context.Context, id, field string, value any) error {
	data, ok, err := f.get(ctx, id)
	if err != nil {
		return err
	} else if !ok {
		return status.Errorf(codes.NotFound, "%q not found", id)
	}
	data[field] = value
	return nil
}

func (f *fakeDocuments) remove(ctx context.Context, id string) error {
	if _, ok, err := f.get(ctx, id); err != nil {
		return err
	} else if !ok {
		return status.Errorf(codes.NotFound, "%q not found", id)
	}
	delete(f.docs, id)
	return nil
}

func (f *fakeDocuments) list(ctx context.Context, limit int) ([]map[string]any, error) {
	if err := f.call(ctx, ""); err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, data := range f.docs {
		if len(out) == limit {
			break
		}
		out = append(out, data)
	}
	return out, nil
}

var added = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func newFake() (*fakeDocuments, *Store) {
	f := &fakeDocuments{docs: map[string]map[string]any{}}
	return f, &Store{docs: f, now: func() time.Time { return added.Add(300 * time.Millisecond) }}
}

func TestStore_GivenAddThenRemove_ThenFindFollows(t *testing.T) {
	f, store := newFake()
	ctx := context.Background()
	if _, ok, err := store.Find(ctx, friend); err != nil || ok {
		t.Fatalf("before add: ok = %v, err = %v", ok, err)
	}
	if err := store.Add(ctx, " Friend@Example.com "); err != nil {
		t.Fatal(err)
	}
	if got := f.docs[auth.InviteID(friend)]; got["email"] != friend || got["addedAt"] != added {
		t.Errorf("docs = %v, want the normalised email and the time under its hash", f.docs)
	}
	if _, ok, err := store.Find(ctx, friend); err != nil || !ok {
		t.Errorf("after add: ok = %v, err = %v", ok, err)
	}
	if emails, err := store.List(ctx); err != nil || len(emails) != 1 || emails[0] != friend {
		t.Errorf("list = %v, err = %v", emails, err)
	}
	if removed, err := store.Remove(ctx, friend); err != nil || !removed {
		t.Errorf("remove: removed = %v, err = %v", removed, err)
	}
	if _, ok, err := store.Find(ctx, friend); err != nil || ok {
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
			_, ok, find := store.Find(ctx, friend)
			removed, remove := store.Remove(ctx, friend)
			_, list := store.List(ctx)
			if ok || removed {
				t.Errorf("ok = %v, removed = %v, want false", ok, removed)
			}
			for call, err := range map[string]error{"Find": find, "Remove": remove, "List": list, "Add": store.Add(ctx, friend),
				"MarkUsed": store.MarkUsed(ctx, friend, "2026-12-31"), "SetReadsCAIC": store.SetReadsCAIC(ctx, friend, true)} {
				if err == nil {
					t.Errorf("%s: err = nil", call)
				} else if strings.Contains(err.Error(), "friend") || strings.Contains(err.Error(), auth.InviteID(friend)) {
					t.Errorf("%s: error %q names the person", call, err)
				}
			}
		})
	}
}

// One document in each state the Admin page tells apart.
func TestPeople_GivenEachKindOfDocument_ThenTheDayNotYetOrNoRecord(t *testing.T) {
	for name, tc := range map[string]struct {
		data map[string]any
		want auth.Invite
	}{
		"used":                         {map[string]any{"lastUsedOn": "2026-12-30"}, auth.Invite{LastUsedOn: "2026-12-30"}},
		"invited since, not used":      {map[string]any{"lastUsedOn": ""}, auth.Invite{NotUsedYet: true}},
		"invited before the day field": {map[string]any{}, auth.Invite{}},
		"not a day":                    {map[string]any{"lastUsedOn": "yesterday"}, auth.Invite{}},
		"reads CAIC's text":            {map[string]any{"readsCaicDiscussion": true}, auth.Invite{ReadsCAIC: true}},
		"an odd CAIC choice":           {map[string]any{"readsCaicDiscussion": "yes"}, auth.Invite{}},
		"not text":                     {map[string]any{"lastUsedOn": 20261230}, auth.Invite{}},
	} {
		t.Run(name, func(t *testing.T) {
			f, store := newFake()
			tc.data["email"], tc.want.Email = friend, friend
			f.docs[auth.InviteID(friend)] = tc.data
			if people, err := store.People(context.Background()); err != nil || len(people) != 1 || people[0] != tc.want {
				t.Errorf("People = %+v, %v, want %+v", people, err, tc.want)
			}
			if got, ok, err := store.Find(context.Background(), friend); err != nil || !ok || got != tc.want {
				t.Errorf("Find = %+v, %v, %v, want %+v", got, ok, err, tc.want)
			}
		})
	}
}

func TestMarkUsed_GivenAnInvite_ThenOnlyTheDayChangesAndAddingAgainKeepsIt(t *testing.T) {
	f, store := newFake()
	ctx := context.Background()
	if err := store.Add(ctx, friend); err != nil {
		t.Fatal(err)
	}
	if got, _, err := store.Find(ctx, friend); err != nil || got != (auth.Invite{Email: friend, NotUsedYet: true}) {
		t.Errorf("a new invite = %+v, %v, want not used yet", got, err)
	}
	if err := store.MarkUsed(ctx, friend, "2026-12-31"); err != nil {
		t.Fatal(err)
	}
	if err := store.Add(ctx, friend); err != nil {
		t.Errorf("adding again: err = %v", err)
	}
	want := map[string]any{"email": friend, "addedAt": added, "lastUsedOn": "2026-12-31"}
	if got := f.docs[auth.InviteID(friend)]; !maps.Equal(got, want) {
		t.Errorf("document = %v, want %v", got, want)
	}
}

func TestMarkUsed_GivenSomeoneRemovedMeanwhile_ThenAnErrorAndTheyStayRemoved(t *testing.T) {
	f, store := newFake()
	ctx := context.Background()
	if err := store.Add(ctx, friend); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Remove(ctx, friend); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkUsed(ctx, friend, "2026-12-31"); err == nil {
		t.Error("err = nil")
	}
	if len(f.docs) != 0 {
		t.Errorf("documents = %v, want none", f.docs)
	}
}

func TestSetReadsCAIC_GivenAnInvite_ThenOnlyTheChoiceChangesAndInvitingAgainStartsOff(t *testing.T) {
	f, store := newFake()
	ctx := context.Background()
	choice := func(when string, want bool) {
		t.Helper()
		if got, ok, err := store.Find(ctx, friend); err != nil || !ok || got.ReadsCAIC != want {
			t.Errorf("%s: Find = %+v, %v, %v, want the choice %v", when, got, ok, err, want)
		}
	}
	if err := store.Add(ctx, friend); err != nil {
		t.Fatal(err)
	}
	choice("a new invite", false)
	if err := store.SetReadsCAIC(ctx, " Friend@Example.com ", true); err != nil {
		t.Fatal(err)
	}
	choice("turned on", true)
	want := map[string]any{"email": friend, "addedAt": added, "lastUsedOn": "", "readsCaicDiscussion": true}
	if got := f.docs[auth.InviteID(friend)]; !maps.Equal(got, want) {
		t.Errorf("document = %v, want %v", got, want)
	}
	if _, err := store.Remove(ctx, friend); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReadsCAIC(ctx, friend, true); err == nil || len(f.docs) != 0 {
		t.Errorf("after remove: err = %v, documents = %v, want an error and none", err, f.docs)
	}
	if err := store.Add(ctx, friend); err != nil {
		t.Fatal(err)
	}
	choice("invited again", false)
}

// Through Google's client: the write carries the day alone, and Firestore's own condition that the document
// exists.
func TestMarkUsed_GivenGooglesClient_ThenTheWriteAsksForAnExistingDocumentAndOneField(t *testing.T) {
	var writes []*firestorepb.Write
	host := invitestest.Start(t, &invitestest.Server{
		Invited:    func() []string { return []string{friend} },
		LastUsedOn: "2026-12-30",
		ReadsCAIC:  true,
		OnCommit:   func(req *firestorepb.CommitRequest) { writes = append(writes, req.GetWrites()...) },
	}, http.NotFoundHandler())
	store, err := New(Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	want := auth.Invite{Email: friend, LastUsedOn: "2026-12-30", ReadsCAIC: true}
	if got, ok, err := store.Find(ctx, friend); err != nil || !ok || got != want {
		t.Errorf("Find = %+v, %v, %v, want %+v", got, ok, err, want)
	}
	if people, err := store.People(ctx); err != nil || len(people) != 1 || people[0] != want {
		t.Errorf("People = %+v, %v, want %+v", people, err, want)
	}
	// The fake answers every write as if the document had just gone.
	if err := store.MarkUsed(ctx, friend, "2026-12-31"); err == nil || err.Error() != "firestore answered NotFound" {
		t.Errorf("MarkUsed: err = %v, want NotFound", err)
	}
	if len(writes) != 1 {
		t.Fatalf("writes = %v, want one", writes)
	}
	w := writes[0]
	if !w.GetCurrentDocument().GetExists() {
		t.Errorf("condition = %v, want that the document exists", w.GetCurrentDocument())
	}
	if paths := w.GetUpdateMask().GetFieldPaths(); !slices.Equal(paths, []string{"lastUsedOn"}) ||
		len(w.GetUpdate().GetFields()) != 1 || w.GetUpdate().GetFields()["lastUsedOn"].GetStringValue() != "2026-12-31" {
		t.Errorf("write = %v, want lastUsedOn alone", w)
	}
}

// Through Google's client: adding someone already invited asks Firestore to refuse an existing document, so
// the day they last used Medi stays, and the refusal is no error.
func TestAdd_GivenGooglesClientAndSomeoneInvited_ThenTheWriteAsksForNoDocumentAndNoError(t *testing.T) {
	var writes []*firestorepb.Write
	host := invitestest.Start(t, &invitestest.Server{
		Invited:  func() []string { return []string{friend} },
		OnCommit: func(req *firestorepb.CommitRequest) { writes = append(writes, req.GetWrites()...) },
	}, http.NotFoundHandler())
	store, err := New(Options{ProjectID: "demo-medi", EmulatorHost: host})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Add(context.Background(), friend); err != nil {
		t.Errorf("Add: err = %v, want nil", err)
	}
	if len(writes) != 1 {
		t.Fatalf("writes = %v, want one", writes)
	}
	condition, ok := writes[0].GetCurrentDocument().GetConditionType().(*firestorepb.Precondition_Exists)
	if !ok || condition.Exists {
		t.Errorf("condition = %v, want that no document exists", writes[0].GetCurrentDocument())
	}
}

func TestList_GivenMoreThanTheMost_ThenAnError(t *testing.T) {
	f, store := newFake()
	for i := range MaxListed {
		f.docs[fmt.Sprint(i)] = nil
	}
	if emails, err := store.List(context.Background()); err != nil || len(emails) != 3000 {
		t.Errorf("at the most: %d emails, err = %v", len(emails), err)
	}
	f.docs["one more"] = nil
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
	if _, ok, err := store.Find(ctx, friend); err != nil || !ok {
		t.Errorf("invited: ok = %v, err = %v", ok, err)
	}
	if _, ok, err := store.Find(ctx, "other@example.com"); err != nil || ok {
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
		if _, ok, err := store.Find(context.Background(), friend); ok || (err != nil) != missing {
			t.Errorf("no database %v: Find = %v, %v", missing, ok, err)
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
