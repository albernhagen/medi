package openmeteo

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
)

// modelsWithoutValues returns the models in modelVars, in that order, that have no value at all in a forecast
// body: every hourly and daily column for the model is missing, empty or all null. Open-Meteo leaves out the
// fields of a model that doesn't cover the point and still answers 200, and a model that has stopped running
// sends nulls; both show up here.
func modelsWithoutValues(body []byte) ([]string, error) {
	var columns struct {
		Hourly map[string]json.RawMessage `json:"hourly"`
		Daily  map[string]json.RawMessage `json:"daily"`
	}
	if err := json.Unmarshal(body, &columns); err != nil {
		return nil, err
	}
	hasValue := make(map[string]bool, len(modelVars))
	for _, section := range []map[string]json.RawMessage{columns.Hourly, columns.Daily} {
		for key, raw := range section {
			model, ok := modelOfColumn(key)
			if !ok || hasValue[model] {
				continue
			}
			hasValue[model] = columnHasValue(raw)
		}
	}
	var missing []string
	for _, model := range modelVars {
		if !hasValue[model] {
			missing = append(missing, model)
		}
	}
	return missing, nil
}

// modelOfColumn returns the model in modelVars whose suffix the column name ends with, such as
// "temperature_2m_gfs_seamless".
func modelOfColumn(key string) (string, bool) {
	for _, model := range modelVars {
		if strings.HasSuffix(key, "_"+model) {
			return model, true
		}
	}
	return "", false
}

// columnHasValue reports whether a JSON array holds at least one element that is not null.
func columnHasValue(raw json.RawMessage) bool {
	var values []json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return false
	}
	for _, v := range values {
		if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return true
		}
	}
	return false
}

// logModelsWithoutValues logs, once per answer from Open-Meteo, the models that sent no value at all, so a
// model that stops running is noticed. NBM missing is normal outside its area, so it is logged at info level,
// so is RRFS; any other model is a warning.
func logModelsWithoutValues(logger *slog.Logger, body []byte, latitude, longitude float64) {
	missing, err := modelsWithoutValues(body)
	if err != nil {
		return // GetForecast reports the decode error itself
	}
	var dead []string
	for _, model := range missing {
		if regionalModels[model] {
			logger.Info("open-meteo sent no values for a regional model: the point is outside its area",
				"model", model, "latitude", latitude, "longitude", longitude)
			continue
		}
		dead = append(dead, model)
	}
	if len(dead) > 0 {
		logger.Warn("open-meteo sent no values for some requested models",
			"models", strings.Join(dead, ","), "latitude", latitude, "longitude", longitude)
	}
}
