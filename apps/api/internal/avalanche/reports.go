package avalanche

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/avalanchelog"
	"medi/internal/timezone"
	"time"
)

// ReportLog answers with the stored reports near a point, newest first, collecting them first when they
// are old. *avalanchelog.Service is the real one.
type ReportLog interface {
	Near(ctx context.Context, latitude, longitude float64, days int) (*avalanchelog.Activity, error)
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
	// ReportsDays is how many days back a report may be. It may be avalanchelog.RadiusKm away.
	ReportsDays = 7
	// MaxReportsShown caps the reports returned; Total still counts them all.
	MaxReportsShown = 20
	// maxReportsAge is how old the last collection that worked may be for the stored reports to be shown.
	// The answer can't say it is old, so past this it is a failure.
	maxReportsAge = 6 * time.Hour
	// reportsSource is the one source these reports come from: Avalanche Canada.
	reportsSource = "avcan"
)

type reportsService struct {
	log    ReportLog
	tz     TimezoneProvider
	now    func() time.Time
	logger *slog.Logger
}

// NewReportsService creates the public reports service on the stored reports. tz decides whether a
// point is in Canada.
func NewReportsService(logger *slog.Logger, log ReportLog, tz TimezoneProvider, now func() time.Time) ReportsService {
	return &reportsService{log: log, tz: tz, now: now, logger: logger.With("component", "avalanche-reports-service")}
}

// GetPublicReports lists the reports near a point from the last ReportsDays. A point that isn't known
// to be in Canada gets an empty list, and the store isn't read. Errors: ErrInvalidLatitude or
// ErrInvalidLongitude for bad input; ErrSourceFailed when the store can't be read, Avalanche Canada
// has never answered, or it fails now and the stored reports can't stand in: the last collection that
// worked is older than maxReportsAge, or no stored report is near, which must not read as "nobody
// posted". Otherwise the stored reports are served while it fails.
func (s *reportsService) GetPublicReports(latitude, longitude float64) (*PublicReports, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}
	out := &PublicReports{Reports: []PublicReport{}}
	if !s.inCanada(latitude, longitude) {
		return out, nil
	}
	activity, err := s.log.Near(context.Background(), latitude, longitude, ReportsDays)
	if err != nil {
		s.logger.Error("failed to get avalanche canada public reports", "error", err)
		return nil, fmt.Errorf("%w: failed to get Avalanche Canada public reports: %w", ErrSourceFailed, err)
	}
	for _, r := range activity.Reports {
		if r.Source != reportsSource {
			continue
		}
		out.Total++
		if len(out.Reports) < MaxReportsShown {
			out.Reports = append(out.Reports, toPublicReport(r))
		}
	}
	for _, source := range activity.Sources {
		if source.ID != reportsSource {
			continue
		}
		switch {
		case source.Status == avalanchelog.StatusFailed:
			return nil, fmt.Errorf("%w: Avalanche Canada's public reports were never collected", ErrSourceFailed)
		case source.Status == avalanchelog.StatusStale && (out.Total == 0 || s.now().Sub(source.CollectedAt) > maxReportsAge):
			return nil, fmt.Errorf("%w: Avalanche Canada's public reports were last collected at %s", ErrSourceFailed,
				source.CollectedAt.Format(time.RFC3339))
		}
	}
	return out, nil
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

func toPublicReport(r avalanchelog.Nearby) PublicReport {
	out := PublicReport{
		ID:            r.SourceID,
		Date:          r.Date,
		DistanceMiles: r.DistanceMiles(),
		Title:         r.Title,
		Region:        r.Region,
		Activities:    r.Activities,
		SawAvalanche:  r.SawAvalanche,
		Instability:   r.Instability,
		Comments:      r.Text,
		Avalanches:    make([]ReportedAvalanche, 0, len(r.Avalanches)),
	}
	for _, a := range r.Avalanches {
		out.Avalanches = append(out.Avalanches, ReportedAvalanche{
			Size:      a.Given.Size,
			Aspect:    a.Given.Aspect,
			Elevation: a.Given.Band,
			Trigger:   a.Given.Trigger,
			Problem:   a.Given.Problem,
		})
	}
	return out
}
