package avalanche

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"medi/internal/providers/avcan"
	"medi/internal/timezone"
	"medi/internal/ttlcache"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CanadaReportsProvider fetches every public report Avalanche Canada has in Canada from a day on
// (YYYY-MM-DD). The reports carry no user id or username.
type CanadaReportsProvider interface {
	GetSubmissions(fromDate string) ([]avcan.Submission, error)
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
	submitted  time.Time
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
	// ReportsRadiusKm is how far from the point a report may be.
	ReportsRadiusKm = 50
	// ReportsDays is how many days back a report may be.
	ReportsDays = 7
	// MaxReportsShown caps the reports returned; Total still counts them all.
	MaxReportsShown = 20
	// reportsTTL is how long the list for all of Canada is kept.
	reportsTTL = 30 * time.Minute
	// reportsKey is the one cache key: one answer covers all of Canada.
	reportsKey = "canada"
	// earthRadiusKm is the mean Earth radius.
	earthRadiusKm = 6371.0
	kmPerMile     = 1.609344
)

type reportsService struct {
	provider CanadaReportsProvider
	tz       TimezoneProvider
	logger   *slog.Logger
	now      func() time.Time
	cache    *ttlcache.Cache[[]avcan.Submission]
}

// NewReportsService creates the public reports service on the real Avalanche Canada client. tz
// decides whether a point is in Canada.
func NewReportsService(logger *slog.Logger, userAgent string, tz TimezoneProvider) ReportsService {
	return NewReportsServiceWithProviders(logger, avcan.NewClient(logger, userAgent), tz, time.Now)
}

// NewReportsServiceWithProviders creates the public reports service on any source and clock. Tests
// pass fakes.
func NewReportsServiceWithProviders(
	logger *slog.Logger,
	provider CanadaReportsProvider,
	tz TimezoneProvider,
	now func() time.Time,
) ReportsService {
	return &reportsService{
		provider: provider,
		tz:       tz,
		logger:   logger.With("component", "avalanche-reports-service"),
		now:      now,
		cache:    ttlcache.New[[]avcan.Submission](1),
	}
}

// GetPublicReports lists the reports within ReportsRadiusKm and ReportsDays of a point. A point
// that isn't known to be in Canada gets an empty list, and Avalanche Canada is not asked. Errors:
// ErrInvalidLatitude or ErrInvalidLongitude for bad input; ErrSourceFailed when Avalanche Canada
// fails.
func (s *reportsService) GetPublicReports(latitude, longitude float64) (*PublicReports, error) {
	if math.IsNaN(latitude) || latitude < -90 || latitude > 90 {
		return nil, ErrInvalidLatitude
	}
	if math.IsNaN(longitude) || longitude < -180 || longitude > 180 {
		return nil, ErrInvalidLongitude
	}
	empty := &PublicReports{Reports: []PublicReport{}}
	if !s.inCanada(latitude, longitude) {
		return empty, nil
	}

	now := s.now().UTC()
	from := now.AddDate(0, 0, -ReportsDays).Format(time.DateOnly)
	all, err := s.cache.Load(reportsKey, now,
		func() ([]avcan.Submission, error) {
			list, err := s.provider.GetSubmissions(from)
			if err == nil && list == nil {
				err = errors.New("empty Avalanche Canada answer")
			}
			return list, err
		},
		func(_ []avcan.Submission, err error) time.Duration {
			if err != nil {
				return retryTTL
			}
			return reportsTTL
		})
	if err != nil {
		s.logger.Error("failed to get avalanche canada public reports", "error", err)
		return nil, fmt.Errorf("%w: failed to get Avalanche Canada public reports: %w", ErrSourceFailed, err)
	}
	return nearbyReports(all, latitude, longitude, from, now.Format(time.DateOnly)), nil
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

// nearbyReports keeps the reports within ReportsRadiusKm of the point, dated from to today (both
// YYYY-MM-DD in UTC, which no Canadian day is ahead of), newest first, at most MaxReportsShown. A report with no usable position or date is left out.
func nearbyReports(all []avcan.Submission, latitude, longitude float64, from, today string) *PublicReports {
	found := []PublicReport{}
	for _, sub := range all {
		lat, errLat := strconv.ParseFloat(strings.TrimSpace(string(sub.Location.Latitude)), 64)
		lon, errLon := strconv.ParseFloat(strings.TrimSpace(string(sub.Location.Longitude)), 64)
		if errLat != nil || errLon != nil || math.IsNaN(lat) || math.IsNaN(lon) {
			continue
		}
		km := distanceKm(latitude, longitude, lat, lon)
		if km > ReportsRadiusKm {
			continue
		}
		submitted, _ := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(sub.SubmissionDatetime)))
		date := reportDate(sub.Date, submitted, today)
		if date == "" || date < from {
			continue
		}
		found = append(found, toPublicReport(sub, date, km, submitted))
	}
	slices.SortStableFunc(found, func(a, b PublicReport) int {
		return cmp.Or(
			strings.Compare(b.Date, a.Date),
			b.submitted.Compare(a.submitted),
			strings.Compare(a.ID, b.ID),
		)
	})
	total := len(found)
	if len(found) > MaxReportsShown {
		found = found[:MaxReportsShown]
	}
	return &PublicReports{Reports: found, Total: total}
}

// reportDate is the observation's day, or the day it was posted when that is missing, odd or after
// today: a stranger types the day, and a wrong one must not stay on top as the newest. "" when
// neither is usable.
func reportDate(date string, submitted time.Time, today string) string {
	if d, err := time.Parse(time.DateOnly, strings.TrimSpace(date)); err == nil {
		if day := d.Format(time.DateOnly); day <= today {
			return day
		}
	}
	if submitted.IsZero() {
		return ""
	}
	if day := submitted.UTC().Format(time.DateOnly); day <= today {
		return day
	}
	return ""
}

func toPublicReport(sub avcan.Submission, date string, km float64, submitted time.Time) PublicReport {
	r := PublicReport{
		ID:            sub.SubmissionID,
		Date:          date,
		DistanceMiles: math.Round(km/kmPerMile*10) / 10,
		Title:         strings.TrimSpace(sub.Title),
		Region:        strings.TrimSpace(sub.Region),
		Activities:    codes(sub.Activities),
		SawAvalanche:  strings.EqualFold(strings.TrimSpace(sub.SawAvalanche), "yes"),
		Instability:   codes(sub.Instability),
		Comments:      strings.TrimSpace(strings.ReplaceAll(sub.Comments, "\r\n", "\n")),
		Avalanches:    []ReportedAvalanche{},
		submitted:     submitted,
	}
	for _, a := range sub.Avalanches {
		r.Avalanches = append(r.Avalanches, ReportedAvalanche{
			Size:      strings.TrimSpace(string(a.Size)),
			Aspect:    strings.Join(codes(a.Aspect), ", "),
			Elevation: strings.TrimSpace(a.Elevation),
			Trigger:   strings.Join(codes(a.StartedBy), ", "),
			Problem:   strings.TrimSpace(a.Problem),
		})
	}
	return r
}

// codes trims each code and drops the blank ones. Never nil, so the JSON answer has a list.
func codes(in []string) []string {
	out := []string{}
	for _, c := range in {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// distanceKm is the great-circle distance between two points.
func distanceKm(lat1, lon1, lat2, lon2 float64) float64 {
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusKm * math.Asin(math.Min(1, math.Sqrt(a)))
}
