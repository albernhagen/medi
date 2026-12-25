package types

// ElevationSource names where a point's elevation came from.
type ElevationSource string

const (
	// ElevationSourceUSGS is the USGS Elevation Point Query Service, the usual source.
	ElevationSourceUSGS ElevationSource = "usgs"
	// ElevationSourceOpenMeteo is Open-Meteo's 90 m elevation model, used when USGS fails. It is
	// approximate: on steep ground it can be hundreds of feet off.
	ElevationSourceOpenMeteo ElevationSource = "open-meteo"
)

// ForecastPoint represents a geographic location with metadata
// used for weather forecasting
type ForecastPoint struct {
	Coordinates     Coords          `json:"coordinates" doc:"Geographic coordinates"`
	Elevation       Elevation       `json:"elevation" doc:"Elevation data"`
	ElevationSource ElevationSource `json:"elevationSource" example:"usgs" doc:"Where the elevation came from: usgs, or open-meteo when USGS failed"`
	Location        LocationInfo    `json:"location" doc:"Human-readable location information"`
	TimeZone        string          `json:"timeZone" example:"America/Denver" doc:"IANA time zone name"`
}
