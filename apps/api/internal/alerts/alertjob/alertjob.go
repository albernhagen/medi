// Package alertjob wires the alert check (internal/alerts/alertcheck, MEDI-587, ADR-0323) to Firestore,
// Resend and the push servers, for the two commands that run it: cmd/alerts, and cmd/digest after its emails.
//
// Nothing here can call Open-Meteo or Claude: the snow in the phone's morning summary and the snow alert is
// worked out from answers already saved in Firestore, and no client of theirs is built. Weather warnings come
// from the National Weather Service and Environment Canada (NewWeather, MEDI-589). What Chris Tomer says comes
// from the summaries the video job stored; each area's county comes from OpenStreetMap (NewPlaces, MEDI-783).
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
	"medi/internal/digest/firestoresent"
	"medi/internal/digest/resendmail"
	"medi/internal/firestorerest"
	"medi/internal/location"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nws"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/providers/openstreetmap"
	"medi/internal/push"
	"medi/internal/push/firestoredevices"
	"medi/internal/push/webpush"
	"medi/internal/timezone"
	"medi/internal/types"
	"medi/internal/videoforecast"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
	"medi/internal/weather"
)

const (
	// maxAnswerAge is the oldest saved forecast that snow is taken from, as old as the pages show.
	maxAnswerAge = 12 * time.Hour
	// maxFailedReads is how many reads of one warning source may fail in a check before it is asked no more. Each
	// can take 30 seconds, and the check has 4 minutes for everyone's avalanche alerts too.
	maxFailedReads = 3
)

// Options is what the commands give the check.
type Options struct {
	Client   *firestorerest.Client
	Invites  alertcheck.Invites
	Accounts digest.Accounts
	// Avalanche is the avalanche service's GetForecast.
	Avalanche func(latitude, longitude float64) (*avalanche.AvalancheForecast, error)
	// Weather is NewWeather's answer.
	Weather func(latitude, longitude float64) ([]weather.WeatherAlert, error)
	// Places is NewPlaces' answer.
	Places PlaceLookup
	Zones  alertcheck.Zones
	Mailer digest.Mailer
	// FollowUpMailer is NewMailers' second answer; nil is Mailer.
	FollowUpMailer digest.Mailer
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
		Weather:   o.Weather,
		Zones:     o.Zones,
		Sent:      firestorealerts.New(o.Client, o.Now),
		Emailed:   firestoresent.New(o.Client, o.Now),
		Videos: storedVideos{videos: firestorevideos.New(o.Client), summaries: firestorevideosummaries.New(o.Client), place: o.Places,
			kept: firestorealerts.NewPlaces(o.Client, o.Now), logger: o.Logger},
		Mailer:         o.Mailer,
		FollowUpMailer: o.FollowUpMailer,
		Phone:          o.Phone,
		Snow:           savedSnow{answers: firestoreanswers.New(o.Client), now: o.Now},
		Portal:         o.Portal,
		Cutoff:         o.Cutoff,
		Now:            o.Now,
		Logger:         o.Logger,
	})
}

// NewWeather reads a point's weather alerts, for one check: the National Weather Service's in the US and
// Environment Canada's in Canada. Elsewhere there are none, and nobody is asked.
func NewWeather(userAgent string, zones timezone.Service, now func() time.Time, logger *slog.Logger) func(latitude, longitude float64) ([]weather.WeatherAlert, error) {
	return weatherFrom(zones, nws.NewClient(logger, userAgent), eccc.NewClient(logger, userAgent), now, logger)
}

// weatherFrom is NewWeather over any two sources. The failures are counted under the services, which keep an
// answer, also a failed one, for the points that share it: a request that failed counts once.
func weatherFrom(zones timezone.Service, nwsSource weather.AlertProvider, ecccSource weather.TownForecastProvider, now func() time.Time,
	logger *slog.Logger) func(latitude, longitude float64) ([]weather.WeatherAlert, error) {
	us := weather.NewUSAlertServiceWithProvider(&limitedNWS{next: nwsSource}, zones, logger, now)
	canada := weather.NewCanadaAlertService(&limitedECCC{TownForecastProvider: ecccSource}, zones, logger, now)
	return func(latitude, longitude float64) ([]weather.WeatherAlert, error) {
		zone, err := zones.GetTimezone(latitude, longitude)
		switch {
		case err != nil:
			return nil, err
		case timezone.IsUS(zone):
			return us.GetAlerts(latitude, longitude)
		case timezone.IsCanadian(zone):
			return canada.GetAlerts(latitude, longitude)
		}
		return nil, nil
	}
}

// limitedNWS is the National Weather Service, asked no more once maxFailedReads requests have failed.
type limitedNWS struct {
	next   weather.AlertProvider
	failed int
}

func (l *limitedNWS) GetActiveAlerts(latitude, longitude float64) (*nws.AlertsAPIResponse, error) {
	return untilItFails(&l.failed, func() (*nws.AlertsAPIResponse, error) { return l.next.GetActiveAlerts(latitude, longitude) })
}

// limitedECCC is the same for Environment Canada's alerts.
type limitedECCC struct {
	weather.TownForecastProvider
	failed int
}

func (l *limitedECCC) GetAlerts(west, south, east, north float64) (*eccc.AlertResponse, error) {
	return untilItFails(&l.failed, func() (*eccc.AlertResponse, error) {
		return l.TownForecastProvider.GetAlerts(west, south, east, north)
	})
}

// untilItFails makes the request unless maxFailedReads have failed already. An empty answer is a failure.
func untilItFails[T any](failed *int, request func() (*T, error)) (*T, error) {
	if *failed >= maxFailedReads {
		return nil, fmt.Errorf("not asked again in this check, after %d failed reads", *failed)
	}
	answer, err := request()
	if err != nil || answer == nil {
		*failed++
	}
	return answer, err
}

// NewMailers sends the alert emails through Resend: at most alertcheck.MaxEmailsPerDay a UTC day, inside the
// 50 that every email shares. followUps is for the emails that hold only follow-ups: at most
// alertcheck.MaxFollowUpEmailsPerDay of the alerts' 20, so they can't use up what a warning needs. url is empty
// outside tests.
func NewMailers(client *firestorerest.Client, apiKey, from string, now func() time.Time, logger *slog.Logger, url string) (alerts, followUps digest.Mailer, err error) {
	mailer := func(counter digest.SendCounter) (digest.Mailer, error) {
		return resendmail.New(resendmail.Options{APIKey: apiKey, From: from, Now: now, Logger: logger, Key: resendmail.AlertKey, URL: url, Counter: counter})
	}
	counter := digest.CappedCounter(firestoresends.NewIn(client, firestorealerts.EmailsCollection), alertcheck.MaxEmailsPerDay, firestoresends.New(client))
	if alerts, err = mailer(counter); err != nil {
		return nil, nil, err
	}
	followUps, err = mailer(digest.CappedCounter(firestoresends.NewIn(client, firestorealerts.FollowUpEmailsCollection), alertcheck.MaxFollowUpEmailsPerDay, counter))
	if err != nil {
		return nil, nil, err
	}
	return alerts, followUps, nil
}

// PlaceLookup names the county and state a point is in.
type PlaceLookup func(ctx context.Context, latitude, longitude float64) (types.LocationInfo, error)

const (
	// lookupPause keeps to Nominatim's one request a second, as the video job does.
	lookupPause = time.Second
	// maxLookups caps the place lookups of one check, which has 4 minutes for everyone's avalanche alerts too.
	maxLookups = 60
)

// placeStore keeps each point's county between checks, so the lookups are not spent on the same points again.
type placeStore interface {
	// Place is what was kept for the point; found is false when it has to be looked up: it never was, or the
	// answer had no state or country and is no longer fresh.
	Place(ctx context.Context, latitude, longitude float64) (p videosummary.Place, found bool, err error)
	// Keep stores what the lookup gave, also a point with no state or country.
	Keep(ctx context.Context, latitude, longitude float64, p videosummary.Place) error
}

// errNoPlace stands in for a failed lookup's own error, which may hold the request's address with the saved point.
var errNoPlace = errors.New("the place lookup gave no usable answer")

// NewPlaces asks OpenStreetMap's Nominatim, which the daily email and the video job ask for the same points, with a
// pause between two requests, and no more once maxLookups were made or maxFailedReads have failed. Past
// maxLookups it answers alertcheck.ErrVideoLater: a later check asks. The check asks only while there is a new
// video to tell, for a point not looked up before.
func NewPlaces(userAgent string) PlaceLookup {
	// The client logs the point of a failed lookup, so it gets no logger.
	return placesFrom(openstreetmap.NewClient(slog.New(slog.DiscardHandler), userAgent), lookupPause)
}

func placesFrom(client location.ReverseGeocodeProvider, pause time.Duration) PlaceLookup {
	asked, failed := 0, 0
	return func(ctx context.Context, latitude, longitude float64) (types.LocationInfo, error) {
		if failed >= maxFailedReads {
			return types.LocationInfo{}, errNoPlace
		}
		if asked >= maxLookups {
			return types.LocationInfo{}, alertcheck.ErrVideoLater
		}
		if asked > 0 {
			select {
			case <-ctx.Done():
				return types.LocationInfo{}, ctx.Err()
			case <-time.After(pause):
			}
		}
		asked++
		answer, err := client.Lookup(latitude, longitude)
		if err != nil || answer == nil {
			failed++
			return types.LocationInfo{}, errNoPlace
		}
		return location.InfoFrom(answer), nil
	}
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

// storedVideos adapts the stored transcripts and summaries of Chris Tomer's videos to alertcheck.Videos. It has
// no Claude client: a summary that is not stored is not made here.
type storedVideos struct {
	videos    videosummary.Transcripts
	summaries videosummary.Store
	place     PlaceLookup
	kept      placeStore
	logger    *slog.Logger
}

func (s storedVideos) Newest(ctx context.Context) (alertcheck.Video, bool, error) {
	list, err := s.videos.Recent(ctx, 1)
	if err != nil || len(list) == 0 {
		return alertcheck.Video{}, false, err
	}
	return alertcheck.Video{ID: list[0].ID, URL: videoforecast.WatchURL(list[0].ID), PublishedAt: list[0].PublishedAt}, true, nil
}

// Text is the county's own summary of the video, or else its region's, as the area's page picks it (ADR-0952).
func (s storedVideos) Text(ctx context.Context, v alertcheck.Video, a alertcheck.Area, lookUp bool) (alertcheck.VideoText, bool, error) {
	place, err := s.placeOf(ctx, a, lookUp)
	if err != nil {
		return alertcheck.VideoText{}, false, err
	}
	if place.State == "" || place.Country == "" {
		return alertcheck.VideoText{}, false, nil // no summary can match it (videosummary.PlaceOf)
	}
	stored, found, err := videosummary.ForVideo(ctx, s.summaries, videoforecast.Video{ID: v.ID}, place)
	return alertcheck.VideoText{Takeaway: stored.Takeaway, Changed: stored.Changed, MadeAt: stored.MadeAt}, found, err
}

// placeOf is the area's county: the one kept from before, or else a lookup, which is then kept.
func (s storedVideos) placeOf(ctx context.Context, a alertcheck.Area, lookUp bool) (videosummary.Place, error) {
	place, found, err := s.kept.Place(ctx, a.Latitude, a.Longitude)
	if err != nil || found {
		return place, err
	}
	if !lookUp {
		return videosummary.Place{}, alertcheck.ErrVideoLater
	}
	info, err := s.place(ctx, a.Latitude, a.Longitude)
	if err != nil {
		return videosummary.Place{}, err
	}
	place, ok := videosummary.PlaceOf(info)
	if !ok {
		s.logger.Warn("alerts: the lookup of an area's county named no state or country; a later check asks again")
	}
	// Also when the check's time for lookups ran out during this one: it is not to be asked again.
	if err := s.kept.Keep(context.WithoutCancel(ctx), a.Latitude, a.Longitude, place); err != nil {
		s.logger.Warn("alerts: could not keep an area's county; a later check looks it up again", "error", err)
	}
	return place, nil
}

// savedSnow adapts the saved Open-Meteo answers to alertcheck.Snow. The daily email's run saves one for each
// point it shows, and so does a person who opens an area.
type savedSnow struct {
	answers *firestoreanswers.Store
	now     func() time.Time
}

// Next24h is the range the daily email's table and the area's glance show, at the area's default elevation.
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
	r := today.Next24h
	return &alertcheck.SnowRange{LowIn: r.LikelyLow, HighIn: r.LikelyHigh, LowestIn: r.Low, MiddleIn: r.Median, HighestIn: r.High, Models: r.Models}, nil
}
