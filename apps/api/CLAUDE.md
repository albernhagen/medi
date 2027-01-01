# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Defer to the repository root `AGENTS.md` for the rules every agent follows (branches, PRs, docs, checks, architecture). This file only adds Go API specifics; if they conflict, the root `AGENTS.md` wins.

## Build & Run Commands

```bash
make build              # Build API binary to bin/api
make test               # Run all unit tests (excludes integration tests)
make test-coverage      # Run tests with HTML coverage report
make test-emulator      # Firestore adapter tests; needs the emulator (docker compose up -d --wait firebase-emulators); CI runs this
make lint               # gofmt check, go vet and staticcheck (both with and without the integration tag); CI runs this
make staticcheck        # staticcheck only, both ways, pinned version (needs proxy.golang.org on first run)
make tools              # Install swag for Swagger generation

# Run a single test
go test -run TestFunctionName ./internal/package/

# Run integration tests by hand (makes real HTTP calls to external APIs, so CI doesn't)
go test -tags integration ./internal/...
go test -tags integration -run TestCaptureSnapshots ./cmd/snapshot/

# Run the API server (reads config.yaml, default port 8080)
./bin/api
```

## Architecture

This is a Go backend API that aggregates weather, avalanche, and location data from multiple external providers into unified domain models.

### Three-Layer Pattern

**Providers** (`internal/providers/`) — HTTP clients that call external APIs and return raw API response structs. Each provider has `client.go` (HTTP methods) and `models.go` (response types). Providers: `openmeteo` (forecast, ensemble, fallback elevation, the dashboard's snow and wind), `nac` (National Avalanche Center), `avcan` (Avalanche Canada forecasts and public reports), `caic` (CAIC Regional Discussion, a few named accounts only, ADR-0068, ADR-0144, and CAIC's feeds of avalanches and field reports, ADR-0327, ADR-0357), `nws` (National Weather Service), `eccc` (Environment Canada), `usgs` (elevation), `snotel` (measured snow depth, ADR-0077), `bcsnow` (British Columbia's snow stations behind ports in `snowpack`, `measuredwater`, `forecastscore/sources` and `benchmark`, ADR-0174, ADR-0215), `nohrsc` (NOAA's daily snow analysis as map tiles and point values, behind `snowmap.Source`, ADR-0348; it imports the domain), `openstreetmap` (reverse geocode), `photon` (place search by name behind `places.Provider`, ADR-0114; it imports the domain, not the other way round), `anthropic` (Claude summaries behind `summary.Summarizer`, ADR-0075; fake in `internal/summary/summarytest`), `youtube` and `gemini` (Chris Tomer's newest video and its transcript, behind `videoforecast.Uploads` and `videoforecast.Transcriber`, ADR-0146; both import the domain). They share `httpclient`.

**Domain Services** (`internal/weather/`, `internal/avalanche/`, `internal/location/`, `internal/snowpack/`, `internal/places/` (place search: owns its `Provider` port and `Candidate` type, ADR-0114); `internal/forecastscore/` (each model's past water forecasts against the nearest SNOTEL station, adapters in `sources/`, ADR-0160); `internal/benchmark/` (the `StationWater` port for scoring at Rogers Pass, ADR-0215, and the daily recording of the sites in `config.yaml`, adapters in `sources/` and `firestorebenchmark/`, ADR-0237; it may import none of Medi's packages); `internal/snowmap/` (the snow depth and water map, kept in memory until NOAA has a new analysis, ADR-0348); `internal/region/` (which mountain region a county is in, a checked-in table with no I/O, ADR-0321); `internal/officialplaces/` (the checked list of well-known places in `places.yaml`, built into the binary, and the `Lookups` port for checking it, ADR-0336; the only places offered to every user, since a place a user saves is part of their own area, ADR-0355); `internal/summary/` builds the AI summary's input from the weather and avalanche services through its own ports) — Business logic layer. Each defines provider interfaces at the service level (not in provider packages), maps provider responses to domain models, and exposes a `Service` interface. Every service has two constructors:
- `NewXxxService(...)` — production, creates real provider clients. Takes the logger, plus the shared budget where the service calls Open-Meteo
- `NewXxxServiceWithProviders(...)` — testable, accepts interface dependencies

**API Handlers** (`cmd/api/`) — Gin HTTP handlers that compose domain services. `App` struct holds all service dependencies.

### Key Design Decisions

- **Provider interfaces are defined by consumers**: e.g. `weather.ForecastProvider` lives in `internal/weather/`, not in `internal/providers/openmeteo/`. This is standard Go interface segregation.
- **`nac.Client` satisfies two interfaces**: Both `avalanche.MapLayerProvider` and `avalanche.ForecastProvider`, so `NewAvalancheService` passes the same client twice.
- **`nac.MapLayerGeometry` has custom UnmarshalJSON**: It handles both GeoJSON Polygon and MultiPolygon types. The coordinates are stored in unexported fields, so serializing a `MapLayerResponse` back to JSON loses geometry data. Use raw HTTP response capture when saving fixtures.
- **The forecast is 8 weather models** (`modelVars` in `openmeteo/client.go`) plus one set of conditions for the point, in two requests (ADR-0123), plus one model's wind and temperature aloft for the snow ratio, in a third (ADR-0278): `ModelValues[T]` is a `map[string]T` keyed by model name constants. A model with no value for a time (Open-Meteo `null`, an absent or short column) has no key; it is never 0 (ADR-0044). `internal/weather/columns.go` lists each model's columns.
- **One Open-Meteo budget**: `cmd/api/app.go` builds a single `openmeteo.DailyBudget`. The forecast, ensemble, fallback elevation and Areas page glance calls all spend from it, and the ensemble may use at most half (ADR-0048, ADR-0052); `docs/features/open-meteo-call-budget.md` lists every share. A new Open-Meteo call must spend from it too.
- **Every route needs a sign-in**: add routes to the `signedIn` group in `routes.go`. Only `/ping`, `/health`, the four routes Claude signs in through and, locally, Swagger are open; a test fails for any other (ADR-0062).
- **Claude's connection**: `internal/mcpauth` gives out OAuth tokens that open only `/mcp` (adapters `firestoregrants`, `clientdocs`; fakes and store contract in `mcpauthtest`). Never log or store a token, only its hash. A group of tools is one new file, `cmd/api/mcptools_<group>.go`; edit no shared list (ADR-0333).
- **Firestore over REST**: adapters call `internal/firestorerest`: `internal/areas/firestoreareas` (saved areas, with each area's alert choices), `internal/summary/firestorecalls` (the Claude daily call count behind `summary.CallCounter`, ADR-0079), `internal/summary/firestoresummaries` (stored summaries behind `summary.Store`), `internal/digest/firestoresent` (one digest a person a day, behind `digest.SentLog`), `internal/digest/firestoresends` (the daily send count), `internal/avalanche/firestorediscussions` (past CAIC Regional Discussions behind `avalanche.DiscussionStore`; read them only through `savedDiscussion` in `cmd/api`, which checks the account, ADR-0257), `internal/adminstatus/firestorestatus` (each daily job's last run, and plain reads of the daily counts for the Admin page, ADR-0258) and `internal/measuredwater/firestorewater` (measured SNOTEL water per station and date, ADR-0148). Inside a transaction read with POST (`batchGet`, `runQuery`): the emulator never answers a GET with `?transaction=` (ADR-0069).
- **Invites**: `go run ./cmd/invite -project <id> add|remove|list` changes the invite list (ADR-0066). `internal/auth/firestoreinvites`, behind `auth.InviteList`, is the one store on Google's Go client (ADR-0168): its errors may hold only a status code, and tests outside it use `invitestest`. New stores use `internal/firestorerest`.
- **Phone notifications**: `internal/push` (rules, `Store` and `Pusher` ports), `internal/push/webpush` (encrypts and signs with Go's standard library) and `internal/push/firestoredevices`; fakes and the store contract in `internal/push/pushtest`. A device's endpoint and keys never go in an error, a log or an answer (ADR-0251).
- **AI summary by hand**: `go run ./cmd/summarize -lat <lat> -lon <lon> [-model <id>]` writes one checked conditions summary with real sources and one Claude request (one retry at most). The prompt and output check are in `internal/summary/prompt.go` and `conditions.go`.
- **Digest**: `go run ./cmd/digest -project demo-medi` (both emulator settings required) emails each invited user with saved areas to Mailpit through `internal/digest`'s `Mailer` port. Any other project is the real one: Google's Firestore and Auth, and real email through Resend, only as the Cloud Run job (ADR-0103); never run it by hand. With `MEDI_ANTHROPIC_APIKEY` it makes missing AI summaries before it sends, at most 20 Claude requests a UTC day (`cmd/digest/summaries.go`, ADR-0313). Its Open-Meteo calls spend a daily total in Firestore (`internal/digest/firestoreopenmeteo`), and so do the API's, in its own collection; when a total can't be read, no call is made. Both share saved Open-Meteo answers in Firestore (`internal/providers/openmeteo/firestoreanswers`, ADR-0115).
- **Alerts**: `go run ./cmd/alerts -project demo-medi` (settings as the digest's) runs the alert check once: avalanche danger, warnings and new forecasts, snow and weather warnings (ADR-0344) by email and phone, and the phone's morning summary. The digest runs the same check after its emails, unless `MEDI_DIGEST_ALERTS=off`, as in prod, where the `medi-alerts` job runs it every 30 minutes (ADR-0337). Rules in `internal/alerts/alertcheck`, claims in `internal/alerts/firestorealerts`, wiring in `internal/alerts/alertjob`. It must never call Open-Meteo or Claude, and its failures never change the digest's exit code (ADR-0323).
- **Video transcript**: `go run ./cmd/videoforecast -project demo-medi` (with `FIRESTORE_EMULATOR_HOST`) stores a transcript of Chris Tomer's newest Mountain Weather Update through `internal/videoforecast` and `internal/videoforecast/firestorevideos` (`videoTranscripts/{videoId}`, `geminiCalls/{YYYY-MM-DD}`, at most 3 Gemini requests a UTC day). Without `MEDI_GEMINI_APIKEY` it is off and exits 0; `MEDI_YOUTUBE_APIKEY` is a separate key (ADR-0146). Fixtures are invented text: never commit a real transcript.
- **Forecast records**: `go run ./cmd/forecastcheck -project demo-medi` (with `FIRESTORE_EMULATOR_HOST`) stores what each model forecast for every saved area in `forecastRecords`, through `internal/forecastcheck` and `internal/forecastcheck/firestorerecords`. It reads only saved Open-Meteo answers and must never call Open-Meteo (ADR-0167).
- **Avalanche history**: the last step of `cmd/digest` stores every zone's avalanche forecast in `avalancheForecasts` through `internal/avalanchehistory` (adapters `sources`, `firestorehistory`). Records are only created, never changed. It also stores each morning's zone outlines in `avalancheZoneTiles` (ADR-0290). `-avalanche-samples` (demo- projects only) reads the recorded answers in `sources/samples` (ADR-0246). `Backfill` in the same package then fills in up to 10 of the season's past days for Canada, resuming from `avalancheBackfills/CA` (ADR-0286), and `USBackfill` fills in the US week by week for each center, resuming from `avalancheBackfills/US_{center}`; a record with `problemsSkipped` has unknown problems, not none (ADR-0320).
- **Avalanche reports**: `internal/avalanchelog` keeps what people reported from every source, in Medi's codes, in `avalancheReports` (adapters `avcanlog`, `firestorelog`, `memorylog`; contract in `avalanchelogtest`). A read more than 30 minutes after the last collection collects again. A source's codes are mapped only in its adapter. Never store a poster's name, user ID or photo. The made-up samples in `avcanlog/avcanlogtest` are for tests, `cmd/mockproviders` and `cmd/mockseed` only (ADR-0285, ADR-0287). CAIC's avalanches (`caiclog`, read by page in `paged.go`) go only to CAIC's readers: every read takes an `avalanchelog.Access`, whose zero value leaves them out, and only `GET /avalanche/activity`, `GET /avalanche/map` and Claude's `list_nearby_avalanches` set it, from `isCAICReader` (ADR-0345). The collector must never learn who the readers are, and no real CAIC record may be committed (ADR-0327). CAIC's field reports (`caiclog/reports.go`) come in the same collection, and `Near` puts their avalanches into them by `Report.ReportID`; never add a field for a name, organization, route, staff comment or photo to `caic.FieldReport` (ADR-0357). The map (`avalanchemap.go`) reads one list per source and season, `avalancheSeasons`, which `Save` and `MarkRemoved` update before the reports; it must never read the reports it only counts (ADR-0338).
- **Area history**: `GET /history` (`cmd/api/history.go`, `internal/history`) joins what the jobs stored for a point, day by day. It must never call an avalanche center or Open-Meteo: the zone comes from `avalancheZoneTiles` (ADR-0290). Range reads of documents by ID go through `firestorerest.Client.Range`; its test fake is `internal/firestorerest/firestoretest`.
- **Benchmark site forecasts**: `go run ./cmd/benchmark -project demo-medi` (with `MEDI_APP_ENVIRONMENT=local` and `FIRESTORE_EMULATOR_HOST`) stores every model's and ensemble's days 0 to 14 for the sites in `config.yaml` in `forecastRecords`, with at most three Open-Meteo calls a site from its own daily total of 450 (ADR-0237).
- **Water factor report**: `go run ./cmd/waterreport -project demo-medi` (with `FIRESTORE_EMULATOR_HOST`) compares raw and adjusted water on held-out days, through `waterfactor.CompareHeldOut`. It reads only Firestore, writes nothing and must never call Open-Meteo (ADR-0207).
- **Official places**: `go run ./cmd/officialplaces check -offline` checks `internal/officialplaces/places.yaml`; without `-offline` it also compares entries with the live lookups. Never change or reuse an entry's `id` (ADR-0336, `docs/runbooks/official-places.md`).
- **Timezone lookup uses tzf library**: `timezone.NewService()` is a singleton that loads ~50MB of timezone polygon data via `sync.Once`.

### Testing Patterns

- **No external test libraries** — all tests use only the standard `testing` package.
- **Unit tests** call unexported mapping functions directly (e.g. `mapForecastResponse`, `mapForecastAPIResponseToForecast`) rather than going through the service interface.
- **Mock providers** are defined inline in test files as simple structs implementing the provider interfaces.
- **Snapshot-based tests** load JSON from `testdata/` directories via `os.ReadFile`, unmarshal to provider response types, and feed them through domain mapping functions.
- **Integration tests** use `//go:build integration` build tag and make real HTTP calls. They are excluded from `make test` / `go test ./...`, which needs no network. `cmd/snapshot` (refreshes `testdata/` from the live APIs) is integration-only for the same reason.
- **Firestore emulator tests** have the same build tag but are named `TestEmulator_...` and call no outside service. CI runs all of them on every pull request (the `firestore-emulator` job, `make test-emulator`), so never hand off or file a ticket to run them: with no emulator at hand, say so and let CI decide. `make test-emulator` fails if a file that reads `FIRESTORE_EMULATOR_HOST` has a test with another name.
- **No real clock in mapping code**: `mapForecastAPIResponseToForecast` takes `now`; the weather service gets it from its `now` field (defaults to `time.Now`). Tests pass a fixed time so "current conditions" give the same result every day.
- **Testdata request files** (`*_request.json`) document the HTTP request details (URL, method, query params) alongside response snapshots for reference.

## Configuration

Config loaded via Viper from `config.yaml` or env vars prefixed with `MEDI_`. Defaults: port 8080, 14 forecast days, release gin mode.
