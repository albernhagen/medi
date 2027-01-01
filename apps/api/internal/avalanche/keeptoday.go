package avalanche

import (
	"log/slog"
	"time"
)

// SavedDay is one day's danger from a forecast Medi saved.
type SavedDay struct {
	// Danger has the day in Date.
	Danger DangerRating
	// ExpiresAt is when the center said the forecast would end; zero when it gave no time.
	ExpiresAt time.Time
}

// SavedDays reads a day's danger from the forecasts Medi saved. avalanchehistory/savedday implements it.
type SavedDays interface {
	// DangerOn returns the danger on the local day that starts at day, from the last forecast that was in force
	// on it before the forecast published at replacedAt, or nil when Medi has none. An update that Medi never
	// saved counts too: when the source can't be asked for one, the answer is an error and not an older rating.
	// For Canada it is nil too when the source no longer gives a forecast that rates the day.
	// country is "US" or "CA".
	DangerOn(country string, latitude, longitude float64, day, replacedAt time.Time) (*SavedDay, error)
}

// EndedToday is today's danger from the center's earlier forecast. A center that publishes in the afternoon
// replaces the forecast that rated today with one that starts tomorrow (MEDI-885).
type EndedToday struct {
	// Danger is the day's own rating: ValidDay "current", with its Date.
	Danger DangerRating
	// EndedAt is when that forecast ended: its own end, or the newer forecast's publish time when that came first.
	EndedAt time.Time
	// Until is the end of the day the rating is for, midnight in the area's time zone.
	Until time.Time
}

// keepToday is a Service whose forecasts also carry today's danger once they start tomorrow.
type keepToday struct {
	Service
	saved  SavedDays
	tz     TimezoneProvider
	logger *slog.Logger
	now    func() time.Time
}

// KeepToday returns service with EndedToday filled in, for every reader that tells today's danger. The AI
// summary reads the plain service, so its input stays the live forecast alone.
func KeepToday(service Service, saved SavedDays, tz TimezoneProvider, logger *slog.Logger, now func() time.Time) Service {
	return &keepToday{Service: service, saved: saved, tz: tz, logger: logger.With("component", "avalanche-today"), now: now}
}

// GetForecast is the service's answer. When the saved forecasts can't be read it goes without EndedToday.
func (k *keepToday) GetForecast(latitude, longitude float64) (*AvalancheForecast, error) {
	f, err := k.Service.GetForecast(latitude, longitude)
	if err != nil || f == nil {
		return f, err
	}
	zone := f.TimeZone
	if zone == "" {
		if zone, err = k.tz.GetTimezone(latitude, longitude); err != nil {
			k.logger.Warn("failed to look up the point's time zone; today's danger is not looked for", "error", err)
			return f, nil
		}
	}
	now := k.now()
	if !f.OnDay(now, zone).StartsAfterToday() {
		return f, nil
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		return f, nil
	}
	country := "US"
	if f.Source.Name != AvalancheOrgName {
		country = "CA"
	}
	local := now.In(loc)
	midnight := func(days int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+days, 0, 0, 0, 0, loc)
	}
	day, err := k.saved.DangerOn(country, latitude, longitude, midnight(0), f.PublishedTime)
	if err != nil {
		k.logger.Error("failed to read today's saved avalanche danger; the forecast goes without it", "error", err)
		return f, nil
	}
	if day == nil {
		return f, nil
	}
	ended := &EndedToday{Danger: day.Danger, EndedAt: day.ExpiresAt, Until: midnight(1)}
	ended.Danger.ValidDay = "current"
	if ended.EndedAt.IsZero() || f.PublishedTime.Before(ended.EndedAt) {
		ended.EndedAt = f.PublishedTime
	}
	out := *f
	out.EndedToday = ended
	return &out, nil
}

// StartsAfterToday reports whether a forecast in force rates days to come and not today. Name its days first,
// with OnDay.
func (f *AvalancheForecast) StartsAfterToday() bool {
	if f == nil || f.Expired || f.LinkOnly || f.Kind == KindSummary || len(f.DangerRatings) == 0 {
		return false
	}
	return bandDangers(f.DangerRatings, "today") == nil
}
