package types

type Elevation struct {
	Feet   float64 `json:"feet" example:"5280" doc:"Elevation in feet"`
	Meters float64 `json:"meters" example:"1609.34" doc:"Elevation in meters"`
}

func NewElevationFromFeet(feet float64) Elevation {
	return Elevation{
		Meters: feet * FeetToMeters,
		Feet:   feet,
	}
}

func NewElevationFromMeters(meters float64) Elevation {
	return Elevation{
		Meters: meters,
		Feet:   meters / FeetToMeters,
	}
}
