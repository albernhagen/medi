// Package firestoretest answers the range queries of firestorerest.Client.Range as Firestore does, so that the
// adapters' tests share one fake of them.
package firestoretest

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// AnswerRange answers a runQuery for a range of document IDs from docs, which holds each document's fields in
// Firestore's JSON shape by its path (collection/ID). It applies the bounds, the order, the limit and the
// selected fields, and answers 400 to any other query.
func AnswerRange(w http.ResponseWriter, r *http.Request, docs map[string]json.RawMessage) {
	var ask struct {
		StructuredQuery struct {
			From  []struct{ CollectionID string }
			Where struct {
				CompositeFilter struct {
					Filters []struct {
						FieldFilter struct {
							Field struct{ FieldPath string }
							Op    string
							Value struct{ ReferenceValue string }
						}
					}
				}
			}
			OrderBy []struct {
				Field     struct{ FieldPath string }
				Direction string
			}
			Limit  int
			Select *struct{ Fields []struct{ FieldPath string } }
		}
	}
	err := json.NewDecoder(r.Body).Decode(&ask)
	q := ask.StructuredQuery
	root, isQuery := strings.CutSuffix(r.URL.Path, ":runQuery")
	root = strings.TrimPrefix(root, "/v1/") + "/"
	filters := q.Where.CompositeFilter.Filters
	if err != nil || !isQuery || len(q.From) != 1 || len(filters) != 2 || len(q.OrderBy) != 1 || q.Limit < 1 ||
		q.OrderBy[0].Field.FieldPath != "__name__" || q.OrderBy[0].Direction != "ASCENDING" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var names []string
	for path := range docs {
		keep := strings.HasPrefix(path, q.From[0].CollectionID+"/")
		for _, f := range filters {
			bound, known := strings.CutPrefix(f.FieldFilter.Value.ReferenceValue, root)
			if !known || f.FieldFilter.Field.FieldPath != "__name__" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch f.FieldFilter.Op {
			case "GREATER_THAN":
				keep = keep && path > bound
			case "GREATER_THAN_OR_EQUAL":
				keep = keep && path >= bound
			case "LESS_THAN_OR_EQUAL":
				keep = keep && path <= bound
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		}
		if keep {
			names = append(names, path)
		}
	}
	slices.Sort(names)
	answers := []map[string]any{{"readTime": "2026-12-30T14:50:00.123456Z"}}
	for _, path := range names[:min(q.Limit, len(names))] {
		document := map[string]any{"name": root + path, "createTime": "2026-12-30T14:50:00.123456Z", "updateTime": "2026-12-30T14:50:00.123456Z"}
		var fields map[string]any
		if err := json.Unmarshal(docs[path], &fields); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if q.Select != nil {
			selected := map[string]any{}
			for _, f := range q.Select.Fields {
				if f.FieldPath != "__name__" {
					pick(fields, selected, strings.Split(strings.ReplaceAll(f.FieldPath, "`", ""), "."))
				}
			}
			fields = selected
		}
		if len(fields) > 0 {
			document["fields"] = fields
		}
		answers = append(answers, map[string]any{"document": document, "readTime": "2026-12-30T14:50:00.123456Z"})
	}
	// Firestore indents its answers, and that is much of their size.
	body, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_, _ = w.Write(body)
}

// pick copies the value at a path of field names from one document's fields to another's.
func pick(from, to map[string]any, path []string) {
	value, ok := from[path[0]]
	if !ok {
		return
	}
	if len(path) == 1 {
		to[path[0]] = value
		return
	}
	inner := func(v any) (map[string]any, bool) {
		m, _ := v.(map[string]any)
		m, _ = m["mapValue"].(map[string]any)
		fields, ok := m["fields"].(map[string]any)
		return fields, ok
	}
	source, ok := inner(value)
	if !ok {
		return
	}
	target, ok := inner(to[path[0]])
	if !ok {
		target = map[string]any{}
		to[path[0]] = map[string]any{"mapValue": map[string]any{"fields": target}}
	}
	pick(source, target, path[1:])
}
