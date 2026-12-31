package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"cloud.google.com/go/firestore/apiv1/firestorepb"

	"medi/internal/auth/firestoreinvites/invitestest"
)

// emulators is an in-memory stand-in for the two Firebase emulators, as far as Medi's commands use them: the
// Firestore REST calls, the invite list over gRPC, and the Auth emulator's sign-in and lookup.
type emulators struct {
	t    *testing.T
	host string

	mu      sync.Mutex
	docs    map[string]map[string]any // fields by path, such as users/u/areas/a
	invited []string
	users   map[string]string // user ID by email
}

const documentRoot = "projects/demo-medi/databases/(default)/documents"

func startEmulators(t *testing.T) *emulators {
	t.Helper()
	e := &emulators{t: t, docs: map[string]map[string]any{}, users: map[string]string{}}
	e.host = invitestest.Start(t, &invitestest.Server{
		Invited: func() []string {
			e.mu.Lock()
			defer e.mu.Unlock()
			return slices.Clone(e.invited)
		},
		OnCommit: func(req *firestorepb.CommitRequest) {
			for _, w := range req.GetWrites() {
				if email := w.GetUpdate().GetFields()["email"].GetStringValue(); email != "" {
					e.mu.Lock()
					e.invited = append(e.invited, email)
					e.mu.Unlock()
				}
			}
		},
	}, e)
	return e
}

func (e *emulators) userID(email string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.users[email]
}

// forget deletes the documents of the collections, so a later run starts clean.
func (e *emulators) forget(collections ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for path := range e.docs {
		if collection, _, _ := strings.Cut(path, "/"); slices.Contains(collections, collection) {
			delete(e.docs, path)
		}
	}
}

func (e *emulators) count(collection string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for path := range e.docs {
		if strings.HasPrefix(path, collection+"/") {
			n++
		}
	}
	return n
}

func (e *emulators) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	e.mu.Lock()
	defer e.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, "/identitytoolkit.googleapis.com/") {
		e.auth(w, r, raw)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/v1/"+documentRoot)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	path = strings.TrimPrefix(path, "/")
	var body struct {
		Documents []string         `json:"documents"`
		Fields    map[string]any   `json:"fields"`
		Query     structuredQuery  `json:"structuredQuery"`
		Writes    []map[string]any `json:"writes"`
	}
	_ = json.Unmarshal(raw, &body)
	document := func(path string) map[string]any {
		return map[string]any{"name": documentRoot + "/" + path, "fields": e.docs[path]}
	}
	parent, action, _ := strings.Cut(path, ":")
	switch {
	case r.Method == http.MethodPost && action == "beginTransaction":
		writeJSON(w, map[string]string{"transaction": "tx"})
	case r.Method == http.MethodPost && action == "rollback":
		writeJSON(w, map[string]string{})
	case r.Method == http.MethodPost && action == "batchGet":
		out := []any{}
		for _, name := range body.Documents {
			if path := strings.TrimPrefix(name, documentRoot+"/"); e.docs[path] != nil {
				out = append(out, map[string]any{"found": document(path)})
			} else {
				out = append(out, map[string]any{"missing": name})
			}
		}
		writeJSON(w, out)
	case r.Method == http.MethodPost && action == "commit":
		for _, write := range body.Writes {
			if name, ok := write["delete"].(string); ok {
				delete(e.docs, strings.TrimPrefix(name, documentRoot+"/"))
				continue
			}
			update := write["update"].(map[string]any)
			fields, _ := update["fields"].(map[string]any)
			mask, _ := write["updateMask"].(map[string]any)
			e.put(strings.TrimPrefix(update["name"].(string), documentRoot+"/"), fields, mask != nil)
		}
		writeJSON(w, map[string]string{})
	case r.Method == http.MethodPost && action == "runQuery":
		out := []any{}
		for _, path := range body.Query.run(e.docs, parent) {
			out = append(out, map[string]any{"document": document(path)})
		}
		writeJSON(w, append(out, map[string]string{"readTime": "2026-12-31T00:00:00Z"}))
	case r.Method == http.MethodPost: // a new document in a collection
		path += "/" + r.URL.Query().Get("documentId")
		if e.docs[path] != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		e.put(path, body.Fields, false)
		writeJSON(w, document(path))
	case r.Method == http.MethodPatch:
		if r.URL.Query().Get("currentDocument.exists") == "true" && e.docs[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		e.put(path, body.Fields, r.URL.Query().Has("updateMask.fieldPaths"))
		writeJSON(w, document(path))
	case r.Method == http.MethodDelete:
		delete(e.docs, path)
		writeJSON(w, map[string]string{})
	case r.Method == http.MethodGet && strings.Count(path, "/")%2 == 0: // a collection
		documents := []any{}
		for p := range e.docs {
			if rest, ok := strings.CutPrefix(p, path+"/"); ok && !strings.Contains(rest, "/") {
				documents = append(documents, document(p))
			}
		}
		writeJSON(w, map[string]any{"documents": documents})
	case r.Method == http.MethodGet && e.docs[path] != nil:
		writeJSON(w, document(path))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (e *emulators) put(path string, fields map[string]any, merge bool) {
	if !merge || e.docs[path] == nil {
		e.docs[path] = map[string]any{}
	}
	for k, v := range fields {
		e.docs[path][k] = v
	}
}

func (e *emulators) auth(w http.ResponseWriter, r *http.Request, raw []byte) {
	if strings.HasSuffix(r.URL.Path, "/accounts:signInWithIdp") {
		var body struct {
			PostBody string `json:"postBody"`
		}
		_ = json.Unmarshal(raw, &body)
		form, _ := url.ParseQuery(body.PostBody)
		var credential struct{ Sub, Email string }
		_ = json.Unmarshal([]byte(form.Get("id_token")), &credential)
		if len(credential.Sub) != 28 || credential.Email == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		e.users[credential.Email] = "uid-" + credential.Sub
		writeJSON(w, map[string]string{"localId": e.users[credential.Email]})
		return
	}
	var body struct {
		Email []string `json:"email"`
	}
	_ = json.Unmarshal(raw, &body)
	users := []any{}
	for _, email := range body.Email {
		if id := e.users[email]; id != "" {
			users = append(users, map[string]string{"localId": id, "email": email})
		}
	}
	writeJSON(w, map[string]any{"users": users})
}

// structuredQuery is the part of Firestore's queries Medi sends.
type structuredQuery struct {
	From []struct {
		CollectionID   string `json:"collectionId"`
		AllDescendants bool   `json:"allDescendants"`
	} `json:"from"`
	Where   *queryFilter `json:"where"`
	OrderBy []struct {
		Field     fieldPath `json:"field"`
		Direction string    `json:"direction"`
	} `json:"orderBy"`
	Limit int `json:"limit"`
}

type fieldPath struct {
	Path string `json:"fieldPath"`
}

type queryFilter struct {
	Field *struct {
		Field fieldPath      `json:"field"`
		Op    string         `json:"op"`
		Value map[string]any `json:"value"`
	} `json:"fieldFilter"`
	Composite *struct {
		Filters []queryFilter `json:"filters"`
	} `json:"compositeFilter"`
}

// run returns the matching documents' paths.
func (q structuredQuery) run(docs map[string]map[string]any, parent string) []string {
	var found []string
	for path := range docs {
		parts := strings.Split(path, "/")
		above := strings.Join(parts[:len(parts)-2], "/")
		if parts[len(parts)-2] == q.From[0].CollectionID && (q.From[0].AllDescendants || above == strings.Trim(parent, "/")) && q.Where.matches(path, docs[path]) {
			found = append(found, path)
		}
	}
	sort.Strings(found)
	for _, order := range q.OrderBy {
		slices.SortStableFunc(found, func(a, b string) int {
			c := compareValues(fieldOf(a, docs[a], order.Field.Path), fieldOf(b, docs[b], order.Field.Path))
			if order.Direction == "DESCENDING" {
				return -c
			}
			return c
		})
	}
	if q.Limit > 0 && len(found) > q.Limit {
		found = found[:q.Limit]
	}
	return found
}

func (f *queryFilter) matches(path string, fields map[string]any) bool {
	switch {
	case f == nil:
		return true
	case f.Composite != nil:
		return !slices.ContainsFunc(f.Composite.Filters, func(one queryFilter) bool { return !one.matches(path, fields) })
	}
	value := fieldOf(path, fields, f.Field.Field.Path)
	if value == nil {
		return false
	}
	c := compareValues(value, f.Field.Value)
	return map[string]bool{"EQUAL": c == 0, "LESS_THAN": c < 0, "LESS_THAN_OR_EQUAL": c <= 0, "GREATER_THAN": c > 0, "GREATER_THAN_OR_EQUAL": c >= 0}[f.Field.Op]
}

func fieldOf(path string, fields map[string]any, name string) any {
	if name == "__name__" {
		return map[string]any{"referenceValue": documentRoot + "/" + path}
	}
	return fields[name]
}

func compareValues(a, b any) int {
	text := func(v any) string {
		m, _ := v.(map[string]any)
		for _, one := range m {
			return fmt.Sprint(one)
		}
		return ""
	}
	x, err1 := strconv.ParseFloat(text(a), 64)
	y, err2 := strconv.ParseFloat(text(b), 64)
	if err1 == nil && err2 == nil {
		return int(min(1, max(-1, (x-y)*1e9)))
	}
	return strings.Compare(text(a), text(b))
}

// mailbox is a Mailpit: it takes mail over SMTP and keeps it.
type mailbox struct {
	address string
	mu      sync.Mutex
	mail    []string
}

func startMailbox(t *testing.T) *mailbox {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	m := &mailbox{address: listener.Addr().String()}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go m.take(conn)
		}
	}()
	return m
}

func (m *mailbox) take(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	lines := bufio.NewReader(conn)
	say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
	say("220 mailbox")
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return
		}
		switch command := strings.ToUpper(strings.TrimSpace(line)); {
		case command == "DATA":
			say("354 go on")
			var body strings.Builder
			for {
				line, err := lines.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				body.WriteString(strings.TrimPrefix(line, "."))
			}
			m.mu.Lock()
			m.mail = append(m.mail, body.String())
			m.mu.Unlock()
			say("250 kept")
		case command == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// empty returns the mail so far as readable text, every part of it, and forgets it.
func (m *mailbox) empty(t *testing.T) []string {
	t.Helper()
	m.mu.Lock()
	taken := m.mail
	m.mail = nil
	m.mu.Unlock()
	var out []string
	for _, raw := range taken {
		message, err := mail.ReadMessage(strings.NewReader(raw))
		if err != nil {
			t.Fatalf("read the email: %v", err)
		}
		_, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
		if err != nil {
			t.Fatalf("read the email's type: %v", err)
		}
		text := "To: " + message.Header.Get("To") + "\n"
		parts := multipart.NewReader(message.Body, params["boundary"])
		for {
			part, err := parts.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read the email's parts: %v", err)
			}
			body, err := io.ReadAll(quotedprintable.NewReader(part))
			if err != nil {
				t.Fatalf("read an email part: %v", err)
			}
			text += string(body) + "\n"
		}
		out = append(out, text)
	}
	return out
}
