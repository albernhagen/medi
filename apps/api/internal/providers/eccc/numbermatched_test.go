package eccc

import (
	"encoding/json"
	"fmt"
	"testing"
)

// checkMatched is the live tests' check that numberMatched still counts the features. complete can only tell
// that an answer was cut short from that number, and a renamed or dropped one reads as 0, which passes.
func checkMatched(p pageInfo, got int) error {
	if p.NumberMatched < got {
		return fmt.Errorf("numberMatched is %d for %d features, so a cut answer would go unnoticed", p.NumberMatched, got)
	}
	return nil
}

func TestCheckMatched(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantErr    bool
	}{
		{"counted", `{"numberMatched":1,"features":[{"id":"a"}]}`, false},
		{"no features", `{"numberMatched":0,"features":[]}`, false},
		{"field dropped", `{"features":[{"id":"a"}]}`, true},
		{"field renamed", `{"totalMatched":1,"features":[{"id":"a"}]}`, true},
	} {
		var resp AlertResponse
		if err := json.Unmarshal([]byte(tc.body), &resp); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if err := checkMatched(resp.pageInfo, len(resp.Features)); (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, want an error: %v", tc.name, err, tc.wantErr)
		}
	}
}
