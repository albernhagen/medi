package nohrsc

import "encoding/json"

// serviceError is how ArcGIS reports a failure in a JSON answer, often with status 200.
type serviceError struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// identifyResponse is the answer of /identify: the asked layer's value at a point. The list may be empty
// outside the grid.
type identifyResponse struct {
	serviceError
	Results []struct {
		Attributes map[string]json.RawMessage `json:"attributes"`
	} `json:"results"`
}

// footprintResponse is the answer of /{layer}/query on a footprint layer. The time is in epoch milliseconds.
type footprintResponse struct {
	serviceError
	Features []struct {
		Attributes struct {
			ValidTime *int64 `json:"idp_validtime"`
		} `json:"attributes"`
	} `json:"features"`
}
