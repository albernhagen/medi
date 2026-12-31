package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"medi/internal/avalanche"
	"medi/internal/digest"
)

type fakeAvalancheService struct {
	forecast *avalanche.AvalancheForecast
	err      error
	calls    int
}

func (f *fakeAvalancheService) GetForecast(float64, float64) (*avalanche.AvalancheForecast, error) {
	f.calls++
	return f.forecast, f.err
}

func TestAvalancheLookupMapsTheServiceAnswers(t *testing.T) {
	published := time.Date(2026, 12, 26, 23, 30, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC)
	sourceDown := fmt.Errorf("%w: avalanche.org answered 503", avalanche.ErrSourceFailed)
	cases := map[string]struct {
		svc     *fakeAvalancheService
		want    digest.AvalancheForecast
		wantErr error
	}{
		"no zone":     {&fakeAvalancheService{err: avalanche.ErrNoZone}, digest.AvalancheForecast{}, digest.ErrNoAvalanche},
		"off-season":  {&fakeAvalancheService{err: avalanche.ErrOffSeason}, digest.AvalancheForecast{}, digest.ErrNoAvalanche},
		"no forecast": {&fakeAvalancheService{err: avalanche.ErrNoForecast}, digest.AvalancheForecast{}, digest.ErrAvalancheNone},
		"expired": {&fakeAvalancheService{forecast: &avalanche.AvalancheForecast{PublishedTime: published, ExpiresTime: expires, Expired: true}},
			digest.AvalancheForecast{Published: published, Expires: expires}, nil},
		"source down": {&fakeAvalancheService{err: sourceDown}, digest.AvalancheForecast{}, sourceDown},
		"current": {&fakeAvalancheService{forecast: &avalanche.AvalancheForecast{PublishedTime: published, ExpiresTime: expires}},
			digest.AvalancheForecast{Published: published, Expires: expires}, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := avalancheLookup{c.svc}.Forecast(context.Background(), 39.8, -105.8)
			if !errors.Is(err, c.wantErr) || (c.wantErr == nil && err != nil) || got != c.want {
				t.Fatalf("got %+v, %v; want %+v, %v", got, err, c.want, c.wantErr)
			}
			if errors.Is(err, digest.ErrNoAvalanche) && errors.Is(err, digest.ErrAvalancheNone) {
				t.Fatal("an answer is both no zone and no forecast")
			}
		})
	}
}

func TestAvalancheLookupGivenAStoppedRun_ThenItDoesNotCallTheService(t *testing.T) {
	svc := &fakeAvalancheService{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (avalancheLookup{svc}).Forecast(ctx, 39.8, -105.8); !errors.Is(err, context.Canceled) || svc.calls != 0 {
		t.Fatalf("err %v, calls %d", err, svc.calls)
	}
}
