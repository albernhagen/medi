package firestoreavalanches

import (
	"encoding/json"
	"errors"
	"fmt"

	"medi/internal/firestorerest"
)

// value is one Firestore value in its REST shape. A record is written and read through its JSON form,
// so only JSON's kinds occur: a time is text, and every number is a double.
type value struct {
	String  *string  `json:"stringValue,omitempty"`
	Double  *float64 `json:"doubleValue,omitempty"`
	Boolean *bool    `json:"booleanValue,omitempty"`
	Array   *struct {
		Values []value `json:"values,omitempty"`
	} `json:"arrayValue,omitempty"`
	Map *struct {
		Fields map[string]value `json:"fields,omitempty"`
	} `json:"mapValue,omitempty"`
}

// update is the write that replaces a whole document with a record.
func update(name string, record any) (firestorerest.Write, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("firestoreavalanches: %w", err)
	}
	var plain map[string]any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return nil, fmt.Errorf("firestoreavalanches: %w", err)
	}
	fields, err := toFields(plain)
	if err != nil {
		return nil, err
	}
	return firestorerest.Write{"update": map[string]any{"name": name, "fields": fields}}, nil
}

func toFields(in map[string]any) (map[string]value, error) {
	out := make(map[string]value, len(in))
	for name, v := range in {
		var err error
		if out[name], err = toValue(v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func toValue(in any) (value, error) {
	var out value
	switch v := in.(type) {
	case string:
		out.String = &v
	case float64:
		out.Double = &v
	case bool:
		out.Boolean = &v
	case []any:
		out.Array = &struct {
			Values []value `json:"values,omitempty"`
		}{}
		for _, item := range v {
			one, err := toValue(item)
			if err != nil {
				return value{}, err
			}
			out.Array.Values = append(out.Array.Values, one)
		}
	case map[string]any:
		fields, err := toFields(v)
		if err != nil {
			return value{}, err
		}
		out.Map = &struct {
			Fields map[string]value `json:"fields,omitempty"`
		}{fields}
	default:
		return value{}, fmt.Errorf("firestoreavalanches: a record can't hold a %T", in)
	}
	return out, nil
}

func (v value) plain() any {
	switch {
	case v.String != nil:
		return *v.String
	case v.Double != nil:
		return *v.Double
	case v.Boolean != nil:
		return *v.Boolean
	case v.Array != nil:
		out := make([]any, 0, len(v.Array.Values))
		for _, item := range v.Array.Values {
			out = append(out, item.plain())
		}
		return out
	case v.Map != nil:
		return plainFields(v.Map.Fields)
	default:
		return nil
	}
}

func plainFields(in map[string]value) map[string]any {
	out := make(map[string]any, len(in))
	for name, v := range in {
		out[name] = v.plain()
	}
	return out
}

// decode reads a document back into the record it was written from.
func decode[T any](doc document) (T, error) {
	var out T
	raw, err := json.Marshal(plainFields(doc.Fields))
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil {
		var none T
		return none, errors.New("firestore avalanche document could not be read")
	}
	return out, nil
}
