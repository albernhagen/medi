package avalanche

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"medi/internal/avalanchelog"
	"medi/internal/timezone"
)

// ReportLog is Medi's stored avalanche reports near a point. avalanchelog.Service satisfies it.
type ReportLog interface {
	Near(ctx context.Context, latitude, longitude float64, days int, access avalanchelog.Access) (avalanchelog.Found, error)
}

// ReportsService lists public reports near a point (MEDI-77).
type ReportsService interface {
	GetPublicReports(latitude, longitude float64) (*PublicReports, error)
}

// PublicReports are the reports near a point: the newest MaxReportsShown of them, newest first,
// and how many were found.
type PublicReports struct {
	Reports []PublicReport
	Total   int
}

// PublicReport is one report a member of the public posted to Avalanche Canada's Mountain
// Information Network. Title and Comments are a stranger's plain text, never HTML.
type PublicReport struct {
	ID string
	// Date is the day of the observation, YYYY-MM-DD.
	Date string
	// DistanceMiles is from the asked point, to 0.1 mile.
	DistanceMiles float64
	Title         string
	Region        string
	// Activities are codes such as "skiing" or "iceClimbing".
	Activities   []string
	SawAvalanche bool
	// Instability are codes such as "whumpfing" or "none".
	Instability []string
	// Comments keep their line breaks.
	Comments   string
	Avalanches []ReportedAvalanche
}

// ReportedAvalanche is one avalanche a report saw, in Avalanche Canada's codes.
type ReportedAvalanche struct {
	Size      string
	Aspect    string
	Elevation string
	Trigger   string
	Problem   string
}

const (
	// ReportsDays is how many days back a report may be.
	ReportsDays = 7
	// MaxReportsShown caps the reports returned; Total still counts them all.
	MaxReportsShown = 20
	// maxReportsAge is how old the last collection may be. The answer has no room to say it is stale, and
	// "no reports" from an old collection would read as a quiet week.
	maxReportsAge = 24 * time.Hour
	// reportsTimeout bounds one answer's Firestore calls and its wait for a collection.
	reportsTimeout = 30 * time.Second
)

type reportsService struct {
	log    ReportLog
	tz     TimezoneProvider
	logger *slog.Logger
	now    func() time.Time
}

// NewReportsService creates the public reports service over the stored reports. tz decides whether a
// point is in Canada.
func NewReportsService(logger *slog.Logger, log ReportLog, tz TimezoneProvider, now func() time.Time) ReportsService {
	return &reportsService{log: log, tz: tz, logger: logger.With("component", "avalanche-reports-service"), now: now}
}

// GetPublicReports lists Avalanche Canada's reports within avalanchelog.RadiusKm and ReportsDays of a
// point. A point that isn't known to be in Canada gets an empty list, and nothing is read. Errors:
// ErrInvalidLatitude or ErrInvalidLongitude for bad input; ErrSourceFailed when the store fails, or when
// Avalanche Canada could not be read in the last maxReportsAge.
func (s *reportsService) GetPublicReports(latitude, longitude float64) (*PublicReports, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}
	if !s.inCanada(latitude, longitude) {
		return &PublicReports{Reports: []PublicReport{}}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), reportsTimeout)
	defer cancel()
	// These reports also reach the AI summary and the email, so CAIC's are never asked for (ADR-0318).
	found, err := s.log.Near(ctx, latitude, longitude, ReportsDays, avalanchelog.Access{})
	if err == nil && !s.current(found.Credits) {
		err = errors.New("no collection in the last 24 hours")
	}
	if err != nil {
		s.logger.Error("failed to get avalanche canada public reports", "error", err)
		return nil, fmt.Errorf("%w: failed to get Avalanche Canada public reports: %w", ErrSourceFailed, err)
	}
	return toPublicReports(found.Reports), nil
}

func (s *reportsService) current(credits []avalanchelog.Credit) bool {
	return slices.ContainsFunc(credits, func(c avalanchelog.Credit) bool {
		return c.ID == avalanchelog.AvalancheCanada && c.Status != avalanchelog.StatusFailed && s.now().Sub(c.CollectedAt) <= maxReportsAge
	})
}

// inCanada tells from the point's time zone whether it is in Canada. A failed lookup counts as no.
func (s *reportsService) inCanada(latitude, longitude float64) bool {
	if s.tz == nil {
		return false
	}
	zone, err := s.tz.GetTimezone(latitude, longitude)
	if err != nil {
		s.logger.Warn("failed to look up the point's time zone; no public reports asked", "error", err)
		return false
	}
	return timezone.IsCanadian(zone)
}

// toPublicReports keeps Avalanche Canada's reports, at most MaxReportsShown, in its own codes.
func toPublicReports(found []avalanchelog.Nearby) *PublicReports {
	out := &PublicReports{Reports: []PublicReport{}}
	for _, r := range found {
		if r.Source != avalanchelog.AvalancheCanada {
			continue
		}
		out.Total++
		if len(out.Reports) == MaxReportsShown {
			continue
		}
		p := PublicReport{
			ID: r.SourceID, Date: r.ObservedOn, DistanceMiles: r.DistanceMiles(),
			Title: r.Title, Region: r.Region, Activities: r.Activities, SawAvalanche: r.SawAvalanche,
			Instability: r.Instability, Comments: r.Text, Avalanches: []ReportedAvalanche{},
		}
		for _, a := range r.Avalanches {
			p.Avalanches = append(p.Avalanches, ReportedAvalanche(a.Given))
		}
		out.Reports = append(out.Reports, p)
	}
	return out
}
