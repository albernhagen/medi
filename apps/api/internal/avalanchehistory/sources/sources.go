// Package sources adapts the avalanche.org and Avalanche Canada clients to avalanchehistory's ports
// (MEDI-674, ADR-0246). Every answer is untrusted: texts and links are sanitised as the live forecast's are.
package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"medi/internal/avalanche"
	"medi/internal/avalanchehistory"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
)

// NAC is what US needs from avalanche.org's client.
type NAC interface {
	GetMapLayer() (*nac.MapLayerResponse, error)
	GetProducts(ctx context.Context, centerID, dateStart, dateEnd string) ([]nac.Product, error)
	GetProductByID(ctx context.Context, id int) (*nac.Product, error)
}

// AvCan is what Canada needs from Avalanche Canada's client.
type AvCan interface {
	GetForecastProducts() ([]avcan.PointForecastResponse, error)
	GetForecastAreas() (*avcan.AreasResponse, error)
	GetForecastProductsAt(ctx context.Context, at time.Time) ([]avcan.PointForecastResponse, error)
}

var (
	_ avalanchehistory.US     = US{}
	_ avalanchehistory.Canada = Canada{}
	_ avalanchehistory.Past   = Canada{}
	_ NAC                     = (*nac.Client)(nil)
	_ AvCan                   = (*avcan.Client)(nil)
)

// US reads the US centers' forecasts.
type US struct{ client NAC }

// NewUS returns a US over avalanche.org's client.
func NewUS(client NAC) US { return US{client: client} }

// Centers returns every center in the map layer, in its order, off-season ones too.
func (u US) Centers(ctx context.Context) ([]avalanchehistory.Center, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	layer, err := u.client.GetMapLayer()
	if err != nil {
		return nil, blocked(err)
	}
	var centers []avalanchehistory.Center
	for _, f := range layer.Features {
		p := f.Properties
		if p.CenterId == "" {
			continue
		}
		i := slices.IndexFunc(centers, func(c avalanchehistory.Center) bool { return c.ID == p.CenterId })
		if i < 0 {
			i = len(centers)
			centers = append(centers, avalanchehistory.Center{ID: p.CenterId, Name: strings.TrimSpace(p.Center)})
		}
		zone := avalanchehistory.Zone{ID: strconv.Itoa(f.Id), TimeZone: p.Timezone, URL: avalanche.HTTPURL(p.Link)}
		for _, ring := range f.Geometry.Coordinates() {
			zone.Outline = append(zone.Outline, [][][2]float64{ring})
		}
		centers[i].Zones = append(centers[i].Zones, zone)
	}
	if len(centers) == 0 {
		return nil, errors.New("the map layer names no center")
	}
	return centers, nil
}

// Forecasts returns a record for each zone on each published forecast. Other products, such as warnings
// and off-season summaries, are left out.
func (u US) Forecasts(ctx context.Context, center avalanchehistory.Center, from, to string) ([]avalanchehistory.Record, error) {
	products, err := u.client.GetProducts(ctx, center.ID, from, to)
	if err != nil {
		return nil, blocked(err)
	}
	var out []avalanchehistory.Record
	for _, p := range products {
		if p.ProductType != "forecast" || p.Status != "published" {
			continue
		}
		for _, z := range p.ForecastZone {
			out = append(out, usRecord(center, p, strconv.Itoa(z.Id), strings.TrimSpace(z.Name), avalanche.HTTPURL(z.Url)))
		}
	}
	return out, nil
}

// Problems returns the problems of one forecast.
func (u US) Problems(ctx context.Context, productID string) ([]avalanchehistory.Problem, error) {
	id, err := strconv.Atoi(productID)
	if err != nil {
		return nil, fmt.Errorf("%q is not a product ID", productID)
	}
	p, err := u.client.GetProductByID(ctx, id)
	if err != nil {
		return nil, blocked(err)
	}
	if p.Id != id {
		return nil, fmt.Errorf("asked for product %d, got %d", id, p.Id)
	}
	out := make([]avalanchehistory.Problem, 0, len(p.ForecastAvalancheProblems))
	for _, problem := range p.ForecastAvalancheProblems {
		out = append(out, avalanchehistory.Problem{
			Type: strconv.Itoa(problem.AvalancheProblemId), Name: problem.Name, Rank: problem.Rank,
			Likelihood: problem.Likelihood, Sizes: problem.Size, Locations: problem.Location,
		})
	}
	return out, nil
}

// usRecord is one zone's record of a US forecast. The map layer merges Colorado's small areas, so
// it lacks most of them: a zone it doesn't have takes the time zone and link of the center's first zone.
func usRecord(center avalanchehistory.Center, p nac.Product, zoneID, zoneName, link string) avalanchehistory.Record {
	var zone avalanchehistory.Zone
	if len(center.Zones) > 0 {
		zone = center.Zones[max(0, slices.IndexFunc(center.Zones, func(z avalanchehistory.Zone) bool { return z.ID == zoneID }))]
	}
	loc, zoneTime := location(zone.TimeZone)
	r := avalanchehistory.Record{
		Country: "US", CenterID: center.ID, CenterName: center.Name, ZoneID: zoneID, ZoneName: zoneName,
		ProductID: strconv.Itoa(p.Id), TimeZone: zoneTime,
		IssuedAt: p.PublishedTime, ValidFrom: firstTime(p.StartDate, p.PublishedTime), ValidUntil: firstTime(p.ExpiresTime, p.EndDate),
		SourceURL: link, BottomLine: avalanche.SanitizeHTML(p.BottomLine),
	}
	for _, fallback := range []string{zone.URL, avalanche.AvalancheOrgURL} {
		if r.SourceURL == "" {
			r.SourceURL = fallback
		}
	}
	first := usValidDay(r.ValidFrom.In(loc), r.ValidUntil.In(loc))
	r.ValidDay = first.Format(time.DateOnly)
	for _, d := range p.Danger {
		day := avalanchehistory.DangerDay{Upper: usBand(d.Upper), Middle: usBand(d.Middle), Lower: usBand(d.Lower)}
		day.Overall = highest(day)
		switch d.ValidDay {
		case "current":
			day.Date = r.ValidDay
			if given := avalanche.DangerLevel(p.DangerRating); given.Rated() {
				day.Overall = p.DangerRating
			}
		case "tomorrow":
			day.Date = first.AddDate(0, 0, 1).Format(time.DateOnly)
		}
		r.Danger = append(r.Danger, day)
	}
	return r
}

// usValidDay is the first day a US forecast is for; avalanche.org gives only its times. Centers issue in the
// morning for the same day, until the next morning at the latest, or late in the day for the next one, as
// Colorado does from 16:30 to 16:30. So a forecast is for the next day only when it starts at 15:00 or later
// and still holds at noon the next day. A midday update of a morning forecast stays on its own day.
func usValidDay(from, until time.Time) time.Time {
	noonNextDay := time.Date(from.Year(), from.Month(), from.Day()+1, 12, 0, 0, 0, from.Location())
	if from.Hour() >= 15 && !until.Before(noonNextDay) {
		return from.AddDate(0, 0, 1)
	}
	return from
}

func usBand(level int) avalanchehistory.Band {
	b := avalanchehistory.Band{Given: strconv.Itoa(level)}
	if avalanche.DangerLevel(level).Rated() {
		b.Level = level
	}
	return b
}

// Canada reads Avalanche Canada's forecasts.
type Canada struct{ client AvCan }

// NewCanada returns a Canada over Avalanche Canada's client.
func NewCanada(client AvCan) Canada { return Canada{client: client} }

// Forecasts returns a record for each zone's forecast.
func (c Canada) Forecasts(ctx context.Context) ([]avalanchehistory.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	products, err := c.client.GetForecastProducts()
	if err != nil {
		return nil, blocked(err)
	}
	return canadaRecords(products), nil
}

// pastHour is the UTC hour a past day is asked for: from noon in British Columbia to 16:30 in
// Newfoundland, when the day's own forecasts are in effect.
const pastHour = 20

// ForecastsOn returns a record for each forecast that was valid on a past day. A day with none, as early in
// the season, gives no records. An answer with a forecast issued later is an error: the date option is
// undocumented, and if it were dropped every day would answer with today's forecasts.
func (c Canada) ForecastsOn(ctx context.Context, day time.Time) ([]avalanchehistory.Record, error) {
	return c.forecastsAt(ctx, time.Date(day.Year(), day.Month(), day.Day(), pastHour, 0, 0, 0, time.UTC))
}

// forecastsAt returns a record for each forecast that was valid at a past time.
func (c Canada) forecastsAt(ctx context.Context, at time.Time) ([]avalanchehistory.Record, error) {
	products, err := c.client.GetForecastProductsAt(ctx, at)
	if err != nil {
		return nil, blocked(err)
	}
	records := canadaRecords(products)
	for _, r := range records {
		if r.IssuedAt.After(at) {
			return nil, fmt.Errorf("asked for the forecasts valid at %s, got one issued at %s",
				at.Format(time.RFC3339), r.IssuedAt.UTC().Format(time.RFC3339))
		}
	}
	return records, nil
}

func canadaRecords(products []avcan.PointForecastResponse) []avalanchehistory.Record {
	out := make([]avalanchehistory.Record, 0, len(products))
	for _, p := range products {
		if strings.TrimSpace(p.ID) != "" {
			out = append(out, canadaRecord(p))
		}
	}
	return out
}

// issuedDays is how many days before a day the US list starts. avalanche.org answered a one-day range with
// nothing on 2026-12-30.
const issuedDays = 3

// Published answers savedday.Published from the two sources.
type Published struct {
	US     US
	Canada Canada
}

// Issues returns the forecasts of one center around a day, with one call. For the US it is the center's list
// to the day after before, so that the last day is whole. For Canada, which publishes only the current forecasts, it is every center's as
// valid just before before.
func (p Published) Issues(ctx context.Context, country, centerID string, day, before time.Time) ([]avalanchehistory.Record, error) {
	if country == "CA" {
		return p.Canada.forecastsAt(ctx, before.Add(-time.Minute))
	}
	// The list names no time zone, and the center's zones are in the area's.
	center := avalanchehistory.Center{ID: centerID, Zones: []avalanchehistory.Zone{{TimeZone: day.Location().String()}}}
	return p.US.Forecasts(ctx, center, day.AddDate(0, 0, -issuedDays).Format(time.DateOnly), before.UTC().AddDate(0, 0, 1).Format(time.DateOnly))
}

// Outlines returns each zone's outline, by the area ID its forecast names.
func (c Canada) Outlines(ctx context.Context) (map[string]avalanchehistory.Outline, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	areas, err := c.client.GetForecastAreas()
	if err != nil {
		return nil, blocked(err)
	}
	if areas == nil || len(areas.Features) == 0 {
		return nil, errors.New("no forecast areas")
	}
	out := make(map[string]avalanchehistory.Outline, len(areas.Features))
	for i := range areas.Features {
		out[strings.TrimSpace(areas.Features[i].ID)] = areas.Features[i].Geometry.Polygons()
	}
	return out, nil
}

func canadaRecord(p avcan.PointForecastResponse) avalanchehistory.Record {
	report := p.Report
	loc, zoneTime := location(report.Timezone)
	r := avalanchehistory.Record{
		Country: "CA", CenterID: strings.TrimSpace(p.Owner.Value), CenterName: strings.TrimSpace(p.Owner.Display),
		ZoneID: strings.TrimSpace(p.Area.ID), ZoneName: strings.TrimSpace(report.Title), ProductID: p.ID, TimeZone: zoneTime,
		IssuedAt: report.DateIssued.Time, ValidFrom: report.DateIssued.Time, ValidUntil: report.ValidUntil.Time,
		SourceURL: avalanche.HTTPURL(p.URL), BottomLine: avalanche.SanitizeHTML(report.Highlights),
	}
	// The live forecast fills in a missing owner the same way; without a center the record can't be stored.
	if r.CenterID == "" {
		r.CenterID = avalanche.ZoneSourceAvalancheCanada
	}
	if r.CenterName == "" {
		r.CenterName = avalanche.AvalancheCanadaName
	}
	if r.SourceURL == "" {
		r.SourceURL = avalanche.AvalancheCanadaURL
	}
	for _, d := range report.DangerRatings {
		day := avalanchehistory.DangerDay{Upper: canadaBand(d.Ratings.Alp), Middle: canadaBand(d.Ratings.Tln), Lower: canadaBand(d.Ratings.Btl)}
		day.Overall = highest(day)
		if !d.Date.Value.IsZero() {
			day.Date = d.Date.Value.In(loc).Format(time.DateOnly)
		}
		if r.ValidDay == "" {
			r.ValidDay = day.Date
		}
		r.Danger = append(r.Danger, day)
	}
	if r.ValidDay == "" {
		r.ValidDay = r.IssuedAt.In(loc).Format(time.DateOnly)
	}
	for i, problem := range report.Problems {
		r.Problems = append(r.Problems, avalanchehistory.Problem{
			Type: problem.Type.Value, Name: strings.TrimSpace(problem.Type.Display), Rank: i + 1,
			Likelihood: problem.Data.Likelihood.Value,
			Sizes:      []string{string(problem.Data.ExpectedSize.Min), string(problem.Data.ExpectedSize.Max)},
			Locations:  avalanche.CanadaProblemLocations(problem),
		})
	}
	return r
}

func canadaBand(b avcan.BandRating) avalanchehistory.Band {
	level, _ := avalanche.CanadaBand(b)
	return avalanchehistory.Band{Level: int(level), Given: b.Rating.Value}
}

func highest(d avalanchehistory.DangerDay) int {
	return max(d.Upper.Level, d.Middle.Level, d.Lower.Level)
}

// location loads a time zone, or UTC when the source names none that is known, and says which it is.
func location(name string) (*time.Location, string) {
	if loc, err := time.LoadLocation(name); err == nil && name != "" {
		return loc, name
	}
	return time.UTC, "UTC"
}

// firstTime returns a, or b when a is missing.
func firstTime(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	return a
}

// blocked marks a client's error as avalanchehistory.ErrBlocked when the source answered 403 or 429.
func blocked(err error) error {
	status := 0
	var us *nac.StatusError
	var canada *avcan.StatusError
	switch {
	case errors.As(err, &us):
		status = us.Status
	case errors.As(err, &canada):
		status = canada.Status
	}
	if status == http.StatusForbidden || status == http.StatusTooManyRequests {
		return fmt.Errorf("%w: %w", avalanchehistory.ErrBlocked, err)
	}
	return err
}
