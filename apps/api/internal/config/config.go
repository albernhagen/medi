package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds all configuration for the application
type Config struct {
	Server    ServerConfig
	Log       LogConfig
	App       AppConfig
	OpenMeteo OpenMeteoConfig
}

// OpenMeteoConfig bounds Medi's use of the Open-Meteo free tier (ADR-0048).
type OpenMeteoConfig struct {
	DailyCap float64       // Weighted calls allowed per UTC day; the free tier allows 10,000
	CacheTTL time.Duration // How long a point's answer is reused
}

// openMeteoFreeDailyLimit is the free tier's weighted calls per day.
const openMeteoFreeDailyLimit = 10000

// ServerConfig holds server-specific configuration
type ServerConfig struct {
	Port    int
	GinMode string // debug, release, test
}

// LogConfig holds logging configuration
type LogConfig struct {
	Level  string // debug, info, warn, error
	Format string // json, text
}

// AppConfig holds application-specific configuration
type AppConfig struct {
	ForecastDays int    // Number of days to forecast
	UserAgent    string // User-Agent sent to every provider (a contact URL, never a personal email)
}

// Load reads configuration from file and environment variables
func Load() (*Config, error) {
	// Set config file name and paths
	viper.SetConfigName("config")
	viper.SetConfigType("yaml")
	viper.AddConfigPath(".")
	viper.AddConfigPath("./config")
	viper.AddConfigPath("$HOME/.medi")

	// Set defaults
	viper.SetDefault("server.port", 8080)
	viper.SetDefault("server.ginmode", "release")
	viper.SetDefault("log.level", "info")
	viper.SetDefault("log.format", "text")
	viper.SetDefault("app.forecastDays", 16)
	viper.SetDefault("app.useragent", "") // known key, so MEDI_APP_USERAGENT is read
	viper.SetDefault("openmeteo.dailycap", 8000)
	viper.SetDefault("openmeteo.cachettl", "1h")

	// Read from environment variables
	viper.SetEnvPrefix("MEDI")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	// Read config file
	if err := viper.ReadInConfig(); err != nil {
		// It's okay if config file doesn't exist, we have defaults
		var configFileNotFoundError viper.ConfigFileNotFoundError
		if !errors.As(err, &configFileNotFoundError) {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
	}

	// Unmarshal into config struct
	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Validate rejects configuration the API cannot run with.
func (c *Config) Validate() error {
	if strings.TrimSpace(c.App.UserAgent) == "" {
		return errors.New("MEDI_APP_USERAGENT is required: set it to a contact URL, for example https://example.org/contact (NWS and OpenStreetMap require a User-Agent)")
	}
	if c.OpenMeteo.DailyCap <= 0 || c.OpenMeteo.DailyCap > openMeteoFreeDailyLimit {
		return fmt.Errorf("MEDI_OPENMETEO_DAILYCAP must be above 0 and at most %d, the free tier's daily limit; got %v", openMeteoFreeDailyLimit, c.OpenMeteo.DailyCap)
	}
	if c.OpenMeteo.CacheTTL <= 0 {
		return fmt.Errorf("MEDI_OPENMETEO_CACHETTL must be a positive duration such as 1h; got %v", c.OpenMeteo.CacheTTL)
	}
	return nil
}

// GetServerAddr returns the server address in the format ":port"
func (c *Config) GetServerAddr() string {
	return fmt.Sprintf(":%d", c.Server.Port)
}

// NewLogger creates a new slog.Logger based on the configuration
func (c *Config) NewLogger() *slog.Logger {
	// Parse log level
	var level slog.Level
	switch strings.ToLower(c.Log.Level) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	// Create handler options
	opts := &slog.HandlerOptions{
		Level: level,
	}

	// Choose handler based on format
	var handler slog.Handler
	switch strings.ToLower(c.Log.Format) {
	case "json":
		handler = slog.NewJSONHandler(os.Stdout, opts)
	default: // "text" or anything else
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	return slog.New(handler)
}
