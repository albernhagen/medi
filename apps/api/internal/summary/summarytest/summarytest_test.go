package summarytest

import (
	"context"
	"errors"
	"testing"

	"medi/internal/summary"
)

func TestFakeReturnsItsResultAndRecordsRequests(t *testing.T) {
	f := &Fake{Result: summary.Result{Text: "Fresh snow up high.", InputTokens: 10, OutputTokens: 5}}
	got, err := f.Summarize(context.Background(), summary.Request{System: "s", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if got != f.Result {
		t.Errorf("Result = %+v, want %+v", got, f.Result)
	}
	reqs := f.Requests()
	if len(reqs) != 1 || reqs[0].Prompt != "p" || reqs[0].System != "s" {
		t.Errorf("Requests = %+v", reqs)
	}
}

func TestFakeReturnsItsError(t *testing.T) {
	f := &Fake{Err: summary.ErrNotConfigured}
	if _, err := f.Summarize(context.Background(), summary.Request{}); !errors.Is(err, summary.ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}
