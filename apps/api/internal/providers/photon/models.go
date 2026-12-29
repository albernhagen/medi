package photon

// SearchResponse is Photon's answer: a GeoJSON FeatureCollection.
type SearchResponse struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

// Feature is one place Photon found.
type Feature struct {
	Type       string     `json:"type"`
	Geometry   Geometry   `json:"geometry"`
	Properties Properties `json:"properties"`
}

// Geometry is a GeoJSON Point. Coordinates are [longitude, latitude].
type Geometry struct {
	Type        string    `json:"type"`
	Coordinates []float64 `json:"coordinates"`
}

// Properties are the fields Medi reads from a feature. Photon sends more; they are ignored.
type Properties struct {
	Name        string `json:"name"`
	OSMKey      string `json:"osm_key"`
	OSMValue    string `json:"osm_value"`
	County      string `json:"county"`
	State       string `json:"state"`
	Country     string `json:"country"`
	CountryCode string `json:"countrycode"`
}
