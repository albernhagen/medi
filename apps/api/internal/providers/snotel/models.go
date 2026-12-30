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
	// TimingCentralTendencies is the station's usual peak, onset and melt-out. It comes only when the request
	// asks for central tendencies, and is nil at a station without enough years.
	TimingCentralTendencies *TimingCentralTendencies `json:"timingCentralTendencies"`
	Values                  []Value                  `json:"values"`
}

// TimingCentralTendencies is the median and average timing of a station's snow season (MEDI-473). Each field is
// nil when the provider sends none.
type TimingCentralTendencies struct {
	MedianPeak  *DayOfYearValue `json:"medianPeak"`
	AveragePeak *DayOfYearValue `json:"averagePeak"`
}

// DayOfYearValue is a day of the year, such as April 25, with a value on it. Value is nil when none is sent.
type DayOfYearValue struct {
	Month int      `json:"month"`
	Day   int      `json:"day"`
	Value *float64 `json:"value"`
}

// StationElement says which element the values are and their unit.
type StationElement struct {
	ElementCode    string `json:"elementCode"`
	DurationName   string `json:"durationName"`
	StoredUnitCode string `json:"storedUnitCode"`
}

// Value is one day's value. Value is nil when the provider sends none. Median (the 1991 to 2020 median for the
// day) and Average come only when the request asks for central tendencies; each is nil when absent.
type Value struct {
	Date    string   `json:"date"`
	Value   *float64 `json:"value"`
	Median  *float64 `json:"median"`
	Average *float64 `json:"average"`
}
