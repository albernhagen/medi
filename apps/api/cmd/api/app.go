package main

import (
	"fmt"
	"log/slog"
	"medi/internal/areas"
	"medi/internal/areas/firestoreareas"
	"medi/internal/auth"
	"medi/internal/auth/firestoreinvites"
	"medi/internal/auth/googlekeys"
	"medi/internal/avalanche"
	"medi/internal/avalanche/firestorediscussions"
	"medi/internal/avalanchehistory/firestorehistory"
	"medi/internal/avalanchehistory/savedday"
	historysources "medi/internal/avalanchehistory/sources"
	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avcanlog"
	"medi/internal/avalanchelog/caiclog"
	"medi/internal/avalanchelog/firestorelog"
	"medi/internal/config"
	"medi/internal/digest"
	"medi/internal/digest/firestoreopenmeteo"
	"medi/internal/digest/firestoresends"
	"medi/internal/digest/resendmail"
	"medi/internal/digest/smtpmail"
	"medi/internal/firestorerest"
	"medi/internal/forecastcheck/firestorerecords"
	"medi/internal/forecastscore"
	"medi/internal/forecastscore/sources"
	"medi/internal/history"
	"medi/internal/invites"
	"medi/internal/location"
	"medi/internal/modelnotes"
	"medi/internal/modelnotes/firestoremodelnotes"
	"medi/internal/officialplaces"
	"medi/internal/places"
	"medi/internal/providers/absnow"
	"medi/internal/providers/anthropic"
	"medi/internal/providers/avcan"
	"medi/internal/providers/bcsnow"
	"medi/internal/providers/caic"
	"medi/internal/providers/nac"
	"medi/internal/providers/nohrsc"
	"medi/internal/providers/openmeteo"
	"medi/internal/providers/openmeteo/firestoreanswers"
	"medi/internal/providers/photon"
	"medi/internal/providers/snotel"
	"medi/internal/providers/usgs"
	"medi/internal/push"
	"medi/internal/push/firestoredevices"
	"medi/internal/push/webpush"
	"medi/internal/ratelimit"
	"medi/internal/snowmap"
	"medi/internal/snowpack"
	"medi/internal/snowpack/firestorestationwater"
	"medi/internal/snowpack/firestoresummary"
	"medi/internal/summary"
	"medi/internal/summary/firestorecalls"
	"medi/internal/summary/firestoresummaries"
	"medi/internal/timezone"
	"medi/internal/units"
	"medi/internal/units/firestoreunits"
	"medi/internal/videoforecast/firestorevideos"
	"medi/internal/videosummary"
	"medi/internal/videosummary/firestorevideosummaries"
	"medi/internal/weather"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	_ "medi/docs" // Ensure docs are imported
)

// App encapsulates application dependencies
type App struct {
	router          *gin.Engine
	logger          *slog.Logger
	locationService location.Service
	// placesService serves GET /places/search and GET /places/around from Photon, cached per query and per
	// point (MEDI-283, ADR-0114; MEDI-306, ADR-0206). A search answers officialPlaces first (ADR-0940).
	placesService  PlacesService
	weatherService weather.Service
	// stationFits holds each point's stored station fit, read by GET /weather/forecast for the adjusted
	// water (MEDI-357, ADR-0183); the probability service reads the same one for the adjusted chances
	// (MEDI-339). No store exists yet, so it is weather.NoStationFits; nil reads the same.
	stationFits weather.StationFits
	// todayService serves the weather part of GET /areas/{id}/glance. It reads the weather service's
	// forecast cache, else the forecast saved in Firestore, and only then calls Open-Meteo from its quarter
	// of the daily budget (MEDI-293, ADR-0132).
	todayService weather.TodayService
	// probabilityService serves GET /weather/probabilities from the Open-Meteo ensemble.
	probabilityService weather.ProbabilityService
	// avalancheService also keeps today's danger from the forecast an evening one replaced (avalanche.KeepToday,
	// MEDI-885). The AI summary's builders get the plain service.
	avalancheService avalanche.Service
	timezones        timezone.Service
	// avalancheZonesService serves GET /avalanche/zones: one shared copy of avalanche.org's zone
	// map, refreshed at most every 30 minutes (MEDI-284).
	avalancheZonesService avalanche.ZonesService
	// avalancheLog serves GET /avalanche/activity and GET /avalanche/map from the stored reports of every
	// source (MEDI-690, ADR-0287; MEDI-692, ADR-0338). A read collects a source again when its last collection
	// is more than 30 minutes old.
	avalancheLog AvalancheLog
	// reportsService serves GET /avalanche/reports from Avalanche Canada's reports in avalancheLog (MEDI-77).
	reportsService avalanche.ReportsService
	// townForecastService serves GET /weather/town-forecast from Environment Canada.
	townForecastService weather.TownForecastService
	// canadaAlertService is townForecastService's alerts alone, from the same cache, for Claude's warnings tool.
	canadaAlertService weather.CanadaAlertService
	// usAlertService serves GET /weather/alerts from the National Weather Service.
	usAlertService weather.USAlertService
	// snowDepthService serves GET /snow/depth from the nearest SNOTEL station (MEDI-191, ADR-0077) and
	// GET /snow/stations from the stations near a point (MEDI-285), sharing one cached station list.
	snowDepthService snowpack.Service
	// snowSeasonService serves GET /snow/season: snow water against normal and the season's history at the
	// nearest SNOTEL, British Columbia or Alberta station with a normal (MEDI-473, ADR-0171; MEDI-474,
	// ADR-0187; MEDI-495, ADR-0188), on snowDepthService's station list, the two provinces' clients and the
	// Alberta days the digest saves in Firestore (MEDI-496, ADR-0204).
	snowSeasonService snowpack.SeasonService
	// snowMap serves GET /snow/map/{layer}/{z}/{x}/{y} and GET /snow/map/point from NOAA's daily snow analysis,
	// kept in memory for everyone (MEDI-809, ADR-0348).
	snowMap SnowMapService
	// snowpackSummaries serves the snowpack part of GET /areas/{id}/glance: snowSeasonService's summary, or the
	// last one saved in Firestore when that is late or failed (MEDI-816, ADR-0311). Nil in tests without one.
	snowpackSummaries *snowpack.SummaryKeeper
	// glanceSnowpackWait overrides how long GET /areas/{id}/glance waits for its snowpack part (MEDI-475);
	// zero means the default, glanceSnowpackWait. Tests set it.
	glanceSnowpackWait time.Duration
	// glanceNow overrides the clock GET /areas/{id}/glance names today's and tomorrow's danger by; nil means
	// time.Now. Tests set it.
	glanceNow func() time.Time
	// historyService serves GET /history from the avalanche forecasts, forecast records and dated summaries in
	// Firestore and the station history (MEDI-683, ADR-0290), and gives the AI summary its last 7 days. It calls
	// no avalanche center and no Open-Meteo.
	historyService HistoryService
	// forecastScoresService serves GET /areas/{id}/forecast-scores: each model's past water forecasts
	// against the nearest SNOTEL station (MEDI-345, ADR-0160). Its Open-Meteo calls spend from their own
	// share of the budget, forecastScoresCapShare.
	forecastScoresService ForecastScoresService
	// benchmarkScores serves GET /forecast-scores/benchmark: the same scores at the fixed benchmark sites,
	// with measured water by the nightly job's rule (MEDI-369). Same Open-Meteo share as forecastScoresService.
	benchmarkScores forecastscore.Scorer
	// meService checks every signed-in route: a verified Firebase ID token for an email on the
	// Firestore invite list (ADR-0059, ADR-0066).
	meService MeService
	// unitsService keeps each account's choice of inches or metric, for GET /me and PUT /me/units (MEDI-897,
	// ADR-0385).
	unitsService UnitsService
	// areasService serves the saved areas routes over Firestore (MEDI-96, ADR-0067).
	areasService AreasService
	// modelNotesService serves the notes a user keeps on the weather models at their own areas (MEDI-429, ADR-0960).
	modelNotesService ModelNotesService
	// officialPlaces serves GET /places/official and /places/nearby from the list built into the binary
	// (MEDI-840, ADR-0336, ADR-0355).
	officialPlaces *officialplaces.List
	// regionalDiscussionService reads CAIC's Regional Discussion for GET /avalanche/discussion
	// (MEDI-84, ADR-0068). It asks CAIC only for an account isCAICReader lets through.
	regionalDiscussionService avalanche.RegionalDiscussionService
	// discussionHistory holds past Regional Discussions (MEDI-677, ADR-0257). Read it only through
	// savedDiscussion, which checks the account.
	discussionHistory avalanche.DiscussionStore
	// summaryService serves GET /areas/{id}/summary (MEDI-185). Nil when no Claude key is set: the
	// route answers not_configured and nothing builds a bundle.
	summaryService SummaryService
	// summaryBundles gathers one area's sources for the summary.
	summaryBundles SummaryBundler
	// videoSummaries serves GET /areas/{id}/video-summary (MEDI-408). Without a Claude key it still serves what
	// is stored. Nil only in tests: the route then answers with no summary.
	videoSummaries VideoSummaryService
	cfg            *config.Config
	// ownerEmail is MEDI_OWNEREMAIL, normalised: the one account that manages the invite list
	// (ADR-0149). Empty means nobody. Never log it.
	ownerEmail string
	// invitesService lists and changes the invite list, sends the welcome email (MEDI-362) and says who
	// reads CAIC's full Regional Discussion (ADR-0239).
	invitesService InvitesService
	// adminStatus serves GET /admin/status: the daily jobs' last runs and today's use of each cap (MEDI-609), and
	// the candidate official places (MEDI-848).
	adminStatus AdminStatusService
	// limiter caps each signed-in user's requests per minute (MEDI-199). Nil means no limit.
	limiter *ratelimit.Limiter
	// pushService signs up devices for phone notifications and sends a test one (MEDI-583, ADR-0251). Nil
	// when MEDI_PUSH_PRIVATEKEY is empty: its routes answer 503 not_configured and nothing is sent.
	pushService PushService
	// pushTestLimiter caps each user's test notifications per minute. Nil means no limit.
	pushTestLimiter *ratelimit.Limiter
	// claude is what Claude's tools call in place of locationService, weatherService and probabilityService: the
	// same answers, with new Open-Meteo calls spent from Claude's share of the day's cap (MEDI-832, ADR-0365).
	claude claudeWeather
	// claudeAreas is the same for Claude's tools about a person's areas (MEDI-835).
	claudeAreas claudeAreas
	// mcp connects Claude to Medi: its OAuth sign-in and POST /mcp (MEDI-830, ADR-0333). Nil when
	// MEDI_PUBLIC_URL is empty: none of its routes exist.
	mcp *mcpConnection
}

// forecastScoresCapShare is the part of the Open-Meteo daily cap the forecast scores may spend: 800 of the
// default 8,000, about 75 stations a day at 10.6 each (ADR-0160).
const forecastScoresCapShare = 0.1

// newAreasService keeps saved areas in the same Firestore database as the invite list: the
// emulator when config allowed it, else Firestore with Cloud Run's service account token. Points
// are looked up with the cached location service, and an area can be on an official place.
func newAreasService(client *firestorerest.Client, official *officialplaces.List, locator areas.Locator) *areas.Service {
	return areas.NewService(firestoreareas.New(client), officialAreaPlaces{list: official}, locator, time.Now)
}

// newFirestoreClient is the one Firestore client for saved areas, summaries and the Claude call
// count: the emulator when config allowed it, else Firestore with Cloud Run's service account token.
func newFirestoreClient(cfg *config.Config, logger *slog.Logger) (*firestorerest.Client, error) {
	opts := firestorerest.Options{ProjectID: cfg.Auth.ProjectID}
	if cfg.Firestore.EmulatorHost != "" {
		logger.Warn("keeping saved areas in the Firestore emulator: local use only", "project", cfg.Auth.ProjectID)
		opts.EmulatorHost = cfg.Firestore.EmulatorHost
	} else {
		opts.Tokens = firestorerest.NewMetadataTokens(nil, "", nil)
	}
	return firestorerest.New(opts)
}

// newSummaryClient builds the Claude client. Its daily cap is MEDI_ANTHROPIC_DAILYCAP and its count
// of the day's calls is the shared one in Firestore, so the cap holds across instances (ADR-0079).
// Without an API key the client makes no request.
func newSummaryClient(cfg *config.Config, logger *slog.Logger, counter summary.CallCounter) *anthropic.Client {
	return anthropic.NewClient(logger, anthropic.Options{
		APIKey:    cfg.Anthropic.APIKey,
		Model:     cfg.Anthropic.Model,
		DailyCap:  cfg.Anthropic.DailyCap,
		Counter:   counter,
		UserAgent: cfg.App.UserAgent,
	})
}

// newMeService checks signed tokens against Google's keys, or, only when config allowed the Auth
// emulator (local, demo- project), the emulator's unsigned tokens.
func newMeService(cfg *config.Config, logger *slog.Logger, invites auth.InviteList, now func() time.Time) (*auth.Service, error) {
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
	return auth.NewService(verifier, invites, now, logger), nil
}

// newInviteStore is the invite list: the Firestore emulator when config allowed it, else Firestore
// with Application Default Credentials, on Cloud Run the service account's.
func newInviteStore(cfg *config.Config, logger *slog.Logger) (*firestoreinvites.Store, error) {
	storeOpts := firestoreinvites.Options{ProjectID: cfg.Auth.ProjectID}
	if cfg.Firestore.EmulatorHost != "" {
		logger.Warn("reading the invite list from the Firestore emulator: local use only", "project", cfg.Auth.ProjectID)
		storeOpts.EmulatorHost = cfg.Firestore.EmulatorHost
	}
	return firestoreinvites.New(storeOpts)
}

// welcomeSends is the Firestore collection that counts welcome emails, one document per UTC day.
const welcomeSends = "welcomeSends"

// newWelcomeMailer sends the welcome email: through Resend, within the counter's daily caps, or to a local Mailpit. It is nil when a setting is missing or wrong: an invite still works,
// and the invites page says that no email was sent.
func newWelcomeMailer(cfg *config.Config, logger *slog.Logger, counter digest.SendCounter) invites.Mailer {
	if cfg.Invites.SMTPAddr != "" {
		mailer, err := smtpmail.New(cfg.Invites.SMTPAddr, "Medi <digest@medi.local>", time.Now)
		if err != nil {
			logger.Error("welcome emails are off: MEDI_SMTP_ADDR is not a local Mailpit", "error", err)
			return nil
		}
		return mailer
	}
	if cfg.Invites.ResendAPIKey == "" || cfg.Invites.From == "" || cfg.Invites.PublicURL == "" {
		logger.Warn("welcome emails are off: they need MEDI_RESEND_APIKEY, MEDI_DIGEST_FROM and MEDI_PUBLIC_URL")
		return nil
	}
	mailer, err := resendmail.New(resendmail.Options{
		APIKey: cfg.Invites.ResendAPIKey, From: cfg.Invites.From, Counter: counter, Logger: logger, Key: resendmail.WelcomeKey,
	})
	if err != nil {
		logger.Error("welcome emails are off: the mailer refused its settings", "error", err)
		return nil
	}
	return mailer
}

// newPushService sets up phone notifications, or returns nil when MEDI_PUSH_PRIVATEKEY is empty. A key it
// can't read is an error that names the setting, never its value. transport is nil outside tests.
func newPushService(cfg *config.Config, logger *slog.Logger, store push.Store, invites push.InviteList, transport http.RoundTripper) (PushService, error) {
	if strings.TrimSpace(cfg.Push.PrivateKey) == "" {
		logger.Warn("MEDI_PUSH_PRIVATEKEY is not set: phone notifications answer not_configured")
		return nil, nil
	}
	key, err := webpush.ParseKey(cfg.Push.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("MEDI_PUSH_PRIVATEKEY: %w", err)
	}
	pusher, err := webpush.New(webpush.Options{
		Key: key, Contact: cfg.Invites.PublicURL, UserAgent: cfg.App.UserAgent, Now: time.Now, Transport: transport,
	})
	if err != nil {
		return nil, fmt.Errorf("MEDI_PUSH_PRIVATEKEY is set, so MEDI_PUBLIC_URL must be the site's https address: %w", err)
	}
	return push.NewService(push.Options{
		Store: store, Pusher: pusher, Invites: invites, PublicURL: cfg.Invites.PublicURL, Now: time.Now, Logger: logger,
	}), nil
}

// avalancheFeeds are the outside sources of the stored avalanche reports.
type avalancheFeeds struct {
	canada   avcanlog.Client
	colorado caiclog.Client
	// collectColorado is MEDI_CAIC_COLLECT. When it is off, what is stored is still served to CAIC's readers.
	collectColorado bool
}

// newAvalancheLog is the stored avalanche reports, filled from Avalanche Canada and CAIC. Collecting knows
// nothing about who may read CAIC's: the route decides that when it serves them (ADR-0327).
func newAvalancheLog(feeds avalancheFeeds, userAgent string, logger *slog.Logger, store avalanchelog.Store, now func() time.Time) *avalanchelog.Service {
	return avalanchelog.NewService(store, []avalanchelog.Source{avcanlog.New(feeds.canada, now)}, avalanchelog.Options{
		Now: now, Logger: logger, Paged: caiclog.New(feeds.colorado, userAgent, now), PagedOff: !feeds.collectColorado,
	})
}

// NewApp creates a new application with injected dependencies
func NewApp(cfg *config.Config, logger *slog.Logger) (*App, error) {
	// Set Gin mode from configuration
	gin.SetMode(cfg.Server.GinMode)

	// Create Gin router
	router := gin.New()

	// Add middleware
	router.Use(gin.Recovery())

	fsClient, err := newFirestoreClient(cfg, logger)
	if err != nil {
		return nil, err
	}

	// One daily budget for every Open-Meteo call: the forecast and the ensemble share the free tier's
	// daily limit (ADR-0048, ADR-0052). Its count is kept in Firestore too, so a restart keeps the day's
	// calls; when that count can't be read or written, no call is made (ADR-0115).
	budget := openmeteo.NewDailyBudget(cfg.OpenMeteo.DailyCap, time.Now, logger).
		WithSharedTotal(firestoreopenmeteo.NewAPI(fsClient))
	// Answers are saved in Firestore behind each memory cache, shared with the digest job and the next
	// API instance (ADR-0115).
	answers := firestoreanswers.New(fsClient)

	// Initialize weather service. The today service reads the same forecast cache and the same saved
	// answers, so a forecast fetched for the forecast page or the digest costs the Areas page nothing.
	forecastCache := weather.NewForecastCache(cfg, logger, budget, answers)
	weatherSvc, err := weather.NewWeatherServiceWithCache(cfg, logger, forecastCache)
	if err != nil {
		return nil, err
	}
	// Every tool Claude calls spends its Open-Meteo calls from this one share, a quarter of the cap (ADR-0365).
	claudeShare := weather.MCPShare(budget, firestoreopenmeteo.NewMCP(fsClient))
	todaySvc, claudeToday, err := weather.NewTodayServicesWithShare(cfg, logger, budget, claudeShare, forecastCache, answers)
	if err != nil {
		return nil, err
	}

	townSvc, err := weather.NewTownForecastService(cfg, logger)
	if err != nil {
		return nil, err
	}
	usAlertSvc, err := weather.NewUSAlertService(cfg, logger)
	if err != nil {
		return nil, err
	}

	// Initialize offline time zone lookup
	tzSvc, err := timezone.NewService()
	if err != nil {
		return nil, err
	}

	inviteStore, err := newInviteStore(cfg, logger)
	if err != nil {
		return nil, err
	}
	meSvc, err := newMeService(cfg, logger, inviteStore, time.Now)
	if err != nil {
		return nil, err
	}

	pushSvc, err := newPushService(cfg, logger, firestoredevices.New(fsClient), inviteStore, nil)
	if err != nil {
		return nil, err
	}

	officialPlaces, err := officialplaces.Load()
	if err != nil {
		return nil, err
	}

	locationSvc, claudeLocations := location.NewLocationServicesWithShare(logger, cfg.App.UserAgent, tzSvc, budget, claudeShare)
	areasSvc := newAreasService(fsClient, officialPlaces, areaLocator{locations: locationSvc})
	avalancheSvc := avalanche.NewAvalancheService(logger, cfg.App.UserAgent, tzSvc)
	avalancheLog := newAvalancheLog(avalancheFeeds{
		canada: avcan.NewClient(logger, cfg.App.UserAgent), colorado: caic.NewAPIClient(logger, cfg.App.UserAgent), collectColorado: cfg.CAIC.Collect,
	}, cfg.App.UserAgent, logger, firestorelog.New(fsClient), time.Now)
	avalancheHistory := firestorehistory.New(fsClient, time.Now)
	avalancheIssues := historysources.Published{US: historysources.NewUS(nac.NewClient(logger, cfg.App.UserAgent)), Canada: historysources.NewCanada(avcan.NewClient(logger, cfg.App.UserAgent))}
	reportsSvc := avalanche.NewReportsService(logger, avalancheLog, tzSvc, time.Now)

	// The ensembles take their hourly snow ratios from the point's forecast, through the same forecast
	// cache, so the page's own forecast is normally reused (ADR-0109).
	// The adjusted water and chances read the same stored station fits (MEDI-357, MEDI-339).
	var stationFits weather.StationFits = weather.NoStationFits{}
	ensembleCache := weather.NewEnsembleCache(cfg, logger, budget, answers)
	probabilitySvc := weather.NewProbabilityServiceWithProvider(ensembleCache, weatherSvc, stationFits, logger)
	claudeSvc, err := newClaudeWeather(cfg, logger, claudeShare, claudeLocations, forecastCache, ensembleCache, stationFits)
	if err != nil {
		return nil, err
	}

	// GET /snow/stations also lists British Columbia's stations for a point near the province (MEDI-354,
	// ADR-0174).
	// One British Columbia client serves the stations route, the forecast scores and the snowpack against
	// normal (MEDI-474), so they share one download and one daily call cap (ADR-0178).
	bcClient := bcsnow.NewClient(logger, cfg.App.UserAgent)
	// Snowpack against normal also asks Alberta's own stations for a point near the province (MEDI-495,
	// ADR-0188).
	abClient := absnow.NewClient(logger, cfg.App.UserAgent)
	snowDepthSvc := snowpack.NewService(logger, cfg.App.UserAgent, bcClient)
	// Forecast scores read past forecasts from Open-Meteo's Previous Runs API, one call per station a
	// day, from a tenth of the budget so they can't stop the forecast (ADR-0160).
	previousRunsClient := openmeteo.NewClient(logger, cfg.App.UserAgent)
	previousRuns := openmeteo.NewBudgetedPreviousRunsClient(previousRunsClient,
		budget.Share(cfg.OpenMeteo.DailyCap*forecastScoresCapShare, "forecast-scores"))
	// Claude's scores reuse the site's, and spend a new one from Claude's share.
	claudeRuns := sources.Forecasts{Provider: openmeteo.NewBudgetedPreviousRunsClient(previousRunsClient, claudeShare)}
	snotelData := snotel.NewClient(logger, cfg.App.UserAgent)
	stations, measured := newForecastScoreSources(snowDepthSvc, bcClient, snotelData)
	scoresSvc := forecastscore.NewService(stations, measured, sources.Forecasts{Provider: previousRuns}, time.Now)
	// The benchmark sites' scores use the nightly job's larger-of-two rule for every network (MEDI-369), on
	// the same station finder, clients and Open-Meteo share. Their own cache keeps the two rules apart.
	benchmarkSvc := forecastscore.NewService(stations, newBenchmarkMeasuredWater(snotelData, bcClient),
		sources.Forecasts{Provider: previousRuns}, time.Now)

	stationWater := firestorestationwater.New(fsClient, time.Now)

	discussionHistory := firestorediscussions.New(fsClient)
	storedSummaries := firestoresummaries.New(fsClient)

	snowSeasonSvc := snowpack.NewSeasonService(snowDepthSvc, bcClient, abClient, stationWater, logger, cfg.App.UserAgent)

	app := &App{
		meService:    meSvc,
		unitsService: units.NewService(firestoreunits.New(fsClient), areaZones{store: firestoreareas.New(fsClient), timezones: tzSvc}),
		areasService: areasSvc,
		modelNotesService: modelnotes.NewService(firestoremodelnotes.New(fsClient),
			noteAreas{store: firestoreareas.New(fsClient), timezones: tzSvc}, forecastModelIDs(), time.Now),
		officialPlaces:        officialPlaces,
		router:                router,
		logger:                logger,
		locationService:       locationSvc,
		placesService:         places.NewService(photon.NewClient(logger, cfg.App.UserAgent), usgsElevations{usgs.NewClient(logger, cfg.App.UserAgent)}, officialPlaces, time.Now),
		cfg:                   cfg,
		weatherService:        weatherSvc,
		stationFits:           stationFits,
		todayService:          todaySvc,
		probabilityService:    probabilitySvc,
		avalancheService:      avalanche.KeepToday(avalancheSvc, savedday.New(avalancheHistory, avalancheIssues, time.Now), tzSvc, logger, time.Now),
		timezones:             tzSvc,
		avalancheZonesService: avalanche.NewZonesService(logger, cfg.App.UserAgent),
		avalancheLog:          avalancheLog,
		reportsService:        reportsSvc,
		townForecastService:   townSvc,
		canadaAlertService:    townSvc,
		usAlertService:        usAlertSvc,
		limiter:               ratelimit.New(ratelimit.PerInstance(cfg.RateLimit.PerMinute, cfg.RateLimit.MaxInstances), time.Now),
		pushService:           pushSvc,
		pushTestLimiter:       ratelimit.New(ratelimit.PerInstance(pushTestsPerMinute, cfg.RateLimit.MaxInstances), time.Now),
		ownerEmail:            auth.NormaliseEmail(cfg.Invites.OwnerEmail),
		invitesService: invites.NewService(invites.Options{
			Store:     inviteStore,
			Mailer:    newWelcomeMailer(cfg, logger, invites.NewSendCounter(firestoresends.NewIn(fsClient, welcomeSends), firestoresends.New(fsClient))),
			PublicURL: cfg.Invites.PublicURL,
			// They read CAIC's full Regional Discussion whatever the Admin page says (ADR-0144).
			CAICReaders: cfg.CAIC.Readers(),
			Logger:      logger,
		}),
		regionalDiscussionService: avalanche.NewRegionalDiscussionService(logger, cfg.App.UserAgent, discussionHistory),
		discussionHistory:         discussionHistory,
		snowDepthService:          snowDepthSvc,
		snowSeasonService:         snowSeasonSvc,
		snowMap:                   snowmap.NewService(nohrsc.NewClient(logger, cfg.App.UserAgent), logger, time.Now),
		snowpackSummaries:         snowpack.NewSummaryKeeper(snowSeasonSvc, firestoresummary.New(fsClient), logger, time.Now),
		adminStatus:               newAdminStatus(cfg, fsClient, officialPlaces, logger),
		historyService: history.NewService(avalancheHistory, firestorerecords.New(fsClient, time.Now),
			storedSummaries, snowpack.NewHistoryService(snowDepthSvc, bcClient, abClient, stationWater, logger, cfg.App.UserAgent),
			tzSvc, logger, time.Now),
		forecastScoresService: scoresSvc,
		benchmarkScores:       benchmarkSvc,
		claude:                claudeSvc,
		claudeAreas: claudeAreas{
			areas: newAreasService(fsClient, officialPlaces, areaLocator{locations: claudeLocations}),
			today: claudeToday, scores: scoresSvc.WithForecasts(claudeRuns), benchmark: benchmarkSvc.WithForecasts(claudeRuns),
			// The avalanche forecast is all it takes to find a stored summary and check it again.
			bundles: summary.NewBuilder(summary.Sources{Avalanche: avalancheSvc}, time.Now), summaries: storedSummaries,
			transcripts: firestorevideos.New(fsClient), videoSummaries: firestorevideosummaries.New(fsClient),
		},
		mcp: newMCPConnection(cfg, logger, fsClient, meSvc, nil),
	}

	// The summary: Claude's client counts its calls in Firestore, and one stored summary is kept per
	// share key. Without a key the route answers not_configured.
	claude := newSummaryClient(cfg, logger, firestorecalls.New(fsClient))
	if claude.Configured() {
		app.summaryBundles = summary.NewBuilder(summary.Sources{
			Forecast:     weatherSvc,
			Discussion:   weatherSvc,
			Avalanche:    avalancheSvc,
			TownForecast: townSvc,
			USAlerts:     usAlertSvc,
			Observations: reportsSvc,
			History:      history.SummaryDays{Service: app.historyService, Logger: logger},
			Locations:    locationSvc,
		}, time.Now)
		app.summaryService = summary.NewService(storedSummaries, summary.NewWriter(claude, time.Now), time.Now, 0)
	} else {
		logger.Warn("MEDI_ANTHROPIC_APIKEY is not set: area summaries answer not_configured")
	}
	// Video summaries count in their own daily cap as well as the shared one.
	videoClaude := newSummaryClient(cfg, logger, summary.CallShare{
		Own:    firestorecalls.NewIn(fsClient, firestorevideosummaries.CallCollection),
		Shared: firestorecalls.New(fsClient),
		Max:    videosummary.MaxDailyCalls,
	})
	app.videoSummaries = videosummary.NewService(firestorevideos.New(fsClient), firestorevideosummaries.New(fsClient),
		videosummary.NewWriter(videoClaude, logger), time.Now)

	// Register routes
	app.registerRoutes()

	return app, nil
}

// Run starts the HTTP server
func (app *App) Run(addr string) error {
	return app.router.Run(addr)
}
