# Made-up data

One command runs all of Medi on a developer's machine with made-up data: the site, the daily email and the jobs, with test people signed in (MEDI-669, [ADR-0285](../architecture/adr/0285-mock-data-comes-from-a-proxy.md)). It needs no key and no real account, and nothing reaches an outside service. Security: [mock-data.md](../security/mock-data.md).

One in, one out: adds no screen, setting, data store or product endpoint. It replaces testing against the live services by hand.

## Start it

```sh
docker compose down                                                        # if the normal stack is running
docker compose -f compose.yaml -f compose.mock.yaml up --build
```

The first run needs the internet to pull and build images. After that, leave out `--build` and it starts with no internet at all.

Open http://localhost:3000/sign-in and sign in as one of the test people:

| Email                  | What it is for                                                                             |
| ---------------------- | ------------------------------------------------------------------------------------------ |
| `friend1@example.com`  | Has four areas: Red Mountain Pass, Berthoud Pass, Snoqualmie Pass and Rogers Pass          |
| `friend2@example.com`  | Has no areas yet                                                                           |
| `owner@example.com`    | Manages the invite list on `/admin`, and sees the made-up Regional Discussion for Colorado |
| `stranger@example.com` | Isn't invited, so sign-in is refused                                                       |

Email arrives at http://localhost:8025. The emulator UI on port 4000 is off in this stack, because each new container would have to download it.

A restart starts over: `docker compose -f compose.yaml -f compose.mock.yaml down`, then the command above. The seed step fills the emulators again each time, with the same data.

## Run the video job and the email once

Run the video job first, so that the email has its "What Chris Tomer says" block:

```sh
docker compose -f compose.yaml -f compose.mock.yaml run --rm --no-deps --entrypoint /app/videoforecast digest-cron -project demo-medi
docker compose -f compose.yaml -f compose.mock.yaml run --rm --no-deps --entrypoint /app/digest digest-cron -project demo-medi -smtp mailpit:1025 -avalanche-samples
```

The digest sends one email a person a day. To send another, start the stack over. Between 05:30 and 07:30 in Denver the scheduled digest may send it first; `docker compose -f compose.yaml -f compose.mock.yaml stop digest-cron` prevents that.

The other jobs run the same way: `--entrypoint /app/forecastcheck` or `/app/benchmark`, with `-project demo-medi`.

## Scenarios

The stand-in for the outside services listens on http://localhost:8899.

| Request                                            | What it does                                                                                      |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| `GET /_mock/log`                                   | Lists the calls by host, the calls with no stand-in (`unmocked`) and the notifications (`pushed`) |
| `POST /_mock/fail?host=api.weather.gov&status=503` | Makes one service answer with an error status, 400 to 599. `status=0` clears it                   |
| `POST /_mock/set?key=video&value=old`              | Picks the video: `new`, `none`, `old` or `bad`                                                    |

```sh
curl -X POST 'http://localhost:8899/_mock/fail?host=api.weather.gov&status=503'
```

The API keeps answers in memory and in Firestore, so set a failure before you open the page, or start the stack over.

| Video  | What happens                                                                                |
| ------ | ------------------------------------------------------------------------------------------- |
| `new`  | The default: a video from this morning. The page and the email show "What Chris Tomer says" |
| `none` | The channel has no forecast video. The block is left out                                    |
| `old`  | The newest video is over 48 hours old. The block is left out                                |
| `bad`  | Claude's takeaway holds an amount the transcript lacks. The block shows without a takeaway  |

Set the video before the first run of the video job. A summary stored earlier stays until the stack starts over.

## What the made-up data looks like

- **Weather:** dry today, then one storm on days 2 to 4 with about 0.9 inches of water. The models differ by up to twice, and the shorter ones end early. The numbers follow from the point, the day and the model, so the same page shows the same numbers all day. Temperature and wind aloft, which the snow ratios use, follow the same rule at each pressure level's height.
- **Avalanche danger:** Considerable everywhere, except Snoqualmie Pass, which is High with an avalanche warning. The zones' outlines and names come from recorded answers; no recorded rating or text is used.
- **Forecast times:** every avalanche, weather office and town forecast is dated 04:00 in its zone's own time and lasts 36 hours. Between midnight and 04:00 the one from the day before is still in force, so the email finds a forecast at any hour.
- **Public avalanche reports:** five near Rogers Pass and Whistler, dated in the last 16 days, in both of Avalanche Canada's shapes ([avalanche-activity.md](avalanche-activity.md)). Like the real site, the stand-in refuses a request for more than 31 days.
- **CAIC's avalanches and field reports:** five avalanches near Berthoud Pass, of which Medi keeps two, and six field reports, of which it keeps three. One of those is the report of an avalanche. The API asks for them only when `MEDI_CAIC_COLLECT=true` is set in the shell before the start.
- **Avalanches for the map:** about 660 from each of the two sources last winter, and this winter's up to 8 days ago, stored by the seed step ([avalanche-activity.md](avalanche-activity.md)). None is within 50 km of the reports above.
- **Alerts:** a Winter Storm Warning at Red Mountain Pass and a snowfall warning at Rogers Pass.
- **Places:** the search knows 17 places in Colorado, Washington, Wyoming, Utah, British Columbia and Alberta. Any other point takes the county of the nearest one, up to 400 miles away.
- **Past weather:** a storm every week, a dry spell from November 14 to December 7 and a storm cycle from December 8 to 13, each winter.
- **Stored history:** a season of past days for Red Mountain Pass and Rogers Pass ([made-up season](mock-season.md)).
- **Snow stations:** real names and positions with made-up readings, this season and past ones, which follow the past weather.
- **Snow map:** bands of snow that get deeper to the north, none in the south, and no data north of 54 degrees ([snow map](snow-map.md)). Water is 30% of the depth and has the depth's colours. It doesn't match the made-up station readings.
- **Production logs:** for Claude's `read_logs` ([claude-log-tools.md](claude-log-tools.md)), a line every 10 minutes for the service asked for, of four kinds in turn: a request, an information line, an error with an `example.com` address in it and a line with no level. They say they are made up. The API sends a made-up token, never a real one.
- **Video and summaries:** written for this tool, and they say they are made up. No real transcript is used.

## Phone notifications

The stand-in for `fcm.googleapis.com`, the push server of Chrome and Android, takes a notification and lists it under `pushed` in `/_mock/log`. Nothing in Medi sent phone notifications until MEDI-583 (the API's side of them) merged on 2026-12-31. Now the API sends one kind, a test message, and only when `MEDI_PUSH_PRIVATEKEY` is set and a device has signed up ([phone-notifications.md](phone-notifications.md)). This stack starts with the key empty. Notifications for Apple's, Mozilla's and Microsoft's push servers have no stand-in and are listed as `unmocked`.

## The map in a browser

The browser asks for the map's background and terrain itself, so it needs the proxy too. Without it the map loads its background from the internet, or shows the plain map when offline. For Chrome with a throwaway profile:

```sh
google-chrome --user-data-dir="$(mktemp -d)" --proxy-server=http://localhost:8899 --ignore-certificate-errors http://localhost:3000
```

Use that profile for nothing else: it accepts any certificate. Chrome's own background requests show up under `unmocked`. The made-up background is blank; Medi draws its zones and pins on it.

## Add a stand-in

`TestEveryProviderHostHasAStandIn` fails when a client in `apps/api/internal/providers` calls a host the tool doesn't know, and names the host.

1. Add the host and its paths to `standIns` in `apps/api/cmd/mockproviders/hosts.go`.
2. Write its answer from the request: use the asked days, stations and point. Say in its texts that it is made up. Take outlines or names from a recorded file in a `testdata` folder, never ratings or a person's words. Count dates from `p.now()`.
3. Call it through the real client in `services_test.go`, which runs Medi's own services against the tool.

A new path on a known host doesn't fail that test. It answers 502 and shows under `unmocked`, and CI's `compose-smoke` job fails if a page or job asked for it.

## How it works

- `apps/api/cmd/mockproviders` is an HTTPS proxy. Go programs send outside calls through the proxy that `HTTPS_PROXY` names, so `compose.mock.yaml` points the API and the jobs at it. Their images and code are the normal ones. `NO_PROXY` keeps the emulators and Mailpit direct.
- For each host it makes a certificate and answers by itself. It has no code that connects out. A host or path with no stand-in gets 502.
- At start it makes a certificate authority. Only the public certificate leaves the process: it is written to a volume that the API and jobs read through `SSL_CERT_FILE`. After a restart of `mockproviders`, restart `api` too, because the certificate is new.
- `apps/api/cmd/mockseed` adds the test people, their areas, the map's avalanches and the [stored history](mock-season.md) through Medi's own stores. Running it again changes nothing. Its flag `-avalanche-reports` stores made-up avalanche reports in the normal stack. This stack leaves it off, so the API collects the reports from the stand-in with its real client.
- Both are in their own image, `apps/api/cmd/mockproviders/Dockerfile`. The production image has neither.
- `apps/api/cmd/mockproviders/smoke.sh` is what CI runs against the started stack: pages for a US and a Canadian area, both areas' stored history, the avalanche map from the API and through the Areas map's own route, the snow map, the video job, the digest, and an empty `unmocked` list.

## Without Docker

From `apps/api`, with the emulators and Mailpit running from the normal stack:

```sh
go run ./cmd/mockproviders -ca /tmp/mock-ca.pem      # leave it running
export FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099
go run ./cmd/mockseed -project demo-medi
export HTTPS_PROXY=http://127.0.0.1:8899 NO_PROXY=127.0.0.1,localhost SSL_CERT_FILE=/tmp/mock-ca.pem SSL_CERT_DIR=/tmp/none
```

Then start the API or a job from the same shell as usual. On a Mac, Go ignores `SSL_CERT_FILE`, so use the containers there.
