package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/alerts/alertjob"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/timezone"
)

// alertsTimeout bounds the alert check (MEDI-587), which runs right after the emails, inside the digest's own
// 9 minutes.
const alertsTimeout = time.Minute

// alertStep runs the alert check that cmd/alerts runs (ADR-0323). Its failures are logged and change nothing
// else.
type alertStep struct {
	check interface {
		Run(ctx context.Context) (alertcheck.Report, error)
	}
	logger *slog.Logger
}

func (a alertStep) run(ctx context.Context) {
	// The emails are out: a fault here must not end the digest with another exit code.
	defer func() {
		if p := recover(); p != nil {
			a.logger.Error("alerts: the check broke off", "panic", fmt.Sprint(p))
		}
	}()
	report, err := a.check.Run(ctx)
	if err != nil {
		a.logger.Error("alerts: the check stopped early", "error", err)
	}
	a.logger.Info("alerts: checked", "emails", report.Emails, "notifications", report.Notifications,
		"capped", report.Capped, "failed", report.Failed)
}

// openAlerts builds the step over the digest's adapters and its avalanche service, whose cache the check
// shares. It returns nil, with the reason logged, when it can't: the digest runs all the same. A push key it
// can't read turns off only the notifications. It is also nil when MEDI_DIGEST_ALERTS is "off".
func openAlerts(s settings, a adapters, forecast func(lat, lon float64) (*avalanche.AvalancheForecast, error), resendURL string) func(ctx context.Context) {
	if s.alertsOff {
		return nil
	}
	mailer := a.mailer
	var followUps digest.Mailer // nil for Mailpit, which has no cap
	if s.real {
		var err error
		if mailer, followUps, err = alertjob.NewMailers(a.client, s.resendKey, s.from, time.Now, s.logger, resendURL); err != nil {
			s.logger.Error("alerts: the mailer refused its settings; no alert check this run", "error", err)
			return nil
		}
	}
	zones, err := timezone.NewService()
	if err != nil {
		s.logger.Error("alerts: no time zones; no alert check this run", "error", err)
		return nil
	}
	phone, err := alertjob.NewPhone(alertjob.PhoneOptions{Client: a.client, Invites: a.invites, PrivateKey: s.pushKey,
		Portal: s.portal, UserAgent: s.userAgent, Now: time.Now, Logger: s.logger})
	if err != nil {
		s.logger.Error("alerts: phone notifications are off this run", "error", err)
	}
	return alertStep{logger: s.logger, check: alertjob.New(alertjob.Options{Client: a.client, Invites: a.invites,
		Accounts: a.accounts, Avalanche: forecast, Zones: zones,
		Weather: alertjob.NewWeather(s.userAgent, zones, time.Now, s.logger), Places: alertjob.NewPlaces(s.userAgent), Mailer: mailer, FollowUpMailer: followUps,
		Phone: phone, Portal: s.portal,
		Cutoff: s.cutoff, Now: time.Now, Logger: s.logger})}.run
}

// inviteList is what the digest and the alert check need of the invite list.
type inviteList interface {
	digest.Invites
	alertcheck.Invites
}
