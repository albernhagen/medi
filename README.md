# medi-snow

Medi is a personal weather and avalanche forecasting tool: a Go API and a Next.js web portal, with Firebase and email emulators for local work. The product brief is in [docs/product/brief.md](docs/product/brief.md) and the design in [docs/architecture/overview.md](docs/architecture/overview.md).

## Layout

- `apps/api`: Go API. See `apps/api/CLAUDE.md`.
- `apps/web`: Next.js web portal (App Router, TypeScript strict).
- `compose.yaml`: the local stack (api, web, Firebase emulators, Mailpit, digest-cron).
- `compose.mock.yaml`: the same stack with made-up data for every outside service ([docs/features/mock-data.md](docs/features/mock-data.md)).
- `docs/runbooks/local-dev.md`: start, stop, reset and troubleshooting.
- `docs/runbooks/first-deploy.md`: the ordered steps from an empty GCP account to the live site and its daily email.
- `docs/runbooks/deploys.md`: how a merge to `main` goes live, and what to do about a bad release.
- `docs/runbooks/alerts.md`: what each alert means, how to restore the database and how to undo the spending stop.
- `infra/`: Terraform. `infra/prod` is the GCP project, `infra/dns` is Medi's one DNS record, `infra/modules/` is shared. A merge applies `infra/prod` after Andy approves it in GitHub (`docs/runbooks/deploys.md`).

## Prerequisites

| Tool                           | Needed for                    | Version                     |
| ------------------------------ | ----------------------------- | --------------------------- |
| Docker with the Compose plugin | The container stack           | Any recent (Compose v2)     |
| Node.js                        | Web, root checks              | 22 or newer (`engines`)     |
| pnpm                           | Web, root checks              | 10.28.0 (`packageManager`)  |
| Go                             | API without Docker, API tests | 1.26.12 (`apps/api/go.mod`) |

Run `pnpm install` once from the repo root. It also installs the git hooks.

## Run the whole stack in containers

```sh
docker compose up --build
```

The first run builds two images and pulls two pinned ones. The emulators take up to about 90 seconds to turn healthy. Open http://localhost:3000, sign in, and search for a place in the header.

| Service              | URL or port           | What it is                                                                                                                                                                                                                                                                                                                               |
| -------------------- | --------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `web`                | http://localhost:3000 | Next.js portal; starts once `api` is healthy                                                                                                                                                                                                                                                                                             |
| `api`                | http://localhost:8080 | Go API; `GET /health` returns 200, `GET /ping`, `GET /location/forecast-point`, `GET /weather/forecast`, `GET /weather/discussion`, `GET /weather/town-forecast`, `GET /weather/alerts`, `GET /avalanche/forecast`, `GET /avalanche/reports`, `GET /avalanche/activity`, `GET /avalanche/map`, `GET /avalanche/discussion`, `/swagger/*` |
| `firebase-emulators` | http://localhost:4000 | Emulator UI (hub 4400, logs 4500)                                                                                                                                                                                                                                                                                                        |
|                      | localhost:9099        | Auth emulator                                                                                                                                                                                                                                                                                                                            |
|                      | localhost:8081        | Firestore emulator (9150 is its websocket for the UI)                                                                                                                                                                                                                                                                                    |
| `mailpit`            | http://localhost:8025 | Inbox UI for caught email                                                                                                                                                                                                                                                                                                                |
|                      | localhost:1025        | SMTP; nothing leaves the machine                                                                                                                                                                                                                                                                                                         |

Sign-in lets in only invited emails, and the Firestore emulator starts with an empty invite list. Invite a test account after each start:

```sh
cd apps/api
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi add friend@example.com   # also: remove <email>, list
```

See [docs/features/invites.md](docs/features/invites.md).

With made-up data in place of the live services, and test accounts already invited:

```sh
docker compose -f compose.yaml -f compose.mock.yaml up --build
```

Send the daily digest (one email per invited user with saved areas: avalanche danger, key messages, summary and weather) to Mailpit, then read it at http://localhost:8025:

```sh
cd apps/api
MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
  FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 go run ./cmd/digest -project demo-medi -avalanche-samples
```

It looks up each area's avalanche forecast and holds a digest until that forecast is out, or until 07:30 America/Denver (`MEDI_DIGEST_SCHEDULE_END`). It does not wait for a center that has stopped publishing daily. Its last step saves every zone's avalanche forecast; `-avalanche-samples` makes that step read recorded answers. Without the flag it makes up to 200 live calls to avalanche.org and Avalanche Canada ([docs/features/avalanche-history.md](docs/features/avalanche-history.md)).

See [docs/features/daily-digest.md](docs/features/daily-digest.md). Compose also runs it on a schedule, every 15 minutes from 05:30 to 07:30 America/Denver (`docker compose logs digest-cron`; [docs/features/digest-schedule.md](docs/features/digest-schedule.md)).

The digest also sends avalanche, snow and weather warning alerts by email and phone after its emails; `MEDI_DIGEST_ALERTS=off` leaves that out. To check for them once by itself, run `go run ./cmd/alerts -project demo-medi` with the same settings ([docs/features/avalanche-alerts.md](docs/features/avalanche-alerts.md)).

Every port binds to 127.0.0.1 only. The emulators use the project ID `demo-medi`, which needs no credentials ([docs/features/local-emulators.md](docs/features/local-emulators.md)). Stop with `docker compose down`. For reset and failures see [docs/runbooks/local-dev.md](docs/runbooks/local-dev.md). Image digests: [docs/runbooks/container-base-image-digests.md](docs/runbooks/container-base-image-digests.md).

## Run the API and web without Docker

API (needs Go):

```sh
cd apps/api
make build
export MEDI_APP_USERAGENT="medi-local (+https://example.org/contact)"
./bin/api            # listens on :8080
```

Web (needs the API running, in a second terminal):

```sh
MEDI_API_URL=http://localhost:8080 pnpm --filter web dev   # http://localhost:3000
```

The emulators and Mailpit only run through Compose: `docker compose up firebase-emulators mailpit`.

Write one AI conditions summary by hand (needs `MEDI_ANTHROPIC_APIKEY`; each run sends one Claude request, two on a retry):

```sh
cd apps/api
go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-haiku-5-5   # -model is optional
```

See [docs/features/ai-summary.md](docs/features/ai-summary.md).

Store a transcript of Chris Tomer's newest forecast video in the Firestore emulator, and with `MEDI_ANTHROPIC_APIKEY` its summaries (needs `MEDI_GEMINI_APIKEY` and `MEDI_YOUTUBE_APIKEY`; at most 3 Gemini requests a day): `go run ./cmd/videoforecast -project demo-medi` from `apps/api`, with the emulator settings. See [docs/features/video-forecast-transcript.md](docs/features/video-forecast-transcript.md).

Record what each weather model forecast today for every saved area, from the forecasts already saved in the Firestore emulator: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/forecastcheck -project demo-medi` from `apps/api`. See [docs/features/forecast-records.md](docs/features/forecast-records.md).

Record what every model and ensemble forecast today for the benchmark sites in `apps/api/config.yaml`, in the Firestore emulator (calls the real Open-Meteo, at most twice a site): `MEDI_APP_ENVIRONMENT=local FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/benchmark -project demo-medi` from `apps/api`, with `MEDI_APP_USERAGENT` set. See [docs/features/benchmark-sites.md](docs/features/benchmark-sites.md).

Compare raw and adjusted forecast water with measured water, from what is stored in the Firestore emulator: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/waterreport -project demo-medi` from `apps/api`. It only reads. See [docs/runbooks/water-factor-report.md](docs/runbooks/water-factor-report.md).

Check the list of official places (`apps/api/internal/officialplaces/places.yaml`): `go run ./cmd/officialplaces check -offline` from `apps/api`. Without `-offline`, and with `MEDI_APP_USERAGENT` set, it also compares each entry with the live location, elevation and name lookups. See [docs/runbooks/official-places.md](docs/runbooks/official-places.md).

## Run the tests and checks

From the repo root, covering every pnpm workspace package:

```sh
pnpm lint && pnpm typecheck && pnpm test && pnpm build
```

Browser tests of the main screens, with screenshots ([docs/features/browser-tests.md](docs/features/browser-tests.md)):

```sh
pnpm --filter web exec playwright test
```

API tests:

```sh
cd apps/api
make test                                  # unit tests, no network
make lint                                  # gofmt, go vet, staticcheck; CI runs this
go test -tags integration ./internal/...   # calls real provider APIs; GitHub runs these weekly (docs/runbooks/live-source-checks.md)
# the invite list and saved areas tests need the Firestore emulator (docker compose up -d firebase-emulators)
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/auth/firestoreinvites/ ./internal/areas/firestoreareas/
```

## Environment variables

Local settings start with `MEDI_`, except `FIREBASE_AUTH_EMULATOR_HOST`, Firebase's own name.

| Variable                          | Read by                | Required                   | Default / compose value                                                     | Meaning                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| --------------------------------- | ---------------------- | -------------------------- | --------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `MEDI_APP_USERAGENT`              | api                    | yes                        | none; compose sets a project URL                                            | User-Agent sent to every provider: a contact URL, never a personal email. The API exits at startup without it ([docs/features/provider-user-agent.md](docs/features/provider-user-agent.md))                                                                                                                                                                                                                                                                               |
| `MEDI_SERVER_PORT`                | api                    | no                         | `8080`                                                                      | Port the API listens on                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `MEDI_SERVER_GINMODE`             | api                    | no                         | `release`                                                                   | Gin mode (`release`, `debug`, `test`)                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `MEDI_LOG_LEVEL`                  | api                    | no                         | `info`                                                                      | `debug`, `info`, `warn` or `error`                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `MEDI_LOG_FORMAT`                 | api                    | no                         | `text` (compose: `json`)                                                    | `text` or `json`                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `MEDI_RATELIMIT_PERMINUTE`        | api                    | no                         | `140`                                                                       | Requests one signed-in user may send in a minute across every API instance, at least `MEDI_RATELIMIT_MAXINSTANCES`; past it the API answers 429 ([docs/features/rate-limit.md](docs/features/rate-limit.md))                                                                                                                                                                                                                                                               |
| `MEDI_RATELIMIT_MAXINSTANCES`     | api                    | no                         | `1`                                                                         | The most API instances that may run at once, 1 to 100; each allows the limit divided by this, so keep it at or above Cloud Run's maximum ([ADR-0140](docs/architecture/adr/0140-per-user-rate-limit-across-instances.md))                                                                                                                                                                                                                                                  |
| `MEDI_APP_FORECASTDAYS`           | api                    | no                         | `14`                                                                        | Days of forecast requested                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `MEDI_OPENMETEO_DAILYCAP`         | api                    | no                         | `8000`                                                                      | Weighted Open-Meteo calls allowed per UTC day, at most 10,000 ([docs/features/open-meteo-call-budget.md](docs/features/open-meteo-call-budget.md))                                                                                                                                                                                                                                                                                                                         |
| `MEDI_OWNEREMAIL`                 | api                    | no                         | none (nobody); compose sets `owner@example.com`                             | The one sign-in email that manages the invite list on `/admin`. Never commit a real address ([docs/features/invites.md](docs/features/invites.md))                                                                                                                                                                                                                                                                                                                         |
| `MEDI_PUSH_PRIVATEKEY`            | api, digest, alerts    | no                         | none (off)                                                                  | The P-256 private key, in PEM, that signs phone notifications, a secret: never commit it. Unset, the notification routes answer 503. The API and `alerts` refuse to start with a key they can't read, or a key and no https `MEDI_PUBLIC_URL` ([docs/features/phone-notifications.md](docs/features/phone-notifications.md))                                                                                                                                               |
| `MEDI_SMTP_ADDR`                  | api                    | no                         | none; compose sets `mailpit:1025`                                           | A local Mailpit for welcome emails. The API refuses to start with it unless it runs locally                                                                                                                                                                                                                                                                                                                                                                                |
| `MEDI_CAIC_OWNEREMAIL`            | api, digest            | no                         | none (off)                                                                  | The sign-in emails, separated by commas and at most 3, that always see CAIC's full Regional Discussion on the page and get CAIC's avalanches from the API. The owner can turn on more people at `/admin`, up to 3 in all; everyone else gets a link. Never commit a real address ([docs/features/caic-regional-discussion.md](docs/features/caic-regional-discussion.md))                                                                                                  |
| `MEDI_CAIC_COLLECT`               | api                    | no                         | `false`; `true` in prod                                                     | Whether the API reads the avalanches reported to CAIC and stores them, whoever may see them ([docs/features/avalanche-activity.md](docs/features/avalanche-activity.md))                                                                                                                                                                                                                                                                                                   |
| `MEDI_ANTHROPIC_APIKEY`           | api, video job, digest | no                         | none (off)                                                                  | Claude API key for AI summaries, a secret: never commit it. Unset, the summarizer reports not configured and makes no request ([ADR-0075](docs/architecture/adr/0075-claude-summarizer-over-rest.md))                                                                                                                                                                                                                                                                      |
| `MEDI_ANTHROPIC_MODEL`            | api, video job, digest | no                         | `claude-haiku-5-5`                                                          | Claude model the summarizer asks                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `MEDI_ANTHROPIC_DAILYCAP`         | api, video job, digest | no                         | `40`                                                                        | Claude requests allowed per UTC day across every API instance, retries included, from 1 to 40. Counted in Firestore, so a restart doesn't reset it; past it, no request is sent ([ADR-0079](docs/architecture/adr/0079-claude-daily-cap-in-firestore.md), [feature](docs/features/claude-call-budget.md))                                                                                                                                                                  |
| `MEDI_GEMINI_APIKEY`              | videoforecast          | no                         | none (off)                                                                  | Gemini API key for Chris Tomer's video transcripts, a secret: never commit it. Unset, the command logs that the feature is off and exits 0 ([ADR-0146](docs/architecture/adr/0146-video-transcripts-from-gemini.md), [feature](docs/features/video-forecast-transcript.md))                                                                                                                                                                                                |
| `MEDI_GEMINI_MODEL`               | videoforecast          | no                         | `gemini-3.8-flash`                                                          | Gemini model the transcript command asks                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `MEDI_YOUTUBE_APIKEY`             | videoforecast          | with `MEDI_GEMINI_APIKEY`  | none                                                                        | Google Cloud API key allowed only the YouTube Data API, a secret; the Gemini key does not work there                                                                                                                                                                                                                                                                                                                                                                       |
| `MEDI_OPENMETEO_CACHETTL`         | api, digest            | no                         | `3h`                                                                        | How long a point's Open-Meteo forecast is reused, from memory or the answers saved in Firestore ([ADR-0115](docs/architecture/adr/0115-open-meteo-answers-and-daily-count-in-firestore.md))                                                                                                                                                                                                                                                                                |
| `MEDI_OPENMETEO_ENSEMBLECACHETTL` | api                    | no                         | `6h`                                                                        | How long a point's Open-Meteo ensemble is reused                                                                                                                                                                                                                                                                                                                                                                                                                           |
| `MEDI_OPENMETEO_STALETTL`         | api, digest            | no                         | `12h`                                                                       | Oldest saved Open-Meteo answer served when a call is refused or fails; at least both cache times                                                                                                                                                                                                                                                                                                                                                                           |
| `MEDI_API_URL`                    | web                    | yes, for lookups           | none; compose sets `http://api:8080`                                        | Base URL of the API, read by the Next.js server only. Without it the forecast page shows an error                                                                                                                                                                                                                                                                                                                                                                          |
| `MEDI_API_AUDIENCE`               | web                    | in prod                    | none; not set in compose                                                    | The private API's run.app URL. When set, every API call also carries the web service's Google identity token ([ADR-0086](docs/architecture/adr/0086-web-sends-a-google-identity-token-to-the-private-api.md)). Leave it unset locally: no token is fetched                                                                                                                                                                                                                 |
| `MEDI_ACCURACY_ENABLED`           | web                    | no                         | unset: the forecast accuracy section is off                                 | `true` shows the section and asks `GET /weather/accuracy`; switch it on with the API route (`docs/features/forecast-accuracy.md`)                                                                                                                                                                                                                                                                                                                                          |
| `MEDI_PUBLIC_URL`                 | api, web, digest       | in prod                    | none; not set in compose, where the digest links to `http://localhost:3000` | The site's https address, such as `https://medi.andybernhagen.com`. Sign-in redirects and `/welcome`'s canonical address are built from it, never from the Host header ([docs/features/sign-in.md](docs/features/sign-in.md)). So do the links in every email and notification ([docs/features/daily-digest.md](docs/features/daily-digest.md)). The API's sign-in for Claude exists only with it set ([docs/features/mcp-connection.md](docs/features/mcp-connection.md)) |
| `MEDI_GOOGLE_CLIENTID`            | web                    | in prod                    | none; not set in compose                                                    | Google OAuth client ID for sign-in. With the other three Google settings it turns on real Google sign-in, unless the local emulator is used                                                                                                                                                                                                                                                                                                                                |
| `MEDI_GOOGLE_CLIENTSECRET`        | web                    | in prod                    | none; not set in compose                                                    | Google OAuth client secret, a secret: never commit it. Sent only to Google's token endpoint; never logged or sent to the browser                                                                                                                                                                                                                                                                                                                                           |
| `MEDI_FIREBASE_APIKEY`            | web                    | in prod                    | none; not set in compose                                                    | Firebase's web API key (not a secret), used to trade Google's ID token for a Firebase ID token and to renew sessions                                                                                                                                                                                                                                                                                                                                                       |
| `MEDI_AUTH_PROJECTID`             | api, digest            | digest: for a real project | `demo-medi`                                                                 | Firebase project ID that sign-in tokens must be made for ([docs/features/sign-in.md](docs/features/sign-in.md)). The digest needs it to equal `-project` for a real project                                                                                                                                                                                                                                                                                                |
| `MEDI_RESEND_APIKEY`              | api, digest, alerts    | for a real project         | none; refused with a `demo-` project                                        | Resend API key, a secret: never commit it. The API sends welcome emails with it. The digest sends through Resend only for a real project ([docs/features/daily-digest.md](docs/features/daily-digest.md))                                                                                                                                                                                                                                                                  |
| `MEDI_DIGEST_FROM`                | api, digest, alerts    | for a real project         | none                                                                        | The sender of the digest, alert and welcome emails for a real project, such as `Medi <digest@example.com>`; a `demo-` project uses `-from`                                                                                                                                                                                                                                                                                                                                 |
| `MEDI_DIGEST_ALERTS`              | digest                 | no                         | none (the digest runs the alert check)                                      | `off` leaves the alert check out of the digest, as in prod, where the `medi-alerts` job runs it every 30 minutes ([docs/features/avalanche-alerts.md](docs/features/avalanche-alerts.md))                                                                                                                                                                                                                                                                                  |
| `FIRESTORE_EMULATOR_HOST`         | api                    | no                         | none; compose sets `firebase-emulators:8081`                                | Firestore emulator `host:port`, where the API reads the invite list and keeps saved areas ([docs/features/invites.md](docs/features/invites.md)). The API refuses to start with it unless it is local and the project starts with `demo-`, and requires it when `FIREBASE_AUTH_EMULATOR_HOST` is set. Without it the API reads Google's Firestore with Cloud Run's service account                                                                                         |
| `FIREBASE_AUTH_EMULATOR_HOST`     | api, web               | no                         | none; compose sets `firebase-emulators:9099`                                | Auth emulator `host:port`. The API then accepts the emulator's unsigned tokens, and refuses to start unless `MEDI_APP_ENVIRONMENT` is `local`, Cloud Run's `K_SERVICE` is unset and the project starts with `demo-`. The web server signs test accounts in there, only when it is local too; without it and without the Google settings the sign-in page says sign-in isn't set up                                                                                         |
| `MEDI_APP_ENVIRONMENT`            | api, web               | no                         | empty; compose: `local`                                                     | `local` on a developer machine. Anything else, or Cloud Run's `K_SERVICE` set, counts as not local: the web server then never uses the emulator and always sets a Secure cookie                                                                                                                                                                                                                                                                                            |
