package sources_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"medi/internal/avalanchehistory"
	"medi/internal/avalanchehistory/sources"
	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
)

func read[T any](t *testing.T, path string) T {
	t.Helper()
	var out T
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// fakeNAC answers with one center's products.
type fakeNAC struct {
	sources.Recorded
	products []nac.Product
	err      error
}

func (f fakeNAC) GetMapLayer() (*nac.MapLayerResponse, error) { return nil, f.err }
func (f fakeNAC) GetProducts(context.Context, string, string, string) ([]nac.Product, error) {
	return f.products, f.err
}
func (f fakeNAC) GetProductByID(context.Context, int) (*nac.Product, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &f.products[0], nil
}
func (f fakeNAC) GetForecastProducts() ([]avcan.PointForecastResponse, error) { return nil, f.err }
func (f fakeNAC) GetForecastAreas() (*avcan.AreasResponse, error)             { return nil, f.err }
func (f fakeNAC) GetForecastProductsAt(context.Context, time.Time) ([]avcan.PointForecastResponse, error) {
	return nil, f.err
}

func band(level int, given string) avalanchehistory.Band {
	return avalanchehistory.Band{Level: level, Given: given}
}

func TestUS_GivenTheRecordedList_ThenARecordAsIssued(t *testing.T) {
	ctx := context.Background()
	us := sources.NewUS(sources.Recorded{})
	centers, err := us.Centers(ctx)
	if err != nil || len(centers) != 2 || centers[1].ID != "CAIC" || centers[1].Name != "Colorado Avalanche Information Center" {
		t.Fatalf("centers = %+v, %v", centers, err)
	}
	if empty, err := us.Forecasts(ctx, centers[0], "", ""); err != nil || len(empty) != 0 {
		t.Errorf("a center with no forecast: %v, %v", empty, err)
	}
	records, err := us.Forecasts(ctx, centers[1], "", "")
	if err != nil || len(records) != 1 {
		t.Fatalf("records = %+v, %v", records, err)
	}
	// Issued at 16:30 in Colorado, so it is for the next day. The map layer has no zone 2720: the time
	// zone and link are the center's.
	want := avalanchehistory.Record{
		Country: "US", CenterID: "CAIC", CenterName: "Colorado Avalanche Information Center",
		ZoneID: "2720", ZoneName: "Battlement Mesa", ProductID: "186689", ValidDay: "2026-12-07", TimeZone: "America/Denver",
		IssuedAt: records[0].IssuedAt, ValidFrom: records[0].IssuedAt, ValidUntil: records[0].ValidUntil,
		SourceURL: "https://avalanche.state.co.us/", BottomLine: "<p>…</p>",
		Danger: []avalanchehistory.DangerDay{
			{Date: "2026-12-07", Overall: 2, Upper: band(2, "2"), Middle: band(2, "2"), Lower: band(1, "1")},
			{Date: "2026-12-08", Overall: 2, Upper: band(2, "2"), Middle: band(2, "2"), Lower: band(1, "1")},
		},
	}
	if !reflect.DeepEqual(records[0], want) {
		t.Errorf("record = %+v\nwant %+v", records[0], want)
	}
	if id := records[0].ID(); id != "US_CAIC_2720_2026-12-07_20261206T233000Z" || !records[0].ValidUntil.Equal(records[0].IssuedAt.Add(24*time.Hour)) {
		t.Errorf("id = %s, valid until %v", id, records[0].ValidUntil)
	}

	problems, err := us.Problems(ctx, "186689")
	if want := []avalanchehistory.Problem{{Type: "4", Name: "Persistent Slab", Rank: 1, Likelihood: "possible",
		Sizes: []string{"1.0", "2.0"}, Locations: []string{"west middle", "north upper"}}}; err != nil || !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %+v, %v; want %+v", problems, err, want)
	}
	if _, err := us.Problems(ctx, "1"); err == nil {
		t.Error("a forecast that isn't there: want an error")
	}
}

// The recorded answer of the live forecast's route has the same fields. It covers nine of Colorado's areas.
func TestUS_GivenAForecastSharedByNineZones_ThenARecordForEach(t *testing.T) {
	product := read[nac.Product](t, "../../avalanche/testdata/nac_forecast_response.json")
	us := sources.NewUS(fakeNAC{products: []nac.Product{product}})
	records, err := us.Forecasts(context.Background(), avalanchehistory.Center{ID: "CAIC", Zones: []avalanchehistory.Zone{{ID: "2747", TimeZone: "America/Denver"}}}, "", "")
	if err != nil || len(records) != 9 {
		t.Fatalf("got %d records, %v; want 9", len(records), err)
	}
	ids := map[string]bool{}
	for _, r := range records {
		ids[r.ID()] = true
		// The answer has no start or end date and no overall danger, so its other fields stand in.
		if r.ValidDay != "2026-02-20" || r.ProductID != "180862" || r.ZoneName == "" || !r.ValidFrom.Equal(r.IssuedAt) ||
			len(r.Danger) != 2 || r.Danger[0].Overall != 4 || r.Danger[0].Lower != band(3, "3") {
			t.Errorf("record = %+v", r)
		}
	}
	if len(ids) != 9 {
		t.Errorf("%d distinct IDs, want 9", len(ids))
	}
	problems, err := us.Problems(context.Background(), "180862")
	if err != nil || len(problems) != 2 || problems[1].Name != "Wind Slab" || problems[1].Rank != 2 || len(problems[0].Locations) != 12 {
		t.Errorf("problems = %+v, %v", problems, err)
	}
}

func TestUS_ValidDayTextsAndOtherProducts(t *testing.T) {
	issued := func(value string) time.Time {
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	center := avalanchehistory.Center{ID: "C", Zones: []avalanchehistory.Zone{{ID: "1", TimeZone: "America/Los_Angeles", URL: "https://example.org/zone"}}}
	product := func(from, until string) nac.Product {
		var p nac.Product
		if err := json.Unmarshal([]byte(`{"id":5,"product_type":"forecast","status":"published","danger_rating":-1,
			"bottom_line":"<p onclick=\"x()\">Stay<script>x()</script> out.</p>","forecast_zone":[{"id":1,"name":" One ","url":"javascript:x()"}],
			"danger":[{"lower":null,"middle":-1,"upper":3,"valid_day":"current"},{"lower":0,"middle":0,"upper":0,"valid_day":"later"}]}`), &p); err != nil {
			t.Fatal(err)
		}
		p.PublishedTime, p.ExpiresTime = issued(from), issued(until)
		return p
	}
	for name, tc := range map[string]struct{ from, until, want string }{
		"morning":                       {"2026-12-07T07:00:00-08:00", "2026-12-08T07:00:00-08:00", "2026-12-07"},
		"evening":                       {"2026-12-06T18:00:00-08:00", "2026-12-07T18:00:00-08:00", "2026-12-07"},
		"afternoon, expiring that day":  {"2026-12-07T13:00:00-08:00", "2026-12-07T19:00:00-08:00", "2026-12-07"},
		"midday update, same expiry":    {"2026-12-07T13:00:00-08:00", "2026-12-08T07:00:00-08:00", "2026-12-07"},
		"midday update, for 24 hours":   {"2026-12-07T13:00:00-08:00", "2026-12-08T13:00:00-08:00", "2026-12-07"},
		"evening update, same expiry":   {"2026-12-07T17:00:00-08:00", "2026-12-08T07:00:00-08:00", "2026-12-07"},
		"evening, already the next UTC": {"2026-12-06T17:00:00-08:00", "2026-12-08T17:00:00-08:00", "2026-12-07"},
	} {
		records, err := sources.NewUS(fakeNAC{products: []nac.Product{product(tc.from, tc.until)}}).Forecasts(context.Background(), center, "", "")
		if err != nil || len(records) != 1 || records[0].ValidDay != tc.want {
			t.Errorf("%s: records = %+v, %v; want day %s", name, records, err, tc.want)
			continue
		}
		r := records[0]
		if r.BottomLine != "<p>Stay out.</p>" || r.ZoneName != "One" || r.SourceURL != "https://example.org/zone" {
			t.Errorf("%s: record = %+v", name, r)
		}
		if want := (avalanchehistory.DangerDay{Date: tc.want, Overall: 3, Upper: band(3, "3"), Middle: band(0, "-1"), Lower: band(0, "0")}); r.Danger[0] != want {
			t.Errorf("%s: danger = %+v, want %+v", name, r.Danger[0], want)
		}
		if r.Danger[1].Date != "" || r.Danger[1].Overall != 0 {
			t.Errorf("%s: a day avalanche.org doesn't place = %+v", name, r.Danger[1])
		}
	}

	warning, draft := product("2026-12-07T07:00:00-08:00", "2026-12-08T07:00:00-08:00"), product("2026-12-07T07:00:00-08:00", "2026-12-08T07:00:00-08:00")
	warning.ProductType, draft.Status = "warning", "draft"
	if records, err := sources.NewUS(fakeNAC{products: []nac.Product{warning, draft}}).Forecasts(context.Background(), center, "", ""); err != nil || len(records) != 0 {
		t.Errorf("a warning and a draft gave %+v, %v", records, err)
	}
}

func TestCanada_GivenTheRecordedAnswer_ThenARecordForEveryZone(t *testing.T) {
	records, err := sources.NewCanada(sources.Recorded{}).Forecasts(context.Background())
	if err != nil || len(records) != 5 {
		t.Fatalf("got %d records, %v; want 5", len(records), err)
	}
	byName := map[string]avalanchehistory.Record{}
	for _, r := range records {
		name, _, _ := strings.Cut(r.ZoneName, "-")
		byName[name] = r
		if r.Country != "CA" || len(r.Danger) != 3 || r.ValidDay != r.Danger[0].Date || !strings.HasPrefix(r.SourceURL, "https://avalanche.ca/forecasts/") || r.BottomLine == "" {
			t.Errorf("record = %+v", r)
		}
	}
	early := byName["Corner Brook"]
	if early.ValidDay != "2026-11-26" || early.Danger[0].Upper != band(0, "earlyseason") || early.Danger[0].Overall != 0 || len(early.Problems) != 0 {
		t.Errorf("early season = %+v", early)
	}
	if d := byName["Haines Pass"].Danger[0]; d.Lower != band(0, "norating") {
		t.Errorf("no rating = %+v", d)
	}
	glacier := byName["Glacier"]
	if glacier.CenterID != "parks-glacier" || glacier.ValidDay != "2026-12-29" || glacier.TimeZone != "America/Vancouver" ||
		glacier.Danger[0].Upper != band(3, "considerable") || glacier.Danger[2].Date != "2026-12-31" || len(glacier.Problems) != 3 {
		t.Errorf("Glacier = %+v", glacier)
	}
	p := glacier.Problems[0]
	if p.Type == "" || p.Name == "" || p.Rank != 1 || p.Likelihood == "" || len(p.Sizes) != 2 || p.Sizes[0] == "" || len(p.Locations) == 0 {
		t.Errorf("problem = %+v", p)
	}

	// The whole recorded answer, 25 zones, gives 25 records.
	all := read[[]avcan.PointForecastResponse](t, "../../avalanche/testdata/avcan_products_response.json")
	records, err = sources.NewCanada(products(all)).Forecasts(context.Background())
	ids := map[string]bool{}
	for _, r := range records {
		ids[r.ID()] = true
	}
	if err != nil || len(ids) != 25 {
		t.Errorf("%d distinct records, %v; want 25", len(ids), err)
	}
}

func TestCanada_GivenAForecastWithNoOwner_ThenItsCenterIsAvalancheCanada(t *testing.T) {
	recorded := read[[]avcan.PointForecastResponse](t, "samples/avcan_products.json")
	for name, blank := range map[string]string{"empty": "", "spaces": "  "} {
		product := recorded[0]
		product.Owner.Value, product.Owner.Display = blank, blank
		records, err := sources.NewCanada(products{product}).Forecasts(context.Background())
		if err != nil || len(records) != 1 || records[0].CenterID != "avalanche-canada" || records[0].CenterName != "Avalanche Canada" {
			t.Errorf("%s owner: records = %+v, %v; want the center avalanche-canada, Avalanche Canada", name, records, err)
		}
	}
}

func TestOutlines_GivenTheRecordedAnswers_ThenEveryZoneHasOne(t *testing.T) {
	ctx := context.Background()
	canada := sources.NewCanada(sources.Recorded{})
	records, err := canada.Forecasts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	outlines, err := canada.Outlines(ctx)
	if err != nil || len(outlines) != len(records) {
		t.Fatalf("%d outlines, %v; want %d", len(outlines), err, len(records))
	}
	for _, r := range records {
		if o := outlines[r.ZoneID]; len(o) == 0 || len(o[0]) == 0 || len(o[0][0]) < 4 {
			t.Errorf("%s has no outline", r.ZoneName)
		}
	}
	centers, err := sources.NewUS(sources.Recorded{}).Centers(ctx)
	if err != nil || len(centers) == 0 {
		t.Fatal(centers, err)
	}
	for _, c := range centers {
		if o := c.Zones[0].Outline; len(o) != 1 || len(o[0]) != 1 || len(o[0][0]) < 4 {
			t.Errorf("%s: outline = %v", c.ID, o)
		}
	}
	if _, err := sources.NewCanada(fakeNAC{}).Outlines(ctx); err == nil {
		t.Error("no areas: want an error, not an empty map")
	}
}

type products []avcan.PointForecastResponse

func (p products) GetForecastAreas() (*avcan.AreasResponse, error) { return nil, nil }

func (p products) GetForecastProducts() ([]avcan.PointForecastResponse, error) { return p, nil }
func (p products) GetForecastProductsAt(context.Context, time.Time) ([]avcan.PointForecastResponse, error) {
	return p, nil
}

func TestCanada_ForecastsOn_GivesTheRecordsTheNightlyRunWouldHaveSaved(t *testing.T) {
	ctx := context.Background()
	// Recorded without a date on 2026-12-29. A dated answer has the same layout (MEDI-680).
	canada := sources.NewCanada(products(read[[]avcan.PointForecastResponse](t, "../../avalanche/testdata/avcan_products_response.json")))
	nightly, err := canada.Forecasts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := canada.ForecastsOn(ctx, time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	if err != nil || len(got) != 25 || !reflect.DeepEqual(got, nightly) {
		t.Errorf("got %d records, %v; want the nightly run's 25", len(got), err)
	}
	// The same answer for an earlier day means the date was ignored: nothing may be stored for that day.
	if got, err := canada.ForecastsOn(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Errorf("today's forecasts for a past day gave %d records, want an error", len(got))
	}
	if got, err := sources.NewCanada(products(nil)).ForecastsOn(ctx, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)); err != nil || len(got) != 0 {
		t.Errorf("a day with no forecast = %v, %v; want no records and no error", got, err)
	}
}

func TestRecorded_GivesOnlyTheForecastsValidOnThatDay(t *testing.T) {
	for day, want := range map[int]int{1: 1, 15: 2, 29: 5} {
		got, err := sources.NewCanada(sources.Recorded{}).ForecastsOn(context.Background(), time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC))
		if err != nil || len(got) != want {
			t.Errorf("2026-12-%02d: %d records, %v; want %d", day, len(got), err, want)
		}
	}
}

func TestBlock_IsA403Or429FromEitherSource(t *testing.T) {
	ctx := context.Background()
	for status, want := range map[int]bool{403: true, 429: true, 401: false, 404: false, 500: false} {
		us := sources.NewUS(fakeNAC{err: &nac.StatusError{Status: status}})
		_, centers := us.Centers(ctx)
		_, forecasts := us.Forecasts(ctx, avalanchehistory.Center{ID: "C"}, "", "")
		_, problems := us.Problems(ctx, "1")
		_, canada := sources.NewCanada(fakeNAC{err: &avcan.StatusError{Status: status}}).Forecasts(ctx)
		_, outlines := sources.NewCanada(fakeNAC{err: &avcan.StatusError{Status: status}}).Outlines(ctx)
		_, past := sources.NewCanada(fakeNAC{err: &avcan.StatusError{Status: status}}).ForecastsOn(ctx, sources.SampleTime)
		for call, err := range map[string]error{"centers": centers, "forecasts": forecasts, "problems": problems, "canada": canada, "canada past": past, "outlines": outlines} {
			if err == nil || errors.Is(err, avalanchehistory.ErrBlocked) != want {
				t.Errorf("%s answered %d: err = %v, want a block: %v", call, status, err, want)
			}
		}
	}
}

// asked notes what the clients were asked for, and answers with the recorded forecasts.
type asked struct {
	sources.Recorded
	from, to string
	at       time.Time
}

func (a *asked) GetProducts(ctx context.Context, centerID, from, to string) ([]nac.Product, error) {
	a.from, a.to = from, to
	return a.Recorded.GetProducts(ctx, centerID, from, to)
}

func (a *asked) GetForecastProductsAt(ctx context.Context, at time.Time) ([]avcan.PointForecastResponse, error) {
	a.at = at
	return a.Recorded.GetForecastProductsAt(ctx, at)
}

func TestPublished_Issues(t *testing.T) {
	denver, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	client := &asked{}
	published := sources.Published{US: sources.NewUS(client), Canada: sources.NewCanada(client)}
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, denver)
	records, err := published.Issues(context.Background(), "US", "CAIC", day, time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC))
	if err != nil || len(records) == 0 || client.from != "2026-12-04" || client.to != "2026-12-08" {
		t.Fatalf("%d records, %v, from %s to %s; want some, from 2026-12-04 to 2026-12-08", len(records), err, client.from, client.to)
	}
	// The list names no time zone: the days are read in the area's, where 16:30 on the 6th is for the 7th.
	if r := records[0]; r.ValidDay != "2026-12-07" || r.TimeZone != "America/Denver" || r.ZoneID != "2720" {
		t.Errorf("zone %s for %s in %s, want 2720 for 2026-12-07 in America/Denver", r.ZoneID, r.ValidDay, r.TimeZone)
	}
	before := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	records, err = published.Issues(context.Background(), "CA", "avalanche-canada", day, before)
	if err != nil || len(records) == 0 || !client.at.Equal(before.Add(-time.Minute)) {
		t.Errorf("%d Canadian records, %v, asked at %v; want some, asked a minute before %v", len(records), err, client.at, before)
	}
}
