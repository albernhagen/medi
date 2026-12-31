package nac

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestClientSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test (https://example.org/contact)")
	c.baseURL = srv.URL
	// The decoded result doesn't matter; the header the server saw does.
	_, _ = c.GetMapLayer()

	if got != "medi-test (https://example.org/contact)" {
		t.Errorf("User-Agent = %q", got)
	}
}

func TestClientRejectsOversizedForecast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"author":"`))
		_, _ = w.Write(make([]byte, maxForecastBytes))
		_, _ = w.Write([]byte(`"}`))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	if _, err := c.GetForecast("CAIC", 1); err == nil {
		t.Fatal("expected an error for a forecast body over the cap")
	}
}

func TestClientAsksForTheWarningTheMapNames(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.String()
		// Made up: nulls must decode as "none", so a missing expiry or text doesn't fail the answer.
		_, _ = w.Write([]byte(`{"id":7,"product_type":"warning","expires_time":null,"bottom_line":"<p>Stay out.</p>","hazard_discussion":null}`))
	}))
	defer srv.Close()

	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	c.baseURL = srv.URL
	resp, err := c.GetWarning("CAIC", 2690, "warning&x=1")
	if err != nil {
		t.Fatal(err)
	}
	if want := "/v2/public/product?center_id=CAIC&type=warning%26x%3D1&zone_id=2690"; got != want {
		t.Errorf("asked %q, want %q", got, want)
	}
	if resp.Id != 7 || resp.ProductType != "warning" || !resp.ExpiresTime.IsZero() || resp.BottomLine != "<p>Stay out.</p>" || resp.HazardDiscussion != "" {
		t.Errorf("answer = %+v", resp)
	}
}

func TestClientHasTimeout(t *testing.T) {
	c := NewClient(slog.New(slog.NewTextHandler(io.Discard, nil)), "medi-test")
	if c.httpClient.Timeout != requestTimeout {
		t.Errorf("Timeout = %v, want %v", c.httpClient.Timeout, requestTimeout)
	}
}

// samples holds the answers quoted in MEDI-674 for the product list and the product by its ID.
const samples = "../../avalanchehistory/sources/samples/"

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(slog.New(slog.DiscardHandler), "medi-test")
	c.baseURL = srv.URL
	return c
}

func TestClientListsACentersProductsAndGetsOneByID(t *testing.T) {
	var asked, agent string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		asked, agent = r.URL.String(), r.Header.Get("User-Agent")
		file := "nac_product_186689.json"
		if r.URL.Path == "/v2/public/products" {
			file = "nac_products_CAIC.json"
		}
		body, err := os.ReadFile(samples + file)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(body)
	})
	products, err := c.GetProducts(context.Background(), "CAIC", "2026-11-30", "2026-12-07")
	if err != nil || len(products) != 1 {
		t.Fatalf("products = %+v, %v", products, err)
	}
	if want := "/v2/public/products?avalanche_center_id=CAIC&date_end=2026-12-07&date_start=2026-11-30"; asked != want || agent != "medi-test" {
		t.Errorf("asked %q as %q, want %q", asked, agent, want)
	}
	if p := products[0]; p.Id != 186689 || p.StartDate.IsZero() || p.DangerRating != 2 || len(p.Danger) != 2 || p.ForecastZone[0].Id != 2720 || p.ForecastAvalancheProblems != nil {
		t.Errorf("listed = %+v", p)
	}
	product, err := c.GetProductByID(context.Background(), 186689)
	if err != nil || asked != "/v2/public/product/186689" {
		t.Fatalf("asked %q, err %v", asked, err)
	}
	if len(product.ForecastAvalancheProblems) != 1 || product.ForecastAvalancheProblems[0].Name != "Persistent Slab" {
		t.Errorf("product = %+v", product)
	}
}

func TestClientLeavesOutAProductItCantRead(t *testing.T) {
	body := `[{"id":1,"product_type":"forecast"},{"id":"two"}]`
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
	if got, err := c.GetProducts(context.Background(), "C", "", ""); err != nil || len(got) != 1 || got[0].Id != 1 {
		t.Errorf("products = %+v, %v; want the first", got, err)
	}
	// A changed layout must not read as a center with no forecast.
	body = `[{"id":"one"},{"id":"two"}]`
	if _, err := c.GetProducts(context.Background(), "C", "", ""); err == nil {
		t.Error("none could be read: want an error")
	}
}

func TestClientErrorsCarryTheStatus(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "slow down")
	})
	_, mapLayer := c.GetMapLayer()
	_, list := c.GetProducts(context.Background(), "C", "", "")
	_, product := c.GetProductByID(context.Background(), 1)
	_, forecast := c.GetForecast("C", 1)
	for call, err := range map[string]error{"map layer": mapLayer, "list": list, "product": product, "forecast": forecast} {
		var status *StatusError
		if !errors.As(err, &status) || status.Status != http.StatusTooManyRequests || err.Error() != "fetch returned status 429: slow down" {
			t.Errorf("%s: err = %v", call, err)
		}
	}
}
