package history

import (
	"context"
	"log/slog"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/summary"
)

// summaryDaysTimeout bounds reading the past days for one summary.
const summaryDaysTimeout = 20 * time.Second

// SummaryDays gives the AI summary its past days (MEDI-688, ADR-0308) from the service behind GET /history,
// under that service's daily cap. The API and the digest job both use it. It is here because this package
// imports internal/summary.
type SummaryDays struct {
	// Service is a *Service, or something that answers for one.
	Service interface {
		Get(ctx context.Context, latitude, longitude float64, from, to string) (*History, error)
	}
	Logger *slog.Logger
}

var _ summary.HistorySource = SummaryDays{}

// RecentDays implements summary.HistorySource.
func (s SummaryDays) RecentDays(latitude, longitude float64, from, to string) (*summary.RecentHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), summaryDaysTimeout)
	defer cancel()
	h, err := s.Service.Get(ctx, latitude, longitude, from, to)
	if err != nil {
		s.Logger.Error("the summary's past days could not be read; it goes without them", "error", err)
		return nil, err
	}
	out := &summary.RecentHistory{Days: make([]summary.PastDay, len(h.Days))}
	if h.Station != nil {
		out.Station = h.Station.Station.Name
	}
	for i, d := range h.Days {
		day := summary.PastDay{Date: d.Date, Avalanche: pastAvalanche(d.Avalanche)}
		if st := d.Station; st != nil {
			day.NewSnowIn, day.DepthIn, day.LowF, day.HighF = st.NewSnowIn, st.DepthIn, st.LowF, st.HighF
		}
		out.Days[i] = day
	}
	return out, nil
}

func pastAvalanche(a *Avalanches) *summary.PastAvalanche {
	if a == nil {
		return nil
	}
	out := &summary.PastAvalanche{Problems: make([]string, len(a.Problems)), ProblemsUnknown: a.ProblemsSkipped}
	for i, p := range a.Problems {
		out.Problems[i] = p.Name
	}
	if a.Today != nil {
		stored := func(b avalanchehistory.Band) (avalanche.DangerLevel, avalanche.BandDetail) {
			return avalanche.StoredBand(b.Level, b.Given)
		}
		out.Danger = &avalanche.DangerRating{Date: a.Today.Date}
		out.Danger.Upper, out.Danger.UpperDetail = stored(a.Today.Upper)
		out.Danger.Middle, out.Danger.MiddleDetail = stored(a.Today.Middle)
		out.Danger.Lower, out.Danger.LowerDetail = stored(a.Today.Lower)
	}
	return out
}
