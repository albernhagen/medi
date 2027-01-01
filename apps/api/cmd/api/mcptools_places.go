package main

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"

	"medi/internal/location"
	"medi/internal/places"
	"medi/internal/types"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's find_place (MEDI-832): the site's place search, and what is round a point.

const findPlaceSource = "Places from OpenStreetMap (https://www.openstreetmap.org/copyright), found with Photon (https://photon.komoot.io/), and from Medi's own checked list of well-known places. Elevations from USGS."

type findPlaceInput struct {
	Name      string   `json:"name,omitempty" jsonschema:"a name to search for, 2 to 80 characters, such as Rogers Pass; give this or a point, not both"`
	Latitude  *float64 `json:"latitude,omitempty" jsonschema:"decimal degrees, -90 to 90; give it with longitude to get what is at and round a point"`
	Longitude *float64 `json:"longitude,omitempty" jsonschema:"decimal degrees, -180 to 180"`
}

type findPlaceResult struct {
	Places []PlaceResult   `json:"places,omitempty" jsonschema:"the places that match the name, at most 8: those on Medi's own checked list first (official is true), then the map's; several can share a name, so check the region"`
	Point  *findPlacePoint `json:"point,omitempty" jsonschema:"the point itself"`
	// Around and Official are GET /places/around's and GET /places/nearby's.
	Around   []PlaceAround       `json:"namedPlaces,omitempty" jsonschema:"peaks, passes and ski areas within 10 miles of the point, nearest first, at most 5"`
	Official []findPlaceOfficial `json:"officialPlaces,omitempty" jsonschema:"places on Medi's own checked list of well-known places within a mile of the point, nearest first, at most 5"`
	// Unavailable says what an empty or missing list can't.
	Unavailable []string `json:"unavailable,omitempty" jsonschema:"what could not be looked up this time"`
	Note        string   `json:"note,omitempty"`
	Source      string   `json:"source" jsonschema:"where the places come from"`
}

type findPlacePoint struct {
	Name                 string  `json:"name" jsonschema:"what the map calls the point: at a pass often the road"`
	County               string  `json:"county"`
	State                string  `json:"state" jsonschema:"state or province"`
	Country              string  `json:"country"`
	Latitude             float64 `json:"latitude"`
	Longitude            float64 `json:"longitude"`
	ElevationFeet        float64 `json:"elevationFeet"`
	ElevationApproximate bool    `json:"elevationApproximate,omitempty" jsonschema:"true when the elevation can be hundreds of feet off"`
	TimeZone             string  `json:"timeZone"`
}

type findPlaceOfficial struct {
	Name          string  `json:"name"`
	Kind          string  `json:"kind"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
	ElevationFeet float64 `json:"elevationFeet"`
	DistanceMiles float64 `json:"distanceMiles"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		mcp.AddTool(server, &mcp.Tool{
			Name:  "find_place",
			Title: "Find a place",
			Description: "Finds places in the US and Canada by name (peaks, passes, ski areas, towns, trailheads and lakes), or says what is at a point: its elevation, county and time zone, and the named places round it. " +
				"Use it first when you have only a name: Medi's other tools take the latitude and longitude it returns. When several places match the name, ask which one is meant unless the region makes it clear.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)},
		}, app.mcpFindPlace)
	})
}

func (app *App) mcpFindPlace(ctx context.Context, _ *mcp.CallToolRequest, in findPlaceInput) (*mcp.CallToolResult, findPlaceResult, error) {
	none := findPlaceResult{}
	named := strings.TrimSpace(in.Name) != ""
	switch {
	case (in.Latitude == nil) != (in.Longitude == nil):
		return nil, none, errors.New("give both latitude and longitude")
	case named == (in.Latitude != nil):
		return nil, none, errors.New("give a name, or a latitude and longitude, and not both")
	case !named:
		return app.placesAtPoint(ctx, *in.Latitude, *in.Longitude)
	}
	found, err := app.placesService.Search(in.Name, places.MaxResults)
	if errors.Is(err, places.ErrInvalidQuery) {
		return nil, none, errors.New("name must be 2 to 80 characters")
	}
	out := findPlaceResult{Source: findPlaceSource}
	if err != nil {
		app.logger.Warn("a place search for Claude failed", "error", err)
		if len(found) == 0 {
			return nil, none, errors.New(searchUnavailableMessage)
		}
		out.Unavailable = []string{"the map's places by that name; only those on Medi's own list are here"}
	}
	for _, p := range found {
		p.Name, p.Region = plainWords(p.Name), plainWords(p.Region)
		out.Places = append(out.Places, PlaceResult(p))
	}
	if len(found) == 0 {
		out.Note = "No place in the US or Canada matches the name. Try a shorter name, or give a latitude and longitude."
	}
	return nil, out, nil
}

// placesAtPoint looks up the point and the named places at once, and adds the official places, which are built
// into the binary. A lookup that fails is named in Unavailable and never hides the others.
func (app *App) placesAtPoint(ctx context.Context, latitude, longitude float64) (*mcp.CallToolResult, findPlaceResult, error) {
	ctx, cancel := context.WithTimeout(ctx, snowToolWait)
	defer cancel()
	var (
		wg                  sync.WaitGroup
		point               *types.ForecastPoint
		around              []places.NearbyPlace
		pointErr, aroundErr error
	)
	wg.Go(func() {
		point, pointErr = snowToolBefore(ctx, app, func() (*types.ForecastPoint, error) {
			return app.claude.locations.GetForecastPoint(latitude, longitude)
		})
	})
	wg.Go(func() {
		around, aroundErr = snowToolBefore(ctx, app, func() ([]places.NearbyPlace, error) { return app.placesService.Nearby(latitude, longitude) })
	})
	wg.Wait()
	// It fails only for a point out of range.
	official, officialErr := app.officialPlaces.Nearby(latitude, longitude)

	switch {
	case errors.Is(pointErr, location.ErrInvalidLatitude), errors.Is(pointErr, location.ErrInvalidLongitude):
		return nil, findPlaceResult{}, pointErr
	case errors.Is(pointErr, location.ErrNotCovered):
		return nil, findPlaceResult{}, errors.New("the point is outside the US and Canada, the only places Medi covers")
	case officialErr != nil:
		return nil, findPlaceResult{}, officialErr
	case pointErr != nil && aroundErr != nil && len(official) == 0:
		app.logger.Error("nothing at a point for Claude could be read", "latitude", latitude, "longitude", longitude, "error", pointErr)
		return nil, findPlaceResult{}, errors.New("the place lookups failed; ask again in a minute")
	}
	out := findPlaceResult{Source: findPlaceSource}
	missing := func(what string, err error) {
		if err != nil {
			app.logger.Warn("part of a place lookup for Claude failed", "part", what, "error", err)
			out.Unavailable = append(out.Unavailable, what)
		}
	}
	missing("the point's own name and elevation", pointErr)
	missing("the named places round the point", aroundErr)
	if pointErr == nil {
		out.Point = &findPlacePoint{
			Name: plainWords(point.Location.Name), County: plainWords(point.Location.County), State: plainWords(point.Location.State), Country: plainWords(point.Location.Country),
			Latitude: latitude, Longitude: longitude, ElevationFeet: math.Round(point.Elevation.Feet),
			ElevationApproximate: point.ElevationSource == types.ElevationSourceOpenMeteo, TimeZone: point.TimeZone,
		}
	}
	for _, p := range around {
		p.Name = plainWords(p.Name)
		out.Around = append(out.Around, PlaceAround(p))
	}
	for _, p := range official {
		out.Official = append(out.Official, findPlaceOfficial{Name: p.Name, Kind: p.Kind, Latitude: p.Latitude, Longitude: p.Longitude,
			ElevationFeet: p.ElevationFeet, DistanceMiles: round2(p.DistanceMiles)})
	}
	return nil, out, nil
}
