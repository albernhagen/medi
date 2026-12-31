// Package alertjob wires the alert check (internal/alerts/alertcheck, MEDI-587, ADR-0323) to Firestore,
// Resend and the push servers, for the two commands that run it: cmd/alerts, and cmd/digest after its emails.
//
// Nothing here can call Open-Meteo or Claude: the snow is worked out from answers already saved in Firestore,
// and no client of theirs is built.
package alertjob

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/alerts/firestorealerts"
	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/digest/firestoresends"
	"medi/internal/digest/resendmail"
	"medi/internal/firestorerest"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/push"
	"medi/internal/push/firestoredevices"
	"medi/internal/push/webpush"
	"medi/internal/weather"
)

// maxAnswerAge is the oldest saved forecast the check takes snow from, as old as the pages show.
const maxAnswerAge = 12 * time.Hour

// Options is what the commands give the check.
type Options struct {
	Client   *firestorerest.Client
	Invites  alertcheck.Invites
	Accounts digest.Accounts
	// Avalanche is the avalanche service's GetForecast.
	Avalanche func(latitude, longitude float64) (*avalanche.AvalancheForecast, error)
	// Warnings is NewWarnings's answer; nil sends no weather warning.
	Warnings alertcheck.Warnings
	Zones    alertcheck.Zones
	Mailer   digest.Mailer
	// Phone is NewPhone's answer; nil leaves notifications off.
	Phone  alertcheck.Phone
	Portal string
	Cutoff time.Duration
	Now    func() time.Time
	Logger *slog.Logger
}

// New builds the check.
func New(o Options) *alertcheck.Service {
	return alertcheck.NewService(alertcheck.Options{
		Invites:   o.Invites,
		Accounts:  o.Accounts,
		Areas:     savedAreas{firestoreareas.New(o.Client)},
		Avalanche: o.Avalanche,
		Zones:     o.Zones,
		Sent:      firestorealerts.New(o.Client, o.Now),
		Mailer:    o.Mailer,
		Phone:     o.Phone,
		Warnings:  o.Warnings,
		Snow:      savedSnow{answers: firestoreanswers.New(o.Client), now: o.Now},
		Portal:    o.Portal,
		Cutoff:    o.Cutoff,
		Now:       o.Now,
		Logger:    o.Logger,
	})
}

// NewMailer sends the alert emails through Resend: at most alertcheck.MaxEmailsPerDay a UTC day, inside the
// 50 that every email shares. url is empty outside tests.
func NewMailer(client *firestorerest.Client, apiKey, from string, now func() time.Time, logger *slog.Logger, url string) (digest.Mailer, error) {
	return resendmail.New(resendmail.Options{APIKey: apiKey, From: from, Now: now, Logger: logger, Key: resendmail.AlertKey, URL: url,
		Counter: digest.CappedCounter(firestoresends.NewIn(client, firestorealerts.EmailsCollection), alertcheck.MaxEmailsPerDay, firestoresends.New(client))})
}

// PhoneOptions is what notifications need.
type PhoneOptions struct {
	Client  *firestorerest.Client
	Invites push.InviteList
	// PrivateKey is MEDI_PUSH_PRIVATEKEY. Never log it.
	PrivateKey string
	// Portal is Medi's https address, which push servers get as Medi's contact.
	Portal    string
	UserAgent string
	Now       func() time.Time
	Logger    *slog.Logger
	// Transport is nil outside tests.
	Transport http.RoundTripper
}

// NewPhone sets up notifications, or returns nil with no error when there is no key. A key it can't use is
// an error that names the setting, never its value.
func NewPhone(o PhoneOptions) (alertcheck.Phone, error) {
	if strings.TrimSpace(o.PrivateKey) == "" {
		o.Logger.Warn("alerts: MEDI_PUSH_PRIVATEKEY is not set; no phone notifications")
		return nil, nil
	}
	key, err := webpush.ParseKey(o.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("MEDI_PUSH_PRIVATEKEY: %w", err)
	}
	pusher, err := webpush.New(webpush.Options{Key: key, Contact: o.Portal, UserAgent: o.UserAgent, Now: o.Now, Transport: o.Transport})
	if err != nil {
		return nil, fmt.Errorf("MEDI_PUSH_PRIVATEKEY is set, so MEDI_PUBLIC_URL must be the site's https address: %w", err)
	}
	return push.NewService(push.Options{Store: firestoredevices.New(o.Client), Pusher: pusher, Invites: o.Invites,
		PublicURL: o.Portal, Now: o.Now, Logger: o.Logger}), nil
}

// savedAreas adapts the saved areas store to alertcheck.Areas, oldest first as the site shows them.
type savedAreas struct{ store *firestoreareas.Store }

func (s savedAreas) List(ctx context.Context, userID string) ([]alertcheck.Area, error) {
	list, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(list, func(a, b areas.Area) int { return a.CreatedAt.Compare(b.CreatedAt) })
	out := make([]alertcheck.Area, len(list))
	for i, a := range list {
		a = areas.WithOwnElevation(a)
		out[i] = alertcheck.Area{ID: a.ID, Name: a.Name, Latitude: a.Latitude, Longitude: a.Longitude,
			DefaultElevationFeet: a.DefaultElevationFeet, Choices: a.Alerts.Choices()}
	}
	return out, nil
}

// savedSnow adapts the saved Open-Meteo answers to alertcheck.Snow. The daily email's run saved one for each
// point it showed and for each area with the snow alert on.
type savedSnow struct {
	answers *firestoreanswers.Store
	now     func() time.Time
}

// Next24h is the snow the Areas page's glance and the daily email's table show, at the area's default elevation.
func (s savedSnow) Next24h(ctx context.Context, a alertcheck.Area) (*alertcheck.SnowRange, error) {
	point, since := openmeteo.RoundPoint(a.Latitude, a.Longitude), s.now().Add(-maxAnswerAge)
	answer, err := s.answers.LatestForecast(ctx, point, since)
	if err != nil || answer == nil {
		return nil, err
	}
	forecast, err := openmeteo.DecodeForecast(*answer)
	if err != nil {
		return nil, err
	}
	// The air aloft sets the snow ratio (ADR-0278). Without it the page works the snow out from the surface too.
	upper, err := s.answers.Get(ctx, point.UpperAirKey(forecast))
	if err != nil {
		return nil, err
	}
	if upper != nil && upper.FetchedAt.After(since) {
		if forecast.UpperAir, err = openmeteo.DecodeUpperAir(*upper); err != nil {
			return nil, err
		}
	}
	var feet []float64
	if a.DefaultElevationFeet != nil {
		feet = append(feet, *a.DefaultElevationFeet)
	}
	today, err := weather.TodayFromAnswer(forecast, s.now(), feet...)
	if err != nil {
		return nil, err
	}
	if len(feet) > 0 {
		if at := today.AtElevation(feet[0]); at != nil {
			today = at
		}
	}
	if today.Next24h == nil {
		return nil, errors.New("the saved forecast does not cover the next 24 hours")
	}
	snow := today.Next24h
	return &alertcheck.SnowRange{LowIn: snow.LikelyLow, HighIn: snow.LikelyHigh,
		LowestIn: snow.Low, MiddleIn: snow.Median, HighestIn: snow.High, Models: snow.Models}, nil
}
