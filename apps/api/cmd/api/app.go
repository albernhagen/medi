package main

import (
	"log/slog"
	"medi/internal/avalanche"
	"medi/internal/config"
	"medi/internal/location"
	"medi/internal/providers/openmeteo"
	"medi/internal/timezone"
	"medi/internal/weather"
	"time"

	"github.com/gin-gonic/gin"

	_ "medi/docs" // Ensure docs are imported
)

// App encapsulates application dependencies
type App struct {
	router          *gin.Engine
	logger          *slog.Logger
	locationService location.Service
	weatherService  weather.Service
	// probabilityService serves GET /weather/probabilities from the Open-Meteo ensemble.
	probabilityService weather.ProbabilityService
	avalancheService   avalanche.Service
	// townForecastService serves GET /weather/town-forecast from Environment Canada.
	townForecastService weather.TownForecastService
	cfg                 *config.Config
}

// NewApp creates a new application with injected dependencies
func NewApp(cfg *config.Config, logger *slog.Logger) (*App, error) {
	// Set Gin mode from configuration
	gin.SetMode(cfg.Server.GinMode)

	// Create Gin router
	router := gin.New()

	// Add middleware
	router.Use(gin.Recovery())

	// One daily budget for every Open-Meteo call: the forecast and the ensemble share the free tier's
	// daily limit (ADR-0048, ADR-0052).
	budget := openmeteo.NewDailyBudget(cfg.OpenMeteo.DailyCap, time.Now, logger)

	// Initialize weather service
	weatherSvc, err := weather.NewWeatherService(cfg, logger, budget)
	if err != nil {
		return nil, err
	}

	townSvc, err := weather.NewTownForecastService(cfg, logger)
	if err != nil {
		return nil, err
	}

	// Initialize offline time zone lookup
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, err
	}

	app := &App{
		router:              router,
		logger:              logger,
		locationService:     location.NewLocationService(logger, cfg.App.UserAgent, tzSvc),
		cfg:                 cfg,
		weatherService:      weatherSvc,
		probabilityService:  weather.NewProbabilityService(cfg, logger, budget),
		avalancheService:    avalanche.NewAvalancheService(logger, cfg.App.UserAgent),
		townForecastService: townSvc,
	}

	// Register routes
	app.registerRoutes()

	return app, nil
}

// Run starts the HTTP server
func (app *App) Run(addr string) error {
	return app.router.Run(addr)
}
