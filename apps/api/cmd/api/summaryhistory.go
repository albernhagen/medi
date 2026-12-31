package main

import (
	"context"
	"log/slog"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/history"
	"medi/internal/summary"
)

// summaryHistory gives the AI summary its past days (MEDI-688, ADR-0308) from the service behind GET /history,
// under that service's daily cap. It is here because internal/history imports internal/summary.
type summaryHistory struct {
	service HistoryService
	logger  *slog.Logger
}

// RecentDays implements summary.HistorySource.
func (s summaryHistory) RecentDays(latitude, longitude float64, from, to string) (*summary.RecentHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), historyTimeout)
	defer cancel()
	h, err := s.service.Get(ctx, latitude, longitude, from, to)
	if err != nil {
		s.logger.Error("the summary's past days could not be read; it goes without them", "error", err)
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

func pastAvalanche(a *history.Avalanches) *summary.PastAvalanche {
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
