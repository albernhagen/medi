package firestoreinvites

import (
	"context"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// collection is documents over Google's client.
type collection struct{ ref *firestore.CollectionRef }

func (c collection) exists(ctx context.Context, id string) (bool, error) {
	doc, err := c.ref.Doc(id).Get(ctx)
	// For a missing document the client gives both a snapshot and NotFound; for a failed call, no snapshot.
	if doc != nil && status.Code(err) == codes.NotFound {
		return false, nil
	}
	return err == nil, err
}

func (c collection) set(ctx context.Context, id string, inv invite) error {
	_, err := c.ref.Doc(id).Set(ctx, inv)
	return err
}

func (c collection) remove(ctx context.Context, id string) error {
	_, err := c.ref.Doc(id).Delete(ctx, firestore.Exists)
	return err
}

func (c collection) emails(ctx context.Context, limit int) ([]string, error) {
	docs := c.ref.Select("email").Limit(limit).Documents(ctx)
	defer docs.Stop()
	var emails []string
	for {
		doc, err := docs.Next()
		if err == iterator.Done {
			return emails, nil
		}
		if err != nil {
			return nil, err
		}
		// A document without a text email gives "", so one bad document doesn't stop everyone's list.
		email, _ := doc.Data()["email"].(string)
		emails = append(emails, email)
	}
}

// emulatorConn connects to the emulator as its admin, which skips the security rules as the server
// clients do. The client only does this by itself when FIRESTORE_EMULATOR_HOST is in the environment.
func emulatorConn(host string) (*grpc.ClientConn, error) {
	return grpc.NewClient(host,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(emulatorAdmin{}))
}

// emulatorAdmin sends the token the Firestore emulator treats as an admin.
type emulatorAdmin struct{}

func (emulatorAdmin) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer owner"}, nil
}

func (emulatorAdmin) RequireTransportSecurity() bool { return false }
