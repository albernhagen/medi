// Package firestorerest is the small Firestore REST client the Firestore adapters share (ADR-0066,
// ADR-0067): one request helper with a token, a timeout, an answer cap and errors that never carry
// the URL, plus transactions (documents:beginTransaction, reads with the transaction,
// documents:commit, tried again a few times when Firestore refuses a commit for contention).
//
// It calls Firestore with net/http. Against the emulator it uses plain HTTP and the emulator's
// admin token; against Google it sends an OAuth access token from a TokenSource. Firestore
// security rules apply only to browser and mobile clients, so the API's service account is not
// bound by the deny-all rules in firestore.rules.
package firestorerest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// GoogleURL is Firestore's REST API.
	GoogleURL = "https://firestore.googleapis.com/v1/"
	// Timeout bounds one Firestore call.
	Timeout = 5 * time.Second
	// MaxBodyBytes caps one Firestore answer.
	MaxBodyBytes = 1 << 20
	// TransactionAttempts is how many times RunInTransaction tries a transaction that Firestore
	// refuses for contention (409 ABORTED) before it gives up.
	TransactionAttempts = 5
	// retryPause is the longest wait before the first retry.
	retryPause = 100 * time.Millisecond
	// emulatorToken is the bearer token the Firestore emulator treats as an admin, skipping the
	// security rules, as the server SDKs do.
	emulatorToken = "owner"
	// batchDocuments is how many documents one GetDocuments call asks for. A forecast record, the largest
	// document read this way, is at most about 45 KB of JSON, so a batch stays under MaxBodyBytes
	// (TestWaterAheadReadsAFullBatchOfFullRecords in firestorerecords).
	batchDocuments = 20
	// maxDocumentIDBytes is Firestore's limit on a document ID.
	maxDocumentIDBytes = 1500
)

// ErrAborted means Firestore refused a transaction for contention (409 ABORTED) on every attempt.
var ErrAborted = errors.New("firestore transaction aborted for contention")

// ErrTooLarge is Do's error for an answer over MaxBodyBytes. A query can ask again for fewer documents.
var ErrTooLarge = errors.New("firestore answer is too large")

// StatusError is a Firestore answer other than the ones the caller expected.
type StatusError struct {
	Status int
}

func (e *StatusError) Error() string { return fmt.Sprintf("firestore answered %d", e.Status) }

// TokenSource returns an OAuth access token for Firestore.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// StaticToken is a TokenSource that always returns the same token.
type StaticToken string

// Token returns the token.
func (t StaticToken) Token(context.Context) (string, error) {
	if t == "" {
		return "", errors.New("no access token")
	}
	return string(t), nil
}

// Options configures a Client.
type Options struct {
	// ProjectID is the GCP or Firebase project that holds the database. Required.
	ProjectID string
	// EmulatorHost is FIRESTORE_EMULATOR_HOST (host:port). When set, the Client talks plain HTTP
	// to the emulator with its admin token, and Tokens is ignored.
	EmulatorHost string
	// Tokens gives the access token for Google's Firestore. Required unless EmulatorHost is set.
	Tokens TokenSource
	// UserProject, when set, is sent as X-Goog-User-Project, which Google asks for when the token
	// is a person's (gcloud) rather than a service account's.
	UserProject string
	// HTTPClient makes the calls; nil gets one with Timeout.
	HTTPClient *http.Client
	// BaseURL replaces GoogleURL, for tests.
	BaseURL string
}

// Client calls one Firestore database.
type Client struct {
	http        *http.Client
	base        string // ends in /v1
	database    string // projects/<p>/databases/(default)
	tokens      TokenSource
	userProject string
}

// New returns a Client, or an error when the options can't reach any database.
func New(opts Options) (*Client, error) {
	if strings.TrimSpace(opts.ProjectID) == "" {
		return nil, errors.New("firestorerest: a project ID is required")
	}
	if strings.ContainsAny(opts.ProjectID, "/?#%") {
		return nil, fmt.Errorf("firestorerest: %q is not a project ID", opts.ProjectID)
	}
	base := opts.BaseURL
	tokens := opts.Tokens
	if opts.EmulatorHost != "" {
		if base == "" {
			base = "http://" + opts.EmulatorHost + "/v1/"
		}
		tokens = StaticToken(emulatorToken)
	}
	if base == "" {
		base = GoogleURL
	}
	if tokens == nil {
		return nil, errors.New("firestorerest: a token source is required outside the emulator")
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	return &Client{
		http:        client,
		base:        strings.TrimSuffix(base, "/"),
		database:    "projects/" + opts.ProjectID + "/databases/(default)",
		tokens:      tokens,
		userProject: opts.UserProject,
	}, nil
}

// ValidDocumentID reports whether id can be one Firestore document ID: valid UTF-8, 1 to 1,500
// bytes, no slash, not "." or "..", not of the reserved form __x__, and, stricter than Firestore,
// no control characters.
func ValidDocumentID(id string) bool {
	if id == "" || len(id) > maxDocumentIDBytes || !utf8.ValidString(id) {
		return false
	}
	if id == "." || id == ".." || strings.Contains(id, "/") {
		return false
	}
	if len(id) >= 4 && strings.HasPrefix(id, "__") && strings.HasSuffix(id, "__") {
		return false
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// Name is the resource name of a document or collection, from its path segments (collection, ID,
// collection, ...), for request bodies. Each segment must pass ValidDocumentID.
func (c *Client) Name(segments ...string) string {
	return c.database + "/documents/" + strings.Join(segments, "/")
}

// URL is the address of a document or collection, from its path segments, each escaped.
func (c *Client) URL(segments ...string) string {
	escaped := make([]string, len(segments))
	for i, s := range segments {
		escaped[i] = url.PathEscape(s)
	}
	return c.base + "/" + c.database + "/documents/" + strings.Join(escaped, "/")
}

// ActionURL is the address of an action on the whole database, such as batchGet or commit.
func (c *Client) ActionURL(action string) string {
	return c.base + "/" + c.database + "/documents:" + action
}

// Do makes one call and returns the status and the body, at most MaxBodyBytes. A non-nil body is
// sent as JSON. Its errors never carry the URL, which can hold a user ID or an email's hash.
func (c *Client) Do(ctx context.Context, method, target string, body any) (int, []byte, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return 0, nil, fmt.Errorf("firestore access token: %w", err)
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("firestore request body: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return 0, nil, errors.New("firestore request could not be built")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userProject != "" {
		req.Header.Set("X-Goog-User-Project", c.userProject)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return 0, nil, fmt.Errorf("firestore %s: %w", method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes+1))
	if err != nil {
		return 0, nil, fmt.Errorf("firestore answer: %w", err)
	}
	if len(data) > MaxBodyBytes {
		return 0, nil, ErrTooLarge
	}
	return resp.StatusCode, data, nil
}

// GetDocuments reads the documents with these IDs in one collection, in calls of at most batchDocuments,
// and returns each one's fields, in Firestore's JSON shape, by ID. fieldPaths limits the fields read. A
// document that does not exist has no entry; an answer that leaves one out without saying so is an error.
func (c *Client) GetDocuments(ctx context.Context, collection string, ids []string, fieldPaths ...string) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(ids))
	for i := 0; i < len(ids); i += batchDocuments {
		batch := ids[i:min(i+batchDocuments, len(ids))]
		names := make([]string, len(batch))
		unanswered := make(map[string]string, len(batch))
		for j, id := range batch {
			if !ValidDocumentID(id) {
				return nil, fmt.Errorf("firestorerest: %q can't be a document ID", id)
			}
			names[j] = c.Name(collection, id)
			unanswered[names[j]] = id
		}
		request := map[string]any{"documents": names}
		if len(fieldPaths) > 0 {
			request["mask"] = map[string]any{"fieldPaths": fieldPaths}
		}
		status, body, err := c.Do(ctx, http.MethodPost, c.ActionURL("batchGet"), request)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, &StatusError{Status: status}
		}
		var answers []struct {
			Found *struct {
				Name   string          `json:"name"`
				Fields json.RawMessage `json:"fields"`
			} `json:"found"`
			Missing string `json:"missing"`
		}
		if err := json.Unmarshal(body, &answers); err != nil {
			return nil, errors.New("firestore batchGet answer could not be read")
		}
		for _, a := range answers {
			if a.Found == nil {
				delete(unanswered, a.Missing)
				continue
			}
			id, asked := unanswered[a.Found.Name]
			if !asked {
				continue
			}
			delete(unanswered, a.Found.Name)
			if len(a.Found.Fields) == 0 {
				a.Found.Fields = json.RawMessage(`{}`)
			}
			out[id] = a.Found.Fields
		}
		if len(unanswered) > 0 {
			return nil, fmt.Errorf("firestore batchGet answered for %d of %d documents", len(batch)-len(unanswered), len(batch))
		}
	}
	return out, nil
}

// Document is one document of a Range answer: its ID and its fields in Firestore's JSON shape.
type Document struct {
	ID     string
	Fields json.RawMessage
}

// Range reads the documents of one collection whose IDs sort from first to last, both included, in ID order,
// in queries of at most pageSize documents. fieldPaths limits the fields read. Firestore always indexes the
// document ID, so no collection needs an index for this, and only documents that exist count as reads.
// A page over MaxBodyBytes is asked for again at half the size, so pageSize should fit the usual documents.
func (c *Client) Range(ctx context.Context, collection, first, last string, pageSize int, fieldPaths ...string) ([]Document, error) {
	if !ValidDocumentID(first) || !ValidDocumentID(last) || pageSize < 1 {
		return nil, fmt.Errorf("firestorerest: %q to %q by %d is not a range", first, last, pageSize)
	}
	name := map[string]any{"fieldPath": "__name__"}
	bound := func(op, id string) map[string]any {
		return map[string]any{"fieldFilter": map[string]any{
			"field": name, "op": op, "value": map[string]any{"referenceValue": c.Name(collection, id)}}}
	}
	prefix := c.Name(collection) + "/"
	var out []Document
	for from := bound("GREATER_THAN_OR_EQUAL", first); ; {
		query := map[string]any{
			"from": []map[string]any{{"collectionId": collection}},
			"where": map[string]any{"compositeFilter": map[string]any{
				"op": "AND", "filters": []any{from, bound("LESS_THAN_OR_EQUAL", last)}}},
			"orderBy": []map[string]any{{"field": name, "direction": "ASCENDING"}},
			"limit":   pageSize,
		}
		if len(fieldPaths) > 0 {
			fields := make([]map[string]any, len(fieldPaths))
			for i, p := range fieldPaths {
				fields[i] = map[string]any{"fieldPath": p}
			}
			query["select"] = map[string]any{"fields": fields}
		}
		status, body, err := c.Do(ctx, http.MethodPost, c.ActionURL("runQuery"), map[string]any{"structuredQuery": query})
		if errors.Is(err, ErrTooLarge) && pageSize > 1 {
			pageSize /= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, &StatusError{Status: status}
		}
		// One entry per document, and at least one without a document that only carries the read time.
		var entries []struct {
			Document *struct {
				Name   string          `json:"name"`
				Fields json.RawMessage `json:"fields"`
			} `json:"document"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, errors.New("firestore query answer could not be read")
		}
		got := 0
		for _, e := range entries {
			if e.Error != nil {
				return nil, errors.New("firestore query answer holds an error")
			}
			if e.Document == nil {
				continue
			}
			id, ok := strings.CutPrefix(e.Document.Name, prefix)
			if !ok || !ValidDocumentID(id) || (len(out) > 0 && id <= out[len(out)-1].ID) {
				return nil, errors.New("firestore query answer holds a document out of order")
			}
			if len(e.Document.Fields) == 0 {
				e.Document.Fields = json.RawMessage(`{}`)
			}
			out = append(out, Document{ID: id, Fields: e.Document.Fields})
			got++
		}
		if got < pageSize {
			return out, nil
		}
		from = bound("GREATER_THAN", out[len(out)-1].ID)
	}
}

// CreateOnce creates the document, with fields in Firestore's JSON shape, unless its ID exists. It returns
// whether this call created it. The create is atomic: of several at once exactly one wins, so the document
// can be a claim (ADR-0090). A loser can get 409 ABORTED (contention) while the winner's create is still
// going on; it then asks again, at most TransactionAttempts times in all.
func (c *Client) CreateOnce(ctx context.Context, collection, id string, fields map[string]any) (bool, error) {
	target := c.URL(collection) + "?documentId=" + url.QueryEscape(id)
	for attempt := range TransactionAttempts {
		if err := pause(ctx, attempt); err != nil {
			return false, err
		}
		status, body, err := c.Do(ctx, http.MethodPost, target, map[string]any{"fields": fields})
		switch {
		case err != nil:
			return false, err
		case status == http.StatusOK:
			return true, nil
		case status == http.StatusConflict && !aborted(body):
			return false, nil
		case status != http.StatusConflict:
			return false, &StatusError{Status: status}
		}
	}
	return false, &StatusError{Status: http.StatusConflict}
}

// aborted reports whether a 409 answer is ABORTED (contention) rather than ALREADY_EXISTS. Only an
// explicit ABORTED counts: an answer that can't be read is taken as "exists".
func aborted(body []byte) bool {
	var answer struct {
		Error struct {
			Status string `json:"status"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &answer) == nil && answer.Error.Status == "ABORTED"
}

// Exists reports whether the document exists.
func (c *Client) Exists(ctx context.Context, collection, id string) (bool, error) {
	status, _, err := c.Do(ctx, http.MethodGet, c.URL(collection, id), nil)
	switch {
	case err != nil:
		return false, err
	case status == http.StatusOK:
		return true, nil
	case status == http.StatusNotFound:
		return false, nil
	}
	return false, &StatusError{Status: status}
}

// Delete deletes the document. A missing one is not an error: Firestore answers 200 for it too.
func (c *Client) Delete(ctx context.Context, collection, id string) error {
	status, _, err := c.Do(ctx, http.MethodDelete, c.URL(collection, id), nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &StatusError{Status: status}
	}
	return nil
}

// Tx is one read-write transaction: pass ID to reads in their JSON
// body (batchGet, runQuery), and return the writes to commit. The emulator never answers a GET with
// a transaction in its URL.
type Tx struct {
	ID string
}

// Write is one entry of a commit's writes, in Firestore's JSON shape.
type Write = map[string]any

// ErrContention is what a transaction's function returns when one of its reads got Firestore's
// answer to contention (409 ABORTED), so RunInTransaction tries again.
var ErrContention = errors.New("firestore contention")

// Contention reports whether a status is Firestore's answer to contention (409 ABORTED).
func Contention(status int) bool { return status == http.StatusConflict }

// RunInTransaction begins a transaction, runs fn with it and commits the writes fn returns. When
// fn or the commit meets contention it tries again, at most TransactionAttempts times in all,
// then returns ErrAborted. When fn returns another error, it rolls the transaction back and
// returns that error. fn must have no effects but its reads.
func (c *Client) RunInTransaction(ctx context.Context, fn func(tx Tx) ([]Write, error)) error {
	for attempt := range TransactionAttempts {
		if err := pause(ctx, attempt); err != nil {
			return err
		}
		tx, err := c.begin(ctx)
		if err != nil {
			return err
		}
		writes, err := fn(tx)
		if err != nil {
			c.rollback(ctx, tx)
			if errors.Is(err, ErrContention) {
				continue
			}
			return err
		}
		err = c.commit(ctx, tx, writes)
		if errors.Is(err, ErrContention) {
			continue
		}
		return err
	}
	return ErrAborted
}

// readIn makes a read whose JSON body names its transaction, and returns the answer. Contention is
// ErrContention, so RunInTransaction tries again.
func (c *Client) readIn(ctx context.Context, tx Tx, target string, request map[string]any) ([]byte, error) {
	request["transaction"] = tx.ID
	status, body, err := c.Do(ctx, http.MethodPost, target, request)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusOK:
		return body, nil
	case Contention(status):
		return nil, ErrContention
	default:
		return nil, &StatusError{Status: status}
	}
}

// ExistsIn reports whether the document at these path segments exists, read in the transaction, so the commit
// meets contention when something else writes or deletes it first.
func (c *Client) ExistsIn(ctx context.Context, tx Tx, segments ...string) (bool, error) {
	body, err := c.readIn(ctx, tx, c.ActionURL("batchGet"), map[string]any{"documents": []string{c.Name(segments...)}})
	if err != nil {
		return false, err
	}
	var answers []struct {
		Found   json.RawMessage `json:"found"`
		Missing string          `json:"missing"`
	}
	if err := json.Unmarshal(body, &answers); err != nil {
		return false, errors.New("firestore batchGet answer could not be read")
	}
	for _, a := range answers {
		if a.Found != nil {
			return true, nil
		}
		if a.Missing != "" {
			return false, nil
		}
	}
	return false, errors.New("firestore batchGet answered for no document")
}

// IDsIn returns the IDs of the documents in the subcollection collection of the document at these path
// segments, at most limit of them, read in the transaction. It reads no fields.
func (c *Client) IDsIn(ctx context.Context, tx Tx, limit int, collection string, parent ...string) ([]string, error) {
	body, err := c.readIn(ctx, tx, c.URL(parent...)+":runQuery", map[string]any{"structuredQuery": map[string]any{
		"from":   []map[string]any{{"collectionId": collection}},
		"select": map[string]any{"fields": []map[string]any{{"fieldPath": "__name__"}}},
		"limit":  limit,
	}})
	if err != nil {
		return nil, err
	}
	// One entry per document, and at least one without a document that only carries the read time.
	var entries []struct {
		Document *struct {
			Name string `json:"name"`
		} `json:"document"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, errors.New("firestore query answer could not be read")
	}
	if len(entries) == 0 {
		return nil, errors.New("firestore query answer is empty")
	}
	prefix := c.Name(append(slices.Clone(parent), collection)...) + "/"
	var ids []string
	for _, e := range entries {
		if e.Error != nil {
			return nil, errors.New("firestore query answer holds an error")
		}
		if e.Document == nil {
			continue
		}
		id, ok := strings.CutPrefix(e.Document.Name, prefix)
		if !ok || !ValidDocumentID(id) {
			return nil, errors.New("firestore query answer holds a document of another collection")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// pause waits before a retry: nothing before the first attempt, then a random time up to
// retryPause, doubling each attempt, so requests that met once don't meet again in step.
func pause(ctx context.Context, attempt int) error {
	if attempt == 0 {
		return nil
	}
	timer := time.NewTimer(rand.N(retryPause << (attempt - 1)))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func (c *Client) begin(ctx context.Context) (Tx, error) {
	status, body, err := c.Do(ctx, http.MethodPost, c.ActionURL("beginTransaction"),
		map[string]any{"options": map[string]any{"readWrite": map[string]any{}}})
	if err != nil {
		return Tx{}, err
	}
	if status != http.StatusOK {
		return Tx{}, &StatusError{Status: status}
	}
	var answer struct {
		Transaction string `json:"transaction"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Transaction == "" {
		return Tx{}, errors.New("firestore gave no transaction")
	}
	return Tx{ID: answer.Transaction}, nil
}

func (c *Client) commit(ctx context.Context, tx Tx, writes []Write) error {
	if writes == nil {
		writes = []Write{}
	}
	status, _, err := c.Do(ctx, http.MethodPost, c.ActionURL("commit"),
		map[string]any{"writes": writes, "transaction": tx.ID})
	if err != nil {
		return err
	}
	switch {
	case status == http.StatusOK:
		return nil
	case Contention(status):
		return ErrContention
	default:
		return &StatusError{Status: status}
	}
}

// rollback frees the transaction's locks. It is best effort: an unused transaction also expires.
func (c *Client) rollback(ctx context.Context, tx Tx) {
	_, _, _ = c.Do(context.WithoutCancel(ctx), http.MethodPost, c.ActionURL("rollback"),
		map[string]any{"transaction": tx.ID})
}
