package main

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// openRoutes are the only routes that answer without a sign-in: the health checks, and Swagger
// when the API runs locally. routes_test.go fails for any other route that answers without a token.
var openRoutes = map[string]bool{
	"GET /ping":         true,
	"GET /health":       true,
	"GET /swagger/*any": true,
}

// registerRoutes sets up all API endpoints
func (app *App) registerRoutes() {
	// Health check endpoints: open, for Cloud Run and the compose healthcheck.
	app.router.GET("/ping", app.handlePing)
	app.router.GET("/health", app.handleHealth)

	// Swagger documentation, only on a developer machine (cfg.IsLocal()).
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

	// Every other route needs a valid Firebase ID token for an invited email (ADR-0062).
	api := app.router.Group("/", app.requireUser())

	// Sign-in: who the caller is (ADR-0059)
	api.GET("/me", app.handleGetMe)

	// Location endpoints
	api.GET("/location/forecast-point", app.handleGetForecastPoint)

	// Weather endpoints
	api.GET("/weather/forecast", app.handleGetWeatherForecast)
	api.GET("/weather/probabilities", app.handleGetWeatherProbabilities)
	api.GET("/weather/discussion", app.handleGetForecastDiscussion)
	api.GET("/weather/town-forecast", app.handleGetTownForecast)

	// Avalanche endpoints
	api.GET("/avalanche/forecast", app.handleGetAvalancheForecast)
}
