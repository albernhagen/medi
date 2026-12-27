package snotel

// Station is one entry of GET /stations. Fields the service does not use are left out.
type Station struct {
	StationTriplet string  `json:"stationTriplet"`
	StationID      string  `json:"stationId"`
	StateCode      string  `json:"stateCode"`
	NetworkCode    string  `json:"networkCode"`
	Name           string  `json:"name"`
	Elevation      float64 `json:"elevation"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
	// DataTimeZone is the offset from UTC, in hours, that the station's daily values are dated in.
	DataTimeZone float64 `json:"dataTimeZone"`
	BeginDate    string  `json:"beginDate"`
	EndDate      string  `json:"endDate"`
}

// StationData is one station's entry of GET /data.
type StationData struct {
	StationTriplet string        `json:"stationTriplet"`
	Data           []ElementData `json:"data"`
}

// ElementData is one element's values, such as daily snow depth.
type ElementData struct {
	StationElement StationElement `json:"stationElement"`
	Values         []Value        `json:"values"`
}

// StationElement says which element the values are and their unit.
type StationElement struct {
	ElementCode    string `json:"elementCode"`
	DurationName   string `json:"durationName"`
	StoredUnitCode string `json:"storedUnitCode"`
}

// Value is one day's value. Value is nil when the provider sends none.
type Value struct {
	Date  string   `json:"date"`
	Value *float64 `json:"value"`
}
