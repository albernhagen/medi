// Package alertcheck decides who to tell about avalanche danger, a new avalanche forecast, an avalanche
// warning, snow on the way or a weather warning, and sends it by email and phone, with the phone's morning
// summary (MEDI-587, ADR-0323; MEDI-589, ADR-0344) and the follow-ups to the daily email (followups.go,
// MEDI-783, ADR-0937). The rules are pure functions (rules.go) over what an area's
// sources say, the person's choices and the clock.
//
// Run is one check. It walks the invite list, so someone no longer invited is never visited, and asks the
// list again before every send. Each thing told has a claim, made before the send and given back when the
// send fails, so two checks at once tell it once (as ADR-0090 does for the daily email). Between 21:00 and
// 06:00 in an area's time zone nothing is claimed or sent about it; what still holds at 06:00 goes then.
//
// Safety alerts come first. Everyone's are sent before anything about Chris Tomer's video, whose county lookups
// can be slow, and emails with only follow-ups stop while part of the day's alert emails is still left.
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
	"medi/internal/weather"
)

const (
	// MaxEmailsPerDay is how many alert emails go out in a UTC day, of the 50 Medi may send. The rest are left
	// for the daily email.
	MaxEmailsPerDay = 20
	// MaxFollowUpEmailsPerDay is where emails with only follow-ups to the daily email stop: they go only while
	// fewer than this many alert emails went that day. The follow-ups are on by default and the safety alerts
	// are not, so the rest of MaxEmailsPerDay is kept for those.
	MaxFollowUpEmailsPerDay = 10
	// DefaultLookupTime is how long a check spends finding the areas' counties for a new video, for everyone.
	DefaultLookupTime = 2 * time.Minute
	// sendTimeout bounds one email or one person's devices, also when the run ends meanwhile.
	sendTimeout = 20 * time.Second
	// alertTTL is how long a push server keeps an alert for a phone that is offline; summaryTTL is the
	// morning summary's.
	alertTTL   = 6 * time.Hour
	summaryTTL = 4 * time.Hour
	// morningEnds is the hour in digest.Zone from which no morning summary goes out.
	morningEnds = 12
)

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

// SnowRange is the models' snow, in inches.
type SnowRange struct {
	// LowIn and HighIn are the likely range, which the morning summary tells.
	LowIn, HighIn float64
	// LowestIn, MiddleIn and HighestIn are the lowest, middle and highest model, which the snow alert tells.
	LowestIn, MiddleIn, HighestIn float64
	// Models is how many models these come from.
	Models int
}

// Snow reads the snow of the next 24 hours at an area from a forecast that is already saved, or nil when there
// is none that is recent enough. It must never call Open-Meteo.
type Snow interface {
	Next24h(ctx context.Context, area Area) (*SnowRange, error)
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

// Key names one claim. Area is empty for the morning summary, which covers all of an account's areas, and for
// Chris Tomer's new video. That one's email covers all of a person's accounts, so its UserID is empty too.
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
	// Sent reports whether the record exists, and the tenths it was claimed with.
	Sent(ctx context.Context, key Key) (tenths int, sent bool, err error)
	// Claim creates the record, atomically, with an event's Tenths. It returns false, with no error, when the
	// record exists.
	Claim(ctx context.Context, key Key, tenths int) (bool, error)
	// Release deletes the record. Releasing a missing one is not an error.
	Release(ctx context.Context, key Key) error
}

// Options configures a Service. Every field is required but Phone, Snow, Emailed, Videos, FollowUpMailer and
// LookupTime.
type Options struct {
	Invites  Invites
	Accounts digest.Accounts
	Areas    Areas
	// Avalanche is the avalanche service's GetForecast: its cache reads each zone once.
	Avalanche func(latitude, longitude float64) (*avalanche.AvalancheForecast, error)
	// Weather returns the weather alerts in force at a point, none where no source covers it.
	Weather func(latitude, longitude float64) ([]weather.WeatherAlert, error)
	Zones   Zones
	Sent    SentLog
	// Mailer sends the alert emails. It returns digest.ErrDailyLimit once the day's are used up.
	Mailer digest.Mailer
	// FollowUpMailer sends the emails with only follow-ups to the daily email. Its ErrDailyLimit comes at
	// MaxFollowUpEmailsPerDay. Nil is Mailer.
	FollowUpMailer digest.Mailer
	// LookupTime bounds the county lookups of one check; 0 means DefaultLookupTime.
	LookupTime time.Duration
	// Phone is nil when notifications are off: email alerts still go.
	Phone Phone
	// Snow is nil to leave the snow out of the morning summary and send no snow alert.
	Snow Snow
	// Emailed is nil to send no alert about an avalanche forecast that came after the daily email.
	Emailed Emailed
	// Videos is nil to send no alert about Chris Tomer's new video.
	Videos Videos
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
	if opts.LookupTime <= 0 {
		opts.LookupTime = DefaultLookupTime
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
	r := &run{Options: s.opts, looks: map[[2]float64]look{}, emailed: map[string]map[string]digest.SentArea{}}
	seen := map[string]bool{}
	var after []person
	for _, email := range emails {
		if email == "" || seen[email] {
			continue
		}
		seen[email] = true
		if err := ctx.Err(); err != nil {
			return r.report, err
		}
		after = append(after, r.person(ctx, email))
	}
	// The video comes after everyone's areas: its county lookups can be slow, and must not hold up a safety alert.
	lookups, cancel := context.WithTimeout(ctx, r.LookupTime)
	defer cancel()
	r.lookups = lookups
	for _, p := range after {
		if err := ctx.Err(); err != nil {
			return r.report, err
		}
		r.email(ctx, p.email, p.mail, r.newVideo(ctx, p.email, p.accounts, p.who), p.who)
	}
	return r.report, ctx.Err()
}

// run is one check's state.
type run struct {
	Options
	report Report
	looks  map[[2]float64]look
	// emailed is what each person's daily email carried, by email address, once read.
	emailed map[string]map[string]digest.SentArea
	// video is what Videos.Newest answered, once videoRead.
	video     *Video
	videoRead bool
	// lookups ends when the check's time for county lookups is up.
	lookups context.Context
}

// person is what is left to do for one person once their areas are checked.
type person struct {
	email    string
	who      slog.Attr
	accounts []*account
	// mail is the follow-ups not sent yet, one part an area, to go in one email with the video.
	mail []message
}

// look is what one point gave, kept for the check so that a failing source is asked once.
type look struct {
	forecast *avalanche.AvalancheForecast
	err      error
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

// person checks the areas of one person's accounts, sends their phones' alerts and an email with any safety
// alert, and returns what is left.
func (r *run) person(ctx context.Context, email string) person {
	p := person{email: email, who: slog.String("recipient", digest.RecipientID(email))}
	who := p.who
	ids, err := r.Accounts.UserIDs(ctx, email)
	if err != nil {
		r.fail("could not look up an account; skipping the person", who, "error", err)
		return p
	}
	var mail []message // one part an area, sent as one email
	for _, id := range ids {
		list, err := r.Areas.List(ctx, id)
		if err != nil {
			r.fail("could not read the saved areas; skipping the account", who, "error", err)
			continue
		}
		acc := &account{user: auth.User{UID: id, Email: email}, areas: list}
		p.accounts = append(p.accounts, acc)
		for _, a := range list {
			if ctx.Err() != nil {
				return p
			}
			if m, ok := r.area(ctx, acc, a, who); ok {
				mail = append(mail, m)
			}
		}
		r.morning(ctx, acc, who)
	}
	p.mail = r.safetyEmail(ctx, email, mail, who)
	return p
}

// followUp reports whether the alert is a follow-up to the daily email, which can wait for a safety alert.
func followUp(t alerts.Type) bool { return t == alerts.ForecastAfterEmail || t == alerts.NewVideo }

// only is the message with the events that are follow-ups, or with those that are not.
func (m message) only(followUps bool) message {
	out := message{area: m.area, center: m.center}
	for i, e := range m.events {
		if followUp(e.Type) == followUps {
			out.events, out.keys = append(out.events, e), append(out.keys, m.keys[i])
		}
	}
	return out
}

// safetyEmail sends the email at once when this check won a safety alert for it, with the areas' follow-ups in
// it. Otherwise it returns the follow-ups, unclaimed.
func (r *run) safetyEmail(ctx context.Context, to string, list []message, who slog.Attr) []message {
	won := make([]message, len(list))
	later := make([]message, len(list))
	safety := false
	for i, m := range list {
		won[i], later[i] = message{area: m.area, center: m.center}, m.only(true)
		if urgent := m.only(false); len(urgent.events) > 0 && ctx.Err() == nil {
			won[i] = r.claim(ctx, urgent, who)
			safety = safety || len(won[i].events) > 0
		}
	}
	if !safety {
		return later
	}
	var parts []areaAlerts
	var keys []Key
	for i, m := range won {
		if len(later[i].events) > 0 && ctx.Err() == nil {
			f := r.claim(ctx, later[i], who)
			m.events, m.keys = append(m.events, f.events...), append(m.keys, f.keys...)
		}
		if len(m.events) > 0 {
			parts, keys = append(parts, r.alertsOf(m)), append(keys, m.keys...)
		}
	}
	r.send(ctx, to, parts, nil, keys, who)
	return nil
}

// message is what there is to tell about one area by one route.
type message struct {
	area   Area
	center string
	events []Event
	// keys are the claims, one for each event. Once claimed, a warning's Seen may add one more.
	keys []Key
}

// wants reports whether any of the alerts is on for the area, by either route.
func (a Area) wants(types ...alerts.Type) bool {
	return slices.ContainsFunc(types, func(t alerts.Type) bool { return a.Choices[t].Email || a.Choices[t].Phone })
}

// avalancheTypes are the alerts that come from the area's avalanche forecast.
var avalancheTypes = []alerts.Type{alerts.Danger, alerts.AvalancheWarning, alerts.NewForecast, alerts.ForecastAfterEmail}

// area sends the area's notification and returns what the person's email has to say of the area.
func (r *run) area(ctx context.Context, acc *account, a Area, who slog.Attr) (message, bool) {
	if !a.wants(alerts.Snow, alerts.WeatherWarning) && !a.wants(avalancheTypes...) {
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
	events, center := r.due(ctx, acc.user.Email, a, now, zone, who)
	byRoute := func(route Route, on func(alerts.Choice) bool) message {
		m := message{area: a, center: center}
		for _, e := range events {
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

// due reads the sources that the area's alerts need and returns what each gives, and the avalanche center's
// name. A source that can't be read gives nothing and doesn't stop the others.
func (r *run) due(ctx context.Context, email string, a Area, now time.Time, zone *time.Location, who slog.Attr) (events []Event, center string) {
	if a.wants(avalancheTypes...) {
		switch l := r.look(a); {
		case l.err == nil:
			events, center = Due(a.Choices, l.forecast, now, zone), l.forecast.Center.Name
			if a.wants(alerts.ForecastAfterEmail) {
				events = append(events, r.afterEmail(ctx, email, a, l.forecast, now, zone, who)...)
			}
		case !errors.Is(l.err, avalanche.ErrNoZone) && !errors.Is(l.err, avalanche.ErrNoForecast):
			r.fail("could not read an avalanche forecast; no avalanche alert for the area", who, "error", l.err)
		}
	}
	if a.wants(alerts.Snow) && r.Snow != nil {
		if snow, err := r.Snow.Next24h(ctx, a); err != nil {
			r.fail("could not read a saved forecast; no snow alert for the area", who, "error", err)
		} else {
			events = append(events, snowfall(a.Choices[alerts.Snow].Inches, snow, now, zone)...)
		}
	}
	if a.wants(alerts.WeatherWarning) {
		if list, err := r.Weather(a.Latitude, a.Longitude); err != nil {
			r.fail("could not read the weather warnings; no weather warning alert for the area", who, "error", err)
		} else {
			events = append(events, weatherWarnings(list, now, zone)...)
		}
	}
	return events, center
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
		var told bool
		var err error
		if e.Type == alerts.Snow {
			key.Event, told, err = r.snowTold(ctx, key, e.Tenths)
		} else {
			told, err = r.toldBy(ctx, key, e.ToldBy)
		}
		if err != nil {
			r.fail("could not read an alert's record; not sending it", who, "alert", key.Alert, "route", key.Route, "error", err)
			continue
		}
		ok := false
		if !told {
			if ok, err = r.Sent.Claim(ctx, key, e.Tenths); err != nil {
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
		if _, sent, err := r.Sent.Sent(ctx, key); err != nil || sent {
			return sent, err
		}
	}
	return false, nil
}

// snowTold goes through the day's snow alerts, numbered from 1. It returns the event of the next one, or that
// it is old news: the middle of the models is under one and a half times what one of them told.
func (r *run) snowTold(ctx context.Context, key Key, tenths int) (event string, told bool, err error) {
	date := key.Event
	for n := 1; ; n++ {
		key.Event = fmt.Sprintf("%s/%d", date, n)
		last, sent, err := r.Sent.Sent(ctx, key)
		if err != nil || !sent {
			return key.Event, false, err
		}
		if 2*tenths < 3*last {
			return key.Event, true, nil
		}
	}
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

// email sends one email about every area in list and about video, when it is not nil, with what this check won
// of it.
func (r *run) email(ctx context.Context, to string, list []message, video *videoMessage, who slog.Attr) {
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
	var about *videoText
	if video != nil && ctx.Err() == nil && r.claimVideo(ctx, video, who) {
		about, keys = &video.text, append(keys, video.key)
	}
	r.send(ctx, to, parts, about, keys, who)
}

// send sends the email that keys were claimed for, if any, and settles them.
func (r *run) send(ctx context.Context, to string, parts []areaAlerts, about *videoText, keys []Key, who slog.Attr) {
	if len(keys) == 0 {
		return
	}
	mailer := r.Mailer
	if r.FollowUpMailer != nil && !slices.ContainsFunc(keys, func(k Key) bool { return !followUp(k.Alert) }) {
		mailer = r.FollowUpMailer
	}
	// A stopped check finishes the send it has claimed, so its result is known.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	if err := r.mail(sctx, mailer, to, parts, about); err != nil {
		r.settle(ctx, err, keys, who)
		return
	}
	r.report.Emails++
	r.Logger.Info("alerts: sent an email", who, "areas", len(parts), "claims", len(keys))
}

func (r *run) mail(ctx context.Context, mailer digest.Mailer, to string, parts []areaAlerts, video *videoText) error {
	_, invited, err := r.Invites.Find(ctx, to)
	switch {
	case err != nil:
		return fmt.Errorf("read the invite list: %w", err)
	case !invited:
		return push.ErrNotInvited
	}
	msg, err := writeEmail(to, parts, video, r.Portal)
	if err != nil {
		return err
	}
	if err := mailer.Send(ctx, msg); !errors.Is(err, digest.ErrAlreadySent) {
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
	snow, err := r.Snow.Next24h(ctx, a)
	if err != nil {
		r.Logger.Warn("alerts: could not read an area's saved forecast; its snow is left out", who, "error", err)
		return nil
	}
	return snow
}
