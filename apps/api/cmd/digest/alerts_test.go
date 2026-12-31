package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"medi/internal/alerts/alertcheck"
	"medi/internal/avalanche"
	"medi/internal/digest"
)

type checkFunc func(ctx context.Context) (alertcheck.Report, error)

func (f checkFunc) Run(ctx context.Context) (alertcheck.Report, error) { return f(ctx) }

func TestAlertStep_GivenTheCheckFails_ThenTheDigestsReportAndExitCodeAreTheSame(t *testing.T) {
	for name, check := range map[string]checkFunc{
		"works":      func(context.Context) (alertcheck.Report, error) { return alertcheck.Report{Emails: 1}, nil },
		"sends fail": func(context.Context) (alertcheck.Report, error) { return alertcheck.Report{Failed: 3}, nil },
		"can't start": func(context.Context) (alertcheck.Report, error) {
			return alertcheck.Report{}, errors.New("no invite list")
		},
		"breaks off":   func(context.Context) (alertcheck.Report, error) { panic("nil map") },
		"out of time":  func(context.Context) (alertcheck.Report, error) { return alertcheck.Report{}, context.DeadlineExceeded },
		"not switched": nil,
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			var stdout, log bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&log, nil))
			code := run([]string{"-project", "demo-medi"}, localEnv, &stdout, io.Discard, func(settings) (runner, error) {
				n := nightly{digest: stubRunner{report: digest.Report{Invited: 2, Sent: 2}, ran: &ran}, logger: logger,
					water: func(context.Context) { ran = append(ran, "water") },
					record: func(_ context.Context, worked bool) {
						if !worked {
							t.Error("the run is recorded as failed")
						}
					}}
				if check != nil {
					step := alertStep{check: check, logger: logger}
					n.alerts = func(ctx context.Context) {
						if _, ok := ctx.Deadline(); !ok {
							t.Error("the step has no time limit")
						}
						ran = append(ran, "alerts")
						step.run(ctx)
					}
				}
				return n, nil
			})
			want := "digest alerts water"
			if check == nil {
				want = "digest water"
			}
			if code != 0 || !strings.Contains(stdout.String(), "Sent 2 of 2 invited") || strings.Join(ran, " ") != want {
				t.Errorf("code %d, stdout %q, ran %v, want %s", code, stdout.String(), ran, want)
			}
		})
	}
}

func TestOpenAlerts_GivenAnotherJobRunsTheCheck_ThenTheDigestHasNoSuchStep(t *testing.T) {
	// Nothing to build the check from: any use of it would crash.
	if openAlerts(settings{alertsOff: true}, adapters{}, nil, "") != nil {
		t.Error("the digest still runs the alert check")
	}
}

func TestOpenAlerts_GivenAPushKeyItCantRead_ThenTheCheckStillRunsWithoutIt(t *testing.T) {
	_, e := startFakeGoogle(t)
	var log bytes.Buffer
	s := settings{project: "medi-prod", real: true, from: "Medi <digest@medi.example>", resendKey: "re_secret_key", pushKey: "not-a-key",
		portal: "https://medi.example", userAgent: testUserAgent, logger: slog.New(slog.NewTextHandler(&log, nil))}
	a, err := connect(s, e)
	if err != nil {
		t.Fatal(err)
	}
	forecast := func(float64, float64) (*avalanche.AvalancheForecast, error) { return nil, avalanche.ErrNoZone }
	step := openAlerts(s, a, forecast, e.resend)
	if step == nil || !strings.Contains(log.String(), "MEDI_PUSH_PRIVATEKEY") || strings.Contains(log.String(), "not-a-key") {
		t.Fatalf("step %v, log %s", step != nil, log.String())
	}
	step(context.Background())
	if !strings.Contains(log.String(), "alerts: checked") || !strings.Contains(log.String(), "failed=0") {
		t.Errorf("log %s", log.String())
	}
	s.from = "nobody"
	if openAlerts(s, a, forecast, e.resend) != nil {
		t.Error("a bad sender gave a step")
	}
}
