# Runbook: local development stack

For the commands, URLs and variables see the [README](../../README.md). This page covers the manual steps and what to do when they fail.

## Start

1. `pnpm install` (once, and after a lockfile change).
2. `docker compose up --build`. Add `-d` to run in the background.
3. Check: `docker compose ps` shows `api`, `web`, `firebase-emulators` and `mailpit` as healthy. The emulators can take about 90 seconds on a new container.
4. Open http://localhost:3000, enter a latitude and longitude (for example 39.6, -105.9) and check that a place name appears.
5. Invite a test account. The Firestore emulator starts empty, so do this after every start of `firebase-emulators`. From `apps/api`:
   `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/invite -project demo-medi add friend@example.com`
   It prints `Invited friend@example.com in project demo-medi (Firestore emulator at 127.0.0.1:8081).` Use `list` to see the list and `remove <email>` to take one off ([docs/features/invites.md](../features/invites.md)). The emulator UI (http://localhost:4000, Firestore tab) shows the `invites` documents.
   To try the owner's page, add `owner@example.com` too, sign in as it and open `/admin`. Welcome emails arrive in Mailpit (http://localhost:8025).
6. Check sign-in: open http://localhost:3000/sign-in and sign in as `friend@example.com`; the page says you're signed in. Sign out, then try `other@example.com`; the page says it isn't invited ([docs/features/sign-in.md](../features/sign-in.md)).
7. Check the digest: while signed in as `friend@example.com`, save an area on `/areas`. Then, from `apps/api`: `MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 go run ./cmd/digest -project demo-medi`. It prints `Sent 1 of 1 invited ...` (or `1 waiting for a forecast` before 07:30 Denver when the area's forecast for today is not out), and Mailpit (http://localhost:8025) shows one email, `Your Medi areas`, with the area's avalanche danger, key messages and weather (the summary section shows only once a summary is stored) ([docs/features/daily-digest.md](../features/daily-digest.md)).

Start part of the stack: `docker compose up api web` or `docker compose up firebase-emulators mailpit`.

To run all of this with made-up data, already seeded with test people and with no keys, use `docker compose -f compose.yaml -f compose.mock.yaml up --build` instead: [docs/features/mock-data.md](../features/mock-data.md).

## Stop

- `docker compose down` stops and removes the containers.
- Ctrl-C stops a foreground `up`; run `down` after it to remove the containers.

## Reset

Nothing is stored on a volume. Emulator data and caught email live inside the containers, so a reset is a restart:

```sh
docker compose down
docker compose up --build
```

To clear only emulator data or the mail inbox without restarting: use the Clear buttons in the emulator UI (http://localhost:4000) or Mailpit (http://localhost:8025).

To rebuild images from scratch: `docker compose build --no-cache`. To free disk: `docker compose down --rmi local`.

## Common failures

| Symptom                                                                                                                    | Cause and fix                                                                                                                                                                                                                 |
| -------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `port is already allocated` or `address already in use`                                                                    | Another process holds 3000, 8080, 8081, 1025, 8025, 4000, 4400, 4500, 9099 or 9150. Find it with `lsof -i :<port>` and stop it, or stop a local `./bin/api` or `pnpm dev`.                                                    |
| `api` exits at once; logs say `MEDI_APP_USERAGENT is required`                                                             | Running the binary by hand without the variable. Export it (README). Compose sets it already.                                                                                                                                 |
| `api` exits; logs say `FIREBASE_AUTH_EMULATOR_HOST is set, but the API is not running locally`                             | The emulator setting is on without `MEDI_APP_ENVIRONMENT=local` (or with Cloud Run's `K_SERVICE`). Set `MEDI_APP_ENVIRONMENT=local` on a developer machine, or unset the emulator setting. Compose sets both.                 |
| Sign-in says "Sign-in didn't work"                                                                                         | The Auth emulator isn't up yet (it takes up to 90 seconds) or the API is down. Check `docker compose ps` and `docker compose logs web api`. If the API logs `could not read the invite list`, the Firestore emulator is down. |
| Sign-in says the email isn't invited                                                                                       | The emulator restarted and lost its data. Invite the account again (step 5).                                                                                                                                                  |
| `api` exits; logs say `set FIRESTORE_EMULATOR_HOST too`                                                                    | Running the binary by hand with the Auth emulator setting only. Export `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081` too. Compose sets both.                                                                                       |
| `invite` says `-project is required` or `must be a demo- project`                                                          | Pass `-project demo-medi` and set `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081`. Nothing was changed.                                                                                                                              |
| `digest` says `not a demo- project` or `set FIRESTORE_EMULATOR_HOST`                                                       | Pass `-project demo-medi` and set both `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081` and `FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099`. Nothing was sent.                                                                           |
| `digest` logs `could not send the email` and exits 1                                                                       | Mailpit isn't up or `-smtp` is wrong. Check `docker compose ps mailpit`; the others still got theirs.                                                                                                                         |
| `digest` says `MEDI_APP_USERAGENT is required` or `FIREBASE_AUTH_EMULATOR_HOST is set, but the API is not running locally` | The command reads the API's settings for its forecast calls. Set `MEDI_APP_USERAGENT` to a contact URL and `MEDI_APP_ENVIRONMENT=local`. Nothing was sent.                                                                    |
| `web` never starts                                                                                                         | It waits for `api` to be healthy. Run `docker compose logs api`.                                                                                                                                                              |
| Lookup page shows an error                                                                                                 | `MEDI_API_URL` is unset or wrong (running web by hand), or the API is down. Check `curl http://localhost:8080/health`. USGS or OpenStreetMap may also be down or rate-limiting; the API logs say which.                       |
| `firebase-emulators` stays `starting`                                                                                      | The first start downloads the emulator UI and starts a JVM. Wait up to 90 seconds; read `docker compose logs firebase-emulators`. No network at first start also fails.                                                       |
| With `compose.mock.yaml`, a page misses a part or the API logs `Bad Gateway`                                               | A service has no stand-in for that request. `curl -s http://localhost:8090/_mock/log` lists it under `unmocked` ([mock-data.md](../features/mock-data.md#add-a-stand-in-for-a-new-source)).                                   |
| With `compose.mock.yaml`, the API logs `certificate signed by unknown authority`                                           | `mockproviders` restarted and made a new certificate. Run `docker compose -f compose.yaml -f compose.mock.yaml restart api digest-cron video-cron forecastcheck-cron`.                                                        |
| Image pull fails or digest mismatch                                                                                        | Check the network and Docker login. Do not edit a digest to make it pass; see [container-base-image-digests.md](container-base-image-digests.md).                                                                             |
| Port 8080 conflict with Firestore                                                                                          | Firestore is on 8081 by design; the API owns 8080.                                                                                                                                                                            |
| Hooks fail on commit                                                                                                       | Run `pnpm lint && pnpm typecheck && pnpm test && pnpm build` and fix what it names. Do not use `--no-verify`.                                                                                                                 |
| `pnpm` version error                                                                                                       | Run `corepack enable`; the repo pins pnpm in `package.json`.                                                                                                                                                                  |

## Security notes

The emulators and every API route but `GET /me` have no authentication, and in compose `GET /me` accepts the emulator's unsigned tokens, which anyone can make. Compose binds them to 127.0.0.1; keep it that way and never publish these ports on a shared network ([docs/security/containers.md](../security/containers.md)).
