# Made-up season

The [made-up data](mock-data.md) stack starts with a winter of stored history for two areas, Red Mountain Pass (Colorado) and Rogers Pass (British Columbia), so [`GET /history`](area-history.md) can be tested signed in for 7 days, 30 days or the season (MEDI-686, part of the area history epic MEDI-673).

One in, one out: adds no screen, setting, data store or endpoint. It replaces waiting a winter for the jobs to store one.

## Start it

```sh
docker compose -f compose.yaml -f compose.mock.yaml up --build
```

There is no extra flag: the stack's seed step stores the season at each start, before the site is up. Sign in as `friend1@example.com`, who has both areas saved. To ask the route itself, use a page's session cookie as the token:

```sh
curl -H "Authorization: Bearer <the medi_session cookie>" \
  'http://localhost:8080/history?latitude=37.8986&longitude=-107.7123&from=2026-10-01&to=2026-12-31'
```

For Rogers Pass the point is `latitude=51.3009&longitude=-117.5195`. The two other saved areas have station readings but no stored history.

## What it holds

Every day from October 1, 2026 to today has a weather forecast from all 8 models and a station reading. A day also has an avalanche forecast and an AI summary, except on three days. Today counts once its forecasts are out, at 04:00 in the area's time.

| Dates                     | What happens                                                                                                   |
| ------------------------- | -------------------------------------------------------------------------------------------------------------- |
| October 1 to November 12  | Rogers Pass has no danger rating yet (early season). Red Mountain Pass is Low or Moderate                      |
| November 14 to December 7 | A dry spell of 24 days                                                                                         |
| November 24, 25           | No avalanche forecast and no summary. December 2 is the same                                                   |
| December 8 to 13          | A storm cycle with about 4 inches of water. Danger is High on December 9, 10 and 11                            |
| From December 8           | A persistent slab, listed every day                                                                            |
| December 20               | A thaw: the station's high is about 41 °F, on the only day of December 8 to 31 above freezing, with wet slides |
| The other weeks           | One storm of two days, with Considerable danger once the persistent slab is there                              |

The same story comes each winter. It is whole on December 24, and until then the winter before stays too, so a stack started in October still has everything. That makes at most 450 days.

**The same on every start.** Each value follows from the place and the date, so a day has the same history today and next week. A later day only adds to it.

**Not in it:** the live page's forecast for today follows its own rule, dry today with a storm ahead, so it can differ from today's entry in the history. The zones are made up too: each is a small square around the area.

## Architecture

- `apps/api/internal/mockseason` has the rules. `weather.go` gives a day's water and temperatures, `season.go` turns them into the records the jobs would have stored, and `seed.go` stores them through the same Firestore adapters the jobs use.
- `apps/api/cmd/mockseed` runs it after adding the test people. It adds what is missing and changes nothing that is there.
- `apps/api/cmd/mockproviders` takes the snow stations' days and the past weather from the same rules, so the readings match the stored forecasts.
- The scheduled digest stores its own recorded sample forecasts. They can't show for these two areas, because the made-up zones have IDs of their own.
- The production image has none of it: `apps/api/.dockerignore` leaves the package out, and nothing in the API or the jobs imports it.
- Tests: `internal/mockseason` (the story, on any day of a year), `cmd/api/history_season_test.go` (the route over the stored season, and that no outside host is called), `cmd/mockproviders/stations_test.go` (the stations), and `cmd/mockproviders/smoke.sh`, which asks the route of the started stack in CI. The web app's tests of the [History section](area-history-section.md) read the same season from `apps/web/app/forecast/history-sample.ts`. Change it with the rules here.

Security: [made-up data](../security/mock-data.md).
