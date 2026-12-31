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

func (c collection) get(ctx context.Context, id string) (map[string]any, bool, error) {
	doc, err := c.ref.Doc(id).Get(ctx)
	// For a missing document the client gives both a snapshot and NotFound; for a failed call, no snapshot.
	if doc != nil && status.Code(err) == codes.NotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return doc.Data(), true, nil
}

func (c collection) create(ctx context.Context, id string, inv invite) error {
	_, err := c.ref.Doc(id).Create(ctx, inv)
	return err
}

// update relies on the client's Update, which makes Firestore refuse a document that doesn't exist.
func (c collection) update(ctx context.Context, id, field string, value any) error {
	_, err := c.ref.Doc(id).Update(ctx, []firestore.Update{{Path: field, Value: value}})
	return err
}

func (c collection) remove(ctx context.Context, id string) error {
	_, err := c.ref.Doc(id).Delete(ctx, firestore.Exists)
	return err
}

func (c collection) list(ctx context.Context, limit int) ([]map[string]any, error) {
	docs := c.ref.Select("email", lastUsedOn, readsCAIC).Limit(limit).Documents(ctx)
	defer docs.Stop()
	var all []map[string]any
	for {
		doc, err := docs.Next()
		if err == iterator.Done {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
		all = append(all, doc.Data())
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
