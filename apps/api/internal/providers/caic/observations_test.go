package caic

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestGetObservations_SendsTheUserAgentPageAndSize(t *testing.T) {
	var gotUA, gotPath string
	c := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotPath = r.UserAgent(), r.URL.RequestURI()
		_, _ = w.Write([]byte(`[{"id":7,"observed_at":"2026-12-24T19:00:00Z","latitude":39.5,"longitude":"-106","observation_report":{"status":"approved"}},
			{"id":"b","is_incident":"odd"},{"id":"c","comments":null,"observation_report":null}]`))
	})
	got, err := c.GetObservations(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if gotUA != "medi-test (+https://example.org/contact)" || gotPath != "/api/v2/avalanche_observations?page=3&per=100" {
		t.Errorf("request: ua %q path %q", gotUA, gotPath)
	}
	if len(got.Items) != 2 || got.Skipped != 1 || got.Items[0].ID != "7" || got.Items[0].Latitude != "39.5" || got.Items[0].Longitude != "-106" ||
		got.Items[0].Report.Status != "approved" || got.Items[1].Report != nil {
		t.Errorf("page = %+v", got)
	}
}

func TestGetObservations_GivenARefusalOrAnOddAnswer_ThenAnError(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	var status *StatusError
	if _, err := c.GetObservations(context.Background(), 1); !errors.As(err, &status) || status.StatusCode != http.StatusForbidden {
		t.Errorf("403: %v", err)
	}
	for _, body := range []string{"<html>", "null", `{"error":"x"}`, "[" + strings.Repeat(" ", maxObservationsBytes) + "]"} {
		c := testServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		if _, err := c.GetObservations(context.Background(), 1); err == nil {
			t.Errorf("%.20s: want an error", body)
		}
	}
}
