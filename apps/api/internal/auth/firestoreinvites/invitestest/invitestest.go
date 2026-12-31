// Package invitestest is a fake Firestore that answers what the invite list asks over gRPC, for tests
// that run the real adapter without a network or the emulator.
package invitestest

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"cloud.google.com/go/firestore/apiv1/firestorepb"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"medi/internal/auth"
)

// Server is the fake. Set its fields before the first call.
type Server struct {
	firestorepb.UnimplementedFirestoreServer
	// Invited gives the emails on the list.
	Invited func() []string
	// LastUsedOn, when set, is the day on every invite.
	LastUsedOn string
	// ReadsCAIC is the owner's CAIC choice on every invite.
	ReadsCAIC bool
	// OnCommit, when set, gets every write.
	OnCommit func(*firestorepb.CommitRequest)
	// NoDatabase makes every call fail as Firestore does when the project has no database.
	NoDatabase bool
	// Authorization, when set, is what every call must carry.
	Authorization string
}

// Start serves invites over gRPC, and every other request with rest, on one address as the emulator does.
// It returns host:port.
func Start(t *testing.T, invites *Server, rest http.Handler) string {
	t.Helper()
	rpc := grpc.NewServer()
	firestorepb.RegisterFirestoreServer(rpc, invites)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/grpc") {
			rpc.ServeHTTP(w, r)
			return
		}
		rest.ServeHTTP(w, r)
	}))
	server.Config.Protocols = new(http.Protocols)
	server.Config.Protocols.SetHTTP1(true)
	server.Config.Protocols.SetUnencryptedHTTP2(true)
	server.Start()
	t.Cleanup(server.Close)
	return strings.TrimPrefix(server.URL, "http://")
}

// Client makes Google's client use the fake at host as if it were Google, with no credential.
func Client(t *testing.T, host string) option.ClientOption {
	t.Helper()
	conn, err := grpc.NewClient(host, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return option.WithGRPCConn(conn)
}

func (s *Server) check(ctx context.Context) error {
	md, _ := metadata.FromIncomingContext(ctx)
	if got := strings.Join(md.Get("authorization"), ","); s.Authorization != "" && got != s.Authorization {
		return status.Error(codes.Unauthenticated, "wrong authorization")
	}
	if s.NoDatabase {
		return status.Error(codes.NotFound, "The database (default) does not exist")
	}
	return nil
}

func (s *Server) document(name, email string) *firestorepb.Document {
	now := timestamppb.Now()
	fields := map[string]*firestorepb.Value{"email": {ValueType: &firestorepb.Value_StringValue{StringValue: email}}}
	if s.LastUsedOn != "" {
		fields["lastUsedOn"] = &firestorepb.Value{ValueType: &firestorepb.Value_StringValue{StringValue: s.LastUsedOn}}
	}
	if s.ReadsCAIC {
		fields["readsCaicDiscussion"] = &firestorepb.Value{ValueType: &firestorepb.Value_BooleanValue{BooleanValue: true}}
	}
	return &firestorepb.Document{Name: name, CreateTime: now, UpdateTime: now, Fields: fields}
}

// Commit refuses every write and changes nothing: one that must make the invite as if it was already there,
// and any other as if it wasn't.
func (s *Server) Commit(ctx context.Context, req *firestorepb.CommitRequest) (*firestorepb.CommitResponse, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	if s.OnCommit != nil {
		s.OnCommit(req)
	}
	for _, w := range req.GetWrites() {
		if exists, ok := w.GetCurrentDocument().GetConditionType().(*firestorepb.Precondition_Exists); ok && !exists.Exists {
			return nil, status.Error(codes.AlreadyExists, "Document already exists")
		}
	}
	return nil, status.Error(codes.NotFound, "No document to update")
}

// BatchGetDocuments answers a read of one invite.
func (s *Server) BatchGetDocuments(req *firestorepb.BatchGetDocumentsRequest, out firestorepb.Firestore_BatchGetDocumentsServer) error {
	if err := s.check(out.Context()); err != nil {
		return err
	}
	for _, name := range req.GetDocuments() {
		answer := &firestorepb.BatchGetDocumentsResponse{ReadTime: timestamppb.Now(),
			Result: &firestorepb.BatchGetDocumentsResponse_Missing{Missing: name}}
		for _, email := range s.Invited() {
			if strings.HasSuffix(name, "/documents/invites/"+auth.InviteID(email)) {
				answer.Result = &firestorepb.BatchGetDocumentsResponse_Found{Found: s.document(name, email)}
			}
		}
		if err := out.Send(answer); err != nil {
			return err
		}
	}
	return nil
}

// RunQuery answers the list of invites, with only the fields the query selects.
func (s *Server) RunQuery(req *firestorepb.RunQueryRequest, out firestorepb.Firestore_RunQueryServer) error {
	if err := s.check(out.Context()); err != nil {
		return err
	}
	from := req.GetStructuredQuery().GetFrom()
	if len(from) != 1 || from[0].GetCollectionId() != "invites" {
		return status.Error(codes.InvalidArgument, "not a query of the invites")
	}
	selected := map[string]bool{}
	for _, field := range req.GetStructuredQuery().GetSelect().GetFields() {
		selected[field.GetFieldPath()] = true
	}
	for i, email := range s.Invited() {
		doc := s.document(req.GetParent()+"/invites/"+strconv.Itoa(i), email)
		maps.DeleteFunc(doc.Fields, func(field string, _ *firestorepb.Value) bool { return !selected[field] })
		if err := out.Send(&firestorepb.RunQueryResponse{ReadTime: timestamppb.Now(), Document: doc}); err != nil {
			return err
		}
	}
	return nil
}
