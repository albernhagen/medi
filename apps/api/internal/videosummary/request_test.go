package videosummary

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The schema, the names used for a cut-off answer and the fields parse reads are written apart, and must agree.
func TestAnswerSchema_HoldsTheFieldsThatAreRead(t *testing.T) {
	type object struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Additional *bool                      `json:"additionalProperties"`
	}
	check := func(name string, raw json.RawMessage, fields []string) object {
		t.Helper()
		var o object
		if err := json.Unmarshal(raw, &o); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(o.Required, fields) || !slices.Equal(slices.Sorted(maps.Keys(o.Properties)), slices.Sorted(slices.Values(fields))) || o.Additional == nil || *o.Additional {
			t.Errorf("%s: required %v, properties %v, want %v and nothing else", name, o.Required, slices.Sorted(maps.Keys(o.Properties)), fields)
		}
		return o
	}
	req, err := NewRequest(transcript(), ouray)
	if err != nil {
		t.Fatal(err)
	}
	answer := check("answer", req.Schema, append([]string{"covered"}, textFields...))
	var storms struct {
		Items json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(answer.Properties["storms"], &storms); err != nil {
		t.Fatal(err)
	}
	check("storm", storms.Items, []string{"when", "what"})
	var example map[string]json.RawMessage
	if err := json.Unmarshal([]byte(exampleAnswer), &example); err != nil {
		t.Fatal(err)
	}
	for field := range example {
		if answer.Properties[field] == nil {
			t.Errorf("the prompt's example has %q, and the schema doesn't", field)
		}
	}
	if len(example) != len(answer.Properties) {
		t.Errorf("the example has %d fields, the schema %d", len(example), len(answer.Properties))
	}
}

// Half of the limit must hold an answer with every field at its word limit, so the other half is left for thinking.
func TestNewRequest_LeavesRoomForEveryFieldAtItsLimit(t *testing.T) {
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("Silverton ", n)) }
	storm := Storm{When: words(maxWhenWords), What: words(maxStormWords)}
	full, err := json.Marshal(map[string]any{"covered": true, "takeaway": words(maxTakeawayWords), "storms": slices.Repeat([]Storm{storm}, maxStorms),
		"amounts": words(maxAmountsWords), "dependsOn": words(maxDependsOnWords), "changed": words(maxChangedWords),
		"windAndTemperature": words(maxWindWords), "restOfState": words(maxRestWords)})
	if err != nil {
		t.Fatal(err)
	}
	req, err := NewRequest(transcript(), ouray)
	// English is about 4 characters a token; 2 is far on the safe side for numbers, quotation marks and JSON.
	if tokens := len(full) / 2; err != nil || tokens > req.MaxTokens/2 {
		t.Errorf("a full answer is up to %d tokens, over half of the limit of %d (%v)", tokens, req.MaxTokens, err)
	}
}
