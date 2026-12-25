package main

import (
	"log/slog"
	"medi/internal/auth"
	"medi/internal/auth/googlekeys"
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
	// meService checks the Firebase ID token for an invited email (ADR-0059) in the sign-in
	// middleware in front of every route but the health checks (ADR-0062).
	meService MeService
	cfg       *config.Config
}

// newMeService checks signed tokens against Google's keys, or, only when config allowed the Auth
// emulator (local, demo- project), the emulator's unsigned tokens.
func newMeService(cfg *config.Config, logger *slog.Logger, now func() time.Time) (*auth.Service, error) {
	opts := auth.VerifierOptions{ProjectID: cfg.Auth.ProjectID, Now: now}
	if cfg.Auth.EmulatorHost != "" {
		logger.Warn("accepting unsigned Firebase Auth emulator tokens: local use only", "project", cfg.Auth.ProjectID)
		opts.AllowUnsigned = true
	} else {
		opts.Keys = googlekeys.New(nil, "", nil)
	}
	verifier, err := auth.NewVerifier(opts)
	if err != nil {
		return nil, err
	}
	invited := auth.NewAllowlist(cfg.Auth.AllowedEmail)
	if invited.Len() == 0 {
		logger.Warn("MEDI_AUTH_ALLOWEDEMAIL is empty: the API lets nobody in")
	}
	return auth.NewService(verifier, invited), nil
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

	meSvc, err := newMeService(cfg, logger, time.Now)
	if err != nil {
		return nil, err
	}

	app := &App{
		meService:           meSvc,
		router:              router,
		logger:              logger,
		locationService:     location.NewLocationService(logger, cfg.App.UserAgent, tzSvc, budget),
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
