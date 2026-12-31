package sources

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"medi/internal/providers/avcan"
	"medi/internal/providers/nac"
)

// samples is not in a testdata folder because .dockerignore keeps those out of the image, which has the
// digest command.
//
//go:embed samples/*.json
var samples embed.FS

// SampleTime is a morning on which the recorded US forecast is current. A run over Recorded uses it as now.
var SampleTime = time.Date(2026, 12, 7, 12, 30, 0, 0, time.UTC)

// Recorded answers in place of both clients, from the samples folder. It never calls a host.
type Recorded struct{}

var (
	_ NAC   = Recorded{}
	_ AvCan = Recorded{}
)

// GetMapLayer returns the recorded map layer.
func (Recorded) GetMapLayer() (*nac.MapLayerResponse, error) {
	return sample[*nac.MapLayerResponse]("nac_map_layer.json")
}

// GetProducts returns a center's recorded list, or nothing for a center that has none.
func (Recorded) GetProducts(_ context.Context, centerID, _, _ string) ([]nac.Product, error) {
	products, err := sample[[]nac.Product]("nac_products_" + centerID + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return products, err
}

// GetProductByID returns a recorded forecast.
func (Recorded) GetProductByID(_ context.Context, id int) (*nac.Product, error) {
	return sample[*nac.Product](fmt.Sprintf("nac_product_%d.json", id))
}

// GetForecastProducts returns the recorded Canadian forecasts.
func (Recorded) GetForecastProducts() ([]avcan.PointForecastResponse, error) {
	return sample[[]avcan.PointForecastResponse]("avcan_products.json")
}

// GetForecastAreas returns the recorded outlines of those forecasts' zones.
func (Recorded) GetForecastAreas() (*avcan.AreasResponse, error) {
	return sample[*avcan.AreasResponse]("avcan_areas.json")
}

// GetForecastProductsAt returns the recorded Canadian forecasts that were valid at a time.
func (r Recorded) GetForecastProductsAt(_ context.Context, at time.Time) ([]avcan.PointForecastResponse, error) {
	products, err := r.GetForecastProducts()
	return slices.DeleteFunc(products, func(p avcan.PointForecastResponse) bool {
		return p.Report.DateIssued.After(at) || !p.Report.ValidUntil.After(at)
	}), err
}

func sample[T any](file string) (T, error) {
	var out T
	data, err := samples.ReadFile("samples/" + file)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}
