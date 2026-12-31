package alertjob

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	"medi/internal/alerts/alertcheck"
	"medi/internal/providers/eccc"
	"medi/internal/providers/nws"
	"medi/internal/timezone"
	"medi/internal/weather"
)

// NewWarnings reads the weather warnings of the National Weather Service in the US and of Environment Canada in
// Canada, each through its weather service, with that service's cache and the client's daily cap.
func NewWarnings(userAgent string, zones timezone.Service, now func() time.Time, logger *slog.Logger) alertcheck.Warnings {
	return warnings{
		us:     weather.NewUSAlertServiceWithProvider(nws.NewClient(logger, userAgent), zones, logger, now),
		canada: weather.NewCanadianAlertServiceWithProvider(eccc.NewClient(logger, userAgent), zones, logger, now),
	}
}

// warnings adapts the two weather services to alertcheck.Warnings.
type warnings struct {
	us     weather.USAlertService
	canada weather.CanadianAlertService
}

func (s warnings) Warnings(latitude, longitude float64) ([]alertcheck.WeatherWarning, error) {
	list, err := s.us.GetAlerts(latitude, longitude)
	inCanada := errors.Is(err, weather.ErrNotCovered)
	if inCanada {
		if list, err = s.canada.GetAlerts(latitude, longitude); errors.Is(err, weather.ErrNotInCanada) {
			return nil, nil
		}
	}
	if err != nil {
		return nil, err
	}
	var out []alertcheck.WeatherWarning
	for _, a := range list {
		if !strings.EqualFold(a.Type, "warning") || a.Avalanche || a.Event.Over {
			continue
		}
		w := alertcheck.WeatherWarning{Level: a.Level(), Name: a.Name, StartsAt: a.StartsAt, EndsAt: a.EventEndsAt}
		if inCanada {
			// Its messages have an ID each and no link between them (ADR-0335).
			w.Kind, w.Source = a.Kind, "Environment Canada"
			w.Credit = alertcheck.Credit{Text: weather.ECCCCredit, URL: weather.ECCCLicenceURL}
			if strings.EqualFold(strings.TrimSpace(a.Status), "issued") {
				w.NewAt = a.PublishedAt
			}
			if a.Colour != "" && !strings.Contains(strings.ToLower(a.Name), a.Colour) {
				w.Name += " (" + a.Colour + ")"
			}
		} else {
			w.ID, w.Replaces, w.Kind, w.Source = a.ID, a.Replaces, a.Name, "the National Weather Service"
			w.Event, w.EventSince = a.Event.Number, a.Event.Since
			if a.Event.New {
				w.NewAt = a.PublishedAt
			}
		}
		out = append(out, w)
	}
	return out, nil
}
