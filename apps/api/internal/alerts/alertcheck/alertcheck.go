// Package alertcheck decides who to tell about avalanche danger, a new avalanche forecast, an avalanche
// warning, a lot of snow or a weather warning, and sends it by email and phone, with the phone's morning summary
// (MEDI-587, ADR-0323; snow and weather warnings: MEDI-589, ADR-0335). The rules are pure functions (rules.go,
// weather.go) over what was read about an area, the person's choices and the clock.
//
// Run is one check. It walks the invite list, so someone no longer invited is never visited, and asks the
// list again before every send. Each thing told has a claim, made before the send and given back when the
// send fails, so two checks at once tell it once (as ADR-0090 does for the daily email). Between 21:00 and
// 06:00 in an area's time zone nothing is claimed or sent about it; what still holds at 06:00 goes then.
//
// The package owns its ports. It never asks Open-Meteo or Claude: snow comes from the Snow port, which reads
// saved forecasts only.
package alertcheck

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"medi/internal/alerts"
	"medi/internal/auth"
	"medi/internal/avalanche"
	"medi/internal/digest"
	"medi/internal/push"
)

const (
	// MaxEmailsPerDay is how many alert emails go out in a UTC day, of the 50 Medi may send. The rest are left
	// for the daily email.
	MaxEmailsPerDay = 20
	// sendTimeout bounds one email or one person's devices, also when the run ends meanwhile.
	sendTimeout = 20 * time.Second
	// alertTTL is how long a push server keeps an alert for a phone that is offline; summaryTTL is the
	// morning summary's.
	alertTTL   = 6 * time.Hour
	summaryTTL = 4 * time.Hour
	// morningEnds is the hour in digest.Zone from which no morning summary goes out.
	morningEnds = 12
	// maxWarningTime is how long one check may wait for the weather services in reads that fail or take slowRead
	// or longer. One request can take 30 seconds and the digest gives the check 2 minutes: a service that hangs
	// must not hold back avalanche alerts. Quick answers don't count, or the last areas of a long list would go
	// without warnings at every check.
	maxWarningTime = 20 * time.Second
	slowRead       = time.Second
)

var errWarningsSlow = errors.New("the weather services took too long; not asking them again in this check")

// Area is one saved area with its alert choices.
type Area struct {
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	// DefaultElevationFeet is the elevation the person picked for the area's weather; nil is the place's own.
	DefaultElevationFeet *float64
	Choices              alerts.Choices
}

// Areas lists one account's saved areas, in the order they are shown.
type Areas interface {
	List(ctx context.Context, userID string) ([]Area, error)
}

// Invites is the invite list.
type Invites interface {
	// List returns every invited email, normalised.
	List(ctx context.Context) ([]string, error)
	// Find reports whether the email is invited now.
	Find(ctx context.Context, email string) (auth.Invite, bool, error)
}

// Zones names a point's IANA time zone.
type Zones interface {
	GetTimezone(latitude, longitude float64) (string, error)
}

// SnowRange is a period's snow across the models, in inches.
type SnowRange struct {
	// LowIn and HighIn are the likely range, which the morning summary shows.
	LowIn, HighIn float64
	// LowestIn, MiddleIn and HighestIn are the lowest, the middle and the highest model, for the snow alert.
	LowestIn, MiddleIn, HighestIn float64
	// Models is how many models cover the period.
	Models int
}

// Snow reads the snow of the next 24 hours at an area from a forecast that is already saved, or nil when none
// is under 12 hours old. It must never call Open-Meteo.
type Snow interface {
	Next24h(ctx context.Context, area Area) (*SnowRange, error)
}

// Warnings lists the weather service's warnings in force at a point, those that start later included. Avalanche
// warnings and anything less than a warning are left out. A point no weather service covers has none.
type Warnings interface {
	Warnings(latitude, longitude float64) ([]WeatherWarning, error)
}

// Phone sends notifications to a person's devices; *push.Service is it. Its errors are push's.
type Phone interface {
	HasDevices(ctx context.Context, userID string) (bool, error)
	Notify(ctx context.Context, user auth.User, message push.Message) error
}

// Route is how an alert goes out.
type Route string

const (
	ByEmail Route = "email"
	ByPhone Route = "phone"
)

// Key names one claim. Area is empty for the morning summary, which covers all of an account's areas.
type Key struct {
	// Person is the email address. A store must keep only a hash of it.
	Person string
	// UserID is the account the area or the devices belong to.
	UserID string
	Area   string
	Alert  alerts.Type
	Route  Route
	Event  string
}

// SentLog keeps one record for each claim.
type SentLog interface {
	// Sent reports whether the record exists.
	Sent(ctx context.Context, key Key) (bool, error)
	// Inches is what a snow alert's Claim was given, and whether its record exists.
	Inches(ctx context.Context, key Key) (inches float64, sent bool, err error)
	// Claim creates the record, atomically. It returns false, with no error, when the record exists. inches is
	// the snow a snow alert tells of, kept in the record; 0 for every other alert.
	Claim(ctx context.Context, key Key, inches float64) (bool, error)
	// Release deletes the record. Releasing a missing one is not an error.
	Release(ctx context.Context, key Key) error
}

// Options configures a Service. Every field is required but Phone, Snow and Warnings.
type Options struct {
	Invites  Invites
	Accounts digest.Accounts
	Areas    Areas
	// Avalanche is the avalanche service's GetForecast: its cache reads each zone once.
	Avalanche func(latitude, longitude float64) (*avalanche.AvalancheForecast, error)
	Zones     Zones
	Sent      SentLog
	// Mailer sends the alert emails. It returns digest.ErrDailyLimit once the day's are used up.
	Mailer digest.Mailer
	// Phone is nil when notifications are off: email alerts still go.
	Phone Phone
	// Snow is nil to leave the snow out of the morning summary and to send no snow alert.
	Snow Snow
	// Warnings is nil to send no weather warning.
	Warnings Warnings
	// Portal is Medi's own address, which every message links to.
	Portal string
	// Cutoff is the digest's: the time of day in America/Denver from which the morning summary no longer waits
	// for an avalanche forecast. 0 means digest.DefaultCutoff.
	Cutoff time.Duration
	Now    func() time.Time
	Logger *slog.Logger
}

// Report says what one check did.
type Report struct {
	// Emails and Notifications count what was sent. A notification to several devices counts once.
	Emails        int
	Notifications int
	// Capped is how many messages a daily cap stopped. A later check tries them again while they hold.
	Capped int
	// Failed is how many reads, claims or sends failed.
	Failed int
}

// Service runs the check.
type Service struct{ opts Options }

// NewService returns a Service.
func NewService(opts Options) *Service {
	opts.Portal = strings.TrimRight(opts.Portal, "/")
	if opts.Cutoff <= 0 {
		opts.Cutoff = digest.DefaultCutoff
	}
	return &Service{opts: opts}
}

// Run checks every invited person's areas once. A failure for one person or area is logged and counted, and
// the check goes on. The error is non-nil when it could not start or ctx ended first.
func (s *Service) Run(ctx context.Context) (Report, error) {
	emails, err := s.opts.Invites.List(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read the invite list: %w", err)
	}
	if len(emails) > digest.MaxRecipients {
		return Report{}, digest.ErrTooManyRecipients
	}
	r := &run{Options: s.opts, looks: map[[2]float64]look{}, snows: map[snowPlace]snowLook{}, warned: map[[2]float64]warningsLook{}}
	seen := map[string]bool{}
	for _, email := range emails {
		if email == "" || seen[email] {
			continue
		}
		seen[email] = true
		if err := ctx.Err(); err != nil {
			return r.report, err
		}
		r.person(ctx, email)
	}
	return r.report, ctx.Err()
}

// run is one check's state.
type run struct {
	Options
	report Report
	looks  map[[2]float64]look
	snows  map[snowPlace]snowLook
	warned map[[2]float64]warningsLook
	// warningTime is how long the weather services' failed and slow reads have taken so far.
	warningTime time.Duration
}

// look is what one point gave, kept for the check so that a failing source is asked once.
type look struct {
	forecast *avalanche.AvalancheForecast
	err      error
}

// snowPlace is what an area's snow depends on.
type snowPlace struct {
	latitude, longitude float64
	ownElevation        bool // the place's own; feet is then 0
	feet                float64
}

type snowLook struct {
	snow *SnowRange
	err  error
}

type warningsLook struct {
	list []WeatherWarning
	err  error
}

// account is one sign-in account with its areas.
type account struct {
	user  auth.User
	areas []Area
	// hasDevices is what Phone.HasDevices answered, nil until it was asked.
	hasDevices *bool
}

func (r *run) fail(msg string, args ...any) {
	r.report.Failed++
	r.Logger.Error("alerts: "+msg, args...)
}

func (r *run) person(ctx context.Context, email string) {
	who := slog.String("recipient", digest.RecipientID(email))
	ids, err := r.Accounts.UserIDs(ctx, email)
	if err != nil {
		r.fail("could not look up an account; skipping the person", who, "error", err)
		return
	}
	var mail []message // one part an area, sent as one email
	for _, id := range ids {
		list, err := r.Areas.List(ctx, id)
		if err != nil {
			r.fail("could not read the saved areas; skipping the account", who, "error", err)
			continue
		}
		acc := &account{user: auth.User{UID: id, Email: email}, areas: list}
		for _, a := range list {
			if ctx.Err() != nil {
				return
			}
			if m, ok := r.area(ctx, acc, a, who); ok {
				mail = append(mail, m)
			}
		}
		r.morning(ctx, acc, who)
	}
	r.email(ctx, email, mail, who)
}

// message is what there is to tell about one area by one route.
type message struct {
	area   Area
	center string
	events []Event
	// keys are the claims, one for each event. Once claimed, a warning's Seen may add one more.
	keys []Key
}

// area sends the area's notification and returns what the person's email has to say of the area.
func (r *run) area(ctx context.Context, acc *account, a Area, who slog.Attr) (message, bool) {
	wants := func(types ...alerts.Type) bool {
		return slices.ContainsFunc(types, func(t alerts.Type) bool { return a.Choices[t].Email || a.Choices[t].Phone })
	}
	ofAvalanches := wants(alerts.Danger, alerts.AvalancheWarning, alerts.NewForecast)
	if !ofAvalanches && !wants(alerts.Snow, alerts.WeatherWarning) {
		return message{}, false
	}
	now := r.Now()
	zone, err := r.zone(a)
	if err != nil {
		r.fail("could not tell an area's time zone; skipping it", who, "error", err)
		return message{}, false
	}
	if Quiet(now, zone) {
		return message{}, false
	}
	// A source that fails takes only its own alerts with it.
	var due []Event
	center := ""
	if ofAvalanches {
		l := r.look(a)
		switch {
		case l.err == nil:
			due, center = Due(a.Choices, l.forecast, now, zone), l.forecast.Center.Name
		case !errors.Is(l.err, avalanche.ErrNoZone) && !errors.Is(l.err, avalanche.ErrNoForecast):
			r.fail("could not read an avalanche forecast; no avalanche alert for the area", who, "error", l.err)
		}
	}
	if r.Snow != nil && wants(alerts.Snow) {
		snow, err := r.snowAt(ctx, a)
		if err != nil {
			r.fail("could not read an area's saved forecast; no snow alert for it", who, "error", err)
		}
		due = append(due, DueSnow(a.Choices, snow, now, zone)...)
	}
	if r.Warnings != nil && wants(alerts.WeatherWarning) {
		list, err := r.warnings(a)
		if err != nil {
			r.fail("could not read the weather warnings; no weather warning for the area", who, "error", err)
		}
		due = append(due, DueWeatherWarnings(a.Choices, list, now, zone)...)
	}
	byRoute := func(route Route, on func(alerts.Choice) bool) message {
		m := message{area: a, center: center}
		for _, e := range due {
			if on(a.Choices[e.Type]) {
				m.events = append(m.events, e)
				m.keys = append(m.keys, Key{Person: acc.user.Email, UserID: acc.user.UID, Area: a.ID, Alert: e.Type, Route: route, Event: e.ID})
			}
		}
		return m
	}
	if m := byRoute(ByPhone, func(c alerts.Choice) bool { return c.Phone }); len(m.events) > 0 && r.devices(ctx, acc, who) {
		if m = r.claim(ctx, m, who); len(m.events) > 0 {
			text := r.alertsOf(m)
			r.notify(ctx, acc, push.Message{Title: text.Name, Body: text.phoneText(), Navigate: text.URL, TTL: alertTTL, Urgency: push.UrgencyHigh}, m.keys, who)
		}
	}
	m := byRoute(ByEmail, func(c alerts.Choice) bool { return c.Email })
	return m, len(m.events) > 0
}

func (r *run) alertsOf(m message) areaAlerts {
	return newAreaAlerts(m.area.Name, m.center, digest.AreaURL(r.Portal, m.area.Latitude, m.area.Longitude), m.events)
}

func (r *run) zone(a Area) (*time.Location, error) {
	name, err := r.Zones.GetTimezone(a.Latitude, a.Longitude)
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(name)
}

// look reads the area's avalanche forecast, once a check for each point.
func (r *run) look(a Area) look {
	key := [2]float64{a.Latitude, a.Longitude}
	l, ok := r.looks[key]
	if !ok {
		l.forecast, l.err = r.Avalanche(a.Latitude, a.Longitude)
		if l.err == nil && l.forecast == nil {
			l.err = errors.New("the avalanche service gave no answer")
		}
		r.looks[key] = l
	}
	return l
}

// snowAt reads the area's saved snow, once a check for each point and elevation.
func (r *run) snowAt(ctx context.Context, a Area) (*SnowRange, error) {
	key := snowPlace{latitude: a.Latitude, longitude: a.Longitude, ownElevation: a.DefaultElevationFeet == nil}
	if a.DefaultElevationFeet != nil {
		key.feet = *a.DefaultElevationFeet
	}
	l, ok := r.snows[key]
	if !ok {
		l.snow, l.err = r.Snow.Next24h(ctx, a)
		r.snows[key] = l
	}
	return l.snow, l.err
}

// warnings reads the area's weather warnings, once a check for each point.
func (r *run) warnings(a Area) ([]WeatherWarning, error) {
	key := [2]float64{a.Latitude, a.Longitude}
	l, ok := r.warned[key]
	if !ok {
		if r.warningTime >= maxWarningTime {
			return nil, errWarningsSlow
		}
		start := r.Now()
		l.list, l.err = r.Warnings.Warnings(a.Latitude, a.Longitude)
		if took := r.Now().Sub(start); l.err != nil || took >= slowRead {
			r.warningTime += took
		}
		r.warned[key] = l
	}
	return l.list, l.err
}

// devices reports whether the account has a phone to send to. Without one nothing is claimed, so a phone
// turned on later still gets what holds then.
func (r *run) devices(ctx context.Context, acc *account, who slog.Attr) bool {
	if r.Phone == nil {
		return false
	}
	if acc.hasDevices == nil {
		has, err := r.Phone.HasDevices(ctx, acc.user.UID)
		if err != nil {
			r.fail("could not read a person's devices; no notification for them", who, "error", err)
		}
		acc.hasDevices = &has
	}
	return *acc.hasDevices
}

// claim keeps the events this check won: neither told before nor old news. One whose record can't be read or
// made is left out, since sending it could tell it twice.
func (r *run) claim(ctx context.Context, m message, who slog.Attr) message {
	won := message{area: m.area, center: m.center}
	for i, e := range m.events {
		key := m.keys[i]
		told, err := r.toldBy(ctx, key, e.ToldBy)
		if err == nil && e.Inches > 0 {
			key.Event, told, err = r.grown(ctx, key, e.Inches)
		}
		if err != nil {
			r.fail("could not read an alert's record; not sending it", who, "alert", key.Alert, "route", key.Route, "error", err)
			continue
		}
		ok := false
		if !told {
			if ok, err = r.Sent.Claim(ctx, key, e.Inches); err != nil {
				r.fail("could not claim an alert; not sending it", who, "alert", key.Alert, "route", key.Route, "error", err)
				continue
			}
		}
		if ok {
			won.events, won.keys = append(won.events, e), append(won.keys, key)
		}
		if e.Seen == "" || e.Seen == key.Event && !told {
			continue
		}
		// Recorded for a warning told before too, so that the record is never older than a day while it holds.
		// Only a send of this check that fails gives it back.
		key.Event = e.Seen
		seen, err := r.Sent.Claim(ctx, key, 0)
		if err != nil {
			r.fail("could not record that a warning holds; it may be told twice", who, "route", key.Route, "error", err)
		}
		if ok && seen {
			won.keys = append(won.keys, key)
		}
	}
	return won
}

// toldBy reports whether any of the events in ids was told.
func (r *run) toldBy(ctx context.Context, key Key, ids []string) (bool, error) {
	for _, id := range ids {
		key.Event = id
		if sent, err := r.Sent.Sent(ctx, key); err != nil || sent {
			return sent, err
		}
	}
	return false, nil
}

// grown names the next record of a day's snow: "{day}/1", then "{day}/2" once the snow is snowGrowth times what
// the one before told. told is true while it isn't.
func (r *run) grown(ctx context.Context, key Key, inches float64) (event string, told bool, err error) {
	day, last := key.Event, 0.0
	for n := 1; n <= maxSnowAlerts; n++ {
		key.Event = fmt.Sprintf("%s/%d", day, n)
		before, sent, err := r.Sent.Inches(ctx, key)
		if err != nil {
			return key.Event, false, err
		}
		if !sent {
			// Both are whole tenths; the small number keeps exactly half again from being missed.
			return key.Event, n > 1 && inches < last*snowGrowth-0.001, nil
		}
		last = before
	}
	return key.Event, true, nil
}

// notify sends one notification and settles its claims.
func (r *run) notify(ctx context.Context, acc *account, m push.Message, keys []Key, who slog.Attr) {
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	err := r.Phone.Notify(sctx, acc.user, m)
	if err == nil {
		r.report.Notifications++
		r.Logger.Info("alerts: sent a notification", who, "claims", len(keys))
		return
	}
	r.settle(ctx, err, keys, who)
}

// email sends one email about every area in list, with what this check won of it.
func (r *run) email(ctx context.Context, to string, list []message, who slog.Attr) {
	var parts []areaAlerts
	var keys []Key
	for _, m := range list {
		if ctx.Err() != nil {
			break
		}
		if m = r.claim(ctx, m, who); len(m.events) > 0 {
			parts, keys = append(parts, r.alertsOf(m)), append(keys, m.keys...)
		}
	}
	if len(parts) == 0 {
		return
	}
	// A stopped check finishes the send it has claimed, so its result is known.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	if err := r.mail(sctx, to, parts); err != nil {
		r.settle(ctx, err, keys, who)
		return
	}
	r.report.Emails++
	r.Logger.Info("alerts: sent an email", who, "areas", len(parts), "claims", len(keys))
}

func (r *run) mail(ctx context.Context, to string, parts []areaAlerts) error {
	_, invited, err := r.Invites.Find(ctx, to)
	switch {
	case err != nil:
		return fmt.Errorf("read the invite list: %w", err)
	case !invited:
		return push.ErrNotInvited
	}
	msg, err := writeEmail(to, parts, r.Portal)
	if err != nil {
		return err
	}
	if err := r.Mailer.Send(ctx, msg); !errors.Is(err, digest.ErrAlreadySent) {
		return err
	}
	return nil // the provider has this very email already
}

// settle logs why a message did not go out and gives its claims back, so a later check tries again.
func (r *run) settle(ctx context.Context, err error, keys []Key, who slog.Attr) {
	route := slog.String("route", string(keys[0].Route))
	switch {
	case errors.Is(err, digest.ErrDailyLimit), errors.Is(err, push.ErrDailyLimit):
		r.report.Capped++
		r.Logger.Warn("alerts: a daily cap is used up; the alert is not sent", who, route, "claims", len(keys), "error", err)
	case errors.Is(err, push.ErrNotInvited), errors.Is(err, push.ErrNoDevices):
		r.Logger.Info("alerts: nobody to send to", who, route, "reason", err)
	default:
		r.fail("could not send; giving the claims back so a later check tries again", who, route, "claims", len(keys), "error", err)
	}
	for _, key := range keys {
		if err := r.Sent.Release(context.WithoutCancel(ctx), key); err != nil {
			r.fail("could not give a claim back; this alert is lost", who, route, "alert", key.Alert, "error", err)
		}
	}
}

// morning sends the account's morning summary: one notification for every area with it on, once their
// avalanche forecasts are out or the digest's cutoff has passed. Before the cutoff it waits for an area in
// quiet hours; from then on it goes without that area's danger and says so.
func (r *run) morning(ctx context.Context, acc *account, who slog.Attr) {
	var chosen []Area
	for _, a := range acc.areas {
		if a.Choices[alerts.Daily].Phone {
			chosen = append(chosen, a)
		}
	}
	if len(chosen) == 0 || ctx.Err() != nil {
		return
	}
	now := r.Now()
	home, err := time.LoadLocation(digest.Zone)
	if err != nil || now.In(home).Hour() >= morningEnds {
		return
	}
	day, late := digest.Day(now), digest.PastCutoff(now, r.Cutoff)
	zones, list := make([]*time.Location, len(chosen)), make([]morningArea, len(chosen))
	for i, a := range chosen {
		if zones[i], err = r.zone(a); err != nil {
			r.fail("could not tell an area's time zone; no morning summary", who, "error", err)
			return
		}
		list[i] = morningArea{name: a.Name, quiet: Quiet(now, zones[i])}
		if list[i].quiet && !late {
			return
		}
	}
	if !slices.ContainsFunc(list, func(a morningArea) bool { return !a.quiet }) {
		return
	}
	for i, a := range chosen {
		if list[i].quiet {
			continue
		}
		l := r.look(a)
		list[i].unread, list[i].notOut = awaited(day, l)
		if (list[i].unread || list[i].notOut) && !late {
			return
		}
		if l.err == nil {
			list[i].today = avalanche.Glance(current(l.forecast, now, zones[i]), nil).Today.Highest()
		}
	}
	key := Key{Person: acc.user.Email, UserID: acc.user.UID, Alert: alerts.Daily, Route: ByPhone, Event: day}
	if !r.devices(ctx, acc, who) {
		return
	}
	if ok, err := r.Sent.Claim(ctx, key, 0); err != nil || !ok {
		if err != nil {
			r.fail("could not claim the morning summary; not sending it", who, "error", err)
		}
		return
	}
	for i, a := range chosen {
		if !list[i].quiet {
			list[i].snow = r.snow(ctx, a, who)
		}
	}
	link := r.Portal + "/areas"
	if len(chosen) == 1 {
		link = digest.AreaURL(r.Portal, chosen[0].Latitude, chosen[0].Longitude)
	}
	r.notify(ctx, acc, push.Message{Title: morningTitle, Body: morningText(list), Navigate: link, TTL: summaryTTL, Urgency: push.UrgencyNormal}, []Key{key}, who)
}

// awaited reports whether the area's avalanche forecast for day could still come this morning: its last read
// failed, or the center has not published it but is likely to (as the daily email waits, MEDI-774).
func awaited(day string, l look) (unread, notOut bool) {
	if l.err != nil {
		return !errors.Is(l.err, avalanche.ErrNoZone) && !errors.Is(l.err, avalanche.ErrNoForecast), false
	}
	f := digest.AvalancheForecast{Published: l.forecast.PublishedTime, Expires: l.forecast.ExpiresTime}
	return false, !digest.ValidFor(day, f) && digest.LikelyThisMorning(day, f)
}

// snow is the area's snow for the summary. It is optional: without it the summary has the danger alone.
func (r *run) snow(ctx context.Context, a Area, who slog.Attr) *SnowRange {
	if r.Snow == nil {
		return nil
	}
	snow, err := r.snowAt(ctx, a)
	if err != nil {
		r.Logger.Warn("alerts: could not read an area's saved forecast; its snow is left out", who, "error", err)
		return nil
	}
	return snow
}
