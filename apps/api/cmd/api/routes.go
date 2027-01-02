package main

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// registerRoutes sets up all API endpoints. Only the health checks, the open half of Claude's OAuth sign-in
// and, on a developer machine, Swagger answer without a sign-in. /mcp has a check of its own
// (registerMCPRoutes). Every other route goes on the `signedIn` group, behind the
// one sign-in check (ADR-0062) and then the per-user rate limit (ADR-0093);
// TestRoutes_GivenNoToken_ThenEveryRouteButTheOpenOnesAnswers401 fails if a route is added outside it.
func (app *App) registerRoutes() {
	// Health check endpoints: Cloud Run and compose call these without a token.
	app.router.GET("/ping", app.handlePing)
	app.router.GET("/health", app.handleHealth)

	// Swagger documentation, only when the API runs on a developer machine.
	if app.cfg != nil && app.cfg.IsLocal() {
		app.router.GET("/swagger/*any", func(c *gin.Context) {
			path := c.Param("any")
			if path == "/" {
				c.Redirect(301, "/swagger/index.html")
				return
			}
			ginSwagger.WrapHandler(swaggerFiles.Handler)(c)
		})
	}

	signedIn := app.router.Group("/", app.requireSignIn, app.rateLimit)

	// Sign-in: who the caller is (ADR-0059)
	signedIn.GET("/me", app.handleGetMe)
	// The caller's own choice of inches or metric, which GET /me returns (MEDI-897, ADR-0385)
	signedIn.PUT("/me/units", app.handleSetUnits)

	// The invite list, for the owner only (MEDI-362, ADR-0149). An email never goes in an address, so
	// removing one is a POST with a body.
	ownerOnly := signedIn.Group("/invites", app.requireOwner)
	ownerOnly.GET("", app.handleListInvites)
	ownerOnly.POST("", app.handleInvite)
	ownerOnly.POST("/welcome", app.handleSendWelcome)
	ownerOnly.POST("/remove", app.handleRemoveInvite)
	// Who reads CAIC's full Regional Discussion (MEDI-607, ADR-0239)
	ownerOnly.POST("/caic-discussion", app.handleSetCAICReader)

	// The state of the daily jobs and caps, for the owner only (MEDI-609, ADR-0258). Its reads are Medi's own
	// Firestore records: it must call no data source and spend from no cap.
	signedIn.GET("/admin/status", app.requireOwner, app.handleGetAdminStatus)

	// Location endpoints
	signedIn.GET("/location/forecast-point", app.handleGetForecastPoint)
	// Place search by name, for the search box (MEDI-283, ADR-0114)
	signedIn.GET("/places/search", app.handleSearchPlaces)
	// The named peaks, passes and ski areas round a point, for the forecast page (MEDI-306, ADR-0206)
	signedIn.GET("/places/around", app.handleGetPlacesAround)
	// The official places within a mile of a point, to offer before saving an area (MEDI-347, ADR-0355)
	signedIn.GET("/places/nearby", app.handleGetNearbyPlaces)
	// The checked list of well-known places, built into the binary (MEDI-840, ADR-0336)
	signedIn.GET("/places/official", app.handleGetOfficialPlaces)

	// Weather endpoints
	signedIn.GET("/weather/forecast", app.handleGetWeatherForecast)
	signedIn.GET("/weather/probabilities", app.handleGetWeatherProbabilities)
	signedIn.GET("/weather/discussion", app.handleGetForecastDiscussion)
	signedIn.GET("/weather/town-forecast", app.handleGetTownForecast)
	signedIn.GET("/weather/alerts", app.handleGetWeatherAlerts)

	// Measured snow depth at the nearest SNOTEL station (MEDI-191)
	signedIn.GET("/snow/depth", app.handleGetSnowDepth)
	// The SNOTEL stations near a point with their latest readings, for the station table (MEDI-285)
	signedIn.GET("/snow/stations", app.handleGetSnowStations)
	// Every snow station within 50 miles of a point, for the Maps tab (MEDI-810)
	signedIn.GET("/snow/stations/map", app.handleGetSnowStationsMap)
	// Snow water against normal and the season's history at the nearest SNOTEL station (MEDI-473)
	signedIn.GET("/snow/season", app.handleGetSnowSeason)
	// Snow depth and snow water over an area, as map tiles, and both at a point (MEDI-809, ADR-0348)
	signedIn.GET("/snow/map/:layer/:z/:x/:y", app.handleGetSnowMapTile)
	signedIn.GET("/snow/map/point", app.handleGetSnowMapPoint)

	// Everything stored about a point for each day of a range, for area history (MEDI-683, ADR-0290)
	signedIn.GET("/history", app.handleGetHistory)

	// Avalanche endpoints
	signedIn.GET("/avalanche/forecast", app.handleGetAvalancheForecast)
	signedIn.GET("/avalanche/reports", app.handleGetAvalancheReports)
	// Avalanches and field reports near a point, from every stored source (MEDI-690, ADR-0287)
	signedIn.GET("/avalanche/activity", app.handleGetAvalancheActivity)
	// Avalanches in a map box for a range of days, one by one or grouped (MEDI-692, ADR-0338)
	signedIn.GET("/avalanche/map", app.handleGetAvalancheMap)
	// Every US zone's outline with today's danger, for the Areas map: one shared copy (MEDI-284)
	signedIn.GET("/avalanche/zones", app.handleGetAvalancheZones)
	// CAIC's Regional Discussion: the full text for at most 3 accounts (MEDI-84, ADR-0144, ADR-0239)
	signedIn.GET("/avalanche/discussion", app.handleGetAvalancheDiscussion)

	// Saved areas, each user's own (MEDI-96, ADR-0067)
	signedIn.GET("/areas", app.handleListAreas)
	signedIn.POST("/areas", app.handleCreateArea)
	signedIn.PATCH("/areas/:id", app.handleUpdateArea)
	signedIn.DELETE("/areas/:id", app.handleDeleteArea)
	// Elevations followed at an area (MEDI-348, ADR-0161)
	signedIn.PUT("/areas/:id/elevations", app.handleSetAreaElevations)
	signedIn.GET("/areas/:id/elevations/suggested", app.handleGetSuggestedElevations)
	// The alerts wanted for each area, by email or phone (MEDI-582, ADR-0250)
	signedIn.GET("/areas/alert-choices", app.handleGetAlertChoices)
	signedIn.PUT("/areas/alert-choices", app.handleSetAllAlertChoices)
	signedIn.PUT("/areas/:id/alert-choices", app.handleSetAlertChoices)
	// Today's snow, wind and avalanche danger for one area, for the dashboard (MEDI-135)
	signedIn.GET("/areas/:id/glance", app.handleGetAreaGlance)
	// The AI summary and suggestions for one area: its own call, because Claude is slow (MEDI-185)
	signedIn.GET("/areas/:id/summary", app.handleGetAreaSummary)
	// What Chris Tomer's newest video says for one area (MEDI-408, ADR-0189)
	signedIn.GET("/areas/:id/video-summary", app.handleGetAreaVideoSummary)
	// The user's own notes on how each model has done at an area (MEDI-429, ADR-0960)
	signedIn.GET("/areas/:id/model-notes", app.handleListModelNotes)
	signedIn.POST("/areas/:id/model-notes", app.handleAddModelNote)
	signedIn.DELETE("/areas/:id/model-notes/:noteId", app.handleDeleteModelNote)
	// How close each model's water forecast has been to the nearest SNOTEL station's (MEDI-345, ADR-0160)
	signedIn.GET("/areas/:id/forecast-scores", app.handleGetForecastScores)
	// The same scores at the fixed benchmark sites, for the benchmark page (MEDI-369)
	signedIn.GET("/forecast-scores/benchmark", app.handleGetBenchmarkScores)

	// Phone notifications, each user's own devices (MEDI-583, ADR-0251)
	notifications := signedIn.Group("/push", app.requirePush)
	notifications.GET("/key", app.handleGetPushKey)
	notifications.GET("/devices", app.handleListDevices)
	notifications.POST("/devices", app.handleAddDevice)
	notifications.DELETE("/devices/:id", app.handleRemoveDevice)
	notifications.POST("/devices/:id/test", app.limitPushTests, app.handleSendTestPush)

	// Claude's connection: OAuth, and /mcp with its own tokens (MEDI-830, ADR-0333)
	if app.mcp != nil {
		app.registerMCPRoutes(signedIn)
	}
}
