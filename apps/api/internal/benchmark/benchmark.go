// Package benchmark owns what scoring a forecast against a fixed place needs from the outside: the water a
// station there measured each day (MEDI-366, ADR-0215). It imports no provider package; adapters import it.
package benchmark

// RogersPassStationID is British Columbia's automated snow weather station 2A34P, Glacier NP Rogers Pass
// Lower: active, with a snow pillow and a precipitation gauge. Rogers Pass has no SNOTEL station, and the
// nearby 2A17P Fidelity Mountain is inactive.
const RogersPassStationID = "2A34P"

// StationWater gives the daily water one station measured. bcsnow.Client implements it for British Columbia's
// automated snow weather stations.
type StationWater interface {
	// WaterBetween returns one entry for each UTC day from from to to (YYYY-MM-DD, both included), oldest
	// first. A value the station did not send is nil, never 0. It fails when a file it needs can't be read, or
	// has no column for the station.
	WaterBetween(stationID, from, to string) ([]DailyWater, error)
}

// DailyWater is what one station read on one UTC day, in inches to a tenth. Both are readings, not the day's
// gain: subtract the day before's.
type DailyWater struct {
	// Date is the UTC day, YYYY-MM-DD.
	Date string
	// WaterIn is the snow pillow's reading: the water held in the snowpack.
	WaterIn *float64
	// PrecipIn is the gauge's reading. It drops when the gauge is emptied, at any time of year, and does not
	// restart on October 1. A day it drops has no usable gain.
	PrecipIn *float64
}
