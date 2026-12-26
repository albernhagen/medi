package caic

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

const sampleProducts = `[{"id":"p-1","type":"regionaldiscussion","polygons":["a"],"areaId":"area-north",
"issueDateTime":"2026-12-25T23:30:00Z","expiryDateTime":"2026-12-26T23:30:00Z","publicTitle":"Northern Mountains",
"message":"<p>Invented words for a test.</p>","media":{"Images":[]}}]`

const sampleAreas = `{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"id":"area-north"},"bbox":[-107,39,-105,41],
"geometry":{"type":"MultiPolygon","coordinates":[[[[-107,39],[-105,39],[-105,41],[-107,41],[-107,39]],[[-106.2,39.8],[-105.8,39.8],[-105.8,40.2],[-106.2,40.2],[-106.2,39.8]]]]}}]}`

func testServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewClientWithBaseURL(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test (+https://example.org/contact)", srv.URL)
}

func TestGetRegionalDiscussions_SendsTheUserAgentAndQueryAndReadsTheList(t *testing.T) {
	var gotUA, gotQuery, gotPath string
	c := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotQuery, gotPath = r.UserAgent(), r.URL.RawQuery, r.URL.Path
		_, _ = w.Write([]byte(sampleProducts))
	})
	products, err := c.GetRegionalDiscussions()
	if err != nil {
		t.Fatal(err)
	}
	if gotUA != "medi-test (+https://example.org/contact)" || gotPath != ProductsPath ||
		gotQuery != "includeExpired=true&productType=regionaldiscussion" {
		t.Errorf("request: ua %q path %q query %q", gotUA, gotPath, gotQuery)
	}
	if len(products) != 1 || products[0].AreaID != "area-north" || products[0].PublicTitle != "Northern Mountains" ||
		products[0].ExpiryDateTime.Format("2006-01-02T15:04Z07:00") != "2026-12-26T23:30Z" {
		t.Errorf("products = %+v", products)
	}
}

func TestGetRegionalAreas_ReadsMultiPolygonsWithHoles(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != AreasPath {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(sampleAreas))
	})
	areas, err := c.GetRegionalAreas()
	if err != nil {
		t.Fatal(err)
	}
	if len(areas.Features) != 1 || areas.Features[0].Properties.ID != "area-north" {
		t.Fatalf("areas = %+v", areas)
	}
	g := areas.Features[0].Geometry
	if !g.Contains(39.5, -106.5) {
		t.Error("point inside the outline should be inside")
	}
	if g.Contains(40, -106) {
		t.Error("point inside the hole should be outside")
	}
	if g.Contains(42, -106) {
		t.Error("point north of the outline should be outside")
	}
}

func TestGetRegionalDiscussions_GivenARefusal_ThenAStatusError(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	_, err := c.GetRegionalDiscussions()
	var se *StatusError
	if !errors.As(err, &se) || se.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("err = %v", err)
	}
}

func TestGetRobots_GivenA404_ThenTheStatusWithNoError(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != RobotsPath {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not here"))
	})
	got, err := c.GetRobots()
	if err != nil || got.StatusCode != http.StatusNotFound || got.Body != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestGetRobots_GivenA200_ThenTheBody(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("User-agent: *\nDisallow:\n")) })
	got, err := c.GetRobots()
	if err != nil || got.StatusCode != http.StatusOK || got.Body != "User-agent: *\nDisallow:\n" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestGetRegionalAreas_GivenAnUnknownGeometry_ThenItHoldsNoPoint(t *testing.T) {
	c := testServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"features":[{"properties":{"id":"x"},"geometry":{"type":"Point","coordinates":[1,2]}}]}`))
	})
	areas, err := c.GetRegionalAreas()
	if err != nil {
		t.Fatal(err)
	}
	if areas.Features[0].Geometry.Contains(2, 1) {
		t.Error("a point geometry should hold no point")
	}
}
