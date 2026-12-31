package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"medi/internal/auth"
	"medi/internal/benchmark"

	"github.com/spf13/viper"
)

// Config holds all configuration for the application
type Config struct {
	Server    ServerConfig
	Log       LogConfig
	App       AppConfig
	OpenMeteo OpenMeteoConfig
	Auth      AuthConfig
	Firestore FirestoreConfig
	CAIC      CAICConfig
	Anthropic AnthropicConfig
	Gemini    GeminiConfig
	YouTube   YouTubeConfig
	RateLimit RateLimitConfig
	Invites   InvitesConfig
	Benchmark BenchmarkConfig
	Push      PushConfig
	Avalanche AvalancheConfig
}

// AvalancheConfig sets where the stored avalanche reports come from (MEDI-690).
type AvalancheConfig struct {
	// Samples is MEDI_AVALANCHE_SAMPLES: true fills the store from made-up sample reports and never asks
	// Avalanche Canada for them. Validate allows it only on a developer machine with a demo- project.
	Samples bool
}

// PushConfig sets up phone notifications (MEDI-583, ADR-0251).
type PushConfig struct {
	// PrivateKey is MEDI_PUSH_PRIVATEKEY, a secret: the P-256 private key, in PEM, that signs every
	// notification. Empty, the default, means notifications are off. The API reads it when it starts and
	// refuses to start when it can't. Never log or print it.
	PrivateKey string
}

// BenchmarkConfig lists the fixed places whose forecasts cmd/benchmark keeps for good (MEDI-367). Only
// config.yaml sets it. The command checks it with benchmark.CheckSites; the API does not read it.
type BenchmarkConfig struct {
	Sites []benchmark.Site
}

// InvitesConfig sets who manages the invite list on the site and how the welcome email is sent
// (MEDI-362, ADR-0149).
type InvitesConfig struct {
	// OwnerEmail is MEDI_OWNEREMAIL: the one account that may see and change the invite list. Empty,
	// the default, means nobody may. Never log it.
	OwnerEmail string
	// ResendAPIKey is MEDI_RESEND_APIKEY, a secret, and From is MEDI_DIGEST_FROM, the daily email's
	// sender. Without both, and PublicURL, invites work but no welcome email is sent.
	ResendAPIKey string
	From         string
	// PublicURL is MEDI_PUBLIC_URL, the site's address, which the welcome email links to. Phone
	// notifications open it and give it to push servers as Medi's contact.
	PublicURL string
	// SMTPAddr is MEDI_SMTP_ADDR (host:port), a local Mailpit that gets the welcome email instead of
	// Resend. Validate allows it only on a developer machine.
	SMTPAddr string
}

// GeminiConfig sets up the video transcript command, cmd/videoforecast (MEDI-420, ADR-0146).
type GeminiConfig struct {
	// APIKey is MEDI_GEMINI_APIKEY, a secret. Empty, the default, means the feature is off: the
	// command logs that and exits without a request. Never log or print it.
	APIKey string
	// Model is MEDI_GEMINI_MODEL, default gemini-3.8-flash.
	Model string
}

// YouTubeConfig sets how the video transcript command reads the YouTube Data API (MEDI-420).
type YouTubeConfig struct {
	// APIKey is MEDI_YOUTUBE_APIKEY, a secret: a Google Cloud API key allowed only the YouTube Data
	// API. The Gemini key does not work there. Required when MEDI_GEMINI_APIKEY is set. Never log it.
	APIKey string
}

// geminiModel is the form of a Gemini model ID; it becomes part of the request path.
var geminiModel = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,63}$`)

// RateLimitConfig sets the per-user request limit (MEDI-199).
type RateLimitConfig struct {
	// PerMinute is MEDI_RATELIMIT_PERMINUTE: requests one signed-in user may send in a minute.
	// Default defaultRateLimitPerMinute, for the whole API however many instances run.
	PerMinute int
	// MaxInstances is MEDI_RATELIMIT_MAXINSTANCES: the most API instances that may run at once.
	// Each instance allows PerMinute / MaxInstances, so together they allow at most PerMinute
	// (MEDI-278, ADR-0140). Default 1. Keep it at or above Cloud Run's maximum instances.
	MaxInstances int
}

// defaultRateLimitPerMinute is MEDI_RATELIMIT_PERMINUTE's default: room for a burst of normal use.
// A forecast page makes about 10 API requests, and a save or rename 11, so 120 lets a user open,
// save and rename areas at a quick pace without a refusal (MEDI-487, ADR-0172). The daily
// Open-Meteo and Claude caps still bound the cost.
const defaultRateLimitPerMinute = 120

// rateLimitMaxInstances is the highest MEDI_RATELIMIT_MAXINSTANCES.
const rateLimitMaxInstances = 100

// AnthropicConfig sets up the Claude summarizer (MEDI-181, ADR-0075).
type AnthropicConfig struct {
	// APIKey is MEDI_ANTHROPIC_APIKEY, a secret. Empty, the default, means the summarizer is not
	// configured and never makes a request. Never log or print it.
	APIKey string
	// Model is MEDI_ANTHROPIC_MODEL, default claude-haiku-5-5.
	Model string
	// DailyCap is MEDI_ANTHROPIC_DAILYCAP: Claude requests allowed per UTC day across every
	// instance, retries included, counted in Firestore (MEDI-183, ADR-0079). Default 40, the most allowed.
	DailyCap int
}

// anthropicMaxDailyCap is the highest MEDI_ANTHROPIC_DAILYCAP: at most about $4.30 a month on
// claude-haiku-5-5 at the largest prompt, under the brief's $5 (ADR-0079).
const anthropicMaxDailyCap = 40

// CAICConfig sets who sees CAIC's full Regional Discussion (MEDI-84, ADR-0068).
type CAICConfig struct {
	// OwnerEmail names the accounts that see the full text, separated by commas; the first is the
	// owner's (ADR-0144). MEDI_CAIC_OWNEREMAIL. Empty, the default, means nobody does and the API
	// never asks CAIC's site. Never log it.
	OwnerEmail string
}

// maxCAICReaders caps the accounts that see CAIC's text. The risk with CAIC's terms is accepted
// account by account, never for every invited user (ADR-0144).
const maxCAICReaders = 3

// Readers returns the emails in OwnerEmail, trimmed and in lower case, without empty entries.
func (c CAICConfig) Readers() []string {
	var readers []string
	for _, email := range strings.Split(c.OwnerEmail, ",") {
		if email = strings.ToLower(strings.TrimSpace(email)); email != "" {
			readers = append(readers, email)
		}
	}
	return readers
}

// FirestoreConfig sets where the API reads the invite list (MEDI-94, ADR-0066). The database is
// in the Auth project, MEDI_AUTH_PROJECTID.
type FirestoreConfig struct {
	// EmulatorHost is FIRESTORE_EMULATOR_HOST. When set, the API reads the Firestore emulator with
	// its admin token, so Validate allows it only on a developer machine.
	EmulatorHost string
}

// AuthConfig sets how GET /me checks sign-in (ADR-0059).
type AuthConfig struct {
	// ProjectID is the Firebase project ID tokens must be made for. MEDI_AUTH_PROJECTID.
	ProjectID string
	// EmulatorHost is FIREBASE_AUTH_EMULATOR_HOST. When set, the API accepts the Auth emulator's
	// unsigned tokens, so Validate allows it only on a developer machine.
	EmulatorHost string
}

// OpenMeteoConfig bounds Medi's use of the Open-Meteo free tier (ADR-0048).
type OpenMeteoConfig struct {
	DailyCap float64 // Weighted calls allowed per UTC day; the free tier allows 10,000
	// CacheTTL is how long a point's forecast (and the dashboard's snow and wind) is reused:
	// MEDI_OPENMETEO_CACHETTL, 3h by default (ADR-0115).
	CacheTTL time.Duration
	// EnsembleCacheTTL is how long a point's ensemble is reused: MEDI_OPENMETEO_ENSEMBLECACHETTL, 6h.
	EnsembleCacheTTL time.Duration
	// StaleTTL is how old a saved answer may be and still be served when a call is refused or fails:
	// MEDI_OPENMETEO_STALETTL, 12h. It must be at least both cache times.
	StaleTTL time.Duration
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
	// Environment is "local" on a developer machine or in the compose stack; anything else is not
	// local. MEDI_APP_ENVIRONMENT.
	Environment string
	// CloudRunService is K_SERVICE, which Cloud Run sets in every container. Set means not local,
	// whatever Environment says.
	CloudRunService string `mapstructure:"-"`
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
	viper.SetDefault("app.forecastDays", 14)
	viper.SetDefault("app.useragent", "") // known key, so MEDI_APP_USERAGENT is read
	viper.SetDefault("openmeteo.dailycap", 8000)
	viper.SetDefault("openmeteo.cachettl", "3h")
	viper.SetDefault("openmeteo.ensemblecachettl", "6h")
	viper.SetDefault("openmeteo.stalettl", "12h")
	viper.SetDefault("app.environment", "")
	viper.SetDefault("auth.projectid", "demo-medi")
	viper.SetDefault("caic.owneremail", "")  // known key, so MEDI_CAIC_OWNEREMAIL is read
	viper.SetDefault("anthropic.apikey", "") // known key, so MEDI_ANTHROPIC_APIKEY is read
	viper.SetDefault("anthropic.model", "claude-haiku-5-5")
	viper.SetDefault("anthropic.dailycap", anthropicMaxDailyCap)
	viper.SetDefault("gemini.apikey", "") // known key, so MEDI_GEMINI_APIKEY is read
	viper.SetDefault("gemini.model", "gemini-3.8-flash")
	viper.SetDefault("youtube.apikey", "")       // known key, so MEDI_YOUTUBE_APIKEY is read
	viper.SetDefault("push.privatekey", "")      // known key, so MEDI_PUSH_PRIVATEKEY is read
	viper.SetDefault("avalanche.samples", false) // known key, so MEDI_AVALANCHE_SAMPLES is read
	viper.SetDefault("ratelimit.perminute", defaultRateLimitPerMinute)
	// 1 matches Cloud Run's maximum for the API in infra/prod/services.tf, so a user keeps the
	// whole limit. Raise both in the same change.
	viper.SetDefault("ratelimit.maxinstances", 1)
	// The standard Firebase name, so the API and the web server read the same setting.
	if err := viper.BindEnv("auth.emulatorhost", "FIREBASE_AUTH_EMULATOR_HOST"); err != nil {
		return nil, fmt.Errorf("failed to bind FIREBASE_AUTH_EMULATOR_HOST: %w", err)
	}
	if err := viper.BindEnv("firestore.emulatorhost", "FIRESTORE_EMULATOR_HOST"); err != nil {
		return nil, fmt.Errorf("failed to bind FIRESTORE_EMULATOR_HOST: %w", err)
	}

	// Settings the web server and the digest read under the same names.
	for key, name := range map[string]string{
		"invites.owneremail":   "MEDI_OWNEREMAIL",
		"invites.resendapikey": "MEDI_RESEND_APIKEY",
		"invites.from":         "MEDI_DIGEST_FROM",
		"invites.publicurl":    "MEDI_PUBLIC_URL",
		"invites.smtpaddr":     "MEDI_SMTP_ADDR",
	} {
		if err := viper.BindEnv(key, name); err != nil {
			return nil, fmt.Errorf("failed to bind %s: %w", name, err)
		}
	}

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
	cfg.App.CloudRunService = os.Getenv("K_SERVICE")

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if !cfg.IsLocal() {
		if err := refuseEmulatorVars(os.Environ()); err != nil {
			return nil, err
		}
	}

	return &cfg, nil
}

// refuseEmulatorVars returns an error naming the first (alphabetical) *_EMULATOR_HOST variable
// that is set to a value in environ ("KEY=value" entries). Call it only when the API is not
// local: a deployed API that reaches an emulator loses data or accepts anyone (MEDI-194).
func refuseEmulatorVars(environ []string) error {
	var found []string
	for _, kv := range environ {
		name, val, _ := strings.Cut(kv, "=")
		if strings.HasSuffix(name, "_EMULATOR_HOST") && strings.TrimSpace(val) != "" {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return nil
	}
	sort.Strings(found)
	return fmt.Errorf(`%s is set, but the API is not running locally (MEDI_APP_ENVIRONMENT is not "local", or K_SERVICE is set): remove emulator settings from deployed config`, found[0])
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
		return fmt.Errorf("MEDI_OPENMETEO_CACHETTL must be a positive duration such as 3h; got %v", c.OpenMeteo.CacheTTL)
	}
	if c.OpenMeteo.EnsembleCacheTTL <= 0 {
		return fmt.Errorf("MEDI_OPENMETEO_ENSEMBLECACHETTL must be a positive duration such as 6h; got %v", c.OpenMeteo.EnsembleCacheTTL)
	}
	if c.OpenMeteo.StaleTTL < c.OpenMeteo.CacheTTL || c.OpenMeteo.StaleTTL < c.OpenMeteo.EnsembleCacheTTL {
		return fmt.Errorf("MEDI_OPENMETEO_STALETTL must be at least both cache times, such as 12h; got %v", c.OpenMeteo.StaleTTL)
	}
	readers := c.CAIC.Readers()
	if len(readers) > maxCAICReaders {
		return fmt.Errorf("MEDI_CAIC_OWNEREMAIL must name at most %d accounts; got %d", maxCAICReaders, len(readers))
	}
	for _, email := range readers {
		// One @ each, so addresses joined by a space or a semicolon are refused, not silently ignored.
		// The value is never printed: it names a person.
		if strings.Count(email, "@") != 1 || strings.ContainsAny(email, " \t\r\n;") {
			return errors.New("MEDI_CAIC_OWNEREMAIL must be email addresses separated by commas, or unset")
		}
	}
	// The values are never printed: the owner's address names a person.
	if owner := strings.TrimSpace(c.Invites.OwnerEmail); owner != "" {
		if _, err := auth.CheckEmail(owner); err != nil {
			return errors.New("MEDI_OWNEREMAIL must be one email address, or unset")
		}
	}
	if strings.TrimSpace(c.Invites.SMTPAddr) != "" && !c.IsLocal() {
		return errors.New(`MEDI_SMTP_ADDR is set, but the API is not running locally (MEDI_APP_ENVIRONMENT is not "local", or K_SERVICE is set): it is for a local test mailbox only`)
	}
	if c.Avalanche.Samples && (!c.IsLocal() || !strings.HasPrefix(c.Auth.ProjectID, "demo-")) {
		return errors.New(`MEDI_AVALANCHE_SAMPLES is true, but the API is not running locally with a demo- project: refusing to show made-up avalanche reports`)
	}
	if strings.TrimSpace(c.Anthropic.Model) == "" {
		return errors.New("MEDI_ANTHROPIC_MODEL must name a Claude model, such as claude-haiku-5-5, or be unset")
	}
	if c.Anthropic.DailyCap <= 0 || c.Anthropic.DailyCap > anthropicMaxDailyCap {
		return fmt.Errorf("MEDI_ANTHROPIC_DAILYCAP must be from 1 to %d Claude requests a day, which keeps spend under $5 a month; got %d", anthropicMaxDailyCap, c.Anthropic.DailyCap)
	}
	if !geminiModel.MatchString(c.Gemini.Model) {
		return errors.New("MEDI_GEMINI_MODEL must name a Gemini model, such as gemini-3.8-flash, or be unset")
	}
	// The keys go in request headers; one with a space or line break was pasted wrong. The values
	// are never printed.
	if strings.ContainsAny(c.Gemini.APIKey, " \t\r\n") {
		return errors.New("MEDI_GEMINI_APIKEY has a space or line break")
	}
	if strings.ContainsAny(c.YouTube.APIKey, " \t\r\n") {
		return errors.New("MEDI_YOUTUBE_APIKEY has a space or line break")
	}
	if c.RateLimit.PerMinute <= 0 {
		return fmt.Errorf("MEDI_RATELIMIT_PERMINUTE must be above 0 requests a minute; got %d", c.RateLimit.PerMinute)
	}
	if c.RateLimit.MaxInstances < 1 || c.RateLimit.MaxInstances > rateLimitMaxInstances {
		return fmt.Errorf("MEDI_RATELIMIT_MAXINSTANCES must be from 1 to %d API instances; got %d", rateLimitMaxInstances, c.RateLimit.MaxInstances)
	}
	if c.RateLimit.PerMinute < c.RateLimit.MaxInstances {
		return fmt.Errorf("MEDI_RATELIMIT_PERMINUTE (%d) must be at least MEDI_RATELIMIT_MAXINSTANCES (%d), so each instance allows at least 1 request a minute", c.RateLimit.PerMinute, c.RateLimit.MaxInstances)
	}
	return c.validateAuth()
}

// IsLocal reports whether the API runs on a developer machine: MEDI_APP_ENVIRONMENT is "local"
// and Cloud Run's K_SERVICE is not set.
func (c *Config) IsLocal() bool {
	return c.App.Environment == "local" && c.App.CloudRunService == ""
}

func (c *Config) validateAuth() error {
	if strings.TrimSpace(c.Auth.ProjectID) == "" {
		return errors.New("MEDI_AUTH_PROJECTID is required: the Firebase project ID, such as demo-medi")
	}
	if err := c.validateFirestore(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Auth.EmulatorHost) == "" {
		return nil
	}

	// The emulator's tokens are unsigned, so anyone could make one. Accept them only on a
	// developer machine, and only for a demo- project, which never exists in the cloud.
	if !c.IsLocal() {
		return errors.New(`FIREBASE_AUTH_EMULATOR_HOST is set, but the API is not running locally (MEDI_APP_ENVIRONMENT is not "local", or K_SERVICE is set): refusing to accept unsigned emulator tokens`)
	}
	if !strings.HasPrefix(c.Auth.ProjectID, "demo-") {
		return fmt.Errorf("FIREBASE_AUTH_EMULATOR_HOST is set, so MEDI_AUTH_PROJECTID must be a demo- project; got %q", c.Auth.ProjectID)
	}
	// A local API on the Auth emulator reads the invite list from the Firestore emulator too,
	// never from a real database.
	if strings.TrimSpace(c.Firestore.EmulatorHost) == "" {
		return errors.New("FIREBASE_AUTH_EMULATOR_HOST is set, so set FIRESTORE_EMULATOR_HOST too: the invite list is read from the Firestore emulator locally")
	}
	return nil
}

func (c *Config) validateFirestore() error {
	if strings.TrimSpace(c.Firestore.EmulatorHost) == "" {
		return nil
	}
	// The emulator has no auth and anyone who reaches it can add an invite. Use it only on a
	// developer machine, and only for a demo- project, which never exists in the cloud.
	if !c.IsLocal() {
		return errors.New(`FIRESTORE_EMULATOR_HOST is set, but the API is not running locally (MEDI_APP_ENVIRONMENT is not "local", or K_SERVICE is set): refusing to read the invite list from an emulator`)
	}
	if !strings.HasPrefix(c.Auth.ProjectID, "demo-") {
		return fmt.Errorf("FIRESTORE_EMULATOR_HOST is set, so MEDI_AUTH_PROJECTID must be a demo- project; got %q", c.Auth.ProjectID)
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
