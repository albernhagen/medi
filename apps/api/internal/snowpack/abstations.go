package snowpack

import "time"

// Alberta's snow pillow stations (MEDI-495, ADR-0188). SNOTEL stops at the border and British Columbia's
// stations stop at the Continental Divide, so a point in Alberta's Rockies also gets the province's own
// stations. Alberta publishes only each station's last 5 days; the rest of this season comes from the days Medi
// saves (saved.go, MEDI-496), and past years from CanSWE, the Government of Canada's historical snow water
// dataset, shipped with the adapter.
const (
	// NetworkAB is the Network of every Alberta station.
	NetworkAB = "AB snow station"
	// ABNormalPeriod is what an Alberta station's normal covers: every past season in the data file, and
	// each complete season saved since.
	ABNormalPeriod = "all years on record"
	// ABSourceName, ABSourceURL and ABAttribution credit the readings (the Government of Alberta) and the
	// past years (CanSWE, under the Open Government Licence - Canada).
	ABSourceName  = "Government of Alberta (current readings); CanSWE, Government of Canada (past years)"
	ABSourceURL   = "https://rivers.alberta.ca/"
	ABAttribution = "Current readings are provisional data from the Government of Alberta. Past years: CanSWE, " +
		"contains information licensed under the Open Government Licence - Canada."
)

// abDayZone dates an Alberta station's readings: Mountain Standard Time, which the province's files use all
// year.
var abDayZone = time.FixedZone("UTC-7", -7*3600)

// ABDayZone is the fixed offset Alberta's readings are dated in, for the adapter.
func ABDayZone() *time.Location { return abDayZone }

// abArea is Alberta's extent plus more than NormalsMaxDistanceMiles. A point outside it never asks the
// Alberta source, so a point in Colorado makes no call there.
var abArea = struct{ minLat, maxLat, minLon, maxLon float64 }{48.2, 60.8, -121.2, -108.8}

// inABArea reports whether the point could have an Alberta station in range.
func inABArea(latitude, longitude float64) bool {
	return latitude >= abArea.minLat && latitude <= abArea.maxLat &&
		longitude >= abArea.minLon && longitude <= abArea.maxLon
}
