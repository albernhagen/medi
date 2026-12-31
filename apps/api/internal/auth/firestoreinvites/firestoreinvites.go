// Package firestoreinvites is the adapter for auth.InviteList (MEDI-94, MEDI-147, ADR-0168): the invite
// list is the Firestore collection `invites`, one document per email, whose ID is auth.InviteID(email)
// and which holds the normalised email so the invite command can list it.
//
// It uses Google's Go client. Firestore security rules apply only to browser and mobile clients, so the
// API's service account is not bound by the deny-all rules in firestore.rules.
//
// No error holds an email or a document ID. Firestore's own messages name the document, so an error here
// gives the status code only.
package firestoreinvites

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"medi/internal/auth"
)

const (
	// Collection is the Firestore collection that holds the invites.
	Collection = "invites"
	// Timeout bounds one operation, the client's own retries included.
	Timeout = 5 * time.Second
	// MaxListed caps List, far above the 25 invites the site allows.
	MaxListed = 3000
)

// Options configures a Store.
type Options struct {
	// ProjectID is the GCP or Firebase project that holds the database. Required.
	ProjectID string
	// EmulatorHost is FIRESTORE_EMULATOR_HOST (host:port). When set, the Store uses the emulator as its
	// admin, and never a Google credential.
	EmulatorHost string
	// AccessToken, when set, is used instead of Application Default Credentials: a person's token, such
	// as one from `gcloud auth print-access-token` for the invite command. ProjectID is then also the
	// quota project, which Google asks for when the token is a person's.
	AccessToken string
	// ClientOptions are added to Google's client, for tests.
	ClientOptions []option.ClientOption
	// Now stamps new invites; nil means time.Now.
	Now func() time.Time
}

// invite is one document.
type invite struct {
	Email   string    `firestore:"email"`
	AddedAt time.Time `firestore:"addedAt"`
	// LastUsedOn is written empty, which says "not used yet". A document from before MEDI-608 has no such
	// field, which says "no record" (ADR-0229).
	LastUsedOn string `firestore:"lastUsedOn"`
}

// lastUsedOn is the field MarkUsed changes: the UTC day the person last used Medi.
const lastUsedOn = "lastUsedOn"

// readsCAIC is the field SetReadsCAIC changes (ADR-0239). A new invite has none, which reads as off.
const readsCAIC = "readsCaicDiscussion"

// toInvite reads a document. A missing or odd field reads as an empty email, no record or off, so one bad
// document doesn't stop everyone's list.
func toInvite(data map[string]any) auth.Invite {
	var inv auth.Invite
	inv.Email, _ = data["email"].(string)
	day, ok := data[lastUsedOn].(string)
	inv.NotUsedYet = ok && day == ""
	if _, err := time.Parse(time.DateOnly, day); err == nil {
		inv.LastUsedOn = day
	}
	inv.ReadsCAIC, _ = data[readsCAIC].(bool)
	return inv
}

// documents is what the Store needs from the collection. Its errors carry gRPC status codes, as the
// client's do.
type documents interface {
	// get returns the document's fields and whether there is such a document. Any failure is an error, one
	// with NotFound too: that is Firestore's answer when the database itself is missing.
	get(ctx context.Context, id string) (map[string]any, bool, error)
	// create returns AlreadyExists, and changes nothing, when there is such a document.
	create(ctx context.Context, id string, inv invite) error
	// update sets one field and leaves the others. It returns NotFound, and makes nothing, when there is
	// no such document.
	update(ctx context.Context, id, field string, value any) error
	// remove returns NotFound when there is no such document, or no such database.
	remove(ctx context.Context, id string) error
	// list returns the fields toInvite reads, of at most limit documents.
	list(ctx context.Context, limit int) ([]map[string]any, error)
}

// Store reads and changes the invite list.
type Store struct {
	docs documents
	now  func() time.Time
}

var _ auth.InviteList = (*Store)(nil)

// New returns a Store, or an error when the options can't reach any database. It makes no call to
// Firestore. Make one for the life of the process: it holds a connection that only exit closes.
func New(opts Options) (*Store, error) {
	if strings.TrimSpace(opts.ProjectID) == "" {
		return nil, errors.New("firestoreinvites: a project ID is required")
	}
	if strings.ContainsAny(opts.ProjectID, "/?#") {
		return nil, fmt.Errorf("firestoreinvites: %q is not a project ID", opts.ProjectID)
	}
	var clientOpts []option.ClientOption
	switch {
	case opts.EmulatorHost != "":
		conn, err := emulatorConn(opts.EmulatorHost)
		if err != nil {
			return nil, fmt.Errorf("firestoreinvites: the emulator's address: %w", err)
		}
		clientOpts = append(clientOpts, option.WithGRPCConn(conn))
	case opts.AccessToken != "":
		clientOpts = append(clientOpts,
			option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: opts.AccessToken})),
			option.WithQuotaProject(opts.ProjectID))
	}
	client, err := firestore.NewClient(context.Background(), opts.ProjectID, append(clientOpts, opts.ClientOptions...)...)
	if err != nil {
		return nil, fmt.Errorf("firestoreinvites: %w", err)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Store{docs: collection{client.Collection(Collection)}, now: now}, nil
}

// Find returns the email's invite and whether there is one. Any answer but found or not found is an
// error, so the caller fails closed.
func (s *Store) Find(ctx context.Context, email string) (auth.Invite, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	data, ok, err := s.docs.get(ctx, auth.InviteID(email))
	if err != nil || !ok {
		return auth.Invite{}, false, codeOnly(err)
	}
	return toInvite(data), true, nil
}

// MarkUsed stores the UTC day the person last used Medi on their document. For someone with no document
// it is an error and makes none, so a person removed a moment before stays removed.
func (s *Store) MarkUsed(ctx context.Context, email, day string) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	return codeOnly(s.docs.update(ctx, auth.InviteID(email), lastUsedOn, day))
}

// SetReadsCAIC stores whether the person reads CAIC's full Regional Discussion. For someone with no
// document it is an error and makes none.
func (s *Store) SetReadsCAIC(ctx context.Context, email string, on bool) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	return codeOnly(s.docs.update(ctx, auth.InviteID(email), readsCAIC, on))
}

// Add writes the email's invite document. One that is already there stays as it is, so the day the person
// last used Medi isn't lost.
func (s *Store) Add(ctx context.Context, email string) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	err := s.docs.create(ctx, auth.InviteID(email), invite{
		Email:   auth.NormaliseEmail(email),
		AddedAt: s.now().UTC().Truncate(time.Second),
	})
	if status.Code(err) == codes.AlreadyExists {
		return nil
	}
	return codeOnly(err)
}

// Remove deletes the email's invite document. It reports false when there was none.
func (s *Store) Remove(ctx context.Context, email string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	id := auth.InviteID(email)
	err := s.docs.remove(ctx, id)
	if status.Code(err) == codes.NotFound {
		// No such document, or no such database: only the first is "not invited".
		_, _, err = s.docs.get(ctx, id)
		return false, codeOnly(err)
	}
	return err == nil, codeOnly(err)
}

// People returns every invite, or an error when there are more than MaxListed.
func (s *Store) People(ctx context.Context) ([]auth.Invite, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	docs, err := s.docs.list(ctx, MaxListed+1)
	if err != nil {
		return nil, codeOnly(err)
	}
	if len(docs) > MaxListed {
		return nil, fmt.Errorf("more than %d invites: refusing to read further", MaxListed)
	}
	people := make([]auth.Invite, len(docs))
	for i, data := range docs {
		people[i] = toInvite(data)
	}
	return people, nil
}

// List is People's emails, for the digest and the invite command.
func (s *Store) List(ctx context.Context) ([]string, error) {
	people, err := s.People(ctx)
	if err != nil {
		return nil, err
	}
	emails := make([]string, len(people))
	for i, person := range people {
		emails[i] = person.Email
	}
	return emails, nil
}

// codeOnly drops everything from err but its status code: Firestore's message can name the document,
// whose ID is the email's hash.
func codeOnly(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return fmt.Errorf("firestore: %w", context.Canceled)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("firestore: %w", context.DeadlineExceeded)
	default:
		return fmt.Errorf("firestore answered %s", status.Code(err))
	}
}
