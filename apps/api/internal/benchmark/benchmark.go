// Package benchmark owns what benchmark scoring reads from outside: measured snow water and precipitation at
// a fixed station over a range of days, past seasons included (MEDI-366, ADR-0205). It imports no provider
// package; bcsnow.Client implements the port.
package benchmark

// RogersPassStationID is British Columbia's Glacier NP Rogers Pass Lower station, which reports both snow
// water and precipitation. Fidelity Mountain (2A17P) is inactive: don't use it.
const RogersPassStationID = "2A34P"

// StationHistory is a station network's daily record.
type StationHistory interface {
	// WaterBetween returns one entry for every UTC day from from to to, both included and written YYYY-MM-DD,
	// oldest first. A day or a value the source does not have is nil, never 0. It fails, naming the station,
	// when a file it reads has no column for the station.
	WaterBetween(stationID, from, to string) ([]WaterDay, error)
}

// WaterDay is one station's readings for one UTC day, in inches. Both are levels, not the day's gain: a
// day's water is its reading minus the day before's.
type WaterDay struct {
	Date string
	// WaterIn is the snow pillow's snow water equivalent.
	WaterIn *float64
	// PrecipIn is the gauge's cumulative precipitation since the water year began. It starts again from 0 on
	// October 1.
	PrecipIn *float64
}
