# Run Medi with made-up data

One command runs all of Medi on your machine with made-up data: the site, the daily email and the scheduled jobs, signed in as test people, with no keys and no real account (MEDI-669, [ADR-0259](../architecture/adr/0259-made-up-data-through-a-proxy.md)). It is a tool for testing Medi. Nothing in it is part of the product.

## Start it

```sh
docker compose -f compose.yaml -f compose.mock.yaml up --build
```

The first run needs the internet to pull and build the images. After that, leave out `--build` and it starts with no internet at all.

1. Wait until `docker compose -f compose.yaml -f compose.mock.yaml ps` shows `api` and `web` as healthy.
2. Open http://localhost:3000/sign-in and sign in as `friend1@example.com`.
3. The Areas page lists four passes. Open any of them for its forecast page.

The commands below use this shortcut:

```sh
alias medi-mock='docker compose -f compose.yaml -f compose.mock.yaml'
```

Stop it with `medi-mock down --volumes`. Nothing is kept: the next start is a fresh copy.

## The test people

| Email                  | Invited | Areas                                                          | Use it for                                         |
| ---------------------- | ------- | -------------------------------------------------------------- | -------------------------------------------------- |
| `owner@example.com`    | yes     | none                                                           | The owner's pages, such as `/admin`                |
| `friend1@example.com`  | yes     | Red Mountain Pass, Berthoud Pass, Snoqualmie Pass, Rogers Pass | Everything with areas; also sees CAIC's discussion |
| `friend2@example.com`  | yes     | none                                                           | The empty Areas page, adding a first area          |
| `stranger@example.com` | no      | none                                                           | The "not invited" answer                           |

They exist only in the local Firebase emulators. Sign-in works as in the [plain local stack](local-emulators.md); the product has no test-user setting.

## What the data looks like

- **Weather:** dry today, one storm from the evening of day 2 to the end of day 4, then dry. The models disagree on how much, and the shorter ones end early, as the real ones do.
- **Avalanche:** every US and Canadian zone keeps its real outline, name and center. The ratings, problems, warnings and texts are made up and say so. Today's forecast is always out, dated 04:00 in Denver.
- **Snow stations:** past days follow a fixed weekly pattern, so charts, normals and forecast scores have a history.
- **Places:** 21 real passes, peaks, towns and ski areas in Colorado, Washington, Wyoming, British Columbia and Alberta. Search finds only these. A point elsewhere takes the county and state of the nearest one.
- **AI summaries and the video:** fixed texts that start with "Made-up summary".

## Run the email and the jobs now

The jobs also run by themselves, on production's schedule in Denver time: the email every 15 minutes from 05:30 to 07:30, the video job hourly from 05:05 to 14:05, and the forecast record job at 07:50. To run one now:

```sh
medi-mock exec video-cron /app/videoforecast -project demo-medi
medi-mock exec digest-cron /app/digest -project demo-medi -smtp mailpit:1025
medi-mock exec forecastcheck-cron /app/forecastcheck -project demo-medi
medi-mock exec forecastcheck-cron /app/benchmark -project demo-medi
```

Run the video job before the email, as production does: then the forecast page and the email both show "What Chris Tomer says". Read the email at http://localhost:8025. The record job reads the forecasts already saved, so open a forecast page or send the email first.

Each person gets one email a day, and the video job makes at most three transcript requests a day. To start those over, clear the database and seed it again:

```sh
curl -X DELETE 'http://127.0.0.1:8081/emulator/v1/projects/demo-medi/databases/(default)/documents'
medi-mock run --rm mockseed
```

## Scenarios

The stand-in service listens on http://localhost:8090. Pick what the video job finds:

```sh
curl -X POST 'http://localhost:8090/_mock/set?key=video&value=bad'
```

| Value  | What happens                                                                               | Clear the database first?                          |
| ------ | ------------------------------------------------------------------------------------------ | -------------------------------------------------- |
| `new`  | The start value: a video from this morning. Each time you set it is one more new video     | no                                                 |
| `bad`  | A new video whose summary holds a number the transcript lacks, so Medi refuses the summary | no                                                 |
| `old`  | The newest video is three days old, so Medi doesn't show it                                | yes, or the newer video already stored still shows |
| `none` | The channel has uploads, but no Mountain Weather Update                                    | yes, for the same reason                           |

Then run the video job. With `bad`, `old` and `none`, the page and the email leave the block out.

Make one service fail, and clear it again:

```sh
curl -X POST 'http://localhost:8090/_mock/fail?host=api.weather.gov&status=503'
curl -X POST 'http://localhost:8090/_mock/fail?host=api.weather.gov&status=0'
```

Medi reuses answers it has: a forecast for 3 hours, a place for 30 days. To see a failure on a page you already opened, clear the database as above and run `medi-mock restart api`.

See every call by host, and any request with no stand-in:

```sh
curl -s http://localhost:8090/_mock/log
```

`unmocked` should be empty. Phone notifications sent to `fcm.googleapis.com` are listed under `pushes`, without their (encrypted) text.

## The map

The browser loads the Areas map's background itself, so it needs the internet, or the same stand-in. Without either, the page shows its plain map. To use the stand-in, start a separate browser with its own profile, which trusts nothing you keep:

```sh
chromium --user-data-dir="$(mktemp -d)" --ignore-certificate-errors \
  --proxy-server=http://127.0.0.1:8090 --proxy-bypass-list='localhost;127.0.0.1' http://localhost:3000
```

The map then has one plain background colour and made-up hills, with no names on it.

## Add a stand-in for a new source

`TestEveryProviderHost_GivenTheProviders_ThenEachHasAStandIn` fails and names the host when a file in `apps/api/internal/providers` has a web address with no stand-in. To add one:

1. Write a function in `apps/api/cmd/mockproviders` that answers the requests the new client makes. Return `false` for any path or value it doesn't know, so the request is listed as unmocked instead of getting a wrong answer.
2. Date the answer from `a.now()`, and say in its text that it is made up. Never use a real transcript, key or email address.
3. Add the host to `standIns` in `answers.go`.
4. Ask the page or job that uses the source for it in `stack_test.go`, which runs the real API and jobs against the stand-ins and fails on any unmocked request.

## Architecture

- **`apps/api/cmd/mockproviders`** is an HTTPS proxy. Go's HTTP client sends its calls to `HTTPS_PROXY` and trusts the certificate in `SSL_CERT_FILE`, so the API and the jobs run unchanged. The proxy finishes TLS itself, with a certificate it makes for the asked host, and answers from code. It has no code that connects out.
- **`apps/api/cmd/mockseed`** makes the test people through the same Firestore adapters the API uses, and through the sign-in call the sign-in page makes, so the page finds the same accounts.
- **`compose.mock.yaml`** adds both, points `api` and the jobs at the proxy, and turns the emulators' own web page (port 4000) off, because the Firebase CLI downloads it at every start.
- Both tools are built by `apps/api/cmd/mockproviders/Dockerfile` into an image of their own. The production image is built by `apps/api/Dockerfile`, which names neither.

To run the proxy without Docker, on Linux only (Go doesn't read `SSL_CERT_FILE` on a Mac), see the comment at the top of `apps/api/cmd/mockproviders/main.go`.

Security: [mock-data.md](../security/mock-data.md).
