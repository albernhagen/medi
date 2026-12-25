package main

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// registerRoutes sets up all API endpoints
func (app *App) registerRoutes() {
	// Health check endpoint
	app.router.GET("/ping", app.handlePing)
	app.router.GET("/health", app.handleHealth)

	// Sign-in: who the caller is (ADR-0059)
	app.router.GET("/me", app.handleGetMe)

	// Location endpoints
	app.router.GET("/location/forecast-point", app.handleGetForecastPoint)

	// Weather endpoints
	app.router.GET("/weather/forecast", app.handleGetWeatherForecast)
	app.router.GET("/weather/probabilities", app.handleGetWeatherProbabilities)
	app.router.GET("/weather/discussion", app.handleGetForecastDiscussion)
	app.router.GET("/weather/town-forecast", app.handleGetTownForecast)

	// Avalanche endpoints
	app.router.GET("/avalanche/forecast", app.handleGetAvalancheForecast)

	// Swagger documentation
	app.router.GET("/swagger/*any", func(c *gin.Context) {
		path := c.Param("any")
		if path == "/" {
			c.Redirect(301, "/swagger/index.html")
			return
		}
		ginSwagger.WrapHandler(swaggerFiles.Handler)(c)
	})
}
