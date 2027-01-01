package main

import (
	"net/http"
	"strconv"

	"medi/internal/officialplaces"

	"github.com/gin-gonic/gin"
)

// errorCodeInvalidRadius is the code of the 400 for a radiusMiles out of range.
const errorCodeInvalidRadius = "invalid_radius"

// OfficialPlacesResponse is the body of GET /places/official.
type OfficialPlacesResponse struct {
	// Places are every official place or, with a point, those within the radius, nearest first. Empty when none.
	Places []OfficialPlace `json:"places"`
}

// OfficialPlace is one well-known place from the list built into the API.
type OfficialPlace struct {
	// ID never changes and is never used again for another place.
	ID   string `json:"id" example:"red-mountain-pass-co"`
	Name string `json:"name" example:"Red Mountain Pass"`
	// AlsoCalled is other names people search by. Empty when there are none.
	AlsoCalled []string `json:"alsoCalled" example:"Skyway"`
	// Kind is one of: peak, pass, ski area, town, trailhead, lake, other.
	Kind          string  `json:"kind" example:"pass"`
	Latitude      float64 `json:"latitude" example:"37.898"`
	Longitude     float64 `json:"longitude" example:"-107.713"`
	ElevationFeet float64 `json:"elevationFeet" example:"11017"`
	// Region is the mountain region it is in.
	Region string `json:"region" example:"San Juans"`
	State  string `json:"state" example:"Colorado"`
	// Country is US or CA.
	Country string `json:"country" example:"US"`
	// DistanceMiles is from the asked point, in a straight line. Left out when no point was asked about.
	DistanceMiles *float64 `json:"distanceMiles,omitempty" example:"0.31"`
}

// handleGetOfficialPlaces godoc
// @Summary      Official places
// @Description  The checked list of well-known ski areas, passes, peaks and touring and sledding zones. Without a point, every place. With latitude and longitude, the places within radiusMiles in a straight line, nearest first, each with its distance. The list is built into the API: no outside call.
// @Tags         places
// @Produce      json
// @Param        Authorization  header    string  true   "Bearer <Firebase ID token>"
// @Param        latitude       query     number  false  "Latitude in decimal degrees; needs longitude" minimum(-90) maximum(90) example(37.8986)
// @Param        longitude      query     number  false  "Longitude in decimal degrees; needs latitude" minimum(-180) maximum(180) example(-107.7123)
// @Param        radiusMiles    query     number  false  "How far from the point to look, above 0 and at most 100" default(25) maximum(100)
// @Success      200            {object}  OfficialPlacesResponse
// @Failure      400            {object}  ErrorResponse  "only one of latitude and longitude, or a point out of range (code invalid_point); a radius out of range (code invalid_radius)"
// @Failure      401            {object}  ErrorResponse  "no valid token"
// @Router       /places/official [get]
func (app *App) handleGetOfficialPlaces(c *gin.Context) {
	miles := officialplaces.DefaultRadiusMiles
	if raw, given := c.GetQuery("radiusMiles"); given {
		var err error
		if miles, err = strconv.ParseFloat(raw, 64); err != nil || !officialplaces.ValidRadius(miles) {
			c.JSON(http.StatusBadRequest, ErrorResponse{Error: officialplaces.ErrInvalidRadius.Error(), Code: errorCodeInvalidRadius})
			return
		}
	}
	rawLat, hasLat := c.GetQuery("latitude")
	rawLon, hasLon := c.GetQuery("longitude")
	if !hasLat && !hasLon {
		all := app.officialPlaces.All()
		resp := OfficialPlacesResponse{Places: make([]OfficialPlace, 0, len(all))}
		for _, p := range all {
			resp.Places = append(resp.Places, officialPlace(p))
		}
		c.JSON(http.StatusOK, resp)
		return
	}

	lat, latErr := strconv.ParseFloat(rawLat, 64)
	lon, lonErr := strconv.ParseFloat(rawLon, 64)
	if latErr != nil || lonErr != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: officialplaces.ErrInvalidPoint.Error(), Code: errorCodeInvalidPoint})
		return
	}
	// The radius is checked above, so the point is all that can be wrong here.
	near, err := app.officialPlaces.Near(lat, lon, miles)
	if err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error(), Code: errorCodeInvalidPoint})
		return
	}
	resp := OfficialPlacesResponse{Places: make([]OfficialPlace, 0, len(near))}
	for _, p := range near {
		place := officialPlace(p.Place)
		place.DistanceMiles = &p.DistanceMiles
		resp.Places = append(resp.Places, place)
	}
	c.JSON(http.StatusOK, resp)
}

func officialPlace(p officialplaces.Place) OfficialPlace {
	return OfficialPlace{
		ID: p.ID, Name: p.Name, AlsoCalled: p.AlsoCalled, Kind: p.Kind, Latitude: p.Latitude, Longitude: p.Longitude,
		ElevationFeet: p.ElevationFeet, Region: p.Region, State: p.State, Country: p.Country,
	}
}
